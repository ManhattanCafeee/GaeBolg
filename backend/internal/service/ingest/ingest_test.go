package ingest

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/client/xhs"
	"github.com/shopspring/decimal"
)

func TestBuildSlicesAndAdaptiveBisection(t *testing.T) {
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	end := start.Add(50 * time.Hour)

	slices := BuildSlices(start, end, BackfillSliceStep)
	if len(slices) != 3 {
		t.Fatalf("expected 3 backfill slices for 50h, got %d", len(slices))
	}
	for i, w := range slices {
		if w.End.Sub(w.Start) > xhs.MaxWindowCreated {
			t.Fatalf("slice[%d] duration %s exceeds 24h", i, w.End.Sub(w.Start))
		}
	}
	if !slices[0].Start.Equal(start) || !slices[len(slices)-1].End.Equal(end) {
		t.Fatalf("slices boundaries do not match [%s, %s]", start, end)
	}

	// Adaptive bisection: any window > 6h simulates hitting 10k cap
	var calls int
	ids, err := CollectIDsAdaptive(context.Background(), start, start.Add(24*time.Hour), func(_ context.Context, s, e time.Time) ([]string, bool, error) {
		calls++
		if e.Sub(s) > 6*time.Hour {
			return nil, true, nil
		}
		// Include duplicate across boundary to verify deduplication
		return []string{"P-" + s.Format("15"), "P-DUP"}, false, nil
	})
	if err != nil {
		t.Fatalf("CollectIDsAdaptive error = %v", err)
	}
	// 24h -> 2x12h (cap) -> 4x6h (leaf) => 1 + 2 + 4 = 7 calls, 4 unique leaf IDs + 1 P-DUP = 5 IDs
	if calls != 7 {
		t.Fatalf("expected 7 bisection calls, got %d", calls)
	}
	if len(ids) != 5 {
		t.Fatalf("expected 5 deduplicated IDs, got %d: %v", len(ids), ids)
	}
}

