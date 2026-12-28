package open

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/auth"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/db"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/service/revenue"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/srv/internal"

	"github.com/gofiber/fiber/v3"
	"github.com/natholdallas/natools4go/fext"
	"github.com/shopspring/decimal"
)

const testEncKey = "test-openapi-secret-enc-key-123456"

// --- In-memory fakes for offline testing ---

type fakeClientStore struct {
	mu      sync.Mutex
	clients map[string]*ClientRecord
}

func (s *fakeClientStore) GetByAppKey(_ context.Context, appKey string) (*ClientRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.clients[appKey]
	if !ok {
		return nil, ErrClientNotFound
	}
	cp := *rec
	return &cp, nil
}

type fakeNonceStore struct {
	mu   sync.Mutex
	seen map[string]time.Duration
	err  error
}

func newFakeNonceStore() *fakeNonceStore {
	return &fakeNonceStore{seen: make(map[string]time.Duration)}
}

func (s *fakeNonceStore) CheckAndMark(_ context.Context, appKey, nonce string, ttl time.Duration) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return false, s.err
	}
	k := appKey + ":" + nonce
	if _, exists := s.seen[k]; exists {
		return false, nil
	}
	s.seen[k] = ttl
	return true, nil
}

type fakeRateLimiter struct {
	mu     sync.Mutex
	counts map[string]int
}

func newFakeRateLimiter() *fakeRateLimiter {
	return &fakeRateLimiter{counts: make(map[string]int)}
}

func (r *fakeRateLimiter) Allow(_ context.Context, appKey string, limitRPM int, now time.Time) (bool, int, int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	bucket := now.Unix() / 60
	reset := (bucket + 1) * 60
	key := fmt.Sprintf("%s:%d", appKey, bucket)
	r.counts[key]++
	cnt := r.counts[key]
	if cnt > limitRPM {
		return false, 0, reset, nil
	}
	return true, limitRPM - cnt, reset, nil
}

type fakeRevenueRepo struct {
	dwsRows     []revenue.DwsRow
	targets     []revenue.MonthlyTargetRow
	settlements []revenue.MonthlySettlementRow
	inventories []revenue.InventorySnapshotRow
	refundFacts []revenue.RefundAnalysisFactRow
	lastQuery   revenue.DwsQuery
	lastFilter  []string
}

func openFakeEffectiveProfitDate(r revenue.DwsRow) string {
	if r.ProfitDate != "" {
		return r.ProfitDate
	}
	if r.IsPresale || r.DrawKind == revenue.DrawKindOfficial {
		return ""
	}
	return r.BizDate
}

func (f *fakeRevenueRepo) ListDwsRows(_ context.Context, q revenue.DwsQuery) ([]revenue.DwsRow, error) {
	f.lastQuery = q
	var out []revenue.DwsRow
	for _, r := range f.dwsRows {
		inBiz := r.BizDate >= q.StartDate && r.BizDate <= q.EndDate
		pDate := openFakeEffectiveProfitDate(r)
		inProfit := !r.IsPresale && pDate != "" && pDate >= q.StartDate && pDate <= q.EndDate
		if !inBiz && !inProfit {
			continue
		}
		if q.Stage != "" && q.Stage != revenue.StageAll && r.Stage != q.Stage {
			continue
		}
		if len(q.Channels) > 0 && !slices.Contains(q.Channels, r.Channel) {
			continue
		}
		if len(q.Modules) > 0 && !slices.Contains(q.Modules, r.Module) {
			continue
		}
		if len(q.IPs) > 0 && !slices.Contains(q.IPs, r.IP) {
			continue
		}
		if len(q.Categories) > 0 && !slices.Contains(q.Categories, r.Category) {
			continue
		}
		if q.CleanMode {
			if r.IsPresale || (r.DrawKind == revenue.DrawKindOfficial && (pDate == "" || pDate > q.EndDate)) {
				continue
			}
		}
		out = append(out, r)
	}
	return out, nil
}

func (f *fakeRevenueRepo) ListOfficialDrawWaitingRows(_ context.Context, q revenue.DwsQuery) ([]revenue.DwsRow, error) {
	var out []revenue.DwsRow
	for _, r := range f.dwsRows {
		if r.DrawKind != revenue.DrawKindOfficial || r.BizDate > q.EndDate {
			continue
		}
		if r.ProfitDate != "" && r.ProfitDate <= q.EndDate {
			continue
		}
		if q.Stage != "" && q.Stage != revenue.StageAll && r.Stage != q.Stage {
			continue
		}
		if len(q.Channels) > 0 && !slices.Contains(q.Channels, r.Channel) {
			continue
		}
		if len(q.Modules) > 0 && !slices.Contains(q.Modules, r.Module) {
			continue
		}
		if len(q.IPs) > 0 && !slices.Contains(q.IPs, r.IP) {
			continue
		}
		if len(q.Categories) > 0 && !slices.Contains(q.Categories, r.Category) {
			continue
		}
		out = append(out, r)
	}
	return out, nil
}

func (f *fakeRevenueRepo) CountPaidOrders(_ context.Context, _ revenue.CountQuery) (map[string]int, error) {
	return map[string]int{"": 12, "xhs": 12}, nil
}

func (f *fakeRevenueRepo) CountRefundOrders(_ context.Context, _ revenue.CountQuery) (map[string]int, error) {
	return map[string]int{"": 2, "xhs": 2}, nil
}

func (f *fakeRevenueRepo) CountEventOrders(ctx context.Context, q revenue.CountQuery) (map[string]revenue.EventOrderStats, error) {
	rows, _ := f.ListDwsRows(ctx, revenue.DwsQuery{
		StartDate: q.StartDate, EndDate: q.EndDate, Stage: q.Stage,
		Channels: q.Channels, Modules: q.Modules, IPs: q.IPs, Categories: q.Categories,
		CleanMode: q.CleanMode,
	})
	out := make(map[string]revenue.EventOrderStats)
	for _, r := range rows {
		if r.BizDate < q.StartDate || r.BizDate > q.EndDate {
			continue
		}
		k := ""
		switch q.GroupBy {
		case "date":
			k = r.BizDate
		case revenue.DimChannel:
			k = r.Channel
		case revenue.DimModule:
			k = r.Module
		case revenue.DimIP:
			k = r.IP
		case revenue.DimCategory:
			k = r.Category
		}
		st := out[k]
		st.TotalOrders += r.PaidOrders
		st.PaidOrders += r.PaidOrders
		st.ShippedOrders += r.ConfirmedOrders
		st.ShippingPackages += r.ConfirmedOrders
		st.ConfirmedOrders += r.ConfirmedOrders
		if r.Channel == revenue.ChannelXHS {
			st.XhsRefundOrders += r.RefundOrders
		}
		out[k] = st
	}
	return out, nil
}

func (f *fakeRevenueRepo) ListInventorySnapshots(_ context.Context, q revenue.InventoryQuery) ([]revenue.InventorySnapshotRow, error) {
	var filtered []revenue.InventorySnapshotRow
	for _, r := range f.inventories {
		if len(q.Channels) > 0 && !slices.Contains(q.Channels, r.Channel) {
			continue
		}
		if len(q.IPs) > 0 && !slices.Contains(q.IPs, r.IP) {
			continue
		}
		if len(q.Categories) > 0 && !slices.Contains(q.Categories, r.Category) {
			continue
		}
		if q.LatestOnly {
			if q.EndDate != "" && r.SnapshotDate > q.EndDate {
				continue
			}
		} else {
			if q.StartDate != "" && r.SnapshotDate < q.StartDate {
				continue
			}
			if q.EndDate != "" && r.SnapshotDate > q.EndDate {
				continue
			}
		}
		filtered = append(filtered, r)
	}
	if !q.LatestOnly || len(filtered) == 0 {
		return filtered, nil
	}
	maxD := make(map[string]string)
	for _, r := range filtered {
		k := r.Channel + "|" + r.SellerID
		if r.SnapshotDate > maxD[k] {
			maxD[k] = r.SnapshotDate
		}
	}
	var out []revenue.InventorySnapshotRow
	for _, r := range filtered {
		if r.SnapshotDate == maxD[r.Channel+"|"+r.SellerID] {
			out = append(out, r)
		}
	}
	return out, nil
}

