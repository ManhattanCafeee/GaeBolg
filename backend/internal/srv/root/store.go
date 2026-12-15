package root

import (
	"time"

	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/auth"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/db"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/srv/internal"
	"slices"

	"github.com/gofiber/fiber/v3"
	"github.com/natholdallas/natools4go/fext"
	"github.com/natholdallas/natools4go/orms"
	"gorm.io/gorm"
)

type StoreIn struct {
	Name    string         `json:"name"    validate:"required,min=1,max=50"`
	Code    string         `json:"code"    validate:"required,min=1,max=50"`
	Address string         `json:"address" validate:"max=100"`
	Phone   string         `json:"phone"   validate:"max=50"`
	Status  db.StoreStatus `json:"status"  validate:"required,oneof=normal disable"`
	Attatch orms.Dict[any] `json:"attatch,omitempty"`
}

type StoreOut struct {
	ID        uint           `json:"id" validate:"required"`
	Name      string         `json:"name" validate:"required"`
	Code      string         `json:"code" validate:"required"`
	Address   string         `json:"address" validate:"required"`
	Phone     string         `json:"phone" validate:"required"`
	Status    db.StoreStatus `json:"status" validate:"required"`
	Attatch   orms.Dict[any] `json:"attatch,omitempty"`
	CreatedAt time.Time      `json:"created_at" validate:"required"`
	UpdatedAt time.Time      `json:"updated_at" validate:"required"`
}

type StoreStatusIn struct {
	Status db.StoreStatus `json:"status" validate:"required,oneof=normal disable"`
}

func toStoreOut(v db.Store) StoreOut {
	return StoreOut{
		ID: v.ID, Name: v.Name, Code: v.Code,
		Address: v.Address, Phone: v.Phone,
		Status: v.Status, Attatch: v.Attatch,
		CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt,
	}
}

// @Summary		Store List
// @Description	Gets the full store list (unpaged)
// @Tags			a-root-store
// @ID				Store__list
// @Produce		json
// @Security		Bearer
// @Success		200	{array}		StoreOut
// @Router			/root/api/v1/store [get]
func ListStores(c fiber.Ctx) error {
	stores, err := db.ListStores(db.Tx)
	if storeIDs := auth.GetEffectiveStoreIDs(c); len(storeIDs) > 0 {
		filtered := make([]db.Store, 0)
		for _, s := range stores {
			if slices.Contains(storeIDs, s.ID) {
				filtered = append(filtered, s)
			}
		}
		stores = filtered
	}
	switch {
	case err != nil:
		return &fext.Fail{Status: fiber.StatusInternalServerError, Message: "Operation failed", System: err}
	default:
		out := make([]StoreOut, len(stores))
		for i := range stores {
			out[i] = toStoreOut(stores[i])
		}
		return c.JSON(out)
	}
}

// @Summary		Get Store
// @Description	Gets a store by ID
// @Tags			a-root-store
// @ID				Store__get
// @Produce		json
// @Param			id	path	int	true	"Store ID"
// @Security		Bearer
// @Success		200	{object}	StoreOut
// @Failure		404	{object}	fext.Fail
// @Router			/root/api/v1/store/{id} [get]
func GetStore(c fiber.Ctx) error {
	if err := auth.AssertStoreAccess(c); err != nil {
		return err
	}
	store, err := db.GetStore(db.Tx, c.Params("id"))
	switch {
	case err == nil:
		return c.JSON(toStoreOut(store))
	case err == gorm.ErrRecordNotFound:
		return &fext.Fail{Status: fiber.StatusNotFound, Code: internal.RecordNotFound, Message: "Record not found"}
	default:
		return &fext.Fail{Status: fiber.StatusInternalServerError, Message: "Operation failed", System: err}
	}
}

// @Summary		Create Store
// @Description	Creates a new store
// @Tags			a-root-store
// @ID				Store__create
// @Accept			json
// @Produce		json
// @Param			data	body	StoreIn	true	"Store info"
// @Security		Bearer
// @Success		201	{object}	StoreOut
// @Failure		400	{object}	fext.Fail
// @Failure		409	{object}	fext.Fail
// @Router			/root/api/v1/store [post]
func CreateStore(c fiber.Ctx) error {
	d, err := fext.BodyVarser[StoreIn](c)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: err.Error()}
	}
	switch {
	case orms.Exists[db.Store](db.Tx.Where("code = ?", d.Code)):
		return &fext.Fail{Status: fiber.StatusConflict, Code: internal.StoreCodeExists, Message: "Store code already exists"}
	}
	store := db.Store{
		Name: d.Name, Code: d.Code,
		Address: d.Address, Phone: d.Phone,
		Status: d.Status, Attatch: d.Attatch,
	}
	switch err := orms.Create(db.Tx, &store); {
	case err != nil:
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.CreateFailed, Message: "Create failed", System: err}
	default:
		fext.Status(c, fiber.StatusCreated)
		return c.JSON(toStoreOut(store))
	}
}

