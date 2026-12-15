package root

import (
	"time"

	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/auth"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/db"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/srv/internal"

	"github.com/gofiber/fiber/v3"
	"github.com/natholdallas/natools4go/fext"
	"github.com/natholdallas/natools4go/orms"
	"gorm.io/gorm"
)

type AdminIn struct {
	Username   string           `json:"username" validate:"required,min=4,max=20"`
	Password   string           `json:"password" validate:"omitempty,min=4,max=20"`
	Roles      []uint           `json:"roles"`
	StoreIDs   []uint           `json:"store_ids"`
	SupplierID *uint            `json:"supplier_id"`
	Name       string           `json:"name"`
	Phone      string           `json:"phone"`
	Status     db.SysUserStatus `json:"status"`
	Remark     string           `json:"remark"`
	WxOpenid   *string          `json:"wx_openid"`
}

type AdminOut struct {
	ID         uint             `json:"id" validate:"required"`
	Username   string           `json:"username" validate:"required"`
	Name       string           `json:"name" validate:"required"`
	Phone      string           `json:"phone" validate:"required"`
	Status     db.SysUserStatus `json:"status" validate:"required"`
	StoreIDs   []uint           `json:"store_ids,omitempty"`
	SupplierID *uint            `json:"supplier_id"`
	LastLogin  int64            `json:"last_login" validate:"required"`
	LastIP     string           `json:"last_ip" validate:"required"`
	Remark     string           `json:"remark" validate:"required"`
	WxOpenid   *string          `json:"wx_openid,omitempty"`
	Roles      []RoleOut        `json:"roles,omitempty"`
	CreatedAt  time.Time        `json:"created_at" validate:"required"`
	UpdatedAt  time.Time        `json:"updated_at" validate:"required"`
}

func toUserOut(v db.SysUser, tx *gorm.DB) AdminOut {
	storeIDs, _ := v.GetStoreIDs(tx)
	return AdminOut{
		ID: v.ID, Username: v.Username, Name: v.Name,
		Phone:      v.Phone,
		Status:     v.Status,
		StoreIDs:   storeIDs,
		SupplierID: v.SupplierID,
		LastLogin:  v.LastLogin,
		LastIP:     v.LastIP,
		Remark:     v.Remark,
		WxOpenid:   v.WxOpenid,
		CreatedAt:  v.CreatedAt, UpdatedAt: v.UpdatedAt,
	}
}

func toUserOutWithRoles(v db.SysUser) AdminOut {
	out := toUserOut(v, db.Tx)
	roles, err := v.GetRoles(db.Tx)
	if err == nil {
		out.Roles = mapRoles(roles)
	}
	return out
}

func toUserOutFiltered(v db.SysUser, claims *auth.CustomClaims) AdminOut {
	out := toUserOut(v, db.Tx)
	if auth.HasAnyPermission(claimsRoles(claims), "admin.role.view") {
		roles, err := v.GetRoles(db.Tx)
		if err == nil {
			out.Roles = mapRoles(roles)
		}
	}
	return out
}

// @Summary		User List
// @Description	Paginated user list (with roles)
// @Tags			a-root-admin
// @ID				Admin__list
// @Produce		json
// @Param			page	query	int	false	"Page number"	default(1)
// @Param			size	query	int	false	"Page size"	default(20)
// @Security		Bearer
// @Success		200	{object}	orms.Page[AdminOut]
// @Failure		500	{object}	fext.Fail
// @Router			/root/api/v1/sys-user [get]
func ListAdmins(c fiber.Ctx) error {
	pgn, err := fext.QueryVarser[orms.Pagination](c)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: "Invalid request data", System: err}
	}
	page, err := db.SearchSysUsers(db.Tx, pgn)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, System: err}
	}

	claims := sjwt.Claims(c)
	showRoles := auth.HasAnyPermission(claimsRoles(claims), "admin.role.view")

	out := make([]AdminOut, len(page.Content))
	if showRoles {
		ids := make([]uint, len(page.Content))
		for i, user := range page.Content {
			ids[i] = user.ID
		}
		roleMap := db.BatchModelRoles(db.Tx, "sys_user", ids)
		for i, user := range page.Content {
			out[i] = toUserOut(user, db.Tx)
			if roles, ok := roleMap[user.ID]; ok && len(roles) > 0 {
				out[i].Roles = mapRoles(roles)
			}
		}
	} else {
		for i, user := range page.Content {
			out[i] = toUserOut(user, db.Tx)
		}
	}
	return c.JSON(orms.Page[AdminOut]{
		Total:   page.Total,
		Page:    page.Page,
		Content: out,
	})
}

// @Summary		Get User
// @Description	Gets a user by ID (with roles)
// @Tags			a-root-admin
// @ID				Admin__get
// @Produce		json
// @Param			id	path	int	true	"User ID"
// @Security		Bearer
// @Success		200	{object}	AdminOut
// @Failure		404	{object}	fext.Fail
// @Router			/root/api/v1/sys-user/{id} [get]
func GetAdmin(c fiber.Ctx) error {
	user, err := db.GetSysUser(db.Tx, c.Params("id"))
	switch {
	case err == nil:
		return c.JSON(toUserOutFiltered(user, sjwt.Claims(c)))
	case err == gorm.ErrRecordNotFound:
		return &fext.Fail{Status: fiber.StatusNotFound, Code: internal.RecordNotFound, Message: "Record not found"}
	default:
		return &fext.Fail{Status: fiber.StatusInternalServerError, Message: "Operation failed", System: err}
	}
}

