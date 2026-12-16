package store

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/db"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/service/revenue"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

const inClauseChunkSize = 1000

var (
	_ revenue.DwsRepository = (*GormRepository)(nil)
	_ revenue.Repository    = (*GormRepository)(nil)
)

// GormRepository implements revenue.DwsRepository and revenue.Repository backed by MySQL 8.4 via GORM.
type GormRepository struct {
	tx *gorm.DB
}

// NewGormRepository creates a GormRepository.
func NewGormRepository(tx *gorm.DB) *GormRepository {
	return &GormRepository{tx: tx}
}

func dateBounds(startDate, endDate string) (time.Time, time.Time, error) {
	st, err := revenue.ParseDate(startDate)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	ed, err := revenue.ParseDate(endDate)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	return st, ed.AddDate(0, 0, 1), nil
}

// --- revenue.DwsRepository ---

func (r *GormRepository) LoadOrdersForDates(ctx context.Context, channel string, startDate, endDate, timeBasis string) ([]revenue.FactOrderSnapshot, error) {
	startT, endT, err := dateBounds(startDate, endDate)
	if err != nil {
		return nil, err
	}

	timeCol := "pay_time"
	if timeBasis == revenue.TimeBasisOrderTime {
		timeCol = "order_time"
	}

	var orders []db.FactOrder
	q := r.tx.WithContext(ctx).
		Where("channel = ? AND is_paid = ?", channel, true).
		Where(timeCol+" >= ? AND "+timeCol+" < ?", startT, endT).
		Order("id asc")
	if err := q.Find(&orders).Error; err != nil {
		return nil, err
	}
	if len(orders) == 0 {
		return nil, nil
	}

	orderIDs := make([]uint, len(orders))
	for i, o := range orders {
		orderIDs[i] = o.ID
	}

	itemsByOrder := make(map[uint][]revenue.FactOrderItemSnapshot, len(orders))
	for i := 0; i < len(orderIDs); i += inClauseChunkSize {
		end := i + inClauseChunkSize
		if end > len(orderIDs) {
			end = len(orderIDs)
		}
		var rows []db.FactOrderItem
		if err := r.tx.WithContext(ctx).
			Where("order_id IN ?", orderIDs[i:end]).
			Order("id asc").
			Find(&rows).Error; err != nil {
			return nil, err
		}
		for _, it := range rows {
			itemsByOrder[it.OrderID] = append(itemsByOrder[it.OrderID], revenue.FactOrderItemSnapshot{
				ExtItemID:        it.ExtItemID,
				ExtSkuCode:       it.ExtSkuCode,
				ProductName:      it.ProductName,
				IP:               it.IP,
				Category:         it.Category,
				Quantity:         it.Quantity,
				PaidAmount:       it.PaidAmount,
				UnitCostSnapshot: it.UnitCostSnapshot,
			})
		}
	}

	out := make([]revenue.FactOrderSnapshot, 0, len(orders))
	for _, o := range orders {
		out = append(out, revenue.FactOrderSnapshot{
			Channel:      o.Channel,
			ExtOrderID:   o.ExtOrderID,
			Module:       o.Module,
			Stage:        o.Stage,
			OrderTime:    o.OrderTime,
			PayTime:      o.PayTime,
			GoodsAmount:  o.GoodsAmount,
			IsPaid:       o.IsPaid,
			IsRepurchase: o.IsRepurchase,
			Items:        itemsByOrder[o.ID],
		})
	}
	return out, nil
}

