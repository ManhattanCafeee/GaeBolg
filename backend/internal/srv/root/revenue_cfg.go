package root

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/db"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/service/revenue"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/srv/internal"

	"github.com/gofiber/fiber/v3"
	"github.com/natholdallas/natools4go/fext"
	"github.com/natholdallas/natools4go/orms"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

// ==================== SKU Dimension Mappings ====================

type SkuDimMappingIn struct {
	Channel        string           `json:"channel"         validate:"max=32"`
	ExtItemID      string           `json:"ext_item_id"     validate:"required,max=64"`
	ExtSkuCode     string           `json:"ext_sku_code"    validate:"max=64"`
	ErpCode        string           `json:"erp_code"        validate:"max=64"`
	ProductName    string           `json:"product_name"    validate:"max=255"`
	IP             string           `json:"ip"              validate:"max=64"`
	Category       string           `json:"category"        validate:"max=64"`
	ModuleOverride string           `json:"module_override" validate:"max=64"`
	IsPresale      *bool            `json:"is_presale"`
	UnitCost       *decimal.Decimal `json:"unit_cost"       swaggertype:"string"`
}

type SkuDimMappingBatchIn struct {
	Items []SkuDimMappingIn `json:"items" validate:"required,min=1,max=500,dive"`
}

type SkuDimMappingOut struct {
	ID              uint             `json:"id"`
	Channel         string           `json:"channel"`
	ExtItemID       string           `json:"ext_item_id"`
	ExtSkuCode      string           `json:"ext_sku_code"`
	ErpCode         string           `json:"erp_code"`
	Barcode         string           `json:"barcode,omitempty"`
	ProductName     string           `json:"product_name"`
	Spec            string           `json:"spec,omitempty"`
	ImageURL        string           `json:"image_url,omitempty"`
	IP              string           `json:"ip"`
	Category        string           `json:"category"`
	ModuleOverride  string           `json:"module_override"`
	IsPresale       *bool            `json:"is_presale,omitempty"`
	IsGift          bool             `json:"is_gift"`
	UnitCost        *decimal.Decimal `json:"unit_cost" swaggertype:"string"`
	OriginalPrice   *decimal.Decimal `json:"original_price,omitempty" swaggertype:"string"`
	BrandName       string           `json:"brand_name,omitempty"`
	XhsCategoryName string           `json:"xhs_category_name,omitempty"`
	DeliveryMode    string           `json:"delivery_mode,omitempty"`
	MetaSource      string           `json:"meta_source"`
	CatalogSyncedAt *time.Time       `json:"catalog_synced_at,omitempty"`
	CreatedAt       time.Time        `json:"created_at"`
	UpdatedAt       time.Time        `json:"updated_at"`
}

type SkuDimMappingBatchOut struct {
	Upserted int                `json:"upserted"`
	Items    []SkuDimMappingOut `json:"items"`
}

type UnmappedSkuOut struct {
	Channel         string          `json:"channel"`
	ExtItemID       string          `json:"ext_item_id"`
	ExtSkuCode      string          `json:"ext_sku_code"`
	ErpCode         string          `json:"erp_code"`
	ProductName     string          `json:"product_name"`
	OrderCount      int64           `json:"order_count"`
	TotalPaidAmount decimal.Decimal `json:"total_paid_amount" swaggertype:"string"`
}

func toSkuDimMappingOut(m db.SkuDimMapping) SkuDimMappingOut {
	return SkuDimMappingOut{
		ID:              m.ID,
		Channel:         m.Channel,
		ExtItemID:       m.ExtItemID,
		ExtSkuCode:      m.ExtSkuCode,
		ErpCode:         m.ErpCode,
		Barcode:         m.Barcode,
		ProductName:     m.ProductName,
		Spec:            m.Spec,
		ImageURL:        m.ImageURL,
		IP:              m.IP,
		Category:        m.Category,
		ModuleOverride:  m.ModuleOverride,
		IsPresale:       m.IsPresale,
		IsGift:          m.IsGift,
		UnitCost:        m.UnitCost,
		OriginalPrice:   m.OriginalPrice,
		BrandName:       m.BrandName,
		XhsCategoryName: m.XhsCategoryName,
		DeliveryMode:    m.DeliveryMode,
		MetaSource:      m.MetaSource,
		CatalogSyncedAt: m.CatalogSyncedAt,
		CreatedAt:       m.CreatedAt,
		UpdatedAt:       m.UpdatedAt,
	}
}

func normalizeSkuMappingModel(in SkuDimMappingIn) (db.SkuDimMapping, error) {
	itemID := strings.TrimSpace(in.ExtItemID)
	if itemID == "" {
		return db.SkuDimMapping{}, fmt.Errorf("ext_item_id must not be blank")
	}
	if in.UnitCost != nil && in.UnitCost.IsNegative() {
		return db.SkuDimMapping{}, fmt.Errorf("unit_cost must be non-negative")
	}
	ch := strings.TrimSpace(in.Channel)
	if ch == "" {
		ch = db.ChannelXHS
	}
	ip := strings.TrimSpace(in.IP)
	if ip == "" {
		ip = revenue.DefaultDimUnknown
	}
	cat := strings.TrimSpace(in.Category)
	if cat == "" {
		cat = revenue.DefaultDimUnknown
	}
	return db.SkuDimMapping{
		Channel:        ch,
		ExtItemID:      itemID,
		ExtSkuCode:     strings.TrimSpace(in.ExtSkuCode),
		ErpCode:        strings.TrimSpace(in.ErpCode),
		ProductName:    strings.TrimSpace(in.ProductName),
		IP:             ip,
		Category:       cat,
		ModuleOverride: strings.TrimSpace(in.ModuleOverride),
		IsPresale:      in.IsPresale,
		UnitCost:       in.UnitCost,
		MetaSource:     "manual",
	}, nil
}

