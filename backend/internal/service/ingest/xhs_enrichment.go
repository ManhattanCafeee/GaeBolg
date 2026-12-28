package ingest

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/client/xhs"
	"github.com/shopspring/decimal"
)

// CatalogSkuRecord carries XHS product catalog metadata for non-destructive enrichment into sku_dim_mappings.
type CatalogSkuRecord struct {
	Channel          string
	ExtItemID        string
	ExtSkuCode       string
	ErpCode          string
	Barcode          string
	ProductName      string
	Spec             string
	ImageURL         string
	IP               string
	BrandID          string
	BrandName        string
	XhsCategoryID    string
	XhsCategoryName  string
	DeliveryMode     string
	IsPresale        *bool
	IsGift           bool
	OriginalPrice    *decimal.Decimal
	UnionItemDetails json.RawMessage
	SyncedAt         time.Time
}

// SettlementRecord mirrors one monthly settlement bill entry persisted to fact_settlement_monthly.
type SettlementRecord struct {
	Channel              string
	SellerID             string
	Month                string
	BillStatus           string // pending | downloaded | parsed | empty | failed
	Source               string // xhs_api | manual
	DownloadURL          string
	DownloadURLExpiresAt *time.Time
	ServiceFeeActual     *decimal.Decimal
	CommissionActual     *decimal.Decimal
	GoodsAmountActual    *decimal.Decimal
	RefundAmountActual   *decimal.Decimal
	RowCount             int
	SyncedAt             *time.Time
	LastError            string
	RawMetaJSON          json.RawMessage
}

// CpsDetailRecord mirrors one KOL commission record persisted to fact_order_cps.
type CpsDetailRecord struct {
	Channel             string
	SellerID            string
	ExtOrderID          string
	KolUserID           string
	DetailKey           string
	KolUserName         string
	DealTotalAmount     decimal.Decimal
	ReturnTotalAmount   decimal.Decimal
	TaxTotalAmount      decimal.Decimal
	CarryingTotalAmount decimal.Decimal
	SellerRate          decimal.Decimal
	KolUserRate         decimal.Decimal
	KolCommissionAmount decimal.Decimal
	SettleStatus        int
	OrderTime           *time.Time
	FinishTime          *time.Time
	CanSettleTime       *time.Time
	SettleTime          *time.Time
	ReturnIDs           json.RawMessage
	RawJSON             json.RawMessage
}

// InventorySnapshotRecord carries one point-in-time SKU stock row persisted to fact_inventory_daily.
type InventorySnapshotRecord struct {
	SnapshotDate     string
	Channel          string
	SellerID         string
	ExtItemID        string
	ExtSkuCode       string
	ProductName      string
	IP               string
	Category         string
	StockQty         int
	Buyable          bool
	UnitCostSnapshot *decimal.Decimal
	Source           string
	SyncedAt         time.Time
}

// EnrichmentRepository abstracts DB operations for P1 XHS catalog, inventory snapshot, settlement, and CPS enrichment.
type EnrichmentRepository interface {
	// UpsertCatalogSkuMapping merges catalog metadata non-destructively (never overwriting operator-set IP, UnitCost, ModuleOverride, or non-default Category).
	UpsertCatalogSkuMapping(ctx context.Context, rec *CatalogSkuRecord) error
	UpsertInventorySnapshot(ctx context.Context, rec *InventorySnapshotRecord) error
	UpsertMonthlySettlement(ctx context.Context, rec *SettlementRecord) error
	UpsertOrderCps(ctx context.Context, rec *CpsDetailRecord) error
	ListCpsCandidateOrderIDs(ctx context.Context, channel, sellerID string, lookbackDays, limit int) ([]string, error)
	SaveCheckpoint(ctx context.Context, cp *CheckpointRecord) error
}

// XHSEnrichmentClient abstracts the XHS API methods used by P1 enrichment jobs.
type XHSEnrichmentClient interface {
	ListDetailItems(ctx context.Context, accessToken string, req xhs.ListDetailItemsReq) (*xhs.ListDetailItemsResp, json.RawMessage, error)
	GetCategories(ctx context.Context, accessToken, parentCategoryID string) (*xhs.GetCategoriesResp, json.RawMessage, error)
	GetMonthlySettlementURL(ctx context.Context, accessToken, month string) (*xhs.MonthlySettlementURLResp, json.RawMessage, error)
	DownloadAndParseSettlementBill(ctx context.Context, downloadURL string) (*xhs.ParsedSettlementBill, error)
	GetCpsUserSettleDetail(ctx context.Context, accessToken, orderID string) (*xhs.CpsUserSettleResp, json.RawMessage, error)
}

