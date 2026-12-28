package open

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/db"

	"gorm.io/gorm"
)

// GormClientStore loads OpenAPIClient records from MySQL via GORM.
type GormClientStore struct {
	tx *gorm.DB
}

func NewGormClientStore(tx *gorm.DB) *GormClientStore {
	return &GormClientStore{tx: tx}
}

func (s *GormClientStore) GetByAppKey(ctx context.Context, appKey string) (*ClientRecord, error) {
	if s == nil || s.tx == nil {
		return nil, fmt.Errorf("database connection is nil")
	}
	rec, err := db.GetOpenAPIClientByAppKey(s.tx.WithContext(ctx), appKey)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrClientNotFound
		}
		return nil, err
	}
	allowedChannels, err := decodeJSONStringSlice(rec.AllowedChannels)
	if err != nil {
		return nil, fmt.Errorf("decode open_api_clients.allowed_channels (id=%d): %w", rec.ID, err)
	}
	allowedScopes, err := decodeJSONStringSlice(rec.AllowedScopes)
	if err != nil {
		return nil, fmt.Errorf("decode open_api_clients.allowed_scopes (id=%d): %w", rec.ID, err)
	}
	ipWhitelist, err := decodeJSONStringSlice(rec.IPWhitelist)
	if err != nil {
		return nil, fmt.Errorf("decode open_api_clients.ip_whitelist (id=%d): %w", rec.ID, err)
	}
	return &ClientRecord{
		ID:              rec.ID,
		Name:            rec.Name,
		AppKey:          rec.AppKey,
		AppSecretEnc:    rec.AppSecretEnc,
		AllowedChannels: allowedChannels,
		AllowedScopes:   allowedScopes,
		RateLimitRPM:    rec.RateLimitRPM,
		IPWhitelist:     ipWhitelist,
		Status:          rec.Status,
	}, nil
}

func decodeJSONStringSlice(raw db.JSONRaw) ([]string, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var out []string
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return cleanCSVSlice(out), nil
}

// SyncReader abstracts incremental cursor-based reads of normalized order and refund facts.
type SyncReader interface {
	ListOrders(ctx context.Context, q SyncQuery) ([]SyncOrderOut, bool, *syncCursor, error)
	ListRefunds(ctx context.Context, q SyncQuery) ([]SyncRefundOut, bool, *syncCursor, error)
}

// SyncQuery specifies keyset pagination filters for incremental sync endpoints.
type SyncQuery struct {
	Channels     []string
	UpdatedAfter *time.Time
	Cursor       *syncCursor
	Limit        int
}

// GormSyncReader implements SyncReader against fact_orders/fact_order_items and fact_refunds/fact_refund_items.
type GormSyncReader struct {
	tx *gorm.DB
}

func NewGormSyncReader(tx *gorm.DB) *GormSyncReader {
	return &GormSyncReader{tx: tx}
}

