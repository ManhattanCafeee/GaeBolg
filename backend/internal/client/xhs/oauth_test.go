package xhs

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type memTokenStore struct {
	mu      sync.Mutex
	records map[string]*TokenRecord
}

func newMemTokenStore() *memTokenStore {
	return &memTokenStore{records: make(map[string]*TokenRecord)}
}

func (m *memTokenStore) GetToken(_ context.Context, sellerID string) (*TokenRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.records[sellerID]
	if !ok {
		return nil, ErrTokenNotFound
	}
	cp := *r
	return &cp, nil
}

func (m *memTokenStore) SaveToken(_ context.Context, rec *TokenRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := *rec
	m.records[rec.SellerID] = &cp
	return nil
}

func (m *memTokenStore) MarkStatus(_ context.Context, sellerID, status, _ string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if r, ok := m.records[sellerID]; ok {
		r.Status = status
	}
	return nil
}

func (m *memTokenStore) ListActiveTokens(_ context.Context) ([]TokenRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []TokenRecord
	for _, r := range m.records {
		if r.Status == "active" {
			out = append(out, *r)
		}
	}
	return out, nil
}

type memLocker struct {
	mu    sync.Mutex
	locks map[string]bool
}

func newMemLocker() *memLocker {
	return &memLocker{locks: make(map[string]bool)}
}

func (l *memLocker) TryLock(_ context.Context, key string, _ time.Duration) (func(context.Context) error, bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.locks[key] {
		return nil, false, nil
	}
	l.locks[key] = true
	return func(context.Context) error {
		l.mu.Lock()
		defer l.mu.Unlock()
		delete(l.locks, key)
		return nil
	}, true, nil
}

func TestTokenManagerExchangeAnd30MinRefreshRule(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	var refreshCalls atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch body["method"] {
		case MethodGetAccessToken:
			resp := map[string]any{
				"error_code": 0,
				"success":    true,
				"data": map[string]any{
					"accessToken":           "at-initial",
					"accessTokenExpiresAt":  now.Add(7 * 24 * time.Hour).UnixMilli(),
					"refreshToken":          "rt-initial",
					"refreshTokenExpiresAt": now.Add(14 * 24 * time.Hour).UnixMilli(),
					"sellerId":              "seller-001",
					"sellerName":            "Test Shop",
				},
			}
			_ = json.NewEncoder(w).Encode(resp)
		case MethodRefreshToken:
			refreshCalls.Add(1)
			// Simulate small network delay so concurrent callers hit lock contention
			time.Sleep(30 * time.Millisecond)
			resp := map[string]any{
				"error_code": 0,
				"success":    true,
				"data": map[string]any{
					"accessToken":           "at-refreshed",
					"accessTokenExpiresAt":  now.Add(7*24*time.Hour + time.Hour).UnixMilli(),
					"refreshToken":          "rt-refreshed",
					"refreshTokenExpiresAt": now.Add(14*24*time.Hour + time.Hour).UnixMilli(),
					"sellerId":              "seller-001",
					"sellerName":            "Test Shop",
				},
			}
			_ = json.NewEncoder(w).Encode(resp)
		default:
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer srv.Close()

	var curNowMu sync.Mutex
	curNow := now
	getNow := func() time.Time {
		curNowMu.Lock()
		defer curNowMu.Unlock()
		return curNow
	}

	client := NewClient(Config{
		Gateway:   srv.URL,
		AppID:     "app-1",
		AppSecret: "sec-1",
		QPSLimit:  -1,
		NowFunc:   getNow,
	})
	store := newMemTokenStore()
	locker := newMemLocker()
	tm := NewTokenManager(client, store, locker)

	// 1. Exchange code -> token
	rec, err := tm.ExchangeAndSave(context.Background(), "code-abc")
	if err != nil {
		t.Fatalf("ExchangeAndSave failed: %v", err)
	}
	if rec.SellerID != "seller-001" || rec.AccessToken != "at-initial" {
		t.Fatalf("unexpected exchanged record: %+v", rec)
	}

	// 2. Remaining > 30min -> must NOT refresh
	tok, err := tm.GetValidAccessToken(context.Background(), "seller-001")
	if err != nil || tok != "at-initial" {
		t.Fatalf("GetValidAccessToken = (%q, %v), want (at-initial, nil)", tok, err)
	}
	if refreshCalls.Load() != 0 {
		t.Fatalf("expected 0 refresh calls when >30m remaining, got %d", refreshCalls.Load())
	}

	// 3. Advance clock so remaining == 20min (<= 30min); fire 5 concurrent callers -> only 1 refresh call
	curNowMu.Lock()
	curNow = rec.AccessTokenExpiresAt.Add(-20 * time.Minute)
	curNowMu.Unlock()

	var wg sync.WaitGroup
	errs := make(chan error, 5)
	toks := make(chan string, 5)
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			tk, e := tm.GetValidAccessToken(context.Background(), "seller-001")
			if e != nil {
				errs <- e
				return
			}
			toks <- tk
		}()
	}
	wg.Wait()
	close(errs)
	close(toks)
	for e := range errs {
		t.Fatalf("concurrent GetValidAccessToken failed: %v", e)
	}
	for tk := range toks {
		if tk != "at-refreshed" {
			t.Fatalf("got token %q, want at-refreshed", tk)
		}
	}
	if refreshCalls.Load() != 1 {
		t.Fatalf("expected exactly 1 refresh call under distributed lock, got %d", refreshCalls.Load())
	}
}