// ProductCatalogReport summarizes one XHS product catalog & daily inventory snapshot sync execution.
type ProductCatalogReport struct {
	SellerID         string
	SnapshotDate     string
	PagesFetched     int
	ItemsProcessed   int
	SkusEnriched     int
	SnapshotsWritten int
	CategoriesFound  int
}

// SyncXHSProductCatalog pulls product.getDetailSkuList (3.0) + category tree, non-destructively enriches sku_dim_mappings,
// and captures today's point-in-time SKU stock into fact_inventory_daily.
func SyncXHSProductCatalog(
	ctx context.Context,
	client XHSEnrichmentClient,
	accessToken, sellerID string,
	repo EnrichmentRepository,
	now time.Time,
) (*ProductCatalogReport, error) {
	return syncXHSProductCatalogAndInventory(ctx, client, accessToken, sellerID, repo, now, BizProductCatalog)
}

// SyncXHSInventorySnapshot captures an end-of-day point-in-time inventory snapshot from XHS Product 3.0 SKU stock.
func SyncXHSInventorySnapshot(
	ctx context.Context,
	client XHSEnrichmentClient,
	accessToken, sellerID string,
	repo EnrichmentRepository,
	now time.Time,
) (*ProductCatalogReport, error) {
	return syncXHSProductCatalogAndInventory(ctx, client, accessToken, sellerID, repo, now, BizInventorySnapshot)
}

