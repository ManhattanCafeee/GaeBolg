// Package db — SysUser model definitions
package db

import (
	"github.com/natholdallas/natools4go/orms"
	"gorm.io/gorm"
)

type SysUserStatus string

const (
	SysUserStatusNormal   SysUserStatus = "normal"
	SysUserStatusDisabled SysUserStatus = "disabled"
)

type SysUserType string

const (
	SysUserTypeAdmin    SysUserType = "admin"
	SysUserTypeStaff    SysUserType = "staff"
	SysUserTypeSupplier SysUserType = "supplier"
)

// SysUser is the unified system user table (admin + staff + supplier).
type SysUser struct {
	orms.Model[uint]
	Username   string        `gorm:"column:username;size:50;uniqueIndex;comment:Username" json:"username"`
	Password   string        `gorm:"column:password;size:255;comment:Password (bcrypt)" json:"-"`
	Name       string        `gorm:"column:name;size:50;comment:Display name" json:"name"`
	Phone      string        `gorm:"column:phone;size:50;comment:Contact phone" json:"phone"`
	Status     SysUserStatus `gorm:"column:status;size:20;default:normal;comment:Status" json:"status"`
	UserType   SysUserType   `gorm:"column:user_type;size:20;default:admin;comment:User type" json:"user_type"`
	SupplierID *uint         `gorm:"column:supplier_id;index;comment:Supplier ID (supplier type only)" json:"supplier_id"`
	StoreID    uint          `gorm:"column:store_id;default:0;comment:Store ID (0 = all stores)" json:"store_id"`
	Stores     []Store       `gorm:"many2many:user_stores;joinForeignKey:UserID;joinReferences:StoreID" json:"stores,omitempty"`
	LastLogin  int64         `gorm:"column:last_login;comment:Last sign-in time" json:"last_login"`
	LastIP     string        `gorm:"column:last_ip;type:varchar(255);not null;default:'';comment:Sign-in IP" json:"last_ip"`
	WxOpenid   *string       `gorm:"column:wx_openid;size:64;uniqueIndex;comment:WeChat OpenID" json:"wx_openid,omitempty"`
	AvatarUrl  *string       `gorm:"column:avatar_url;size:2048;comment:Avatar URL" json:"avatar_url,omitempty"`
	WxNickname *string       `gorm:"column:wx_nickname;size:100;comment:WeChat nickname" json:"wx_nickname,omitempty"`
	Remark     string        `gorm:"column:remark;type:varchar(255);not null;default:'';comment:Remark" json:"remark"`
}

func (u *SysUser) BeforeSave(tx *gorm.DB) error {
	if u.Name == "" {
		u.Name = u.Username
	}
	if u.Password != "" && !isBcrypt(u.Password) {
		hashed, err := HashPassword(u.Password)
		if err != nil {
			return err
		}
		u.Password = hashed
	}
	return nil
}