func TestNormalizeOrderAndRefundRules(t *testing.T) {
	payTime := time.Date(2026, 12, 10, 10, 0, 0, 0, shanghai)
	confirmTime := payTime.Add(48 * time.Hour)

	orderDetail := &xhs.GetOrderDetailResp{
		PackageID:         "P1001",
		PackageType:       xhs.PackageTypeFullPresale,
		PackageStatus:     7,
		CreatedTime:       payTime.Add(-2 * time.Minute).UnixMilli(),
		PaidTime:          payTime.UnixMilli(),
		UpdateTime:        confirmTime.UnixMilli(),
		FinishTime:        confirmTime.UnixMilli(),
		TotalPayAmount:    12900, // 129.00 yuan (incl. 10.00 shipping)
		TotalShippingFree: 1000,  // 10.00 yuan
		ItemList: []xhs.OrderItemDetail{
			{
				ItemID:       "ITEM-1",
				ItemName:     "Labubu Blind Box",
				ItemQuantity: 2,
				SkuList: []xhs.OrderSkuDetail{
					{
						ItemID:           "ITEM-1",
						SkuCode:          "SKU-A",
						ErpCode:          "ERP-001",
						ItemName:         "Labubu Series 3",
						Quantity:         2,
						PricePerSku:      5950,
						PaidAmountPerSku: 5950,
					},
				},
			},
		},
	}

	rawOrder := NormalizeXHSOrder("seller-1", orderDetail, json.RawMessage(`{"packageId":"P1001"}`), NormalizerConfig{RefundAmountUnit: xhs.AmountUnitYuan})
	cost := decimal.RequireFromString("25.50")
	EnrichOrderWithMappings(&rawOrder.Order, map[SkuLookupKey]SkuDim{
		{ExtItemID: "ITEM-1", ExtSkuCode: "SKU-A"}: {
			IP:       "LABUBU",
			Category: "盲盒",
			UnitCost: &cost,
		},
	})

	o := rawOrder.Order
	if !o.GoodsAmount.Equal(decimal.RequireFromString("119")) {
		t.Fatalf("GoodsAmount = %s, want 119", o.GoodsAmount)
	}
	if !o.ShippingFee.Equal(decimal.RequireFromString("10")) {
		t.Fatalf("ShippingFee = %s, want 10", o.ShippingFee)
	}
	if o.Module != ModuleXHSPresale {
		t.Fatalf("Module = %q, want %q", o.Module, ModuleXHSPresale)
	}
	if !o.IsPaid || !o.IsConfirmed || o.Stage != StageAfter {
		t.Fatalf("unexpected paid/confirmed/stage: %v/%v/%s", o.IsPaid, o.IsConfirmed, o.Stage)
	}
	if len(o.Items) != 1 || o.Items[0].IP != "LABUBU" || o.Items[0].Category != "盲盒" || o.Items[0].UnitCostSnapshot == nil {
		t.Fatalf("unexpected order items: %+v", o.Items)
	}

	// Refund applied 45 minutes after payTime (before confirmTime) with shipping refunded too
	applyTime := payTime.Add(45 * time.Minute)
	refundDetail := &xhs.AfterSaleDetailResp{
		ReturnsID:             "R2001",
		OrderID:               "P1001",
		ReturnType:            xhs.FlexInt(xhs.ReturnTypeRefundOnly),
		ReasonID:              "R-QUAL",
		Reason:                "商品破损有瑕疵",
		Status:                xhs.AfterSaleStatusCompleted,
		Refunded:              true,
		RefundStatus:          xhs.RefundStatusSuccess,
		CreatedAt:             applyTime.UnixMilli(),
		RefundTime:            applyTime.Add(10 * time.Minute).UnixMilli(),
		UpdatedAt:             applyTime.Add(10 * time.Minute).UnixMilli(),
		RefundFee:             json.Number("69.50"), // 59.50 goods + 10.00 shipping
		ReturnExpressRefunded: true,
		Skus: []xhs.AfterSaleSku{
			{
				ItemID:        "ITEM-1",
				SkuCode:       "SKU-A",
				ItemName:      "Labubu Series 3",
				AppliedCount:  1,
				RefundedCount: 1,
				ReturnPrice:   json.Number("59.50"),
			},
		},
	}

	rawRefund := NormalizeXHSRefund("seller-1", refundDetail, json.RawMessage(`{"returnsId":"R2001"}`), NormalizerConfig{RefundAmountUnit: xhs.AmountUnitYuan})
	EnrichRefund(rawRefund, &OrderTimes{
		PayTime:     o.PayTime,
		ConfirmTime: o.ConfirmTime,
		ShippingFee: o.ShippingFee,
	}, map[SkuLookupKey]SkuDim{
		{ExtItemID: "ITEM-1", ExtSkuCode: "SKU-A"}: {IP: "LABUBU", Category: "盲盒"},
	}, &RefundReasonDim{
		StdReason:      StdReasonQualityIssue,
		IsControllable: true,
	})

	rf := rawRefund.Refund
	if rf.Stage != StageBefore {
		t.Fatalf("refund Stage = %q, want %q", rf.Stage, StageBefore)
	}
	if rf.DelayBand != 1 {
		t.Fatalf("refund DelayBand = %d, want 1 (30m-1h)", rf.DelayBand)
	}
	if !rf.RefundGoodsAmount.Equal(decimal.RequireFromString("59.50")) {
		t.Fatalf("RefundGoodsAmount = %s, want 59.50", rf.RefundGoodsAmount)
	}
	if !rf.RefundFreightAmount.Equal(decimal.RequireFromString("10")) {
		t.Fatalf("RefundFreightAmount = %s, want 10", rf.RefundFreightAmount)
	}
	if rf.StdReason != StdReasonQualityIssue {
		t.Fatalf("StdReason = %q, want %q", rf.StdReason, StdReasonQualityIssue)
	}

	// Verify DelayBand boundary cases
	t0 := payTime
	t15m := t0.Add(15 * time.Minute)
	t30m := t0.Add(30 * time.Minute)
	t1h := t0.Add(time.Hour)
	t24h := t0.Add(24 * time.Hour)
	t3d := t0.Add(72 * time.Hour)
	if ClassifyDelayBand(&t0, &t15m) != 0 || ClassifyDelayBand(&t0, &t30m) != 0 {
		t.Fatal("<=30m must map to band 0")
	}
	if ClassifyDelayBand(&t0, &t1h) != 1 {
		t.Fatal("30m-1h must map to band 1")
	}
	if ClassifyDelayBand(&t0, &t24h) != 2 {
		t.Fatal("1h-24h must map to band 2")
	}
	if ClassifyDelayBand(&t0, &t3d) != 3 {
		t.Fatal(">24h must map to band 3")
	}
	if ClassifyDelayBand(nil, &t15m) != -1 {
		t.Fatal("missing payTime must map to -1")
	}
}