func (f *fakeRevenueRepo) CountDrawOrders(_ context.Context, q revenue.CountQuery) (map[string]revenue.DrawOrderCount, error) {
	out := make(map[string]revenue.DrawOrderCount)
	for _, r := range f.dwsRows {
		if r.BizDate < q.StartDate || r.BizDate > q.EndDate {
			continue
		}
		if q.Stage != "" && q.Stage != revenue.StageAll && r.Stage != q.Stage {
			continue
		}
		if len(q.Channels) > 0 && !slices.Contains(q.Channels, r.Channel) {
			continue
		}
		if len(q.Modules) > 0 && !slices.Contains(q.Modules, r.Module) {
			continue
		}
		if len(q.IPs) > 0 && !slices.Contains(q.IPs, r.IP) {
			continue
		}
		if len(q.Categories) > 0 && !slices.Contains(q.Categories, r.Category) {
			continue
		}
		if !revenue.IsDrawModule(r.Module) {
			continue
		}
		if q.CleanMode {
			pDate := openFakeEffectiveProfitDate(r)
			if r.IsPresale || (r.DrawKind == revenue.DrawKindOfficial && (pDate == "" || pDate > q.EndDate)) {
				continue
			}
		}
		k := ""
		switch q.GroupBy {
		case "date":
			k = r.BizDate
		case revenue.DimChannel:
			k = r.Channel
		case revenue.DimModule:
			k = r.Module
		case revenue.DimIP:
			k = r.IP
		case revenue.DimCategory:
			k = r.Category
		}
		c := out[k]
		c.PaidOrders += r.PaidOrders
		c.RepurchaseOrders += r.RepurchaseOrders
		out[k] = c
	}
	return out, nil
}

func (f *fakeRevenueRepo) CountPresaleOrders(_ context.Context, q revenue.CountQuery) (revenue.PresaleOrderCount, error) {
	var res revenue.PresaleOrderCount
	for _, r := range f.dwsRows {
		if r.BizDate < q.StartDate || r.BizDate > q.EndDate || !r.IsPresale {
			continue
		}
		if q.Stage != "" && q.Stage != revenue.StageAll && r.Stage != q.Stage {
			continue
		}
		if len(q.Channels) > 0 && !slices.Contains(q.Channels, r.Channel) {
			continue
		}
		if len(q.Modules) > 0 && !slices.Contains(q.Modules, r.Module) {
			continue
		}
		if len(q.IPs) > 0 && !slices.Contains(q.IPs, r.IP) {
			continue
		}
		if len(q.Categories) > 0 && !slices.Contains(q.Categories, r.Category) {
			continue
		}
		res.PaidOrders += r.PrePaidOrders
		res.ConfirmedOrders += r.PreConfirmedOrders
	}
	return res, nil
}

func (f *fakeRevenueRepo) ListRefundAnalysisRows(_ context.Context, _ revenue.DwsQuery) ([]revenue.RefundAnalysisFactRow, error) {
	return f.refundFacts, nil
}

func (f *fakeRevenueRepo) ListMonthlyTargets(_ context.Context, _, _ string, _ []string) ([]revenue.MonthlyTargetRow, error) {
	return f.targets, nil
}

func (f *fakeRevenueRepo) ListMonthlySettlements(_ context.Context, _, _ string, _ []string) ([]revenue.MonthlySettlementRow, error) {
	return f.settlements, nil
}

func (f *fakeRevenueRepo) GetFilterOptions(_ context.Context, allowedChannels []string) (*revenue.FiltersOut, error) {
	f.lastFilter = append([]string(nil), allowedChannels...)
	return &revenue.FiltersOut{
		Channels:   allowedChannels,
		Modules:    []string{"小红书现货商城"},
		IPs:        []string{"原神"},
		Categories: []string{"手办"},
		Stages:     []string{"all", "before", "after"},
		MinDate:    "2026-12-01",
		MaxDate:    "2026-12-07",
	}, nil
}

type fakeSyncReader struct {
	orders  []SyncOrderOut
	refunds []SyncRefundOut
	lastQ   SyncQuery
}

func (r *fakeSyncReader) ListOrders(_ context.Context, q SyncQuery) ([]SyncOrderOut, bool, *syncCursor, error) {
	r.lastQ = q
	var filtered []SyncOrderOut
	for _, o := range r.orders {
		if len(q.Channels) > 0 && !slices.Contains(q.Channels, o.Channel) {
			continue
		}
		if q.Cursor != nil {
			if o.ExtUpdatedAt.Before(q.Cursor.TS) || (o.ExtUpdatedAt.Equal(q.Cursor.TS) && o.ID <= q.Cursor.ID) {
				continue
			}
		} else if q.UpdatedAfter != nil && o.ExtUpdatedAt.Before(*q.UpdatedAfter) {
			continue
		}
		filtered = append(filtered, o)
	}
	hasMore := len(filtered) > q.Limit
	if hasMore {
		filtered = filtered[:q.Limit]
	}
	var next *syncCursor
	if hasMore && len(filtered) > 0 {
		last := filtered[len(filtered)-1]
		next = &syncCursor{TS: last.ExtUpdatedAt, ID: last.ID}
	}
	return filtered, hasMore, next, nil
}

func (r *fakeSyncReader) ListRefunds(_ context.Context, q SyncQuery) ([]SyncRefundOut, bool, *syncCursor, error) {
	r.lastQ = q
	var filtered []SyncRefundOut
	for _, rf := range r.refunds {
		if len(q.Channels) > 0 && !slices.Contains(q.Channels, rf.Channel) {
			continue
		}
		if q.Cursor != nil {
			if rf.ExtUpdatedAt.Before(q.Cursor.TS) || (rf.ExtUpdatedAt.Equal(q.Cursor.TS) && rf.ID <= q.Cursor.ID) {
				continue
			}
		} else if q.UpdatedAfter != nil && rf.ExtUpdatedAt.Before(*q.UpdatedAfter) {
			continue
		}
		filtered = append(filtered, rf)
	}
	hasMore := len(filtered) > q.Limit
	if hasMore {
		filtered = filtered[:q.Limit]
	}
	var next *syncCursor
	if hasMore && len(filtered) > 0 {
		last := filtered[len(filtered)-1]
		next = &syncCursor{TS: last.ExtUpdatedAt, ID: last.ID}
	}
	return filtered, hasMore, next, nil
}

// --- Test harness ---

