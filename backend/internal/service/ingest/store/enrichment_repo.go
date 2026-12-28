package store

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/db"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/service/ingest"

	"gorm.io/gorm"
)

var _ ingest.EnrichmentRepository = (*GormRepository)(nil)

// UpsertCatalogSkuMapping merges XHS catalog metadata non-destructively into sku_dim_mappings.
// Operator-maintained fields (IP, UnitCost, ModuleOverride, non-default Category, explicit IsPresale) are never overwritten.
func (r *GormRepository) UpsertCatalogSkuMapping(ctx context.Context, rec *ingest.CatalogSkuRecord) error {
	if rec == nil || rec.ExtItemID == "" {
		return nil
	}
	return r.tx.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var existing db.SkuDimMapping
		err := tx.Where("channel = ? AND ext_item_id = ? AND ext_sku_code = ?", rec.Channel, rec.ExtItemID, rec.ExtSkuCode).
			First(&existing).Error
		now := rec.SyncedAt
		if now.IsZero() {
			now = time.Now()
		}

		if errors.Is(err, gorm.ErrRecordNotFound) {
			cat := strings.TrimSpace(rec.XhsCategoryName)
			if cat == "" {
				cat = ingest.DefaultDimUnknown
			}
			ip := strings.TrimSpace(rec.IP)
			if ip == "" {
				ip = ingest.DefaultDimUnknown
			}
			row := db.SkuDimMapping{
				Channel:          rec.Channel,
				ExtItemID:        rec.ExtItemID,
				ExtSkuCode:       rec.ExtSkuCode,
				ErpCode:          rec.ErpCode,
				Barcode:          rec.Barcode,
				ProductName:      rec.ProductName,
				Spec:             rec.Spec,
				ImageURL:         rec.ImageURL,
				IP:               ip,
				Category:         cat,
				IsPresale:        rec.IsPresale,
				IsGift:           rec.IsGift,
				OriginalPrice:    rec.OriginalPrice,
				BrandID:          rec.BrandID,
				BrandName:        rec.BrandName,
				XhsCategoryID:    rec.XhsCategoryID,
				XhsCategoryName:  rec.XhsCategoryName,
				DeliveryMode:     rec.DeliveryMode,
				UnionItemDetails: db.JSONRaw(rec.UnionItemDetails),
				MetaSource:       "xhs_catalog",
				CatalogSyncedAt:  &now,
			}
			return tx.Create(&row).Error
		}
		if err != nil {
			return err
		}

		updates := map[string]any{
			"brand_id":          rec.BrandID,
			"brand_name":        rec.BrandName,
			"xhs_category_id":   rec.XhsCategoryID,
			"xhs_category_name": rec.XhsCategoryName,
			"delivery_mode":     rec.DeliveryMode,
			"is_gift":           rec.IsGift,
			"catalog_synced_at": &now,
		}
		if strings.TrimSpace(existing.ErpCode) == "" && rec.ErpCode != "" {
			updates["erp_code"] = rec.ErpCode
		}
		if strings.TrimSpace(existing.Barcode) == "" && rec.Barcode != "" {
			updates["barcode"] = rec.Barcode
		}
		if strings.TrimSpace(existing.ProductName) == "" && rec.ProductName != "" {
			updates["product_name"] = rec.ProductName
		}
		if strings.TrimSpace(existing.Spec) == "" && rec.Spec != "" {
			updates["spec"] = rec.Spec
		}
		if strings.TrimSpace(existing.ImageURL) == "" && rec.ImageURL != "" {
			updates["image_url"] = rec.ImageURL
		}
		if existing.OriginalPrice == nil && rec.OriginalPrice != nil {
			updates["original_price"] = rec.OriginalPrice
		}
		if len(rec.UnionItemDetails) > 0 {
			updates["union_item_details"] = db.JSONRaw(rec.UnionItemDetails)
		}
		if (strings.TrimSpace(existing.IP) == "" || existing.IP == ingest.DefaultDimUnknown) && strings.TrimSpace(rec.IP) != "" {
			updates["ip"] = strings.TrimSpace(rec.IP)
		}
		if (strings.TrimSpace(existing.Category) == "" || existing.Category == ingest.DefaultDimUnknown) && rec.XhsCategoryName != "" {
			updates["category"] = rec.XhsCategoryName
		}
		if existing.IsPresale == nil && rec.IsPresale != nil {
			updates["is_presale"] = rec.IsPresale
		}
		return tx.Model(&db.SkuDimMapping{}).Where("id = ?", existing.ID).Updates(updates).Error
	})
}