func TestNormalizeXHSOrderLivePayloadFallbacks(t *testing.T) {
	created := time.Date(2026, 12, 11, 9, 0, 0, 0, shanghai)
	paid := created.Add(5 * time.Minute)
	detail := &xhs.GetOrderDetailResp{
		OrderID:               "O-LIVE-1001",
		OrderType:             xhs.PackageTypeFullPresale,
		OrderStatus:           5,
		OrderAfterSalesStatus: 2,
		CreatedTime:           created.UnixMilli(),
		PaidTime:              paid.UnixMilli(),
		TotalPayAmount:        27000,
		TotalShippingFree:     0,
		SkuList: []xhs.OrderSkuGroup{
			{
				SkuID:           "GROUP-SKU-1",
				ItemID:          "GROUP-ITEM-1",
				Quantity:        4,
				TotalPaidAmount: 18000,
				SkuDetailList: []xhs.OrderSkuDetail{
					{
						ItemID:           "ITEM-LIVE-1",
						ItemName:         "Live Product Name",
						SCSkuCode:        "SC-CODE-1",
						SkuID:            "SKU-ID-1",
						PricePerSku:      5000,
						PaidAmountPerSku: 4500,
					},
				},
			},
			{
				SkuID:           "GROUP-SKU-2",
				ItemID:          "GROUP-ITEM-2",
				ItemName:        "Group Only Item",
				SkuName:         "Group SKU Name",
				Quantity:        2,
				TotalPaidAmount: 9000,
			},
		},
	}

	got := NormalizeXHSOrder("seller-1", detail, nil, NormalizerConfig{})
	o := got.Order
	if o.ExtOrderID != "O-LIVE-1001" {
		t.Fatalf("ExtOrderID = %q, want O-LIVE-1001", o.ExtOrderID)
	}
	if o.PackageType != xhs.PackageTypeFullPresale || o.Module != ModuleXHSPresale {
		t.Fatalf("PackageType/Module = %d/%q, want %d/%q", o.PackageType, o.Module, xhs.PackageTypeFullPresale, ModuleXHSPresale)
	}
	if o.OrderStatus != 5 || o.AfterSaleStatus != 2 {
		t.Fatalf("OrderStatus/AfterSaleStatus = %d/%d, want 5/2", o.OrderStatus, o.AfterSaleStatus)
	}
	if len(o.Items) != 2 {
		t.Fatalf("len(Items) = %d, want 2: %+v", len(o.Items), o.Items)
	}

	first := o.Items[0]
	if first.ExtOrderID != "O-LIVE-1001" || first.ExtItemID != "ITEM-LIVE-1" || first.ExtSkuCode != "SC-CODE-1" {
		t.Fatalf("unexpected first item keys: %+v", first)
	}
	if first.ProductName != "Live Product Name" {
		t.Fatalf("first ProductName = %q, want Live Product Name", first.ProductName)
	}
	if first.Quantity != 4 {
		t.Fatalf("first Quantity = %d, want 4 (group fallback)", first.Quantity)
	}
	if !first.UnitPrice.Equal(decimal.RequireFromString("50")) {
		t.Fatalf("first UnitPrice = %s, want 50", first.UnitPrice)
	}
	if !first.PaidAmount.Equal(decimal.RequireFromString("180")) {
		t.Fatalf("first PaidAmount = %s, want 180", first.PaidAmount)
	}

	second := o.Items[1]
	if second.ExtOrderID != "O-LIVE-1001" || second.ExtItemID != "GROUP-ITEM-2" || second.ExtSkuCode != "GROUP-SKU-2" {
		t.Fatalf("unexpected second item keys: %+v", second)
	}
	if second.ProductName != "Group SKU Name" {
		t.Fatalf("second ProductName = %q, want Group SKU Name", second.ProductName)
	}
	if second.Quantity != 2 {
		t.Fatalf("second Quantity = %d, want 2", second.Quantity)
	}
	if !second.UnitPrice.Equal(decimal.RequireFromString("45")) {
		t.Fatalf("second UnitPrice = %s, want 45", second.UnitPrice)
	}
	if !second.PaidAmount.Equal(decimal.RequireFromString("90")) {
		t.Fatalf("second PaidAmount = %s, want 90", second.PaidAmount)
	}
}