func (r *GormRepository) LoadRefundsForDates(ctx context.Context, channel string, startDate, endDate string) ([]revenue.FactRefundSnapshot, error) {
	startT, endT, err := dateBounds(startDate, endDate)
	if err != nil {
		return nil, err
	}

	var refunds []db.FactRefund
	if err := r.tx.WithContext(ctx).
		Where("channel = ? AND is_refunded = ?", channel, true).
		Where("((refund_finish_time >= ? AND refund_finish_time < ?) OR (refund_finish_time IS NULL AND ext_updated_at >= ? AND ext_updated_at < ?))",
			startT, endT, startT, endT).
		Order("id asc").
		Find(&refunds).Error; err != nil {
		return nil, err
	}
	if len(refunds) == 0 {
		return nil, nil
	}

	refundIDs := make([]uint, len(refunds))
	orderIDSet := make(map[string]struct{}, len(refunds))
	extOrderIDs := make([]string, 0, len(refunds))
	for i, rf := range refunds {
		refundIDs[i] = rf.ID
		if rf.ExtOrderID != "" {
			if _, ok := orderIDSet[rf.ExtOrderID]; !ok {
				orderIDSet[rf.ExtOrderID] = struct{}{}
				extOrderIDs = append(extOrderIDs, rf.ExtOrderID)
			}
		}
	}

	itemsByRefund := make(map[uint][]revenue.FactRefundItemSnapshot, len(refunds))
	for i := 0; i < len(refundIDs); i += inClauseChunkSize {
		end := i + inClauseChunkSize
		if end > len(refundIDs) {
			end = len(refundIDs)
		}
		var rows []db.FactRefundItem
		if err := r.tx.WithContext(ctx).
			Where("refund_id IN ?", refundIDs[i:end]).
			Order("id asc").
			Find(&rows).Error; err != nil {
			return nil, err
		}
		for _, it := range rows {
			itemsByRefund[it.RefundID] = append(itemsByRefund[it.RefundID], revenue.FactRefundItemSnapshot{
				ExtItemID:    it.ExtItemID,
				ExtSkuCode:   it.ExtSkuCode,
				ProductName:  it.ProductName,
				IP:           it.IP,
				Category:     it.Category,
				RefundedQty:  it.RefundedQty,
				RefundAmount: it.RefundAmount,
			})
		}
	}

	moduleByOrder := make(map[string]string, len(extOrderIDs))
	for i := 0; i < len(extOrderIDs); i += inClauseChunkSize {
		end := i + inClauseChunkSize
		if end > len(extOrderIDs) {
			end = len(extOrderIDs)
		}
		type orderModRow struct {
			ExtOrderID string `gorm:"column:ext_order_id"`
			Module     string `gorm:"column:module"`
		}
		var modRows []orderModRow
		if err := r.tx.WithContext(ctx).
			Table("fact_orders").
			Select("ext_order_id, module").
			Where("channel = ? AND ext_order_id IN ?", channel, extOrderIDs[i:end]).
			Find(&modRows).Error; err != nil {
			return nil, err
		}
		for _, mr := range modRows {
			moduleByOrder[mr.ExtOrderID] = mr.Module
		}
	}

	out := make([]revenue.FactRefundSnapshot, 0, len(refunds))
	for _, rf := range refunds {
		out = append(out, revenue.FactRefundSnapshot{
			Channel:           rf.Channel,
			ExtRefundID:       rf.ExtRefundID,
			ExtOrderID:        rf.ExtOrderID,
			Module:            moduleByOrder[rf.ExtOrderID],
			Stage:             rf.Stage,
			IsRefunded:        rf.IsRefunded,
			RefundFinishTime:  rf.RefundFinishTime,
			ExtUpdatedAt:      rf.ExtUpdatedAt,
			RefundGoodsAmount: rf.RefundGoodsAmount,
			Items:             itemsByRefund[rf.ID],
		})
	}
	return out, nil
}

func (r *GormRepository) LoadSkuUnitCosts(ctx context.Context, channel string) (map[revenue.SkuCostKey]decimal.Decimal, error) {
	var rows []db.SkuDimMapping
	if err := r.tx.WithContext(ctx).
		Select("ext_item_id, ext_sku_code, unit_cost").
		Where("channel = ? AND unit_cost IS NOT NULL", channel).
		Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make(map[revenue.SkuCostKey]decimal.Decimal, len(rows))
	for _, row := range rows {
		if row.UnitCost != nil {
			out[revenue.SkuCostKey{ExtItemID: row.ExtItemID, ExtSkuCode: row.ExtSkuCode}] = *row.UnitCost
		}
	}
	return out, nil
}

