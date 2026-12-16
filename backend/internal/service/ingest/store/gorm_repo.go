package store

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"time"

	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/db"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/service/ingest"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// GormRepository implements ingest.Repository using GORM transactions and idempotent MySQL upserts.
type GormRepository struct {
	tx *gorm.DB
}

// NewGormRepository creates a GormRepository.
func NewGormRepository(tx *gorm.DB) *GormRepository {
	return &GormRepository{tx: tx}
}

func (r *GormRepository) GetCheckpoint(ctx context.Context, channel, sellerID, bizType string) (*ingest.CheckpointRecord, error) {
	cp, err := db.GetSyncCheckpoint(r.tx.WithContext(ctx), channel, sellerID, db.SyncBizType(bizType))
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &ingest.CheckpointRecord{
		Channel:    cp.Channel,
		SellerID:   cp.SellerID,
		BizType:    string(cp.BizType),
		CursorTime: cp.CursorTime,
		LastRunAt:  cp.LastRunAt,
		LastStatus: string(cp.LastStatus),
		LastCount:  cp.LastCount,
		LastError:  cp.LastError,
	}, nil
}

func (r *GormRepository) SaveCheckpoint(ctx context.Context, cp *ingest.CheckpointRecord) error {
	model := &db.SyncCheckpoint{
		Channel:    cp.Channel,
		SellerID:   cp.SellerID,
		BizType:    db.SyncBizType(cp.BizType),
		CursorTime: cp.CursorTime,
		LastRunAt:  cp.LastRunAt,
		LastStatus: db.SyncStatus(cp.LastStatus),
		LastCount:  cp.LastCount,
		LastError:  cp.LastError,
	}
	return db.UpsertSyncCheckpoint(r.tx.WithContext(ctx), model)
}

func (r *GormRepository) UpsertOrderWithItems(ctx context.Context, order *ingest.NormalizedOrder) error {
	return r.tx.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		header := db.FactOrder{
			Channel:         order.Channel,
			SellerID:        order.SellerID,
			ExtOrderID:      order.ExtOrderID,
			OriginalOrderID: order.OriginalOrderID,
			PackageType:     order.PackageType,
			Module:          order.Module,
			OrderStatus:     order.OrderStatus,
			AfterSaleStatus: order.AfterSaleStatus,
			OrderTime:       order.OrderTime,
			PayTime:         order.PayTime,
			DeliveryTime:    order.DeliveryTime,
			ConfirmTime:     order.ConfirmTime,
			CancelTime:      order.CancelTime,
			ExtUpdatedAt:    order.ExtUpdatedAt,
			GoodsAmount:     order.GoodsAmount,
			ShippingFee:     order.ShippingFee,
			TotalPayAmount:  order.TotalPayAmount,
			IsPaid:          order.IsPaid,
			IsConfirmed:     order.IsConfirmed,
			Stage:           order.Stage,
			BuyerKey:        order.BuyerKey,
			IsRepurchase:    order.IsRepurchase,
			RawJSON:         db.JSONRaw(order.RawJSON),
		}

		if err := tx.Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "channel"}, {Name: "ext_order_id"}},
			DoUpdates: clause.AssignmentColumns([]string{
				"seller_id",
				"original_order_id",
				"package_type",
				"module",
				"order_status",
				"after_sale_status",
				"order_time",
				"pay_time",
				"delivery_time",
				"confirm_time",
				"cancel_time",
				"ext_updated_at",
				"goods_amount",
				"shipping_fee",
				"total_pay_amount",
				"is_paid",
				"is_confirmed",
				"stage",
				"buyer_key",
				"is_repurchase",
				"raw_json",
				"updated_at",
			}),
		}).Create(&header).Error; err != nil {
			return err
		}

		var persisted db.FactOrder
		if err := tx.Select("id").Where("channel = ? AND ext_order_id = ?", order.Channel, order.ExtOrderID).First(&persisted).Error; err != nil {
			return err
		}

		if err := tx.Unscoped().Where("order_id = ?", persisted.ID).Delete(&db.FactOrderItem{}).Error; err != nil {
			return err
		}
		if len(order.Items) == 0 {
			return nil
		}

		items := make([]db.FactOrderItem, 0, len(order.Items))
		for _, it := range order.Items {
			items = append(items, db.FactOrderItem{
				OrderID:          persisted.ID,
				Channel:          it.Channel,
				ExtOrderID:       it.ExtOrderID,
				ExtItemID:        it.ExtItemID,
				ExtSkuCode:       it.ExtSkuCode,
				ErpCode:          it.ErpCode,
				ProductName:      it.ProductName,
				IP:               it.IP,
				Category:         it.Category,
				Quantity:         it.Quantity,
				UnitPrice:        it.UnitPrice,
				PaidAmount:       it.PaidAmount,
				UnitCostSnapshot: it.UnitCostSnapshot,
			})
		}
		return tx.Create(&items).Error
	})
}

