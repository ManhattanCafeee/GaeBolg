package db

import (
	"log"

	"gorm.io/gorm"
)

const (
	roleSlugSuperAdmin = "super_admin"
	roleSlugAdmin      = "admin"
)

// SeedRBAC creates the default permissions and roles if they don't exist.
// It is idempotent and safe to call on every startup.
func SeedRBAC() {
	SeedPermissions(Tx)
	SeedRoles(Tx)
	CleanSeededWildcards(Tx)
	assignSuperAdmin(Tx)
}

// SeedPermissions creates the standard permission set.
// Only inserts permissions that don't already exist — does not overwrite.
func SeedPermissions(tx *gorm.DB) {
	for _, d := range seedPermDefs() {
		p := Permission{Name: d.Name, Slug: d.Slug, Group: d.Group, Description: d.Description}
		var existing Permission
		if err := tx.Where("slug = ?", p.Slug).First(&existing).Error; err != nil {
			if err := tx.Create(&p).Error; err != nil {
				log.Printf("[seed] failed to create permission %s: %v", p.Slug, err)
			}
		}
	}
}

type seedPermDef struct {
	Name, Slug, Group, Description string
}

func seedPermDefs() []seedPermDef {
	return []seedPermDef{
		// admin
		{Name: "View Admins", Slug: "admin.view", Group: "admin", Description: "View admin list and details"},
		{Name: "Create Admin", Slug: "admin.create", Group: "admin", Description: "Create admin"},
		{Name: "Edit Admin", Slug: "admin.update", Group: "admin", Description: "Edit admin info"},
		{Name: "Delete Admin", Slug: "admin.delete", Group: "admin", Description: "Delete admin"},
		{Name: "View User Roles", Slug: "admin.role.view", Group: "admin", Description: "View roles assigned to users"},

		// role
		{Name: "View Roles", Slug: "role.view", Group: "role", Description: "View role list and details"},
		{Name: "Create Role", Slug: "role.create", Group: "role", Description: "Create role"},
		{Name: "Edit Role", Slug: "role.update", Group: "role", Description: "Edit role info and permissions"},
		{Name: "Delete Role", Slug: "role.delete", Group: "role", Description: "Delete role"},

		// ipban
		{Name: "View Banned IPs", Slug: "ipban.view", Group: "ipban", Description: "View IP ban list"},
		{Name: "Manage Banned IPs", Slug: "ipban.manage", Group: "ipban", Description: "Ban and unban IPs"},

		// store
		{Name: "View Stores", Slug: "store.view", Group: "store", Description: "View store list and details"},
		{Name: "Create Store", Slug: "store.create", Group: "store", Description: "Create store"},
		{Name: "Edit Store", Slug: "store.update", Group: "store", Description: "Edit store info"},
		{Name: "Delete Store", Slug: "store.delete", Group: "store", Description: "Delete store"},
		{Name: "Toggle Store Status", Slug: "store.status", Group: "store", Description: "Enable/disable store"},

		// media
		{Name: "Upload Media", Slug: "media.upload", Group: "media", Description: "Upload images and videos"},
		{Name: "Manage Media", Slug: "media.manage", Group: "media", Description: "View and delete media files"},

		// xhs
		{Name: "View Xiaohongshu Apps", Slug: "xhs.view", Group: "xhs", Description: "View Xiaohongshu shops and sync checkpoints"},
		{Name: "Manage Xiaohongshu OAuth", Slug: "xhs.manage", Group: "xhs", Description: "Authorize and refresh Xiaohongshu shop tokens"},
		{Name: "Trigger Xiaohongshu Sync", Slug: "xhs.sync", Group: "xhs", Description: "Trigger manual sync backfill and DWS rebuild"},

		// revenue_cfg
		{Name: "View Revenue Config", Slug: "revenue_cfg.view", Group: "revenue_cfg", Description: "View SKU mappings, refund reasons, and monthly targets"},
		{Name: "Manage Revenue Config", Slug: "revenue_cfg.manage", Group: "revenue_cfg", Description: "Maintain SKU mappings, refund reasons, and monthly targets"},

		// open_client
		{Name: "View Open API Clients", Slug: "open_client.view", Group: "open_client", Description: "View external Open API client credentials"},
		{Name: "Manage Open API Clients", Slug: "open_client.manage", Group: "open_client", Description: "Create, rotate, and disable external Open API clients"},
	}
}

