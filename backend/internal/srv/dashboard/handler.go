package dashboard

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/service/revenue"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/srv/internal"

	"github.com/gofiber/fiber/v3"
	"github.com/natholdallas/natools4go/fext"
)

const (
	defaultWindowDays      = 30
	defaultProductsTopN    = 8
	expandedProductsLimit  = 200
	maxProductsPageNumber  = 1_000_000
	defaultBreakdownTopN   = 8
	defaultDashboardMetric = revenue.MetricNetRevenue
)

// ChannelLabels maps canonical backend channel identifiers to UI display labels (Q3 decision).
var ChannelLabels = map[string]string{
	revenue.ChannelXHS:         "小红书",
	revenue.ChannelPrivateSite: "小程序",
	revenue.ChannelDouyin:      "抖音",
}

// SnapshotQuery captures the normalized filter and view state rendered by SSR or /api/snapshot.
type SnapshotQuery struct {
	Tab          string            `json:"tab,omitempty"` // revenue | presale | draw
	Metric       revenue.MetricKey `json:"metric"`
	StartDate    string            `json:"start_date"`
	EndDate      string            `json:"end_date"`
	CompareStart string            `json:"compare_start"`
	CompareEnd   string            `json:"compare_end"`
	Stage        string            `json:"stage"`
	CleanMode    bool              `json:"clean_mode,omitempty"`
	Channels     []string          `json:"channels,omitempty"`
	Modules      []string          `json:"modules,omitempty"`
	IPs          []string          `json:"ips,omitempty"`
	Categories   []string          `json:"categories,omitempty"`
	DimViews     map[string]string `json:"dim_views,omitempty"`
	Keyword      string            `json:"keyword,omitempty"`
	Expanded     bool              `json:"expanded,omitempty"`
}

// SnapshotOut bundles all analytics payloads required to paint the revenue dashboard in one round-trip.
type SnapshotOut struct {
	GeneratedAt      time.Time                        `json:"generated_at"`
	WarehouseHasData bool                             `json:"warehouse_has_data"`
	HasData          bool                             `json:"has_data"`
	Filters          *revenue.FiltersOut              `json:"filters"`
	Query            SnapshotQuery                    `json:"query"`
	Summary          *revenue.SummaryOut              `json:"summary"`
	Trend            *revenue.TrendOut                `json:"trend"`
	Breakdowns       map[string]*revenue.BreakdownOut `json:"breakdowns"`
	Products         *revenue.ProductsOut             `json:"products,omitempty"`
	RefundAnalysis   *revenue.RefundAnalysisOut       `json:"refund_analysis,omitempty"`
	TargetGap        *revenue.TargetGapOut            `json:"target_gap,omitempty"`
	Presale          *revenue.PresaleOverviewOut      `json:"presale,omitempty"`
	Draw             *revenue.DrawOverviewOut         `json:"draw,omitempty"`
}

// BootstrapPayload is embedded directly into the SSR HTML document inside <script type="application/json">.
type BootstrapPayload struct {
	BasePath      string            `json:"base_path"`
	ChannelLabels map[string]string `json:"channel_labels"`
	DefaultMetric revenue.MetricKey `json:"default_metric"`
	Snapshot      *SnapshotOut      `json:"snapshot"`
}

type pageTemplateData struct {
	Title         string
	BootstrapJSON template.JS
}

type dashboardHandler struct {
	cfgProvider RuntimeConfigProvider
	engine      *revenue.Engine
	cache       SnapshotCache
	nowFunc     func() time.Time
	tmpl        *template.Template
}

func newDashboardHandler(deps Deps, tmpl *template.Template) *dashboardHandler {
	nowFn := deps.NowFunc
	if nowFn == nil {
		nowFn = time.Now
	}
	return &dashboardHandler{
		cfgProvider: deps.ConfigProvider,
		engine:      deps.Engine,
		cache:       deps.Cache,
		nowFunc:     nowFn,
		tmpl:        tmpl,
	}
}

