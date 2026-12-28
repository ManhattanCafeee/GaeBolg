package open

import (
	"errors"
	"strconv"
	"strings"

	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/service/revenue"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/srv/internal"

	"github.com/gofiber/fiber/v3"
	"github.com/natholdallas/natools4go/fext"
)

const maxProductsPage = 1_000_000

type revenueHandler struct {
	engine *revenue.Engine
}

func parseBoolQuery(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func (h *revenueHandler) parseFilter(c fiber.Ctx) (revenue.Filter, error) {
	client := ClientFromCtx(c)
	if client == nil {
		return revenue.Filter{}, &fext.Fail{
			Status:  fiber.StatusUnauthorized,
			Code:    internal.Unauthorized,
			Message: "Missing authenticated client context",
		}
	}
	channels, err := resolveAuthorizedChannels(parseCSVParam(c.Query("channels")), client.AllowedChannels)
	if err != nil {
		return revenue.Filter{}, err
	}
	return revenue.Filter{
		StartDate:    strings.TrimSpace(c.Query("start_date")),
		EndDate:      strings.TrimSpace(c.Query("end_date")),
		CompareStart: strings.TrimSpace(c.Query("compare_start")),
		CompareEnd:   strings.TrimSpace(c.Query("compare_end")),
		Stage:        strings.TrimSpace(c.Query("stage")),
		Channels:     channels,
		Modules:      parseCSVParam(c.Query("modules")),
		IPs:          parseCSVParam(c.Query("ips")),
		Categories:   parseCSVParam(c.Query("categories")),
		Groups:       parseCSVParam(c.Query("groups")),
		CleanMode:    parseBoolQuery(c.Query("clean_mode")),
	}, nil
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
		Message: "Revenue query failed",
		System:  err,
	}
}

// @Summary		Revenue & Operations Summary (25 V9.6 Metrics across 4 Groups)
// @Description	Returns V9.6 metric cards across amount, freight, trade, and fulfill groups (all 25 by default, filterable via groups) with period comparison and definitions.
// @Tags			open-revenue
// @ID				OpenRevenue__summary
// @Produce		json
// @Security		OpenAppKey || OpenTimestamp || OpenNonce || OpenSignature
// @Param			start_date		query	string	true	"Current period start date (YYYY-MM-DD)"
// @Param			end_date		query	string	true	"Current period end date (YYYY-MM-DD)"
// @Param			compare_start	query	string	false	"Compare period start date (YYYY-MM-DD)"
// @Param			compare_end		query	string	false	"Compare period end date (YYYY-MM-DD)"
// @Param			stage			query	string	false	"Receipt stage filter (all|before|after)"	default(all)
// @Param			channels		query	string	false	"Comma-separated channel list (defaults to client allowed_channels)"
// @Param			modules			query	string	false	"Comma-separated business module list"
// @Param			ips				query	string	false	"Comma-separated IP list"
// @Param			categories		query	string	false	"Comma-separated category list"
// @Param			groups			query	string	false	"Comma-separated metric groups (amount|freight|trade|fulfill|all; defaults to all)"
// @Param			clean_mode		query	bool	false	"V9.6 clean mode: exclude presale lines and open official-draw batches"
// @Success		200	{object}	revenue.SummaryOut
// @Failure		400	{object}	fext.Fail
// @Failure		401	{object}	fext.Fail
// @Failure		403	{object}	fext.Fail
// @Failure		429	{object}	fext.Fail
// @Failure		500	{object}	fext.Fail
// @Failure		503	{object}	fext.Fail
// @Router			/open/api/v1/revenue/summary [get]
func (h *revenueHandler) Summary(c fiber.Ctx) error {
	f, err := h.parseFilter(c)
	if err != nil {
		return err
	}
	out, err := h.engine.Summary(c.Context(), f)
	if err != nil {
		return mapRevenueError(err)
	}
	return c.JSON(out)
}