func TestFetchOrderIDsSupportsOrderIDFallback(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode request: %v", err)
			return
		}
		if body["method"] != xhs.MethodOrderGetList {
			t.Errorf("unexpected method %v", body["method"])
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"error_code": 0,
			"success":    true,
			"data": map[string]any{
				"total":     5,
				"pageNo":    1,
				"pageSize":  100,
				"maxPageNo": 1,
				"orderList": []map[string]any{
					{"packageId": "P1"},
					{"orderId": "O2"},
					{"orderId": "O2"},
					{"packageId": "", "orderId": "O3"},
					{"packageId": "", "orderId": ""},
				},
			},
		})
	}))
	defer srv.Close()

	client := xhs.NewClient(xhs.Config{
		Gateway:   srv.URL,
		AppID:     "app",
		AppSecret: "sec",
		QPSLimit:  -1,
		NowFunc:   func() time.Time { return now },
	})
	tokMgr := xhs.NewTokenManager(client, &staticTokenStore{
		rec: &xhs.TokenRecord{
			SellerID:              "seller-1",
			AccessToken:           "tok-ok",
			AccessTokenExpiresAt:  now.Add(24 * time.Hour),
			RefreshToken:          "rt-ok",
			RefreshTokenExpiresAt: now.Add(14 * 24 * time.Hour),
			Status:                "active",
		},
	}, nil)
	conn := NewXHSConnector(client, tokMgr, NormalizerConfig{RefundAmountUnit: xhs.AmountUnitYuan})

	ids, hitCap, err := conn.FetchOrderIDs(context.Background(), "seller-1", now, now.Add(20*time.Minute), SyncModeIncremental)
	if err != nil {
		t.Fatalf("FetchOrderIDs error = %v", err)
	}
	if hitCap {
		t.Fatal("hitCap = true, want false")
	}
	want := []string{"P1", "O2", "O3"}
	if len(ids) != len(want) {
		t.Fatalf("ids = %v, want %v", ids, want)
	}
	for i := range want {
		if ids[i] != want[i] {
			t.Fatalf("ids = %v, want %v", ids, want)
		}
	}
}

// memRepo implements Repository in memory to verify end-to-end Syncer + XHSConnector idempotency & reverse pagination.
type memRepo struct {
	mu          sync.Mutex
	checkpoints map[string]*CheckpointRecord
	orders      map[string]*NormalizedOrder
	refunds     map[string]*NormalizedRefund
}

func newMemRepo() *memRepo {
	return &memRepo{
		checkpoints: make(map[string]*CheckpointRecord),
		orders:      make(map[string]*NormalizedOrder),
		refunds:     make(map[string]*NormalizedRefund),
	}
}

func (m *memRepo) GetCheckpoint(_ context.Context, ch, seller, biz string) (*CheckpointRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp, ok := m.checkpoints[ch+":"+seller+":"+biz]
	if !ok {
		return nil, nil
	}
	c := *cp
	return &c, nil
}

func (m *memRepo) SaveCheckpoint(_ context.Context, cp *CheckpointRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := *cp
	m.checkpoints[cp.Channel+":"+cp.SellerID+":"+cp.BizType] = &c
	return nil
}

func (m *memRepo) UpsertOrderWithItems(_ context.Context, order *NormalizedOrder) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := *order
	m.orders[order.Channel+":"+order.ExtOrderID] = &cp
	return nil
}

func (m *memRepo) UpsertRefundWithItems(_ context.Context, refund *NormalizedRefund) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := *refund
	m.refunds[refund.Channel+":"+refund.ExtRefundID] = &cp
	return nil
}

