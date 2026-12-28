package dashboard

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/auth"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/service/revenue"

	"github.com/gofiber/fiber/v3"
	"github.com/natholdallas/natools4go/fext"
	"github.com/shopspring/decimal"
)

// --- Offline in-memory fakes ---

type fakeRevenueRepo struct {
	dwsRows     []revenue.DwsRow
	targets     []revenue.MonthlyTargetRow
	settlements []revenue.MonthlySettlementRow
	inventories []revenue.InventorySnapshotRow
	refundFacts []revenue.RefundAnalysisFactRow
	listCalls   atomic.Int32
}

func (r *fakeRevenueRepo) ListDwsRows(_ context.Context, q revenue.DwsQuery) ([]revenue.DwsRow, error) {
	r.listCalls.Add(1)
	var out []revenue.DwsRow
	for _, row := range r.dwsRows {
		inBiz := row.BizDate >= q.StartDate && row.BizDate <= q.EndDate
		pDate := row.ProfitDate
		if pDate == "" && !row.IsPresale {
			if row.DrawKind == revenue.DrawKindOfficial {
				pDate = revenue.UnsettledProfitDateSentinel
			} else {
				pDate = row.BizDate
			}
		}
		inProfit := !row.IsPresale && pDate != "" && pDate >= q.StartDate && pDate <= q.EndDate
		if !inBiz && !inProfit {
			continue
		}
		if q.Stage != "" && q.Stage != revenue.StageAll && row.Stage != q.Stage {
			continue
		}
		if len(q.Channels) > 0 && !slices.Contains(q.Channels, row.Channel) {
			continue
		}
		if len(q.Modules) > 0 && !slices.Contains(q.Modules, row.Module) {
			continue
		}
		if len(q.IPs) > 0 && !slices.Contains(q.IPs, row.IP) {
			continue
		}
		if len(q.Categories) > 0 && !slices.Contains(q.Categories, row.Category) {
			continue
		}
		if q.CleanMode {
			if row.IsPresale || (row.DrawKind == revenue.DrawKindOfficial && (pDate == "" || pDate > q.EndDate)) {
				continue
			}
		}
		out = append(out, row)
	}
	return out, nil
}

func (r *fakeRevenueRepo) ListOfficialDrawWaitingRows(_ context.Context, q revenue.DwsQuery) ([]revenue.DwsRow, error) {
	var out []revenue.DwsRow
	for _, row := range r.dwsRows {
		if row.DrawKind != revenue.DrawKindOfficial || row.BizDate > q.EndDate {
			continue
		}
		if row.ProfitDate != "" && row.ProfitDate <= q.EndDate {
			continue
		}
		if q.Stage != "" && q.Stage != revenue.StageAll && row.Stage != q.Stage {
			continue
		}
		if len(q.Channels) > 0 && !slices.Contains(q.Channels, row.Channel) {
			continue
		}
		if len(q.Modules) > 0 && !slices.Contains(q.Modules, row.Module) {
			continue
		}
		if len(q.IPs) > 0 && !slices.Contains(q.IPs, row.IP) {
			continue
		}
		if len(q.Categories) > 0 && !slices.Contains(q.Categories, row.Category) {
			continue
		}
		out = append(out, row)
	}
	return out, nil
}

func (r *fakeRevenueRepo) CountPaidOrders(ctx context.Context, q revenue.CountQuery) (map[string]int, error) {
	rows, err := r.ListDwsRows(ctx, revenue.DwsQuery{
		StartDate: q.StartDate, EndDate: q.EndDate, Stage: q.Stage,
		Channels: q.Channels, Modules: q.Modules, IPs: q.IPs, Categories: q.Categories,
		CleanMode: q.CleanMode,
	})
	if err != nil {
		return nil, err
	}
	out := make(map[string]int)
	for _, row := range rows {
		if row.BizDate < q.StartDate || row.BizDate > q.EndDate {
			continue
		}
		out[groupKey(row, q.GroupBy)] += row.PaidOrders
	}
	return out, nil
}

func (r *fakeRevenueRepo) CountRefundOrders(ctx context.Context, q revenue.CountQuery) (map[string]int, error) {
	rows, err := r.ListDwsRows(ctx, revenue.DwsQuery{
		StartDate: q.StartDate, EndDate: q.EndDate, Stage: q.Stage,
		Channels: q.Channels, Modules: q.Modules, IPs: q.IPs, Categories: q.Categories,
		CleanMode: q.CleanMode,
	})
	if err != nil {
		return nil, err
	}
	out := make(map[string]int)
	for _, row := range rows {
		if row.BizDate < q.StartDate || row.BizDate > q.EndDate {
			continue
		}
		out[groupKey(row, q.GroupBy)] += row.RefundOrders
	}
	return out, nil
}