type testEnv struct {
	app      *fiber.App
	cfg      RuntimeConfig
	clients  *fakeClientStore
	nonces   *fakeNonceStore
	limiter  *fakeRateLimiter
	revRepo  *fakeRevenueRepo
	syncRepo *fakeSyncReader
	now      time.Time
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, revenue.ShanghaiLocation())

	encSecret, err := auth.EncryptString("sk_secret_full", auth.DeriveKey(testEncKey))
	if err != nil {
		t.Fatalf("encrypt secret: %v", err)
	}
	encLimited, err := auth.EncryptString("sk_secret_revonly", auth.DeriveKey(testEncKey))
	if err != nil {
		t.Fatalf("encrypt secret: %v", err)
	}
	encDisabled, err := auth.EncryptString("sk_secret_disabled", auth.DeriveKey(testEncKey))
	if err != nil {
		t.Fatalf("encrypt secret: %v", err)
	}
	encSyncOnly, err := auth.EncryptString("sk_secret_synconly", auth.DeriveKey(testEncKey))
	if err != nil {
		t.Fatalf("encrypt secret: %v", err)
	}

	env := &testEnv{
		cfg: RuntimeConfig{
			Enabled:             true,
			TimestampSkewSec:    300,
			DefaultRateLimitRPM: 120,
			SecretEncKey:        testEncKey,
		},
		clients: &fakeClientStore{
			clients: map[string]*ClientRecord{
				"ak_full": {
					ID:              1,
					Name:            "Full Client",
					AppKey:          "ak_full",
					AppSecretEnc:    encSecret,
					AllowedChannels: []string{"xhs"},
					AllowedScopes:   []string{db.OpenScopeRevenueRead, db.OpenScopeSyncOrders, db.OpenScopeSyncRefunds},
					RateLimitRPM:    100,
					Status:          db.OpenAPIClientStatusActive,
				},
				"ak_revonly": {
					ID:              2,
					Name:            "Rev Only",
					AppKey:          "ak_revonly",
					AppSecretEnc:    encLimited,
					AllowedChannels: []string{"xhs"},
					AllowedScopes:   []string{db.OpenScopeRevenueRead},
					RateLimitRPM:    2,
					Status:          db.OpenAPIClientStatusActive,
				},
				"ak_disabled": {
					ID:              3,
					Name:            "Disabled",
					AppKey:          "ak_disabled",
					AppSecretEnc:    encDisabled,
					AllowedChannels: []string{"xhs"},
					AllowedScopes:   []string{db.OpenScopeRevenueRead},
					RateLimitRPM:    60,
					Status:          db.OpenAPIClientStatusDisabled,
				},
				"ak_synconly": {
					ID:              4,
					Name:            "Sync Orders Only",
					AppKey:          "ak_synconly",
					AppSecretEnc:    encSyncOnly,
					AllowedChannels: []string{"xhs"},
					AllowedScopes:   []string{db.OpenScopeSyncOrders},
					RateLimitRPM:    60,
					Status:          db.OpenAPIClientStatusActive,
				},
			},
		},
		nonces:  newFakeNonceStore(),
		limiter: newFakeRateLimiter(),
		revRepo: &fakeRevenueRepo{
			dwsRows: []revenue.DwsRow{
				{
					BizDate:       "2026-12-01",
					Channel:       "xhs",
					Stage:         "before",
					Module:        "小红书现货商城",
					IP:            "原神",
					Category:      "手办",
					ProductKey:    "item-1",
					ProductName:   "限定手办",
					PaidOrders:    12,
					UnitsSold:     12,
					Revenue:       decimal.NewFromInt(1200),
					RefundOrders:  2,
					RefundUnits:   2,
					RefundAmount:  decimal.NewFromInt(200),
					ServiceFeeEst: decimal.NewFromInt(60),
				},
			},
			targets: []revenue.MonthlyTargetRow{
				{Month: "2026-12", Channel: "xhs", TargetAmount: decimal.NewFromInt(31000), Source: "manual"},
			},
			refundFacts: []revenue.RefundAnalysisFactRow{
				{Channel: "xhs", ExtRefundID: "r1", ExtOrderID: "o1", DelayBand: 0, StdReason: db.StdReasonQualityIssue, IsControllable: true, RefundGoodsAmount: decimal.NewFromInt(200)},
			},
		},
		syncRepo: &fakeSyncReader{
			orders: []SyncOrderOut{
				{ID: 1, Channel: "xhs", ExtOrderID: "P1", ExtUpdatedAt: now.Add(-2 * time.Hour), GoodsAmount: decimal.NewFromInt(100), Items: []SyncOrderItemOut{{ExtItemID: "I1", Quantity: 1, PaidAmount: decimal.NewFromInt(100)}}},
				{ID: 2, Channel: "xhs", ExtOrderID: "P2", ExtUpdatedAt: now.Add(-2 * time.Hour), GoodsAmount: decimal.NewFromInt(200), Items: []SyncOrderItemOut{{ExtItemID: "I2", Quantity: 2, PaidAmount: decimal.NewFromInt(200)}}},
				{ID: 3, Channel: "xhs", ExtOrderID: "P3", ExtUpdatedAt: now.Add(-1 * time.Hour), GoodsAmount: decimal.NewFromInt(300), Items: []SyncOrderItemOut{{ExtItemID: "I3", Quantity: 3, PaidAmount: decimal.NewFromInt(300)}}},
			},
			refunds: []SyncRefundOut{
				{ID: 10, Channel: "xhs", ExtRefundID: "R1", ExtOrderID: "P1", ExtUpdatedAt: now.Add(-30 * time.Minute), RefundGoodsAmount: decimal.NewFromInt(50), StdReason: db.StdReasonDontWant, Items: []SyncRefundItemOut{}},
				{ID: 11, Channel: "xhs", ExtRefundID: "R2", ExtOrderID: "P2", ExtUpdatedAt: now.Add(-10 * time.Minute), RefundGoodsAmount: decimal.NewFromInt(80), StdReason: db.StdReasonQualityIssue, Items: []SyncRefundItemOut{}},
			},
		},
		now: now,
	}

	app := fiber.New(fiber.Config{
		ErrorHandler:       fext.ErrorHandler,
		ProxyHeader:        "X-Real-IP",
		TrustProxy:         true,
		TrustProxyConfig:   fiber.TrustProxyConfig{Proxies: []string{"0.0.0.0/0", "::/0"}},
		EnableIPValidation: true,
	})
	SetupWithDeps(app.Group("/open/api/v1"), Deps{
		ConfigProvider: func() RuntimeConfig { return env.cfg },
		Clients:        env.clients,
		Nonces:         env.nonces,
		Limiter:        env.limiter,
		Engine:         revenue.NewEngine(env.revRepo, revenue.DefaultEngineConfig()),
		Sync:           env.syncRepo,
		NowFunc:        func() time.Time { return env.now },
		DisableLogger:  true,
	})
	env.app = app
	return env
}

func (e *testEnv) signedReq(method, rawURL, appKey, appSecret, nonce string, ts int64) *http.Request {
	req := httptest.NewRequest(method, rawURL, nil)
	tsStr := strconv.FormatInt(ts, 10)
	sig := SignRequest(appSecret, method, req.URL.Path, req.URL.RawQuery, tsStr, nonce, nil)
	req.Header.Set(HeaderAppKey, appKey)
	req.Header.Set(HeaderTimestamp, tsStr)
	req.Header.Set(HeaderNonce, nonce)
	req.Header.Set(HeaderSignature, sig)
	return req
}

func readJSONMap(t *testing.T, resp *http.Response) map[string]any {
	t.Helper()
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	return m
}

// --- Tests ---