func (r *GormRepository) UpsertInventorySnapshot(ctx context.Context, rec *ingest.InventorySnapshotRecord) error {
	if rec == nil || rec.SnapshotDate == "" || rec.ExtItemID == "" {
		return nil
	}
	now := rec.SyncedAt
	if now.IsZero() {
		now = time.Now()
	}
	ip := strings.TrimSpace(rec.IP)
	cat := strings.TrimSpace(rec.Category)
	unitCost := rec.UnitCostSnapshot

	// Enrich snapshot with operator-curated sku_dim_mappings dimensions and unit_cost when present.
	var mapping db.SkuDimMapping
	err := r.tx.WithContext(ctx).
		Where("channel = ? AND ext_item_id = ? AND ext_sku_code = ?", rec.Channel, rec.ExtItemID, rec.ExtSkuCode).
		First(&mapping).Error
	if errors.Is(err, gorm.ErrRecordNotFound) && rec.ExtSkuCode != "" {
		err = r.tx.WithContext(ctx).
			Where("channel = ? AND ext_item_id = ? AND ext_sku_code = ''", rec.Channel, rec.ExtItemID).
			First(&mapping).Error
	}
	if err == nil {
		if strings.TrimSpace(mapping.IP) != "" && mapping.IP != ingest.DefaultDimUnknown {
			ip = strings.TrimSpace(mapping.IP)
		}
		if strings.TrimSpace(mapping.Category) != "" && mapping.Category != ingest.DefaultDimUnknown {
			cat = strings.TrimSpace(mapping.Category)
		}
		if mapping.UnitCost != nil {
			cp := *mapping.UnitCost
			unitCost = &cp
		}
	}
	if ip == "" {
		ip = ingest.DefaultDimUnknown
	}
	if cat == "" {
		cat = ingest.DefaultDimUnknown
	}
	source := strings.TrimSpace(rec.Source)
	if source == "" {
		source = "xhs_product_30"
	}

	model := &db.FactInventoryDaily{
		SnapshotDate:     rec.SnapshotDate,
		Channel:          rec.Channel,
		SellerID:         rec.SellerID,
		ExtItemID:        rec.ExtItemID,
		ExtSkuCode:       rec.ExtSkuCode,
		ProductName:      rec.ProductName,
		IP:               ip,
		Category:         cat,
		StockQty:         rec.StockQty,
		Buyable:          rec.Buyable,
		UnitCostSnapshot: unitCost,
		Source:           source,
		SyncedAt:         now,
	}
	return db.UpsertFactInventoryDaily(r.tx.WithContext(ctx), model)
}

func (r *GormRepository) UpsertMonthlySettlement(ctx context.Context, rec *ingest.SettlementRecord) error {
	if rec == nil {
		return nil
	}
	model := &db.FactSettlementMonthly{
		Channel:              rec.Channel,
		SellerID:             rec.SellerID,
		Month:                rec.Month,
		BillStatus:           db.SettlementBillStatus(rec.BillStatus),
		Source:               rec.Source,
		DownloadURL:          rec.DownloadURL,
		DownloadURLExpiresAt: rec.DownloadURLExpiresAt,
		ServiceFeeActual:     rec.ServiceFeeActual,
		CommissionActual:     rec.CommissionActual,
		GoodsAmountActual:    rec.GoodsAmountActual,
		RefundAmountActual:   rec.RefundAmountActual,
		RowCount:             rec.RowCount,
		SyncedAt:             rec.SyncedAt,
		LastError:            rec.LastError,
		RawMetaJSON:          db.JSONRaw(rec.RawMetaJSON),
	}
	return db.UpsertFactSettlementMonthly(r.tx.WithContext(ctx), model)
}

func (r *GormRepository) UpsertOrderCps(ctx context.Context, rec *ingest.CpsDetailRecord) error {
	if rec == nil {
		return nil
	}
	model := &db.FactOrderCps{
		Channel:             rec.Channel,
		SellerID:            rec.SellerID,
		ExtOrderID:          rec.ExtOrderID,
		KolUserID:           rec.KolUserID,
		DetailKey:           rec.DetailKey,
		KolUserName:         rec.KolUserName,
		DealTotalAmount:     rec.DealTotalAmount,
		ReturnTotalAmount:   rec.ReturnTotalAmount,
		TaxTotalAmount:      rec.TaxTotalAmount,
		CarryingTotalAmount: rec.CarryingTotalAmount,
		SellerRate:          rec.SellerRate,
		KolUserRate:         rec.KolUserRate,
		KolCommissionAmount: rec.KolCommissionAmount,
		SettleStatus:        rec.SettleStatus,
		OrderTime:           rec.OrderTime,
		FinishTime:          rec.FinishTime,
		CanSettleTime:       rec.CanSettleTime,
		SettleTime:          rec.SettleTime,
		ReturnIDs:           db.JSONRaw(rec.ReturnIDs),
		RawJSON:             db.JSONRaw(rec.RawJSON),
	}
	return db.UpsertFactOrderCps(r.tx.WithContext(ctx), model)
}

// ListCpsCandidateOrderIDs returns recent paid order IDs that have not yet reached a terminal settled CPS state.
func (r *GormRepository) ListCpsCandidateOrderIDs(ctx context.Context, channel, sellerID string, lookbackDays, limit int) ([]string, error) {
	if limit <= 0 {
		limit = 200
	}
	since := time.Now().AddDate(0, 0, -lookbackDays)
	var ids []string
	err := r.tx.WithContext(ctx).
		Table("fact_orders AS o").
		Select("o.ext_order_id").
		Joins("LEFT JOIN fact_order_cps AS c ON c.channel = o.channel AND c.ext_order_id = o.ext_order_id AND c.settle_time IS NOT NULL").
		Where("o.channel = ? AND o.seller_id = ? AND o.is_paid = ? AND o.pay_time >= ?", channel, sellerID, true, since).
		Where("c.id IS NULL").
		Order("o.pay_time DESC").
		Limit(limit).
		Pluck("o.ext_order_id", &ids).Error
	return ids, err
}
