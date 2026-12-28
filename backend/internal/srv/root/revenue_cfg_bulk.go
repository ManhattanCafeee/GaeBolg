package root

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/db"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/service/revenue"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/service/tabular"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/srv/internal"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/task"

	"github.com/gofiber/fiber/v3"
	"github.com/natholdallas/natools4go/fext"
	"github.com/natholdallas/natools4go/orms"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const SystemConfigKeyFreightRates = "revenue.freight_cost_rates"

type BulkRowError struct {
	Row     int    `json:"row"`
	Field   string `json:"field,omitempty"`
	Message string `json:"message"`
}

type BulkImportOut struct {
	DryRun     bool           `json:"dry_run"`
	TotalRows  int            `json:"total_rows"`
	ValidRows  int            `json:"valid_rows"`
	Upserted   int            `json:"upserted"`
	Skipped    int            `json:"skipped"`
	DwsRebuilt bool           `json:"dws_rebuilt"`
	Errors     []BulkRowError `json:"errors,omitempty"`
}

type FreightRateItem struct {
	Channel           string          `json:"channel"             validate:"required,max=32"`
	ForwardPerPackage decimal.Decimal `json:"forward_per_package" swaggertype:"string"`
	ReversePerRefund  decimal.Decimal `json:"reverse_per_refund"  swaggertype:"string"`
}

type FreightRatesPayload struct {
	Rates []FreightRateItem `json:"rates" validate:"required,dive"`
}

type InventorySnapshotOut struct {
	ID               uint             `json:"id"`
	SnapshotDate     string           `json:"snapshot_date"`
	Channel          string           `json:"channel"`
	SellerID         string           `json:"seller_id"`
	ExtItemID        string           `json:"ext_item_id"`
	ExtSkuCode       string           `json:"ext_sku_code"`
	ProductName      string           `json:"product_name"`
	IP               string           `json:"ip"`
	Category         string           `json:"category"`
	StockQty         int              `json:"stock_qty"`
	Buyable          bool             `json:"buyable"`
	UnitCostSnapshot *decimal.Decimal `json:"unit_cost_snapshot,omitempty" swaggertype:"string"`
	Source           string           `json:"source"`
	SyncedAt         time.Time        `json:"synced_at"`
}

// @Summary		Export SKU Dimension Mappings (CSV)
// @Description	Exports sku_dim_mappings as UTF-8 BOM CSV for Excel editing (unit_cost, IP, category, module_override, is_presale).
// @Tags			a-root-revenue-cfg
// @ID				RevenueCfg__exportSkuMappings
// @Produce		text/csv
// @Param			channel			query	string	false	"Filter by channel"
// @Param			missing_cost	query	bool	false	"Only export SKUs missing unit_cost"
// @Param			unmapped_ip		query	bool	false	"Only export SKUs with IP 未分类 or empty"
// @Security		Bearer
// @Success		200	{file}		binary
// @Failure		500	{object}	fext.Fail
// @Router			/root/api/v1/revenue-cfg/sku-mappings/export [get]
func ExportSkuMappingsCSV(c fiber.Ctx) error {
	q := db.Tx.Model(&db.SkuDimMapping{})
	if ch := strings.TrimSpace(c.Query("channel")); ch != "" {
		q = q.Where("channel = ?", ch)
	}
	if parseQueryBool(c.Query("missing_cost")) {
		q = q.Where("unit_cost IS NULL")
	}
	if parseQueryBool(c.Query("unmapped_ip")) {
		q = q.Where("ip = '' OR ip = ?", revenue.DefaultDimUnknown)
	}
	var rows []db.SkuDimMapping
	if err := q.Order("channel asc, ext_item_id asc, ext_sku_code asc").Limit(tabular.MaxRows).Find(&rows).Error; err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.OperationFailed, Message: "Failed to query SKU mappings", System: err}
	}

	headers := []string{"channel", "ext_item_id", "ext_sku_code", "erp_code", "barcode", "product_name", "ip", "category", "module_override", "is_presale", "unit_cost"}
	data := make([][]string, 0, len(rows))
	for _, r := range rows {
		preStr := ""
		if r.IsPresale != nil {
			preStr = strconv.FormatBool(*r.IsPresale)
		}
		costStr := ""
		if r.UnitCost != nil {
			costStr = r.UnitCost.StringFixed(2)
		}
		data = append(data, []string{
			r.Channel, r.ExtItemID, r.ExtSkuCode, r.ErpCode, r.Barcode,
			r.ProductName, r.IP, r.Category, r.ModuleOverride, preStr, costStr,
		})
	}
	csvBytes, err := tabular.WriteCSVWithBOM(headers, data)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.OperationFailed, Message: "Failed to encode CSV", System: err}
	}
	c.Set("Content-Type", "text/csv; charset=utf-8")
	c.Set("Content-Disposition", `attachment; filename="sku_dim_mappings.csv"`)
	return c.Send(csvBytes)
}

