package db

import (
	"time"

	"github.com/natholdallas/natools4go/orms"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	ChannelXHS         = "xhs"
	ChannelPrivateSite = "private_site"
)

type ChannelAppStatus string

const (
	ChannelAppStatusActive  ChannelAppStatus = "active"
	ChannelAppStatusExpired ChannelAppStatus = "expired"
	ChannelAppStatusRevoked ChannelAppStatus = "revoked"
)

// ChannelApp stores OAuth2 authorization credentials for a channel merchant shop.
type ChannelApp struct {
	orms.Model[uint]
	Channel               string           `gorm:"column:channel;size:32;not null;uniqueIndex:uk_channel_seller;comment:Channel identifier" json:"channel"`
	SellerID              string           `gorm:"column:seller_id;size:64;not null;uniqueIndex:uk_channel_seller;comment:External merchant seller ID" json:"seller_id"`
	SellerName            string           `gorm:"column:seller_name;size:128;comment:External merchant shop name" json:"seller_name"`
	AppID                 string           `gorm:"column:app_id;size:64;not null;comment:Platform application ID" json:"app_id"`
	AccessTokenEnc        string           `gorm:"column:access_token;type:text;comment:Encrypted OAuth2 access token" json:"-"`
	AccessTokenExpiresAt  time.Time        `gorm:"column:access_token_expires_at;type:datetime(3);comment:Access token expiry timestamp" json:"access_token_expires_at"`
	RefreshTokenEnc       string           `gorm:"column:refresh_token;type:text;comment:Encrypted OAuth2 refresh token" json:"-"`
	RefreshTokenExpiresAt time.Time        `gorm:"column:refresh_token_expires_at;type:datetime(3);comment:Refresh token expiry timestamp" json:"refresh_token_expires_at"`
	Status                ChannelAppStatus `gorm:"column:status;size:20;not null;default:active;comment:Authorization status" json:"status"`
	LastRefreshAt         *time.Time       `gorm:"column:last_refresh_at;type:datetime(3);comment:Last successful token refresh time" json:"last_refresh_at"`
	LastError             string           `gorm:"column:last_error;type:text;comment:Last token refresh or auth error" json:"last_error"`
}

func (ChannelApp) TableName() string {
	return "channel_apps"
}

func GetChannelAppBySeller(tx *gorm.DB, channel, sellerID string) (ChannelApp, error) {
	var rec ChannelApp
	err := tx.Where("channel = ? AND seller_id = ?", channel, sellerID).First(&rec).Error
	return rec, err
}

func ListActiveChannelApps(tx *gorm.DB, channel string) ([]ChannelApp, error) {
	var list []ChannelApp
	q := tx.Where("status = ?", ChannelAppStatusActive)
	if channel != "" {
		q = q.Where("channel = ?", channel)
	}
	err := q.Order("id asc").Find(&list).Error
	return list, err
}

func ListChannelApps(tx *gorm.DB, channel string) ([]ChannelApp, error) {
	var list []ChannelApp
	q := tx.Model(&ChannelApp{})
	if channel != "" {
		q = q.Where("channel = ?", channel)
	}
	err := q.Order("id asc").Find(&list).Error
	return list, err
}

func UpsertChannelApp(tx *gorm.DB, rec *ChannelApp) error {
	return tx.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "channel"}, {Name: "seller_id"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"seller_name",
			"app_id",
			"access_token",
			"access_token_expires_at",
			"refresh_token",
			"refresh_token_expires_at",
			"status",
			"last_refresh_at",
			"last_error",
			"updated_at",
		}),
	}).Create(rec).Error
}

func MarkChannelAppStatus(tx *gorm.DB, channel, sellerID string, status ChannelAppStatus, lastErr string) error {
	return tx.Model(&ChannelApp{}).
		Where("channel = ? AND seller_id = ?", channel, sellerID).
		Updates(map[string]any{
			"status":     status,
			"last_error": lastErr,
		}).Error
}
