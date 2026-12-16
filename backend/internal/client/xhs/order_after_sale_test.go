package xhs

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestGetOrderListDualFieldAndWindowGuard(t *testing.T) {
	t.Run("window validation rejects >24h for timeType=1 and >30m for timeType=2", func(t *testing.T) {
		c := NewClient(Config{AppID: "a", AppSecret: "s", QPSLimit: -1})
		now := time.Now()
		if _, err := c.GetOrderList(context.Background(), "tok", GetOrderListReq{
			StartTime: now.Add(-25 * time.Hour),
			EndTime:   now,
			TimeType:  TimeTypeCreated,
		}); err == nil {
			t.Fatal("expected error for >24h timeType=1 window")
		}
		if _, err := c.GetOrderList(context.Background(), "tok", GetOrderListReq{
			StartTime: now.Add(-31 * time.Minute),
			EndTime:   now,
			TimeType:  TimeTypeUpdated,
		}); err == nil {
			t.Fatal("expected error for >30m timeType=2 window")
		}
	})

	t.Run("decodes both orderList and packageList responses", func(t *testing.T) {
		var resp1 GetOrderListResp
		if err := json.Unmarshal([]byte(`{"total":1,"pageNo":1,"pageSize":50,"maxPageNo":1,"orderList":[{"packageId":"P1"}]}`), &resp1); err != nil {
			t.Fatalf("unmarshal orderList: %v", err)
		}
		if len(resp1.OrderList) != 1 || resp1.OrderList[0].PackageID != "P1" {
			t.Fatalf("unexpected resp1: %+v", resp1)
		}

		var resp2 GetOrderListResp
		if err := json.Unmarshal([]byte(`{"total":1,"pageNo":1,"pageSize":50,"maxPageNo":1,"packageList":[{"packageId":"P2"}]}`), &resp2); err != nil {
			t.Fatalf("unmarshal packageList: %v", err)
		}
		if len(resp2.OrderList) != 1 || resp2.OrderList[0].PackageID != "P2" {
			t.Fatalf("unexpected resp2: %+v", resp2)
		}
	})
}

func TestAfterSaleQuirksHaxNextTimeUnitAndJsonNumber(t *testing.T) {
	start := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	end := start.Add(20 * time.Minute)

	var seenStartTime float64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch body["method"] {
		case MethodAfterSaleList:
			seenStartTime = body["startTime"].(float64)
			_, _ = w.Write([]byte(`{
				"error_code": 0,
				"success": true,
				"data": {
					"total": 0,
					"pageNo": 1,
					"pageSize": 50,
					"maxPageNo": 2,
					"haxNext": true,
					"simpleAfterSaleList": [
						{"returnsId":"R001","returnType":"4","packageId":"P001","refundStatus":2,"refunded":true}
					]
				}
			}`))
		case MethodAfterSaleDetail:
			_, _ = w.Write([]byte(`{
				"error_code": 0,
				"success": true,
				"data": {
					"returnsId": "R001",
					"returnType": 4,
					"reasonId": "101",
					"reason": "不想要了",
					"status": 4,
					"orderId": "P001",
					"createdAt": 1700000100000,
					"refundTime": 1700000500000,
					"updatedAt": 1700000500000,
					"refunded": true,
					"refundStatus": 2,
					"refundFee": 59.90,
					"skus": [
						{"itemId":"I1","skucode":"SKU1","itemName":"Blind Box","appliedCount":1,"refundedCount":1,"returnPrice":59.90}
					]
				}
			}`))
		}
	}))
	defer srv.Close()

	// Default ms time unit
	cMS := NewClient(Config{
		Gateway:           srv.URL,
		AppID:             "a",
		AppSecret:         "s",
		QPSLimit:          -1,
		AfterSaleTimeUnit: TimeUnitMS,
	})
	listResp, err := cMS.ListAfterSales(context.Background(), "tok", ListAfterSaleReq{
		StartTime:  start,
		EndTime:    end,
		TimeType:   TimeTypeUpdated,
		UseHasNext: true,
	})
	if err != nil {
		t.Fatalf("ListAfterSales(ms) error = %v", err)
	}
	if int64(seenStartTime) != start.UnixMilli() {
		t.Fatalf("startTime(ms) = %.0f, want %d", seenStartTime, start.UnixMilli())
	}
	if !listResp.HasNext {
		t.Fatal("expected HasNext=true from haxNext typo field")
	}
	if len(listResp.SimpleAfterSaleList) != 1 || int(listResp.SimpleAfterSaleList[0].ReturnType) != 4 {
		t.Fatalf("unexpected simpleAfterSaleList: %+v", listResp.SimpleAfterSaleList)
	}

	// Switch to seconds time unit
	cSec := NewClient(Config{
		Gateway:           srv.URL,
		AppID:             "a",
		AppSecret:         "s",
		QPSLimit:          -1,
		AfterSaleTimeUnit: TimeUnitS,
	})
	if _, err := cSec.ListAfterSales(context.Background(), "tok", ListAfterSaleReq{
		StartTime: start,
		EndTime:   end,
		TimeType:  TimeTypeUpdated,
	}); err != nil {
		t.Fatalf("ListAfterSales(s) error = %v", err)
	}
	if int64(seenStartTime) != start.Unix() {
		t.Fatalf("startTime(s) = %.0f, want %d", seenStartTime, start.Unix())
	}

	// Detail decoding with fractional json.Number
	detail, raw, err := cMS.GetAfterSaleDetail(context.Background(), "tok", "R001")
	if err != nil {
		t.Fatalf("GetAfterSaleDetail error = %v", err)
	}
	if detail.RefundFee.String() != "59.90" {
		t.Fatalf("RefundFee = %q, want 59.90", detail.RefundFee.String())
	}
	if len(detail.Skus) != 1 || detail.Skus[0].SkuCode != "SKU1" || detail.Skus[0].ReturnPrice.String() != "59.90" {
		t.Fatalf("unexpected skus: %+v", detail.Skus)
	}
	if len(raw) == 0 {
		t.Fatal("expected non-empty raw JSON")
	}
}