func (h *dashboardHandler) Page(c fiber.Ctx) error {
	ctx := c.Context()
	cfg := h.cfgProvider()

	// For top-level SSR page loads, invalid optional query params fall back gracefully to defaults
	// so bookmarked or shared URLs always render cleanly.
	var snap *SnapshotOut
	cacheKey := buildCacheKey("ssr-snapshot", canonicalQueryString(c.Queries()))
	if cfg.CacheTTL > 0 {
		if raw, hit := getCachedJSON(ctx, h.cache, cacheKey); hit {
			var cached SnapshotOut
			if uerr := json.Unmarshal(raw, &cached); uerr == nil {
				snap = &cached
				c.Set("X-Dashboard-Cache", "HIT")
			}
		}
	}
	if snap == nil {
		var err error
		snap, err = h.buildSnapshot(ctx, c, true)
		if err != nil {
			return mapRevenueError(err)
		}
		if cfg.CacheTTL > 0 {
			if raw, merr := json.Marshal(snap); merr == nil {
				setCachedJSON(ctx, h.cache, cacheKey, raw, cfg.CacheTTL)
			}
			c.Set("X-Dashboard-Cache", "MISS")
		}
	}

	payload := BootstrapPayload{
		BasePath:      cfg.PathPrefix,
		ChannelLabels: cloneStringMap(ChannelLabels),
		DefaultMetric: defaultDashboardMetric,
		Snapshot:      snap,
	}
	safeJSON, err := marshalSafeScriptJSON(payload)
	if err != nil {
		return &fext.Fail{
			Status:  fiber.StatusInternalServerError,
			Code:    internal.OperationFailed,
			Message: "Failed to serialize dashboard bootstrap payload",
			System:  err,
		}
	}

	var buf bytes.Buffer
	if err := h.tmpl.Execute(&buf, pageTemplateData{
		Title:         "潮玩零售数据看板 · 营收与售后",
		BootstrapJSON: safeJSON,
	}); err != nil {
		return &fext.Fail{
			Status:  fiber.StatusInternalServerError,
			Code:    internal.OperationFailed,
			Message: "Failed to render dashboard template",
			System:  err,
		}
	}

	c.Set(fiber.HeaderContentType, "text/html; charset=utf-8")
	c.Set(fiber.HeaderCacheControl, "no-store")
	return c.Send(buf.Bytes())
}

func (h *dashboardHandler) Snapshot(c fiber.Ctx) error {
	return h.serveCachedJSON(c, "snapshot", func(ctx context.Context) (any, error) {
		return h.buildSnapshot(ctx, c, false)
	})
}

func (h *dashboardHandler) Filters(c fiber.Ctx) error {
	return h.serveCachedJSON(c, "filters", func(ctx context.Context) (any, error) {
		return h.engine.Filters(ctx, nil)
	})
}

func (h *dashboardHandler) Summary(c fiber.Ctx) error {
	return h.serveCachedJSON(c, "summary", func(ctx context.Context) (any, error) {
		f, err := h.parseStrictFilter(c)
		if err != nil {
			return nil, err
		}
		return h.engine.Summary(ctx, f)
	})
}

func (h *dashboardHandler) Trend(c fiber.Ctx) error {
	return h.serveCachedJSON(c, "trend", func(ctx context.Context) (any, error) {
		f, err := h.parseStrictFilter(c)
		if err != nil {
			return nil, err
		}
		metric := revenue.MetricKey(strings.TrimSpace(c.Query("metric")))
		return h.engine.Trend(ctx, f, metric)
	})
}

func (h *dashboardHandler) Breakdown(c fiber.Ctx) error {
	return h.serveCachedJSON(c, "breakdown", func(ctx context.Context) (any, error) {
		f, err := h.parseStrictFilter(c)
		if err != nil {
			return nil, err
		}
		var topN int
		if raw := strings.TrimSpace(c.Query("top_n")); raw != "" {
			v, perr := strconv.Atoi(raw)
			if perr != nil || v <= 0 {
				return nil, fmt.Errorf("%w: top_n must be a positive integer", revenue.ErrInvalidInput)
			}
			topN = v
		}
		req := revenue.BreakdownRequest{
			Metric: revenue.MetricKey(strings.TrimSpace(c.Query("metric"))),
			Dim:    strings.TrimSpace(c.Query("dim")),
			View:   strings.TrimSpace(c.Query("view")),
			TopN:   topN,
		}
		return h.engine.Breakdown(ctx, f, req)
	})
}