func (r *GormRepository) ReplaceDwsForDates(ctx context.Context, channel string, dates []string, rows []revenue.DwsRow) error {
	if len(dates) == 0 {
		return nil
	}
	return r.tx.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("channel = ? AND biz_date IN ?", channel, dates).Delete(&db.DwsRevenueDaily{}).Error; err != nil {
			return err
		}
		if len(rows) == 0 {
			return nil
		}
		models := make([]db.DwsRevenueDaily, 0, len(rows))
		for _, row := range rows {
			models = append(models, db.DwsRevenueDaily{
				BizDate:          row.BizDate,
				Channel:          row.Channel,
				Stage:            row.Stage,
				Module:           row.Module,
				IP:               row.IP,
				Category:         row.Category,
				ProductKey:       row.ProductKey,
				ProductName:      row.ProductName,
				PaidOrders:       row.PaidOrders,
				RepurchaseOrders: row.RepurchaseOrders,
				UnitsSold:        row.UnitsSold,
				Revenue:          row.Revenue,
				RefundOrders:     row.RefundOrders,
				RefundUnits:      row.RefundUnits,
				RefundAmount:     row.RefundAmount,
				GrossProfit:      row.GrossProfit,
				ServiceFeeEst:    row.ServiceFeeEst,
			})
		}
		return tx.CreateInBatches(&models, 500).Error
	})
}

// --- revenue.Repository ---

func (r *GormRepository) ListDwsRows(ctx context.Context, q revenue.DwsQuery) ([]revenue.DwsRow, error) {
	tx := r.tx.WithContext(ctx).
		Model(&db.DwsRevenueDaily{}).
		Where("biz_date >= ? AND biz_date <= ?", q.StartDate, q.EndDate)

	if q.Stage != "" && q.Stage != revenue.StageAll {
		tx = tx.Where("stage = ?", q.Stage)
	}
	if len(q.Channels) > 0 {
		tx = tx.Where("channel IN ?", q.Channels)
	}
	if len(q.Modules) > 0 {
		tx = tx.Where("module IN ?", q.Modules)
	}
	if len(q.IPs) > 0 {
		tx = tx.Where("ip IN ?", q.IPs)
	}
	if len(q.Categories) > 0 {
		tx = tx.Where("category IN ?", q.Categories)
	}

	var rows []db.DwsRevenueDaily
	if err := tx.Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]revenue.DwsRow, 0, len(rows))
	for _, row := range rows {
		out = append(out, revenue.DwsRow{
			BizDate:          row.BizDate,
			Channel:          row.Channel,
			Stage:            row.Stage,
			Module:           row.Module,
			IP:               row.IP,
			Category:         row.Category,
			ProductKey:       row.ProductKey,
			ProductName:      row.ProductName,
			PaidOrders:       row.PaidOrders,
			RepurchaseOrders: row.RepurchaseOrders,
			UnitsSold:        row.UnitsSold,
			Revenue:          row.Revenue,
			RefundOrders:     row.RefundOrders,
			RefundUnits:      row.RefundUnits,
			RefundAmount:     row.RefundAmount,
			GrossProfit:      row.GrossProfit,
			ServiceFeeEst:    row.ServiceFeeEst,
		})
	}
	return out, nil
}