func (r *GormRepository) UpsertRefundWithItems(ctx context.Context, refund *ingest.NormalizedRefund) error {
	return r.tx.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		header := db.FactRefund{
			Channel:             refund.Channel,
			SellerID:            refund.SellerID,
			ExtRefundID:         refund.ExtRefundID,
			ExtOrderID:          refund.ExtOrderID,
			ReturnType:          refund.ReturnType,
			AfterSaleStatus:     refund.AfterSaleStatus,
			RefundStatus:        refund.RefundStatus,
			IsRefunded:          refund.IsRefunded,
			ApplyTime:           refund.ApplyTime,
			RefundFinishTime:    refund.RefundFinishTime,
			ExtUpdatedAt:        refund.ExtUpdatedAt,
			RefundGoodsAmount:   refund.RefundGoodsAmount,
			RefundFreightAmount: refund.RefundFreightAmount,
			Stage:               refund.Stage,
			DelayBand:           refund.DelayBand,
			ExtReasonID:         refund.ExtReasonID,
			ExtReasonText:       refund.ExtReasonText,
			StdReason:           refund.StdReason,
			RawJSON:             db.JSONRaw(refund.RawJSON),
		}

		if err := tx.Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "channel"}, {Name: "ext_refund_id"}},
			DoUpdates: clause.AssignmentColumns([]string{
				"seller_id",
				"ext_order_id",
				"return_type",
				"after_sale_status",
				"refund_status",
				"is_refunded",
				"apply_time",
				"refund_finish_time",
				"ext_updated_at",
				"refund_goods_amount",
				"refund_freight_amount",
				"stage",
				"delay_band",
				"ext_reason_id",
				"ext_reason_text",
				"std_reason",
				"raw_json",
				"updated_at",
			}),
		}).Create(&header).Error; err != nil {
			return err
		}

		var persisted db.FactRefund
		if err := tx.Select("id").Where("channel = ? AND ext_refund_id = ?", refund.Channel, refund.ExtRefundID).First(&persisted).Error; err != nil {
			return err
		}

		if err := tx.Unscoped().Where("refund_id = ?", persisted.ID).Delete(&db.FactRefundItem{}).Error; err != nil {
			return err
		}
		if len(refund.Items) == 0 {
			return nil
		}

		items := make([]db.FactRefundItem, 0, len(refund.Items))
		for _, it := range refund.Items {
			items = append(items, db.FactRefundItem{
				RefundID:     persisted.ID,
				Channel:      it.Channel,
				ExtRefundID:  it.ExtRefundID,
				ExtOrderID:   it.ExtOrderID,
				ExtItemID:    it.ExtItemID,
				ExtSkuCode:   it.ExtSkuCode,
				ProductName:  it.ProductName,
				IP:           it.IP,
				Category:     it.Category,
				AppliedQty:   it.AppliedQty,
				RefundedQty:  it.RefundedQty,
				RefundAmount: it.RefundAmount,
			})
		}
		return tx.Create(&items).Error
	})
}

func (r *GormRepository) FindOrderTimesByExtID(ctx context.Context, channel, extOrderID string) (*ingest.OrderTimes, bool, error) {
	var row db.FactOrder
	err := r.tx.WithContext(ctx).
		Select("order_time, pay_time, confirm_time, shipping_fee, module, buyer_key, is_paid").
		Where("channel = ? AND ext_order_id = ?", channel, extOrderID).
		First(&row).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, false, nil
		}
		return nil, false, err
	}
	return &ingest.OrderTimes{
		OrderTime:   row.OrderTime,
		PayTime:     row.PayTime,
		ConfirmTime: row.ConfirmTime,
		ShippingFee: row.ShippingFee,
		Module:      row.Module,
		BuyerKey:    row.BuyerKey,
		IsPaid:      row.IsPaid,
	}, true, nil
}

func (r *GormRepository) FindRefundTimesByExtID(ctx context.Context, channel, extRefundID string) (*ingest.RefundTimes, bool, error) {
	var row db.FactRefund
	err := r.tx.WithContext(ctx).
		Select("refund_finish_time, ext_updated_at").
		Where("channel = ? AND ext_refund_id = ?", channel, extRefundID).
		First(&row).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, false, nil
		}
		return nil, false, err
	}
	return &ingest.RefundTimes{
		RefundFinishTime: row.RefundFinishTime,
		ExtUpdatedAt:     row.ExtUpdatedAt,
	}, true, nil
}