// @Summary		Import SKU Dimension Mappings (CSV / XLSX)
// @Description	Bulk imports SKU IP, category, module_override, is_presale, and unit_cost from uploaded CSV or XLSX.
// @Tags			a-root-revenue-cfg
// @ID				RevenueCfg__importSkuMappings
// @Accept			multipart/form-data
// @Produce		json
// @Param			file		formData	file	true	"CSV (UTF-8/GBK) or XLSX file"
// @Param			dry_run		query		bool	false	"Validate only without persisting"
// @Param			rebuild_dws	query		bool	false	"Trigger async DWS rebuild for touched channels after import"
// @Security		Bearer
// @Success		200	{object}	BulkImportOut
// @Failure		400	{object}	fext.Fail
// @Failure		500	{object}	fext.Fail
// @Router			/root/api/v1/revenue-cfg/sku-mappings/import [post]
func ImportSkuMappingsTable(c fiber.Ctx) error {
	rawBytes, err := readUploadedTableFile(c)
	if err != nil {
		return err
	}
	headers, rows, err := tabular.ParseTable(rawBytes)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: err.Error()}
	}
	idx := tabular.MapHeaders(headers)
	dryRun := parseQueryBool(c.Query("dry_run"))
	rebuildDws := parseQueryBool(c.Query("rebuild_dws"))

	type parsedSkuRow struct {
		channel        string
		extItemID      string
		extSkuCode     string
		erpCode        string
		productName    string
		ip             string
		category       string
		moduleOverride string
		isPresale      *bool
		hasPresale     bool
		unitCost       *decimal.Decimal
		hasUnitCost    bool
	}

	out := BulkImportOut{DryRun: dryRun, TotalRows: len(rows)}
	valid := make([]parsedSkuRow, 0, len(rows))
	channelsTouched := make(map[string]struct{})

	for i, row := range rows {
		rowNum := i + 2 // 1-based incl. header
		itemID, _ := tabular.Cell(row, idx, "ext_item_id", "item_id", "商品id", "商品编号")
		if itemID == "" {
			out.Skipped++
			out.Errors = append(out.Errors, BulkRowError{Row: rowNum, Field: "ext_item_id", Message: "ext_item_id is required"})
			continue
		}
		ch, _ := tabular.Cell(row, idx, "channel", "渠道")
		if ch == "" {
			ch = db.ChannelXHS
		}
		skuCode, _ := tabular.Cell(row, idx, "ext_sku_code", "sku_code", "skucode", "小红书编码")
		erpCode, _ := tabular.Cell(row, idx, "erp_code", "erp编码")
		prodName, _ := tabular.Cell(row, idx, "product_name", "商品名称")
		ip, _ := tabular.Cell(row, idx, "ip", "ip名")
		cat, _ := tabular.Cell(row, idx, "category", "品类")
		modOv, _ := tabular.Cell(row, idx, "module_override", "模块覆写", "业务模块")

		var parsed parsedSkuRow
		parsed.channel = ch
		parsed.extItemID = itemID
		parsed.extSkuCode = skuCode
		parsed.erpCode = erpCode
		parsed.productName = prodName
		parsed.ip = ip
		parsed.category = cat
		parsed.moduleOverride = modOv

		if preStr, ok := tabular.Cell(row, idx, "is_presale", "是否预售"); ok && preStr != "" {
			b, berr := parseFlexibleBool(preStr)
			if berr != nil {
				out.Skipped++
				out.Errors = append(out.Errors, BulkRowError{Row: rowNum, Field: "is_presale", Message: berr.Error()})
				continue
			}
			parsed.isPresale = &b
			parsed.hasPresale = true
		}

		if costStr, ok := tabular.Cell(row, idx, "unit_cost", "进货价", "单位成本", "成本价"); ok && costStr != "" {
			d, derr := decimal.NewFromString(strings.ReplaceAll(costStr, ",", ""))
			if derr != nil || d.IsNegative() {
				out.Skipped++
				out.Errors = append(out.Errors, BulkRowError{Row: rowNum, Field: "unit_cost", Message: fmt.Sprintf("invalid non-negative unit_cost %q", costStr)})
				continue
			}
			r := d.Round(2)
			parsed.unitCost = &r
			parsed.hasUnitCost = true
		}

		valid = append(valid, parsed)
		channelsTouched[ch] = struct{}{}
	}
	out.ValidRows = len(valid)
	if dryRun || len(valid) == 0 {
		return c.JSON(out)
	}

	if err := db.Tx.Transaction(func(tx *gorm.DB) error {
		for _, item := range valid {
			var existing db.SkuDimMapping
			findErr := tx.Where("channel = ? AND ext_item_id = ? AND ext_sku_code = ?", item.channel, item.extItemID, item.extSkuCode).
				First(&existing).Error
			if findErr != nil && findErr != gorm.ErrRecordNotFound {
				return findErr
			}
			if findErr == gorm.ErrRecordNotFound {
				ip := item.ip
				if ip == "" {
					ip = revenue.DefaultDimUnknown
				}
				cat := item.category
				if cat == "" {
					cat = revenue.DefaultDimUnknown
				}
				rec := db.SkuDimMapping{
					Channel:        item.channel,
					ExtItemID:      item.extItemID,
					ExtSkuCode:     item.extSkuCode,
					ErpCode:        item.erpCode,
					ProductName:    item.productName,
					IP:             ip,
					Category:       cat,
					ModuleOverride: item.moduleOverride,
					IsPresale:      item.isPresale,
					UnitCost:       item.unitCost,
					MetaSource:     "manual_import",
				}
				if err := tx.Create(&rec).Error; err != nil {
					return err
				}
			} else {
				updates := map[string]any{"meta_source": "manual_import"}
				if item.erpCode != "" {
					updates["erp_code"] = item.erpCode
				}
				if item.productName != "" {
					updates["product_name"] = item.productName
				}
				if item.ip != "" {
					updates["ip"] = item.ip
				}
				if item.category != "" {
					updates["category"] = item.category
				}
				if item.moduleOverride != "" {
					updates["module_override"] = item.moduleOverride
				}
				if item.hasPresale {
					updates["is_presale"] = item.isPresale
				}
				if item.hasUnitCost {
					updates["unit_cost"] = item.unitCost
				}
				if err := tx.Model(&db.SkuDimMapping{}).Where("id = ?", existing.ID).Updates(updates).Error; err != nil {
					return err
				}
			}
			out.Upserted++
		}
		return nil
	}); err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.UpdateFailed, Message: "Failed to import SKU mappings", System: err}
	}

	if rebuildDws {
		out.DwsRebuilt = true
		go func(chs map[string]struct{}) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
			defer cancel()
			for ch := range chs {
				var span struct {
					MinDate string
					MaxDate string
				}
				if err := db.Tx.Model(&db.DwsRevenueDaily{}).
					Select("COALESCE(MIN(biz_date), '') AS min_date, COALESCE(MAX(biz_date), '') AS max_date").
					Where("channel = ?", ch).
					Scan(&span).Error; err == nil && span.MinDate != "" && span.MaxDate != "" {
					_, _ = task.RebuildChannelDWSRange(ctx, ch, span.MinDate, span.MaxDate)
				}
			}
		}(channelsTouched)
	}
	return c.JSON(out)
}