func (r *GormRepository) CountPaidOrders(ctx context.Context, q revenue.CountQuery) (map[string]int, error) {
	startT, endT, err := dateBounds(q.StartDate, q.EndDate)
	if err != nil {
		return nil, err
	}

	timeCol := "o.pay_time"
	if q.RevenueTimeBasis == revenue.TimeBasisOrderTime {
		timeCol = "o.order_time"
	}

	tx := r.tx.WithContext(ctx).
		Table("fact_orders AS o").
		Where("o.is_paid = ?", true).
		Where(timeCol+" >= ? AND "+timeCol+" < ?", startT, endT)

	if q.Stage != "" && q.Stage != revenue.StageAll {
		tx = tx.Where("o.stage = ?", q.Stage)
	}
	if len(q.Channels) > 0 {
		tx = tx.Where("o.channel IN ?", q.Channels)
	}
	if len(q.Modules) > 0 {
		tx = tx.Where("o.module IN ?", q.Modules)
	}

	needItems := len(q.IPs) > 0 || len(q.Categories) > 0 || q.GroupBy == revenue.DimIP || q.GroupBy == revenue.DimCategory
	if needItems {
		tx = tx.Joins("INNER JOIN fact_order_items AS i ON i.order_id = o.id")
		if len(q.IPs) > 0 {
			tx = tx.Where("i.ip IN ?", q.IPs)
		}
		if len(q.Categories) > 0 {
			tx = tx.Where("i.category IN ?", q.Categories)
		}
	}

	if q.GroupBy == "" {
		var cnt int64
		if err := tx.Select("COUNT(DISTINCT o.ext_order_id)").Scan(&cnt).Error; err != nil {
			return nil, err
		}
		return map[string]int{"": int(cnt)}, nil
	}

	var grpExpr string
	switch q.GroupBy {
	case "date":
		grpExpr = "DATE_FORMAT(" + timeCol + ", '%Y-%m-%d')"
	case revenue.DimChannel:
		grpExpr = "o.channel"
	case revenue.DimModule:
		grpExpr = "COALESCE(NULLIF(o.module, ''), '" + revenue.DefaultModuleUnknown + "')"
	case revenue.DimIP:
		grpExpr = "COALESCE(NULLIF(i.ip, ''), '" + revenue.DefaultDimUnknown + "')"
	case revenue.DimCategory:
		grpExpr = "COALESCE(NULLIF(i.category, ''), '" + revenue.DefaultDimUnknown + "')"
	default:
		return nil, fmt.Errorf("unsupported group_by %q", q.GroupBy)
	}

	type grpCount struct {
		Grp string `gorm:"column:grp"`
		Cnt int    `gorm:"column:cnt"`
	}
	var rows []grpCount
	if err := tx.Select(grpExpr + " AS grp, COUNT(DISTINCT o.ext_order_id) AS cnt").
		Group("grp").
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make(map[string]int, len(rows))
	for _, row := range rows {
		out[row.Grp] = row.Cnt
	}
	return out, nil
}

