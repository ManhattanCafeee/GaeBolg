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

const (
	inClauseChunkSize = 1000

	// SQL fragment matching BuildDwsRows' pure-presale check when an order has no line items.
	sqlOrderNotPurePresale       = "NOT (o.module LIKE '%预售%' AND o.is_mixed_order = 0 AND o.module NOT LIKE '%/%' AND o.module NOT LIKE '%混合%')"
	sqlOrderOrNullNotPurePresale = "NOT (o.id IS NOT NULL AND o.module LIKE '%预售%' AND o.is_mixed_order = 0 AND o.module NOT LIKE '%/%' AND o.module NOT LIKE '%混合%')"

	// SQL predicate resolving line-level refund item non-presale status identically to LoadRefundsForDates:
	// exact (channel, ext_order_id, ext_item_id, ext_sku_code) -> unanimous (channel, ext_order_id, ext_item_id) -> parent order pure-presale fallback.
	sqlRefundItemNonPresale = `COALESCE(
		(SELECT oi.is_presale FROM fact_order_items AS oi
		 WHERE oi.channel = i.channel AND oi.ext_order_id = i.ext_order_id
		   AND oi.ext_item_id = i.ext_item_id AND oi.ext_sku_code = i.ext_sku_code
		 ORDER BY oi.id ASC LIMIT 1),
		(SELECT CASE WHEN MIN(oi.is_presale) = MAX(oi.is_presale) THEN MIN(oi.is_presale) ELSE NULL END
		 FROM fact_order_items AS oi
		 WHERE oi.channel = i.channel AND oi.ext_order_id = i.ext_order_id
		   AND oi.ext_item_id = i.ext_item_id),
		(CASE WHEN o.id IS NOT NULL AND o.module LIKE '%预售%' AND o.is_mixed_order = 0 AND o.module NOT LIKE '%/%' AND o.module NOT LIKE '%混合%' THEN 1 ELSE 0 END)
	) = 0`
)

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