func (r *fakeRevenueRepo) CountDrawOrders(ctx context.Context, q revenue.CountQuery) (map[string]revenue.DrawOrderCount, error) {
	rows, err := r.ListDwsRows(ctx, revenue.DwsQuery{
		StartDate: q.StartDate, EndDate: q.EndDate, Stage: q.Stage,
		Channels: q.Channels, Modules: q.Modules, IPs: q.IPs, Categories: q.Categories,
		CleanMode: q.CleanMode,
	})
	if err != nil {
		return nil, err
	}
	out := make(map[string]revenue.DrawOrderCount)
	for _, row := range rows {
		if row.BizDate < q.StartDate || row.BizDate > q.EndDate || !revenue.IsDrawModule(row.Module) {
			continue
		}
		k := groupKey(row, q.GroupBy)
		cur := out[k]
		cur.PaidOrders += row.PaidOrders
		cur.RepurchaseOrders += row.RepurchaseOrders
		out[k] = cur
	}
	return out, nil
}

func (r *fakeRevenueRepo) CountPresaleOrders(ctx context.Context, q revenue.CountQuery) (revenue.PresaleOrderCount, error) {
	rows, err := r.ListDwsRows(ctx, revenue.DwsQuery{
		StartDate: q.StartDate, EndDate: q.EndDate, Stage: q.Stage,
		Channels: q.Channels, Modules: q.Modules, IPs: q.IPs, Categories: q.Categories,
	})
	if err != nil {
		return revenue.PresaleOrderCount{}, err
	}
	var res revenue.PresaleOrderCount
	for _, row := range rows {
		if row.BizDate < q.StartDate || row.BizDate > q.EndDate || !row.IsPresale {
			continue
		}
		res.PaidOrders += row.PrePaidOrders
		res.ConfirmedOrders += row.PreConfirmedOrders
	}
	return res, nil
}

func (r *fakeRevenueRepo) CountEventOrders(ctx context.Context, q revenue.CountQuery) (map[string]revenue.EventOrderStats, error) {
	rows, err := r.ListDwsRows(ctx, revenue.DwsQuery{
		StartDate: q.StartDate, EndDate: q.EndDate, Stage: q.Stage,
		Channels: q.Channels, Modules: q.Modules, IPs: q.IPs, Categories: q.Categories,
		CleanMode: q.CleanMode,
	})
	if err != nil {
		return nil, err
	}
	out := make(map[string]revenue.EventOrderStats)
	for _, row := range rows {
		if row.BizDate < q.StartDate || row.BizDate > q.EndDate {
			continue
		}
		k := groupKey(row, q.GroupBy)
		st := out[k]
		st.TotalOrders += row.PaidOrders
		st.PaidOrders += row.PaidOrders
		st.ShippedOrders += row.ConfirmedOrders
		st.ShippingPackages += row.ConfirmedOrders
		st.ConfirmedOrders += row.ConfirmedOrders
		if row.Channel == revenue.ChannelXHS {
			st.XhsRefundOrders += row.RefundOrders
		}
		out[k] = st
	}
	return out, nil
}

func (r *fakeRevenueRepo) ListInventorySnapshots(_ context.Context, q revenue.InventoryQuery) ([]revenue.InventorySnapshotRow, error) {
	var filtered []revenue.InventorySnapshotRow
	for _, row := range r.inventories {
		if len(q.Channels) > 0 && !slices.Contains(q.Channels, row.Channel) {
			continue
		}
		if len(q.IPs) > 0 && !slices.Contains(q.IPs, row.IP) {
			continue
		}
		if len(q.Categories) > 0 && !slices.Contains(q.Categories, row.Category) {
			continue
		}
		if q.LatestOnly {
			if q.EndDate != "" && row.SnapshotDate > q.EndDate {
				continue
			}
		} else {
			if q.StartDate != "" && row.SnapshotDate < q.StartDate {
				continue
			}
			if q.EndDate != "" && row.SnapshotDate > q.EndDate {
				continue
			}
		}
		filtered = append(filtered, row)
	}
	if !q.LatestOnly || len(filtered) == 0 {
		return filtered, nil
	}
	maxDateByKey := make(map[string]string)
	for _, row := range filtered {
		k := row.Channel + "|" + row.SellerID
		if row.SnapshotDate > maxDateByKey[k] {
			maxDateByKey[k] = row.SnapshotDate
		}
	}
	var out []revenue.InventorySnapshotRow
	for _, row := range filtered {
		if row.SnapshotDate == maxDateByKey[row.Channel+"|"+row.SellerID] {
			out = append(out, row)
		}
	}
	return out, nil
}

func groupKey(row revenue.DwsRow, groupBy string) string {
	switch groupBy {
	case "date":
		return row.BizDate
	case "channel":
		return row.Channel
	case "module":
		return row.Module
	case "ip":
		return row.IP
	case "category":
		return row.Category
	default:
		return ""
	}
}

func (r *fakeRevenueRepo) ListRefundAnalysisRows(_ context.Context, q revenue.DwsQuery) ([]revenue.RefundAnalysisFactRow, error) {
	var out []revenue.RefundAnalysisFactRow
	for _, row := range r.refundFacts {
		if len(q.Channels) > 0 && !slices.Contains(q.Channels, row.Channel) {
			continue
		}
		out = append(out, row)
	}
	return out, nil
}