func syncXHSProductCatalogAndInventory(
	ctx context.Context,
	client XHSEnrichmentClient,
	accessToken, sellerID string,
	repo EnrichmentRepository,
	now time.Time,
	checkpointBiz string,
) (*ProductCatalogReport, error) {
	if now.IsZero() {
		now = time.Now().In(shanghai)
	}
	snapDate := now.In(shanghai).Format("2006-01-02")
	rep := &ProductCatalogReport{SellerID: sellerID, SnapshotDate: snapDate}

	// Best-effort root category map (depth 1 + 2 where needed).
	catMap := make(map[string]string)
	if rootResp, _, err := client.GetCategories(ctx, accessToken, ""); err == nil && rootResp != nil {
		for _, c := range rootResp.EffectiveCategories() {
			id := strings.TrimSpace(string(c.ID))
			if id != "" && strings.TrimSpace(c.Name) != "" {
				catMap[id] = strings.TrimSpace(c.Name)
			}
		}
		rep.CategoriesFound = len(catMap)
	}

	const maxPages = 200
	const pageSize = 50
	for pageNo := 1; pageNo <= maxPages; pageNo++ {
		resp, _, err := client.ListDetailItems(ctx, accessToken, xhs.ListDetailItemsReq{
			PageNo:   pageNo,
			PageSize: pageSize,
		})
		if err != nil {
			_ = saveEnrichmentCheckpoint(ctx, repo, sellerID, checkpointBiz, now, StatusFailed, rep.SkusEnriched, err.Error())
			return rep, fmt.Errorf("list detail items page %d: %w", pageNo, err)
		}
		rep.PagesFetched++
		items := resp.EffectiveItems()
		if len(items) == 0 {
			break
		}
		for _, item := range items {
			rep.ItemsProcessed++
			itemID := item.EffectiveItemID()
			if itemID == "" {
				continue
			}
			catID := strings.TrimSpace(string(item.CategoryID))
			catName := catMap[catID]
			if catName == "" {
				catName = item.ExtractAttribute("玩具类型", "玩偶种类", "商品类型", "品类")
			}
			ipName := item.ExtractAttribute("IP名", "IP", "IP名称", "卡通角色")
			itemDeliv := strings.TrimSpace(string(item.DeliveryMode))
			skus := item.EffectiveSkus()
			if len(skus) == 0 {
				var isPre *bool
				if IsPresaleDeliveryMode(itemDeliv) {
					v := true
					isPre = &v
				}
				rec := &CatalogSkuRecord{
					Channel:          ChannelXHS,
					ExtItemID:        itemID,
					ExtSkuCode:       "",
					ProductName:      strings.TrimSpace(item.Name),
					ImageURL:         item.EffectiveImageURL(),
					IP:               ipName,
					BrandID:          strings.TrimSpace(string(item.BrandID)),
					BrandName:        strings.TrimSpace(item.BrandName),
					XhsCategoryID:    catID,
					XhsCategoryName:  catName,
					DeliveryMode:     itemDeliv,
					IsPresale:        isPre,
					UnionItemDetails: item.UnionItemDetails,
					SyncedAt:         now,
				}
				if err := repo.UpsertCatalogSkuMapping(ctx, rec); err != nil {
					return rep, err
				}
				rep.SkusEnriched++
				continue
			}

			for _, sku := range skus {
				skuDeliv := strings.TrimSpace(string(sku.DeliveryMode))
				if skuDeliv == "" {
					skuDeliv = itemDeliv
				}
				var isPre *bool
				if IsPresaleDeliveryMode(skuDeliv) {
					v := true
					isPre = &v
				}
				img := sku.EffectiveSpecImage()
				if img == "" {
					img = item.EffectiveImageURL()
				}
				name := strings.TrimSpace(sku.Name)
				if name == "" {
					name = strings.TrimSpace(item.Name)
				}
				var origPrice *decimal.Decimal
				if p := parseFlexibleYuanOrCent(sku.OriginalPrice); p != nil {
					origPrice = p
				}
				unionRaw := sku.UnionItemDetails
				if len(unionRaw) == 0 {
					unionRaw = item.UnionItemDetails
				}
				rec := &CatalogSkuRecord{
					Channel:          ChannelXHS,
					ExtItemID:        itemID,
					ExtSkuCode:       sku.EffectiveSkuCode(),
					ErpCode:          sku.EffectiveErpCode(),
					Barcode:          strings.TrimSpace(sku.Barcode),
					ProductName:      name,
					Spec:             sku.SpecSummary(),
					ImageURL:         img,
					IP:               ipName,
					BrandID:          strings.TrimSpace(string(item.BrandID)),
					BrandName:        strings.TrimSpace(item.BrandName),
					XhsCategoryID:    catID,
					XhsCategoryName:  catName,
					DeliveryMode:     skuDeliv,
					IsPresale:        isPre,
					IsGift:           bool(sku.IsGift),
					OriginalPrice:    origPrice,
					UnionItemDetails: unionRaw,
					SyncedAt:         now,
				}
				if err := repo.UpsertCatalogSkuMapping(ctx, rec); err != nil {
					return rep, err
				}
				rep.SkusEnriched++

				stockQty := int(sku.Stock)
				if stockQty < 0 {
					stockQty = 0
				}
				invRec := &InventorySnapshotRecord{
					SnapshotDate: snapDate,
					Channel:      ChannelXHS,
					SellerID:     sellerID,
					ExtItemID:    itemID,
					ExtSkuCode:   rec.ExtSkuCode,
					ProductName:  name,
					IP:           ipName,
					Category:     catName,
					StockQty:     stockQty,
					Buyable:      bool(sku.Buyable),
					Source:       "xhs_product_30",
					SyncedAt:     now,
				}
				if err := repo.UpsertInventorySnapshot(ctx, invRec); err != nil {
					return rep, err
				}
				rep.SnapshotsWritten++
			}
		}
		rawCount := resp.RawCount()
		if rawCount == 0 {
			break
		}
		if resp.Total > 0 {
			if pageNo*pageSize >= resp.Total {
				break
			}
		} else if rawCount < pageSize {
			break
		}
	}

	_ = saveEnrichmentCheckpoint(ctx, repo, sellerID, checkpointBiz, now, StatusOK, rep.SkusEnriched, "")
	return rep, nil
}