// @Summary		List SKU Dimension Mappings
// @Description	Paginated list of SKU-to-IP/category/module/unit-cost dimension mappings.
// @Tags			a-root-revenue-cfg
// @ID				RevenueCfg__listSkuMappings
// @Produce		json
// @Param			page		query	int		false	"Page number"	default(1)
// @Param			size		query	int		false	"Page size"		default(20)
// @Param			channel		query	string	false	"Channel filter"
// @Param			ip			query	string	false	"IP filter"
// @Param			category	query	string	false	"Category filter"
// @Param			keyword		query	string	false	"Keyword matching item ID, SKU code, ERP code, or product name"
// @Security		Bearer
// @Success		200	{object}	orms.Page[SkuDimMappingOut]
// @Failure		400	{object}	fext.Fail
// @Failure		500	{object}	fext.Fail
// @Router			/root/api/v1/revenue-cfg/sku-mappings [get]
func ListSkuMappings(c fiber.Ctx) error {
	pgn := parsePagination(c)
	q := db.Tx.Model(&db.SkuDimMapping{})
	if ch := strings.TrimSpace(c.Query("channel")); ch != "" {
		q = q.Where("channel = ?", ch)
	}
	if ip := strings.TrimSpace(c.Query("ip")); ip != "" {
		q = q.Where("ip = ?", ip)
	}
	if cat := strings.TrimSpace(c.Query("category")); cat != "" {
		q = q.Where("category = ?", cat)
	}
	if kw := strings.TrimSpace(c.Query("keyword")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("ext_item_id LIKE ? OR ext_sku_code LIKE ? OR erp_code LIKE ? OR product_name LIKE ?", like, like, like, like)
	}

	var total int64
	if err := q.Count(&total).Error; err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.OperationFailed, Message: "Failed to count SKU mappings", System: err}
	}
	var rows []db.SkuDimMapping
	if err := q.Order("id desc").Offset((pgn.Page - 1) * pgn.Size).Limit(pgn.Size).Find(&rows).Error; err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.OperationFailed, Message: "Failed to query SKU mappings", System: err}
	}
	out := make([]SkuDimMappingOut, len(rows))
	for i, r := range rows {
		out[i] = toSkuDimMappingOut(r)
	}
	return c.JSON(orms.Page[SkuDimMappingOut]{
		Total:   total,
		Page:    int64(pgn.Page),
		Content: out,
	})
}

// @Summary		Discover Unmapped SKUs
// @Description	Finds SKUs observed in fact_order_items that are uncategorized or lack a sku_dim_mappings entry, ordered by paid amount descending.
// @Tags			a-root-revenue-cfg
// @ID				RevenueCfg__listUnmappedSkus
// @Produce		json
// @Param			page	query	int		false	"Page number"	default(1)
// @Param			size	query	int		false	"Page size"		default(20)
// @Param			channel	query	string	false	"Channel filter"
// @Security		Bearer
// @Success		200	{object}	orms.Page[UnmappedSkuOut]
// @Failure		500	{object}	fext.Fail
// @Router			/root/api/v1/revenue-cfg/sku-mappings/unmapped [get]
func ListUnmappedSkus(c fiber.Ctx) error {
	pgn := parsePagination(c)
	channel := strings.TrimSpace(c.Query("channel"))

	base := db.Tx.Table("fact_order_items foi").
		Where("(foi.ip = ? OR foi.category = ? OR NOT EXISTS (SELECT 1 FROM sku_dim_mappings m WHERE m.channel = foi.channel AND m.ext_item_id = foi.ext_item_id AND (m.ext_sku_code = foi.ext_sku_code OR m.ext_sku_code = '')))",
			revenue.DefaultDimUnknown, revenue.DefaultDimUnknown)
	if channel != "" {
		base = base.Where("foi.channel = ?", channel)
	}

	var total int64
	countSQL := base.Select("COUNT(DISTINCT CONCAT(foi.channel, '|', foi.ext_item_id, '|', foi.ext_sku_code))")
	if err := countSQL.Scan(&total).Error; err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.OperationFailed, Message: "Failed to count unmapped SKUs", System: err}
	}

	type unmappedRow struct {
		Channel         string          `gorm:"column:channel"`
		ExtItemID       string          `gorm:"column:ext_item_id"`
		ExtSkuCode      string          `gorm:"column:ext_sku_code"`
		ErpCode         string          `gorm:"column:erp_code"`
		ProductName     string          `gorm:"column:product_name"`
		OrderCount      int64           `gorm:"column:order_count"`
		TotalPaidAmount decimal.Decimal `gorm:"column:total_paid_amount"`
	}
	var rows []unmappedRow
	err := base.Select(`
			foi.channel,
			foi.ext_item_id,
			foi.ext_sku_code,
			MAX(foi.erp_code) AS erp_code,
			MAX(foi.product_name) AS product_name,
			COUNT(DISTINCT foi.ext_order_id) AS order_count,
			COALESCE(SUM(foi.paid_amount), 0) AS total_paid_amount
		`).
		Group("foi.channel, foi.ext_item_id, foi.ext_sku_code").
		Order("total_paid_amount DESC, order_count DESC").
		Offset((pgn.Page - 1) * pgn.Size).
		Limit(pgn.Size).
		Scan(&rows).Error
	if err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.OperationFailed, Message: "Failed to query unmapped SKUs", System: err}
	}

	out := make([]UnmappedSkuOut, len(rows))
	for i, r := range rows {
		out[i] = UnmappedSkuOut{
			Channel:         r.Channel,
			ExtItemID:       r.ExtItemID,
			ExtSkuCode:      r.ExtSkuCode,
			ErpCode:         r.ErpCode,
			ProductName:     r.ProductName,
			OrderCount:      r.OrderCount,
			TotalPaidAmount: r.TotalPaidAmount,
		}
	}
	return c.JSON(orms.Page[UnmappedSkuOut]{
		Total:   total,
		Page:    int64(pgn.Page),
		Content: out,
	})
}

// @Summary		Upsert SKU Dimension Mapping
// @Description	Creates or updates a single SKU dimension mapping by unique (channel, ext_item_id, ext_sku_code).
// @Tags			a-root-revenue-cfg
// @ID				RevenueCfg__upsertSkuMapping
// @Accept			json
// @Produce		json
// @Param			data	body	SkuDimMappingIn	true	"SKU mapping"
// @Security		Bearer
// @Success		201	{object}	SkuDimMappingOut
// @Failure		400	{object}	fext.Fail
// @Failure		500	{object}	fext.Fail
// @Router			/root/api/v1/revenue-cfg/sku-mappings [post]
func UpsertSkuMapping(c fiber.Ctx) error {
	d, err := fext.BodyVarser[SkuDimMappingIn](c)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: err.Error()}
	}
	rec, err := normalizeSkuMappingModel(d)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: err.Error()}
	}
	if err := db.UpsertSkuDimMapping(db.Tx, &rec); err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.CreateFailed, Message: "Failed to save SKU mapping", System: err}
	}
	var saved db.SkuDimMapping
	if err := db.Tx.Where("channel = ? AND ext_item_id = ? AND ext_sku_code = ?", rec.Channel, rec.ExtItemID, rec.ExtSkuCode).First(&saved).Error; err == nil {
		rec = saved
	}
	fext.Status(c, fiber.StatusCreated)
	return c.JSON(toSkuDimMappingOut(rec))
}