func (r *fakeRevenueRepo) ListMonthlyTargets(_ context.Context, fromMonth, toMonth string, channels []string) ([]revenue.MonthlyTargetRow, error) {
	var out []revenue.MonthlyTargetRow
	for _, row := range r.targets {
		if row.Month < fromMonth || row.Month > toMonth {
			continue
		}
		if len(channels) > 0 && !slices.Contains(channels, row.Channel) {
			continue
		}
		out = append(out, row)
	}
	return out, nil
}

func (r *fakeRevenueRepo) ListMonthlySettlements(_ context.Context, fromMonth, toMonth string, channels []string) ([]revenue.MonthlySettlementRow, error) {
	var out []revenue.MonthlySettlementRow
	for _, row := range r.settlements {
		if row.Month < fromMonth || row.Month > toMonth {
			continue
		}
		if len(channels) > 0 && !slices.Contains(channels, row.Channel) {
			continue
		}
		out = append(out, row)
	}
	return out, nil
}

func (r *fakeRevenueRepo) GetFilterOptions(_ context.Context, allowedChannels []string) (*revenue.FiltersOut, error) {
	out := &revenue.FiltersOut{
		Stages: []string{revenue.StageAll, revenue.StageBefore, revenue.StageAfter},
	}
	chSet, modSet, ipSet, catSet := map[string]struct{}{}, map[string]struct{}{}, map[string]struct{}{}, map[string]struct{}{}
	for _, row := range r.dwsRows {
		if len(allowedChannels) > 0 && !slices.Contains(allowedChannels, row.Channel) {
			continue
		}
		chSet[row.Channel] = struct{}{}
		modSet[row.Module] = struct{}{}
		ipSet[row.IP] = struct{}{}
		catSet[row.Category] = struct{}{}
		if out.MinDate == "" || row.BizDate < out.MinDate {
			out.MinDate = row.BizDate
		}
		if out.MaxDate == "" || row.BizDate > out.MaxDate {
			out.MaxDate = row.BizDate
		}
	}
	for k := range chSet {
		out.Channels = append(out.Channels, k)
	}
	for k := range modSet {
		out.Modules = append(out.Modules, k)
	}
	for k := range ipSet {
		out.IPs = append(out.IPs, k)
	}
	for k := range catSet {
		out.Categories = append(out.Categories, k)
	}
	slices.Sort(out.Channels)
	slices.Sort(out.Modules)
	slices.Sort(out.IPs)
	slices.Sort(out.Categories)
	return out, nil
}

type fakeCache struct {
	mu     sync.Mutex
	store  map[string][]byte
	getErr error
	setErr error
	hits   int
}

func newFakeCache() *fakeCache {
	return &fakeCache{store: make(map[string][]byte)}
}

func (c *fakeCache) Get(_ context.Context, key string) ([]byte, bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.getErr != nil {
		return nil, false, c.getErr
	}
	v, ok := c.store[key]
	if !ok {
		return nil, false, nil
	}
	c.hits++
	cp := append([]byte(nil), v...)
	return cp, true, nil
}

func (c *fakeCache) Set(_ context.Context, key string, val []byte, _ time.Duration) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.setErr != nil {
		return c.setErr
	}
	c.store[key] = append([]byte(nil), val...)
	return nil
}

func sampleRepo() *fakeRevenueRepo {
	gp1 := decimal.RequireFromString("400.00")
	gp2 := decimal.RequireFromString("250.00")
	return &fakeRevenueRepo{
		dwsRows: []revenue.DwsRow{
			{
				BizDate: "2026-12-01", Channel: revenue.ChannelXHS, Stage: revenue.StageAfter,
				Module: "小红书现货", IP: "LABUBU", Category: "盲盒",
				ProductKey: "SKU-1", ProductName: "LABUBU 盲盒限定款",
				PaidOrders: 12, UnitsSold: 15,
				Revenue: decimal.RequireFromString("1000.00"), RefundOrders: 2, RefundAmount: decimal.RequireFromString("120.00"),
				GrossProfit: &gp1, ServiceFeeEst: decimal.RequireFromString("52.80"),
			},
			{
				BizDate: "2026-12-02", Channel: revenue.ChannelPrivateSite, Stage: revenue.StageAfter,
				Module: "一番赏", IP: "MOLLY", Category: "一番赏",
				ProductKey: "SKU-2", ProductName: "MOLLY </script><img src=x onerror=alert(1)>",
				PaidOrders: 15, RepurchaseOrders: 6, UnitsSold: 15,
				Revenue: decimal.RequireFromString("600.00"), RefundOrders: 0, RefundAmount: decimal.Zero,
				GrossProfit: &gp2, ServiceFeeEst: decimal.Zero,
			},
		},
		targets: []revenue.MonthlyTargetRow{
			{Month: "2026-12", Channel: revenue.ChannelXHS, TargetAmount: decimal.RequireFromString("31000.00"), PlanName: "2026-Q4", Source: "manual"},
			{Month: "2026-12", Channel: revenue.ChannelPrivateSite, TargetAmount: decimal.RequireFromString("31000.00"), PlanName: "2026-Q4", Source: "manual"},
		},
		refundFacts: []revenue.RefundAnalysisFactRow{
			{
				Channel: revenue.ChannelXHS, ExtRefundID: "RF-1", ExtOrderID: "ORD-1",
				DelayBand: 1, StdReason: revenue.StdReasonQualityIssue, IsControllable: true,
				RefundGoodsAmount: decimal.RequireFromString("120.00"),
			},
		},
	}
}