func (m *memRepo) FindOrderTimesByExtID(_ context.Context, ch, extOrderID string) (*OrderTimes, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	o, ok := m.orders[ch+":"+extOrderID]
	if !ok {
		return nil, false, nil
	}
	return &OrderTimes{
		OrderTime:   o.OrderTime,
		PayTime:     o.PayTime,
		ConfirmTime: o.ConfirmTime,
		ShippingFee: o.ShippingFee,
		Module:      o.Module,
		BuyerKey:    o.BuyerKey,
		IsPaid:      o.IsPaid,
	}, true, nil
}

func (m *memRepo) FindRefundTimesByExtID(_ context.Context, ch, extRefundID string) (*RefundTimes, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.refunds[ch+":"+extRefundID]
	if !ok {
		return nil, false, nil
	}
	return &RefundTimes{
		RefundFinishTime: r.RefundFinishTime,
		ExtUpdatedAt:     r.ExtUpdatedAt,
	}, true, nil
}

func (m *memRepo) LookupSkuMappings(_ context.Context, _ string, _ []SkuLookupKey) (map[SkuLookupKey]SkuDim, error) {
	return nil, nil
}

func (m *memRepo) LookupRefundReasonMapping(_ context.Context, _, _ string) (*RefundReasonDim, error) {
	return nil, nil
}

func (m *memRepo) RecomputeBuyerDrawRepurchase(_ context.Context, channel, buyerKey string) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if buyerKey == "" {
		return nil, nil
	}
	var matched []*NormalizedOrder
	for _, o := range m.orders {
		if o.Channel == channel && o.BuyerKey == buyerKey && IsDrawModule(o.Module) {
			matched = append(matched, o)
		}
	}
	pivotOf := func(o *NormalizedOrder) time.Time {
		if o.PayTime != nil && !o.PayTime.IsZero() {
			return o.PayTime.Truncate(time.Millisecond)
		}
		return o.OrderTime.Truncate(time.Millisecond)
	}
	sort.Slice(matched, func(i, j int) bool {
		pi, pj := pivotOf(matched[i]), pivotOf(matched[j])
		if !pi.Equal(pj) {
			return pi.Before(pj)
		}
		return matched[i].ExtOrderID < matched[j].ExtOrderID
	})

	dateSet := make(map[string]struct{})
	seenPriorPaid := false
	for _, o := range matched {
		var desired bool
		if o.IsPaid {
			if explicitVal, ok := ExplicitRawRepurchase(o.RawJSON); ok {
				desired = explicitVal
			} else {
				desired = seenPriorPaid
			}
			seenPriorPaid = true
		} else {
			desired = false
		}
		if o.IsRepurchase != desired {
			o.IsRepurchase = desired
			if !o.OrderTime.IsZero() && !IsSentinelTime(o.OrderTime) {
				dateSet[o.OrderTime.In(shanghai).Format("2006-01-02")] = struct{}{}
			}
			if o.PayTime != nil && !o.PayTime.IsZero() && !IsSentinelTime(*o.PayTime) {
				dateSet[o.PayTime.In(shanghai).Format("2006-01-02")] = struct{}{}
			}
		}
	}
	out := make([]string, 0, len(dateSet))
	for d := range dateSet {
		out = append(out, d)
	}
	sort.Strings(out)
	return out, nil
}

type staticTokenStore struct {
	rec *xhs.TokenRecord
}

func (s *staticTokenStore) GetToken(_ context.Context, _ string) (*xhs.TokenRecord, error) {
	cp := *s.rec
	return &cp, nil
}
func (s *staticTokenStore) SaveToken(_ context.Context, rec *xhs.TokenRecord) error {
	cp := *rec
	s.rec = &cp
	return nil
}
func (s *staticTokenStore) MarkStatus(_ context.Context, _, _, _ string) error { return nil }
func (s *staticTokenStore) ListActiveTokens(_ context.Context) ([]xhs.TokenRecord, error) {
	return []xhs.TokenRecord{*s.rec}, nil
}