func (r *GormRepository) CountDrawOrders(ctx context.Context, q revenue.CountQuery) (map[string]revenue.DrawOrderCount, error) {
	startT, endT, err := dateBounds(q.StartDate, q.EndDate)
	if err != nil {
		return nil, err
	}

	timeCol := "o.pay_time"
	if q.RevenueTimeBasis == revenue.TimeBasisOrderTime {
		timeCol = "o.order_time"
	}

	tx := r.tx.WithContext(ctx).
		Table("fact_orders AS o").
		Where("o.is_paid = ? AND o.module IN ?", true, revenue.DrawModuleList).
		Where(timeCol+" >= ? AND "+timeCol+" < ?", startT, endT)

	if q.Stage != "" && q.Stage != revenue.StageAll {
		tx = tx.Where("o.stage = ?", q.Stage)
	}
	if len(q.Channels) > 0 {
		tx = tx.Where("o.channel IN ?", q.Channels)
	}
	if len(q.Modules) > 0 {
		tx = tx.Where("o.module IN ?", q.Modules)
	}

	needItems := len(q.IPs) > 0 || len(q.Categories) > 0 || q.GroupBy == revenue.DimIP || q.GroupBy == revenue.DimCategory
	if needItems {
		tx = tx.Joins("INNER JOIN fact_order_items AS i ON i.order_id = o.id")
		if len(q.IPs) > 0 {
			tx = tx.Where("i.ip IN ?", q.IPs)
		}
		if len(q.Categories) > 0 {
			tx = tx.Where("i.category IN ?", q.Categories)
		}
	}

	type drawCntRow struct {
		Grp        string `gorm:"column:grp"`
		Paid       int    `gorm:"column:paid_cnt"`
		Repurchase int    `gorm:"column:rep_cnt"`
	}

	if q.GroupBy == "" {
		var row drawCntRow
		err := tx.Select("COUNT(DISTINCT o.ext_order_id) AS paid_cnt, COUNT(DISTINCT CASE WHEN o.is_repurchase THEN o.ext_order_id END) AS rep_cnt").
			Scan(&row).Error
		if err != nil {
			return nil, err
		}
		return map[string]revenue.DrawOrderCount{
			"": {PaidOrders: row.Paid, RepurchaseOrders: row.Repurchase},
		}, nil
	}

	var grpExpr string
	switch q.GroupBy {
	case "date":
		grpExpr = "DATE_FORMAT(" + timeCol + ", '%Y-%m-%d')"
	case revenue.DimChannel:
		grpExpr = "o.channel"
	case revenue.DimModule:
		grpExpr = "COALESCE(NULLIF(o.module, ''), '" + revenue.DefaultModuleUnknown + "')"
	case revenue.DimIP:
		grpExpr = "COALESCE(NULLIF(i.ip, ''), '" + revenue.DefaultDimUnknown + "')"
	case revenue.DimCategory:
		grpExpr = "COALESCE(NULLIF(i.category, ''), '" + revenue.DefaultDimUnknown + "')"
	default:
		return nil, fmt.Errorf("unsupported group_by %q", q.GroupBy)
	}

	var rows []drawCntRow
	if err := tx.Select(grpExpr + " AS grp, COUNT(DISTINCT o.ext_order_id) AS paid_cnt, COUNT(DISTINCT CASE WHEN o.is_repurchase THEN o.ext_order_id END) AS rep_cnt").
		Group(grpExpr).
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make(map[string]revenue.DrawOrderCount, len(rows))
	for _, row := range rows {
		out[row.Grp] = revenue.DrawOrderCount{
			PaidOrders:       row.Paid,
			RepurchaseOrders: row.Repurchase,
		}
	}
	return out, nil
}

func (r *GormRepository) CountRefundOrders(ctx context.Context, q revenue.CountQuery) (map[string]int, error) {
	startT, endT, err := dateBounds(q.StartDate, q.EndDate)
	if err != nil {
		return nil, err
	}

	tx := r.tx.WithContext(ctx).
		Table("fact_refunds AS r").
		Where("r.is_refunded = ?", true).
		Where("((r.refund_finish_time >= ? AND r.refund_finish_time < ?) OR (r.refund_finish_time IS NULL AND r.ext_updated_at >= ? AND r.ext_updated_at < ?))",
			startT, endT, startT, endT)

	if q.Stage != "" && q.Stage != revenue.StageAll {
		tx = tx.Where("r.stage = ?", q.Stage)
	}
	if len(q.Channels) > 0 {
		tx = tx.Where("r.channel IN ?", q.Channels)
	}

	if len(q.Modules) > 0 {
		tx = tx.Joins("INNER JOIN fact_orders AS o ON o.channel = r.channel AND o.ext_order_id = r.ext_order_id").
			Where("o.module IN ?", q.Modules)
	} else if q.GroupBy == revenue.DimModule {
		tx = tx.Joins("LEFT JOIN fact_orders AS o ON o.channel = r.channel AND o.ext_order_id = r.ext_order_id")
	}

	needItems := len(q.IPs) > 0 || len(q.Categories) > 0 || q.GroupBy == revenue.DimIP || q.GroupBy == revenue.DimCategory
	if needItems {
		tx = tx.Joins("INNER JOIN fact_refund_items AS i ON i.refund_id = r.id")
		if len(q.IPs) > 0 {
			tx = tx.Where("i.ip IN ?", q.IPs)
		}
		if len(q.Categories) > 0 {
			tx = tx.Where("i.category IN ?", q.Categories)
		}
	}

	distinctExpr := "COUNT(DISTINCT COALESCE(NULLIF(r.ext_order_id, ''), r.ext_refund_id))"
	if q.GroupBy == "" {
		var cnt int64
		if err := tx.Select(distinctExpr).Scan(&cnt).Error; err != nil {
			return nil, err
		}
		return map[string]int{"": int(cnt)}, nil
	}

	var grpExpr string
	switch q.GroupBy {
	case "date":
		grpExpr = "DATE_FORMAT(COALESCE(r.refund_finish_time, r.ext_updated_at), '%Y-%m-%d')"
	case revenue.DimChannel:
		grpExpr = "r.channel"
	case revenue.DimModule:
		grpExpr = "COALESCE(NULLIF(o.module, ''), '" + revenue.DefaultModuleUnknown + "')"
	case revenue.DimIP:
		grpExpr = "COALESCE(NULLIF(i.ip, ''), '" + revenue.DefaultDimUnknown + "')"
	case revenue.DimCategory:
		grpExpr = "COALESCE(NULLIF(i.category, ''), '" + revenue.DefaultDimUnknown + "')"
	default:
		return nil, fmt.Errorf("unsupported group_by %q", q.GroupBy)
	}

	type grpCount struct {
		Grp string `gorm:"column:grp"`
		Cnt int    `gorm:"column:cnt"`
	}
	var rows []grpCount
	if err := tx.Select(grpExpr + " AS grp, " + distinctExpr + " AS cnt").
		Group("grp").
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make(map[string]int, len(rows))
	for _, row := range rows {
		out[row.Grp] = row.Cnt
	}
	return out, nil
}

