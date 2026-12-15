package internal

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"time"

	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/db"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
)

const (
	rtKeyPrefix       = "rt:"
	rtBlacklistPrefix = "rt:blacklist:"
	rtLockPrefix      = "rt:lock:"
)

type TokenConfig struct {
	AccessExpire      int
	RefreshExpire     int
	RefreshBytes      int
	DeviceBind        bool
	MaxDevicesPerUser int
	RefreshLockTTL    int
}

type TokenIssuer func() (string, error)

type TokenPair struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int    `json:"expires_in"`
}

type refreshTokenData struct {
	UserID    uint
	DeviceID  string
	UserAgent string
	IssuedAt  time.Time
}

type TokenManager struct {
	redis  *redis.Client
	config TokenConfig
}

func NewTokenManager(redis *redis.Client, config TokenConfig) *TokenManager {
	if config.RefreshBytes == 0 {
		config.RefreshBytes = 32
	}
	if config.RefreshLockTTL == 0 {
		config.RefreshLockTTL = 5
	}
	return &TokenManager{
		redis:  redis,
		config: config,
	}
}

func (tm *TokenManager) IssueTokens(ctx context.Context, userID uint, issuer TokenIssuer, deviceID, userAgent, ipAddr string) (*TokenPair, error) {
	at, err := issuer()
	if err != nil {
		return nil, fmt.Errorf("failed to issue access token: %w", err)
	}

	rt, rtHash, err := tm.generateRefreshToken()
	if err != nil {
		return nil, fmt.Errorf("failed to generate refresh token: %w", err)
	}

	if err := tm.storeRefreshTokenRedis(ctx, userID, rtHash, deviceID, userAgent); err != nil {
		return nil, fmt.Errorf("failed to store refresh token: %w", err)
	}

	if err := tm.storeRefreshTokenDB(userID, rtHash, deviceID, userAgent, ipAddr); err != nil {
		return nil, fmt.Errorf("failed to persist refresh token: %w", err)
	}

	return &TokenPair{
		AccessToken:  at,
		RefreshToken: rt,
		TokenType:    "Bearer",
		ExpiresIn:    tm.config.AccessExpire,
	}, nil
}

func (tm *TokenManager) RefreshAccessToken(ctx context.Context, userID uint, rtToken string, issuer TokenIssuer, ipAddr, userAgent string) (*TokenPair, error) {
	rtHash := tm.hashRefreshToken(rtToken)

	inBlacklist, err := tm.isInBlacklist(ctx, rtHash)
	if err != nil {
		return nil, fmt.Errorf("blacklist check failed: %w", err)
	}
	if inBlacklist {
		return nil, fmt.Errorf("refresh token has been revoked")
	}

	data, err := tm.getRefreshTokenData(ctx, userID, rtHash)
	if err != nil {
		return nil, fmt.Errorf("invalid refresh token: %w", err)
	}

	lockKey := fmt.Sprintf("%s%d", rtLockPrefix, userID)
	lockToken := uuid.New().String()

	acquired, err := tm.acquireDistributedLock(ctx, lockKey, lockToken)
	if err != nil || !acquired {
		return nil, fmt.Errorf("refresh request in progress, please retry")
	}
	defer tm.releaseDistributedLock(ctx, lockKey, lockToken)

	rtKey := fmt.Sprintf("%s%d:%s", rtKeyPrefix, userID, rtHash)
	if e := tm.redis.Del(ctx, rtKey).Err(); e != nil {
		return nil, fmt.Errorf("failed to revoke old RT: %w", e)
	}

	if e := tm.addToBlacklist(ctx, rtHash, time.Duration(tm.config.RefreshExpire)*time.Second); e != nil {
		return nil, fmt.Errorf("failed to add RT to blacklist: %w", e)
	}

	newAT, err := issuer()
	if err != nil {
		return nil, fmt.Errorf("failed to issue new access token: %w", err)
	}

	newRT, newRTHash, err := tm.generateRefreshToken()
	if err != nil {
		return nil, fmt.Errorf("failed to generate new refresh token: %w", err)
	}

	if err := tm.storeRefreshTokenRedis(ctx, userID, newRTHash, data.DeviceID, data.UserAgent); err != nil {
		return nil, fmt.Errorf("failed to store new refresh token: %w", err)
	}
	if err := tm.storeRefreshTokenDBWithRotation(ctx, userID, newRTHash, data.DeviceID, userAgent, ipAddr, rtHash); err != nil {
		return nil, fmt.Errorf("failed to persist new refresh token: %w", err)
	}

	return &TokenPair{
		AccessToken:  newAT,
		RefreshToken: newRT,
		TokenType:    "Bearer",
		ExpiresIn:    tm.config.AccessExpire,
	}, nil
}