func (r *GormRepository) ResolveRelatedBizDates(ctx context.Context, channel string, dates []string, timeBasis string) ([]string, error) {
	if len(dates) == 0 {
		return nil, nil
	}
	sorted := append([]string(nil), dates...)
	sort.Strings(sorted)
	startT, endT, err := dateBounds(sorted[0], sorted[len(sorted)-1])
	if err != nil {
		return nil, err
	}
	dateSet := make(map[string]struct{}, len(sorted))
	for _, d := range sorted {
		dateSet[d] = struct{}{}
	}
	loc := revenue.ShanghaiLocation()
	extraDates := make(map[string]struct{})
	touchedOrderSet := make(map[string]struct{})

	orderBizDate := func(orderTime time.Time, payTime *time.Time) string {
		if timeBasis == revenue.TimeBasisOrderTime {
			if orderTime.IsZero() {
				return ""
			}
			return orderTime.In(loc).Format("2006-01-02")
		}
		if payTime == nil || payTime.IsZero() {
			return ""
		}
		return payTime.In(loc).Format("2006-01-02")
	}

	// 1. Orders whose batch_completed_at (profit_date) falls in dates -> rebuild their original biz_date too.
	type orderDateRow struct {
		ExtOrderID       string     `gorm:"column:ext_order_id"`
		OrderTime        time.Time  `gorm:"column:order_time"`
		PayTime          *time.Time `gorm:"column:pay_time"`
		BatchCompletedAt *time.Time `gorm:"column:batch_completed_at"`
	}
	var batchOrders []orderDateRow
	if err := r.tx.WithContext(ctx).
		Table("fact_orders").
		Select("ext_order_id, order_time, pay_time, batch_completed_at").
		Where("channel = ? AND batch_completed_at >= ? AND batch_completed_at < ?", channel, startT, endT).
		Find(&batchOrders).Error; err != nil {
		return nil, err
	}
	for _, o := range batchOrders {
		if o.BatchCompletedAt == nil || o.BatchCompletedAt.IsZero() {
			continue
		}
		pd := o.BatchCompletedAt.In(loc).Format("2006-01-02")
		if _, ok := dateSet[pd]; !ok {
			continue
		}
		if bd := orderBizDate(o.OrderTime, o.PayTime); bd != "" {
			extraDates[bd] = struct{}{}
		}
		if o.ExtOrderID != "" {
			touchedOrderSet[o.ExtOrderID] = struct{}{}
		}
	}

	// 2. Orders whose business date falls in dates -> collect their ext_order_ids to discover descendant refunds.
	timeCol := "pay_time"
	if timeBasis == revenue.TimeBasisOrderTime {
		timeCol = "order_time"
	}
	var bizOrders []orderDateRow
	if err := r.tx.WithContext(ctx).
		Table("fact_orders").
		Select("ext_order_id, order_time, pay_time").
		Where("channel = ?", channel).
		Where(timeCol+" >= ? AND "+timeCol+" < ?", startT, endT).
		Find(&bizOrders).Error; err != nil {
		return nil, err
	}
	for _, o := range bizOrders {
		bd := orderBizDate(o.OrderTime, o.PayTime)
		if _, ok := dateSet[bd]; ok && o.ExtOrderID != "" {
			touchedOrderSet[o.ExtOrderID] = struct{}{}
		}
	}

	// 3. Descendant refunds of any touched order (e.g., if parent order's draw_kind or batch_completed_at changed).
	if len(touchedOrderSet) > 0 {
		extIDs := make([]string, 0, len(touchedOrderSet))
		for id := range touchedOrderSet {
			extIDs = append(extIDs, id)
		}
		type refDateRow struct {
			RefundFinishTime *time.Time `gorm:"column:refund_finish_time"`
			ExtUpdatedAt     time.Time  `gorm:"column:ext_updated_at"`
		}
		for i := 0; i < len(extIDs); i += inClauseChunkSize {
			end := i + inClauseChunkSize
			if end > len(extIDs) {
				end = len(extIDs)
			}
			var rRows []refDateRow
			if err := r.tx.WithContext(ctx).
				Table("fact_refunds").
				Select("refund_finish_time, ext_updated_at").
				Where("channel = ? AND is_refunded = ? AND ext_order_id IN ?", channel, true, extIDs[i:end]).
				Find(&rRows).Error; err != nil {
				return nil, err
			}
			for _, rf := range rRows {
				if rf.RefundFinishTime != nil && !rf.RefundFinishTime.IsZero() {
					extraDates[rf.RefundFinishTime.In(loc).Format("2006-01-02")] = struct{}{}
				} else if !rf.ExtUpdatedAt.IsZero() {
					extraDates[rf.ExtUpdatedAt.In(loc).Format("2006-01-02")] = struct{}{}
				}
			}
		}
	}

	// 4. Existing DWS rows whose profit_date falls in dates (handles batch_completed_at moved/cleared off a date).
	var existingBizDates []string
	if err := r.tx.WithContext(ctx).
		Model(&db.DwsRevenueDaily{}).
		Where("channel = ? AND profit_date IN ?", channel, sorted).
		Distinct("biz_date").
		Pluck("biz_date", &existingBizDates).Error; err != nil {
		return nil, err
	}
	for _, bd := range existingBizDates {
		if bd != "" {
			extraDates[bd] = struct{}{}
		}
	}

	out := make([]string, 0, len(extraDates))
	for d := range extraDates {
		out = append(out, d)
	}
	sort.Strings(out)
	return out, nil
}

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
				IsPresale:        it.IsPresale,
				UnitCostSnapshot: it.UnitCostSnapshot,
			})
		}
	}

	out := make([]revenue.FactOrderSnapshot, 0, len(orders))
	for _, o := range orders {
		out = append(out, revenue.FactOrderSnapshot{
			Channel:          o.Channel,
			ExtOrderID:       o.ExtOrderID,
			Module:           o.Module,
			Stage:            o.Stage,
			OrderTime:        o.OrderTime,
			PayTime:          o.PayTime,
			GoodsAmount:      o.GoodsAmount,
			ShippingFee:      o.ShippingFee,
			IsPaid:           o.IsPaid,
			IsConfirmed:      o.IsConfirmed,
			IsMixedOrder:     o.IsMixedOrder,
			IsRepurchase:     o.IsRepurchase,
			DrawKind:         o.DrawKind,
			BatchCompletedAt: o.BatchCompletedAt,
			Items:            itemsByOrder[o.ID],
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

	type orderMeta struct {
		ExtOrderID       string     `gorm:"column:ext_order_id"`
		Module           string     `gorm:"column:module"`
		IsMixedOrder     bool       `gorm:"column:is_mixed_order"`
		DrawKind         string     `gorm:"column:draw_kind"`
		BatchCompletedAt *time.Time `gorm:"column:batch_completed_at"`
	}
	metaByOrder := make(map[string]orderMeta, len(extOrderIDs))
	type itemPresaleKey struct {
		ExtOrderID string
		ExtItemID  string
		ExtSkuCode string
	}
	presaleByOrderItem := make(map[itemPresaleKey]bool)
	// fallbackState tracks unanimous agreement across SKUs sharing (ExtOrderID, ExtItemID):
	// 1 = all false, 2 = all true, 3 = mixed/ambiguous (do not guess).
	fallbackState := make(map[itemPresaleKey]int8)
	for i := 0; i < len(extOrderIDs); i += inClauseChunkSize {
		end := i + inClauseChunkSize
		if end > len(extOrderIDs) {
			end = len(extOrderIDs)
		}
		var modRows []orderMeta
		if err := r.tx.WithContext(ctx).
			Table("fact_orders").
			Select("ext_order_id, module, is_mixed_order, draw_kind, batch_completed_at").
			Where("channel = ? AND ext_order_id IN ?", channel, extOrderIDs[i:end]).
			Find(&modRows).Error; err != nil {
			return nil, err
		}
		for _, mr := range modRows {
			metaByOrder[mr.ExtOrderID] = mr
		}

		type oiPresaleRow struct {
			ExtOrderID string `gorm:"column:ext_order_id"`
			ExtItemID  string `gorm:"column:ext_item_id"`
			ExtSkuCode string `gorm:"column:ext_sku_code"`
			IsPresale  bool   `gorm:"column:is_presale"`
		}
		var oiRows []oiPresaleRow
		if err := r.tx.WithContext(ctx).
			Table("fact_order_items").
			Select("ext_order_id, ext_item_id, ext_sku_code, is_presale").
			Where("channel = ? AND ext_order_id IN ?", channel, extOrderIDs[i:end]).
			Order("id asc").
			Find(&oiRows).Error; err != nil {
			return nil, err
		}
		for _, oi := range oiRows {
			presaleByOrderItem[itemPresaleKey{ExtOrderID: oi.ExtOrderID, ExtItemID: oi.ExtItemID, ExtSkuCode: oi.ExtSkuCode}] = oi.IsPresale
			fbKey := itemPresaleKey{ExtOrderID: oi.ExtOrderID, ExtItemID: oi.ExtItemID}
			var bit int8 = 1
			if oi.IsPresale {
				bit = 2
			}
			fallbackState[fbKey] |= bit
		}
	}
	for fbKey, state := range fallbackState {
		if _, hasExactBlankSku := presaleByOrderItem[fbKey]; hasExactBlankSku {
			continue
		}
		if state == 1 {
			presaleByOrderItem[fbKey] = false
		} else if state == 2 {
			presaleByOrderItem[fbKey] = true
		}
	}

	out := make([]revenue.FactRefundSnapshot, 0, len(refunds))
	for _, rf := range refunds {
		meta := metaByOrder[rf.ExtOrderID]
		rItems := itemsByRefund[rf.ID]
		for idx := range rItems {
			it := &rItems[idx]
			if v, ok := presaleByOrderItem[itemPresaleKey{ExtOrderID: rf.ExtOrderID, ExtItemID: it.ExtItemID, ExtSkuCode: it.ExtSkuCode}]; ok {
				it.IsPresale = v
			} else if v, ok := presaleByOrderItem[itemPresaleKey{ExtOrderID: rf.ExtOrderID, ExtItemID: it.ExtItemID}]; ok {
				it.IsPresale = v
			} else if revenue.IsPresaleModule(meta.Module) && !meta.IsMixedOrder {
				it.IsPresale = true
			}
		}
		out = append(out, revenue.FactRefundSnapshot{
			Channel:             rf.Channel,
			ExtRefundID:         rf.ExtRefundID,
			ExtOrderID:          rf.ExtOrderID,
			Module:              meta.Module,
			Stage:               rf.Stage,
			IsRefunded:          rf.IsRefunded,
			IsMixedOrder:        meta.IsMixedOrder,
			DrawKind:            meta.DrawKind,
			BatchCompletedAt:    meta.BatchCompletedAt,
			RefundFinishTime:    rf.RefundFinishTime,
			ExtUpdatedAt:        rf.ExtUpdatedAt,
			RefundGoodsAmount:   rf.RefundGoodsAmount,
			RefundFreightAmount: rf.RefundFreightAmount,
			Items:               rItems,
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
				BizDate:            row.BizDate,
				Channel:            row.Channel,
				Stage:              row.Stage,
				Module:             row.Module,
				IP:                 row.IP,
				Category:           row.Category,
				ProductKey:         row.ProductKey,
				IsPresale:          row.IsPresale,
				IsMixed:            row.IsMixed,
				DrawKind:           row.DrawKind,
				ProfitDate:         row.ProfitDate,
				ProductName:        row.ProductName,
				PaidOrders:         row.PaidOrders,
				ConfirmedOrders:    row.ConfirmedOrders,
				PrePaidOrders:      row.PrePaidOrders,
				PreConfirmedOrders: row.PreConfirmedOrders,
				RepurchaseOrders:   row.RepurchaseOrders,
				UnitsSold:          row.UnitsSold,
				Revenue:            row.Revenue,
				FreightIncome:      row.FreightIncome,
				RefundOrders:       row.RefundOrders,
				RefundUnits:        row.RefundUnits,
				RefundAmount:       row.RefundAmount,
				FreightRefund:      row.FreightRefund,
				GrossProfit:        row.GrossProfit,
				ServiceFeeEst:      row.ServiceFeeEst,
			})
		}
		return tx.CreateInBatches(&models, 500).Error
	})
}

