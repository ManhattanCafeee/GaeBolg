package db

import (
	"github.com/natholdallas/natools4go/orms"
	"gorm.io/gorm"
)

// Role represents a role.
type Role struct {
	orms.Model[uint]
	Name        string       `gorm:"column:name;size:50;comment:Role name" json:"name"`
	Slug        string       `gorm:"column:slug;size:50;uniqueIndex;comment:Role slug" json:"slug"`
	Description string       `gorm:"column:description;size:255;comment:Description" json:"description"`
	IsSystem    bool         `gorm:"column:is_system;default:false;comment:System-reserved, cannot be deleted" json:"is_system"`
	Permissions []Permission `gorm:"many2many:role_permissions;comment:Permission list" json:"permissions,omitempty"`
}

func ListPermissions(tx *gorm.DB) ([]Permission, error) {
	return orms.QE[Permission](tx).Order("`group` asc, id asc").Find()
}

func ListRoles(tx *gorm.DB) ([]Role, error) {
	return orms.QE[Role](tx).Preload("Permissions").Order("id asc").Find()
}

func GetRole(tx *gorm.DB, id any) (Role, error) {
	return orms.QE[Role](tx).Preload("Permissions").First(id)
}

func GetRoleBySlug(tx *gorm.DB, slug string) (Role, error) {
	return orms.QE[Role](tx).Where("slug = ?", slug).First()
}

func CreateRole(tx *gorm.DB, r *Role) error {
	return orms.Create(tx, r)
}

func UpdateRole(tx *gorm.DB, id any, updates map[string]any) error {
	return orms.UpdatesByID[Role](tx, id, updates)
}

func DeleteRole(tx *gorm.DB, id any) error {
	return orms.Delete[Role](tx, id)
}

func GetPermissionsByIDs(tx *gorm.DB, ids []uint) ([]Permission, error) {
	var perms []Permission
	err := tx.Where("id IN ?", ids).Find(&perms).Error
	return perms, err
}

func ReplaceRolePermissions(tx *gorm.DB, role *Role, permIDs []uint) error {
	var perms []Permission
	if err := tx.First(role).Error; err != nil {
		return err
	}
	if err := tx.Where("id IN ?", permIDs).Find(&perms).Error; err != nil {
		return err
	}
	return tx.Model(role).Association("Permissions").Replace(perms)
}