func (h *dashboardHandler) Products(c fiber.Ctx) error {
	return h.serveCachedJSON(c, "products", func(ctx context.Context) (any, error) {
		f, err := h.parseStrictFilter(c)
		if err != nil {
			return nil, err
		}
		var minSample *int
		if raw := strings.TrimSpace(c.Query("min_sample")); raw != "" {
			v, perr := strconv.Atoi(raw)
			if perr != nil || v < 0 {
				return nil, fmt.Errorf("%w: min_sample must be a non-negative integer", revenue.ErrInvalidInput)
			}
			minSample = &v
		}
		var page, pageSize int
		if raw := strings.TrimSpace(c.Query("page")); raw != "" {
			v, perr := strconv.Atoi(raw)
			if perr != nil || v <= 0 || v > maxProductsPageNumber {
				return nil, fmt.Errorf("%w: page must be between 1 and %d", revenue.ErrInvalidInput, maxProductsPageNumber)
			}
			page = v
		}
		if raw := strings.TrimSpace(c.Query("page_size")); raw != "" {
			v, perr := strconv.Atoi(raw)
			if perr != nil || v <= 0 {
				return nil, fmt.Errorf("%w: page_size must be a positive integer", revenue.ErrInvalidInput)
			}
			pageSize = v
		}
		req := revenue.ProductsRequest{
			Metric:    revenue.MetricKey(strings.TrimSpace(c.Query("metric"))),
			Keyword:   strings.TrimSpace(c.Query("keyword")),
			MinSample: minSample,
			Page:      page,
			PageSize:  pageSize,
		}
		return h.engine.Products(ctx, f, req)
	})
}

func (h *dashboardHandler) RefundAnalysis(c fiber.Ctx) error {
	return h.serveCachedJSON(c, "refund-analysis", func(ctx context.Context) (any, error) {
		f, err := h.parseStrictFilter(c)
		if err != nil {
			return nil, err
		}
		metric := revenue.MetricKey(strings.TrimSpace(c.Query("metric")))
		if metric == "" {
			metric = revenue.MetricNetRefundRate
		}
		return h.engine.RefundAnalysis(ctx, f, metric)
	})
}

func (h *dashboardHandler) TargetGap(c fiber.Ctx) error {
	return h.serveCachedJSON(c, "target-gap", func(ctx context.Context) (any, error) {
		f, err := h.parseStrictFilter(c)
		if err != nil {
			return nil, err
		}
		return h.engine.TargetGap(ctx, f)
	})
}

func (h *dashboardHandler) Presale(c fiber.Ctx) error {
	return h.serveCachedJSON(c, "presale", func(ctx context.Context) (any, error) {
		f, err := h.parseStrictFilter(c)
		if err != nil {
			return nil, err
		}
		return h.engine.PresaleOverview(ctx, f)
	})
}

func (h *dashboardHandler) Draw(c fiber.Ctx) error {
	return h.serveCachedJSON(c, "draw", func(ctx context.Context) (any, error) {
		f, err := h.parseStrictFilter(c)
		if err != nil {
			return nil, err
		}
		return h.engine.DrawOverview(ctx, f)
	})
}

func (h *dashboardHandler) serveCachedJSON(c fiber.Ctx, endpoint string, compute func(context.Context) (any, error)) error {
	cfg := h.cfgProvider()
	cacheKey := buildCacheKey(endpoint, canonicalQueryString(c.Queries()))
	if cfg.CacheTTL > 0 {
		if raw, hit := getCachedJSON(c.Context(), h.cache, cacheKey); hit {
			c.Set(fiber.HeaderContentType, fiber.MIMEApplicationJSONCharsetUTF8)
			c.Set("X-Dashboard-Cache", "HIT")
			return c.Send(raw)
		}
	}

	out, err := compute(c.Context())
	if err != nil {
		return mapRevenueError(err)
	}

	raw, err := json.Marshal(out)
	if err != nil {
		return &fext.Fail{
			Status:  fiber.StatusInternalServerError,
			Code:    internal.OperationFailed,
			Message: "Failed to serialize dashboard response",
			System:  err,
		}
	}
	if cfg.CacheTTL > 0 {
		setCachedJSON(c.Context(), h.cache, cacheKey, raw, cfg.CacheTTL)
		c.Set("X-Dashboard-Cache", "MISS")
	}
	c.Set(fiber.HeaderContentType, fiber.MIMEApplicationJSONCharsetUTF8)
	return c.Send(raw)
}