// @Summary		Batch Upsert SKU Dimension Mappings
// @Description	Atomically upserts up to 500 SKU dimension mappings in a single transaction.
// @Tags			a-root-revenue-cfg
// @ID				RevenueCfg__batchUpsertSkuMappings
// @Accept			json
// @Produce		json
// @Param			data	body	SkuDimMappingBatchIn	true	"Batch SKU mappings"
// @Security		Bearer
// @Success		200	{object}	SkuDimMappingBatchOut
// @Failure		400	{object}	fext.Fail
// @Failure		500	{object}	fext.Fail
// @Router			/root/api/v1/revenue-cfg/sku-mappings [put]
func BatchUpsertSkuMappings(c fiber.Ctx) error {
	d, err := fext.BodyVarser[SkuDimMappingBatchIn](c)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: err.Error()}
	}
	models := make([]db.SkuDimMapping, len(d.Items))
	for i, item := range d.Items {
		m, merr := normalizeSkuMappingModel(item)
		if merr != nil {
			return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: fmt.Sprintf("items[%d]: %v", i, merr)}
		}
		models[i] = m
	}

	out := make([]SkuDimMappingOut, 0, len(models))
	err = db.Tx.Transaction(func(tx *gorm.DB) error {
		for i := range models {
			if err := db.UpsertSkuDimMapping(tx, &models[i]); err != nil {
				return err
			}
			var saved db.SkuDimMapping
			if err := tx.Where("channel = ? AND ext_item_id = ? AND ext_sku_code = ?", models[i].Channel, models[i].ExtItemID, models[i].ExtSkuCode).First(&saved).Error; err == nil {
				out = append(out, toSkuDimMappingOut(saved))
			} else {
				out = append(out, toSkuDimMappingOut(models[i]))
			}
		}
		return nil
	})
	if err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.UpdateFailed, Message: "Failed to batch upsert SKU mappings", System: err}
	}
	return c.JSON(SkuDimMappingBatchOut{Upserted: len(out), Items: out})
}

// @Summary		Update SKU Dimension Mapping by ID
// @Description	Updates an existing SKU dimension mapping record by ID.
// @Tags			a-root-revenue-cfg
// @ID				RevenueCfg__updateSkuMapping
// @Accept			json
// @Produce		json
// @Param			id		path	int				true	"Mapping ID"
// @Param			data	body	SkuDimMappingIn	true	"Updated SKU mapping"
// @Security		Bearer
// @Success		200	{object}	SkuDimMappingOut
// @Failure		400	{object}	fext.Fail
// @Failure		404	{object}	fext.Fail
// @Failure		409	{object}	fext.Fail
// @Failure		500	{object}	fext.Fail
// @Router			/root/api/v1/revenue-cfg/sku-mappings/{id} [put]
func UpdateSkuMapping(c fiber.Ctx) error {
	id, err := parsePositiveUintParam(c, "id")
	if err != nil {
		return err
	}
	var existing db.SkuDimMapping
	if err := db.Tx.Where("id = ?", id).First(&existing).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return &fext.Fail{Status: fiber.StatusNotFound, Code: internal.RecordNotFound, Message: "Record not found"}
		}
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.OperationFailed, Message: "Operation failed", System: err}
	}
	d, err := fext.BodyVarser[SkuDimMappingIn](c)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: err.Error()}
	}
	rec, err := normalizeSkuMappingModel(d)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: err.Error()}
	}
	if orms.Exists[db.SkuDimMapping](db.Tx.Where("channel = ? AND ext_item_id = ? AND ext_sku_code = ? AND id != ?", rec.Channel, rec.ExtItemID, rec.ExtSkuCode, existing.ID)) {
		return &fext.Fail{Status: fiber.StatusConflict, Code: internal.RecordConflict, Message: "SKU mapping with the same (channel, ext_item_id, ext_sku_code) already exists"}
	}
	if err := db.Tx.Model(&existing).Updates(map[string]any{
		"channel":         rec.Channel,
		"ext_item_id":     rec.ExtItemID,
		"ext_sku_code":    rec.ExtSkuCode,
		"erp_code":        rec.ErpCode,
		"product_name":    rec.ProductName,
		"ip":              rec.IP,
		"category":        rec.Category,
		"module_override": rec.ModuleOverride,
		"is_presale":      rec.IsPresale,
		"unit_cost":       rec.UnitCost,
		"meta_source":     "manual",
	}).Error; err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.UpdateFailed, Message: "Update failed", System: err}
	}
	_ = db.Tx.Where("id = ?", existing.ID).First(&existing).Error
	return c.JSON(toSkuDimMappingOut(existing))
}

// @Summary		Delete SKU Dimension Mapping
// @Description	Deletes a SKU dimension mapping by ID.
// @Tags			a-root-revenue-cfg
// @ID				RevenueCfg__deleteSkuMapping
// @Produce		json
// @Param			id	path	int	true	"Mapping ID"
// @Security		Bearer
// @Success		200	{object}	map[string]string
// @Failure		400	{object}	fext.Fail
// @Failure		404	{object}	fext.Fail
// @Failure		500	{object}	fext.Fail
// @Router			/root/api/v1/revenue-cfg/sku-mappings/{id} [delete]
func DeleteSkuMapping(c fiber.Ctx) error {
	id, err := parsePositiveUintParam(c, "id")
	if err != nil {
		return err
	}
	var existing db.SkuDimMapping
	if err := db.Tx.Where("id = ?", id).First(&existing).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return &fext.Fail{Status: fiber.StatusNotFound, Code: internal.RecordNotFound, Message: "Record not found"}
		}
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.OperationFailed, Message: "Operation failed", System: err}
	}
	if err := db.Tx.Where("id = ?", existing.ID).Delete(&db.SkuDimMapping{}).Error; err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.RemoveFailed, Message: "Delete failed", System: err}
	}
	return c.JSON(map[string]string{"message": "ok"})
}

// ==================== Refund Reason Mappings ====================

type RefundReasonMappingIn struct {
	Channel        string `json:"channel"         validate:"max=32"`
	ExtReasonID    string `json:"ext_reason_id"   validate:"required,max=64"`
	ExtReasonText  string `json:"ext_reason_text" validate:"max=255"`
	StdReason      string `json:"std_reason"      validate:"required,max=64"`
	IsControllable *bool  `json:"is_controllable"`
}

type RefundReasonMappingBatchIn struct {
	Items []RefundReasonMappingIn `json:"items" validate:"required,min=1,max=500,dive"`
}