func TestSyncerReversePaginationAndIdempotency(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	var pageCalls []int
	var mu sync.Mutex

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch body["method"] {
		case xhs.MethodOrderGetList:
			p := int(body["pageNo"].(float64))
			mu.Lock()
			pageCalls = append(pageCalls, p)
			mu.Unlock()
			var list []map[string]any
			if p == 1 {
				list = []map[string]any{{"packageId": "P1"}}
			} else if p == 2 {
				list = []map[string]any{{"packageId": "P2"}}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error_code": 0,
				"success":    true,
				"data": map[string]any{
					"total":     2,
					"pageNo":    p,
					"pageSize":  100,
					"maxPageNo": 2,
					"orderList": list,
				},
			})
		case xhs.MethodOrderGetDetail:
			oid := body["orderId"].(string)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error_code": 0,
				"success":    true,
				"data": map[string]any{
					"packageId":         oid,
					"packageType":       1,
					"packageStatus":     4,
					"createdTime":       now.Add(-20 * time.Minute).UnixMilli(),
					"paidTime":          now.Add(-19 * time.Minute).UnixMilli(),
					"updateTime":        now.Add(-10 * time.Minute).UnixMilli(),
					"totalPayAmount":    5900,
					"totalShippingFree": 0,
					"itemList": []map[string]any{
						{
							"itemId": "ITEM-1", "itemName": "Box", "itemQuantity": 1, "totalPaidAmount": 5900,
							"skuList": []map[string]any{{"itemId": "ITEM-1", "skuCode": "S1", "itemName": "Box", "quantity": 1, "pricePerSku": 5900, "paidAmountPerSku": 5900}},
						},
					},
				},
			})
		case xhs.MethodAfterSaleList:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error_code": 0,
				"success":    true,
				"data": map[string]any{
					"pageNo":  1,
					"haxNext": false,
					"simpleAfterSaleList": []map[string]any{
						{"returnsId": "R1", "packageId": "P1", "refunded": true, "refundStatus": 2},
					},
				},
			})
		case xhs.MethodAfterSaleDetail:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error_code": 0,
				"success":    true,
				"data": map[string]any{
					"returnsId":    "R1",
					"orderId":      "P1",
					"returnType":   4,
					"reason":       "不想要了",
					"status":       4,
					"refunded":     true,
					"refundStatus": 2,
					"createdAt":    now.Add(-5 * time.Minute).UnixMilli(),
					// Place refund completion on the next Shanghai calendar day to exercise multi-date AffectedDates
					"refundTime": now.Add(24 * time.Hour).UnixMilli(),
					"updatedAt":  now.Add(24 * time.Hour).UnixMilli(),
					"refundFee":  59,
					"skus":       []map[string]any{{"itemId": "ITEM-1", "skucode": "S1", "itemName": "Box", "appliedCount": 1, "refundedCount": 1, "returnPrice": 59}},
				},
			})
		}
	}))
	defer srv.Close()

	client := xhs.NewClient(xhs.Config{
		Gateway:   srv.URL,
		AppID:     "app",
		AppSecret: "sec",
		QPSLimit:  -1,
		NowFunc:   func() time.Time { return now },
	})
	tokMgr := xhs.NewTokenManager(client, &staticTokenStore{
		rec: &xhs.TokenRecord{
			SellerID:              "seller-1",
			AccessToken:           "tok-ok",
			AccessTokenExpiresAt:  now.Add(24 * time.Hour),
			RefreshToken:          "rt-ok",
			RefreshTokenExpiresAt: now.Add(14 * 24 * time.Hour),
			Status:                "active",
		},
	}, nil)

	conn := NewXHSConnector(client, tokMgr, NormalizerConfig{RefundAmountUnit: xhs.AmountUnitYuan})
	repo := newMemRepo()
	syncer := NewSyncer(conn, repo, nil).WithNow(func() time.Time { return now })

	// First run
	sum1, err := syncer.RunIncremental(context.Background(), "seller-1")
	if err != nil {
		t.Fatalf("RunIncremental #1 failed: %v", err)
	}
	if sum1.OrdersSynced != 2 || sum1.RefundSynced != 1 {
		t.Fatalf("unexpected sum1: %+v", sum1)
	}
	// Verify reverse pagination order: probe page 1, then page 2 -> page 1
	if len(pageCalls) != 3 || pageCalls[0] != 1 || pageCalls[1] != 2 || pageCalls[2] != 1 {
		t.Fatalf("expected reverse pagination call sequence [1, 2, 1], got %v", pageCalls)
	}

	// Second run on exact same window (idempotency check)
	if _, err := syncer.RunIncremental(context.Background(), "seller-1"); err != nil {
		t.Fatalf("RunIncremental #2 failed: %v", err)
	}
	if len(repo.orders) != 2 || len(repo.refunds) != 1 {
		t.Fatalf("idempotency failed: orders=%d refunds=%d", len(repo.orders), len(repo.refunds))
	}
	// Verify refund computed DelayBand == 0 (applied 14min after payTime)
	if rf := repo.refunds["xhs:R1"]; rf == nil || rf.DelayBand != 0 || rf.Stage != StageBefore || rf.StdReason != StdReasonDontWant {
		t.Fatalf("unexpected enriched refund: %+v", rf)
	}
	// Verify AffectedDates tracks both order date and refund completion date (sorted & deduplicated)
	orderDate := now.In(shanghai).Format("2006-01-02")
	refundDate := now.Add(24 * time.Hour).In(shanghai).Format("2006-01-02")
	if len(sum1.AffectedDates) != 2 || sum1.AffectedDates[0] != orderDate || sum1.AffectedDates[1] != refundDate {
		t.Fatalf("expected AffectedDates [%s, %s], got %v", orderDate, refundDate, sum1.AffectedDates)
	}
}