// @Summary		Update Store
// @Description	Updates store info
// @Tags			a-root-store
// @ID				Store__update
// @Accept			json
// @Produce		json
// @Param			id		path	int		true	"Store ID"
// @Param			data	body	StoreIn	true	"Store info"
// @Security		Bearer
// @Success		200	{object}	StoreOut
// @Failure		404	{object}	fext.Fail
// @Failure		409	{object}	fext.Fail
// @Router			/root/api/v1/store/{id} [put]
func UpdateStore(c fiber.Ctx) error {
	if err := auth.AssertStoreAccess(c); err != nil {
		return err
	}
	d, err := fext.BodyVarser[StoreIn](c)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: err.Error()}
	}
	switch {
	case orms.Exists[db.Store](db.Tx.Where("code = ? AND id != ?", d.Code, c.Params("id"))):
		return &fext.Fail{Status: fiber.StatusConflict, Code: internal.StoreCodeExists, Message: "Store code already exists"}
	}
	if err := orms.UpdatesByID[db.Store](db.Tx, c.Params("id"), map[string]any{
		"name":    d.Name,
		"code":    d.Code,
		"address": d.Address,
		"phone":   d.Phone,
		"status":  d.Status,
		"attatch": d.Attatch,
	}); err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.UpdateFailed, Message: "Update failed", System: err}
	}
	store, err := db.GetStore(db.Tx, c.Params("id"))
	switch {
	case err == nil:
		return c.JSON(toStoreOut(store))
	case err == gorm.ErrRecordNotFound:
		return &fext.Fail{Status: fiber.StatusNotFound, Code: internal.RecordNotFound, Message: "Record not found"}
	default:
		return &fext.Fail{Status: fiber.StatusInternalServerError, Message: "Operation failed", System: err}
	}
}

// @Summary		Delete Store
// @Description	Deletes a store (relies on DB foreign key constraints)
// @Tags			a-root-store
// @ID				Store__remove
// @Security		Bearer
// @Success		200	{object}	map[string]string
// @Failure		404	{object}	fext.Fail
// @Param			id	path	int	true	"Store ID"
// @Router			/root/api/v1/store/{id} [delete]
func DeleteStore(c fiber.Ctx) error {
	if err := auth.AssertStoreAccess(c); err != nil {
		return err
	}
	if _, err := db.GetStore(db.Tx, c.Params("id")); err != nil {
		return &fext.Fail{Status: fiber.StatusNotFound, Code: internal.RecordNotFound, Message: "Record not found"}
	}
	if err := orms.Delete[db.Store](db.Tx, c.Params("id")); err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.RemoveFailed, Message: "Delete failed", System: err}
	}
	return c.JSON(map[string]string{"message": "ok"})
}

// @Summary		Toggle Store Status
// @Description	Enables or disables a store (for later event tracking)
// @Tags			a-root-store
// @ID				Store__toggleStatus
// @Accept			json
// @Produce		json
// @Param			id		path	int			true	"Store ID"
// @Param			data	body	StoreStatusIn	true	"Target status"
// @Security		Bearer
// @Success		200	{object}	StoreOut
// @Failure		404	{object}	fext.Fail
// @Router			/root/api/v1/store/{id}/status [patch]
func ToggleStoreStatus(c fiber.Ctx) error {
	if err := auth.AssertStoreAccess(c); err != nil {
		return err
	}
	d, err := fext.BodyVarser[StoreStatusIn](c)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: err.Error()}
	}
	if _, err := db.GetStore(db.Tx, c.Params("id")); err != nil {
		return &fext.Fail{Status: fiber.StatusNotFound, Code: internal.RecordNotFound, Message: "Record not found"}
	}
	if err := orms.UpdatesByID[db.Store](db.Tx, c.Params("id"), map[string]any{
		"status": d.Status,
	}); err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.UpdateFailed, Message: "Update failed", System: err}
	}
	store, err := db.GetStore(db.Tx, c.Params("id"))
	switch {
	case err == nil:
		return c.JSON(toStoreOut(store))
	case err == gorm.ErrRecordNotFound:
		return &fext.Fail{Status: fiber.StatusNotFound, Code: internal.RecordNotFound, Message: "Record not found"}
	default:
		return &fext.Fail{Status: fiber.StatusInternalServerError, Message: "Operation failed", System: err}
	}
}