type RefundReasonMappingOut struct {
	ID             uint      `json:"id"`
	Channel        string    `json:"channel"`
	ExtReasonID    string    `json:"ext_reason_id"`
	ExtReasonText  string    `json:"ext_reason_text"`
	StdReason      string    `json:"std_reason"`
	IsControllable bool      `json:"is_controllable"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

type RefundReasonMappingBatchOut struct {
	Upserted int                      `json:"upserted"`
	Items    []RefundReasonMappingOut `json:"items"`
}

func toRefundReasonOut(m db.RefundReasonMapping) RefundReasonMappingOut {
	return RefundReasonMappingOut{
		ID:             m.ID,
		Channel:        m.Channel,
		ExtReasonID:    m.ExtReasonID,
		ExtReasonText:  m.ExtReasonText,
		StdReason:      m.StdReason,
		IsControllable: m.IsControllable,
		CreatedAt:      m.CreatedAt,
		UpdatedAt:      m.UpdatedAt,
	}
}

func normalizeRefundReasonModel(in RefundReasonMappingIn) (db.RefundReasonMapping, error) {
	reasonID := strings.TrimSpace(in.ExtReasonID)
	if reasonID == "" {
		return db.RefundReasonMapping{}, fmt.Errorf("ext_reason_id must not be blank")
	}
	std := strings.TrimSpace(in.StdReason)
	if !db.IsValidStdReason(std) {
		return db.RefundReasonMapping{}, fmt.Errorf("invalid std_reason %q: must be one of the 7 standard refund reasons", in.StdReason)
	}
	ch := strings.TrimSpace(in.Channel)
	if ch == "" {
		ch = db.ChannelXHS
	}
	ctrl := revenue.DefaultControllableReasons[std]
	if in.IsControllable != nil {
		ctrl = *in.IsControllable
	}
	return db.RefundReasonMapping{
		Channel:        ch,
		ExtReasonID:    reasonID,
		ExtReasonText:  strings.TrimSpace(in.ExtReasonText),
		StdReason:      std,
		IsControllable: ctrl,
	}, nil
}

// @Summary		List Refund Reason Mappings
// @Description	Lists platform refund reason to standard 7-category refund reason mappings.
// @Tags			a-root-revenue-cfg
// @ID				RevenueCfg__listRefundReasons
// @Produce		json
// @Param			channel	query	string	false	"Channel filter"
// @Security		Bearer
// @Success		200	{array}		RefundReasonMappingOut
// @Failure		500	{object}	fext.Fail
// @Router			/root/api/v1/revenue-cfg/refund-reasons [get]
func ListRefundReasons(c fiber.Ctx) error {
	q := db.Tx.Model(&db.RefundReasonMapping{})
	if ch := strings.TrimSpace(c.Query("channel")); ch != "" {
		q = q.Where("channel = ?", ch)
	}
	var rows []db.RefundReasonMapping
	if err := q.Order("channel asc, ext_reason_id asc").Find(&rows).Error; err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.OperationFailed, Message: "Failed to list refund reasons", System: err}
	}
	out := make([]RefundReasonMappingOut, len(rows))
	for i, r := range rows {
		out[i] = toRefundReasonOut(r)
	}
	return c.JSON(out)
}

// @Summary		Upsert Refund Reason Mapping
// @Description	Creates or updates a refund reason mapping by unique (channel, ext_reason_id).
// @Tags			a-root-revenue-cfg
// @ID				RevenueCfg__upsertRefundReason
// @Accept			json
// @Produce		json
// @Param			data	body	RefundReasonMappingIn	true	"Refund reason mapping"
// @Security		Bearer
// @Success		201	{object}	RefundReasonMappingOut
// @Failure		400	{object}	fext.Fail
// @Failure		500	{object}	fext.Fail
// @Router			/root/api/v1/revenue-cfg/refund-reasons [post]
func UpsertRefundReason(c fiber.Ctx) error {
	d, err := fext.BodyVarser[RefundReasonMappingIn](c)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: err.Error()}
	}
	rec, err := normalizeRefundReasonModel(d)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: err.Error()}
	}
	if err := db.UpsertRefundReasonMapping(db.Tx, &rec); err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.CreateFailed, Message: "Failed to save refund reason mapping", System: err}
	}
	var saved db.RefundReasonMapping
	if err := db.Tx.Where("channel = ? AND ext_reason_id = ?", rec.Channel, rec.ExtReasonID).First(&saved).Error; err == nil {
		rec = saved
	}
	fext.Status(c, fiber.StatusCreated)
	return c.JSON(toRefundReasonOut(rec))
}

// @Summary		Batch Upsert Refund Reason Mappings
// @Description	Atomically upserts multiple refund reason mappings in a single transaction.
// @Tags			a-root-revenue-cfg
// @ID				RevenueCfg__batchUpsertRefundReasons
// @Accept			json
// @Produce		json
// @Param			data	body	RefundReasonMappingBatchIn	true	"Batch refund reason mappings"
// @Security		Bearer
// @Success		200	{object}	RefundReasonMappingBatchOut
// @Failure		400	{object}	fext.Fail
// @Failure		500	{object}	fext.Fail
// @Router			/root/api/v1/revenue-cfg/refund-reasons [put]
func BatchUpsertRefundReasons(c fiber.Ctx) error {
	d, err := fext.BodyVarser[RefundReasonMappingBatchIn](c)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: err.Error()}
	}
	models := make([]db.RefundReasonMapping, len(d.Items))
	for i, item := range d.Items {
		m, merr := normalizeRefundReasonModel(item)
		if merr != nil {
			return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: fmt.Sprintf("items[%d]: %v", i, merr)}
		}
		models[i] = m
	}

	out := make([]RefundReasonMappingOut, 0, len(models))
	err = db.Tx.Transaction(func(tx *gorm.DB) error {
		for i := range models {
			if err := db.UpsertRefundReasonMapping(tx, &models[i]); err != nil {
				return err
			}
			var saved db.RefundReasonMapping
			if err := tx.Where("channel = ? AND ext_reason_id = ?", models[i].Channel, models[i].ExtReasonID).First(&saved).Error; err == nil {
				out = append(out, toRefundReasonOut(saved))
			} else {
				out = append(out, toRefundReasonOut(models[i]))
			}
		}
		return nil
	})
	if err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.UpdateFailed, Message: "Failed to batch upsert refund reasons", System: err}
	}
	return c.JSON(RefundReasonMappingBatchOut{Upserted: len(out), Items: out})
}

// @Summary		Update Refund Reason Mapping by ID
// @Description	Updates an existing refund reason mapping by ID.
// @Tags			a-root-revenue-cfg
// @ID				RevenueCfg__updateRefundReason
// @Accept			json
// @Produce		json
// @Param			id		path	int						true	"Mapping ID"
// @Param			data	body	RefundReasonMappingIn	true	"Updated refund reason mapping"
// @Security		Bearer
// @Success		200	{object}	RefundReasonMappingOut
// @Failure		400	{object}	fext.Fail
// @Failure		404	{object}	fext.Fail
// @Failure		409	{object}	fext.Fail
// @Failure		500	{object}	fext.Fail
// @Router			/root/api/v1/revenue-cfg/refund-reasons/{id} [put]
func UpdateRefundReason(c fiber.Ctx) error {
	id, err := parsePositiveUintParam(c, "id")
	if err != nil {
		return err
	}
	var existing db.RefundReasonMapping
	if err := db.Tx.Where("id = ?", id).First(&existing).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return &fext.Fail{Status: fiber.StatusNotFound, Code: internal.RecordNotFound, Message: "Record not found"}
		}
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.OperationFailed, Message: "Operation failed", System: err}
	}
	d, err := fext.BodyVarser[RefundReasonMappingIn](c)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: err.Error()}
	}
	rec, err := normalizeRefundReasonModel(d)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: err.Error()}
	}
	if orms.Exists[db.RefundReasonMapping](db.Tx.Where("channel = ? AND ext_reason_id = ? AND id != ?", rec.Channel, rec.ExtReasonID, existing.ID)) {
		return &fext.Fail{Status: fiber.StatusConflict, Code: internal.RecordConflict, Message: "Refund reason mapping with the same (channel, ext_reason_id) already exists"}
	}
	if err := db.Tx.Model(&existing).Updates(map[string]any{
		"channel":         rec.Channel,
		"ext_reason_id":   rec.ExtReasonID,
		"ext_reason_text": rec.ExtReasonText,
		"std_reason":      rec.StdReason,
		"is_controllable": rec.IsControllable,
	}).Error; err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.UpdateFailed, Message: "Update failed", System: err}
	}
	_ = db.Tx.Where("id = ?", existing.ID).First(&existing).Error
	return c.JSON(toRefundReasonOut(existing))
}

// @Summary		Delete Refund Reason Mapping
// @Description	Deletes a refund reason mapping by ID.
// @Tags			a-root-revenue-cfg
// @ID				RevenueCfg__deleteRefundReason
// @Produce		json
// @Param			id	path	int	true	"Mapping ID"
// @Security		Bearer
// @Success		200	{object}	map[string]string
// @Failure		400	{object}	fext.Fail
// @Failure		404	{object}	fext.Fail
// @Failure		500	{object}	fext.Fail
// @Router			/root/api/v1/revenue-cfg/refund-reasons/{id} [delete]
func DeleteRefundReason(c fiber.Ctx) error {
	id, err := parsePositiveUintParam(c, "id")
	if err != nil {
		return err
	}
	var existing db.RefundReasonMapping
	if err := db.Tx.Where("id = ?", id).First(&existing).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return &fext.Fail{Status: fiber.StatusNotFound, Code: internal.RecordNotFound, Message: "Record not found"}
		}
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.OperationFailed, Message: "Operation failed", System: err}
	}
	if err := db.Tx.Where("id = ?", existing.ID).Delete(&db.RefundReasonMapping{}).Error; err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.RemoveFailed, Message: "Delete failed", System: err}
	}
	return c.JSON(map[string]string{"message": "ok"})
}

// ==================== Monthly Targets ====================

type MonthlyTargetIn struct {
	Month        string          `json:"month"         validate:"required,len=7"`
	Channel      string          `json:"channel"       validate:"max=32"`
	TargetAmount decimal.Decimal `json:"target_amount" swaggertype:"string"`
	PlanName     string          `json:"plan_name"     validate:"max=128"`
	Source       string          `json:"source"        validate:"omitempty,oneof=manual plan_api"`
}

type MonthlyTargetBatchIn struct {
	Items []MonthlyTargetIn `json:"items" validate:"required,min=1,max=200,dive"`
}

type MonthlyTargetOut struct {
	ID           uint                   `json:"id"`
	Month        string                 `json:"month"`
	Channel      string                 `json:"channel"`
	TargetAmount decimal.Decimal        `json:"target_amount" swaggertype:"string"`
	PlanName     string                 `json:"plan_name"`
	Source       db.MonthlyTargetSource `json:"source"`
	SyncedAt     *time.Time             `json:"synced_at,omitempty"`
	CreatedAt    time.Time              `json:"created_at"`
	UpdatedAt    time.Time              `json:"updated_at"`
}

type MonthlyTargetBatchOut struct {
	Upserted int                `json:"upserted"`
	Items    []MonthlyTargetOut `json:"items"`
}

func toMonthlyTargetOut(m db.MonthlyTarget) MonthlyTargetOut {
	return MonthlyTargetOut{
		ID:           m.ID,
		Month:        m.Month,
		Channel:      m.Channel,
		TargetAmount: m.TargetAmount,
		PlanName:     m.PlanName,
		Source:       m.Source,
		SyncedAt:     m.SyncedAt,
		CreatedAt:    m.CreatedAt,
		UpdatedAt:    m.UpdatedAt,
	}
}

func normalizeMonthlyTargetModel(in MonthlyTargetIn) (db.MonthlyTarget, error) {
	month := strings.TrimSpace(in.Month)
	if _, err := revenue.DaysInMonth(month); err != nil {
		return db.MonthlyTarget{}, fmt.Errorf("invalid month %q: expected YYYY-MM", in.Month)
	}
	if in.TargetAmount.IsNegative() {
		return db.MonthlyTarget{}, fmt.Errorf("target_amount must be non-negative")
	}
	ch := strings.TrimSpace(in.Channel)
	if ch == "" {
		ch = db.ChannelXHS
	}
	src := db.MonthlyTargetSource(strings.TrimSpace(in.Source))
	if src == "" {
		src = db.MonthlyTargetSourceManual
	}
	if src != db.MonthlyTargetSourceManual && src != db.MonthlyTargetSourcePlanAPI {
		return db.MonthlyTarget{}, fmt.Errorf("invalid source %q: want manual | plan_api", in.Source)
	}
	var syncedAt *time.Time
	if src == db.MonthlyTargetSourcePlanAPI {
		now := time.Now().In(revenue.ShanghaiLocation())
		syncedAt = &now
	}
	return db.MonthlyTarget{
		Month:        month,
		Channel:      ch,
		TargetAmount: in.TargetAmount.Round(2),
		PlanName:     strings.TrimSpace(in.PlanName),
		Source:       src,
		SyncedAt:     syncedAt,
	}, nil
}

// @Summary		List Monthly Targets
// @Description	Lists monthly channel net revenue targets with optional channel and month range filters.
// @Tags			a-root-revenue-cfg
// @ID				RevenueCfg__listMonthlyTargets
// @Produce		json
// @Param			channel		query	string	false	"Channel filter"
// @Param			from_month	query	string	false	"Start month inclusive (YYYY-MM)"
// @Param			to_month	query	string	false	"End month inclusive (YYYY-MM)"
// @Security		Bearer
// @Success		200	{array}		MonthlyTargetOut
// @Failure		400	{object}	fext.Fail
// @Failure		500	{object}	fext.Fail
// @Router			/root/api/v1/revenue-cfg/monthly-targets [get]
func ListMonthlyTargets(c fiber.Ctx) error {
	q := db.Tx.Model(&db.MonthlyTarget{})
	if ch := strings.TrimSpace(c.Query("channel")); ch != "" {
		q = q.Where("channel = ?", ch)
	}
	if fm := strings.TrimSpace(c.Query("from_month")); fm != "" {
		if _, err := revenue.DaysInMonth(fm); err != nil {
			return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: "invalid from_month: expected YYYY-MM"}
		}
		q = q.Where("month >= ?", fm)
	}
	if tm := strings.TrimSpace(c.Query("to_month")); tm != "" {
		if _, err := revenue.DaysInMonth(tm); err != nil {
			return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: "invalid to_month: expected YYYY-MM"}
		}
		q = q.Where("month <= ?", tm)
	}
	var rows []db.MonthlyTarget
	if err := q.Order("month desc, channel asc").Find(&rows).Error; err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.OperationFailed, Message: "Failed to list monthly targets", System: err}
	}
	out := make([]MonthlyTargetOut, len(rows))
	for i, r := range rows {
		out[i] = toMonthlyTargetOut(r)
	}
	return c.JSON(out)
}

// @Summary		Upsert Monthly Target
// @Description	Creates or updates a monthly channel net revenue target by unique (month, channel).
// @Tags			a-root-revenue-cfg
// @ID				RevenueCfg__upsertMonthlyTarget
// @Accept			json
// @Produce		json
// @Param			data	body	MonthlyTargetIn	true	"Monthly target"
// @Security		Bearer
// @Success		201	{object}	MonthlyTargetOut
// @Failure		400	{object}	fext.Fail
// @Failure		500	{object}	fext.Fail
// @Router			/root/api/v1/revenue-cfg/monthly-targets [post]
func UpsertMonthlyTarget(c fiber.Ctx) error {
	d, err := fext.BodyVarser[MonthlyTargetIn](c)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: err.Error()}
	}
	rec, err := normalizeMonthlyTargetModel(d)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: err.Error()}
	}
	if err := db.UpsertMonthlyTarget(db.Tx, &rec); err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.CreateFailed, Message: "Failed to save monthly target", System: err}
	}
	var saved db.MonthlyTarget
	if err := db.Tx.Where("month = ? AND channel = ?", rec.Month, rec.Channel).First(&saved).Error; err == nil {
		rec = saved
	}
	fext.Status(c, fiber.StatusCreated)
	return c.JSON(toMonthlyTargetOut(rec))
}

// @Summary		Batch Upsert Monthly Targets
// @Description	Atomically upserts multiple monthly targets in a single transaction.
// @Tags			a-root-revenue-cfg
// @ID				RevenueCfg__batchUpsertMonthlyTargets
// @Accept			json
// @Produce		json
// @Param			data	body	MonthlyTargetBatchIn	true	"Batch monthly targets"
// @Security		Bearer
// @Success		200	{object}	MonthlyTargetBatchOut
// @Failure		400	{object}	fext.Fail
// @Failure		500	{object}	fext.Fail
// @Router			/root/api/v1/revenue-cfg/monthly-targets [put]
func BatchUpsertMonthlyTargets(c fiber.Ctx) error {
	d, err := fext.BodyVarser[MonthlyTargetBatchIn](c)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: err.Error()}
	}
	models := make([]db.MonthlyTarget, len(d.Items))
	for i, item := range d.Items {
		m, merr := normalizeMonthlyTargetModel(item)
		if merr != nil {
			return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: fmt.Sprintf("items[%d]: %v", i, merr)}
		}
		models[i] = m
	}

	out := make([]MonthlyTargetOut, 0, len(models))
	err = db.Tx.Transaction(func(tx *gorm.DB) error {
		for i := range models {
			if err := db.UpsertMonthlyTarget(tx, &models[i]); err != nil {
				return err
			}
			var saved db.MonthlyTarget
			if err := tx.Where("month = ? AND channel = ?", models[i].Month, models[i].Channel).First(&saved).Error; err == nil {
				out = append(out, toMonthlyTargetOut(saved))
			} else {
				out = append(out, toMonthlyTargetOut(models[i]))
			}
		}
		return nil
	})
	if err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.UpdateFailed, Message: "Failed to batch upsert monthly targets", System: err}
	}
	return c.JSON(MonthlyTargetBatchOut{Upserted: len(out), Items: out})
}

// @Summary		Update Monthly Target by ID
// @Description	Updates an existing monthly target record by ID.
// @Tags			a-root-revenue-cfg
// @ID				RevenueCfg__updateMonthlyTarget
// @Accept			json
// @Produce		json
// @Param			id		path	int				true	"Target ID"
// @Param			data	body	MonthlyTargetIn	true	"Updated monthly target"
// @Security		Bearer
// @Success		200	{object}	MonthlyTargetOut
// @Failure		400	{object}	fext.Fail
// @Failure		404	{object}	fext.Fail
// @Failure		409	{object}	fext.Fail
// @Failure		500	{object}	fext.Fail
// @Router			/root/api/v1/revenue-cfg/monthly-targets/{id} [put]
func UpdateMonthlyTarget(c fiber.Ctx) error {
	id, err := parsePositiveUintParam(c, "id")
	if err != nil {
		return err
	}
	var existing db.MonthlyTarget
	if err := db.Tx.Where("id = ?", id).First(&existing).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return &fext.Fail{Status: fiber.StatusNotFound, Code: internal.RecordNotFound, Message: "Record not found"}
		}
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.OperationFailed, Message: "Operation failed", System: err}
	}
	d, err := fext.BodyVarser[MonthlyTargetIn](c)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: err.Error()}
	}
	rec, err := normalizeMonthlyTargetModel(d)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: err.Error()}
	}
	if orms.Exists[db.MonthlyTarget](db.Tx.Where("month = ? AND channel = ? AND id != ?", rec.Month, rec.Channel, existing.ID)) {
		return &fext.Fail{Status: fiber.StatusConflict, Code: internal.RecordConflict, Message: "Monthly target with the same (month, channel) already exists"}
	}
	if err := db.Tx.Model(&existing).Updates(map[string]any{
		"month":         rec.Month,
		"channel":       rec.Channel,
		"target_amount": rec.TargetAmount,
		"plan_name":     rec.PlanName,
		"source":        rec.Source,
		"synced_at":     rec.SyncedAt,
	}).Error; err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.UpdateFailed, Message: "Update failed", System: err}
	}
	_ = db.Tx.Where("id = ?", existing.ID).First(&existing).Error
	return c.JSON(toMonthlyTargetOut(existing))
}

// @Summary		Delete Monthly Target
// @Description	Deletes a monthly target by ID.
// @Tags			a-root-revenue-cfg
// @ID				RevenueCfg__deleteMonthlyTarget
// @Produce		json
// @Param			id	path	int	true	"Target ID"
// @Security		Bearer
// @Success		200	{object}	map[string]string
// @Failure		400	{object}	fext.Fail
// @Failure		404	{object}	fext.Fail
// @Failure		500	{object}	fext.Fail
// @Router			/root/api/v1/revenue-cfg/monthly-targets/{id} [delete]
func DeleteMonthlyTarget(c fiber.Ctx) error {
	id, err := parsePositiveUintParam(c, "id")
	if err != nil {
		return err
	}
	var existing db.MonthlyTarget
	if err := db.Tx.Where("id = ?", id).First(&existing).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return &fext.Fail{Status: fiber.StatusNotFound, Code: internal.RecordNotFound, Message: "Record not found"}
		}
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.OperationFailed, Message: "Operation failed", System: err}
	}
	if err := db.Tx.Where("id = ?", existing.ID).Delete(&db.MonthlyTarget{}).Error; err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.RemoveFailed, Message: "Delete failed", System: err}
	}
	return c.JSON(map[string]string{"message": "ok"})
}

// ==================== Monthly Settlements & KOL CPS Details ====================

type MonthlySettlementIn struct {
	Channel            string           `json:"channel"              validate:"max=32"`
	SellerID           string           `json:"seller_id"            validate:"max=64"`
	Month              string           `json:"month"                validate:"required,len=7"`
	ServiceFeeActual   *decimal.Decimal `json:"service_fee_actual"   validate:"required" swaggertype:"string"`
	CommissionActual   *decimal.Decimal `json:"commission_actual"    swaggertype:"string"`
	GoodsAmountActual  *decimal.Decimal `json:"goods_amount_actual"  swaggertype:"string"`
	RefundAmountActual *decimal.Decimal `json:"refund_amount_actual" swaggertype:"string"`
	FreightCostActual  *decimal.Decimal `json:"freight_cost_actual"  swaggertype:"string"`
}

type MonthlySettlementOut struct {
	ID                 uint                    `json:"id"`
	Channel            string                  `json:"channel"`
	SellerID           string                  `json:"seller_id"`
	Month              string                  `json:"month"`
	BillStatus         db.SettlementBillStatus `json:"bill_status"`
	Source             string                  `json:"source"`
	ServiceFeeActual   *decimal.Decimal        `json:"service_fee_actual,omitempty" swaggertype:"string"`
	CommissionActual   *decimal.Decimal        `json:"commission_actual,omitempty" swaggertype:"string"`
	GoodsAmountActual  *decimal.Decimal        `json:"goods_amount_actual,omitempty" swaggertype:"string"`
	RefundAmountActual *decimal.Decimal        `json:"refund_amount_actual,omitempty" swaggertype:"string"`
	FreightCostActual  *decimal.Decimal        `json:"freight_cost_actual,omitempty" swaggertype:"string"`
	RowCount           int                     `json:"row_count"`
	SyncedAt           *time.Time              `json:"synced_at,omitempty"`
	LastError          string                  `json:"last_error,omitempty"`
	UpdatedAt          time.Time               `json:"updated_at"`
}

type OrderCpsOut struct {
	ID                  uint            `json:"id"`
	Channel             string          `json:"channel"`
	SellerID            string          `json:"seller_id"`
	ExtOrderID          string          `json:"ext_order_id"`
	KolUserID           string          `json:"kol_user_id"`
	DetailKey           string          `json:"detail_key"`
	KolUserName         string          `json:"kol_user_name"`
	DealTotalAmount     decimal.Decimal `json:"deal_total_amount" swaggertype:"string"`
	ReturnTotalAmount   decimal.Decimal `json:"return_total_amount" swaggertype:"string"`
	TaxTotalAmount      decimal.Decimal `json:"tax_total_amount" swaggertype:"string"`
	CarryingTotalAmount decimal.Decimal `json:"carrying_total_amount" swaggertype:"string"`
	SellerRate          decimal.Decimal `json:"seller_rate" swaggertype:"string"`
	KolUserRate         decimal.Decimal `json:"kol_user_rate" swaggertype:"string"`
	KolCommissionAmount decimal.Decimal `json:"kol_commission_amount" swaggertype:"string"`
	SettleStatus        int             `json:"settle_status"`
	OrderTime           *time.Time      `json:"order_time,omitempty"`
	FinishTime          *time.Time      `json:"finish_time,omitempty"`
	CanSettleTime       *time.Time      `json:"can_settle_time,omitempty"`
	SettleTime          *time.Time      `json:"settle_time,omitempty"`
}

func toMonthlySettlementOut(m db.FactSettlementMonthly) MonthlySettlementOut {
	return MonthlySettlementOut{
		ID:                 m.ID,
		Channel:            m.Channel,
		SellerID:           m.SellerID,
		Month:              m.Month,
		BillStatus:         m.BillStatus,
		Source:             m.Source,
		ServiceFeeActual:   m.ServiceFeeActual,
		CommissionActual:   m.CommissionActual,
		GoodsAmountActual:  m.GoodsAmountActual,
		RefundAmountActual: m.RefundAmountActual,
		FreightCostActual:  m.FreightCostActual,
		RowCount:           m.RowCount,
		SyncedAt:           m.SyncedAt,
		LastError:          m.LastError,
		UpdatedAt:          m.UpdatedAt,
	}
}

// @Summary		List Monthly Settlements
// @Description	Lists monthly settlement bills synced from XHS or manually recorded to replace the 6% service fee estimate.
// @Tags			a-root-revenue-cfg
// @ID				RevenueCfg__listSettlements
// @Produce		json
// @Param			channel	query	string	false	"Channel filter"
// @Param			month	query	string	false	"Month filter (YYYY-MM)"
// @Security		Bearer
// @Success		200	{array}		MonthlySettlementOut
// @Failure		500	{object}	fext.Fail
// @Router			/root/api/v1/revenue-cfg/settlements [get]
func ListMonthlySettlements(c fiber.Ctx) error {
	q := db.Tx.Model(&db.FactSettlementMonthly{})
	if ch := strings.TrimSpace(c.Query("channel")); ch != "" {
		q = q.Where("channel = ?", ch)
	}
	if m := strings.TrimSpace(c.Query("month")); m != "" {
		q = q.Where("month = ?", m)
	}
	var rows []db.FactSettlementMonthly
	if err := q.Order("month desc, channel asc, seller_id asc").Find(&rows).Error; err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.OperationFailed, Message: "Failed to list settlements", System: err}
	}
	out := make([]MonthlySettlementOut, len(rows))
	for i, r := range rows {
		out[i] = toMonthlySettlementOut(r)
	}
	return c.JSON(out)
}

// @Summary		Upsert Monthly Settlement Manually
// @Description	Manually records or overrides a parsed monthly actual service fee for a (channel, seller_id, month).
// @Tags			a-root-revenue-cfg
// @ID				RevenueCfg__upsertSettlement
// @Accept			json
// @Produce		json
// @Param			data	body	MonthlySettlementIn	true	"Monthly settlement values"
// @Security		Bearer
// @Success		200	{object}	MonthlySettlementOut
// @Failure		400	{object}	fext.Fail
// @Failure		409	{object}	fext.Fail
// @Failure		500	{object}	fext.Fail
// @Router			/root/api/v1/revenue-cfg/settlements [put]
func UpsertMonthlySettlement(c fiber.Ctx) error {
	d, err := fext.BodyVarser[MonthlySettlementIn](c)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: err.Error()}
	}
	month := strings.TrimSpace(d.Month)
	if _, merr := revenue.DaysInMonth(month); merr != nil {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: "month must be YYYY-MM"}
	}
	if d.ServiceFeeActual == nil || d.ServiceFeeActual.IsNegative() {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: "service_fee_actual is required and must be non-negative"}
	}
	if d.FreightCostActual != nil && d.FreightCostActual.IsNegative() {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: "freight_cost_actual must be non-negative"}
	}
	ch := strings.TrimSpace(d.Channel)
	if ch == "" {
		ch = db.ChannelXHS
	}
	seller := strings.TrimSpace(d.SellerID)
	if seller == "" {
		seller = "manual"
	}

	// Prevent a pseudo-seller "manual" row from coexisting with synced seller rows in the same (channel, month),
	// which would cause BuildSettlementIndex to sum manual_fee + synced_fee (double counting).
	if seller == "manual" {
		var syncedCount int64
		if err := db.Tx.Model(&db.FactSettlementMonthly{}).
			Where("channel = ? AND month = ? AND seller_id <> ?", ch, month, "manual").
			Count(&syncedCount).Error; err != nil {
			return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.OperationFailed, Message: "Failed to check existing settlements", System: err}
		}
		if syncedCount > 0 {
			return &fext.Fail{Status: fiber.StatusConflict, Code: internal.RecordConflict, Message: "Synced seller settlement rows already exist for this channel/month; specify seller_id to override without double-counting"}
		}
	}

	now := time.Now()
	fee := d.ServiceFeeActual.Round(2)

	var saved db.FactSettlementMonthly
	if err := db.Tx.Transaction(func(tx *gorm.DB) error {
		var existing db.FactSettlementMonthly
		findErr := tx.Where("channel = ? AND seller_id = ? AND month = ?", ch, seller, month).First(&existing).Error
		if findErr != nil && findErr != gorm.ErrRecordNotFound {
			return findErr
		}
		if findErr == nil {
			// Partial update: preserve existing bill metadata (row_count, raw_meta_json, download_url, last_error)
			// and any optional actual amount fields omitted from this manual override request.
			updates := map[string]any{
				"bill_status":        db.SettlementStatusParsed,
				"source":             "manual",
				"service_fee_actual": fee,
				"synced_at":          now,
				"updated_at":         now,
			}
			if d.CommissionActual != nil {
				v := d.CommissionActual.Round(2)
				updates["commission_actual"] = v
			}
			if d.GoodsAmountActual != nil {
				v := d.GoodsAmountActual.Round(2)
				updates["goods_amount_actual"] = v
			}
			if d.RefundAmountActual != nil {
				v := d.RefundAmountActual.Round(2)
				updates["refund_amount_actual"] = v
			}
			if d.FreightCostActual != nil {
				v := d.FreightCostActual.Round(2)
				updates["freight_cost_actual"] = v
			}
			if err := tx.Model(&db.FactSettlementMonthly{}).Where("id = ?", existing.ID).Updates(updates).Error; err != nil {
				return err
			}
			return tx.Where("id = ?", existing.ID).First(&saved).Error
		}

		rec := db.FactSettlementMonthly{
			Channel:          ch,
			SellerID:         seller,
			Month:            month,
			BillStatus:       db.SettlementStatusParsed,
			Source:           "manual",
			ServiceFeeActual: &fee,
			SyncedAt:         &now,
		}
		if d.CommissionActual != nil {
			v := d.CommissionActual.Round(2)
			rec.CommissionActual = &v
		}
		if d.GoodsAmountActual != nil {
			v := d.GoodsAmountActual.Round(2)
			rec.GoodsAmountActual = &v
		}
		if d.RefundAmountActual != nil {
			v := d.RefundAmountActual.Round(2)
			rec.RefundAmountActual = &v
		}
		if d.FreightCostActual != nil {
			v := d.FreightCostActual.Round(2)
			rec.FreightCostActual = &v
		}
		if err := tx.Create(&rec).Error; err != nil {
			return err
		}
		saved = rec
		return nil
	}); err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.UpdateFailed, Message: "Failed to save monthly settlement", System: err}
	}
	return c.JSON(toMonthlySettlementOut(saved))
}

// @Summary		List KOL CPS Commission Details
// @Description	Paginated list of KOL/affiliate CPS settlement details synced from XHS.
// @Tags			a-root-revenue-cfg
// @ID				RevenueCfg__listCpsDetails
// @Produce		json
// @Param			page		query	int		false	"Page number"	default(1)
// @Param			size		query	int		false	"Page size"		default(20)
// @Param			ext_order_id	query	string	false	"Filter by external order ID"
// @Param			kol_user_id	query	string	false	"Filter by KOL user ID"
// @Security		Bearer
// @Success		200	{object}	orms.Page[OrderCpsOut]
// @Failure		500	{object}	fext.Fail
// @Router			/root/api/v1/revenue-cfg/cps-details [get]
func ListOrderCpsDetails(c fiber.Ctx) error {
	pgn := parsePagination(c)
	q := db.Tx.Model(&db.FactOrderCps{})
	if oid := strings.TrimSpace(c.Query("ext_order_id")); oid != "" {
		q = q.Where("ext_order_id = ?", oid)
	}
	if kol := strings.TrimSpace(c.Query("kol_user_id")); kol != "" {
		q = q.Where("kol_user_id = ?", kol)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.OperationFailed, Message: "Failed to count CPS details", System: err}
	}
	var rows []db.FactOrderCps
	offset := (pgn.Page - 1) * pgn.Size
	if err := q.Order("id desc").Offset(offset).Limit(pgn.Size).Find(&rows).Error; err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.OperationFailed, Message: "Failed to list CPS details", System: err}
	}
	out := make([]OrderCpsOut, len(rows))
	for i, r := range rows {
		out[i] = OrderCpsOut{
			ID:                  r.ID,
			Channel:             r.Channel,
			SellerID:            r.SellerID,
			ExtOrderID:          r.ExtOrderID,
			KolUserID:           r.KolUserID,
			DetailKey:           r.DetailKey,
			KolUserName:         r.KolUserName,
			DealTotalAmount:     r.DealTotalAmount,
			ReturnTotalAmount:   r.ReturnTotalAmount,
			TaxTotalAmount:      r.TaxTotalAmount,
			CarryingTotalAmount: r.CarryingTotalAmount,
			SellerRate:          r.SellerRate,
			KolUserRate:         r.KolUserRate,
			KolCommissionAmount: r.KolCommissionAmount,
			SettleStatus:        r.SettleStatus,
			OrderTime:           r.OrderTime,
			FinishTime:          r.FinishTime,
			CanSettleTime:       r.CanSettleTime,
			SettleTime:          r.SettleTime,
		}
	}
	return c.JSON(orms.Page[OrderCpsOut]{
		Total:   total,
		Page:    int64(pgn.Page),
		Content: out,
	})
}

func parsePositiveUintParam(c fiber.Ctx, name string) (uint, error) {
	raw := strings.TrimSpace(c.Params(name))
	v, err := strconv.ParseUint(raw, 10, 64)
	if err != nil || v == 0 {
		return 0, &fext.Fail{
			Status:  fiber.StatusBadRequest,
			Code:    internal.InvalidData,
			Message: fmt.Sprintf("invalid %s parameter: expected positive integer", name),
		}
	}
	return uint(v), nil
}

func parsePagination(c fiber.Ctx) orms.Pagination {
	page, _ := strconv.Atoi(c.Query("page", "1"))
	size, _ := strconv.Atoi(c.Query("size", "20"))
	if page <= 0 {
		page = 1
	}
	if size <= 0 {
		size = 20
	}
	if size > 200 {
		size = 200
	}
	return orms.Pagination{Page: page, Size: size}
}