// SyncXHSSettlementMonth fetches and parses one YYYY-MM XHS monthly reconciliation bill.
func SyncXHSSettlementMonth(
	ctx context.Context,
	client XHSEnrichmentClient,
	accessToken, sellerID, month string,
	repo EnrichmentRepository,
	now time.Time,
) (*SettlementRecord, error) {
	if now.IsZero() {
		now = time.Now().In(shanghai)
	}
	urlResp, rawMeta, err := client.GetMonthlySettlementURL(ctx, accessToken, month)
	if err != nil {
		failed := &SettlementRecord{
			Channel:     ChannelXHS,
			SellerID:    sellerID,
			Month:       month,
			BillStatus:  "failed",
			Source:      "xhs_api",
			SyncedAt:    &now,
			LastError:   err.Error(),
			RawMetaJSON: rawMeta,
		}
		_ = repo.UpsertMonthlySettlement(ctx, failed)
		_ = saveEnrichmentCheckpoint(ctx, repo, sellerID, BizSettlementMonthly, now, StatusFailed, 0, err.Error())
		return failed, err
	}

	dlURL := urlResp.EffectiveURL()
	exp := now.Add(2 * time.Hour)
	if urlResp.ExpireTime > 0 {
		if t := NormalizeUnixTime(urlResp.ExpireTime, shanghai); t != nil {
			exp = *t
		}
	}
	if dlURL == "" {
		rec := &SettlementRecord{
			Channel:     ChannelXHS,
			SellerID:    sellerID,
			Month:       month,
			BillStatus:  "empty",
			Source:      "xhs_api",
			SyncedAt:    &now,
			RawMetaJSON: rawMeta,
		}
		if uerr := repo.UpsertMonthlySettlement(ctx, rec); uerr != nil {
			return rec, uerr
		}
		_ = saveEnrichmentCheckpoint(ctx, repo, sellerID, BizSettlementMonthly, now, StatusOK, 0, "")
		return rec, nil
	}

	parsed, perr := client.DownloadAndParseSettlementBill(ctx, dlURL)
	if perr != nil {
		failed := &SettlementRecord{
			Channel:              ChannelXHS,
			SellerID:             sellerID,
			Month:                month,
			BillStatus:           "failed",
			Source:               "xhs_api",
			DownloadURL:          dlURL,
			DownloadURLExpiresAt: &exp,
			SyncedAt:             &now,
			LastError:            perr.Error(),
			RawMetaJSON:          rawMeta,
		}
		_ = repo.UpsertMonthlySettlement(ctx, failed)
		_ = saveEnrichmentCheckpoint(ctx, repo, sellerID, BizSettlementMonthly, now, StatusFailed, 0, perr.Error())
		return failed, perr
	}

	metaBundle, _ := json.Marshal(map[string]any{
		"upstream":            json.RawMessage(rawMeta),
		"format":              parsed.Format,
		"headers":             parsed.Headers,
		"row_count":           parsed.RowCount,
		"has_service_fee_col": parsed.HasServiceFeeCol,
	})

	status := "parsed"
	var feePtr *decimal.Decimal
	if parsed.RowCount == 0 {
		status = "empty"
	} else if parsed.HasServiceFeeCol {
		v := parsed.ServiceFeeActual
		feePtr = &v
	} else {
		status = "downloaded"
	}
	comm := parsed.CommissionActual
	goods := parsed.GoodsAmount
	ref := parsed.RefundAmount

	rec := &SettlementRecord{
		Channel:              ChannelXHS,
		SellerID:             sellerID,
		Month:                month,
		BillStatus:           status,
		Source:               "xhs_api",
		DownloadURL:          dlURL,
		DownloadURLExpiresAt: &exp,
		ServiceFeeActual:     feePtr,
		CommissionActual:     &comm,
		GoodsAmountActual:    &goods,
		RefundAmountActual:   &ref,
		RowCount:             parsed.RowCount,
		SyncedAt:             &now,
		RawMetaJSON:          metaBundle,
	}
	if err := repo.UpsertMonthlySettlement(ctx, rec); err != nil {
		return rec, err
	}
	_ = saveEnrichmentCheckpoint(ctx, repo, sellerID, BizSettlementMonthly, now, StatusOK, parsed.RowCount, "")
	return rec, nil
}

// CpsSyncReport summarizes one XHS CPS commission sync run.
type CpsSyncReport struct {
	SellerID        string
	OrdersChecked   int
	RecordsUpserted int
	Errors          []string
}