func (h *dashboardHandler) parseStrictFilter(c fiber.Ctx) (revenue.Filter, error) {
	return revenue.Filter{
		StartDate:    strings.TrimSpace(c.Query("start_date")),
		EndDate:      strings.TrimSpace(c.Query("end_date")),
		CompareStart: strings.TrimSpace(c.Query("compare_start")),
		CompareEnd:   strings.TrimSpace(c.Query("compare_end")),
		Stage:        strings.TrimSpace(c.Query("stage")),
		Channels:     parseCSVParam(c.Query("channels")),
		Modules:      parseCSVParam(c.Query("modules")),
		IPs:          parseCSVParam(c.Query("ips")),
		Categories:   parseCSVParam(c.Query("categories")),
		Groups:       parseCSVParam(c.Query("groups")),
		CleanMode:    parseBoolParam(c.Query("clean_mode")),
	}, nil
}

func (h *dashboardHandler) buildSnapshot(ctx context.Context, c fiber.Ctx, lenient bool) (*SnapshotOut, error) {
	filters, err := h.engine.Filters(ctx, nil)
	if err != nil {
		return nil, err
	}
	if filters == nil {
		filters = &revenue.FiltersOut{Stages: []string{revenue.StageAll, revenue.StageBefore, revenue.StageAfter}}
	}

	metric := revenue.MetricKey(strings.TrimSpace(c.Query("metric")))
	if metric == "" {
		metric = defaultDashboardMetric
	} else if !revenue.IsValidMetric(metric) {
		if lenient {
			metric = defaultDashboardMetric
		} else {
			return nil, fmt.Errorf("%w: unsupported metric %q", revenue.ErrInvalidInput, metric)
		}
	}

	startDate := strings.TrimSpace(c.Query("start_date"))
	endDate := strings.TrimSpace(c.Query("end_date"))
	compareStart := strings.TrimSpace(c.Query("compare_start"))
	compareEnd := strings.TrimSpace(c.Query("compare_end"))
	stage := strings.TrimSpace(c.Query("stage"))

	if startDate == "" || endDate == "" {
		defStart, defEnd := h.defaultDateRange(filters)
		if startDate == "" {
			startDate = defStart
		}
		if endDate == "" {
			endDate = defEnd
		}
	}
	if stage == "" {
		stage = revenue.StageAll
	}

	tab := strings.ToLower(strings.TrimSpace(c.Query("tab")))
	if tab != "presale" && tab != "draw" {
		tab = "revenue"
	}
	cleanMode := parseBoolParam(c.Query("clean_mode"))

	f := revenue.Filter{
		StartDate:    startDate,
		EndDate:      endDate,
		CompareStart: compareStart,
		CompareEnd:   compareEnd,
		Stage:        stage,
		Channels:     parseCSVParam(c.Query("channels")),
		Modules:      parseCSVParam(c.Query("modules")),
		IPs:          parseCSVParam(c.Query("ips")),
		Categories:   parseCSVParam(c.Query("categories")),
		CleanMode:    cleanMode,
	}
	rf, err := revenue.ResolveFilter(f)
	if err != nil {
		if !lenient {
			return nil, err
		}
		defStart, defEnd := h.defaultDateRange(filters)
		f.StartDate = defStart
		f.EndDate = defEnd
		f.CompareStart = ""
		f.CompareEnd = ""
		f.Stage = revenue.StageAll
		rf, err = revenue.ResolveFilter(f)
		if err != nil {
			return nil, err
		}
	}

	keyword := strings.TrimSpace(c.Query("keyword"))
	expanded := parseBoolParam(c.Query("expanded"))
	dimViews := parseDimViews(c)

	def := revenue.MetricDefs[metric]
	var (
		wg           sync.WaitGroup
		mu           sync.Mutex
		firstErr     error
		summaryOut   *revenue.SummaryOut
		trendOut     *revenue.TrendOut
		breakdowns   = make(map[string]*revenue.BreakdownOut, len(def.AllowedDims))
		productsOut  *revenue.ProductsOut
		refundOut    *revenue.RefundAnalysisOut
		targetGapOut *revenue.TargetGapOut
		presaleOut   *revenue.PresaleOverviewOut
		drawOut      *revenue.DrawOverviewOut
	)
	recordErr := func(e error) {
		if e == nil {
			return
		}
		mu.Lock()
		if firstErr == nil {
			firstErr = e
		}
		mu.Unlock()
	}

	wg.Add(1)
	go func() {
		defer wg.Done()
		res, e := h.engine.Summary(ctx, f)
		if e != nil {
			recordErr(e)
			return
		}
		mu.Lock()
		summaryOut = res
		mu.Unlock()
	}()

	wg.Add(1)
	go func() {
		defer wg.Done()
		res, e := h.engine.Trend(ctx, f, metric)
		if e != nil {
			recordErr(e)
			return
		}
		mu.Lock()
		trendOut = res
		mu.Unlock()
	}()

	for _, dim := range def.AllowedDims {
		dim := dim
		view := dimViews[dim]
		if view != revenue.ViewTrend {
			view = revenue.ViewSummary
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, e := h.engine.Breakdown(ctx, f, revenue.BreakdownRequest{
				Metric: metric,
				Dim:    dim,
				View:   view,
				TopN:   defaultBreakdownTopN,
			})
			if e != nil {
				recordErr(e)
				return
			}
			mu.Lock()
			breakdowns[dim] = res
			mu.Unlock()
		}()
	}

	if def.SupportsProducts {
		pageSize := defaultProductsTopN
		if expanded {
			pageSize = expandedProductsLimit
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, e := h.engine.Products(ctx, f, revenue.ProductsRequest{
				Metric:   metric,
				Keyword:  keyword,
				Page:     1,
				PageSize: pageSize,
			})
			if e != nil {
				recordErr(e)
				return
			}
			mu.Lock()
			productsOut = res
			mu.Unlock()
		}()
	}

	if isRefundMetric(metric) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, e := h.engine.RefundAnalysis(ctx, f, metric)
			if e != nil {
				recordErr(e)
				return
			}
			mu.Lock()
			refundOut = res
			mu.Unlock()
		}()
	}

	if metric == revenue.MetricTargetRate || metric == revenue.MetricGapAttr {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, e := h.engine.TargetGap(ctx, f)
			if e != nil {
				recordErr(e)
				return
			}
			mu.Lock()
			targetGapOut = res
			mu.Unlock()
		}()
	}

	if tab == "presale" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, e := h.engine.PresaleOverview(ctx, f)
			if e != nil {
				recordErr(e)
				return
			}
			mu.Lock()
			presaleOut = res
			mu.Unlock()
		}()
	}
	if tab == "draw" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, e := h.engine.DrawOverview(ctx, f)
			if e != nil {
				recordErr(e)
				return
			}
			mu.Lock()
			drawOut = res
			mu.Unlock()
		}()
	}

	wg.Wait()
	if firstErr != nil {
		return nil, firstErr
	}

	warehouseHasData := filters.MinDate != "" && filters.MaxDate != ""
	hasData := warehouseHasData && summaryHasActivity(summaryOut)

	return &SnapshotOut{
		GeneratedAt:      h.nowFunc().In(revenue.ShanghaiLocation()),
		WarehouseHasData: warehouseHasData,
		HasData:          hasData,
		Filters:          filters,
		Query: SnapshotQuery{
			Tab:          tab,
			Metric:       metric,
			StartDate:    rf.StartDate,
			EndDate:      rf.EndDate,
			CompareStart: rf.CompareStart,
			CompareEnd:   rf.CompareEnd,
			Stage:        rf.Stage,
			CleanMode:    rf.CleanMode,
			Channels:     rf.Channels,
			Modules:      rf.Modules,
			IPs:          rf.IPs,
			Categories:   rf.Categories,
			DimViews:     dimViews,
			Keyword:      keyword,
			Expanded:     expanded,
		},
		Summary:        summaryOut,
		Trend:          trendOut,
		Breakdowns:     breakdowns,
		Products:       productsOut,
		RefundAnalysis: refundOut,
		TargetGap:      targetGapOut,
		Presale:        presaleOut,
		Draw:           drawOut,
	}, nil
}

