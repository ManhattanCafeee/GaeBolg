package store

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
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
			Channel:                  order.Channel,
			SellerID:                 order.SellerID,
			ExtOrderID:               order.ExtOrderID,
			OriginalOrderID:          order.OriginalOrderID,
			PackageType:              order.PackageType,
			Module:                   order.Module,
			OrderStatus:              order.OrderStatus,
			AfterSaleStatus:          order.AfterSaleStatus,
			OrderTime:                order.OrderTime,
			PayTime:                  order.PayTime,
			DeliveryTime:             order.DeliveryTime,
			ConfirmTime:              order.ConfirmTime,
			CancelTime:               order.CancelTime,
			PromiseLastDeliveryTime:  order.PromiseLastDeliveryTime,
			PresaleDeliveryStartTime: order.PresaleDeliveryStartTime,
			PresaleDeliveryEndTime:   order.PresaleDeliveryEndTime,
			ExtUpdatedAt:             order.ExtUpdatedAt,
			GoodsAmount:              order.GoodsAmount,
			ShippingFee:              order.ShippingFee,
			TotalPayAmount:           order.TotalPayAmount,
			DepositAmount:            order.DepositAmount,
			MerchantDiscount:         order.MerchantDiscount,
			PlatformDiscount:         order.PlatformDiscount,
			MerchantActualReceive:    order.MerchantActualReceive,
			ChangePriceAmount:        order.ChangePriceAmount,
			PaymentType:              order.PaymentType,
			ExpressCompanyCode:       order.ExpressCompanyCode,
			ExpressTrackingNo:        order.ExpressTrackingNo,
			LogisticsMode:            order.LogisticsMode,
			PlanInfoName:             order.PlanInfoName,
			IsUnpack:                 order.IsUnpack,
			PackageCount:             order.PackageCount,
			ReceiverCountry:          order.ReceiverCountry,
			ReceiverProvince:         order.ReceiverProvince,
			ReceiverCity:             order.ReceiverCity,
			ReceiverDistrict:         order.ReceiverDistrict,
			CustomerRemark:           order.CustomerRemark,
			SellerRemark:             order.SellerRemark,
			SellerRemarkFlag:         order.SellerRemarkFlag,
			OpenAddressID:            order.OpenAddressID,
			IsPaid:                   order.IsPaid,
			IsConfirmed:              order.IsConfirmed,
			IsMixedOrder:             order.IsMixedOrder,
			Stage:                    order.Stage,
			BuyerKey:                 order.BuyerKey,
			IsRepurchase:             order.IsRepurchase,
			IsBuyerRepurchase:        order.IsBuyerRepurchase,
			DrawKind:                 order.DrawKind,
			DrawBatchID:              order.DrawBatchID,
			BatchCompletedAt:         order.BatchCompletedAt,
			RawJSON:                  db.JSONRaw(order.RawJSON),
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
				"promise_last_delivery_time",
				"presale_delivery_start_time",
				"presale_delivery_end_time",
				"ext_updated_at",
				"goods_amount",
				"shipping_fee",
				"total_pay_amount",
				"deposit_amount",
				"merchant_discount",
				"platform_discount",
				"merchant_actual_receive",
				"change_price_amount",
				"payment_type",
				"express_company_code",
				"express_tracking_no",
				"logistics_mode",
				"plan_info_name",
				"is_unpack",
				"package_count",
				"receiver_country",
				"receiver_province",
				"receiver_city",
				"receiver_district",
				"customer_remark",
				"seller_remark",
				"seller_remark_flag",
				"open_address_id",
				"is_paid",
				"is_confirmed",
				"is_mixed_order",
				"stage",
				"buyer_key",
				"is_repurchase",
				"is_buyer_repurchase",
				"draw_kind",
				"draw_batch_id",
				"batch_completed_at",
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
				Barcode:          it.Barcode,
				ProductName:      it.ProductName,
				SkuSpec:          it.SkuSpec,
				ImageURL:         it.ImageURL,
				IP:               it.IP,
				Category:         it.Category,
				Quantity:         it.Quantity,
				RawPrice:         it.RawPrice,
				UnitPrice:        it.UnitPrice,
				PaidAmount:       it.PaidAmount,
				MerchantDiscount: it.MerchantDiscount,
				PlatformDiscount: it.PlatformDiscount,
				TaxAmount:        it.TaxAmount,
				DepositAmount:    it.DepositAmount,
				IsGift:           it.IsGift,
				IsPresale:        it.IsPresale,
				DeliveryMode:     it.DeliveryMode,
				UnitCostSnapshot: it.UnitCostSnapshot,
			})
		}
		return tx.Create(&items).Error
	})
}

