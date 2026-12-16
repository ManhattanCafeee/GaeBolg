package private_site

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestClientAuthHeadersAndEnvelopeUnwrap(t *testing.T) {
	t.Run("bearer auth and wrapped envelope", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if got := r.Header.Get("Authorization"); got != "Bearer secret-tok-1" {
				t.Errorf("want Authorization=Bearer secret-tok-1, got %q", got)
			}
			if r.URL.Path != "/internal/v1/orders" {
				t.Errorf("unexpected path %s", r.URL.Path)
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
				"code": 0,
				"success": true,
				"data": {
					"total": 1,
					"has_more": false,
					"items": [{
						"order_id": "PS-1001",
						"module": "一番赏",
						"order_time": "2026-12-01T10:00:00+08:00",
						"pay_time": 1796090460000,
						"updated_at": "2026-12-01 10:02:00",
						"goods_amount": "198.00",
						"shipping_fee": 0,
						"total_pay_amount": 198,
						"buyer_id": "uid-42",
						"is_repurchase": true,
						"items": [{"item_id":"sku-1","product_name":"盲盒A","quantity":"2","paid_amount":"198.00"}]
					}]
				}
			}`))
		}))
		defer srv.Close()

		c := NewClient(Config{
			BaseURL:    srv.URL,
			APIToken:   "secret-tok-1",
			QPSLimit:   -1,
			HTTPClient: srv.Client(),
		})
		resp, err := c.ListOrders(context.Background(), ListRequest{
			TimeType:  "created",
			StartTime: time.Date(2026, 12, 1, 0, 0, 0, 0, shanghaiLoc),
			EndTime:   time.Date(2026, 12, 1, 23, 59, 59, 0, shanghaiLoc),
			Page:      1,
			PageSize:  50,
		})
		if err != nil {
			t.Fatalf("ListOrders failed: %v", err)
		}
		orders, err := resp.DecodeOrders()
		if err != nil || len(orders) != 1 {
			t.Fatalf("DecodeOrders got (%d, %v), want 1", len(orders), err)
		}
		o := orders[0]
		if o.OrderID != "PS-1001" || o.Module != "一番赏" || o.IsRepurchase == nil || !*o.IsRepurchase {
			t.Fatalf("unexpected order decoded: %+v", o)
		}
		if o.PayTime.Time.IsZero() || o.UpdatedAt.Time.IsZero() || len(o.RawJSON) == 0 {
			t.Fatalf("expected non-zero times and RawJSON, got pay=%v upd=%v raw=%d", o.PayTime.Time, o.UpdatedAt.Time, len(o.RawJSON))
		}
		if len(o.Items) != 1 || int(o.Items[0].Quantity) != 2 || o.Items[0].PaidAmount.Value.StringFixed(2) != "198.00" {
			t.Fatalf("unexpected items: %+v", o.Items)
		}
	})

	t.Run("raw X-API-Key header and flat payload with detail endpoint", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if got := r.Header.Get("X-API-Key"); got != "raw-key-99" {
				t.Errorf("want X-API-Key=raw-key-99, got %q", got)
			}
			w.Header().Set("Content-Type", "application/json")
			switch r.URL.Path {
			case "/api/orders/PS-2002":
				_, _ = w.Write([]byte(`{"order_id":"PS-2002","module":"盲盒机","goods_amount":5900,"buyer_id":"u-9"}`))
			default:
				http.NotFound(w, r)
			}
		}))
		defer srv.Close()

		c := NewClient(Config{
			BaseURL:         srv.URL,
			AuthHeader:      "X-API-Key",
			AuthScheme:      "",
			APIToken:        "raw-key-99",
			OrderDetailPath: "/api/orders/{id}",
			AmountUnit:      AmountUnitCent,
			QPSLimit:        -1,
			HTTPClient:      srv.Client(),
		})
		ord, raw, err := c.GetOrderDetail(context.Background(), "PS-2002")
		if err != nil {
			t.Fatalf("GetOrderDetail failed: %v", err)
		}
		if ord.OrderID != "PS-2002" || ord.IsRepurchase != nil || len(raw) == 0 {
			t.Fatalf("unexpected order detail: %+v", ord)
		}
	})
}

func TestClientRetryAndNonRetryableError(t *testing.T) {
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := attempts.Add(1)
		if n < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"message":"busy"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"items":[],"has_more":false,"total":0}`))
	}))
	defer srv.Close()

	c := NewClient(Config{
		BaseURL:        srv.URL,
		APIToken:       "tok",
		QPSLimit:       -1,
		MaxRetries:     3,
		RetryBaseDelay: 5 * time.Millisecond,
		HTTPClient:     srv.Client(),
	})
	if _, err := c.ListRefunds(context.Background(), ListRequest{StartTime: time.Now().Add(-time.Hour), EndTime: time.Now()}); err != nil {
		t.Fatalf("expected retry success, got %v", err)
	}
	if attempts.Load() != 3 {
		t.Fatalf("expected 3 attempts, got %d", attempts.Load())
	}

	// 401 unauthorized must NOT retry
	var authAttempts atomic.Int32
	srv401 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authAttempts.Add(1)
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"code":401,"message":"invalid token"}`))
	}))
	defer srv401.Close()

	c2 := NewClient(Config{
		BaseURL:        srv401.URL,
		APIToken:       "bad",
		QPSLimit:       -1,
		MaxRetries:     3,
		RetryBaseDelay: 5 * time.Millisecond,
		HTTPClient:     srv401.Client(),
	})
	_, err := c2.ListOrders(context.Background(), ListRequest{StartTime: time.Now().Add(-time.Hour), EndTime: time.Now()})
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.HTTPStatus != 401 {
		t.Fatalf("expected 401 APIError, got %v", err)
	}
	if authAttempts.Load() != 1 {
		t.Fatalf("expected no retry on 401, got %d attempts", authAttempts.Load())
	}
}
