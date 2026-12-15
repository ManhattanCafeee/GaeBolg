package root

import (
	"time"

	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/auth"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/db"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/srv/internal"

	"github.com/gofiber/fiber/v3"
	"github.com/natholdallas/natools4go/fext"
	"github.com/natholdallas/natools4go/orms"
)

// ---------- Permission ----------

type PermissionOut struct {
	ID          uint      `json:"id" validate:"required"`
	Name        string    `json:"name" validate:"required"`
	Slug        string    `json:"slug" validate:"required"`
	Group       string    `json:"group" validate:"required"`
	Description string    `json:"description" validate:"required"`
	CreatedAt   time.Time `json:"created_at" validate:"required"`
	UpdatedAt   time.Time `json:"updated_at" validate:"required"`
}

func toPermissionOut(v db.Permission) PermissionOut {
	return PermissionOut{
		ID: v.ID, Name: v.Name, Slug: v.Slug,
		Group: v.Group, Description: v.Description,
		CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt,
	}
}

// @Summary		Permission List
// @Description	Gets all permissions
// @Tags			a-root-role
// @ID				Permission__list
// @Produce		json
// @Security		Bearer
// @Success		200	{array}	PermissionOut
// @Router			/root/api/v1/permission [get]
func ListPermissions(c fiber.Ctx) error {
	perms, err := db.ListPermissions(db.Tx)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Message: "Operation failed", System: err}
	}
	out := make([]PermissionOut, len(perms))
	for i, p := range perms {
		out[i] = toPermissionOut(p)
	}
	return c.JSON(out)
}

// ---------- Role ----------

type RoleOut struct {
	ID          uint            `json:"id" validate:"required"`
	Name        string          `json:"name" validate:"required"`
	Slug        string          `json:"slug" validate:"required"`
	Description string          `json:"description" validate:"required"`
	IsSystem    bool            `json:"is_system" validate:"required"`
	Permissions []PermissionOut `json:"permissions,omitempty"`
	CreatedAt   time.Time       `json:"created_at" validate:"required"`
	UpdatedAt   time.Time       `json:"updated_at" validate:"required"`
}

type RoleIn struct {
	Name        string `json:"name" validate:"required,min=1,max=50"`
	Slug        string `json:"slug" validate:"required,min=1,max=50"`
	Description string `json:"description" validate:"max=255"`
	Permissions []uint `json:"permissions"` // permission IDs
}

func toRoleOut(v db.Role) RoleOut {
	perms := make([]PermissionOut, len(v.Permissions))
	for i, p := range v.Permissions {
		perms[i] = toPermissionOut(p)
	}
	return RoleOut{
		ID: v.ID, Name: v.Name, Slug: v.Slug,
		Description: v.Description, IsSystem: v.IsSystem,
		Permissions: perms,
		CreatedAt:   v.CreatedAt, UpdatedAt: v.UpdatedAt,
	}
}

func mapRoles(roles []db.Role) []RoleOut {
	out := make([]RoleOut, len(roles))
	for i, r := range roles {
		out[i] = toRoleOut(r)
	}
	return out
}

// @Summary		Role List
// @Description	Gets all roles (with permissions)
// @Tags			a-root-role
// @ID				Role__list
// @Produce		json
// @Security		Bearer
// @Success		200	{array}	RoleOut
// @Router			/root/api/v1/role [get]
func ListRoles(c fiber.Ctx) error {
	roles, err := db.ListRoles(db.Tx)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Message: "Operation failed", System: err}
	}
	return c.JSON(mapRoles(roles))
}

// @Summary		Get Role
// @Description	Gets a role by ID (with permissions)
// @Tags			a-root-role
// @ID				Role__get
// @Produce		json
// @Param			id	path	int	true	"Role ID"
// @Security		Bearer
// @Success		200	{object}	RoleOut
// @Failure		404	{object}	fext.Fail
// @Router			/root/api/v1/role/{id} [get]
func GetRole(c fiber.Ctx) error {
	role, err := db.GetRole(db.Tx, c.Params("id"))
	if err != nil {
		return &fext.Fail{Status: fiber.StatusNotFound, Code: internal.RecordNotFound, Message: "Record not found"}
	}
	return c.JSON(toRoleOut(role))
}