func TestSignerCanonicalQueryAndHMAC(t *testing.T) {
	q1 := CanonicalQuery("b=1&a=1&b=2&cn=%E5%8E%9F%E7%A5%9E")
	q2 := CanonicalQuery("cn=原神&a=1&b=1&b=2")
	if q1 != q2 {
		t.Fatalf("canonical query mismatch:\nq1=%s\nq2=%s", q1, q2)
	}
	// Repeated query keys must preserve occurrence order (matching Fiber c.Query first-value semantics)
	sigOrderA := SignRequest("sec", "GET", "/open/api/v1/sync/orders", "limit=10&limit=200", "1700000000", "n1", nil)
	sigOrderB := SignRequest("sec", "GET", "/open/api/v1/sync/orders", "limit=200&limit=10", "1700000000", "n1", nil)
	if sigOrderA == sigOrderB {
		t.Fatal("swapping repeated query key values must produce a different HMAC signature")
	}
	if CanonicalQuery("") != "" {
		t.Fatal("empty query should stay empty")
	}

	s1 := SignRequest("sec", "get", "/open/api/v1/revenue/summary", "end_date=2026-12-07&start_date=2026-12-01", "1700000000", "n1", nil)
	s2 := SignRequest("sec", "GET", "/open/api/v1/revenue/summary", "start_date=2026-12-01&end_date=2026-12-07", "1700000000", "n1", []byte{})
	if s1 != s2 {
		t.Fatalf("expected identical signatures for reordered queries, got %s vs %s", s1, s2)
	}
	if !VerifySignature(s1, strings.ToUpper(s2)) {
		t.Fatal("VerifySignature should accept case-insensitive hex")
	}
	if VerifySignature(s1, "deadbeef") {
		t.Fatal("VerifySignature must reject mismatched signature")
	}
}

func TestDecodeJSONStringSliceFailClosed(t *testing.T) {
	if _, err := decodeJSONStringSlice(db.JSONRaw(`{}`)); err == nil {
		t.Fatal("expected error for object JSON in string slice column")
	}
	if _, err := decodeJSONStringSlice(db.JSONRaw(`[123]`)); err == nil {
		t.Fatal("expected error for non-string element in string slice column")
	}
	got, err := decodeJSONStringSlice(db.JSONRaw(`["10.0.0.1", " 10.0.0.0/8 "]`))
	if err != nil || len(got) != 2 {
		t.Fatalf("expected 2 valid entries, got (%v, %v)", got, err)
	}
	empty, err := decodeJSONStringSlice(db.JSONRaw(`null`))
	if err != nil || len(empty) != 0 {
		t.Fatalf("expected nil for null JSON, got (%v, %v)", empty, err)
	}
}