func (r *GormSyncReader) ListOrders(ctx context.Context, q SyncQuery) ([]SyncOrderOut, bool, *syncCursor, error) {
	if r == nil || r.tx == nil {
		return nil, false, nil, fmt.Errorf("database connection is nil")
	}
	query := r.tx.WithContext(ctx).Model(&db.FactOrder{}).Where("channel IN ?", q.Channels)
	if q.Cursor != nil {
		query = query.Where("(ext_updated_at > ? OR (ext_updated_at = ? AND id > ?))", q.Cursor.TS, q.Cursor.TS, q.Cursor.ID)
	} else if q.UpdatedAfter != nil {
		query = query.Where("ext_updated_at >= ?", *q.UpdatedAfter)
	}

	var rows []db.FactOrder
	if err := query.Order("ext_updated_at ASC, id ASC").Limit(q.Limit + 1).Find(&rows).Error; err != nil {
		return nil, false, nil, err
	}

	hasMore := len(rows) > q.Limit
	if hasMore {
		rows = rows[:q.Limit]
	}

	orderIDs := make([]uint, len(rows))
	for i, o := range rows {
		orderIDs[i] = o.ID
	}

	itemsByOrder := make(map[uint][]SyncOrderItemOut, len(orderIDs))
	if len(orderIDs) > 0 {
		var items []db.FactOrderItem
		if err := r.tx.WithContext(ctx).
			Where("order_id IN ?", orderIDs).
			Order("order_id ASC, id ASC").
			Find(&items).Error; err != nil {
			return nil, false, nil, err
		}
		for _, it := range items {
			itemsByOrder[it.OrderID] = append(itemsByOrder[it.OrderID], SyncOrderItemOut{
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
	}

	out := make([]SyncOrderOut, len(rows))
	for i, o := range rows {
		items := itemsByOrder[o.ID]
		if items == nil {
			items = []SyncOrderItemOut{}
		}
		out[i] = SyncOrderOut{
			ID:                       o.ID,
			Channel:                  o.Channel,
			SellerID:                 o.SellerID,
			ExtOrderID:               o.ExtOrderID,
			OriginalOrderID:          o.OriginalOrderID,
			PackageType:              o.PackageType,
			Module:                   o.Module,
			OrderStatus:              o.OrderStatus,
			AfterSaleStatus:          o.AfterSaleStatus,
			OrderTime:                o.OrderTime,
			PayTime:                  o.PayTime,
			DeliveryTime:             o.DeliveryTime,
			ConfirmTime:              o.ConfirmTime,
			CancelTime:               o.CancelTime,
			PromiseLastDeliveryTime:  o.PromiseLastDeliveryTime,
			PresaleDeliveryStartTime: o.PresaleDeliveryStartTime,
			PresaleDeliveryEndTime:   o.PresaleDeliveryEndTime,
			ExtUpdatedAt:             o.ExtUpdatedAt,
			GoodsAmount:              o.GoodsAmount,
			ShippingFee:              o.ShippingFee,
			TotalPayAmount:           o.TotalPayAmount,
			DepositAmount:            o.DepositAmount,
			MerchantDiscount:         o.MerchantDiscount,
			PlatformDiscount:         o.PlatformDiscount,
			MerchantActualReceive:    o.MerchantActualReceive,
			ChangePriceAmount:        o.ChangePriceAmount,
			PaymentType:              o.PaymentType,
			ExpressCompanyCode:       o.ExpressCompanyCode,
			ExpressTrackingNo:        o.ExpressTrackingNo,
			LogisticsMode:            o.LogisticsMode,
			PlanInfoName:             o.PlanInfoName,
			IsUnpack:                 o.IsUnpack,
			PackageCount:             o.PackageCount,
			ReceiverCountry:          o.ReceiverCountry,
			ReceiverProvince:         o.ReceiverProvince,
			ReceiverCity:             o.ReceiverCity,
			ReceiverDistrict:         o.ReceiverDistrict,
			CustomerRemark:           o.CustomerRemark,
			SellerRemark:             o.SellerRemark,
			SellerRemarkFlag:         o.SellerRemarkFlag,
			OpenAddressID:            o.OpenAddressID,
			IsPaid:                   o.IsPaid,
			IsConfirmed:              o.IsConfirmed,
			IsMixedOrder:             o.IsMixedOrder,
			Stage:                    o.Stage,
			BuyerKey:                 o.BuyerKey,
			IsRepurchase:             o.IsRepurchase,
			IsBuyerRepurchase:        o.IsBuyerRepurchase,
			DrawKind:                 o.DrawKind,
			DrawBatchID:              o.DrawBatchID,
			BatchCompletedAt:         o.BatchCompletedAt,
			Items:                    items,
		}
	}

	var nextCursor *syncCursor
	if hasMore && len(rows) > 0 {
		last := rows[len(rows)-1]
		nextCursor = &syncCursor{TS: last.ExtUpdatedAt, ID: last.ID}
	}
	return out, hasMore, nextCursor, nil
}

func (r *GormSyncReader) ListRefunds(ctx context.Context, q SyncQuery) ([]SyncRefundOut, bool, *syncCursor, error) {
	if r == nil || r.tx == nil {
		return nil, false, nil, fmt.Errorf("database connection is nil")
	}
	query := r.tx.WithContext(ctx).Model(&db.FactRefund{}).Where("channel IN ?", q.Channels)
	if q.Cursor != nil {
		query = query.Where("(ext_updated_at > ? OR (ext_updated_at = ? AND id > ?))", q.Cursor.TS, q.Cursor.TS, q.Cursor.ID)
	} else if q.UpdatedAfter != nil {
		query = query.Where("ext_updated_at >= ?", *q.UpdatedAfter)
	}

	var rows []db.FactRefund
	if err := query.Order("ext_updated_at ASC, id ASC").Limit(q.Limit + 1).Find(&rows).Error; err != nil {
		return nil, false, nil, err
	}

	hasMore := len(rows) > q.Limit
	if hasMore {
		rows = rows[:q.Limit]
	}

	refundIDs := make([]uint, len(rows))
	for i, rf := range rows {
		refundIDs[i] = rf.ID
	}

	itemsByRefund := make(map[uint][]SyncRefundItemOut, len(refundIDs))
	if len(refundIDs) > 0 {
		var items []db.FactRefundItem
		if err := r.tx.WithContext(ctx).
			Where("refund_id IN ?", refundIDs).
			Order("refund_id ASC, id ASC").
			Find(&items).Error; err != nil {
			return nil, false, nil, err
		}
		for _, it := range items {
			itemsByRefund[it.RefundID] = append(itemsByRefund[it.RefundID], SyncRefundItemOut{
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
	}

	out := make([]SyncRefundOut, len(rows))
	for i, rf := range rows {
		items := itemsByRefund[rf.ID]
		if items == nil {
			items = []SyncRefundItemOut{}
		}
		var photos []string
		if len(rf.ProofPhotos) > 0 {
			_ = json.Unmarshal(rf.ProofPhotos, &photos)
		}
		out[i] = SyncRefundOut{
			ID:                       rf.ID,
			Channel:                  rf.Channel,
			SellerID:                 rf.SellerID,
			ExtRefundID:              rf.ExtRefundID,
			ExtOrderID:               rf.ExtOrderID,
			ExchangePackageID:        rf.ExchangePackageID,
			ReturnType:               rf.ReturnType,
			AfterSaleStatus:          rf.AfterSaleStatus,
			RefundStatus:             rf.RefundStatus,
			IsRefunded:               rf.IsRefunded,
			ApplyTime:                rf.ApplyTime,
			RefundFinishTime:         rf.RefundFinishTime,
			FillExpressTime:          rf.FillExpressTime,
			ExpressSignTime:          rf.ExpressSignTime,
			AutoReceiveDeadline:      rf.AutoReceiveDeadline,
			ExtUpdatedAt:             rf.ExtUpdatedAt,
			RefundGoodsAmount:        rf.RefundGoodsAmount,
			RefundFreightAmount:      rf.RefundFreightAmount,
			ReturnExpressRefundable:  rf.ReturnExpressRefundable,
			ReturnExpressRefunded:    rf.ReturnExpressRefunded,
			ReceiveAbnormalType:      rf.ReceiveAbnormalType,
			ShipNeeded:               rf.ShipNeeded,
			ReturnExpressNo:          rf.ReturnExpressNo,
			ReturnExpressCompany:     rf.ReturnExpressCompany,
			ReturnExpressCompanyCode: rf.ReturnExpressCompanyCode,
			OpenAddressID:            rf.OpenAddressID,
			Desc:                     rf.Desc,
			Note:                     rf.Note,
			ProofPhotos:              photos,
			Stage:                    rf.Stage,
			DelayBand:                rf.DelayBand,
			ExtReasonID:              rf.ExtReasonID,
			ExtReasonText:            rf.ExtReasonText,
			StdReason:                rf.StdReason,
			Items:                    items,
		}
	}

	var nextCursor *syncCursor
	if hasMore && len(rows) > 0 {
		last := rows[len(rows)-1]
		nextCursor = &syncCursor{TS: last.ExtUpdatedAt, ID: last.ID}
	}
	return out, hasMore, nextCursor, nil
}