func (r *GormRepository) UpsertRefundWithItems(ctx context.Context, refund *ingest.NormalizedRefund) error {
	return r.tx.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		header := db.FactRefund{
			Channel:                  refund.Channel,
			SellerID:                 refund.SellerID,
			ExtRefundID:              refund.ExtRefundID,
			ExtOrderID:               refund.ExtOrderID,
			ExchangePackageID:        refund.ExchangePackageID,
			ReturnType:               refund.ReturnType,
			AfterSaleStatus:          refund.AfterSaleStatus,
			RefundStatus:             refund.RefundStatus,
			IsRefunded:               refund.IsRefunded,
			ApplyTime:                refund.ApplyTime,
			RefundFinishTime:         refund.RefundFinishTime,
			FillExpressTime:          refund.FillExpressTime,
			ExpressSignTime:          refund.ExpressSignTime,
			AutoReceiveDeadline:      refund.AutoReceiveDeadline,
			ExtUpdatedAt:             refund.ExtUpdatedAt,
			RefundGoodsAmount:        refund.RefundGoodsAmount,
			RefundFreightAmount:      refund.RefundFreightAmount,
			ReturnExpressRefundable:  refund.ReturnExpressRefundable,
			ReturnExpressRefunded:    refund.ReturnExpressRefunded,
			ReceiveAbnormalType:      refund.ReceiveAbnormalType,
			ShipNeeded:               refund.ShipNeeded,
			ReturnExpressNo:          refund.ReturnExpressNo,
			ReturnExpressCompany:     refund.ReturnExpressCompany,
			ReturnExpressCompanyCode: refund.ReturnExpressCompanyCode,
			OpenAddressID:            refund.OpenAddressID,
			Desc:                     refund.Desc,
			Note:                     refund.Note,
			ProofPhotos:              db.JSONRaw(refund.ProofPhotos),
			Stage:                    refund.Stage,
			DelayBand:                refund.DelayBand,
			ExtReasonID:              refund.ExtReasonID,
			ExtReasonText:            refund.ExtReasonText,
			StdReason:                refund.StdReason,
			RawJSON:                  db.JSONRaw(refund.RawJSON),
		}

		if err := tx.Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "channel"}, {Name: "ext_refund_id"}},
			DoUpdates: clause.AssignmentColumns([]string{
				"seller_id",
				"ext_order_id",
				"exchange_package_id",
				"return_type",
				"after_sale_status",
				"refund_status",
				"is_refunded",
				"apply_time",
				"refund_finish_time",
				"fill_express_time",
				"express_sign_time",
				"auto_receive_deadline",
				"ext_updated_at",
				"refund_goods_amount",
				"refund_freight_amount",
				"return_express_refundable",
				"return_express_refunded",
				"receive_abnormal_type",
				"ship_needed",
				"return_express_no",
				"return_express_company",
				"return_express_company_code",
				"open_address_id",
				"refund_desc",
				"refund_note",
				"proof_photos",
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
				RefundID:         persisted.ID,
				Channel:          it.Channel,
				ExtRefundID:      it.ExtRefundID,
				ExtOrderID:       it.ExtOrderID,
				ExtItemID:        it.ExtItemID,
				ExtSkuCode:       it.ExtSkuCode,
				Barcode:          it.Barcode,
				ProductName:      it.ProductName,
				ImageURL:         it.ImageURL,
				IP:               it.IP,
				Category:         it.Category,
				UnitPrice:        it.UnitPrice,
				BoughtQty:        it.BoughtQty,
				AppliedQty:       it.AppliedQty,
				RefundedQty:      it.RefundedQty,
				RefundAmount:     it.RefundAmount,
				ExchangeItemID:   it.ExchangeItemID,
				ExchangeItemName: it.ExchangeItemName,
				ExchangeSkuCode:  it.ExchangeSkuCode,
				ExchangeBarcode:  it.ExchangeBarcode,
			})
		}
		return tx.Create(&items).Error
	})
}