func (h *dashboardHandler) defaultDateRange(filters *revenue.FiltersOut) (string, string) {
	loc := revenue.ShanghaiLocation()
	if filters != nil && filters.MaxDate != "" {
		if maxT, err := revenue.ParseDate(filters.MaxDate); err == nil {
			startT := maxT.AddDate(0, 0, -(defaultWindowDays - 1))
			if filters.MinDate != "" {
				if minT, merr := revenue.ParseDate(filters.MinDate); merr == nil && startT.Before(minT) {
					startT = minT
				}
			}
			return startT.Format("2006-01-02"), maxT.Format("2006-01-02")
		}
	}
	today := h.nowFunc().In(loc)
	endT := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, loc)
	startT := endT.AddDate(0, 0, -(defaultWindowDays - 1))
	return startT.Format("2006-01-02"), endT.Format("2006-01-02")
}

func isRefundMetric(metric revenue.MetricKey) bool {
	return metric == revenue.MetricRefundOrders ||
		metric == revenue.MetricRefundAmount ||
		metric == revenue.MetricNetRefundRate
}

func summaryHasActivity(s *revenue.SummaryOut) bool {
	if s == nil {
		return false
	}
	for _, card := range s.Metrics {
		if card.HasSample && card.Value != nil && !card.Value.IsZero() {
			return true
		}
	}
	return false
}