// @Summary		Export Monthly Targets (CSV)
// @Description	Exports monthly_targets as UTF-8 BOM CSV for Excel editing.
// @Tags			a-root-revenue-cfg
// @ID				RevenueCfg__exportMonthlyTargets
// @Produce		text/csv
// @Param			channel	query	string	false	"Filter by channel"
// @Security		Bearer
// @Success		200	{file}		binary
// @Failure		500	{object}	fext.Fail
// @Router			/root/api/v1/revenue-cfg/monthly-targets/export [get]
func ExportMonthlyTargetsCSV(c fiber.Ctx) error {
	q := db.Tx.Model(&db.MonthlyTarget{})
	if ch := strings.TrimSpace(c.Query("channel")); ch != "" {
		q = q.Where("channel = ?", ch)
	}
	var rows []db.MonthlyTarget
	if err := q.Order("month desc, channel asc").Limit(tabular.MaxRows).Find(&rows).Error; err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.OperationFailed, Message: "Failed to query monthly targets", System: err}
	}
	headers := []string{"month", "channel", "target_amount", "source", "plan_name"}
	data := make([][]string, 0, len(rows))
	for _, r := range rows {
		data = append(data, []string{
			r.Month, r.Channel, r.TargetAmount.StringFixed(2), string(r.Source), r.PlanName,
		})
	}
	csvBytes, err := tabular.WriteCSVWithBOM(headers, data)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.OperationFailed, Message: "Failed to encode CSV", System: err}
	}
	c.Set("Content-Type", "text/csv; charset=utf-8")
	c.Set("Content-Disposition", `attachment; filename="monthly_targets.csv"`)
	return c.Send(csvBytes)
}