func newTestApp(repo revenue.Repository, cfg RuntimeConfig, cache SnapshotCache, jwtHandlers ...fiber.Handler) *fiber.App {
	app := fiber.New(fiber.Config{ErrorHandler: fext.ErrorHandler})
	prefix := cfg.PathPrefix
	if prefix == "" {
		prefix = "/dashboard"
	}
	engine := revenue.NewEngine(repo, revenue.DefaultEngineConfig())
	SetupWithDeps(app.Group(prefix), Deps{
		ConfigProvider: func() RuntimeConfig { return cfg },
		Engine:         engine,
		Cache:          cache,
		JWTHandlers:    jwtHandlers,
		NowFunc:        func() time.Time { return time.Date(2026, 12, 10, 12, 0, 0, 0, revenue.ShanghaiLocation()) },
		DisableLogger:  true,
	})
	return app
}

func extractBootstrap(t *testing.T, htmlBody string) BootstrapPayload {
	t.Helper()
	const startTag = `<script type="application/json" id="ssr-bootstrap">`
	const endTag = `</script>`
	i := strings.Index(htmlBody, startTag)
	if i < 0 {
		t.Fatalf("missing ssr-bootstrap script tag in HTML")
	}
	rest := htmlBody[i+len(startTag):]
	j := strings.Index(rest, endTag)
	if j < 0 {
		t.Fatalf("missing closing script tag for ssr-bootstrap")
	}
	rawJSON := rest[:j]
	var payload BootstrapPayload
	if err := json.Unmarshal([]byte(rawJSON), &payload); err != nil {
		t.Fatalf("invalid bootstrap JSON: %v\nraw=%s", err, rawJSON)
	}
	return payload
}

// --- Tests ---

func TestSSRPageRenderAndXSSEscaping(t *testing.T) {
	repo := sampleRepo()
	app := newTestApp(repo, RuntimeConfig{
		Enabled:    true,
		PathPrefix: "/dashboard",
		AuthMode:   "none",
	}, nil)

	for _, path := range []string{"/dashboard", "/dashboard/"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		resp, err := app.Test(req)
		if err != nil {
			t.Fatalf("GET %s failed: %v", path, err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s status=%d, want 200", path, resp.StatusCode)
		}
		if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, "text/html") {
			t.Fatalf("GET %s Content-Type=%q, want text/html", path, ct)
		}
		if xfo := resp.Header.Get("X-Frame-Options"); xfo != "SAMEORIGIN" {
			t.Fatalf("X-Frame-Options=%q, want SAMEORIGIN", xfo)
		}

		bodyBytes, _ := io.ReadAll(resp.Body)
		body := string(bodyBytes)

		// Malicious product name must NEVER break out of <script> tag unescaped.
		if strings.Contains(body, `</script><img src=x`) {
			t.Fatalf("XSS payload was not escaped in SSR HTML output")
		}

		boot := extractBootstrap(t, body)
		if boot.BasePath != "/dashboard" {
			t.Fatalf("base_path=%q, want /dashboard", boot.BasePath)
		}
		if boot.ChannelLabels["xhs"] != "小红书" || boot.ChannelLabels["private_site"] != "小程序" {
			t.Fatalf("unexpected channel_labels: %+v", boot.ChannelLabels)
		}
		if boot.Snapshot == nil || !boot.Snapshot.WarehouseHasData || !boot.Snapshot.HasData {
			t.Fatalf("expected populated snapshot, got %+v", boot.Snapshot)
		}
		if len(boot.Snapshot.Summary.Metrics) != len(revenue.AllMetricKeys) {
			t.Fatalf("expected %d summary metrics, got %d", len(revenue.AllMetricKeys), len(boot.Snapshot.Summary.Metrics))
		}
		// Ensure escaped JSON round-trips to the original product name.
		foundXSSProduct := false
		for _, it := range boot.Snapshot.Products.Items {
			if strings.Contains(it.ProductName, "</script><img src=x") {
				foundXSSProduct = true
			}
		}
		if !foundXSSProduct {
			t.Fatalf("expected product name to round-trip cleanly through bootstrap JSON")
		}
	}
}