func (tm *TokenManager) RevokeRefreshToken(ctx context.Context, userID uint, rtToken string) error {
	rtHash := tm.hashRefreshToken(rtToken)

	rtKey := fmt.Sprintf("%s%d:%s", rtKeyPrefix, userID, rtHash)
	if err := tm.redis.Del(ctx, rtKey).Err(); err != nil {
		return fmt.Errorf("failed to delete RT from Redis: %w", err)
	}

	if err := tm.addToBlacklist(ctx, rtHash, time.Duration(tm.config.RefreshExpire)*time.Second); err != nil {
		return fmt.Errorf("failed to add RT to blacklist: %w", err)
	}

	if err := tm.markRTAsRevoked(userID, rtHash); err != nil {
		return fmt.Errorf("failed to update RT status: %w", err)
	}

	return nil
}

func (tm *TokenManager) RevokeAllUserTokens(ctx context.Context, userID uint, reason string) error {
	var records []db.RefreshTokenRecord
	if err := db.Tx.Where("user_id = ? AND status = ?", userID, "active").Find(&records).Error; err != nil {
		return fmt.Errorf("failed to query active tokens: %w", err)
	}

	if len(records) == 0 {
		return nil
	}

	ttl := time.Duration(tm.config.RefreshExpire) * time.Second
	now := time.Now()
	var errs []error

	for _, record := range records {
		rtKey := fmt.Sprintf("%s%d:%s", rtKeyPrefix, userID, record.RTHash)
		if err := tm.redis.Del(ctx, rtKey).Err(); err != nil {
			errs = append(errs, fmt.Errorf("redis del %s: %w", rtKey, err))
		}

		if err := tm.addToBlacklist(ctx, record.RTHash, ttl); err != nil {
			errs = append(errs, fmt.Errorf("blacklist %s: %w", record.RTHash, err))
		}

		if err := db.Tx.Model(&record).Updates(map[string]any{
			"status":        "revoked",
			"revoked_at":    now,
			"revoke_reason": reason,
		}).Error; err != nil {
			errs = append(errs, fmt.Errorf("db update %s: %w", record.RTHash, err))
		}
	}

	if len(errs) > 0 {
		return fmt.Errorf("revoke all tokens completed with %d errors: %v", len(errs), errs)
	}

	return nil
}

func (tm *TokenManager) generateRefreshToken() (string, string, error) {
	rtBytes := make([]byte, tm.config.RefreshBytes)
	if _, err := rand.Read(rtBytes); err != nil {
		return "", "", fmt.Errorf("failed to generate random bytes: %w", err)
	}

	rtToken := base64.URLEncoding.EncodeToString(rtBytes)
	rtHash := tm.hashRefreshToken(rtToken)

	return rtToken, rtHash, nil
}

func (tm *TokenManager) hashRefreshToken(rtToken string) string {
	hash := sha256.Sum256([]byte(rtToken))
	return hex.EncodeToString(hash[:])
}

func (tm *TokenManager) storeRefreshTokenRedis(ctx context.Context, userID uint, rtHash, deviceID, userAgent string) error {
	rtKey := fmt.Sprintf("%s%d:%s", rtKeyPrefix, userID, rtHash)
	ttl := time.Duration(tm.config.RefreshExpire) * time.Second

	data := map[string]any{
		"user_id":    userID,
		"device_id":  deviceID,
		"user_agent": userAgent,
		"issued_at":  time.Now().Unix(),
		"used_count": 0,
	}

	pipe := tm.redis.Pipeline()
	pipe.HSet(ctx, rtKey, data)
	pipe.Expire(ctx, rtKey, ttl)

	_, err := pipe.Exec(ctx)
	return err
}