func TestAuthMiddlewareGuards(t *testing.T) {
	t.Run("gateway disabled returns 503", func(t *testing.T) {
		env := newTestEnv(t)
		env.cfg.Enabled = false
		req := env.signedReq("GET", "/open/api/v1/revenue/filters", "ak_full", "sk_secret_full", "n-dis", env.now.Unix())
		resp, err := env.app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		body := readJSONMap(t, resp)
		if resp.StatusCode != 503 || body["code"] != internal.OpenAPIDisabled {
			t.Fatalf("want 503/%s, got %d/%v", internal.OpenAPIDisabled, resp.StatusCode, body)
		}
	})

	t.Run("missing headers returns 401", func(t *testing.T) {
		env := newTestEnv(t)
		req := httptest.NewRequest("GET", "/open/api/v1/revenue/filters", nil)
		resp, err := env.app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		body := readJSONMap(t, resp)
		if resp.StatusCode != 401 || body["code"] != internal.OpenAPIAuthMissing {
			t.Fatalf("want 401/%s, got %d/%v", internal.OpenAPIAuthMissing, resp.StatusCode, body)
		}
	})

	t.Run("timestamp skew exceeded (past, future, malformed) returns 401", func(t *testing.T) {
		env := newTestEnv(t)
		pastReq := env.signedReq("GET", "/open/api/v1/revenue/filters", "ak_full", "sk_secret_full", "n-skew-past", env.now.Unix()-301)
		resp, err := env.app.Test(pastReq)
		if err != nil {
			t.Fatal(err)
		}
		body := readJSONMap(t, resp)
		if resp.StatusCode != 401 || body["code"] != internal.OpenAPITimestampInvalid {
			t.Fatalf("past skew: want 401/%s, got %d/%v", internal.OpenAPITimestampInvalid, resp.StatusCode, body)
		}

		futureReq := env.signedReq("GET", "/open/api/v1/revenue/filters", "ak_full", "sk_secret_full", "n-skew-future", env.now.Unix()+301)
		resp2, err := env.app.Test(futureReq)
		if err != nil {
			t.Fatal(err)
		}
		body2 := readJSONMap(t, resp2)
		if resp2.StatusCode != 401 || body2["code"] != internal.OpenAPITimestampInvalid {
			t.Fatalf("future skew: want 401/%s, got %d/%v", internal.OpenAPITimestampInvalid, resp2.StatusCode, body2)
		}

		badTS := httptest.NewRequest("GET", "/open/api/v1/revenue/filters", nil)
		badTS.Header.Set(HeaderAppKey, "ak_full")
		badTS.Header.Set(HeaderTimestamp, "not-a-timestamp")
		badTS.Header.Set(HeaderNonce, "n-skew-bad")
		badTS.Header.Set(HeaderSignature, "deadbeef")
		resp3, err := env.app.Test(badTS)
		if err != nil {
			t.Fatal(err)
		}
		body3 := readJSONMap(t, resp3)
		if resp3.StatusCode != 401 || body3["code"] != internal.OpenAPITimestampInvalid {
			t.Fatalf("malformed ts: want 401/%s, got %d/%v", internal.OpenAPITimestampInvalid, resp3.StatusCode, body3)
		}
	})

	t.Run("unknown client returns 401", func(t *testing.T) {
		env := newTestEnv(t)
		req := env.signedReq("GET", "/open/api/v1/revenue/filters", "ak_unknown", "sk_any", "n-unk", env.now.Unix())
		resp, err := env.app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		body := readJSONMap(t, resp)
		if resp.StatusCode != 401 || body["code"] != internal.OpenAPIClientInvalid {
			t.Fatalf("want 401/%s, got %d/%v", internal.OpenAPIClientInvalid, resp.StatusCode, body)
		}
	})

	t.Run("disabled client returns 403", func(t *testing.T) {
		env := newTestEnv(t)
		req := env.signedReq("GET", "/open/api/v1/revenue/filters", "ak_disabled", "sk_secret_disabled", "n-off", env.now.Unix())
		resp, err := env.app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		body := readJSONMap(t, resp)
		if resp.StatusCode != 403 || body["code"] != internal.OpenAPIClientDisabled {
			t.Fatalf("want 403/%s, got %d/%v", internal.OpenAPIClientDisabled, resp.StatusCode, body)
		}
	})

	t.Run("ip whitelist enforces exact IP and CIDR", func(t *testing.T) {
		env := newTestEnv(t)
		env.clients.clients["ak_full"].IPWhitelist = []string{"10.20.0.0/16", "203.0.113.5"}

		bad := env.signedReq("GET", "/open/api/v1/revenue/filters", "ak_full", "sk_secret_full", "n-ip-bad", env.now.Unix())
		bad.Header.Set("X-Real-IP", "198.51.100.1")
		resp, err := env.app.Test(bad)
		if err != nil {
			t.Fatal(err)
		}
		body := readJSONMap(t, resp)
		if resp.StatusCode != 403 || body["code"] != internal.OpenAPIIPForbidden {
			t.Fatalf("want 403/%s, got %d/%v", internal.OpenAPIIPForbidden, resp.StatusCode, body)
		}

		okCIDR := env.signedReq("GET", "/open/api/v1/revenue/filters", "ak_full", "sk_secret_full", "n-ip-cidr", env.now.Unix())
		okCIDR.Header.Set("X-Real-IP", "10.20.30.40")
		resp2, err := env.app.Test(okCIDR)
		if err != nil {
			t.Fatal(err)
		}
		if resp2.StatusCode != 200 {
			t.Fatalf("want 200 for CIDR match, got %d", resp2.StatusCode)
		}
		_ = resp2.Body.Close()

		okExact := env.signedReq("GET", "/open/api/v1/revenue/filters", "ak_full", "sk_secret_full", "n-ip-exact", env.now.Unix())
		okExact.Header.Set("X-Real-IP", "203.0.113.5")
		resp3, err := env.app.Test(okExact)
		if err != nil {
			t.Fatal(err)
		}
		if resp3.StatusCode != 200 {
			t.Fatalf("want 200 for exact IP match, got %d", resp3.StatusCode)
		}
		_ = resp3.Body.Close()
	})

	t.Run("bad signature returns 401 and does not consume nonce", func(t *testing.T) {
		env := newTestEnv(t)
		bad := env.signedReq("GET", "/open/api/v1/revenue/filters", "ak_full", "wrong_secret", "n-reusable", env.now.Unix())
		resp, err := env.app.Test(bad)
		if err != nil {
			t.Fatal(err)
		}
		body := readJSONMap(t, resp)
		if resp.StatusCode != 401 || body["code"] != internal.OpenAPISignatureInvalid {
			t.Fatalf("want 401/%s, got %d/%v", internal.OpenAPISignatureInvalid, resp.StatusCode, body)
		}

		// Same nonce with valid signature must still succeed because bad signature did not pollute nonce store.
		good := env.signedReq("GET", "/open/api/v1/revenue/filters", "ak_full", "sk_secret_full", "n-reusable", env.now.Unix())
		resp2, err := env.app.Test(good)
		if err != nil {
			t.Fatal(err)
		}
		if resp2.StatusCode != 200 {
			t.Fatalf("want 200 after valid retry, got %d", resp2.StatusCode)
		}
		_ = resp2.Body.Close()
	})

	t.Run("nonce replay returns 401 and TTL > 2*skew", func(t *testing.T) {
		env := newTestEnv(t)
		r1 := env.signedReq("GET", "/open/api/v1/revenue/filters", "ak_full", "sk_secret_full", "n-once", env.now.Unix())
		resp1, err := env.app.Test(r1)
		if err != nil {
			t.Fatalf("first call err: %v", err)
		}
		if resp1.StatusCode != 200 {
			t.Fatalf("first call failed: status=%d", resp1.StatusCode)
		}
		_ = resp1.Body.Close()

		if ttl := env.nonces.seen["ak_full:n-once"]; ttl <= 600*time.Second {
			t.Fatalf("expected nonce TTL > 600s (2*skew + boundary pad), got %v", ttl)
		}

		r2 := env.signedReq("GET", "/open/api/v1/revenue/filters", "ak_full", "sk_secret_full", "n-once", env.now.Unix())
		resp2, err := env.app.Test(r2)
		if err != nil {
			t.Fatal(err)
		}
		body := readJSONMap(t, resp2)
		if resp2.StatusCode != 401 || body["code"] != internal.OpenAPINonceReplayed {
			t.Fatalf("want 401/%s, got %d/%v", internal.OpenAPINonceReplayed, resp2.StatusCode, body)
		}
	})

	t.Run("secret enc key error and nil limiter fail closed with 503", func(t *testing.T) {
		env := newTestEnv(t)
		env.cfg.SecretEncKeyErr = errors.New("missing open_api.secret_enc_key")
		req := env.signedReq("GET", "/open/api/v1/revenue/filters", "ak_full", "sk_secret_full", "n-enckey", env.now.Unix())
		resp, err := env.app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		body := readJSONMap(t, resp)
		if resp.StatusCode != 503 || body["code"] != internal.OpenAPIAuthUnavailable {
			t.Fatalf("want 503/%s for secret enc key error, got %d/%v", internal.OpenAPIAuthUnavailable, resp.StatusCode, body)
		}

		appNoLim := fiber.New(fiber.Config{ErrorHandler: fext.ErrorHandler})
		env2 := newTestEnv(t)
		SetupWithDeps(appNoLim.Group("/open/api/v1"), Deps{
			ConfigProvider: func() RuntimeConfig { return env2.cfg },
			Clients:        env2.clients,
			Nonces:         env2.nonces,
			Limiter:        nil,
			Engine:         revenue.NewEngine(env2.revRepo, revenue.DefaultEngineConfig()),
			Sync:           env2.syncRepo,
			NowFunc:        func() time.Time { return env2.now },
			DisableLogger:  true,
		})
		req2 := env2.signedReq("GET", "/open/api/v1/revenue/filters", "ak_full", "sk_secret_full", "n-nil-lim", env2.now.Unix())
		resp2, err := appNoLim.Test(req2)
		if err != nil {
			t.Fatal(err)
		}
		body2 := readJSONMap(t, resp2)
		if resp2.StatusCode != 503 || body2["code"] != internal.OpenAPIAuthUnavailable {
			t.Fatalf("want 503/%s for nil limiter, got %d/%v", internal.OpenAPIAuthUnavailable, resp2.StatusCode, body2)
		}
	})

	t.Run("nonce store error fails closed with 503", func(t *testing.T) {
		env := newTestEnv(t)
		env.nonces.err = errors.New("redis down")
		req := env.signedReq("GET", "/open/api/v1/revenue/filters", "ak_full", "sk_secret_full", "n-failclosed", env.now.Unix())
		resp, err := env.app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		body := readJSONMap(t, resp)
		if resp.StatusCode != 503 || body["code"] != internal.OpenAPIAuthUnavailable {
			t.Fatalf("want 503/%s, got %d/%v", internal.OpenAPIAuthUnavailable, resp.StatusCode, body)
		}
	})

	t.Run("rate limit enforces per-client RPM and sets headers", func(t *testing.T) {
		env := newTestEnv(t)
		// ak_revonly has RateLimitRPM = 2
		for i := 1; i <= 2; i++ {
			req := env.signedReq("GET", "/open/api/v1/revenue/filters", "ak_revonly", "sk_secret_revonly", fmt.Sprintf("n-rl-%d", i), env.now.Unix())
			resp, err := env.app.Test(req)
			if err != nil {
				t.Fatal(err)
			}
			if resp.StatusCode != 200 {
				t.Fatalf("call %d: want 200, got %d", i, resp.StatusCode)
			}
			if resp.Header.Get("X-RateLimit-Limit") != "2" {
				t.Fatalf("missing X-RateLimit-Limit header, got %q", resp.Header.Get("X-RateLimit-Limit"))
			}
			_ = resp.Body.Close()
		}
		req3 := env.signedReq("GET", "/open/api/v1/revenue/filters", "ak_revonly", "sk_secret_revonly", "n-rl-3", env.now.Unix())
		resp3, err := env.app.Test(req3)
		if err != nil {
			t.Fatal(err)
		}
		body := readJSONMap(t, resp3)
		if resp3.StatusCode != 429 || body["code"] != internal.OpenAPIRateLimited {
			t.Fatalf("3rd call: want 429/%s, got %d/%v", internal.OpenAPIRateLimited, resp3.StatusCode, body)
		}
	})
}