func TestSSRPageEmptyWarehouseGraceful(t *testing.T) {
	emptyRepo := &fakeRevenueRepo{}
	app := newTestApp(emptyRepo, RuntimeConfig{
		Enabled:    true,
		PathPrefix: "/dashboard",
		AuthMode:   "none",
	}, nil)

	resp, err := app.Test(httptest.NewRequest(http.MethodGet, "/dashboard", nil))
	if err != nil {
		t.Fatalf("GET /dashboard failed: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status=%d, want 200 on empty warehouse", resp.StatusCode)
	}
	b, _ := io.ReadAll(resp.Body)
	boot := extractBootstrap(t, string(b))
	if boot.Snapshot.WarehouseHasData {
		t.Fatalf("expected warehouse_has_data=false on empty DB")
	}
	if boot.Snapshot.HasData {
		t.Fatalf("expected has_data=false on empty DB")
	}
	if boot.Snapshot.Query.EndDate != "2026-12-10" || boot.Snapshot.Query.StartDate != "2026-11-11" {
		t.Fatalf("unexpected default date range: %s..%s", boot.Snapshot.Query.StartDate, boot.Snapshot.Query.EndDate)
	}
}

func TestDashboardAPIEndpoints(t *testing.T) {
	repo := sampleRepo()
	app := newTestApp(repo, RuntimeConfig{
		Enabled:    true,
		PathPrefix: "/dashboard",
		AuthMode:   "none",
	}, nil)

	endpoints := []string{
		"/dashboard/api/filters",
		"/dashboard/api/snapshot?start_date=2026-12-01&end_date=2026-12-02&metric=netRevenue",
		"/dashboard/api/snapshot?start_date=2026-12-01&end_date=2026-12-02&metric=netRefundRate",
		"/dashboard/api/snapshot?start_date=2026-12-01&end_date=2026-12-02&metric=targetRate",
		"/dashboard/api/snapshot?start_date=2026-12-01&end_date=2026-12-02&metric=gapAttr",
		"/dashboard/api/summary?start_date=2026-12-01&end_date=2026-12-02",
		"/dashboard/api/trend?start_date=2026-12-01&end_date=2026-12-02&metric=netRevenue",
		"/dashboard/api/breakdown?start_date=2026-12-01&end_date=2026-12-02&metric=netRevenue&dim=channel&view=summary",
		"/dashboard/api/products?start_date=2026-12-01&end_date=2026-12-02&metric=netRevenue&keyword=LABUBU",
		"/dashboard/api/refund-analysis?start_date=2026-12-01&end_date=2026-12-02&metric=netRefundRate",
		"/dashboard/api/target-gap?start_date=2026-12-01&end_date=2026-12-02",
	}
	for _, ep := range endpoints {
		resp, err := app.Test(httptest.NewRequest(http.MethodGet, ep, nil))
		if err != nil {
			t.Fatalf("GET %s failed: %v", ep, err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s status=%d, want 200", ep, resp.StatusCode)
		}
	}

	// Verify refund snapshot includes refund_analysis and targetRate snapshot includes target_gap.
	resp, _ := app.Test(httptest.NewRequest(http.MethodGet, "/dashboard/api/snapshot?start_date=2026-12-01&end_date=2026-12-02&metric=netRefundRate", nil))
	var refSnap SnapshotOut
	if err := json.NewDecoder(resp.Body).Decode(&refSnap); err != nil {
		t.Fatalf("decode refund snapshot: %v", err)
	}
	resp.Body.Close()
	if refSnap.RefundAnalysis == nil || refSnap.RefundAnalysis.Overview.RefundOrders != 1 {
		t.Fatalf("expected refund_analysis populated, got %+v", refSnap.RefundAnalysis)
	}

	// Invalid input returns 400 on /api/*.
	badResp, err := app.Test(httptest.NewRequest(http.MethodGet, "/dashboard/api/snapshot?metric=notARealMetric", nil))
	if err != nil {
		t.Fatalf("GET invalid metric failed: %v", err)
	}
	badResp.Body.Close()
	if badResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid metric status=%d, want 400", badResp.StatusCode)
	}
}

