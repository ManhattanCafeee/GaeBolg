package xhs

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestSign(t *testing.T) {
	method := "order.getOrderList"
	appID := "app12345"
	ts := "1700000000"
	ver := "2.0"
	secret := "secretXYZ"

	raw := method + "?appId=" + appID + "&timestamp=" + ts + "&version=" + ver + secret
	expectedSum := md5.Sum([]byte(raw))
	want := hex.EncodeToString(expectedSum[:])

	got := Sign(method, appID, ts, ver, secret)
	if got != want {
		t.Fatalf("Sign() = %q, want %q", got, want)
	}
	if len(got) != 32 {
		t.Fatalf("Sign() length = %d, want 32", len(got))
	}
}

func TestClientCallSignatureAndRetry(t *testing.T) {
	fixedNow := time.Unix(1700000123, 0)
	var attempts atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", r.Method)
		}
		if ct := r.Header.Get("Content-Type"); ct != "application/json;charset=utf-8" {
			t.Errorf("Content-Type = %q", ct)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		// Verify signature excludes accessToken
		wantSign := Sign("order.getOrderDetail", "app-1", "1700000123", "2.0", "sec-1")
		if body["sign"] != wantSign {
			t.Errorf("sign = %v, want %s", body["sign"], wantSign)
		}
		if body["accessToken"] != "tok-abc" {
			t.Errorf("accessToken = %v, want tok-abc", body["accessToken"])
		}
		if body["orderId"] != "P123" {
			t.Errorf("orderId = %v, want P123", body["orderId"])
		}

		n := attempts.Add(1)
		if n == 1 {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("temporary upstream error"))
			return
		}
		if n == 2 {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"error_code":-2000500,"success":false,"error_msg":"system busy"}`))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"error_code":0,"success":true,"data":{"packageId":"P123"}}`))
	}))
	defer srv.Close()

	c := NewClient(Config{
		Gateway:        srv.URL,
		AppID:          "app-1",
		AppSecret:      "sec-1",
		QPSLimit:       -1,
		MaxRetries:     3,
		RetryBaseDelay: 5 * time.Millisecond,
		NowFunc:        func() time.Time { return fixedNow },
	})

	var out struct {
		PackageID string `json:"packageId"`
	}
	raw, err := c.Call(context.Background(), MethodOrderGetDetail, "tok-abc", map[string]any{"orderId": "P123"}, &out)
	if err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	if attempts.Load() != 3 {
		t.Fatalf("attempts = %d, want 3", attempts.Load())
	}
	if out.PackageID != "P123" {
		t.Fatalf("out.PackageID = %q, want P123", out.PackageID)
	}
	if string(raw) != `{"packageId":"P123"}` {
		t.Fatalf("raw = %s", string(raw))
	}
}

func TestClientCallNonRetryableBusinessError(t *testing.T) {
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"error_code":-2000400,"success":false,"error_msg":"invalid parameter"}`))
	}))
	defer srv.Close()

	c := NewClient(Config{
		Gateway:        srv.URL,
		AppID:          "app-1",
		AppSecret:      "sec-1",
		QPSLimit:       -1,
		MaxRetries:     3,
		RetryBaseDelay: 5 * time.Millisecond,
	})

	_, err := c.Call(context.Background(), MethodOrderGetDetail, "tok", map[string]any{"orderId": "bad"}, nil)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Code != -2000400 {
		t.Fatalf("unexpected error: %v", err)
	}
	if attempts.Load() != 1 {
		t.Fatalf("non-retryable error retried: attempts = %d, want 1", attempts.Load())
	}
}