func (r *GormRepository) LookupSkuMappings(ctx context.Context, channel string, keys []ingest.SkuLookupKey) (map[ingest.SkuLookupKey]ingest.SkuDim, error) {
	if len(keys) == 0 {
		return nil, nil
	}
	itemSet := make(map[string]struct{}, len(keys))
	itemIDs := make([]string, 0, len(keys))
	for _, k := range keys {
		if k.ExtItemID == "" {
			continue
		}
		if _, ok := itemSet[k.ExtItemID]; !ok {
			itemSet[k.ExtItemID] = struct{}{}
			itemIDs = append(itemIDs, k.ExtItemID)
		}
	}
	if len(itemIDs) == 0 {
		return nil, nil
	}

	var rows []db.SkuDimMapping
	if err := r.tx.WithContext(ctx).
		Where("channel = ? AND ext_item_id IN ?", channel, itemIDs).
		Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make(map[ingest.SkuLookupKey]ingest.SkuDim, len(rows))
	for _, row := range rows {
		out[ingest.SkuLookupKey{ExtItemID: row.ExtItemID, ExtSkuCode: row.ExtSkuCode}] = ingest.SkuDim{
			IP:             row.IP,
			Category:       row.Category,
			ModuleOverride: row.ModuleOverride,
			UnitCost:       row.UnitCost,
		}
	}
	return out, nil
}

func (r *GormRepository) LookupRefundReasonMapping(ctx context.Context, channel, extReasonID string) (*ingest.RefundReasonDim, error) {
	var row db.RefundReasonMapping
	err := r.tx.WithContext(ctx).
		Where("channel = ? AND ext_reason_id = ?", channel, extReasonID).
		First(&row).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &ingest.RefundReasonDim{
		StdReason:      row.StdReason,
		IsControllable: row.IsControllable,
	}, nil
}

func (r *GormRepository) RecomputeBuyerDrawRepurchase(ctx context.Context, channel, buyerKey string) ([]string, error) {
	if buyerKey == "" {
		return nil, nil
	}
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		loc = time.FixedZone("CST", 8*3600)
	}

	var changedDates []string
	err = r.tx.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var rows []db.FactOrder
		if err := tx.
			Select("id, ext_order_id, order_time, pay_time, is_paid, is_repurchase, raw_json").
			Where("channel = ? AND buyer_key = ? AND module IN ?", channel, buyerKey, ingest.DrawModuleList).
			Find(&rows).Error; err != nil {
			return err
		}
		if len(rows) == 0 {
			return nil
		}

		// Sort using DATETIME(3) millisecond-truncated pivot so tie-breaking matches persisted MySQL precision.
		pivotOf := func(o db.FactOrder) time.Time {
			if o.PayTime != nil && !o.PayTime.IsZero() {
				return o.PayTime.Truncate(time.Millisecond)
			}
			return o.OrderTime.Truncate(time.Millisecond)
		}
		sort.Slice(rows, func(i, j int) bool {
			pi, pj := pivotOf(rows[i]), pivotOf(rows[j])
			if !pi.Equal(pj) {
				return pi.Before(pj)
			}
			return rows[i].ExtOrderID < rows[j].ExtOrderID
		})

		dateSet := make(map[string]struct{})
		seenPriorPaid := false
		for _, row := range rows {
			var desired bool
			if row.IsPaid {
				if explicitVal, ok := ingest.ExplicitRawRepurchase(json.RawMessage(row.RawJSON)); ok {
					desired = explicitVal
				} else {
					desired = seenPriorPaid
				}
				seenPriorPaid = true
			} else {
				desired = false
			}
			if row.IsRepurchase != desired {
				if err := tx.Model(&db.FactOrder{}).Where("id = ?", row.ID).Update("is_repurchase", desired).Error; err != nil {
					return err
				}
				if !row.OrderTime.IsZero() && !ingest.IsSentinelTime(row.OrderTime) {
					dateSet[row.OrderTime.In(loc).Format("2006-01-02")] = struct{}{}
				}
				if row.PayTime != nil && !row.PayTime.IsZero() && !ingest.IsSentinelTime(*row.PayTime) {
					dateSet[row.PayTime.In(loc).Format("2006-01-02")] = struct{}{}
				}
			}
		}
		for d := range dateSet {
			changedDates = append(changedDates, d)
		}
		sort.Strings(changedDates)
		return nil
	})
	return changedDates, err
}