func TestScopeAndChannelEnforcement(t *testing.T) {
	env := newTestEnv(t)

	// ak_revonly lacks sync.orders and sync.refunds scopes
	req := env.signedReq("GET", "/open/api/v1/sync/orders", "ak_revonly", "sk_secret_revonly", "n-sc-1", env.now.Unix())
	resp, err := env.app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	body := readJSONMap(t, resp)
	if resp.StatusCode != 403 || body["code"] != internal.OpenAPIScopeForbidden {
		t.Fatalf("want 403/%s for missing sync.orders, got %d/%v", internal.OpenAPIScopeForbidden, resp.StatusCode, body)
	}

	reqRef := env.signedReq("GET", "/open/api/v1/sync/refunds", "ak_revonly", "sk_secret_revonly", "n-sc-ref", env.now.Unix())
	respRef, err := env.app.Test(reqRef)
	if err != nil {
		t.Fatal(err)
	}
	bodyRef := readJSONMap(t, respRef)
	if respRef.StatusCode != 403 || bodyRef["code"] != internal.OpenAPIScopeForbidden {
		t.Fatalf("want 403/%s for missing sync.refunds, got %d/%v", internal.OpenAPIScopeForbidden, respRef.StatusCode, bodyRef)
	}

	// ak_synconly lacks revenue.read scope
	reqRev := env.signedReq("GET", "/open/api/v1/revenue/summary?start_date=2026-12-01&end_date=2026-12-07", "ak_synconly", "sk_secret_synconly", "n-sc-rev", env.now.Unix())
	respRev, err := env.app.Test(reqRev)
	if err != nil {
		t.Fatal(err)
	}
	bodyRev := readJSONMap(t, respRev)
	if respRev.StatusCode != 403 || bodyRev["code"] != internal.OpenAPIScopeForbidden {
		t.Fatalf("want 403/%s for missing revenue.read, got %d/%v", internal.OpenAPIScopeForbidden, respRev.StatusCode, bodyRev)
	}

	// Requesting unauthorized channel returns 403
	req2 := env.signedReq("GET", "/open/api/v1/revenue/summary?start_date=2026-12-01&end_date=2026-12-07&channels=private_site", "ak_full", "sk_secret_full", "n-ch-1", env.now.Unix())
	resp2, err := env.app.Test(req2)
	if err != nil {
		t.Fatal(err)
	}
	body2 := readJSONMap(t, resp2)
	if resp2.StatusCode != 403 || body2["code"] != internal.OpenAPIChannelForbidden {
		t.Fatalf("want 403/%s, got %d/%v", internal.OpenAPIChannelForbidden, resp2.StatusCode, body2)
	}

	// Empty allowed_channels fails closed with 403
	env.clients.clients["ak_full"].AllowedChannels = nil
	req3 := env.signedReq("GET", "/open/api/v1/revenue/filters", "ak_full", "sk_secret_full", "n-ch-empty", env.now.Unix())
	resp3, err := env.app.Test(req3)
	if err != nil {
		t.Fatal(err)
	}
	body3 := readJSONMap(t, resp3)
	if resp3.StatusCode != 403 || body3["code"] != internal.OpenAPIChannelForbidden {
		t.Fatalf("want 403/%s for empty allowed_channels, got %d/%v", internal.OpenAPIChannelForbidden, resp3.StatusCode, body3)
	}
}

func TestAllSevenRevenueEndpoints(t *testing.T) {
	env := newTestEnv(t)

	urls := []string{
		"/open/api/v1/revenue/summary?start_date=2026-12-01&end_date=2026-12-07",
		"/open/api/v1/revenue/trend?metric=netRevenue&start_date=2026-12-01&end_date=2026-12-07",
		"/open/api/v1/revenue/breakdown?metric=netRevenue&dim=ip&view=summary&top_n=5&start_date=2026-12-01&end_date=2026-12-07",
		"/open/api/v1/revenue/products?metric=netRefundRate&min_sample=10&page=1&page_size=20&start_date=2026-12-01&end_date=2026-12-07",
		"/open/api/v1/revenue/refund-analysis?metric=netRefundRate&start_date=2026-12-01&end_date=2026-12-07",
		"/open/api/v1/revenue/target-gap?start_date=2026-12-01&end_date=2026-12-07",
		"/open/api/v1/revenue/filters",
	}
	for i, u := range urls {
		req := env.signedReq("GET", u, "ak_full", "sk_secret_full", fmt.Sprintf("n-rev-%d", i), env.now.Unix())
		resp, err := env.app.Test(req)
		if err != nil {
			t.Fatalf("%s: %v", u, err)
		}
		if resp.StatusCode != 200 {
			body := readJSONMap(t, resp)
			t.Fatalf("%s: want 200, got %d (%v)", u, resp.StatusCode, body)
		}
		_ = resp.Body.Close()
	}

	// Verify channel defaulted to client's allowed_channels ("xhs")
	if len(env.revRepo.lastFilter) != 1 || env.revRepo.lastFilter[0] != "xhs" {
		t.Fatalf("expected filters scoped to [xhs], got %v", env.revRepo.lastFilter)
	}

	// Invalid input maps to 400 (ErrInvalidInput)
	badURLs := []string{
		"/open/api/v1/revenue/summary?start_date=bad&end_date=2026-12-07",
		"/open/api/v1/revenue/trend?metric=unknownMetric&start_date=2026-12-01&end_date=2026-12-07",
		"/open/api/v1/revenue/breakdown?metric=netRevenue&dim=badDim&start_date=2026-12-01&end_date=2026-12-07",
		"/open/api/v1/revenue/products?metric=netRevenue&min_sample=-1&start_date=2026-12-01&end_date=2026-12-07",
		"/open/api/v1/revenue/products?metric=netRevenue&page=922337203685477581&page_size=20&start_date=2026-12-01&end_date=2026-12-07",
		"/open/api/v1/revenue/refund-analysis?metric=revenue&start_date=2026-12-01&end_date=2026-12-07",
	}
	for i, u := range badURLs {
		req := env.signedReq("GET", u, "ak_full", "sk_secret_full", fmt.Sprintf("n-bad-%d", i), env.now.Unix())
		resp, err := env.app.Test(req)
		if err != nil {
			t.Fatalf("%s: %v", u, err)
		}
		body := readJSONMap(t, resp)
		if resp.StatusCode != 400 || body["code"] != internal.InvalidData {
			t.Fatalf("%s: want 400/%s, got %d/%v", u, internal.InvalidData, resp.StatusCode, body)
		}
	}
}