// SyncXHSCpsOrders fetches cpsUserSettleDetails for candidate paid XHS orders.
func SyncXHSCpsOrders(
	ctx context.Context,
	client XHSEnrichmentClient,
	accessToken, sellerID string,
	lookbackDays, limit int,
	repo EnrichmentRepository,
	now time.Time,
) (*CpsSyncReport, error) {
	if now.IsZero() {
		now = time.Now().In(shanghai)
	}
	if lookbackDays <= 0 {
		lookbackDays = 30
	}
	if limit <= 0 {
		limit = 200
	}
	rep := &CpsSyncReport{SellerID: sellerID}
	orderIDs, err := repo.ListCpsCandidateOrderIDs(ctx, ChannelXHS, sellerID, lookbackDays, limit)
	if err != nil {
		return rep, err
	}
	for _, oid := range orderIDs {
		rep.OrdersChecked++
		resp, raw, cerr := client.GetCpsUserSettleDetail(ctx, accessToken, oid)
		if cerr != nil {
			rep.Errors = append(rep.Errors, fmt.Sprintf("order %s: %v", oid, cerr))
			continue
		}
		if resp == nil || len(resp.CpsUserSettleDetails) == 0 {
			continue
		}
		for idx, d := range resp.CpsUserSettleDetails {
			detailKey := strings.TrimSpace(d.SkuID)
			if detailKey == "" {
				detailKey = strings.TrimSpace(d.ItemID)
			}
			if detailKey == "" && len(resp.CpsUserSettleDetails) > 1 {
				detailKey = fmt.Sprintf("idx_%d", idx)
			}
			var retIDs json.RawMessage
			if len(d.ReturnIDs) > 0 {
				retIDs, _ = json.Marshal(d.ReturnIDs)
			}
			rec := &CpsDetailRecord{
				Channel:             ChannelXHS,
				SellerID:            sellerID,
				ExtOrderID:          oid,
				KolUserID:           strings.TrimSpace(string(d.KolUserID)),
				DetailKey:           detailKey,
				KolUserName:         strings.TrimSpace(d.KolUserName),
				DealTotalAmount:     parseCpsAmount(d.DealTotalAmount),
				ReturnTotalAmount:   parseCpsAmount(d.ReturnTotalAmount),
				TaxTotalAmount:      parseCpsAmount(d.TaxTotalAmount),
				CarryingTotalAmount: parseCpsAmount(d.CarryingTotalAmount),
				SellerRate:          parseCpsRate(d.SellerRate),
				KolUserRate:         parseCpsRate(d.KolUserRate),
				KolCommissionAmount: parseCpsAmount(d.KolUserCommissionAmount),
				SettleStatus:        int(d.SettleStatus),
				OrderTime:           NormalizeUnixTime(d.OrderTime, shanghai),
				FinishTime:          NormalizeUnixTime(d.FinishTime, shanghai),
				CanSettleTime:       NormalizeUnixTime(d.CanSettleTime, shanghai),
				SettleTime:          NormalizeUnixTime(d.SettleTime, shanghai),
				ReturnIDs:           retIDs,
				RawJSON:             raw,
			}
			if uerr := repo.UpsertOrderCps(ctx, rec); uerr != nil {
				rep.Errors = append(rep.Errors, fmt.Sprintf("upsert cps %s: %v", oid, uerr))
				continue
			}
			rep.RecordsUpserted++
		}
	}
	status := StatusOK
	errMsg := ""
	if len(rep.Errors) > 0 {
		status = StatusFailed
		errMsg = strings.Join(rep.Errors[:minInt(len(rep.Errors), 5)], "; ")
	}
	_ = saveEnrichmentCheckpoint(ctx, repo, sellerID, BizOrderCPS, now, status, rep.RecordsUpserted, errMsg)
	return rep, nil
}

func saveEnrichmentCheckpoint(ctx context.Context, repo EnrichmentRepository, sellerID, bizType string, now time.Time, status string, count int, errMsg string) error {
	return repo.SaveCheckpoint(ctx, &CheckpointRecord{
		Channel:    ChannelXHS,
		SellerID:   sellerID,
		BizType:    bizType,
		CursorTime: &now,
		LastRunAt:  &now,
		LastStatus: status,
		LastCount:  count,
		LastError:  errMsg,
	})
}

func parseFlexibleYuanOrCent(num json.Number) *decimal.Decimal {
	s := strings.TrimSpace(num.String())
	if s == "" || s == "null" {
		return nil
	}
	d, err := decimal.NewFromString(s)
	if err != nil || d.IsNegative() {
		return nil
	}
	// XHS product prices in Ark v3 are integer cents when no decimal point is present and >= 100.
	if !strings.Contains(s, ".") && d.GreaterThanOrEqual(dec100) {
		v := d.Div(dec100).Round(2)
		return &v
	}
	v := d.Round(2)
	return &v
}

func parseCpsAmount(num json.Number) decimal.Decimal {
	s := strings.TrimSpace(num.String())
	if s == "" || s == "null" {
		return decimal.Zero
	}
	d, err := decimal.NewFromString(s)
	if err != nil {
		return decimal.Zero
	}
	if !strings.Contains(s, ".") {
		return d.Div(dec100).Round(2)
	}
	return d.Round(2)
}

func parseCpsRate(num json.Number) decimal.Decimal {
	s := strings.TrimSpace(num.String())
	if s == "" || s == "null" {
		return decimal.Zero
	}
	d, err := decimal.NewFromString(s)
	if err != nil {
		return decimal.Zero
	}
	if d.GreaterThan(decimal.NewFromInt(1)) {
		return d.Div(dec100).Round(4)
	}
	return d.Round(4)
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
