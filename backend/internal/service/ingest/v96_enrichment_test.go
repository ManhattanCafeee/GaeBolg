package ingest

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/client/private_site"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/client/xhs"
	"github.com/shopspring/decimal"
)

func TestNormalizeXHSOrderMixedPresaleAndReplay(t *testing.T) {
	rawOrder := json.RawMessage(`{
		"orderId": "MIX-1",
		"originalOrderId": "ORIG-1",
		"orderType": 1,
		"orderStatus": 4,
		"createdTime": 1764550800000,
		"paidTime": 1764551400000,
		"updateTime": 1764552000000,
		"totalPayAmount": 30000,
		"totalShippingFree": 0,
		"totalDepositAmount": 0,
		"totalMerchantDiscount": 1000,
		"totalRedDiscount": 500,
		"merchantActualReceiveAmount": 30500,
		"receiverProvinceName": "广东省",
		"skuList": [
			{"skuId":"S-SPOT","itemId":"I-SPOT","itemName":"现货手办","deliveryMode":"spot","skuQuantity":1,"totalPaidAmount":10000},
			{"skuId":"S-PRE","itemId":"I-PRE","itemName":"预售手办","deliveryMode":"presale","skuQuantity":1,"totalPaidAmount":20000}
		]
	}`)
	var det xhs.GetOrderDetailResp
	if err := json.Unmarshal(rawOrder, &det); err != nil {
		t.Fatal(err)
	}
	res := NormalizeXHSOrder("seller-1", &det, rawOrder, NormalizerConfig{RefundAmountUnit: xhs.AmountUnitYuan})
	if !res.Order.IsMixedOrder || res.Order.Module != ModuleXHSMixed {
		t.Fatalf("expected mixed order %q, got isMixed=%v module=%q", ModuleXHSMixed, res.Order.IsMixedOrder, res.Order.Module)
	}
	if res.Order.OriginalOrderID != "ORIG-1" || res.Order.ReceiverProvince != "广东省" || res.Order.MerchantActualReceive.StringFixed(2) != "305.00" {
		t.Fatalf("unexpected Phase A fields on normalized order: %+v", res.Order)
	}
	if len(res.Order.Items) != 2 || res.Order.Items[0].IsPresale || !res.Order.Items[1].IsPresale {
		t.Fatalf("expected [spot, presale] lines, got %+v", res.Order.Items)
	}
}

type fakeReplayRepo struct {
	*memRepo
	skuDims    map[SkuLookupKey]SkuDim
	rawOrders  []RawOrderRecord
	rawRefunds []RawRefundRecord
}

func (r *fakeReplayRepo) LookupSkuMappings(_ context.Context, _ string, keys []SkuLookupKey) (map[SkuLookupKey]SkuDim, error) {
	out := make(map[SkuLookupKey]SkuDim, len(keys))
	for _, k := range keys {
		if dim, ok := r.skuDims[k]; ok {
			out[k] = dim
		}
	}
	return out, nil
}