func TestDashboardAuthModesAndSecurityHeaders(t *testing.T) {
	repo := sampleRepo()

	t.Run("disabled returns 503", func(t *testing.T) {
		app := newTestApp(repo, RuntimeConfig{
			Enabled:    false,
			PathPrefix: "/dashboard",
			AuthMode:   "none",
		}, nil)
		resp, err := app.Test(httptest.NewRequest(http.MethodGet, "/dashboard", nil))
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusServiceUnavailable {
			t.Fatalf("status=%d, want 503", resp.StatusCode)
		}
	})

	t.Run("token mode enforces header/cookie/query and strips query token via redirect", func(t *testing.T) {
		app := newTestApp(repo, RuntimeConfig{
			Enabled:        true,
			PathPrefix:     "/preview-a1b2",
			AuthMode:       "token",
			PreviewToken:   "secret-preview-999",
			FrameAncestors: "'self' https://admin.example.org",
		}, nil)

		// Missing token -> 401
		r1, _ := app.Test(httptest.NewRequest(http.MethodGet, "/preview-a1b2", nil))
		r1.Body.Close()
		if r1.StatusCode != http.StatusUnauthorized {
			t.Fatalf("missing token status=%d, want 401", r1.StatusCode)
		}

		// Wrong header token -> 401
		reqBad := httptest.NewRequest(http.MethodGet, "/preview-a1b2/api/filters", nil)
		reqBad.Header.Set("X-Dashboard-Token", "wrong")
		r2, _ := app.Test(reqBad)
		r2.Body.Close()
		if r2.StatusCode != http.StatusUnauthorized {
			t.Fatalf("wrong token status=%d, want 401", r2.StatusCode)
		}

		// Valid query token on SSR page -> 302 redirect stripping token + sets HttpOnly cookie
		r3, _ := app.Test(httptest.NewRequest(http.MethodGet, "/preview-a1b2?token=secret-preview-999&metric=revenue", nil))
		r3.Body.Close()
		if r3.StatusCode != http.StatusFound {
			t.Fatalf("query token redirect status=%d, want 302", r3.StatusCode)
		}
		loc := r3.Header.Get("Location")
		if loc != "/preview-a1b2?metric=revenue" {
			t.Fatalf("redirect Location=%q, want /preview-a1b2?metric=revenue", loc)
		}
		if csp := r3.Header.Get("Content-Security-Policy"); csp != "frame-ancestors 'self' https://admin.example.org" {
			t.Fatalf("CSP=%q, want frame-ancestors header", csp)
		}
		cookies := r3.Cookies()
		if len(cookies) == 0 || cookies[0].Name != previewTokenCookieName || !cookies[0].HttpOnly {
			t.Fatalf("expected HttpOnly preview token cookie, got %+v", cookies)
		}

		// Subsequent API call with cookie -> 200
		reqCookie := httptest.NewRequest(http.MethodGet, "/preview-a1b2/api/filters", nil)
		reqCookie.AddCookie(cookies[0])
		r4, _ := app.Test(reqCookie)
		r4.Body.Close()
		if r4.StatusCode != http.StatusOK {
			t.Fatalf("cookie auth status=%d, want 200", r4.StatusCode)
		}

		// Header auth -> 200
		reqHdr := httptest.NewRequest(http.MethodGet, "/preview-a1b2/api/filters", nil)
		reqHdr.Header.Set("X-Dashboard-Token", "secret-preview-999")
		r5, _ := app.Test(reqHdr)
		r5.Body.Close()
		if r5.StatusCode != http.StatusOK {
			t.Fatalf("header auth status=%d, want 200", r5.StatusCode)
		}
	})

	t.Run("jwt mode requires valid JWT and permission", func(t *testing.T) {
		sjwt := auth.NewSecureJwtWithExpiry("unit-test-jwt-secret-key-123456", time.Hour)
		origPermFn := auth.GetGrantedPermissions
		auth.GetGrantedPermissions = func(roleSlugs []string) []string {
			if slices.Contains(roleSlugs, "analyst") {
				return []string{"xhs.view"}
			}
			return nil
		}
		defer func() { auth.GetGrantedPermissions = origPermFn }()

		app := newTestApp(repo, RuntimeConfig{
			Enabled:    true,
			PathPrefix: "/dashboard",
			AuthMode:   "jwt",
		}, nil, sjwt.Middleware(), auth.RequirePermission("xhs.view"))

		// Unauthenticated -> 401
		r1, _ := app.Test(httptest.NewRequest(http.MethodGet, "/dashboard/api/filters", nil))
		r1.Body.Close()
		if r1.StatusCode != http.StatusUnauthorized {
			t.Fatalf("unauthenticated jwt status=%d, want 401", r1.StatusCode)
		}

		// Valid JWT with xhs.view -> 200
		tok, err := sjwt.GenToken(&auth.CustomClaims{UserType: "root", UserID: "7", Roles: []string{"analyst"}})
		if err != nil {
			t.Fatalf("generate token: %v", err)
		}
		reqOK := httptest.NewRequest(http.MethodGet, "/dashboard/api/filters", nil)
		reqOK.Header.Set("Authorization", "Bearer "+tok)
		r2, _ := app.Test(reqOK)
		r2.Body.Close()
		if r2.StatusCode != http.StatusOK {
			t.Fatalf("authorized jwt status=%d, want 200", r2.StatusCode)
		}

		// Valid JWT without xhs.view -> 403
		tokNoPerm, err := sjwt.GenToken(&auth.CustomClaims{UserType: "root", UserID: "8", Roles: []string{"guest"}})
		if err != nil {
			t.Fatalf("generate token: %v", err)
		}
		reqForb := httptest.NewRequest(http.MethodGet, "/dashboard/api/filters", nil)
		reqForb.Header.Set("Authorization", "Bearer "+tokNoPerm)
		r3, _ := app.Test(reqForb)
		r3.Body.Close()
		if r3.StatusCode != http.StatusForbidden {
			t.Fatalf("unauthorized role jwt status=%d, want 403", r3.StatusCode)
		}
	})
}