// @Summary		Single-Metric Revenue Trend
// @Description	Returns daily (or cumulative for targetRate/gapAttr) trend series with day-index alignment.
// @Tags			open-revenue
// @ID				OpenRevenue__trend
// @Produce		json
// @Security		OpenAppKey || OpenTimestamp || OpenNonce || OpenSignature
// @Param			metric			query	string	true	"Metric key (any of the 25 V9.6 metrics across amount/freight/trade/fulfill)"
// @Param			start_date		query	string	true	"Current period start date (YYYY-MM-DD)"
// @Param			end_date		query	string	true	"Current period end date (YYYY-MM-DD)"
// @Param			compare_start	query	string	false	"Compare period start date (YYYY-MM-DD)"
// @Param			compare_end		query	string	false	"Compare period end date (YYYY-MM-DD)"
// @Param			stage			query	string	false	"Receipt stage filter (all|before|after)"	default(all)
// @Param			channels		query	string	false	"Comma-separated channel list"
// @Param			modules			query	string	false	"Comma-separated business module list"
// @Param			ips				query	string	false	"Comma-separated IP list"
// @Param			categories		query	string	false	"Comma-separated category list"
// @Param			clean_mode		query	bool	false	"V9.6 clean mode: exclude presale lines and open official-draw batches"
// @Success		200	{object}	revenue.TrendOut
// @Failure		400	{object}	fext.Fail
// @Failure		401	{object}	fext.Fail
// @Failure		403	{object}	fext.Fail
// @Failure		429	{object}	fext.Fail
// @Failure		500	{object}	fext.Fail
// @Failure		503	{object}	fext.Fail
// @Router			/open/api/v1/revenue/trend [get]
func (h *revenueHandler) Trend(c fiber.Ctx) error {
	f, err := h.parseFilter(c)
	if err != nil {
		return err
	}
	metric := revenue.MetricKey(strings.TrimSpace(c.Query("metric")))
	out, err := h.engine.Trend(c.Context(), f, metric)
	if err != nil {
		return mapRevenueError(err)
	}
	return c.JSON(out)
}

// @Summary		Single-Metric Dimensional Breakdown
// @Description	Breaks down a metric by channel, ip, category, or module in summary (TopN + Other) or daily trend view.
// @Tags			open-revenue
// @ID				OpenRevenue__breakdown
// @Produce		json
// @Security		OpenAppKey || OpenTimestamp || OpenNonce || OpenSignature
// @Param			metric			query	string	true	"Metric key"
// @Param			dim				query	string	true	"Dimension (channel|ip|category|module)"
// @Param			view			query	string	false	"View mode (summary|trend)"	default(summary)
// @Param			top_n			query	int		false	"Top N items before bucketing into Other"	default(8)
// @Param			start_date		query	string	true	"Current period start date (YYYY-MM-DD)"
// @Param			end_date		query	string	true	"Current period end date (YYYY-MM-DD)"
// @Param			compare_start	query	string	false	"Compare period start date (YYYY-MM-DD)"
// @Param			compare_end		query	string	false	"Compare period end date (YYYY-MM-DD)"
// @Param			stage			query	string	false	"Receipt stage filter (all|before|after)"	default(all)
// @Param			channels		query	string	false	"Comma-separated channel list"
// @Param			modules			query	string	false	"Comma-separated business module list"
// @Param			ips				query	string	false	"Comma-separated IP list"
// @Param			categories		query	string	false	"Comma-separated category list"
// @Param			clean_mode		query	bool	false	"V9.6 clean mode: exclude presale lines and open official-draw batches"
// @Success		200	{object}	revenue.BreakdownOut
// @Failure		400	{object}	fext.Fail
// @Failure		401	{object}	fext.Fail
// @Failure		403	{object}	fext.Fail
// @Failure		429	{object}	fext.Fail
// @Failure		500	{object}	fext.Fail
// @Failure		503	{object}	fext.Fail
// @Router			/open/api/v1/revenue/breakdown [get]
func (h *revenueHandler) Breakdown(c fiber.Ctx) error {
	f, err := h.parseFilter(c)
	if err != nil {
		return err
	}
	var topN int
	if raw := strings.TrimSpace(c.Query("top_n")); raw != "" {
		v, perr := strconv.Atoi(raw)
		if perr != nil || v <= 0 {
			return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: "top_n must be a positive integer"}
		}
		topN = v
	}
	req := revenue.BreakdownRequest{
		Metric: revenue.MetricKey(strings.TrimSpace(c.Query("metric"))),
		Dim:    strings.TrimSpace(c.Query("dim")),
		View:   strings.TrimSpace(c.Query("view")),
		TopN:   topN,
	}
	out, err := h.engine.Breakdown(c.Context(), f, req)
	if err != nil {
		return mapRevenueError(err)
	}
	return c.JSON(out)
}