func (tm *TokenManager) getRefreshTokenData(ctx context.Context, userID uint, rtHash string) (*refreshTokenData, error) {
	rtKey := fmt.Sprintf("%s%d:%s", rtKeyPrefix, userID, rtHash)

	result, err := tm.redis.HGetAll(ctx, rtKey).Result()
	if err != nil {
		return nil, err
	}

	if len(result) == 0 {
		return nil, fmt.Errorf("refresh token not found")
	}

	return &refreshTokenData{
		UserID:    userID,
		DeviceID:  result["device_id"],
		UserAgent: result["user_agent"],
	}, nil
}

func (tm *TokenManager) storeRefreshTokenDB(userID uint, rtHash, deviceID, userAgent, ipAddr string) error {
	record := db.RefreshTokenRecord{
		UserID:    userID,
		RTHash:    rtHash,
		DeviceID:  deviceID,
		UserAgent: userAgent,
		IPAddress: ipAddr,
		IssuedAt:  time.Now(),
		ExpiresAt: time.Now().Add(time.Duration(tm.config.RefreshExpire) * time.Second),
		Status:    "active",
	}
	return db.Tx.Create(&record).Error
}

func (tm *TokenManager) storeRefreshTokenDBWithRotation(ctx context.Context, userID uint, newRTHash, deviceID, userAgent, ipAddr, oldRTHash string) error {
	return db.Tx.WithContext(ctx).Transaction(func(txn *gorm.DB) error {
		if err := txn.Model(&db.RefreshTokenRecord{}).
			Where("rt_hash = ? AND user_id = ?", oldRTHash, userID).
			Updates(map[string]any{
				"status":       "rotated",
				"last_used_at": time.Now(),
				"used_count":   gorm.Expr("used_count + 1"),
			}).Error; err != nil {
			return err
		}

		record := db.RefreshTokenRecord{
			UserID:      userID,
			RTHash:      newRTHash,
			DeviceID:    deviceID,
			UserAgent:   userAgent,
			IPAddress:   ipAddr,
			IssuedAt:    time.Now(),
			ExpiresAt:   time.Now().Add(time.Duration(tm.config.RefreshExpire) * time.Second),
			RotatedFrom: oldRTHash,
			Status:      "active",
		}
		return txn.Create(&record).Error
	})
}

func (tm *TokenManager) markRTAsRevoked(userID uint, rtHash string) error {
	return db.Tx.Model(&db.RefreshTokenRecord{}).
		Where("rt_hash = ? AND user_id = ?", rtHash, userID).
		Updates(map[string]any{
			"status":     "revoked",
			"revoked_at": time.Now(),
		}).Error
}

func (tm *TokenManager) addToBlacklist(ctx context.Context, rtHash string, ttl time.Duration) error {
	key := fmt.Sprintf("%s%s", rtBlacklistPrefix, rtHash)
	return tm.redis.SetEx(ctx, key, "1", ttl).Err()
}

func (tm *TokenManager) isInBlacklist(ctx context.Context, rtHash string) (bool, error) {
	key := fmt.Sprintf("%s%s", rtBlacklistPrefix, rtHash)
	count, err := tm.redis.Exists(ctx, key).Result()
	return count > 0, err
}

func (tm *TokenManager) acquireDistributedLock(ctx context.Context, key, token string) (bool, error) {
	ttl := time.Duration(tm.config.RefreshLockTTL) * time.Second
	ok, err := tm.redis.SetNX(ctx, key, token, ttl).Result()
	return ok, err
}

func (tm *TokenManager) releaseDistributedLock(ctx context.Context, key, token string) error {
	script := redis.NewScript(`
		if redis.call("get", KEYS[1]) == ARGV[1] then
			return redis.call("del", KEYS[1])
		else
			return 0
		end
	`)
	return script.Run(ctx, tm.redis, []string{key}, token).Err()
}