func TestDashboardCacheHitAndFailOpen(t *testing.T) {
	repo := sampleRepo()
	cache := newFakeCache()
	app := newTestApp(repo, RuntimeConfig{
		Enabled:    true,
		PathPrefix: "/dashboard",
		AuthMode:   "none",
		CacheTTL:   60 * time.Second,
	}, cache)

	// 1st API snapshot -> MISS
	r1, err := app.Test(httptest.NewRequest(http.MethodGet, "/dashboard/api/snapshot?start_date=2026-12-01&end_date=2026-12-02", nil))
	if err != nil {
		t.Fatalf("1st snapshot failed: %v", err)
	}
	r1.Body.Close()
	if r1.Header.Get("X-Dashboard-Cache") != "MISS" {
		t.Fatalf("1st request cache header=%q, want MISS", r1.Header.Get("X-Dashboard-Cache"))
	}
	callsAfterFirst := repo.listCalls.Load()

	// 2nd identical API snapshot -> HIT, zero new repo queries
	r2, err := app.Test(httptest.NewRequest(http.MethodGet, "/dashboard/api/snapshot?end_date=2026-12-02&start_date=2026-12-01", nil))
	if err != nil {
		t.Fatalf("2nd snapshot failed: %v", err)
	}
	r2.Body.Close()
	if r2.Header.Get("X-Dashboard-Cache") != "HIT" {
		t.Fatalf("2nd request cache header=%q, want HIT", r2.Header.Get("X-Dashboard-Cache"))
	}
	if repo.listCalls.Load() != callsAfterFirst {
		t.Fatalf("expected cache hit to skip repo calls; before=%d after=%d", callsAfterFirst, repo.listCalls.Load())
	}

	// Cache error fails open -> 200 OK
	cache.getErr = errors.New("redis down")
	r3, err := app.Test(httptest.NewRequest(http.MethodGet, "/dashboard/api/snapshot?start_date=2026-12-01&end_date=2026-12-02", nil))
	if err != nil {
		t.Fatalf("fail-open snapshot failed: %v", err)
	}
	r3.Body.Close()
	if r3.StatusCode != http.StatusOK {
		t.Fatalf("fail-open status=%d, want 200", r3.StatusCode)
	}
}

func TestDashboardV96TabsCleanModeAndSubViews(t *testing.T) {
	repo := sampleRepo()
	gpDraw := decimal.RequireFromString("120.00")
	repo.dwsRows = append(repo.dwsRows,
		revenue.DwsRow{
			BizDate: "2026-12-01", ProfitDate: "2026-12-01", Channel: revenue.ChannelXHS, Stage: revenue.StageBefore,
			Module: "小红书预售商城", IP: "LABUBU", Category: "盲盒",
			ProductKey: "PRE-1", ProductName: "LABUBU 预售款",
			IsPresale: true, IsMixed: true,
			PaidOrders: 0, PrePaidOrders: 2, UnitsSold: 2,
			Revenue: decimal.RequireFromString("400.00"), RefundOrders: 0, RefundAmount: decimal.Zero,
			GrossProfit: nil, ServiceFeeEst: decimal.RequireFromString("24.00"),
		},
		revenue.DwsRow{
			BizDate: "2026-12-02", ProfitDate: "9999-12-31", Channel: revenue.ChannelPrivateSite, Stage: revenue.StageAfter,
			Module: "小程序官方抽赏", IP: "MOLLY", Category: "一番赏",
			ProductKey: "DRAW-1", ProductName: "MOLLY 官方抽赏",
			DrawKind:   revenue.DrawKindOfficial,
			PaidOrders: 8, RepurchaseOrders: 3, UnitsSold: 8,
			Revenue: decimal.RequireFromString("500.00"), RefundOrders: 0, RefundAmount: decimal.Zero,
			GrossProfit: &gpDraw, ServiceFeeEst: decimal.Zero,
		},
	)
	cache := newFakeCache()
	app := newTestApp(repo, RuntimeConfig{
		Enabled:    true,
		PathPrefix: "/dashboard",
		AuthMode:   "none",
		CacheTTL:   60 * time.Second,
	}, cache)

	// SSR page contains V9.6 tab bar, clean mode button, coverage bar, and sub-view containers.
	respHTML, err := app.Test(httptest.NewRequest(http.MethodGet, "/dashboard/?tab=presale&clean_mode=1&start_date=2026-12-01&end_date=2026-12-02", nil))
	if err != nil {
		t.Fatalf("SSR GET failed: %v", err)
	}
	htmlBytes, _ := io.ReadAll(respHTML.Body)
	respHTML.Body.Close()
	if respHTML.StatusCode != http.StatusOK {
		t.Fatalf("SSR status=%d, want 200", respHTML.StatusCode)
	}
	htmlStr := string(htmlBytes)
	for _, marker := range []string{`id="pageTabs"`, `id="btnCleanMode"`, `id="v96coverage"`, `id="page-presale"`, `id="page-draw"`, `id="groupPills"`, `运费`, `交易与用户`, `履约与库存`} {
		if !strings.Contains(htmlStr, marker) {
			t.Fatalf("SSR HTML missing V9.6 marker %s", marker)
		}
	}
	boot := extractBootstrap(t, htmlStr)
	if boot.Snapshot == nil || boot.Snapshot.Query.Tab != "presale" || !boot.Snapshot.Query.CleanMode {
		t.Fatalf("unexpected SSR bootstrap query: %+v", boot.Snapshot)
	}
	if boot.Snapshot.Presale == nil {
		t.Fatalf("expected SSR presale payload when tab=presale")
	}

	// clean_mode=0 vs clean_mode=1 must NOT collide in cache.
	rNorm, _ := app.Test(httptest.NewRequest(http.MethodGet, "/dashboard/api/snapshot?start_date=2026-12-01&end_date=2026-12-02&clean_mode=0", nil))
	var snapNorm SnapshotOut
	_ = json.NewDecoder(rNorm.Body).Decode(&snapNorm)
	rNorm.Body.Close()

	rClean, _ := app.Test(httptest.NewRequest(http.MethodGet, "/dashboard/api/snapshot?start_date=2026-12-01&end_date=2026-12-02&clean_mode=1", nil))
	var snapClean SnapshotOut
	_ = json.NewDecoder(rClean.Body).Decode(&snapClean)
	rClean.Body.Close()

	if rClean.Header.Get("X-Dashboard-Cache") != "MISS" {
		t.Fatalf("clean_mode=1 should miss cache populated by clean_mode=0, got %q", rClean.Header.Get("X-Dashboard-Cache"))
	}
	findMetric := func(s *revenue.SummaryOut, key revenue.MetricKey) *decimal.Decimal {
		if s == nil {
			return nil
		}
		for _, m := range s.Metrics {
			if m.Key == key {
				return m.Value
			}
		}
		return nil
	}
	revClean := findMetric(snapClean.Summary, revenue.MetricRevenue)
	revNorm := findMetric(snapNorm.Summary, revenue.MetricRevenue)
	if revClean == nil || revNorm == nil || !revClean.LessThan(*revNorm) {
		t.Fatalf("clean_mode=1 revenue (%v) should be less than clean_mode=0 (%v)", revClean, revNorm)
	}

	// Dedicated sub-view JSON endpoints: /api/presale and /api/draw
	rPre, _ := app.Test(httptest.NewRequest(http.MethodGet, "/dashboard/api/presale?start_date=2026-12-01&end_date=2026-12-02", nil))
	var preOut revenue.PresaleOverviewOut
	_ = json.NewDecoder(rPre.Body).Decode(&preOut)
	rPre.Body.Close()
	if rPre.StatusCode != http.StatusOK || !preOut.HasData || len(preOut.Cards) == 0 || preOut.Cards[0].Value == nil || !preOut.Cards[0].Value.Equal(decimal.RequireFromString("400.00")) {
		t.Fatalf("unexpected /api/presale: status=%d out=%+v", rPre.StatusCode, preOut)
	}

	rDraw, _ := app.Test(httptest.NewRequest(http.MethodGet, "/dashboard/api/draw?start_date=2026-12-01&end_date=2026-12-02", nil))
	var drawOut revenue.DrawOverviewOut
	_ = json.NewDecoder(rDraw.Body).Decode(&drawOut)
	rDraw.Body.Close()
	if rDraw.StatusCode != http.StatusOK || !drawOut.OfficialWaitingNetRev.Equal(decimal.RequireFromString("500.00")) {
		t.Fatalf("unexpected /api/draw: status=%d out=%+v", rDraw.StatusCode, drawOut)
	}
}

