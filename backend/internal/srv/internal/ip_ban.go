package internal

import (
	"context"
	"log"
	"time"

	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/db"

	"github.com/natholdallas/natools4go/orms"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
)

const (
	loginBlockedPrefix = "login:blocked:"
	loginAttemptPrefix = "login:attempt:"
)

// IpBanService is the IP ban service: DB is the persistent data source, Redis the fast mirror.
type IpBanService struct {
	redis *redis.Client
	tx    *gorm.DB
}

func NewIpBanService(redis *redis.Client, tx *gorm.DB) *IpBanService {
	return &IpBanService{redis: redis, tx: tx}
}

// activeWhere is the predicate for active bans: status active and (permanent or not expired).
func activeWhere(tx *gorm.DB, ip string) *gorm.DB {
	return tx.Where("ip = ? AND status = ? AND (expires_at IS NULL OR expires_at > ?)",
		ip, db.IpBanStatusActive, time.Now())
}

// IsBlocked reports whether the IP is banned. A Redis fast-path hit returns immediately;
// on a miss it queries the DB and rehydrates Redis on a hit (time-limited → remaining duration, at least 1s; permanent → no TTL).
// Any error (including Redis being unavailable) → false (fail-open).
func (s *IpBanService) IsBlocked(ctx context.Context, ip string) bool {
	if s.redis != nil {
		n, err := s.redis.Exists(ctx, loginBlockedPrefix+ip).Result()
		if err == nil && n > 0 {
			return true
		}
	}

	ban, err := s.FindActive(ip)
	if err != nil {
		if err != gorm.ErrRecordNotFound {
			log.Printf("[IpBanService] query active ban for IP %s failed: %v\n", ip, err)
		}
		return false
	}

	// rehydrate the Redis mirror
	if s.redis != nil {
		key := loginBlockedPrefix + ip
		var setErr error
		if ban.ExpiresAt != nil {
			ttl := time.Until(*ban.ExpiresAt)
			if ttl < time.Second {
				ttl = time.Second
			}
			setErr = s.redis.SetEx(ctx, key, "1", ttl).Err()
		} else {
			setErr = s.redis.Set(ctx, key, "1", 0).Err()
		}
		if setErr != nil {
			log.Printf("[IpBanService] rehydrate redis ban for IP %s failed: %v\n", ip, setErr)
		}
	}
	return true
}

// FindActive finds an active ban; returns gorm.ErrRecordNotFound when there is none.
func (s *IpBanService) FindActive(ip string) (*db.IpBan, error) {
	var ban db.IpBan
	if err := activeWhere(s.tx, ip).Order("id desc").First(&ban).Error; err != nil {
		return nil, err
	}
	return &ban, nil
}

// Block bans an IP: writes the DB first (the data source) and skips Redis on failure;
// on success it mirrors to Redis (time-limited → SetEx remaining duration; permanent → Set without TTL), Redis failures are only logged.
func (s *IpBanService) Block(ctx context.Context, ip, reason string, expiresAt *time.Time, createdBy uint) error {
	ban := db.IpBan{
		IP:        ip,
		Reason:    reason,
		ExpiresAt: expiresAt,
		Status:    db.IpBanStatusActive,
		CreatedBy: createdBy,
	}
	if err := s.tx.Create(&ban).Error; err != nil {
		return err
	}

	if s.redis != nil {
		key := loginBlockedPrefix + ip
		var setErr error
		if expiresAt != nil {
			if ttl := time.Until(*expiresAt); ttl > 0 {
				setErr = s.redis.SetEx(ctx, key, "1", ttl).Err()
			}
		} else {
			setErr = s.redis.Set(ctx, key, "1", 0).Err()
		}
		if setErr != nil {
			log.Printf("[IpBanService] mirror redis ban for IP %s failed: %v\n", ip, setErr)
		}
	}
	return nil
}

// Unban lifts an IP ban: deletes the Redis ban key and attempt-count key (so old counts cannot rate-limit right after an unban),
// and sets active bans to revoked in the DB. Idempotent: returns nil when no active ban exists.
func (s *IpBanService) Unban(ctx context.Context, ip string, revokedBy uint) error {
	if s.redis != nil {
		if err := s.redis.Del(ctx, loginBlockedPrefix+ip, loginAttemptPrefix+ip).Err(); err != nil {
			log.Printf("[IpBanService] clear redis ban for IP %s failed: %v\n", ip, err)
		}
	}

	now := time.Now()
	return activeWhere(s.tx, ip).Model(&db.IpBan{}).Updates(map[string]any{
		"status":     db.IpBanStatusRevoked,
		"revoked_by": revokedBy,
		"revoked_at": now,
	}).Error
}

// ListActive returns a paginated list of active bans, ordered by created_at desc.
func (s *IpBanService) ListActive(pgn orms.Pagination) (orms.Page[db.IpBan], error) {
	q := s.tx.Model(&db.IpBan{}).Where("status = ? AND (expires_at IS NULL OR expires_at > ?)",
		db.IpBanStatusActive, time.Now()).Order("created_at desc")
	page, txErr := orms.Paginate[db.IpBan](q, pgn)
	return page, txErr.Error
}