// @Summary		Import Monthly Targets (CSV / XLSX)
// @Description	Bulk imports monthly channel revenue targets from uploaded CSV or XLSX.
// @Tags			a-root-revenue-cfg
// @ID				RevenueCfg__importMonthlyTargets
// @Accept			multipart/form-data
// @Produce		json
// @Param			file	formData	file	true	"CSV (UTF-8/GBK) or XLSX file"
// @Param			dry_run	query		bool	false	"Validate only without persisting"
// @Security		Bearer
// @Success		200	{object}	BulkImportOut
// @Failure		400	{object}	fext.Fail
// @Failure		500	{object}	fext.Fail
// @Router			/root/api/v1/revenue-cfg/monthly-targets/import [post]
func ImportMonthlyTargetsTable(c fiber.Ctx) error {
	rawBytes, err := readUploadedTableFile(c)
	if err != nil {
		return err
	}
	headers, rows, err := tabular.ParseTable(rawBytes)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: err.Error()}
	}
	idx := tabular.MapHeaders(headers)
	dryRun := parseQueryBool(c.Query("dry_run"))

	out := BulkImportOut{DryRun: dryRun, TotalRows: len(rows)}
	valid := make([]db.MonthlyTarget, 0, len(rows))
	now := time.Now()

	for i, row := range rows {
		rowNum := i + 2
		month, _ := tabular.Cell(row, idx, "month", "月份")
		if _, merr := revenue.DaysInMonth(month); merr != nil {
			out.Skipped++
			out.Errors = append(out.Errors, BulkRowError{Row: rowNum, Field: "month", Message: fmt.Sprintf("invalid YYYY-MM month %q", month)})
			continue
		}
		ch, _ := tabular.Cell(row, idx, "channel", "渠道")
		if ch == "" {
			ch = db.ChannelXHS
		}
		amtStr, _ := tabular.Cell(row, idx, "target_amount", "目标金额", "目标")
		amt, aerr := decimal.NewFromString(strings.ReplaceAll(amtStr, ",", ""))
		if aerr != nil || amt.IsNegative() {
			out.Skipped++
			out.Errors = append(out.Errors, BulkRowError{Row: rowNum, Field: "target_amount", Message: fmt.Sprintf("invalid non-negative target_amount %q", amtStr)})
			continue
		}
		srcStr, _ := tabular.Cell(row, idx, "source", "来源")
		src := db.MonthlyTargetSourceManual
		if strings.EqualFold(srcStr, string(db.MonthlyTargetSourcePlanAPI)) {
			src = db.MonthlyTargetSourcePlanAPI
		}
		planName, _ := tabular.Cell(row, idx, "plan_name", "计划名称")
		valid = append(valid, db.MonthlyTarget{
			Month:        month,
			Channel:      ch,
			TargetAmount: amt.Round(2),
			Source:       src,
			PlanName:     planName,
			SyncedAt:     &now,
		})
	}
	out.ValidRows = len(valid)
	if dryRun || len(valid) == 0 {
		return c.JSON(out)
	}

	if err := db.Tx.Transaction(func(tx *gorm.DB) error {
		for i := range valid {
			if err := tx.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "month"}, {Name: "channel"}},
				DoUpdates: clause.AssignmentColumns([]string{"target_amount", "source", "plan_name", "synced_at", "updated_at"}),
			}).Create(&valid[i]).Error; err != nil {
				return err
			}
			out.Upserted++
		}
		return nil
	}); err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.UpdateFailed, Message: "Failed to import monthly targets", System: err}
	}
	return c.JSON(out)
}