// --- revenue.Repository ---

func toDwsRows(rows []db.DwsRevenueDaily) []revenue.DwsRow {
	out := make([]revenue.DwsRow, 0, len(rows))
	for _, row := range rows {
		out = append(out, revenue.DwsRow{
			BizDate:            row.BizDate,
			Channel:            row.Channel,
			Stage:              row.Stage,
			Module:             row.Module,
			IP:                 row.IP,
			Category:           row.Category,
			ProductKey:         row.ProductKey,
			IsPresale:          row.IsPresale,
			IsMixed:            row.IsMixed,
			DrawKind:           row.DrawKind,
			ProfitDate:         row.ProfitDate,
			ProductName:        row.ProductName,
			PaidOrders:         row.PaidOrders,
			ConfirmedOrders:    row.ConfirmedOrders,
			PrePaidOrders:      row.PrePaidOrders,
			PreConfirmedOrders: row.PreConfirmedOrders,
			RepurchaseOrders:   row.RepurchaseOrders,
			UnitsSold:          row.UnitsSold,
			Revenue:            row.Revenue,
			FreightIncome:      row.FreightIncome,
			RefundOrders:       row.RefundOrders,
			RefundUnits:        row.RefundUnits,
			RefundAmount:       row.RefundAmount,
			FreightRefund:      row.FreightRefund,
			GrossProfit:        row.GrossProfit,
			ServiceFeeEst:      row.ServiceFeeEst,
		})
	}
	return out
}

