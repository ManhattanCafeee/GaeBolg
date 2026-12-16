package ingest

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/client/private_site"
)

func TestPrivateSiteSyncer_EmbeddedCacheAndRepurchaseDerivation(t *testing.T) {
	loc := shanghai
	t1 := time.Date(2026, 12, 1, 10, 0, 0, 0, loc)
	t2 := time.Date(2026, 12, 1, 14, 0, 0, 0, loc)
	t3 := time.Date(2026, 12, 2, 11, 0, 0, 0, loc)

	var detailHits atomic.Int32
	allOrders := []map[string]any{
		{
			"order_id":         "PS-2",
			"module":           "盲盒机",
			"order_time":       t2.Format(time.RFC3339),
			"pay_time":         t2.Format(time.RFC3339),
			"updated_at":       t2.Format(time.RFC3339),
			"goods_amount":     "69.00",
			"total_pay_amount": "69.00",
			"buyer_id":         "raw-buyer-1",
			// is_repurchase omitted -> must be derived as true (prior paid PS-1 exists)
			"items": []map[string]any{{"item_id": "I2", "product_name": "盲盒2", "ip": "IP-A", "category": "盲盒", "quantity": 1, "paid_amount": "69.00"}},
		},
		{
			"order_id":         "PS-1",
			"module":           "一番赏",
			"order_time":       t1.Format(time.RFC3339),
			"pay_time":         t1.Format(time.RFC3339),
			"updated_at":       t1.Format(time.RFC3339),
			"goods_amount":     "59.00",
			"total_pay_amount": "59.00",
			"buyer_id":         "raw-buyer-1",
			// is_repurchase omitted -> first draw order -> false
			"items": []map[string]any{{"item_id": "I1", "product_name": "一番赏A", "ip": "IP-A", "category": "一番赏", "quantity": 1, "paid_amount": "59.00"}},
		},
		{
			"order_id":         "PS-3",
			"module":           "吃谷机",
			"order_time":       t3.Format(time.RFC3339),
			"pay_time":         t3.Format(time.RFC3339),
			"updated_at":       t3.Format(time.RFC3339),
			"goods_amount":     "39.00",
			"total_pay_amount": "39.00",
			"buyer_id":         "raw-buyer-1",
			"is_repurchase":    false, // explicit upstream false must take precedence!
			"items":            []map[string]any{{"item_id": "I3", "product_name": "谷子", "ip": "IP-B", "category": "徽章", "quantity": 1, "paid_amount": "39.00"}},
		},
		{
			"order_id":         "PS-4",
			"module":           "小程序商城",
			"order_time":       t3.Format(time.RFC3339),
			"pay_time":         t3.Format(time.RFC3339),
			"updated_at":       t3.Format(time.RFC3339),
			"goods_amount":     "120.00",
			"total_pay_amount": "120.00",
			"buyer_id":         "raw-buyer-1",
			// non-draw module -> stays false
			"items": []map[string]any{{"item_id": "I4", "product_name": "普通手办", "ip": "IP-A", "category": "手办", "quantity": 1, "paid_amount": "120.00"}},
		},
	}
	allRefunds := []map[string]any{
		{
			"refund_id":           "RF-1",
			"order_id":            "PS-1",
			"is_refunded":         true,
			"apply_time":          t1.Add(15 * time.Minute).Format(time.RFC3339),
			"refund_finish_time":  t1.Add(20 * time.Minute).Format(time.RFC3339),
			"updated_at":          t1.Add(20 * time.Minute).Format(time.RFC3339),
			"refund_goods_amount": "59.00",
			"reason_text":         "商品质量瑕疵",
			"items":               []map[string]any{{"item_id": "I1", "product_name": "一番赏A", "ip": "IP-A", "category": "一番赏", "applied_qty": 1, "refunded_qty": 1, "refund_amount": "59.00"}},
		},
	}

	inWindow := func(tsStr, stRaw, edRaw string) bool {
		ts, err1 := time.Parse(time.RFC3339, tsStr)
		st, err2 := time.Parse(time.RFC3339, stRaw)
		ed, err3 := time.Parse(time.RFC3339, edRaw)
		if err1 != nil || err2 != nil || err3 != nil {
			return true
		}
		return !ts.Before(st) && !ts.After(ed)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		stRaw := r.URL.Query().Get("start_time")
		edRaw := r.URL.Query().Get("end_time")
		switch r.URL.Path {
		case "/internal/v1/orders":
			var matched []map[string]any
			for _, o := range allOrders {
				if inWindow(o["order_time"].(string), stRaw, edRaw) {
					matched = append(matched, o)
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code":    0,
				"success": true,
				"data": map[string]any{
					"total":    len(matched),
					"has_more": false,
					"items":    matched,
				},
			})
		case "/internal/v1/refunds":
			var matched []map[string]any
			for _, rf := range allRefunds {
				if inWindow(rf["apply_time"].(string), stRaw, edRaw) {
					matched = append(matched, rf)
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code":    0,
				"success": true,
				"data": map[string]any{
					"total":    len(matched),
					"has_more": false,
					"items":    matched,
				},
			})
		default:
			detailHits.Add(1)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cli := private_site.NewClient(private_site.Config{
		BaseURL:    srv.URL,
		APIToken:   "tok-1",
		QPSLimit:   -1,
		HTTPClient: srv.Client(),
	})
	conn := NewPrivateSiteConnector(cli)
	repo := newMemRepo()
	syncer := NewSyncer(conn, repo, nil)

	sum, err := syncer.RunBackfill(context.Background(), "default", t1.Add(-time.Hour), t3.Add(time.Hour))
	if err != nil {
		t.Fatalf("RunBackfill failed: %v", err)
	}
	if sum.OrdersSynced != 4 || sum.RefundSynced != 1 {
		t.Fatalf("unexpected counts: %+v", sum)
	}
	if detailHits.Load() != 0 {
		t.Fatalf("expected 0 extra detail HTTP calls with embedded list cache, got %d", detailHits.Load())
	}

	ps1 := repo.orders["private_site:PS-1"]
	ps2 := repo.orders["private_site:PS-2"]
	ps3 := repo.orders["private_site:PS-3"]
	ps4 := repo.orders["private_site:PS-4"]

	if ps1.BuyerKey == "" || ps1.BuyerKey == "raw-buyer-1" || ps1.BuyerKey != HashBuyerKey(ChannelPrivateSite, "raw-buyer-1") {
		t.Fatalf("buyer_key must be deterministically hashed, got %q", ps1.BuyerKey)
	}
	if ps1.IsRepurchase {
		t.Fatalf("PS-1 (first draw order) must have is_repurchase=false")
	}
	if !ps2.IsRepurchase {
		t.Fatalf("PS-2 (second draw order, omitted is_repurchase) must derive is_repurchase=true")
	}
	if ps3.IsRepurchase {
		t.Fatalf("PS-3 (explicit upstream is_repurchase=false) must honor false")
	}
	if ps4.IsRepurchase {
		t.Fatalf("PS-4 (non-draw module 小程序商城) must keep is_repurchase=false")
	}

	rf1 := repo.refunds["private_site:RF-1"]
	if rf1 == nil || rf1.DelayBand != 0 || rf1.StdReason != StdReasonQualityIssue {
		t.Fatalf("unexpected normalized refund: %+v", rf1)
	}

	// Re-running backfill must be 100% idempotent on is_repurchase
	if _, err := syncer.RunBackfill(context.Background(), "default", t1.Add(-time.Hour), t3.Add(time.Hour)); err != nil {
		t.Fatalf("second backfill failed: %v", err)
	}
	if repo.orders["private_site:PS-1"].IsRepurchase || !repo.orders["private_site:PS-2"].IsRepurchase || repo.orders["private_site:PS-3"].IsRepurchase {
		t.Fatalf("re-sync broke is_repurchase idempotency: ps1=%v ps2=%v ps3=%v",
			repo.orders["private_site:PS-1"].IsRepurchase,
			repo.orders["private_site:PS-2"].IsRepurchase,
			repo.orders["private_site:PS-3"].IsRepurchase)
	}
}

func TestPrivateSiteSyncer_OutOfOrderBackfillAndPaidFlipRecomputeSiblings(t *testing.T) {
	loc := shanghai
	day1 := time.Date(2026, 12, 1, 10, 0, 0, 0, loc)
	day5 := time.Date(2026, 12, 5, 14, 0, 0, 0, loc)

	repo := newMemRepo()
	// Stub connector not invoked when exercising persistOrder directly via Syncer
	syncer := NewSyncer(NewPrivateSiteConnector(nil), repo, nil)

	buyerKey := HashBuyerKey(ChannelPrivateSite, "buyer-ooo")

	// 1. Ingest newer Day-5 draw order first -> no prior order -> is_repurchase = false
	d1 := make(map[string]struct{})
	oDay5 := &NormalizedOrder{
		Channel: ChannelPrivateSite, SellerID: "default", ExtOrderID: "O-DAY5",
		Module: DrawModuleBlindbox, OrderTime: day5, PayTime: &day5, ExtUpdatedAt: day5,
		IsPaid: true, BuyerKey: buyerKey, RawJSON: json.RawMessage(`{"order_id":"O-DAY5"}`),
	}
	if err := syncer.persistOrder(context.Background(), oDay5, d1); err != nil {
		t.Fatalf("persist O-DAY5: %v", err)
	}
	if repo.orders["private_site:O-DAY5"].IsRepurchase {
		t.Fatal("expected O-DAY5 is_repurchase=false before Day-1 backfill")
	}

	// 2. Backfill earlier Day-1 draw order later -> O-DAY5 must flip to true AND "2026-12-05" must be added to AffectedDates!
	d2 := make(map[string]struct{})
	oDay1 := &NormalizedOrder{
		Channel: ChannelPrivateSite, SellerID: "default", ExtOrderID: "O-DAY1",
		Module: DrawModuleIchiban, OrderTime: day1, PayTime: &day1, ExtUpdatedAt: day1,
		IsPaid: true, BuyerKey: buyerKey, RawJSON: json.RawMessage(`{"order_id":"O-DAY1"}`),
	}
	if err := syncer.persistOrder(context.Background(), oDay1, d2); err != nil {
		t.Fatalf("persist O-DAY1: %v", err)
	}
	if repo.orders["private_site:O-DAY1"].IsRepurchase {
		t.Fatal("expected O-DAY1 is_repurchase=false")
	}
	if !repo.orders["private_site:O-DAY5"].IsRepurchase {
		t.Fatal("expected O-DAY5 to be recomputed to is_repurchase=true after earlier Day-1 backfill")
	}
	if _, ok := d2["2026-12-05"]; !ok {
		t.Fatalf("expected sibling affected date 2026-12-05 in AffectedDates, got %v", d2)
	}

	// 3. Flip Day-1 order to unpaid -> O-DAY5 must revert to is_repurchase=false AND "2026-12-05" must be marked affected!
	d3 := make(map[string]struct{})
	oDay1Unpaid := &NormalizedOrder{
		Channel: ChannelPrivateSite, SellerID: "default", ExtOrderID: "O-DAY1",
		Module: DrawModuleIchiban, OrderTime: day1, PayTime: nil, ExtUpdatedAt: day1.Add(time.Hour),
		IsPaid: false, BuyerKey: buyerKey, RawJSON: json.RawMessage(`{"order_id":"O-DAY1","is_paid":false}`),
	}
	if err := syncer.persistOrder(context.Background(), oDay1Unpaid, d3); err != nil {
		t.Fatalf("persist O-DAY1 unpaid: %v", err)
	}
	if repo.orders["private_site:O-DAY5"].IsRepurchase {
		t.Fatal("expected O-DAY5 to revert to is_repurchase=false when Day-1 flips unpaid")
	}
	if _, ok := d3["2026-12-05"]; !ok {
		t.Fatalf("expected sibling affected date 2026-12-05 on unpaid flip, got %v", d3)
	}
}
