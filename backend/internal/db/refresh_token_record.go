package db

import (
	"time"

	"github.com/natholdallas/natools4go/orms"
)

type RefreshTokenRecord struct {
	orms.Model[uint]
	UserID       uint       `gorm:"column:user_id;index:idx_user_active,type:hash;comment:User ID"`
	RTHash       string     `gorm:"column:rt_hash;type:varchar(64);uniqueIndex;comment:Token Hash (SHA256)"`
	DeviceID     string     `gorm:"column:device_id;type:varchar(256);comment:Device ID"`
	IssuedAt     time.Time  `gorm:"column:issued_at;comment:Issued at"`
	ExpiresAt    time.Time  `gorm:"column:expires_at;index:idx_expires,type:hash;comment:Expiry time"`
	UsedCount    int        `gorm:"column:used_count;default:0;comment:Usage count"`
	LastUsedAt   *time.Time `gorm:"column:last_used_at;comment:Last used at"`
	RotatedFrom  string     `gorm:"column:rotated_from;type:varchar(64);comment:Rotation source (previous refresh token hash)"`
	Status       string     `gorm:"column:status;type:varchar(20);default:active;index:idx_status,type:hash;comment:Status (active/rotated/revoked)"`
	IPAddress    string     `gorm:"column:ip_address;type:varchar(45);comment:Request IP address"`
	UserAgent    string     `gorm:"column:user_agent;type:text;comment:User agent info"`
	RevokedAt    *time.Time `gorm:"column:revoked_at;comment:Revoked at"`
	RevokeReason string     `gorm:"column:revoke_reason;type:varchar(255);comment:Revoke reason"`
}