type fakeBucketShiftConnector struct {
	order  *RawOrderDetail
	refund *RawRefundDetail
}

func (f *fakeBucketShiftConnector) Channel() string { return ChannelXHS }
func (f *fakeBucketShiftConnector) FetchOrderIDs(_ context.Context, _ string, _, _ time.Time, _ SyncMode) ([]string, bool, error) {
	if f.order == nil {
		return nil, false, nil
	}
	return []string{f.order.Order.ExtOrderID}, false, nil
}
func (f *fakeBucketShiftConnector) FetchOrderDetail(_ context.Context, _, _ string) (*RawOrderDetail, error) {
	cp := *f.order
	return &cp, nil
}
func (f *fakeBucketShiftConnector) FetchAfterSaleIDs(_ context.Context, _ string, _, _ time.Time, _ SyncMode) ([]string, bool, error) {
	if f.refund == nil {
		return nil, false, nil
	}
	return []string{f.refund.Refund.ExtRefundID}, false, nil
}
func (f *fakeBucketShiftConnector) FetchAfterSaleDetail(_ context.Context, _, _ string) (*RawRefundDetail, error) {
	cp := *f.refund
	return &cp, nil
}

func TestSyncerAffectedDates_BucketShiftAndExtUpdatedFallback(t *testing.T) {
	dayA := time.Date(2026, 12, 10, 10, 0, 0, 0, shanghai)
	dayB := time.Date(2026, 12, 12, 15, 0, 0, 0, shanghai)
	dayC := time.Date(2026, 12, 14, 18, 0, 0, 0, shanghai)

	repo := newMemRepo()
	conn := &fakeBucketShiftConnector{
		refund: &RawRefundDetail{
			Refund: NormalizedRefund{
				Channel:          ChannelXHS,
				SellerID:         "s1",
				ExtRefundID:      "R-SHIFT",
				ExtOrderID:       "",
				IsRefunded:       true,
				RefundFinishTime: nil,  // NULL -> falls back to ExtUpdatedAt (dayA)
				ExtUpdatedAt:     dayA, // 2026-12-10
			},
		},
	}
	syncer := NewSyncer(conn, repo, nil).WithNow(func() time.Time { return dayA.Add(time.Minute) })

	// Pass 1: RefundFinishTime == nil -> AffectedDates uses ExtUpdatedAt fallback (2026-12-10)
	sum1, err := syncer.RunIncremental(context.Background(), "s1")
	if err != nil {
		t.Fatalf("RunIncremental #1 failed: %v", err)
	}
	if len(sum1.AffectedDates) != 1 || sum1.AffectedDates[0] != "2026-12-10" {
		t.Fatalf("expected fallback AffectedDates [2026-12-10], got %v", sum1.AffectedDates)
	}

	// Pass 2: Later sync populates RefundFinishTime on dayB (2026-12-12) ->
	// AffectedDates MUST contain BOTH old bucket 2026-12-10 and new bucket 2026-12-12 to prevent stale DWS rows!
	conn.refund.Refund.RefundFinishTime = &dayB
	conn.refund.Refund.ExtUpdatedAt = dayB
	syncer.WithNow(func() time.Time { return dayB.Add(time.Minute) })

	sum2, err := syncer.RunIncremental(context.Background(), "s1")
	if err != nil {
		t.Fatalf("RunIncremental #2 failed: %v", err)
	}
	if len(sum2.AffectedDates) != 2 || sum2.AffectedDates[0] != "2026-12-10" || sum2.AffectedDates[1] != "2026-12-12" {
		t.Fatalf("expected bucket-shift AffectedDates [2026-12-10, 2026-12-12], got %v", sum2.AffectedDates)
	}

	// Pass 3: Order pay_time bucket shift from dayA to dayC also records both old and new dates
	conn.refund = nil
	conn.order = &RawOrderDetail{
		Order: NormalizedOrder{
			Channel:      ChannelXHS,
			SellerID:     "s1",
			ExtOrderID:   "O-SHIFT",
			OrderTime:    dayA,
			PayTime:      &dayA,
			ExtUpdatedAt: dayA,
			IsPaid:       true,
		},
	}
	if _, err := syncer.RunIncremental(context.Background(), "s1"); err != nil {
		t.Fatalf("order sync #1 failed: %v", err)
	}
	conn.order.Order.PayTime = &dayC
	conn.order.Order.OrderTime = dayC
	syncer.WithNow(func() time.Time { return dayC.Add(time.Minute) })
	sum3, err := syncer.RunIncremental(context.Background(), "s1")
	if err != nil {
		t.Fatalf("order sync #2 failed: %v", err)
	}
	if len(sum3.AffectedDates) != 2 || sum3.AffectedDates[0] != "2026-12-10" || sum3.AffectedDates[1] != "2026-12-14" {
		t.Fatalf("expected order bucket-shift AffectedDates [2026-12-10, 2026-12-14], got %v", sum3.AffectedDates)
	}
}