func TestSyncOrdersAndRefundsCursorPagination(t *testing.T) {
	env := newTestEnv(t)

	// Page 1: limit=2 returns IDs 1, 2 (identical ExtUpdatedAt!) + has_more=true + next_cursor
	r1 := env.signedReq("GET", "/open/api/v1/sync/orders?limit=2", "ak_full", "sk_secret_full", "n-sync-o1", env.now.Unix())
	resp1, err := env.app.Test(r1)
	if err != nil {
		t.Fatalf("page 1 err: %v", err)
	}
	if resp1.StatusCode != 200 {
		t.Fatalf("page 1 failed: status=%d", resp1.StatusCode)
	}
	var page1 SyncOrdersOut
	if err := json.NewDecoder(resp1.Body).Decode(&page1); err != nil {
		t.Fatalf("decode page 1: %v", err)
	}
	_ = resp1.Body.Close()

	if len(page1.Items) != 2 || !page1.HasMore || page1.NextCursor == "" {
		t.Fatalf("unexpected page 1: len=%d has_more=%v cursor=%q", len(page1.Items), page1.HasMore, page1.NextCursor)
	}

	// Page 2 using next_cursor returns ID 3 + has_more=false
	r2 := env.signedReq("GET", "/open/api/v1/sync/orders?limit=2&cursor="+page1.NextCursor, "ak_full", "sk_secret_full", "n-sync-o2", env.now.Unix())
	resp2, err := env.app.Test(r2)
	if err != nil {
		t.Fatalf("page 2 err: %v", err)
	}
	if resp2.StatusCode != 200 {
		t.Fatalf("page 2 failed: status=%d", resp2.StatusCode)
	}
	var page2 SyncOrdersOut
	if err := json.NewDecoder(resp2.Body).Decode(&page2); err != nil {
		t.Fatalf("decode page 2: %v", err)
	}
	_ = resp2.Body.Close()

	if len(page2.Items) != 1 || page2.Items[0].ExtOrderID != "P3" || page2.HasMore || page2.NextCursor != "" {
		t.Fatalf("unexpected page 2: %+v", page2)
	}

	// Refunds sync with updated_after
	rr := env.signedReq("GET", "/open/api/v1/sync/refunds?limit=10&updated_after=2026-12-01", "ak_full", "sk_secret_full", "n-sync-r1", env.now.Unix())
	respR, err := env.app.Test(rr)
	if err != nil {
		t.Fatalf("refunds sync err: %v", err)
	}
	if respR.StatusCode != 200 {
		t.Fatalf("refunds sync failed: status=%d", respR.StatusCode)
	}
	var refOut SyncRefundsOut
	if err := json.NewDecoder(respR.Body).Decode(&refOut); err != nil {
		t.Fatalf("decode refunds: %v", err)
	}
	_ = respR.Body.Close()
	if len(refOut.Items) != 2 || refOut.HasMore {
		t.Fatalf("unexpected refunds output: %+v", refOut)
	}

	// Invalid cursor -> 400 err.open.cursor.invalid
	badCur := env.signedReq("GET", "/open/api/v1/sync/orders?cursor=not-valid-base64!!!", "ak_full", "sk_secret_full", "n-sync-badcur", env.now.Unix())
	respBadCur, err := env.app.Test(badCur)
	if err != nil {
		t.Fatal(err)
	}
	bodyBadCur := readJSONMap(t, respBadCur)
	if respBadCur.StatusCode != 400 || bodyBadCur["code"] != internal.OpenAPICursorInvalid {
		t.Fatalf("want 400/%s, got %d/%v", internal.OpenAPICursorInvalid, respBadCur.StatusCode, bodyBadCur)
	}

	// Out-of-range cursor year (9999-12-31T23:59:59Z becomes year 10000 in Shanghai) -> 400 err.open.cursor.invalid
	oobCursor := base64.RawURLEncoding.EncodeToString([]byte(`{"ts":"9999-12-31T23:59:59Z","id":1}`))
	oobCurReq := env.signedReq("GET", "/open/api/v1/sync/orders?cursor="+oobCursor, "ak_full", "sk_secret_full", "n-sync-oobcur", env.now.Unix())
	respOOBCur, err := env.app.Test(oobCurReq)
	if err != nil {
		t.Fatal(err)
	}
	bodyOOBCur := readJSONMap(t, respOOBCur)
	if respOOBCur.StatusCode != 400 || bodyOOBCur["code"] != internal.OpenAPICursorInvalid {
		t.Fatalf("want 400/%s for year-10000 cursor, got %d/%v", internal.OpenAPICursorInvalid, respOOBCur.StatusCode, bodyOOBCur)
	}

	// Out-of-range updated_after unix seconds -> 400 err.invalid.data
	oobAfter := env.signedReq("GET", "/open/api/v1/sync/orders?updated_after=999999999999", "ak_full", "sk_secret_full", "n-sync-oobafter", env.now.Unix())
	respOOBAfter, err := env.app.Test(oobAfter)
	if err != nil {
		t.Fatal(err)
	}
	bodyOOBAfter := readJSONMap(t, respOOBAfter)
	if respOOBAfter.StatusCode != 400 || bodyOOBAfter["code"] != internal.InvalidData {
		t.Fatalf("want 400/%s for out-of-range updated_after, got %d/%v", internal.InvalidData, respOOBAfter.StatusCode, bodyOOBAfter)
	}

	// Out-of-range limit -> 400 err.invalid.data
	badLim := env.signedReq("GET", "/open/api/v1/sync/orders?limit=201", "ak_full", "sk_secret_full", "n-sync-badlim", env.now.Unix())
	respBadLim, err := env.app.Test(badLim)
	if err != nil {
		t.Fatal(err)
	}
	bodyBadLim := readJSONMap(t, respBadLim)
	if respBadLim.StatusCode != 400 || bodyBadLim["code"] != internal.InvalidData {
		t.Fatalf("want 400/%s, got %d/%v", internal.InvalidData, respBadLim.StatusCode, bodyBadLim)
	}
}