func (r *GormRepository) ListRefundAnalysisRows(ctx context.Context, q revenue.DwsQuery) ([]revenue.RefundAnalysisFactRow, error) {
	startT, endT, err := dateBounds(q.StartDate, q.EndDate)
	if err != nil {
		return nil, err
	}

	tx := r.tx.WithContext(ctx).
		Table("fact_refunds AS r").
		Joins("LEFT JOIN refund_reason_mappings AS rm ON rm.channel = r.channel AND rm.ext_reason_id = r.ext_reason_id").
		Where("r.is_refunded = ?", true).
		Where("((r.refund_finish_time >= ? AND r.refund_finish_time < ?) OR (r.refund_finish_time IS NULL AND r.ext_updated_at >= ? AND r.ext_updated_at < ?))",
			startT, endT, startT, endT)

	if q.Stage != "" && q.Stage != revenue.StageAll {
		tx = tx.Where("r.stage = ?", q.Stage)
	}
	if len(q.Channels) > 0 {
		tx = tx.Where("r.channel IN ?", q.Channels)
	}
	if len(q.Modules) > 0 {
		tx = tx.Joins("INNER JOIN fact_orders AS o ON o.channel = r.channel AND o.ext_order_id = r.ext_order_id").
			Where("o.module IN ?", q.Modules)
	}

	type scanRow struct {
		Channel           string          `gorm:"column:channel"`
		ExtRefundID       string          `gorm:"column:ext_refund_id"`
		ExtOrderID        string          `gorm:"column:ext_order_id"`
		DelayBand         int8            `gorm:"column:delay_band"`
		StdReason         string          `gorm:"column:std_reason"`
		IsControllable    bool            `gorm:"column:is_controllable"`
		RefundGoodsAmount decimal.Decimal `gorm:"column:refund_goods_amount"`
	}

	var rows []scanRow
	if len(q.IPs) > 0 || len(q.Categories) > 0 {
		tx = tx.Joins("INNER JOIN fact_refund_items AS i ON i.refund_id = r.id")
		if len(q.IPs) > 0 {
			tx = tx.Where("i.ip IN ?", q.IPs)
		}
		if len(q.Categories) > 0 {
			tx = tx.Where("i.category IN ?", q.Categories)
		}
		if err := tx.Select(
			"r.channel, r.ext_refund_id, r.ext_order_id, r.delay_band, r.std_reason, COALESCE(rm.is_controllable, 0) AS is_controllable, i.refund_amount AS refund_goods_amount",
		).Scan(&rows).Error; err != nil {
			return nil, err
		}
	} else {
		if err := tx.Select(
			"r.channel, r.ext_refund_id, r.ext_order_id, r.delay_band, r.std_reason, COALESCE(rm.is_controllable, 0) AS is_controllable, r.refund_goods_amount",
		).Scan(&rows).Error; err != nil {
			return nil, err
		}
	}

	out := make([]revenue.RefundAnalysisFactRow, 0, len(rows))
	for _, row := range rows {
		out = append(out, revenue.RefundAnalysisFactRow{
			Channel:           row.Channel,
			ExtRefundID:       row.ExtRefundID,
			ExtOrderID:        row.ExtOrderID,
			DelayBand:         row.DelayBand,
			StdReason:         row.StdReason,
			IsControllable:    row.IsControllable,
			RefundGoodsAmount: row.RefundGoodsAmount,
		})
	}
	return out, nil
}