func parseDimViews(c fiber.Ctx) map[string]string {
	out := map[string]string{
		revenue.DimChannel:  revenue.ViewSummary,
		revenue.DimIP:       revenue.ViewSummary,
		revenue.DimCategory: revenue.ViewSummary,
		revenue.DimModule:   revenue.ViewSummary,
	}
	for dim := range out {
		v := strings.ToLower(strings.TrimSpace(c.Query("view_" + dim)))
		if v == revenue.ViewTrend {
			out[dim] = revenue.ViewTrend
		}
	}
	return out
}

func parseCSVParam(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	seen := make(map[string]struct{}, len(parts))
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		v := strings.TrimSpace(p)
		if v == "" {
			continue
		}
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func parseBoolParam(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func canonicalQueryString(q map[string]string) string {
	if len(q) == 0 {
		return ""
	}
	keys := make([]string, 0, len(q))
	for k := range q {
		if strings.EqualFold(k, "token") {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for i, k := range keys {
		if i > 0 {
			b.WriteByte('&')
		}
		b.WriteString(k)
		b.WriteByte('=')
		b.WriteString(q[k])
	}
	return b.String()
}

func marshalSafeScriptJSON(v any) (template.JS, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	// encoding/json escapes <, >, & as \u003c, \u003e, \u0026; also neutralize JS line separators.
	s := string(raw)
	s = strings.ReplaceAll(s, "\u2028", `\u2028`)
	s = strings.ReplaceAll(s, "\u2029", `\u2029`)
	return template.JS(s), nil
}

func cloneStringMap(src map[string]string) map[string]string {
	out := make(map[string]string, len(src))
	for k, v := range src {
		out[k] = v
	}
	return out
}

func mapRevenueError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, revenue.ErrInvalidInput) {
		return &fext.Fail{
			Status:  fiber.StatusBadRequest,
			Code:    internal.InvalidData,
			Message: err.Error(),
		}
	}
	return &fext.Fail{
		Status:  fiber.StatusInternalServerError,
		Code:    internal.OperationFailed,
		Message: "Dashboard revenue query failed",
		System:  err,
	}
}