// SeedRoles creates the default roles and assigns their permissions.
func SeedRoles(tx *gorm.DB) {
	roles := []struct {
		role  Role
		perms []string
	}{
		{
			role:  Role{Name: "Super Admin", Slug: roleSlugSuperAdmin, Description: "System super admin with all permissions", IsSystem: true},
			perms: nil, // super_admin bypasses all checks in middleware
		},
		{
			role: Role{Name: "Admin", Slug: roleSlugAdmin, Description: "Backend admin who manages system users/roles/stores/media etc.", IsSystem: true},
			perms: []string{
				"admin.view", "admin.create", "admin.update", "admin.delete", "admin.role.view",
				"role.view", "role.create", "role.update", "role.delete", "ipban.view", "ipban.manage",
				"store.view", "store.create", "store.update", "store.delete", "store.status",
				"media.upload", "media.manage",
				"xhs.view", "xhs.manage", "xhs.sync",
				"revenue_cfg.view", "revenue_cfg.manage",
				"open_client.view", "open_client.manage",
			},
		},
	}

	for _, r := range roles {
		seedRole(tx, &r.role, r.perms)
	}
}

func seedRole(tx *gorm.DB, r *Role, permSlugs []string) {
	var existing Role
	if err := tx.Where("slug = ?", r.Slug).First(&existing).Error; err != nil {
		if err := tx.Create(r).Error; err != nil {
			log.Printf("[seed] failed to create role %s: %v", r.Slug, err)
			return
		}
		existing = *r
	} else if !existing.IsSystem {
		return // non-system role already exists → do not overwrite
	}
	// System role already exists → update permissions (keep in sync with seed definitions)
	if len(permSlugs) > 0 {
		var perms []Permission
		tx.Where("slug IN ?", permSlugs).Find(&perms)
		tx.Model(&existing).Association("Permissions").Replace(perms)
	}
}

func seedPermissionSlugs() []string {
	defs := seedPermDefs()
	slugs := make([]string, len(defs))
	for i, d := range defs {
		slugs[i] = d.Slug
	}
	return slugs
}

// CleanSeededWildcards removes old wildcard permissions that are no longer
// in the current seed list, after roles have been updated by SeedRoles.
func CleanSeededWildcards(tx *gorm.DB) {
	currentSlugs := seedPermissionSlugs()
	tx.Exec("DELETE rp FROM role_permissions rp JOIN permissions p ON rp.permission_id = p.id WHERE p.slug LIKE '%.*' AND p.slug NOT IN ?", currentSlugs)
	tx.Where("slug LIKE '%.*' AND slug NOT IN ?", currentSlugs).Delete(&Permission{})
}

// ensureDefaultAdmin creates the default admin (admin/123456) on an empty database. It is idempotent.
// A cloned template database can be signed into without manually creating an account; change the password after the first sign-in.
func ensureDefaultAdmin() {
	var count int64
	Tx.Model(&SysUser{}).Count(&count)
	if count > 0 {
		return
	}
	user := SysUser{
		Username: "admin",
		Password: "123456",
		Name:     "System Administrator",
		UserType: SysUserTypeAdmin,
		Status:   SysUserStatusNormal,
	}
	if err := Tx.Create(&user).Error; err != nil {
		log.Printf("[seed] create default admin failed: %v", err)
		return
	}
	var role Role
	if err := Tx.Where("slug = ?", roleSlugSuperAdmin).First(&role).Error; err != nil {
		return
	}
	if err := Tx.Create(&ModelHasRoles{
		RoleID:    role.ID,
		ModelType: ModelTypeSysUser,
		ModelID:   user.ID,
	}).Error; err != nil {
		log.Printf("[seed] assign default admin role failed: %v", err)
	}
}

func assignSuperAdmin(tx *gorm.DB) {
	var role Role
	if err := tx.Where("slug = ?", roleSlugSuperAdmin).First(&role).Error; err != nil {
		return
	}
	var user SysUser
	if err := tx.Where("id = ?", 1).First(&user).Error; err != nil {
		return
	}

	var count int64
	tx.Model(&ModelHasRoles{}).
		Where("model_type = ? AND model_id = ? AND role_id = ?", ModelTypeSysUser, user.ID, role.ID).
		Count(&count)
	if count > 0 {
		return
	}

	tx.Create(&ModelHasRoles{
		RoleID:    role.ID,
		ModelType: ModelTypeSysUser,
		ModelID:   user.ID,
	})
}