func TestNormalizeXHSOrderNonZeroTimeFallback(t *testing.T) {
	payTS := time.Date(2026, 12, 1, 12, 0, 0, 0, shanghai).UnixMilli()
	got := NormalizeXHSOrder("s1", &xhs.GetOrderDetailResp{
		PackageID:      "P-NO-CREATED",
		PaidTime:       payTS,
		TotalPayAmount: 1000,
	}, nil, NormalizerConfig{})
	if got.Order.OrderTime.IsZero() || got.Order.ExtUpdatedAt.IsZero() {
		t.Fatalf("expected non-zero OrderTime and ExtUpdatedAt fallback, got orderTime=%v extUpdated=%v", got.Order.OrderTime, got.Order.ExtUpdatedAt)
	}
	if !got.Order.OrderTime.Equal(*got.Order.PayTime) {
		t.Fatalf("expected OrderTime to fall back to PayTime, got %v vs %v", got.Order.OrderTime, got.Order.PayTime)
	}

	// All-zero upstream timestamps must produce a deterministic non-zero sentinel (idempotent across calls)
	got1 := NormalizeXHSOrder("s1", &xhs.GetOrderDetailResp{PackageID: "P-ALL-ZERO"}, nil, NormalizerConfig{})
	got2 := NormalizeXHSOrder("s1", &xhs.GetOrderDetailResp{PackageID: "P-ALL-ZERO"}, nil, NormalizerConfig{})
	if got1.Order.OrderTime.IsZero() || got1.Order.ExtUpdatedAt.IsZero() {
		t.Fatalf("expected non-zero sentinel fallback when all upstream timestamps are zero")
	}
	if !got1.Order.OrderTime.Equal(got2.Order.OrderTime) || !IsSentinelTime(got1.Order.OrderTime) {
		t.Fatalf("expected deterministic sentinel time across calls, got %v vs %v", got1.Order.OrderTime, got2.Order.OrderTime)
	}
	// Sentinel timestamps should not pollute AffectedDates
	dates := map[string]struct{}{}
	recordOrderDates(dates, &got1.Order)
	if len(dates) != 0 {
		t.Fatalf("expected sentinel order timestamp to be excluded from AffectedDates, got %v", dates)
	}
}