// @Summary		Single-Metric Product Ranking
// @Description	Ranks products for a metric with MIN_SAMPLE filtering for ratio metrics, keyword search, and pagination.
// @Tags			open-revenue
// @ID				OpenRevenue__products
// @Produce		json
// @Security		OpenAppKey || OpenTimestamp || OpenNonce || OpenSignature
// @Param			metric			query	string	true	"Metric key"
// @Param			keyword			query	string	false	"Product name or product key keyword"
// @Param			min_sample		query	int		false	"Minimum paid_orders sample threshold (defaults to 10 for ratio metrics)"
// @Param			page			query	int		false	"Page number (1..1000000)"	default(1)
// @Param			page_size		query	int		false	"Page size (max 200)"	default(20)
// @Param			start_date		query	string	true	"Current period start date (YYYY-MM-DD)"
// @Param			end_date		query	string	true	"Current period end date (YYYY-MM-DD)"
// @Param			compare_start	query	string	false	"Compare period start date (YYYY-MM-DD)"
// @Param			compare_end		query	string	false	"Compare period end date (YYYY-MM-DD)"
// @Param			stage			query	string	false	"Receipt stage filter (all|before|after)"	default(all)
// @Param			channels		query	string	false	"Comma-separated channel list"
// @Param			modules			query	string	false	"Comma-separated business module list"
// @Param			ips				query	string	false	"Comma-separated IP list"
// @Param			categories		query	string	false	"Comma-separated category list"
// @Param			clean_mode		query	bool	false	"V9.6 clean mode: exclude presale lines and open official-draw batches"
// @Success		200	{object}	revenue.ProductsOut
// @Failure		400	{object}	fext.Fail
// @Failure		401	{object}	fext.Fail
// @Failure		403	{object}	fext.Fail
// @Failure		429	{object}	fext.Fail
// @Failure		500	{object}	fext.Fail
// @Failure		503	{object}	fext.Fail
// @Router			/open/api/v1/revenue/products [get]
func (h *revenueHandler) Products(c fiber.Ctx) error {
	f, err := h.parseFilter(c)
	if err != nil {
		return err
	}
	var minSample *int
	if raw := strings.TrimSpace(c.Query("min_sample")); raw != "" {
		v, perr := strconv.Atoi(raw)
		if perr != nil || v < 0 {
			return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: "min_sample must be a non-negative integer"}
		}
		minSample = &v
	}
	var page, pageSize int
	if raw := strings.TrimSpace(c.Query("page")); raw != "" {
		v, perr := strconv.Atoi(raw)
		if perr != nil || v <= 0 || v > maxProductsPage {
			return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: "page must be an integer between 1 and 1000000"}
		}
		page = v
	}
	if raw := strings.TrimSpace(c.Query("page_size")); raw != "" {
		v, perr := strconv.Atoi(raw)
		if perr != nil || v <= 0 {
			return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: "page_size must be a positive integer"}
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
	out, err := h.engine.Products(c.Context(), f, req)
	if err != nil {
		return mapRevenueError(err)
	}
	return c.JSON(out)
}

