// Package store implements GORM and Redis adapters for Xiaohongshu token storage,
// distributed locking, and idempotent DWD ingestion persistence.
package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/auth"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/client/xhs"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/db"

	"gorm.io/gorm"
)

// DBTokenStore persists Xiaohongshu OAuth2 tokens in channel_apps with AES-256-GCM encryption at rest.
type DBTokenStore struct {
	tx      *gorm.DB
	channel string
	encKey  []byte
}

// NewDBTokenStore creates a DBTokenStore using encSecret to derive a 32-byte AES-256 key.
func NewDBTokenStore(tx *gorm.DB, channel, encSecret string) *DBTokenStore {
	return &DBTokenStore{
		tx:      tx,
		channel: channel,
		encKey:  auth.DeriveKey(encSecret),
	}
}

func (s *DBTokenStore) GetToken(ctx context.Context, sellerID string) (*xhs.TokenRecord, error) {
	rec, err := db.GetChannelAppBySeller(s.tx.WithContext(ctx), s.channel, sellerID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, xhs.ErrTokenNotFound
		}
		return nil, err
	}
	return s.toTokenRecord(&rec)
}

func (s *DBTokenStore) SaveToken(ctx context.Context, rec *xhs.TokenRecord) error {
	atEnc, err := auth.EncryptString(rec.AccessToken, s.encKey)
	if err != nil {
		return fmt.Errorf("encrypt xhs access token: %w", err)
	}
	rtEnc, err := auth.EncryptString(rec.RefreshToken, s.encKey)
	if err != nil {
		return fmt.Errorf("encrypt xhs refresh token: %w", err)
	}
	status := db.ChannelAppStatus(rec.Status)
	if status == "" {
		status = db.ChannelAppStatusActive
	}
	model := &db.ChannelApp{
		Channel:               s.channel,
		SellerID:              rec.SellerID,
		SellerName:            rec.SellerName,
		AppID:                 rec.AppID,
		AccessTokenEnc:        atEnc,
		AccessTokenExpiresAt:  rec.AccessTokenExpiresAt,
		RefreshTokenEnc:       rtEnc,
		RefreshTokenExpiresAt: rec.RefreshTokenExpiresAt,
		Status:                status,
		LastRefreshAt:         rec.LastRefreshAt,
		LastError:             "",
	}
	return db.UpsertChannelApp(s.tx.WithContext(ctx), model)
}

func (s *DBTokenStore) MarkStatus(ctx context.Context, sellerID, status, errMsg string) error {
	return db.MarkChannelAppStatus(s.tx.WithContext(ctx), s.channel, sellerID, db.ChannelAppStatus(status), errMsg)
}

func (s *DBTokenStore) ListActiveTokens(ctx context.Context) ([]xhs.TokenRecord, error) {
	apps, err := db.ListActiveChannelApps(s.tx.WithContext(ctx), s.channel)
	if err != nil {
		return nil, err
	}
	out := make([]xhs.TokenRecord, 0, len(apps))
	for i := range apps {
		tr, derr := s.toTokenRecord(&apps[i])
		if derr != nil {
			return nil, fmt.Errorf("decrypt token for seller=%s: %w", apps[i].SellerID, derr)
		}
		out = append(out, *tr)
	}
	return out, nil
}

func (s *DBTokenStore) toTokenRecord(m *db.ChannelApp) (*xhs.TokenRecord, error) {
	var at, rt string
	var err error
	if m.AccessTokenEnc != "" {
		at, err = auth.DecryptString(m.AccessTokenEnc, s.encKey)
		if err != nil {
			return nil, err
		}
	}
	if m.RefreshTokenEnc != "" {
		rt, err = auth.DecryptString(m.RefreshTokenEnc, s.encKey)
		if err != nil {
			return nil, err
		}
	}
	return &xhs.TokenRecord{
		SellerID:              m.SellerID,
		SellerName:            m.SellerName,
		AppID:                 m.AppID,
		AccessToken:           at,
		AccessTokenExpiresAt:  m.AccessTokenExpiresAt,
		RefreshToken:          rt,
		RefreshTokenExpiresAt: m.RefreshTokenExpiresAt,
		Status:                string(m.Status),
		LastRefreshAt:         m.LastRefreshAt,
	}, nil
}