func TestTokenManagerRefreshTokenExpiredMarksStatus(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	client := NewClient(Config{
		Gateway:   "http://127.0.0.1:1", // must not be called
		AppID:     "app-1",
		AppSecret: "sec-1",
		QPSLimit:  -1,
		NowFunc:   func() time.Time { return now },
	})
	store := newMemTokenStore()
	_ = store.SaveToken(context.Background(), &TokenRecord{
		SellerID:              "seller-exp",
		AccessToken:           "old-at",
		AccessTokenExpiresAt:  now.Add(-time.Hour),
		RefreshToken:          "old-rt",
		RefreshTokenExpiresAt: now.Add(-time.Minute),
		Status:                "active",
	})
	tm := NewTokenManager(client, store, nil)

	_, err := tm.GetValidAccessToken(context.Background(), "seller-exp")
	if !errors.Is(err, ErrRefreshTokenExpired) {
		t.Fatalf("expected ErrRefreshTokenExpired, got: %v", err)
	}
	stored, _ := store.GetToken(context.Background(), "seller-exp")
	if stored.Status != "expired" {
		t.Fatalf("expected stored status=expired, got %q", stored.Status)
	}
}

func TestBuildAuthURL(t *testing.T) {
	prodURL, err := BuildAuthURL(DefaultGateway, "app-123", "https://example.org/cb", "st-1")
	if err != nil {
		t.Fatalf("BuildAuthURL prod failed: %v", err)
	}
	if !strings.HasPrefix(prodURL, DefaultAuthBaseURL+"?") ||
		!strings.Contains(prodURL, "appId=app-123") ||
		!strings.Contains(prodURL, "redirectUri=https%3A%2F%2Fexample.org%2Fcb") ||
		!strings.Contains(prodURL, "state=st-1") {
		t.Fatalf("unexpected prod auth url: %s", prodURL)
	}

	sitURL, err := BuildAuthURL("http://ark.sit.xiaohongshu.com/ark/open_api/v3/common_controller", "app-123", "https://example.org/cb", "")
	if err != nil {
		t.Fatalf("BuildAuthURL sandbox failed: %v", err)
	}
	if !strings.HasPrefix(sitURL, SandboxAuthBaseURL+"?") ||
		!strings.Contains(sitURL, "redirectUri=https%3A%2F%2Fexample.org%2Fcb") ||
		strings.Contains(sitURL, "state=") {
		t.Fatalf("unexpected sandbox auth url: %s", sitURL)
	}

	if _, err := BuildAuthURL(DefaultGateway, "", "https://example.org/cb", ""); err == nil {
		t.Fatal("expected error for empty appID")
	}
	if _, err := BuildAuthURL(DefaultGateway, "app-123", "", ""); err == nil {
		t.Fatal("expected error for empty redirectURI")
	}
}