func TestV96PresaleDrawCleanModeAndEnrichedSync(t *testing.T) {
	env := newTestEnv(t)

	// Seed a presale row and an open official draw row in addition to baseline spot rows.
	gpDraw := decimal.RequireFromString("120.00")
	env.revRepo.dwsRows = append(env.revRepo.dwsRows,
		revenue.DwsRow{
			BizDate: "2026-12-02", ProfitDate: "2026-12-02", Channel: "xhs", Stage: "before",
			Module: "小红书预售商城", IP: "海贼王", Category: "手办",
			ProductKey: "PRE-1", ProductName: "预售限定手办",
			IsPresale: true, IsMixed: true,
			PaidOrders: 0, PrePaidOrders: 3, UnitsSold: 3,
			Revenue: decimal.RequireFromString("600.00"), RefundOrders: 0, RefundAmount: decimal.Zero,
			GrossProfit: nil, ServiceFeeEst: decimal.RequireFromString("36.00"),
		},
		revenue.DwsRow{
			BizDate: "2026-12-03", ProfitDate: "9999-12-31", Channel: "private_site", Stage: "after",
			Module: "小程序官方抽赏", IP: "咒术回战", Category: "一番赏",
			ProductKey: "DRAW-OFF-1", ProductName: "官方一番赏-在售",
			DrawKind:   revenue.DrawKindOfficial,
			PaidOrders: 10, RepurchaseOrders: 4, UnitsSold: 10,
			Revenue: decimal.RequireFromString("500.00"), RefundOrders: 0, RefundAmount: decimal.Zero,
			GrossProfit: &gpDraw, ServiceFeeEst: decimal.Zero,
		},
	)
	env.syncRepo.orders[0].ReceiverProvince = "上海市"
	env.syncRepo.orders[0].MerchantDiscount = decimal.RequireFromString("10.00")
	env.syncRepo.orders[0].IsMixedOrder = true
	env.syncRepo.refunds[0].ReturnExpressNo = "SF-RET-001"
	env.syncRepo.refunds[0].ReturnExpressRefundable = true

	findMetricVal := func(s revenue.SummaryOut, key revenue.MetricKey) *decimal.Decimal {
		for _, m := range s.Metrics {
			if m.Key == key {
				return m.Value
			}
		}
		return nil
	}

	// 1) /revenue/summary with clean_mode=true vs false
	reqAll := env.signedReq("GET", "/open/api/v1/revenue/summary?start_date=2026-12-01&end_date=2026-12-07", "ak_full", "sk_secret_full", "n-v96-all", env.now.Unix())
	respAll, err := env.app.Test(reqAll)
	if err != nil {
		t.Fatal(err)
	}
	var sumAll revenue.SummaryOut
	if err := json.NewDecoder(respAll.Body).Decode(&sumAll); err != nil {
		t.Fatalf("decode summary all: %v", err)
	}
	_ = respAll.Body.Close()
	if respAll.StatusCode != 200 || sumAll.GrossProfitCoverage == nil {
		t.Fatalf("expected 200 with GrossProfitCoverage, status=%d out=%+v", respAll.StatusCode, sumAll)
	}

	reqClean := env.signedReq("GET", "/open/api/v1/revenue/summary?start_date=2026-12-01&end_date=2026-12-07&clean_mode=1", "ak_full", "sk_secret_full", "n-v96-clean", env.now.Unix())
	respClean, err := env.app.Test(reqClean)
	if err != nil {
		t.Fatal(err)
	}
	var sumClean revenue.SummaryOut
	if err := json.NewDecoder(respClean.Body).Decode(&sumClean); err != nil {
		t.Fatalf("decode summary clean: %v", err)
	}
	_ = respClean.Body.Close()
	if respClean.StatusCode != 200 {
		t.Fatalf("clean summary status=%d", respClean.StatusCode)
	}
	revClean := findMetricVal(sumClean, revenue.MetricRevenue)
	revAll := findMetricVal(sumAll, revenue.MetricRevenue)
	if revClean == nil || revAll == nil || !revClean.LessThan(*revAll) {
		t.Fatalf("clean mode revenue (%v) should be strictly less than unfiltered (%v)", revClean, revAll)
	}

	// 2) /revenue/presale
	reqPre := env.signedReq("GET", "/open/api/v1/revenue/presale?start_date=2026-12-01&end_date=2026-12-07", "ak_full", "sk_secret_full", "n-v96-pre", env.now.Unix())
	respPre, err := env.app.Test(reqPre)
	if err != nil {
		t.Fatal(err)
	}
	var preOut revenue.PresaleOverviewOut
	if err := json.NewDecoder(respPre.Body).Decode(&preOut); err != nil {
		t.Fatalf("decode presale: %v", err)
	}
	_ = respPre.Body.Close()
	if respPre.StatusCode != 200 || !preOut.HasData || len(preOut.Cards) == 0 || preOut.Cards[0].Value == nil || !preOut.Cards[0].Value.Equal(decimal.RequireFromString("600.00")) {
		t.Fatalf("unexpected presale response: status=%d out=%+v", respPre.StatusCode, preOut)
	}

	// 3) /revenue/draw: xhs-only client must NOT see private_site draw rows; granting private_site exposes 500.00 waiting net.
	reqDrawDenied := env.signedReq("GET", "/open/api/v1/revenue/draw?start_date=2026-12-01&end_date=2026-12-07", "ak_full", "sk_secret_full", "n-v96-draw-xhs", env.now.Unix())
	respDrawDenied, err := env.app.Test(reqDrawDenied)
	if err != nil {
		t.Fatal(err)
	}
	var drawOutDenied revenue.DrawOverviewOut
	if err := json.NewDecoder(respDrawDenied.Body).Decode(&drawOutDenied); err != nil {
		t.Fatalf("decode draw xhs-only: %v", err)
	}
	_ = respDrawDenied.Body.Close()
	if respDrawDenied.StatusCode != 200 || !drawOutDenied.OfficialWaitingNetRev.IsZero() {
		t.Fatalf("xhs-only client must not see private_site draw waiting rows: status=%d out=%+v", respDrawDenied.StatusCode, drawOutDenied)
	}

	env.clients.clients["ak_full"].AllowedChannels = []string{"xhs", "private_site"}
	reqDraw := env.signedReq("GET", "/open/api/v1/revenue/draw?start_date=2026-12-01&end_date=2026-12-07", "ak_full", "sk_secret_full", "n-v96-draw", env.now.Unix())
	respDraw, err := env.app.Test(reqDraw)
	if err != nil {
		t.Fatal(err)
	}
	var drawOut revenue.DrawOverviewOut
	if err := json.NewDecoder(respDraw.Body).Decode(&drawOut); err != nil {
		t.Fatalf("decode draw: %v", err)
	}
	_ = respDraw.Body.Close()
	if respDraw.StatusCode != 200 || !drawOut.OfficialWaitingNetRev.Equal(decimal.RequireFromString("500.00")) {
		t.Fatalf("unexpected draw response: status=%d out=%+v", respDraw.StatusCode, drawOut)
	}

	// 4) Enriched Phase A fields serialized in /sync/orders and /sync/refunds
	reqSyncO := env.signedReq("GET", "/open/api/v1/sync/orders?limit=1", "ak_full", "sk_secret_full", "n-v96-so", env.now.Unix())
	respSyncO, err := env.app.Test(reqSyncO)
	if err != nil {
		t.Fatal(err)
	}
	var soOut SyncOrdersOut
	if err := json.NewDecoder(respSyncO.Body).Decode(&soOut); err != nil {
		t.Fatalf("decode sync orders: %v", err)
	}
	_ = respSyncO.Body.Close()
	if len(soOut.Items) != 1 || soOut.Items[0].ReceiverProvince != "上海市" || !soOut.Items[0].IsMixedOrder || !soOut.Items[0].MerchantDiscount.Equal(decimal.RequireFromString("10.00")) {
		t.Fatalf("expected enriched order fields, got %+v", soOut.Items)
	}

	reqSyncR := env.signedReq("GET", "/open/api/v1/sync/refunds?limit=1", "ak_full", "sk_secret_full", "n-v96-sr", env.now.Unix())
	respSyncR, err := env.app.Test(reqSyncR)
	if err != nil {
		t.Fatal(err)
	}
	var srOut SyncRefundsOut
	if err := json.NewDecoder(respSyncR.Body).Decode(&srOut); err != nil {
		t.Fatalf("decode sync refunds: %v", err)
	}
	_ = respSyncR.Body.Close()
	if len(srOut.Items) != 1 || srOut.Items[0].ReturnExpressNo != "SF-RET-001" || !srOut.Items[0].ReturnExpressRefundable {
		t.Fatalf("expected enriched refund fields, got %+v", srOut.Items)
	}

	// 5) Stage 2/3 groups filter on /open/api/v1/revenue/summary
	reqGrp := env.signedReq("GET", "/open/api/v1/revenue/summary?start_date=2026-12-01&end_date=2026-12-07&groups=amount", "ak_full", "sk_secret_full", "n-s2-grp", env.now.Unix())
	respGrp, err := env.app.Test(reqGrp)
	if err != nil {
		t.Fatal(err)
	}
	var grpOut revenue.SummaryOut
	if err := json.NewDecoder(respGrp.Body).Decode(&grpOut); err != nil {
		t.Fatalf("decode grouped summary: %v", err)
	}
	_ = respGrp.Body.Close()
	if respGrp.StatusCode != 200 || len(grpOut.Metrics) != 10 {
		t.Fatalf("expected 10 amount metrics for groups=amount, got status=%d len=%d", respGrp.StatusCode, len(grpOut.Metrics))
	}

	reqDefault := env.signedReq("GET", "/open/api/v1/revenue/summary?start_date=2026-12-01&end_date=2026-12-07", "ak_full", "sk_secret_full", "n-s2-all", env.now.Unix())
	respDefault, err := env.app.Test(reqDefault)
	if err != nil {
		t.Fatal(err)
	}
	var allOut revenue.SummaryOut
	if err := json.NewDecoder(respDefault.Body).Decode(&allOut); err != nil {
		t.Fatalf("decode all summary: %v", err)
	}
	_ = respDefault.Body.Close()
	if respDefault.StatusCode != 200 || len(allOut.Metrics) != len(revenue.AllMetricKeys) {
		t.Fatalf("expected %d default metrics, got status=%d len=%d", len(revenue.AllMetricKeys), respDefault.StatusCode, len(allOut.Metrics))
	}
}
