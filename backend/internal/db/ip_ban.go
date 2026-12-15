package db

import (
	"time"

	"github.com/natholdallas/natools4go/orms"
)

const (
	IpBanStatusActive  = "active"
	IpBanStatusRevoked = "revoked"
)

// IpBan is an IP ban record.
type IpBan struct {
	orms.Model[uint]
	IP        string     `gorm:"column:ip;type:varchar(45);index:idx_ip_status;comment:Banned IP" json:"ip"`
	Reason    string     `gorm:"column:reason;type:varchar(255);comment:Ban reason" json:"reason"`
	ExpiresAt *time.Time `gorm:"column:expires_at;comment:Expiry time, NULL = permanent ban" json:"expires_at"`
	Status    string     `gorm:"column:status;type:varchar(20);default:active;index:idx_ip_status;comment:Status (active/revoked)" json:"status"`
	CreatedBy uint       `gorm:"column:created_by;comment:Operator user ID, 0 = auto-banned by system" json:"created_by"`
	RevokedBy uint       `gorm:"column:revoked_by;comment:Unban operator user ID" json:"revoked_by"`
	RevokedAt *time.Time `gorm:"column:revoked_at;comment:Unban time" json:"revoked_at"`
}