func TestDashboardHTMLRequestLifecycleAndBusyErrorControls(t *testing.T) {
	repo := sampleRepo()
	app := newTestApp(repo, RuntimeConfig{
		Enabled:    true,
		PathPrefix: "/dashboard",
		AuthMode:   "none",
	}, nil)

	resp, err := app.Test(httptest.NewRequest(http.MethodGet, "/dashboard", nil))
	if err != nil {
		t.Fatalf("GET /dashboard failed: %v", err)
	}
	bodyBytes, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status=%d, want 200", resp.StatusCode)
	}
	html := string(bodyBytes)

	// Guard against regression to the single-boolean setLoading / un-invalidated abort pattern.
	for _, forbidden := range []string{`function setLoading(`, `let snapshotAbort`, `let prodAbort`, `const dimAborts`} {
		if strings.Contains(html, forbidden) {
			t.Fatalf("SSR HTML still contains legacy request-state construct %q", forbidden)
		}
	}

	// Ensure token-tracked loading, epoch/sub-request cancellation, tab local loading/error,
	// card busy/error markers, and scoped retry hooks are present.
	required := []string{
		`activeLoadTokens`,
		`beginLoading()`,
		`endLoading(`,
		`filterEpoch`,
		`abortAllRequests()`,
		`abortSubRequests()`,
		`renderTabLoading(`,
		`renderTabError(`,
		`setPageBusy(`,
		`setDimBusy(`,
		`setProductsBusy(`,
		`setCardError(`,
		`hideErrorIfMatches(`,
		`id="err-dim-channel"`,
		`id="err-dim-ip"`,
		`id="err-dim-category"`,
		`id="err-dim-module"`,
		`id="err-product"`,
		`card-busy-tag`,
		`aria-busy`,
	}
	for _, marker := range required {
		if !strings.Contains(html, marker) {
			t.Fatalf("SSR HTML missing required lifecycle/UI marker %q", marker)
		}
	}
}