// @Summary		Get Configurable Freight Cost Rates
// @Description	Returns per-channel estimated forward per-package and reverse per-refund freight cost rates.
// @Tags			a-root-revenue-cfg
// @ID				RevenueCfg__getFreightRates
// @Produce		json
// @Security		Bearer
// @Success		200	{object}	FreightRatesPayload
// @Failure		500	{object}	fext.Fail
// @Router			/root/api/v1/revenue-cfg/freight-rates [get]
func GetFreightRates(c fiber.Ctx) error {
	rates, err := loadFreightRatesFromDB()
	if err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.OperationFailed, Message: "Failed to read freight rates", System: err}
	}
	return c.JSON(FreightRatesPayload{Rates: rates})
}

// @Summary		Update Configurable Freight Cost Rates
// @Description	Saves per-channel estimated forward per-package and reverse per-refund freight cost rates.
// @Tags			a-root-revenue-cfg
// @ID				RevenueCfg__updateFreightRates
// @Accept			json
// @Produce		json
// @Param			data	body	FreightRatesPayload	true	"Per-channel freight cost rates"
// @Security		Bearer
// @Success		200	{object}	FreightRatesPayload
// @Failure		400	{object}	fext.Fail
// @Failure		500	{object}	fext.Fail
// @Router			/root/api/v1/revenue-cfg/freight-rates [put]
func UpdateFreightRates(c fiber.Ctx) error {
	d, err := fext.BodyVarser[FreightRatesPayload](c)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: err.Error()}
	}
	cleaned := make([]FreightRateItem, 0, len(d.Rates))
	seen := make(map[string]struct{}, len(d.Rates))
	for _, item := range d.Rates {
		ch := strings.TrimSpace(item.Channel)
		if ch == "" {
			return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: "channel is required"}
		}
		if item.ForwardPerPackage.IsNegative() || item.ReversePerRefund.IsNegative() {
			return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: "freight rates must be non-negative"}
		}
		if _, dup := seen[ch]; dup {
			return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: "duplicate channel: " + ch}
		}
		seen[ch] = struct{}{}
		cleaned = append(cleaned, FreightRateItem{
			Channel:           ch,
			ForwardPerPackage: item.ForwardPerPackage.Round(2),
			ReversePerRefund:  item.ReversePerRefund.Round(2),
		})
	}
	raw, err := json.Marshal(cleaned)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.UpdateFailed, Message: "Failed to encode freight rates", System: err}
	}
	if err := db.SetSystemConfig(
		db.Tx,
		SystemConfigKeyFreightRates,
		string(raw),
		"Per-channel estimated forward per-package and reverse per-refund freight cost rates",
	); err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.UpdateFailed, Message: "Failed to save freight rates", System: err}
	}
	return c.JSON(FreightRatesPayload{Rates: cleaned})
}