func (r *GormRepository) ListMonthlyTargets(ctx context.Context, fromMonth, toMonth string, channels []string) ([]revenue.MonthlyTargetRow, error) {
	tx := r.tx.WithContext(ctx).Model(&db.MonthlyTarget{})
	if fromMonth != "" {
		tx = tx.Where("month >= ?", fromMonth)
	}
	if toMonth != "" {
		tx = tx.Where("month <= ?", toMonth)
	}
	if len(channels) > 0 {
		tx = tx.Where("channel IN ?", channels)
	}
	var rows []db.MonthlyTarget
	if err := tx.Order("month asc, channel asc").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]revenue.MonthlyTargetRow, 0, len(rows))
	for _, row := range rows {
		out = append(out, revenue.MonthlyTargetRow{
			Month:        row.Month,
			Channel:      row.Channel,
			TargetAmount: row.TargetAmount,
			PlanName:     row.PlanName,
			Source:       string(row.Source),
			SyncedAt:     row.SyncedAt,
		})
	}
	return out, nil
}

func (r *GormRepository) GetFilterOptions(ctx context.Context, allowedChannels []string) (*revenue.FiltersOut, error) {
	base := func() *gorm.DB {
		q := r.tx.WithContext(ctx).Model(&db.DwsRevenueDaily{})
		if len(allowedChannels) > 0 {
			q = q.Where("channel IN ?", allowedChannels)
		}
		return q
	}

	var channels, modules, ips, categories []string
	if err := base().Distinct("channel").Pluck("channel", &channels).Error; err != nil {
		return nil, err
	}
	if err := base().Distinct("module").Pluck("module", &modules).Error; err != nil {
		return nil, err
	}
	if err := base().Distinct("ip").Pluck("ip", &ips).Error; err != nil {
		return nil, err
	}
	if err := base().Distinct("category").Pluck("category", &categories).Error; err != nil {
		return nil, err
	}

	type dateRangeRow struct {
		MinDate *string `gorm:"column:min_date"`
		MaxDate *string `gorm:"column:max_date"`
	}
	var bounds dateRangeRow
	if err := base().Select("MIN(biz_date) AS min_date, MAX(biz_date) AS max_date").Scan(&bounds).Error; err != nil {
		return nil, err
	}

	sort.Strings(channels)
	sort.Strings(modules)
	sort.Strings(ips)
	sort.Strings(categories)

	minDate, maxDate := "", ""
	if bounds.MinDate != nil {
		minDate = *bounds.MinDate
	}
	if bounds.MaxDate != nil {
		maxDate = *bounds.MaxDate
	}

	return &revenue.FiltersOut{
		Channels:   channels,
		Modules:    modules,
		IPs:        ips,
		Categories: categories,
		Stages:     []string{revenue.StageAll, revenue.StageBefore, revenue.StageAfter},
		MinDate:    minDate,
		MaxDate:    maxDate,
	}, nil
}