// @Summary		Refund Delay & Reason Analysis
// @Description	Returns refund overview, 4 delay bands, and 7 standardized refund reason categories.
// @Tags			open-revenue
// @ID				OpenRevenue__refundAnalysis
// @Produce		json
// @Security		OpenAppKey || OpenTimestamp || OpenNonce || OpenSignature
// @Param			metric			query	string	false	"Refund metric (refundOrders|refundAmount|netRefundRate)"	default(netRefundRate)
// @Param			start_date		query	string	true	"Current period start date (YYYY-MM-DD)"
// @Param			end_date		query	string	true	"Current period end date (YYYY-MM-DD)"
// @Param			stage			query	string	false	"Receipt stage filter (all|before|after)"	default(all)
// @Param			channels		query	string	false	"Comma-separated channel list"
// @Param			modules			query	string	false	"Comma-separated business module list"
// @Param			ips				query	string	false	"Comma-separated IP list"
// @Param			categories		query	string	false	"Comma-separated category list"
// @Param			clean_mode		query	bool	false	"V9.6 clean mode: exclude presale lines and open official-draw batches"
// @Success		200	{object}	revenue.RefundAnalysisOut
// @Failure		400	{object}	fext.Fail
// @Failure		401	{object}	fext.Fail
// @Failure		403	{object}	fext.Fail
// @Failure		429	{object}	fext.Fail
// @Failure		500	{object}	fext.Fail
// @Failure		503	{object}	fext.Fail
// @Router			/open/api/v1/revenue/refund-analysis [get]
func (h *revenueHandler) RefundAnalysis(c fiber.Ctx) error {
	f, err := h.parseFilter(c)
	if err != nil {
		return err
	}
	metric := revenue.MetricKey(strings.TrimSpace(c.Query("metric")))
	if metric == "" {
		metric = revenue.MetricNetRefundRate
	}
	out, err := h.engine.RefundAnalysis(c.Context(), f, metric)
	if err != nil {
		return mapRevenueError(err)
	}
	return c.JSON(out)
}

// @Summary		Target Attainment & 3-Factor Gap Attribution
// @Description	Returns prorated monthly channel targets, completed-month attainment curves, and exact 3-factor gap attribution.
// @Tags			open-revenue
// @ID				OpenRevenue__targetGap
// @Produce		json
// @Security		OpenAppKey || OpenTimestamp || OpenNonce || OpenSignature
// @Param			start_date		query	string	true	"Current period start date (YYYY-MM-DD)"
// @Param			end_date		query	string	true	"Current period end date (YYYY-MM-DD)"
// @Param			compare_start	query	string	false	"Compare period start date (YYYY-MM-DD)"
// @Param			compare_end		query	string	false	"Compare period end date (YYYY-MM-DD)"
// @Param			stage			query	string	false	"Receipt stage filter (all|before|after)"	default(all)
// @Param			channels		query	string	false	"Comma-separated channel list"
// @Param			modules			query	string	false	"Comma-separated business module list"
// @Param			ips				query	string	false	"Comma-separated IP list"
// @Param			categories		query	string	false	"Comma-separated category list"
// @Param			clean_mode		query	bool	false	"V9.6 clean mode: exclude presale lines and open official-draw batches"
// @Success		200	{object}	revenue.TargetGapOut
// @Failure		400	{object}	fext.Fail
// @Failure		401	{object}	fext.Fail
// @Failure		403	{object}	fext.Fail
// @Failure		429	{object}	fext.Fail
// @Failure		500	{object}	fext.Fail
// @Failure		503	{object}	fext.Fail
// @Router			/open/api/v1/revenue/target-gap [get]
func (h *revenueHandler) TargetGap(c fiber.Ctx) error {
	f, err := h.parseFilter(c)
	if err != nil {
		return err
	}
	out, err := h.engine.TargetGap(c.Context(), f)
	if err != nil {
		return mapRevenueError(err)
	}
	return c.JSON(out)
}