func applyDwsDimFilters(tx *gorm.DB, q revenue.DwsQuery) *gorm.DB {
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
	return tx
}

func (r *GormRepository) ListDwsRows(ctx context.Context, q revenue.DwsQuery) ([]revenue.DwsRow, error) {
	tx := r.tx.WithContext(ctx).
		Model(&db.DwsRevenueDaily{}).
		Where("((biz_date >= ? AND biz_date <= ?) OR (is_presale = ? AND profit_date >= ? AND profit_date <= ?))",
			q.StartDate, q.EndDate, false, q.StartDate, q.EndDate)

	tx = applyDwsDimFilters(tx, q)
	if q.CleanMode {
		tx = tx.Where("is_presale = ? AND NOT (draw_kind = ? AND (profit_date = '' OR profit_date > ?))",
			false, revenue.DrawKindOfficial, q.EndDate)
	}

	var rows []db.DwsRevenueDaily
	if err := tx.Find(&rows).Error; err != nil {
		return nil, err
	}
	return toDwsRows(rows), nil
}

func (r *GormRepository) ListOfficialDrawWaitingRows(ctx context.Context, q revenue.DwsQuery) ([]revenue.DwsRow, error) {
	tx := r.tx.WithContext(ctx).
		Model(&db.DwsRevenueDaily{}).
		Where("draw_kind = ? AND biz_date <= ? AND (profit_date = '' OR profit_date > ?)",
			revenue.DrawKindOfficial, q.EndDate, q.EndDate)
	tx = applyDwsDimFilters(tx, q)

	var rows []db.DwsRevenueDaily
	if err := tx.Find(&rows).Error; err != nil {
		return nil, err
	}
	return toDwsRows(rows), nil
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

	if q.CleanMode {
		tx = tx.Where("NOT (o.draw_kind = ? AND (o.batch_completed_at IS NULL OR o.batch_completed_at >= ?))", revenue.DrawKindOfficial, endT)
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
		if q.CleanMode {
			tx = tx.Where("i.is_presale = ?", false)
		}
	} else if q.CleanMode {
		// Preserve non-presale zero-item orders while requiring at least one non-presale item when items exist.
		tx = tx.Where("(EXISTS (SELECT 1 FROM fact_order_items AS i WHERE i.order_id = o.id AND i.is_presale = 0) OR (NOT EXISTS (SELECT 1 FROM fact_order_items AS i WHERE i.order_id = o.id) AND " + sqlOrderNotPurePresale + "))")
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
	if q.CleanMode {
		tx = tx.Where("NOT (o.draw_kind = ? AND (o.batch_completed_at IS NULL OR o.batch_completed_at >= ?))", revenue.DrawKindOfficial, endT)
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
		if q.CleanMode {
			tx = tx.Where("i.is_presale = ?", false)
		}
	} else if q.CleanMode {
		tx = tx.Where("(EXISTS (SELECT 1 FROM fact_order_items AS i WHERE i.order_id = o.id AND i.is_presale = 0) OR (NOT EXISTS (SELECT 1 FROM fact_order_items AS i WHERE i.order_id = o.id) AND " + sqlOrderNotPurePresale + "))")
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

func (r *GormRepository) CountPresaleOrders(ctx context.Context, q revenue.CountQuery) (revenue.PresaleOrderCount, error) {
	startT, endT, err := dateBounds(q.StartDate, q.EndDate)
	if err != nil {
		return revenue.PresaleOrderCount{}, err
	}

	timeCol := "o.pay_time"
	if q.RevenueTimeBasis == revenue.TimeBasisOrderTime {
		timeCol = "o.order_time"
	}

	tx := r.tx.WithContext(ctx).
		Table("fact_orders AS o").
		Joins("INNER JOIN fact_order_items AS i ON i.order_id = o.id").
		Where("o.is_paid = ? AND i.is_presale = ?", true, true).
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
	if len(q.IPs) > 0 {
		tx = tx.Where("i.ip IN ?", q.IPs)
	}
	if len(q.Categories) > 0 {
		tx = tx.Where("i.category IN ?", q.Categories)
	}

	type presaleCntRow struct {
		Paid      int `gorm:"column:paid_cnt"`
		Confirmed int `gorm:"column:conf_cnt"`
	}
	var row presaleCntRow
	if err := tx.Select("COUNT(DISTINCT o.ext_order_id) AS paid_cnt, COUNT(DISTINCT CASE WHEN o.is_confirmed THEN o.ext_order_id END) AS conf_cnt").
		Scan(&row).Error; err != nil {
		return revenue.PresaleOrderCount{}, err
	}
	return revenue.PresaleOrderCount{
		PaidOrders:      row.Paid,
		ConfirmedOrders: row.Confirmed,
	}, nil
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
	} else if q.CleanMode || q.GroupBy == revenue.DimModule {
		// Use LEFT JOIN so orphan refunds without a matching fact_orders row are preserved under clean mode.
		tx = tx.Joins("LEFT JOIN fact_orders AS o ON o.channel = r.channel AND o.ext_order_id = r.ext_order_id")
	}
	if q.CleanMode {
		tx = tx.Where("NOT (o.id IS NOT NULL AND o.draw_kind = ? AND (o.batch_completed_at IS NULL OR o.batch_completed_at >= ?))", revenue.DrawKindOfficial, endT)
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
		if q.CleanMode {
			tx = tx.Where(sqlRefundItemNonPresale)
		}
	} else if q.CleanMode {
		tx = tx.Where("(EXISTS (SELECT 1 FROM fact_refund_items AS i WHERE i.refund_id = r.id AND " + sqlRefundItemNonPresale + ") OR (NOT EXISTS (SELECT 1 FROM fact_refund_items AS i WHERE i.refund_id = r.id) AND " + sqlOrderOrNullNotPurePresale + "))")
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
	} else if q.CleanMode {
		tx = tx.Joins("LEFT JOIN fact_orders AS o ON o.channel = r.channel AND o.ext_order_id = r.ext_order_id")
	}
	if q.CleanMode {
		tx = tx.Where("NOT (o.id IS NOT NULL AND o.draw_kind = ? AND (o.batch_completed_at IS NULL OR o.batch_completed_at >= ?))", revenue.DrawKindOfficial, endT)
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
		if q.CleanMode {
			tx = tx.Where(sqlRefundItemNonPresale)
		}
		if err := tx.Select(
			"r.channel, r.ext_refund_id, r.ext_order_id, r.delay_band, r.std_reason, COALESCE(rm.is_controllable, 0) AS is_controllable, i.refund_amount AS refund_goods_amount",
		).Scan(&rows).Error; err != nil {
			return nil, err
		}
	} else if q.CleanMode {
		// In clean mode without IP/Category filters, keep only non-presale refund item amounts (excluding presale shares)
		// while preserving zero-item non-presale refunds with their header refund_goods_amount.
		tx = tx.Joins("LEFT JOIN fact_refund_items AS i ON i.refund_id = r.id").
			Where("((i.id IS NOT NULL AND " + sqlRefundItemNonPresale + ") OR (i.id IS NULL AND " + sqlOrderOrNullNotPurePresale + "))")
		if err := tx.Select(
			"r.channel, r.ext_refund_id, r.ext_order_id, r.delay_band, r.std_reason, COALESCE(rm.is_controllable, 0) AS is_controllable, CASE WHEN i.id IS NOT NULL THEN i.refund_amount ELSE r.refund_goods_amount END AS refund_goods_amount",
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

func (r *GormRepository) ListMonthlySettlements(ctx context.Context, fromMonth, toMonth string, channels []string) ([]revenue.MonthlySettlementRow, error) {
	tx := r.tx.WithContext(ctx).Model(&db.FactSettlementMonthly{})
	if fromMonth != "" {
		tx = tx.Where("month >= ?", fromMonth)
	}
	if toMonth != "" {
		tx = tx.Where("month <= ?", toMonth)
	}
	if len(channels) > 0 {
		tx = tx.Where("channel IN ?", channels)
	}
	var rows []db.FactSettlementMonthly
	if err := tx.Order("month asc, channel asc, seller_id asc").Find(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}

	// Check active channel_apps so a multi-seller channel with only a subset of sellers synced
	// does not falsely appear complete in BuildSettlementIndex.
	chSet := make(map[string]struct{})
	monthByCh := make(map[string]map[string]struct{})
	presentSellers := make(map[string]map[string]struct{}) // "month|channel" -> seller_id set
	for _, row := range rows {
		chSet[row.Channel] = struct{}{}
		if monthByCh[row.Channel] == nil {
			monthByCh[row.Channel] = make(map[string]struct{})
		}
		monthByCh[row.Channel][row.Month] = struct{}{}
		k := row.Month + "|" + row.Channel
		if presentSellers[k] == nil {
			presentSellers[k] = make(map[string]struct{})
		}
		presentSellers[k][row.SellerID] = struct{}{}
	}
	chList := make([]string, 0, len(chSet))
	for ch := range chSet {
		chList = append(chList, ch)
	}
	type activeSellerRow struct {
		Channel  string `gorm:"column:channel"`
		SellerID string `gorm:"column:seller_id"`
	}
	var activeSellers []activeSellerRow
	if err := r.tx.WithContext(ctx).
		Table("channel_apps").
		Select("channel, seller_id").
		Where("channel IN ? AND status = ?", chList, db.ChannelAppStatusActive).
		Find(&activeSellers).Error; err != nil {
		return nil, err
	}

	out := make([]revenue.MonthlySettlementRow, 0, len(rows))
	for _, row := range rows {
		out = append(out, revenue.MonthlySettlementRow{
			Month:             row.Month,
			Channel:           row.Channel,
			SellerID:          row.SellerID,
			BillStatus:        string(row.BillStatus),
			ServiceFeeActual:  row.ServiceFeeActual,
			FreightCostActual: row.FreightCostActual,
		})
	}
	// Synthesize pending placeholders for active sellers missing a row in a month that has other seller rows.
	for _, as := range activeSellers {
		for m := range monthByCh[as.Channel] {
			k := m + "|" + as.Channel
			if _, ok := presentSellers[k][as.SellerID]; !ok {
				out = append(out, revenue.MonthlySettlementRow{
					Month:      m,
					Channel:    as.Channel,
					SellerID:   as.SellerID,
					BillStatus: string(db.SettlementStatusPending),
				})
			}
		}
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