// @Summary		Create User
// @Description	Creates a new user
// @Tags			a-root-admin
// @ID				Admin__create
// @Accept			json
// @Produce		json
// @Param			data	body	AdminIn	true	"User info"
// @Security		Bearer
// @Success		201	{object}	AdminOut
// @Failure		400	{object}	fext.Fail
// @Router			/root/api/v1/sys-user [post]
func CreateAdmin(c fiber.Ctx) error {
	d, err := fext.BodyVarser[AdminIn](c)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: err.Error()}
	}
	if d.Password == "" {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: "Password must not be empty"}
	}
	status := d.Status
	if status == "" {
		status = db.SysUserStatusNormal
	}
	user := db.SysUser{
		Username: d.Username, Password: d.Password,
		Name: d.Name, Phone: d.Phone,
		Status: status, SupplierID: d.SupplierID, Remark: d.Remark,
		WxOpenid: d.WxOpenid,
	}
	if err := orms.Create(db.Tx, &user); err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.CreateFailed, Message: "Create failed", System: err}
	}

	if len(d.StoreIDs) > 0 {
		if err := user.SetStoreIDs(db.Tx, d.StoreIDs); err != nil {
			return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.OperationFailed, Message: "Operation failed", System: err}
		}
	}

	if d.Roles != nil {
		if err := user.SetRoles(db.Tx, d.Roles); err != nil {
			return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.OperationFailed, Message: "Operation failed", System: err}
		}
	}

	fext.Status(c, fiber.StatusCreated)
	return c.JSON(toUserOutWithRoles(user))
}

// @Summary		Update User
// @Description	Updates user info (including role associations)
// @Tags			a-root-admin
// @ID				Admin__update
// @Accept			json
// @Produce		json
// @Param			id		path	int		true	"User ID"
// @Param			data	body	AdminIn	true	"User info"
// @Security		Bearer
// @Success		200	{object}	AdminOut
// @Failure		404	{object}	fext.Fail
// @Router			/root/api/v1/sys-user/{id} [put]
func UpdateAdmin(c fiber.Ctx) error {
	d, err := fext.BodyVarser[AdminIn](c)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: err.Error()}
	}
	status := d.Status
	if status == "" {
		status = db.SysUserStatusNormal
	}
	vals := map[string]any{
		"username":    d.Username,
		"name":        d.Name,
		"phone":       d.Phone,
		"status":      status,
		"supplier_id": d.SupplierID,
		"remark":      d.Remark,
		"wx_openid":   d.WxOpenid,
	}
	if d.Password != "" {
		if len(d.Password) > 72 {
			return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: "Password must not exceed 72 bytes"}
		}
		hashed, err := db.HashPassword(d.Password)
		if err != nil {
			return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.UpdateFailed, Message: "Password encryption failed", System: err}
		}
		vals["password"] = hashed
	}
	if err := orms.UpdatesByID[db.SysUser](db.Tx, c.Params("id"), vals); err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.UpdateFailed, Message: "Update failed", System: err}
	}
	user, err := db.GetSysUser(db.Tx, c.Params("id"))
	if err != nil {
		return &fext.Fail{Status: fiber.StatusNotFound, Code: internal.RecordNotFound, Message: "Record not found"}
	}

	if err := user.SetStoreIDs(db.Tx, d.StoreIDs); err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.OperationFailed, Message: "Operation failed", System: err}
	}

	if d.Roles != nil {
		if err := user.SetRoles(db.Tx, d.Roles); err != nil {
			return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.OperationFailed, Message: "Operation failed", System: err}
		}
	}

	return c.JSON(toUserOutWithRoles(user))
}

// @Summary		Delete User
// @Description	Deletes the specified user
// @Tags			a-root-admin
// @ID				Admin__remove
// @Security		Bearer
// @Success		200	{object}	map[string]string
// @Failure		404	{object}	fext.Fail
// @Param			id	path	int	true	"User ID"
// @Router			/root/api/v1/sys-user/{id} [delete]
func DeleteAdmin(c fiber.Ctx) error {
	id := c.Params("id")
	if _, err := db.GetSysUser(db.Tx, id); err != nil {
		return &fext.Fail{Status: fiber.StatusNotFound, Code: internal.RecordNotFound, Message: "Record not found"}
	}
	err := db.Tx.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("model_type = ? AND model_id = ?", db.ModelTypeSysUser, id).Delete(&db.ModelHasRoles{}).Error; err != nil {
			return err
		}
		if err := tx.Where("user_id = ?", id).Delete(&db.UserStore{}).Error; err != nil {
			return err
		}
		if err := tx.Where("user_id = ?", id).Delete(&db.RefreshTokenRecord{}).Error; err != nil {
			return err
		}
		return orms.Delete[db.SysUser](tx, id)
	})
	if err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.RemoveFailed, Message: "Delete failed", System: err}
	}
	return c.JSON(map[string]string{"message": "ok"})
}

// claimsRoles extracts the role slug list from the JWT (the original definition
// was removed with the business module; the admin field mask still depends on it)
func claimsRoles(claims *auth.CustomClaims) []string {
	if claims == nil {
		return nil
	}
	return claims.Roles
}