// @Summary		Create Role
// @Description	Creates a new role
// @Tags			a-root-role
// @ID				Role__create
// @Accept			json
// @Produce		json
// @Param			data	body	RoleIn	true	"Role info"
// @Security		Bearer
// @Success		201	{object}	RoleOut
// @Failure		400	{object}	fext.Fail
// @Router			/root/api/v1/role [post]
func CreateRole(c fiber.Ctx) error {
	d, err := fext.BodyVarser[RoleIn](c)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: err.Error()}
	}

	if _, err := db.GetRoleBySlug(db.Tx, d.Slug); err == nil {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: "Role slug already exists"}
	}

	role := db.Role{
		Name:        d.Name,
		Slug:        d.Slug,
		Description: d.Description,
	}
	if err := orms.Create(db.Tx, &role); err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.CreateFailed, Message: "Create failed", System: err}
	}

	if d.Permissions != nil {
		var perms []db.Permission
		db.Tx.Where("id IN ?", d.Permissions).Find(&perms)
		db.Tx.Model(&role).Association("Permissions").Replace(perms)
		role.Permissions = perms
	}

	fext.Status(c, fiber.StatusCreated)
	return c.JSON(toRoleOut(role))
}

// @Summary		Update Role
// @Description	Updates role info (including permission associations)
// @Tags			a-root-role
// @ID				Role__update
// @Accept			json
// @Produce		json
// @Param			id		path	int		true	"Role ID"
// @Param			data	body	RoleIn	true	"Role info"
// @Security		Bearer
// @Success		200	{object}	RoleOut
// @Failure		400	{object}	fext.Fail
// @Failure		404	{object}	fext.Fail
// @Router			/root/api/v1/role/{id} [put]
func UpdateRole(c fiber.Ctx) error {
	role, err := db.GetRole(db.Tx, c.Params("id"))
	if err != nil {
		return &fext.Fail{Status: fiber.StatusNotFound, Code: internal.RecordNotFound, Message: "Record not found"}
	}
	if role.IsSystem {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.OperationFailed, Message: "System roles cannot be modified"}
	}

	d, err := fext.BodyVarser[RoleIn](c)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: err.Error()}
	}

	if existing, err := db.GetRoleBySlug(db.Tx, d.Slug); err == nil && existing.ID != role.ID {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: "Role slug already exists"}
	}

	if err := orms.UpdatesByID[db.Role](db.Tx, role.ID, map[string]any{
		"name":        d.Name,
		"slug":        d.Slug,
		"description": d.Description,
	}); err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.UpdateFailed, Message: "Update failed", System: err}
	}

	oldSlug := role.Slug

	if d.Permissions != nil {
		var perms []db.Permission
		db.Tx.Where("id IN ?", d.Permissions).Find(&perms)
		db.Tx.Model(&role).Association("Permissions").Replace(perms)
		role.Permissions = perms
	} else {
		db.Tx.Model(&role).Preload("Permissions").Find(&role)
	}

	auth.EvictPermCache(oldSlug)
	if d.Slug != oldSlug {
		auth.EvictPermCache(d.Slug)
	}

	return c.JSON(toRoleOut(role))
}

// @Summary		Delete Role
// @Description	Deletes the specified role
// @Tags			a-root-role
// @ID				Role__remove
// @Security		Bearer
// @Success		200	{object}	map[string]string
// @Failure		400	{object}	fext.Fail
// @Failure		404	{object}	fext.Fail
// @Param			id	path	int	true	"Role ID"
// @Router			/root/api/v1/role/{id} [delete]
func DeleteRole(c fiber.Ctx) error {
	role, err := db.GetRole(db.Tx, c.Params("id"))
	if err != nil {
		return &fext.Fail{Status: fiber.StatusNotFound, Code: internal.RecordNotFound, Message: "Record not found"}
	}
	if role.IsSystem {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.OperationFailed, Message: "System roles cannot be deleted"}
	}

	slug := role.Slug

	// Remove all associations
	db.Tx.Model(&role).Association("Permissions").Clear()

	if err := orms.Delete[db.Role](db.Tx, role.ID); err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.RemoveFailed, Message: "Delete failed", System: err}
	}

	auth.EvictPermCache(slug)
	return c.JSON(map[string]string{"message": "ok"})
}