func (r *GormRepository) FindOrderTimesByExtID(ctx context.Context, channel, extOrderID string) (*ingest.OrderTimes, bool, error) {
	var row db.FactOrder
	err := r.tx.WithContext(ctx).
		Select("id, order_time, pay_time, confirm_time, batch_completed_at, shipping_fee, module, buyer_key, is_paid").
		Where("channel = ? AND ext_order_id = ?", channel, extOrderID).
		First(&row).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, false, nil
		}
		return nil, false, err
	}
	var itemRows []db.FactOrderItem
	if err := r.tx.WithContext(ctx).
		Select("ext_item_id, ext_sku_code, barcode, product_name, ip, category").
		Where("order_id = ?", row.ID).
		Order("id asc").
		Find(&itemRows).Error; err != nil {
		return nil, false, err
	}
	items := make([]ingest.OrderItemRef, 0, len(itemRows))
	for _, it := range itemRows {
		items = append(items, ingest.OrderItemRef{
			ExtItemID:   it.ExtItemID,
			ExtSkuCode:  it.ExtSkuCode,
			Barcode:     it.Barcode,
			ProductName: it.ProductName,
			IP:          it.IP,
			Category:    it.Category,
		})
	}
	return &ingest.OrderTimes{
		OrderTime:        row.OrderTime,
		PayTime:          row.PayTime,
		ConfirmTime:      row.ConfirmTime,
		BatchCompletedAt: row.BatchCompletedAt,
		ShippingFee:      row.ShippingFee,
		Module:           row.Module,
		BuyerKey:         row.BuyerKey,
		IsPaid:           row.IsPaid,
		Items:            items,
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
			IsPresale:      row.IsPresale,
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
			Select("id, ext_order_id, module, order_time, pay_time, is_paid, is_repurchase, is_buyer_repurchase, raw_json").
			Where("channel = ? AND buyer_key = ?", channel, buyerKey).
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
		seenPriorAnyPaid := false
		seenPriorDrawPaid := false
		for _, row := range rows {
			isDraw := ingest.IsDrawModule(row.Module)
			var desiredDraw, desiredAll bool
			if row.IsPaid {
				desiredAll = seenPriorAnyPaid
				seenPriorAnyPaid = true
				if isDraw {
					if explicitVal, ok := ingest.ExplicitRawRepurchase(json.RawMessage(row.RawJSON)); ok {
						desiredDraw = explicitVal
					} else {
						desiredDraw = seenPriorDrawPaid
					}
					seenPriorDrawPaid = true
				}
			}
			if row.IsRepurchase != desiredDraw || row.IsBuyerRepurchase != desiredAll {
				if err := tx.Model(&db.FactOrder{}).Where("id = ?", row.ID).Updates(map[string]any{
					"is_repurchase":       desiredDraw,
					"is_buyer_repurchase": desiredAll,
				}).Error; err != nil {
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

func (r *GormRepository) ListRawOrdersBatch(ctx context.Context, channel string, from, to *time.Time, timeBasis string, afterID uint, limit int) ([]ingest.RawOrderRecord, error) {
	if limit <= 0 {
		limit = 200
	}
	q := r.tx.WithContext(ctx).
		Model(&db.FactOrder{}).
		Select("id, channel, seller_id, ext_order_id, order_time, pay_time, raw_json").
		Where("channel = ? AND id > ?", channel, afterID)
	orderTimeBasis := strings.EqualFold(strings.TrimSpace(timeBasis), "order_time")
	if from != nil {
		if orderTimeBasis {
			q = q.Where("order_time >= ?", *from)
		} else {
			q = q.Where("(pay_time >= ? OR (pay_time IS NULL AND order_time >= ?))", *from, *from)
		}
	}
	if to != nil {
		if orderTimeBasis {
			q = q.Where("order_time <= ?", *to)
		} else {
			q = q.Where("(pay_time <= ? OR (pay_time IS NULL AND order_time <= ?))", *to, *to)
		}
	}
	var rows []db.FactOrder
	if err := q.Order("id asc").Limit(limit).Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]ingest.RawOrderRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, ingest.RawOrderRecord{
			ID:         row.ID,
			Channel:    row.Channel,
			SellerID:   row.SellerID,
			ExtOrderID: row.ExtOrderID,
			OrderTime:  row.OrderTime,
			PayTime:    row.PayTime,
			RawJSON:    json.RawMessage(row.RawJSON),
		})
	}
	return out, nil
}

func (r *GormRepository) ListRawRefundsBatch(ctx context.Context, channel string, from, to *time.Time, afterID uint, limit int) ([]ingest.RawRefundRecord, error) {
	if limit <= 0 {
		limit = 200
	}
	q := r.tx.WithContext(ctx).
		Model(&db.FactRefund{}).
		Select("id, channel, seller_id, ext_refund_id, refund_finish_time, ext_updated_at, raw_json").
		Where("channel = ? AND id > ?", channel, afterID)
	if from != nil {
		q = q.Where("(refund_finish_time >= ? OR (refund_finish_time IS NULL AND ext_updated_at >= ?))", *from, *from)
	}
	if to != nil {
		q = q.Where("(refund_finish_time <= ? OR (refund_finish_time IS NULL AND ext_updated_at <= ?))", *to, *to)
	}
	var rows []db.FactRefund
	if err := q.Order("id asc").Limit(limit).Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]ingest.RawRefundRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, ingest.RawRefundRecord{
			ID:               row.ID,
			Channel:          row.Channel,
			SellerID:         row.SellerID,
			ExtRefundID:      row.ExtRefundID,
			RefundFinishTime: row.RefundFinishTime,
			ExtUpdatedAt:     row.ExtUpdatedAt,
			RawJSON:          json.RawMessage(row.RawJSON),
		})
	}
	return out, nil
}