// @Summary		List Daily Inventory Snapshots
// @Description	Paginated list of point-in-time SKU inventory snapshots (fact_inventory_daily).
// @Tags			a-root-revenue-cfg
// @ID				RevenueCfg__listInventorySnapshots
// @Produce		json
// @Param			page			query	int		false	"Page number"	default(1)
// @Param			size			query	int		false	"Page size"		default(20)
// @Param			snapshot_date	query	string	false	"Filter by YYYY-MM-DD snapshot date"
// @Param			channel			query	string	false	"Filter by channel"
// @Param			ip				query	string	false	"Filter by IP"
// @Param			category		query	string	false	"Filter by category"
// @Param			missing_cost	query	bool	false	"Filter rows with missing unit_cost_snapshot"
// @Security		Bearer
// @Success		200	{object}	orms.Page[InventorySnapshotOut]
// @Failure		500	{object}	fext.Fail
// @Router			/root/api/v1/revenue-cfg/inventory-snapshots [get]
func ListInventorySnapshots(c fiber.Ctx) error {
	pgn := parsePagination(c)
	q := db.Tx.Model(&db.FactInventoryDaily{})
	if d := strings.TrimSpace(c.Query("snapshot_date")); d != "" {
		q = q.Where("snapshot_date = ?", d)
	}
	if ch := strings.TrimSpace(c.Query("channel")); ch != "" {
		q = q.Where("channel = ?", ch)
	}
	if ip := strings.TrimSpace(c.Query("ip")); ip != "" {
		q = q.Where("ip = ?", ip)
	}
	if cat := strings.TrimSpace(c.Query("category")); cat != "" {
		q = q.Where("category = ?", cat)
	}
	if parseQueryBool(c.Query("missing_cost")) {
		q = q.Where("unit_cost_snapshot IS NULL AND stock_qty > 0")
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.OperationFailed, Message: "Failed to count inventory snapshots", System: err}
	}
	var rows []db.FactInventoryDaily
	offset := (pgn.Page - 1) * pgn.Size
	if err := q.Order("snapshot_date desc, stock_qty desc, id asc").Offset(offset).Limit(pgn.Size).Find(&rows).Error; err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.OperationFailed, Message: "Failed to list inventory snapshots", System: err}
	}
	out := make([]InventorySnapshotOut, len(rows))
	for i, r := range rows {
		out[i] = InventorySnapshotOut{
			ID:               r.ID,
			SnapshotDate:     r.SnapshotDate,
			Channel:          r.Channel,
			SellerID:         r.SellerID,
			ExtItemID:        r.ExtItemID,
			ExtSkuCode:       r.ExtSkuCode,
			ProductName:      r.ProductName,
			IP:               r.IP,
			Category:         r.Category,
			StockQty:         r.StockQty,
			Buyable:          r.Buyable,
			UnitCostSnapshot: r.UnitCostSnapshot,
			Source:           r.Source,
			SyncedAt:         r.SyncedAt,
		}
	}
	return c.JSON(orms.Page[InventorySnapshotOut]{
		Total:   total,
		Page:    int64(pgn.Page),
		Content: out,
	})
}

func loadFreightRatesFromDB() ([]FreightRateItem, error) {
	var cfg db.SystemConfig
	err := db.Tx.Where("config_key = ?", SystemConfigKeyFreightRates).First(&cfg).Error
	if err == gorm.ErrRecordNotFound {
		return []FreightRateItem{}, nil
	}
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(cfg.Value) == "" {
		return []FreightRateItem{}, nil
	}
	var items []FreightRateItem
	if err := json.Unmarshal([]byte(cfg.Value), &items); err != nil {
		return nil, err
	}
	return items, nil
}

func readUploadedTableFile(c fiber.Ctx) ([]byte, error) {
	fh, err := c.FormFile("file")
	if err != nil {
		return nil, &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: "multipart form field 'file' is required"}
	}
	if fh.Size > tabular.MaxFileBytes {
		return nil, &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: fmt.Sprintf("file exceeds maximum %d bytes", tabular.MaxFileBytes)}
	}
	f, err := fh.Open()
	if err != nil {
		return nil, &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: "failed to open uploaded file"}
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, tabular.MaxFileBytes+1))
	if err != nil {
		return nil, &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: "failed to read uploaded file"}
	}
	if len(data) > tabular.MaxFileBytes {
		return nil, &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: fmt.Sprintf("file exceeds maximum %d bytes", tabular.MaxFileBytes)}
	}
	return data, nil
}

func parseQueryBool(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func parseFlexibleBool(raw string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes", "y", "是", "预售":
		return true, nil
	case "0", "false", "no", "n", "否", "现货":
		return false, nil
	default:
		return false, fmt.Errorf("invalid boolean %q", raw)
	}
}