// @Summary		Presale Operations Overview (V9.6)
// @Description	Returns V9.6 Presale Operations KPIs, pure-vs-mixed comparison, module/channel/product breakdowns, and daily net revenue trend.
// @Tags			open-revenue
// @ID				OpenRevenue__presale
// @Produce		json
// @Security		OpenAppKey || OpenTimestamp || OpenNonce || OpenSignature
// @Param			start_date		query	string	true	"Current period start date (YYYY-MM-DD)"
// @Param			end_date		query	string	true	"Current period end date (YYYY-MM-DD)"
// @Param			compare_start	query	string	false	"Compare period start date (YYYY-MM-DD)"
// @Param			compare_end		query	string	false	"Compare period end date (YYYY-MM-DD)"
// @Param			stage			query	string	false	"Receipt stage filter (all|before|after)"	default(all)
// @Param			channels		query	string	false	"Comma-separated channel list"
// @Param			modules			query	string	false	"Comma-separated business module list"
// @Param			ips				query	string	false	"Comma-separated IP list"
// @Param			categories		query	string	false	"Comma-separated category list"
// @Success		200	{object}	revenue.PresaleOverviewOut
// @Failure		400	{object}	fext.Fail
// @Failure		401	{object}	fext.Fail
// @Failure		403	{object}	fext.Fail
// @Failure		429	{object}	fext.Fail
// @Failure		500	{object}	fext.Fail
// @Failure		503	{object}	fext.Fail
// @Router			/open/api/v1/revenue/presale [get]
func (h *revenueHandler) Presale(c fiber.Ctx) error {
	f, err := h.parseFilter(c)
	if err != nil {
		return err
	}
	out, err := h.engine.PresaleOverview(c.Context(), f)
	if err != nil {
		return mapRevenueError(err)
	}
	return c.JSON(out)
}

// @Summary		Draw Operations Overview (V9.6)
// @Description	Returns V9.6 Draw Operations KPIs, Official vs Self-Made settlement breakdown (paid-date revenue vs batch-completion profit), and daily trend.
// @Tags			open-revenue
// @ID				OpenRevenue__draw
// @Produce		json
// @Security		OpenAppKey || OpenTimestamp || OpenNonce || OpenSignature
// @Param			start_date		query	string	true	"Current period start date (YYYY-MM-DD)"
// @Param			end_date		query	string	true	"Current period end date (YYYY-MM-DD)"
// @Param			compare_start	query	string	false	"Compare period start date (YYYY-MM-DD)"
// @Param			compare_end		query	string	false	"Compare period end date (YYYY-MM-DD)"
// @Param			stage			query	string	false	"Receipt stage filter (all|before|after)"	default(all)
// @Param			channels		query	string	false	"Comma-separated channel list"
// @Param			modules			query	string	false	"Comma-separated business module list"
// @Param			ips				query	string	false	"Comma-separated IP list"
// @Param			categories		query	string	false	"Comma-separated category list"
// @Success		200	{object}	revenue.DrawOverviewOut
// @Failure		400	{object}	fext.Fail
// @Failure		401	{object}	fext.Fail
// @Failure		403	{object}	fext.Fail
// @Failure		429	{object}	fext.Fail
// @Failure		500	{object}	fext.Fail
// @Failure		503	{object}	fext.Fail
// @Router			/open/api/v1/revenue/draw [get]
func (h *revenueHandler) Draw(c fiber.Ctx) error {
	f, err := h.parseFilter(c)
	if err != nil {
		return err
	}
	out, err := h.engine.DrawOverview(c.Context(), f)
	if err != nil {
		return mapRevenueError(err)
	}
	return c.JSON(out)
}

// @Summary		Available Filter Metadata
// @Description	Returns available channels, modules, IPs, categories, stages, and min/max data coverage dates within the client's allowed channels.
// @Tags			open-revenue
// @ID				OpenRevenue__filters
// @Produce		json
// @Security		OpenAppKey || OpenTimestamp || OpenNonce || OpenSignature
// @Success		200	{object}	revenue.FiltersOut
// @Failure		401	{object}	fext.Fail
// @Failure		403	{object}	fext.Fail
// @Failure		429	{object}	fext.Fail
// @Failure		500	{object}	fext.Fail
// @Failure		503	{object}	fext.Fail
// @Router			/open/api/v1/revenue/filters [get]
func (h *revenueHandler) Filters(c fiber.Ctx) error {
	client := ClientFromCtx(c)
	if client == nil {
		return &fext.Fail{Status: fiber.StatusUnauthorized, Code: internal.Unauthorized, Message: "Missing authenticated client context"}
	}
	allowed, err := resolveAuthorizedChannels(nil, client.AllowedChannels)
	if err != nil {
		return err
	}
	out, err := h.engine.Filters(c.Context(), allowed)
	if err != nil {
		return mapRevenueError(err)
	}
	return c.JSON(out)
}