func (r *fakeReplayRepo) ListRawOrdersBatch(_ context.Context, channel string, from, to *time.Time, timeBasis string, afterID uint, limit int) ([]RawOrderRecord, error) {
	var out []RawOrderRecord
	for _, rec := range r.rawOrders {
		if rec.Channel != channel || rec.ID <= afterID {
			continue
		}
		pivot := rec.OrderTime
		if timeBasis != "order_time" && rec.PayTime != nil {
			pivot = *rec.PayTime
		}
		if from != nil && pivot.Before(*from) {
			continue
		}
		if to != nil && pivot.After(*to) {
			continue
		}
		out = append(out, rec)
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (r *fakeReplayRepo) ListRawRefundsBatch(_ context.Context, channel string, _, _ *time.Time, afterID uint, limit int) ([]RawRefundRecord, error) {
	var out []RawRefundRecord
	for _, rec := range r.rawRefunds {
		if rec.Channel == channel && rec.ID > afterID {
			out = append(out, rec)
			if len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}

func TestReplayEngineOfflineReplaysOrdersAndRefunds(t *testing.T) {
	base := newMemRepo()
	isPreTrue := true
	dims := map[SkuLookupKey]SkuDim{
		{ExtItemID: "I-1", ExtSkuCode: "S-1"}: {
			IP:        "海贼王",
			Category:  "手办",
			IsPresale: &isPreTrue,
		},
	}
	payTs := time.Date(2026, 12, 1, 10, 0, 0, 0, shanghai)
	rawOrder := json.RawMessage(`{
		"orderId":"O-REPLAY-1","orderType":1,"orderStatus":4,
		"createdTime":1796090400000,"paidTime":1796090400000,"updateTime":1796090400000,
		"totalPayAmount":15000,"totalShippingFree":0,
		"skuList":[{"skuId":"S-1","itemId":"I-1","itemName":"手办","skuQuantity":1,"totalPaidAmount":15000}]
	}`)
	rawRefund := json.RawMessage(`{
		"returnsId":"R-REPLAY-1","orderId":"O-REPLAY-1","returnType":4,"status":4,"refundStatus":2,"refunded":true,
		"createdAt":1796176800000,"refundTime":1796176800000,"updatedAt":1796176800000,
		"refundFee":150.00,"returnExpressRefundable":true,"reason":"不想要了",
		"skus":[{"itemId":"I-1","skucode":"S-1","itemName":"手办","appliedCount":1,"refundedCount":1,"returnPrice":150.00}]
	}`)
	repo := &fakeReplayRepo{
		memRepo: base,
		skuDims: dims,
		rawOrders: []RawOrderRecord{
			{ID: 1, Channel: ChannelXHS, SellerID: "sel-1", ExtOrderID: "O-REPLAY-1", OrderTime: payTs, PayTime: &payTs, RawJSON: rawOrder},
		},
		rawRefunds: []RawRefundRecord{
			{ID: 1, Channel: ChannelXHS, SellerID: "sel-1", ExtRefundID: "R-REPLAY-1", ExtUpdatedAt: payTs.Add(24 * time.Hour), RawJSON: rawRefund},
		},
	}

	eng := NewReplayEngine(repo, ReplayConfig{XHSRefundAmountUnit: xhs.AmountUnitYuan})
	rep, err := eng.ReplayChannel(context.Background(), ChannelXHS, nil, nil)
	if err != nil {
		t.Fatalf("ReplayChannel error: %v", err)
	}
	if rep.OrdersReplayed != 1 || rep.RefundsReplayed != 1 || len(rep.AffectedDates) < 2 {
		t.Fatalf("unexpected replay report: %+v", rep)
	}
	ord := base.orders[ChannelXHS+":O-REPLAY-1"]
	if ord == nil || len(ord.Items) != 1 || !ord.Items[0].IsPresale || ord.Items[0].IP != "海贼王" {
		t.Fatalf("expected replayed order with SKU IsPresale & IP, got %+v", ord)
	}
	ref := base.refunds[ChannelXHS+":R-REPLAY-1"]
	if ref == nil || !ref.ReturnExpressRefundable {
		t.Fatalf("expected replayed refund with ReturnExpressRefundable=true, got %+v", ref)
	}
}

type fakeEnrichClient struct {
	itemsResp *xhs.ListDetailItemsResp
	catsResp  *xhs.GetCategoriesResp
	billURL   *xhs.MonthlySettlementURLResp
	billData  *xhs.ParsedSettlementBill
	cpsResp   *xhs.CpsUserSettleResp
}

func (f *fakeEnrichClient) ListDetailItems(_ context.Context, _ string, req xhs.ListDetailItemsReq) (*xhs.ListDetailItemsResp, json.RawMessage, error) {
	if req.PageNo > 1 {
		return &xhs.ListDetailItemsResp{}, nil, nil
	}
	return f.itemsResp, json.RawMessage(`{}`), nil
}
func (f *fakeEnrichClient) GetCategories(_ context.Context, _, _ string) (*xhs.GetCategoriesResp, json.RawMessage, error) {
	return f.catsResp, json.RawMessage(`{}`), nil
}
func (f *fakeEnrichClient) GetMonthlySettlementURL(_ context.Context, _, _ string) (*xhs.MonthlySettlementURLResp, json.RawMessage, error) {
	return f.billURL, json.RawMessage(`{"downloadUrl":"https://bill.example.com/1.csv"}`), nil
}
func (f *fakeEnrichClient) DownloadAndParseSettlementBill(_ context.Context, _ string) (*xhs.ParsedSettlementBill, error) {
	return f.billData, nil
}
func (f *fakeEnrichClient) GetCpsUserSettleDetail(_ context.Context, _, _ string) (*xhs.CpsUserSettleResp, json.RawMessage, error) {
	return f.cpsResp, json.RawMessage(`{}`), nil
}

type fakeEnrichRepo struct {
	catalogs    []*CatalogSkuRecord
	inventories []*InventorySnapshotRecord
	settlements []*SettlementRecord
	cps         []*CpsDetailRecord
	candidates  []string
	checkpoints []*CheckpointRecord
}

func (r *fakeEnrichRepo) UpsertCatalogSkuMapping(_ context.Context, rec *CatalogSkuRecord) error {
	r.catalogs = append(r.catalogs, rec)
	return nil
}
func (r *fakeEnrichRepo) UpsertInventorySnapshot(_ context.Context, rec *InventorySnapshotRecord) error {
	r.inventories = append(r.inventories, rec)
	return nil
}
func (r *fakeEnrichRepo) UpsertMonthlySettlement(_ context.Context, rec *SettlementRecord) error {
	r.settlements = append(r.settlements, rec)
	return nil
}
func (r *fakeEnrichRepo) UpsertOrderCps(_ context.Context, rec *CpsDetailRecord) error {
	r.cps = append(r.cps, rec)
	return nil
}
func (r *fakeEnrichRepo) ListCpsCandidateOrderIDs(_ context.Context, _, _ string, _, _ int) ([]string, error) {
	return r.candidates, nil
}
func (r *fakeEnrichRepo) SaveCheckpoint(_ context.Context, cp *CheckpointRecord) error {
	r.checkpoints = append(r.checkpoints, cp)
	return nil
}

func TestPhaseCEnrichmentJobs(t *testing.T) {
	client := &fakeEnrichClient{
		catsResp: &xhs.GetCategoriesResp{CategoryV3s: []xhs.CategoryInfo{{ID: "C10", Name: "盲盒"}}},
		itemsResp: &xhs.ListDetailItemsResp{
			Total: 1,
			Items: []xhs.ProductItemDetail{{
				ItemID:       "IT-99",
				Name:         "盲盒套装",
				CategoryID:   "C10",
				DeliveryMode: "presale",
				SkuList: []xhs.ProductSKUDetail{{
					SkuCode:       "SC-99",
					ErpCode:       "ERP-99",
					OriginalPrice: json.Number("12900"),
					Stock:         42,
					IsGift:        false,
				}},
			}},
		},
		billURL: &xhs.MonthlySettlementURLResp{DownloadURL: "https://bill.example.com/1.csv"},
		billData: &xhs.ParsedSettlementBill{
			Format:           "csv",
			Headers:          []string{"订单号", "平台服务费"},
			RowCount:         10,
			ServiceFeeActual: decimal.RequireFromString("123.45"),
			HasServiceFeeCol: true,
		},
		cpsResp: &xhs.CpsUserSettleResp{
			CpsUserSettleDetails: []xhs.CpsUserSettleDetail{{
				OrderID:                 "ORD-1",
				KolUserID:               "KOL-9",
				KolUserName:             "测试达人",
				DealTotalAmount:         json.Number("20000"),
				KolUserRate:             json.Number("10"),
				KolUserCommissionAmount: json.Number("2000"),
				SettleStatus:            2,
			}},
		},
	}
	repo := &fakeEnrichRepo{candidates: []string{"ORD-1"}}
	now := time.Date(2026, 12, 20, 3, 10, 0, 0, shanghai)

	catRep, err := SyncXHSProductCatalog(context.Background(), client, "tok", "sel-1", repo, now)
	if err != nil || catRep.SkusEnriched != 1 || len(repo.catalogs) != 1 || repo.catalogs[0].XhsCategoryName != "盲盒" || repo.catalogs[0].IsPresale == nil || !*repo.catalogs[0].IsPresale {
		t.Fatalf("unexpected catalog sync result: err=%v rep=%+v catalogs=%+v", err, catRep, repo.catalogs)
	}
	if len(repo.inventories) != 1 || repo.inventories[0].SnapshotDate != "2026-12-20" || repo.inventories[0].StockQty != 42 {
		t.Fatalf("expected catalog sync to record inventory snapshot stock=42 on 2026-12-20, got %+v", repo.inventories)
	}

	invRep, err := SyncXHSInventorySnapshot(context.Background(), client, "tok", "sel-1", repo, now)
	if err != nil || invRep.SnapshotsWritten != 1 || invRep.SnapshotDate != "2026-12-20" {
		t.Fatalf("unexpected inventory snapshot sync result: err=%v rep=%+v", err, invRep)
	}

	settleRec, err := SyncXHSSettlementMonth(context.Background(), client, "tok", "sel-1", "2026-11", repo, now)
	if err != nil || settleRec.BillStatus != "parsed" || settleRec.ServiceFeeActual == nil || settleRec.ServiceFeeActual.StringFixed(2) != "123.45" {
		t.Fatalf("unexpected settlement sync result: err=%v rec=%+v", err, settleRec)
	}

	cpsRep, err := SyncXHSCpsOrders(context.Background(), client, "tok", "sel-1", 30, 50, repo, now)
	if err != nil || cpsRep.RecordsUpserted != 1 || len(repo.cps) != 1 || repo.cps[0].KolCommissionAmount.StringFixed(2) != "20.00" || repo.cps[0].KolUserRate.StringFixed(4) != "0.1000" {
		t.Fatalf("unexpected cps sync result: err=%v rep=%+v cps=%+v", err, cpsRep, repo.cps)
	}
}

func TestV96NormalizerReviewRegressions(t *testing.T) {
	payMs := time.Date(2026, 12, 5, 10, 0, 0, 0, shanghai).UnixMilli()

	// #4: XHS header presale signals must NOT override explicit spot deliveryMode lines.
	xhsMixed := &xhs.GetOrderDetailResp{
		OrderID:                  "O-XHS-MIX-2",
		OrderType:                xhs.PackageTypeNormal,
		CreatedTime:              payMs,
		PaidTime:                 payMs,
		UpdateTime:               payMs,
		PresaleDeliveryStartTime: payMs + 86400000,
		TotalPayAmount:           20000,
		TotalDepositAmount:       5000,
		SkuList: []xhs.OrderSkuGroup{
			{ItemID: "I-SPOT", SkuID: "S-SPOT", ItemName: "现货", Quantity: 1, TotalPaidAmount: 10000, DeliveryMode: "spot"},
			{ItemID: "I-PRE", SkuID: "S-PRE", ItemName: "预售", Quantity: 1, TotalPaidAmount: 10000, TotalDepositAmount: 5000, DeliveryMode: "presale"},
		},
	}
	normXHS := NormalizeXHSOrder("sel-1", xhsMixed, nil, NormalizerConfig{})
	if !normXHS.Order.IsMixedOrder || normXHS.Order.Module != ModuleXHSMixed {
		t.Fatalf("expected mixed XHS order when explicit spot line coexists with header deposit, got mixed=%v module=%q", normXHS.Order.IsMixedOrder, normXHS.Order.Module)
	}
	if normXHS.Order.Items[0].IsPresale || !normXHS.Order.Items[1].IsPresale {
		t.Fatalf("expected [spot, presale], got %+v", normXHS.Order.Items)
	}

	// #13: EnrichOrderWithMappings reconciles module label when SKU overrides flip presale<->spot.
	isPreFalse := false
	isPreTrue := true
	EnrichOrderWithMappings(&normXHS.Order, map[SkuLookupKey]SkuDim{
		{ExtItemID: "I-PRE", ExtSkuCode: "S-PRE"}: {IsPresale: &isPreFalse},
	})
	if normXHS.Order.IsMixedOrder || normXHS.Order.Module != ModuleXHSSpot {
		t.Fatalf("expected mixed->spot override to reconcile module to %q, got mixed=%v module=%q", ModuleXHSSpot, normXHS.Order.IsMixedOrder, normXHS.Order.Module)
	}
	EnrichOrderWithMappings(&normXHS.Order, map[SkuLookupKey]SkuDim{
		{ExtItemID: "I-SPOT", ExtSkuCode: "S-SPOT"}: {IsPresale: &isPreTrue},
		{ExtItemID: "I-PRE", ExtSkuCode: "S-PRE"}:   {IsPresale: &isPreTrue},
	})
	if normXHS.Order.Module != ModuleXHSPresale {
		t.Fatalf("expected spot->presale override to reconcile module to %q, got %q", ModuleXHSPresale, normXHS.Order.Module)
	}

	// #5 & #12: Documented draw modules 小程序官方抽赏 / 小程序自制抽赏 are recognized and infer official draw_kind.
	if !IsDrawModule(DrawModuleMiniOfficial) || !IsDrawModule(DrawModuleMiniSelfMade) {
		t.Fatalf("expected %q and %q in IsDrawModule", DrawModuleMiniOfficial, DrawModuleMiniSelfMade)
	}
	var psDraw private_site.Order
	if err := json.Unmarshal([]byte(`{
		"order_id":"PS-OFF-1","module":"小程序官方抽赏","order_time":"2026-12-05T10:00:00+08:00",
		"pay_time":"2026-12-05T10:00:00+08:00","goods_amount":"59.00","total_pay_amount":"59.00","is_paid":true,
		"items":[{"item_id":"D1","sku_code":"DS1","product_name":"官方赏","quantity":1,"paid_amount":"59.00"}]
	}`), &psDraw); err != nil {
		t.Fatal(err)
	}
	normDraw := NormalizePrivateSiteOrder("default", &psDraw, nil, private_site.AmountUnitYuan)
	if normDraw.DrawKind != DrawKindOfficial {
		t.Fatalf("expected inferred DrawKind=%q for %q, got %q", DrawKindOfficial, DrawModuleMiniOfficial, normDraw.DrawKind)
	}

	// #11: Private-site mixed module defaults omitted item is_presale to false (spot), allowing mixed orders.
	var psMixed private_site.Order
	if err := json.Unmarshal([]byte(`{
		"order_id":"PS-MIX-1","module":"小程序预售/现货","order_time":"2026-12-05T10:00:00+08:00",
		"pay_time":"2026-12-05T10:00:00+08:00","goods_amount":"200.00","total_pay_amount":"200.00","is_paid":true,
		"items":[
			{"item_id":"S1","sku_code":"SS1","product_name":"现货","quantity":1,"paid_amount":"100.00"},
			{"item_id":"P1","sku_code":"PS1","product_name":"预售","quantity":1,"paid_amount":"100.00","is_presale":true}
		]
	}`), &psMixed); err != nil {
		t.Fatal(err)
	}
	normPSMixed := NormalizePrivateSiteOrder("default", &psMixed, nil, private_site.AmountUnitYuan)
	if !normPSMixed.IsMixedOrder || normPSMixed.Items[0].IsPresale || !normPSMixed.Items[1].IsPresale {
		t.Fatalf("expected private-site mixed module to leave omitted flag as spot, got mixed=%v items=%+v", normPSMixed.IsMixedOrder, normPSMixed.Items)
	}
}

func TestLiveXHSPayloadCalibration(t *testing.T) {
	// 1. Live XHS orderType=4 with presaleDeliveryStartTime and numeric deliveryMode=0 maps to ModuleXHSPresale + IsPresale=true.
	rawOrder := []byte(`{
		"orderId":"P811636841158035931",
		"orderType":4,
		"orderStatus":4,
		"createdTime":1796084841000,
		"paidTime":1796084842000,
		"presaleDeliveryStartTime":1811636842000,
		"presaleDeliveryEndTime":1811636842000,
		"totalPayAmount":6600,
		"totalShippingFree":0,
		"skuList":[{
			"itemId":"6a55b5076cbefa0001c72b4a",
			"skuId":"6a55b5076cbefa0001c72b51",
			"itemName":"【预售】角落生物手玉",
			"deliveryMode":0,
			"skuQuantity":1,
			"skuDetailList":[{
				"skuId":"6a55b5076cbefa0001c72b51",
				"scSkuCode":"XHS-4H0KPFKZL1XC",
				"barcode":"XHS-4H0KPFKZL1XC",
				"skuName":"【预售】角落生物手玉 绿鹅",
				"quantity":1,
				"pricePerSku":7400,
				"paidAmountPerSku":6600,
				"rawPricePerSku":7900
			}]
		}]
	}`)
	var od xhs.GetOrderDetailResp
	if err := json.Unmarshal(rawOrder, &od); err != nil {
		t.Fatalf("unmarshal live order: %v", err)
	}
	normOrd := NormalizeXHSOrder("seller-1", &od, rawOrder, NormalizerConfig{})
	if normOrd.Order.Module != ModuleXHSPresale {
		t.Fatalf("expected orderType=4 module=%q, got %q", ModuleXHSPresale, normOrd.Order.Module)
	}
	if len(normOrd.Order.Items) != 1 || !normOrd.Order.Items[0].IsPresale {
		t.Fatalf("expected presale line item, got %+v", normOrd.Order.Items)
	}

	// 2. Live XHS afterSale.getAfterSaleDetail returns skuId/skuName/scSkucode (no itemId/skucode);
	// BackfillRefundItemsFromOrder resolves ExtItemID from parent order items.
	rawRefund := []byte(`{
		"returnsId":"R8418770159620773",
		"orderId":"P811636841158035931",
		"returnType":5,
		"status":4,
		"refundStatus":2,
		"reasonId":700005,
		"reason":"发货时间太长",
		"createdAt":1796085742000,
		"refundTime":1796085750000,
		"refundFee":66,
		"skus":[{
			"skuId":"6a55b5076cbefa0001c72b51",
			"scSkucode":"XHS-4H0KPFKZL1XC",
			"barcode":"XHS-4H0KPFKZL1XC",
			"skuName":"【预售】角落生物手玉 绿鹅",
			"price":66,
			"returnPrice":66,
			"boughtCount":1,
			"appliedCount":1,
			"returnedCount":1,
			"refundedCount":1,
			"exchangeSkuId":"ex-sku-1",
			"exchangeSkuName":"换货商品",
			"exchangeScskuCode":"XHS-EX-1"
		}]
	}`)
	var rd xhs.AfterSaleDetailResp
	if err := json.Unmarshal(rawRefund, &rd); err != nil {
		t.Fatalf("unmarshal live refund: %v", err)
	}
	normRef := NormalizeXHSRefund("seller-1", &rd, rawRefund, NormalizerConfig{RefundAmountUnit: xhs.AmountUnitYuan})
	if normRef.Refund.StdReason != StdReasonSlowShipping {
		t.Fatalf("expected reason %q -> %q, got %q", "发货时间太长", StdReasonSlowShipping, normRef.Refund.StdReason)
	}
	if len(normRef.Refund.Items) != 1 {
		t.Fatalf("expected 1 refund item, got %d", len(normRef.Refund.Items))
	}
	ri := normRef.Refund.Items[0]
	if ri.ExtSkuCode != "XHS-4H0KPFKZL1XC" || ri.ProductName == "" || ri.ExchangeItemID != "ex-sku-1" || ri.ExchangeSkuCode != "XHS-EX-1" {
		t.Fatalf("live refund sku fields not parsed properly: %+v", ri)
	}

	// Enrich with parent order times & items -> resolves ExtItemID and DelayBand=0 (15m <= 30m).
	ot := &OrderTimes{
		OrderTime: normOrd.Order.OrderTime,
		PayTime:   normOrd.Order.PayTime,
		Items: []OrderItemRef{{
			ExtItemID:   normOrd.Order.Items[0].ExtItemID,
			ExtSkuCode:  normOrd.Order.Items[0].ExtSkuCode,
			Barcode:     normOrd.Order.Items[0].Barcode,
			ProductName: normOrd.Order.Items[0].ProductName,
		}},
	}
	EnrichRefund(normRef, ot, nil, nil)
	if normRef.Refund.DelayBand != 0 {
		t.Fatalf("expected delay_band=0 for 15m refund, got %d", normRef.Refund.DelayBand)
	}
	if normRef.Refund.Items[0].ExtItemID != "6a55b5076cbefa0001c72b4a" {
		t.Fatalf("expected backfilled ExtItemID=6a55b5076cbefa0001c72b4a, got %q", normRef.Refund.Items[0].ExtItemID)
	}

	// 3. BackfillRefundItemsFromOrder still fills missing ExtSkuCode/IP/Category when ExtItemID+ProductName are already present.
	legacyRef := &NormalizedRefund{
		Items: []NormalizedRefundItem{{
			ExtItemID:   "ITEM-A",
			ProductName: "手办A",
			IP:          DefaultDimUnknown,
			Category:    DefaultDimUnknown,
		}},
	}
	BackfillRefundItemsFromOrder(legacyRef, &OrderTimes{
		Items: []OrderItemRef{
			{ExtItemID: "ITEM-A", ExtSkuCode: "SKU-A", ProductName: "手办A", IP: "轻松熊", Category: "公仔"},
			{ExtItemID: "ITEM-B", ExtSkuCode: "SKU-B", ProductName: "手办B", IP: "三丽鸥", Category: "挂件"},
		},
	})
	if legacyRef.Items[0].ExtSkuCode != "SKU-A" || legacyRef.Items[0].IP != "轻松熊" || legacyRef.Items[0].Category != "公仔" {
		t.Fatalf("expected legacy refund line to backfill sku/IP/category, got %+v", legacyRef.Items[0])
	}

	// 4. Multi-line parent order with an empty-ExtItemID sibling must NOT misattribute unmatched refund lines.
	ambigRef := &NormalizedRefund{
		Items: []NormalizedRefundItem{{
			ExtItemID:  "",
			ExtSkuCode: "UNMATCHED-SKU",
		}},
	}
	BackfillRefundItemsFromOrder(ambigRef, &OrderTimes{
		Items: []OrderItemRef{
			{ExtItemID: "ITEM-A", ExtSkuCode: "SKU-A"},
			{ExtItemID: "", ExtSkuCode: "SKU-EMPTY"},
		},
	})
	if ambigRef.Items[0].ExtItemID != "" {
		t.Fatalf("expected empty ExtItemID when parent order has empty-ID sibling, got %q", ambigRef.Items[0].ExtItemID)
	}

	// 5. PackageCount derivation: unshipped=0, shipped empty split=1, shipped split=N.
	shipMs := time.Date(2026, 12, 6, 12, 0, 0, 0, shanghai).UnixMilli()
	unshipped := NormalizeXHSOrder("sel-1", &xhs.GetOrderDetailResp{OrderID: "P-0", OrderStatus: 4, CreatedTime: shipMs}, nil, NormalizerConfig{})
	if unshipped.Order.PackageCount != 0 {
		t.Fatalf("expected unshipped PackageCount=0, got %d", unshipped.Order.PackageCount)
	}
	singleShip := NormalizeXHSOrder("sel-1", &xhs.GetOrderDetailResp{OrderID: "P-1", OrderStatus: 6, CreatedTime: shipMs, DeliveryTime: shipMs}, nil, NormalizerConfig{})
	if singleShip.Order.PackageCount != 1 {
		t.Fatalf("expected shipped single-package PackageCount=1, got %d", singleShip.Order.PackageCount)
	}
	splitShip := NormalizeXHSOrder("sel-1", &xhs.GetOrderDetailResp{
		OrderID: "P-2", OrderStatus: 6, CreatedTime: shipMs, DeliveryTime: shipMs,
		SimpleDeliveryPackageList: []xhs.SimpleDeliveryPackage{{ExpressTrackingNo: "SF1"}, {ExpressTrackingNo: "SF2"}},
	}, nil, NormalizerConfig{})
	if splitShip.Order.PackageCount != 2 {
		t.Fatalf("expected split-package PackageCount=2, got %d", splitShip.Order.PackageCount)
	}
}
