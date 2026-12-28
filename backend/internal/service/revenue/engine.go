package revenue

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

// Engine executes revenue & after-sales analytics across DWS summaries, DWD facts, and monthly targets.
type Engine struct {
	repo Repository
	cfg  EngineConfig
}

// NewEngine creates an Engine with the given repository and configuration.
func NewEngine(repo Repository, cfg EngineConfig) *Engine {
	return &Engine{
		repo: repo,
		cfg:  cfg,
	}
}

// Summary computes requested V9.6 metric cards (all 4 groups / 25 metrics by default) for current and compare periods.
func (e *Engine) Summary(ctx context.Context, f Filter) (*SummaryOut, error) {
	rf, err := ResolveFilter(f)
	if err != nil {
		return nil, err
	}

	keys := MetricKeysForGroups(rf.Groups)
	needEvents, needInventory := false, false
	for _, k := range keys {
		if isEventMetric(k) {
			needEvents = true
		}
		if isInventoryMetric(k) {
			needInventory = true
		}
	}

	curRows, err := e.repo.ListDwsRows(ctx, dwsQueryForCurrent(rf))
	if err != nil {
		return nil, fmt.Errorf("list current dws rows: %w", err)
	}
	cmpRows, err := e.repo.ListDwsRows(ctx, dwsQueryForCompare(rf))
	if err != nil {
		return nil, fmt.Errorf("list compare dws rows: %w", err)
	}

	curRefMap, err := e.repo.CountRefundOrders(ctx, countQueryForCurrent(rf, e.cfg.timeBasis(), ""))
	if err != nil {
		return nil, fmt.Errorf("count current refund orders: %w", err)
	}
	cmpRefMap, err := e.repo.CountRefundOrders(ctx, countQueryForCompare(rf, e.cfg.timeBasis(), ""))
	if err != nil {
		return nil, fmt.Errorf("count compare refund orders: %w", err)
	}

	curDrawMap, err := e.repo.CountDrawOrders(ctx, countQueryForCurrent(rf, e.cfg.timeBasis(), ""))
	if err != nil {
		return nil, fmt.Errorf("count current draw orders: %w", err)
	}
	cmpDrawMap, err := e.repo.CountDrawOrders(ctx, countQueryForCompare(rf, e.cfg.timeBasis(), ""))
	if err != nil {
		return nil, fmt.Errorf("count compare draw orders: %w", err)
	}

	var curEvent, cmpEvent EventOrderStats
	if needEvents {
		curEvMap, err := e.repo.CountEventOrders(ctx, countQueryForCurrent(rf, e.cfg.timeBasis(), ""))
		if err != nil {
			return nil, fmt.Errorf("count current event orders: %w", err)
		}
		cmpEvMap, err := e.repo.CountEventOrders(ctx, countQueryForCompare(rf, e.cfg.timeBasis(), ""))
		if err != nil {
			return nil, fmt.Errorf("count compare event orders: %w", err)
		}
		curEvent = curEvMap[""]
		cmpEvent = cmpEvMap[""]
	}

	var curInv, cmpInv inventoryAgg
	if needInventory {
		curInvRows, err := e.repo.ListInventorySnapshots(ctx, InventoryQuery{
			EndDate:    rf.EndDate,
			Channels:   rf.Channels,
			IPs:        rf.IPs,
			Categories: rf.Categories,
			LatestOnly: true,
		})
		if err != nil {
			return nil, fmt.Errorf("list current inventory snapshots: %w", err)
		}
		cmpInvRows, err := e.repo.ListInventorySnapshots(ctx, InventoryQuery{
			EndDate:    rf.CompareEnd,
			Channels:   rf.Channels,
			IPs:        rf.IPs,
			Categories: rf.Categories,
			LatestOnly: true,
		})
		if err != nil {
			return nil, fmt.Errorf("list compare inventory snapshots: %w", err)
		}
		curInv = aggregateInventoryRows(curInvRows)
		cmpInv = aggregateInventoryRows(cmpInvRows)
	}

	minMonth, maxMonth := targetMonthBounds(rf.StartDate, rf.EndDate, rf.CompareStart, rf.CompareEnd)
	targets, err := e.repo.ListMonthlyTargets(ctx, minMonth, maxMonth, rf.Channels)
	if err != nil {
		return nil, fmt.Errorf("list monthly targets: %w", err)
	}
	targetIdx := BuildTargetIndex(targets)

	var settleIdx *SettlementIndex
	if !hasSubChannelFilter(rf) {
		settlements, err := e.repo.ListMonthlySettlements(ctx, minMonth, maxMonth, rf.Channels)
		if err != nil {
			return nil, fmt.Errorf("list monthly settlements: %w", err)
		}
		settleIdx = BuildSettlementIndex(settlements)
	}

	curSum := summarizeRowsWindow(curRows, rf.StartDate, rf.EndDate, rf.CurrentDates, nil, e.cfg, settleIdx)
	cmpSum := summarizeRowsWindow(cmpRows, rf.CompareStart, rf.CompareEnd, rf.CompareDates, nil, e.cfg, settleIdx)
	curRefOrders := curRefMap[""]
	cmpRefOrders := cmpRefMap[""]
	curDraw := curDrawMap[""]
	cmpDraw := cmpDrawMap[""]

	curChScope := rf.Channels
	if len(curChScope) == 0 {
		curChScope = activeChannelsInWindow(curRows, rf.StartDate, rf.EndDate)
	}
	cmpChScope := rf.Channels
	if len(cmpChScope) == 0 {
		cmpChScope = activeChannelsInWindow(cmpRows, rf.CompareStart, rf.CompareEnd)
	}
	allowActualFreight := !hasSubChannelFilter(rf)
	curFreightCost := computeFreightCost(curEvent, rf.CurrentDates, curChScope, e.cfg, settleIdx, allowActualFreight)
	cmpFreightCost := computeFreightCost(cmpEvent, rf.CompareDates, cmpChScope, e.cfg, settleIdx, allowActualFreight)

	curTarget := targetIdx.ProrateTarget(rf.CurrentDates, rf.Channels)
	cmpTarget := targetIdx.ProrateTarget(rf.CompareDates, rf.Channels)

	var targetRateHint *decimal.Decimal
	if curTarget.IsPositive() {
		targetRateHint = DecPtr(curSum.netRevenue.Div(curTarget).Round(4))
	}

	cards := make([]MetricCard, 0, len(keys))
	for _, key := range keys {
		card := e.buildSummaryCard(key, curSum, cmpSum, curRefOrders, cmpRefOrders, curDraw, cmpDraw, curEvent, cmpEvent, curInv, cmpInv, curFreightCost, cmpFreightCost, curTarget, cmpTarget, targetRateHint)
		cards = append(cards, card)
	}

	coverage := computeGrossProfitCoverage(curRows, rf.StartDate, rf.EndDate)

	return &SummaryOut{
		Period:              DateWindow{StartDate: rf.StartDate, EndDate: rf.EndDate, Days: len(rf.CurrentDates)},
		ComparePeriod:       DateWindow{StartDate: rf.CompareStart, EndDate: rf.CompareEnd, Days: len(rf.CompareDates)},
		LengthMismatch:      rf.LengthDiff,
		Stage:               rf.Stage,
		CleanMode:           rf.CleanMode,
		Metrics:             cards,
		GrossProfitCoverage: coverage,
	}, nil
}

// Trend computes single-metric time series with day-index alignment and cumulative mode for targetRate/gapAttr.
func (e *Engine) Trend(ctx context.Context, f Filter, metric MetricKey) (*TrendOut, error) {
	if !IsValidMetric(metric) {
		return nil, fmt.Errorf("%w: unsupported metric %q", ErrInvalidInput, metric)
	}
	rf, err := ResolveFilter(f)
	if err != nil {
		return nil, err
	}

	if isInventoryMetric(metric) {
		return e.inventoryTrend(ctx, rf, metric)
	}

	curRows, err := e.repo.ListDwsRows(ctx, dwsQueryForCurrent(rf))
	if err != nil {
		return nil, fmt.Errorf("list current dws rows: %w", err)
	}
	cmpRows, err := e.repo.ListDwsRows(ctx, dwsQueryForCompare(rf))
	if err != nil {
		return nil, fmt.Errorf("list compare dws rows: %w", err)
	}

	alignLen := len(rf.CompareDates)
	if len(rf.CurrentDates) < alignLen {
		alignLen = len(rf.CurrentDates)
	}
	alignedCmpDates := rf.CompareDates[:alignLen]

	def := MetricDefs[metric]
	out := &TrendOut{
		Metric:          metric,
		Period:          DateWindow{StartDate: rf.StartDate, EndDate: rf.EndDate, Days: len(rf.CurrentDates)},
		ComparePeriod:   DateWindow{StartDate: rf.CompareStart, EndDate: rf.CompareEnd, Days: len(rf.CompareDates)},
		DayIndexAligned: rf.LengthDiff,
		Cumulative:      metric == MetricTargetRate || metric == MetricGapAttr,
		Estimated:       metric == MetricServiceFee,
		Definition:      def,
	}

	if metric == MetricDrawRepurchaseRate {
		curDrawByDate, err := e.repo.CountDrawOrders(ctx, countQueryForCurrent(rf, e.cfg.timeBasis(), "date"))
		if err != nil {
			return nil, fmt.Errorf("count current daily draw orders: %w", err)
		}
		cmpDrawByDate, err := e.repo.CountDrawOrders(ctx, countQueryForCompare(rf, e.cfg.timeBasis(), "date"))
		if err != nil {
			return nil, fmt.Errorf("count compare daily draw orders: %w", err)
		}
		curSum := summarizeRowsWindow(curRows, rf.StartDate, rf.EndDate, rf.CurrentDates, rf.Channels, e.cfg, nil)
		hasAnyDraw := curSum.hasDrawRows || hasAnyDrawCount(curDrawByDate)
		if !hasAnyDraw {
			out.Reason = "no_draw_channel"
			out.Current = emptyTrendPoints(rf.CurrentDates)
			out.Compare = emptyTrendPoints(alignedCmpDates)
			return out, nil
		}
		out.Current = buildDrawRateTrend(rf.CurrentDates, curDrawByDate)
		out.Compare = buildDrawRateTrend(alignedCmpDates, cmpDrawByDate)
		return out, nil
	}

	if out.Cumulative {
		minMonth, maxMonth := targetMonthBounds(rf.StartDate, rf.EndDate, rf.CompareStart, rf.CompareEnd)
		targets, err := e.repo.ListMonthlyTargets(ctx, minMonth, maxMonth, rf.Channels)
		if err != nil {
			return nil, fmt.Errorf("list monthly targets: %w", err)
		}
		targetIdx := BuildTargetIndex(targets)
		out.Current = buildCumulativeTrend(curRows, rf.CurrentDates, targetIdx, rf.Channels, metric)
		out.Compare = buildCumulativeTrend(cmpRows, alignedCmpDates, targetIdx, rf.Channels, metric)
		if !targetIdx.ProrateTarget(rf.CurrentDates, rf.Channels).IsPositive() {
			out.Reason = "no_target"
		}
		return out, nil
	}

	var curRefByDate, cmpRefByDate map[string]int
	if metric == MetricRefundOrders {
		curRefByDate, err = e.repo.CountRefundOrders(ctx, countQueryForCurrent(rf, e.cfg.timeBasis(), "date"))
		if err != nil {
			return nil, fmt.Errorf("count current daily refund orders: %w", err)
		}
		cmpRefByDate, err = e.repo.CountRefundOrders(ctx, countQueryForCompare(rf, e.cfg.timeBasis(), "date"))
		if err != nil {
			return nil, fmt.Errorf("count compare daily refund orders: %w", err)
		}
	}

	var settleIdx *SettlementIndex
	var curActiveThirdParty, cmpActiveThirdParty []string
	if metric == MetricServiceFee || metric == MetricFreightCost {
		if !hasSubChannelFilter(rf) {
			minMonth, maxMonth := targetMonthBounds(rf.StartDate, rf.EndDate, rf.CompareStart, rf.CompareEnd)
			settlements, err := e.repo.ListMonthlySettlements(ctx, minMonth, maxMonth, rf.Channels)
			if err != nil {
				return nil, fmt.Errorf("list monthly settlements: %w", err)
			}
			settleIdx = BuildSettlementIndex(settlements)
			curActiveThirdParty = activeThirdPartyChannels(curRows, rf.StartDate, rf.EndDate, e.cfg)
			cmpActiveThirdParty = activeThirdPartyChannels(cmpRows, rf.CompareStart, rf.CompareEnd, e.cfg)
		}
		if metric == MetricServiceFee {
			curFeeSum := summarizeRowsWindow(curRows, rf.StartDate, rf.EndDate, rf.CurrentDates, curActiveThirdParty, e.cfg, settleIdx)
			out.Estimated = curFeeSum.serviceFeeEstimated
		}
	}

	if isEventMetric(metric) {
		curEvByDate, err := e.repo.CountEventOrders(ctx, countQueryForCurrent(rf, e.cfg.timeBasis(), "date"))
		if err != nil {
			return nil, fmt.Errorf("count current daily event orders: %w", err)
		}
		cmpEvByDate, err := e.repo.CountEventOrders(ctx, countQueryForCompare(rf, e.cfg.timeBasis(), "date"))
		if err != nil {
			return nil, fmt.Errorf("count compare daily event orders: %w", err)
		}
		curChScope := rf.Channels
		if len(curChScope) == 0 {
			curChScope = activeChannelsInWindow(curRows, rf.StartDate, rf.EndDate)
		}
		cmpChScope := rf.Channels
		if len(cmpChScope) == 0 {
			cmpChScope = activeChannelsInWindow(cmpRows, rf.CompareStart, rf.CompareEnd)
		}
		allowActual := !hasSubChannelFilter(rf)
		if metric == MetricRepurchaseRate && !hasAnyBuyerCount(curEvByDate) {
			out.Reason = "no_buyer_identity"
		}
		if metric == MetricFreightCost {
			var curTot EventOrderStats
			for _, st := range curEvByDate {
				curTot.ShippingPackages += st.ShippingPackages
				curTot.XhsRefundOrders += st.XhsRefundOrders
			}
			fc := computeFreightCost(curTot, rf.CurrentDates, curChScope, e.cfg, settleIdx, allowActual)
			out.Estimated = fc.estimated
			if !fc.hasSample {
				out.Reason = fc.reason
			}
		}
		out.Current = e.buildEventDailyTrend(curRows, rf.CurrentDates, curEvByDate, metric, curChScope, settleIdx, allowActual)
		out.Compare = e.buildEventDailyTrend(cmpRows, alignedCmpDates, cmpEvByDate, metric, cmpChScope, settleIdx, allowActual)
		return out, nil
	}

	if metric == MetricGrossProfit {
		curSum := summarizeRowsWindow(curRows, rf.StartDate, rf.EndDate, rf.CurrentDates, nil, e.cfg, nil)
		if !curSum.gpComplete {
			out.PendingDef = true
			if !curSum.gpHasEligible {
				out.Reason = "no_eligible_profit_rows"
			} else {
				out.Reason = "missing_unit_cost"
			}
		}
	}

	out.Current = e.buildDailyTrendWithSettle(curRows, rf.CurrentDates, curRefByDate, metric, settleIdx, curActiveThirdParty)
	out.Compare = e.buildDailyTrendWithSettle(cmpRows, alignedCmpDates, cmpRefByDate, metric, settleIdx, cmpActiveThirdParty)
	return out, nil
}

// Breakdown aggregates a single metric by channel, ip, category, or module in summary or trend view.
func (e *Engine) Breakdown(ctx context.Context, f Filter, req BreakdownRequest) (*BreakdownOut, error) {
	if !IsValidMetric(req.Metric) {
		return nil, fmt.Errorf("%w: unsupported metric %q", ErrInvalidInput, req.Metric)
	}
	dim := strings.ToLower(strings.TrimSpace(req.Dim))
	if dim != DimChannel && dim != DimIP && dim != DimCategory && dim != DimModule {
		return nil, fmt.Errorf("%w: invalid dim %q: want channel | ip | category | module", ErrInvalidInput, req.Dim)
	}
	view := strings.ToLower(strings.TrimSpace(req.View))
	if view == "" {
		view = ViewSummary
	}
	if view != ViewSummary && view != ViewTrend {
		return nil, fmt.Errorf("%w: invalid view %q: want summary | trend", ErrInvalidInput, req.View)
	}
	topN := req.TopN
	if topN <= 0 {
		topN = DefaultTopN
	}
	if topN > MaxTopN {
		topN = MaxTopN
	}

	rf, err := ResolveFilter(f)
	if err != nil {
		return nil, err
	}

	def := MetricDefs[req.Metric]
	out := &BreakdownOut{
		Metric:        req.Metric,
		Dim:           dim,
		View:          view,
		Supported:     containsString(def.AllowedDims, dim),
		SupportedDims: append([]string(nil), def.AllowedDims...),
		Additive:      def.Additive,
	}
	if !out.Supported {
		out.Reason = "unsupported_dimension"
		return out, nil
	}

	if isInventoryMetric(req.Metric) {
		return e.inventoryBreakdown(ctx, rf, req, dim, view, topN)
	}

	curRows, err := e.repo.ListDwsRows(ctx, dwsQueryForCurrent(rf))
	if err != nil {
		return nil, fmt.Errorf("list current dws rows: %w", err)
	}
	cmpRows, err := e.repo.ListDwsRows(ctx, dwsQueryForCompare(rf))
	if err != nil {
		return nil, fmt.Errorf("list compare dws rows: %w", err)
	}

	if req.Metric == MetricDrawRepurchaseRate {
		curDrawByDim, err := e.repo.CountDrawOrders(ctx, countQueryForCurrent(rf, e.cfg.timeBasis(), dim))
		if err != nil {
			return nil, fmt.Errorf("count current draw orders by %s: %w", dim, err)
		}
		cmpDrawByDim, err := e.repo.CountDrawOrders(ctx, countQueryForCompare(rf, e.cfg.timeBasis(), dim))
		if err != nil {
			return nil, fmt.Errorf("count compare draw orders by %s: %w", dim, err)
		}
		curSum := summarizeRowsWindow(curRows, rf.StartDate, rf.EndDate, rf.CurrentDates, rf.Channels, e.cfg, nil)
		if !curSum.hasDrawRows && !hasAnyDrawCount(curDrawByDim) {
			out.Reason = "no_draw_channel"
			out.Items = []BreakdownItem{}
			return out, nil
		}
		nameSet := make(map[string]struct{}, len(curDrawByDim)+len(cmpDrawByDim))
		for k, v := range curDrawByDim {
			if v.PaidOrders > 0 {
				nameSet[k] = struct{}{}
			}
		}
		for k, v := range cmpDrawByDim {
			if v.PaidOrders > 0 {
				nameSet[k] = struct{}{}
			}
		}
		dimNames := make([]string, 0, len(nameSet))
		for k := range nameSet {
			dimNames = append(dimNames, k)
		}
		sort.Strings(dimNames)

		rawItems := make([]BreakdownItem, 0, len(dimNames))
		for _, name := range dimNames {
			cd := curDrawByDim[name]
			pd := cmpDrawByDim[name]
			item := BreakdownItem{
				Name:       name,
				SampleSize: cd.PaidOrders,
			}
			if cd.PaidOrders > 0 {
				v := decimal.NewFromInt(int64(cd.RepurchaseOrders)).Div(decimal.NewFromInt(int64(cd.PaidOrders))).Round(4)
				item.Value = DecPtr(v)
				item.HasSample = true
			}
			if pd.PaidOrders > 0 {
				pv := decimal.NewFromInt(int64(pd.RepurchaseOrders)).Div(decimal.NewFromInt(int64(pd.PaidOrders))).Round(4)
				item.PrevValue = DecPtr(pv)
			}
			if item.Value != nil && item.PrevValue != nil {
				item.Delta = DecPtr(item.Value.Sub(*item.PrevValue).Round(4))
				item.PPChange = PercentPointDiff(*item.Value, *item.PrevValue)
				item.ChangeRate = ChangeRate(*item.Value, *item.PrevValue)
			}
			rawItems = append(rawItems, item)
		}
		sortBreakdownItems(rawItems)

		if view == ViewTrend {
			limit := topN
			if limit > 5 {
				limit = 5
			}
			if len(rawItems) < limit {
				limit = len(rawItems)
			}
			series := make([]BreakdownTrendSeries, 0, limit)
			for i := 0; i < limit; i++ {
				name := rawItems[i].Name
				cq := countQueryForCurrent(rf, e.cfg.timeBasis(), "date")
				applyDimValueToCountQuery(&cq, dim, name)
				dailyDraw, err := e.repo.CountDrawOrders(ctx, cq)
				if err != nil {
					return nil, fmt.Errorf("count daily draw orders for %s=%s: %w", dim, name, err)
				}
				series = append(series, BreakdownTrendSeries{
					Name:   name,
					Points: buildDrawRateTrend(rf.CurrentDates, dailyDraw),
				})
			}
			out.Series = series
			return out, nil
		}

		if len(rawItems) > topN {
			rawItems = rawItems[:topN]
		}
		out.Items = rawItems
		return out, nil
	}

	var targetIdx *TargetIndex
	if req.Metric == MetricTargetRate || req.Metric == MetricGapAttr {
		minMonth, maxMonth := targetMonthBounds(rf.StartDate, rf.EndDate, rf.CompareStart, rf.CompareEnd)
		targets, err := e.repo.ListMonthlyTargets(ctx, minMonth, maxMonth, rf.Channels)
		if err != nil {
			return nil, fmt.Errorf("list monthly targets: %w", err)
		}
		targetIdx = BuildTargetIndex(targets)
	}

	var settleIdx *SettlementIndex
	if (req.Metric == MetricServiceFee || req.Metric == MetricFreightCost) && dim == DimChannel && !hasSubChannelFilter(rf) {
		minMonth, maxMonth := targetMonthBounds(rf.StartDate, rf.EndDate, rf.CompareStart, rf.CompareEnd)
		settlements, err := e.repo.ListMonthlySettlements(ctx, minMonth, maxMonth, rf.Channels)
		if err != nil {
			return nil, fmt.Errorf("list monthly settlements: %w", err)
		}
		settleIdx = BuildSettlementIndex(settlements)
	}

	var curRefByDim, cmpRefByDim map[string]int
	if req.Metric == MetricRefundOrders {
		curRefByDim, err = e.repo.CountRefundOrders(ctx, countQueryForCurrent(rf, e.cfg.timeBasis(), dim))
		if err != nil {
			return nil, fmt.Errorf("count current refund orders by %s: %w", dim, err)
		}
		cmpRefByDim, err = e.repo.CountRefundOrders(ctx, countQueryForCompare(rf, e.cfg.timeBasis(), dim))
		if err != nil {
			return nil, fmt.Errorf("count compare refund orders by %s: %w", dim, err)
		}
	}

	var curEvByDim, cmpEvByDim map[string]EventOrderStats
	if isEventMetric(req.Metric) {
		curEvByDim, err = e.repo.CountEventOrders(ctx, countQueryForCurrent(rf, e.cfg.timeBasis(), dim))
		if err != nil {
			return nil, fmt.Errorf("count current event orders by %s: %w", dim, err)
		}
		cmpEvByDim, err = e.repo.CountEventOrders(ctx, countQueryForCompare(rf, e.cfg.timeBasis(), dim))
		if err != nil {
			return nil, fmt.Errorf("count compare event orders by %s: %w", dim, err)
		}
		if req.Metric == MetricRepurchaseRate && !hasAnyBuyerCount(curEvByDim) {
			out.Reason = "no_buyer_identity"
			out.Items = []BreakdownItem{}
			return out, nil
		}
	}

	curWindowRows := filterRowsForMetricWindow(curRows, req.Metric, rf.StartDate, rf.EndDate)
	cmpWindowRows := filterRowsForMetricWindow(cmpRows, req.Metric, rf.CompareStart, rf.CompareEnd)
	curGroups := groupRowsByDim(curWindowRows, dim)
	cmpGroups := groupRowsByDim(cmpWindowRows, dim)

	dimNames := collectDimNamesWithEvents(curGroups, cmpGroups, curRefByDim, cmpRefByDim, curEvByDim, cmpEvByDim, targetIdx, dim, rf.Channels)
	rawItems := make([]BreakdownItem, 0, len(dimNames))

	for _, name := range dimNames {
		cRows := curGroups[name]
		pRows := cmpGroups[name]
		item := e.computeBreakdownItem(name, dim, req.Metric, cRows, pRows, curRefByDim[name], cmpRefByDim[name], curEvByDim[name], cmpEvByDim[name], targetIdx, settleIdx, rf)
		rawItems = append(rawItems, item)
	}

	sortBreakdownItems(rawItems)

	if view == ViewTrend {
		limit := topN
		if limit > 5 {
			limit = 5
		}
		if len(rawItems) < limit {
			limit = len(rawItems)
		}
		series := make([]BreakdownTrendSeries, 0, limit)
		for i := 0; i < limit; i++ {
			name := rawItems[i].Name
			var points []TrendPoint
			switch {
			case req.Metric == MetricTargetRate || req.Metric == MetricGapAttr:
				points = buildCumulativeTrend(curGroups[name], rf.CurrentDates, targetIdx, []string{name}, req.Metric)
			case req.Metric == MetricRefundOrders:
				cq := countQueryForCurrent(rf, e.cfg.timeBasis(), "date")
				applyDimValueToCountQuery(&cq, dim, name)
				dailyCnt, err := e.repo.CountRefundOrders(ctx, cq)
				if err != nil {
					return nil, fmt.Errorf("count daily refund orders for %s=%s: %w", dim, name, err)
				}
				points = e.buildDailyTrendWithSettle(curGroups[name], rf.CurrentDates, dailyCnt, req.Metric, nil, nil)
			case isEventMetric(req.Metric):
				cq := countQueryForCurrent(rf, e.cfg.timeBasis(), "date")
				applyDimValueToCountQuery(&cq, dim, name)
				dailyEv, err := e.repo.CountEventOrders(ctx, cq)
				if err != nil {
					return nil, fmt.Errorf("count daily event orders for %s=%s: %w", dim, name, err)
				}
				chScope := rf.Channels
				if dim == DimChannel {
					chScope = []string{name}
				}
				allowActual := dim == DimChannel && !hasSubChannelFilter(rf)
				points = e.buildEventDailyTrend(curGroups[name], rf.CurrentDates, dailyEv, req.Metric, chScope, settleIdx, allowActual)
			default:
				var chHint []string
				if dim == DimChannel && settleIdx != nil && len(curGroups[name]) > 0 {
					chHint = activeThirdPartyChannels(curGroups[name], rf.StartDate, rf.EndDate, e.cfg)
				}
				points = e.buildDailyTrendWithSettle(curGroups[name], rf.CurrentDates, nil, req.Metric, settleIdx, chHint)
			}
			series = append(series, BreakdownTrendSeries{
				Name:   name,
				Points: points,
			})
		}
		out.Series = series
		return out, nil
	}

	// Summary view
	if def.Additive {
		curTotal := decimal.Zero
		prevTotal := decimal.Zero
		hasAnyCur := false
		hasAnyPrev := false
		for _, it := range rawItems {
			if it.Value != nil {
				curTotal = curTotal.Add(*it.Value)
				hasAnyCur = true
			}
			if it.PrevValue != nil {
				prevTotal = prevTotal.Add(*it.PrevValue)
				hasAnyPrev = true
			}
		}
		if hasAnyCur {
			out.Total = DecPtr(curTotal.Round(2))
		}
		if hasAnyPrev {
			out.PrevTotal = DecPtr(prevTotal.Round(2))
		}

		items := rawItems
		if len(rawItems) > topN {
			head := append([]BreakdownItem(nil), rawItems[:topN]...)
			otherVal := decimal.Zero
			otherPrev := decimal.Zero
			otherHasCur := false
			otherHasPrev := false
			for _, rest := range rawItems[topN:] {
				if rest.Value != nil {
					otherVal = otherVal.Add(*rest.Value)
					otherHasCur = true
				}
				if rest.PrevValue != nil {
					otherPrev = otherPrev.Add(*rest.PrevValue)
					otherHasPrev = true
				}
			}
			other := BreakdownItem{
				Name:      OtherBucketLabel,
				HasSample: otherHasCur,
			}
			if otherHasCur {
				other.Value = DecPtr(otherVal.Round(2))
			}
			if otherHasPrev {
				other.PrevValue = DecPtr(otherPrev.Round(2))
			}
			if other.Value != nil && other.PrevValue != nil {
				other.Delta = DecPtr(other.Value.Sub(*other.PrevValue).Round(2))
				if req.Metric != MetricGapAttr {
					other.ChangeRate = ChangeRate(*other.Value, *other.PrevValue)
				}
			}
			items = append(head, other)
		}

		for i := range items {
			if items[i].Value != nil && !curTotal.IsZero() {
				s := items[i].Value.Div(curTotal).Round(4)
				items[i].Share = DecPtr(s)
				if items[i].PrevValue != nil && !prevTotal.IsZero() {
					ps := items[i].PrevValue.Div(prevTotal).Round(4)
					items[i].PrevShare = DecPtr(ps)
					items[i].SharePPChange = PercentPointDiff(s, ps)
				}
			}
		}
		out.Items = items
		return out, nil
	}

	// Non-additive (ratio) metrics: never fold into "其他"
	if len(rawItems) > topN {
		rawItems = rawItems[:topN]
	}
	out.Items = rawItems
	return out, nil
}

// Products ranks products by a single metric with MIN_SAMPLE filtering for ratio metrics, keyword search, and pagination.
func (e *Engine) Products(ctx context.Context, f Filter, req ProductsRequest) (*ProductsOut, error) {
	if !IsValidMetric(req.Metric) {
		return nil, fmt.Errorf("%w: unsupported metric %q", ErrInvalidInput, req.Metric)
	}
	rf, err := ResolveFilter(f)
	if err != nil {
		return nil, err
	}

	def := MetricDefs[req.Metric]
	minSample := 0
	if req.MinSample != nil {
		minSample = *req.MinSample
		if minSample < 0 {
			minSample = 0
		}
	} else if def.Type == "ratio" {
		minSample = DefaultMinSample
	}

	page := req.Page
	if page <= 0 {
		page = 1
	}
	pageSize := req.PageSize
	if pageSize <= 0 {
		pageSize = DefaultPageSize
	}
	if pageSize > MaxPageSize {
		pageSize = MaxPageSize
	}

	if !def.SupportsProducts {
		return &ProductsOut{
			Metric:    req.Metric,
			Supported: false,
			Reason:    "channel_level_metric",
			MinSample: minSample,
			Page:      page,
			PageSize:  pageSize,
			Items:     []ProductItem{},
		}, nil
	}

	if isInventoryMetric(req.Metric) {
		return e.inventoryProducts(ctx, rf, req, page, pageSize)
	}

	curRows, err := e.repo.ListDwsRows(ctx, dwsQueryForCurrent(rf))
	if err != nil {
		return nil, fmt.Errorf("list current dws rows: %w", err)
	}
	cmpRows, err := e.repo.ListDwsRows(ctx, dwsQueryForCompare(rf))
	if err != nil {
		return nil, fmt.Errorf("list compare dws rows: %w", err)
	}

	if req.Metric == MetricDrawRepurchaseRate {
		curSum := summarizeRowsWindow(curRows, rf.StartDate, rf.EndDate, rf.CurrentDates, rf.Channels, e.cfg, nil)
		if !curSum.hasDrawRows {
			return &ProductsOut{
				Metric:    req.Metric,
				Supported: true,
				Reason:    "no_draw_channel",
				MinSample: minSample,
				Page:      page,
				PageSize:  pageSize,
				Items:     []ProductItem{},
			}, nil
		}
	}

	type prodAgg struct {
		key              string
		name             string
		ip               string
		category         string
		paidOrders       int
		repurchaseOrders int
		unitsSold        int
		revenue          decimal.Decimal
		freightInc       decimal.Decimal
		refundOrd        int
		refundAmt        decimal.Decimal
		freightRef       decimal.Decimal
		gpSum            decimal.Decimal
		gpComplete       bool
		hasActivity      bool
	}

	buildMap := func(rows []DwsRow, winStart, winEnd string) map[string]*prodAgg {
		m := make(map[string]*prodAgg)
		for _, r := range rows {
			if req.Metric == MetricDrawRepurchaseRate && !IsDrawModule(r.Module) {
				continue
			}
			inBiz := r.BizDate >= winStart && r.BizDate <= winEnd
			pDate := effectiveProfitDate(r)
			inProfit := !r.IsPresale && pDate != "" && pDate >= winStart && pDate <= winEnd
			if req.Metric == MetricGrossProfit {
				if !inProfit {
					continue
				}
			} else if !inBiz {
				continue
			}
			p, ok := m[r.ProductKey]
			if !ok {
				p = &prodAgg{
					key:        r.ProductKey,
					name:       r.ProductName,
					ip:         r.IP,
					category:   r.Category,
					gpComplete: true,
				}
				m[r.ProductKey] = p
			}
			if p.name == "" && r.ProductName != "" {
				p.name = r.ProductName
			}
			if inBiz {
				p.paidOrders += r.PaidOrders
				p.repurchaseOrders += r.RepurchaseOrders
				p.unitsSold += r.UnitsSold
				p.revenue = p.revenue.Add(r.Revenue)
				p.freightInc = p.freightInc.Add(r.FreightIncome)
				p.refundOrd += r.RefundOrders
				p.refundAmt = p.refundAmt.Add(r.RefundAmount)
				p.freightRef = p.freightRef.Add(r.FreightRefund)
			}
			active := !r.Revenue.IsZero() || !r.RefundAmount.IsZero() || r.UnitsSold > 0 || r.RefundUnits > 0
			if active && inProfit {
				p.hasActivity = true
				if r.GrossProfit == nil {
					p.gpComplete = false
				} else {
					p.gpSum = p.gpSum.Add(*r.GrossProfit)
				}
			}
		}
		return m
	}

	curMap := buildMap(curRows, rf.StartDate, rf.EndDate)
	cmpMap := buildMap(cmpRows, rf.CompareStart, rf.CompareEnd)

	evalProd := func(p *prodAgg) (*decimal.Decimal, bool) {
		if p == nil {
			return nil, false
		}
		switch req.Metric {
		case MetricRevenue:
			return DecPtr(p.revenue.Round(2)), true
		case MetricRefundAmount:
			return DecPtr(p.refundAmt.Round(2)), true
		case MetricNetRevenue:
			return DecPtr(p.revenue.Sub(p.refundAmt).Round(2)), true
		case MetricRefundOrders:
			return DecPtr(decimal.NewFromInt(int64(p.refundOrd))), true
		case MetricNetRefundRate:
			if p.paidOrders < minSample || !p.revenue.IsPositive() {
				return nil, false
			}
			return DecPtr(p.refundAmt.Div(p.revenue).Round(4)), true
		case MetricGrossProfit:
			if !p.hasActivity || !p.gpComplete {
				return nil, false
			}
			return DecPtr(p.gpSum.Round(2)), true
		case MetricDrawRepurchaseRate:
			if p.paidOrders <= 0 || p.paidOrders < minSample {
				return nil, false
			}
			return DecPtr(decimal.NewFromInt(int64(p.repurchaseOrders)).Div(decimal.NewFromInt(int64(p.paidOrders))).Round(4)), true
		case MetricFreightIncome:
			return DecPtr(p.freightInc.Round(2)), true
		case MetricFreightRefund:
			return DecPtr(p.freightRef.Round(2)), true
		case MetricTotalNetRevenue:
			return DecPtr(p.revenue.Sub(p.refundAmt).Add(p.freightInc).Sub(p.freightRef).Round(2)), true
		case MetricPaidOrders:
			return DecPtr(decimal.NewFromInt(int64(p.paidOrders))), true
		case MetricUnitsSold:
			return DecPtr(decimal.NewFromInt(int64(p.unitsSold))), true
		default:
			return nil, false
		}
	}

	all := make([]ProductItem, 0, len(curMap))
	for _, p := range curMap {
		val, ok := evalProd(p)
		if !ok {
			continue
		}
		var prevVal *decimal.Decimal
		if cp, exists := cmpMap[p.key]; exists {
			pv, pok := evalProd(cp)
			if pok {
				prevVal = pv
			}
		}
		var delta, chgRate, ppChg *decimal.Decimal
		if val != nil && prevVal != nil {
			d := val.Sub(*prevVal)
			if def.Format == "percent" {
				delta = DecPtr(d.Round(4))
				ppChg = PercentPointDiff(*val, *prevVal)
				chgRate = ChangeRate(*val, *prevVal)
			} else {
				delta = DecPtr(d.Round(2))
				chgRate = ChangeRate(*val, *prevVal)
			}
		}
		all = append(all, ProductItem{
			ProductKey:   p.key,
			ProductName:  p.name,
			IP:           p.ip,
			Category:     p.category,
			Value:        val,
			PrevValue:    prevVal,
			Delta:        delta,
			ChangeRate:   chgRate,
			PPChange:     ppChg,
			PaidOrders:   p.paidOrders,
			UnitsSold:    p.unitsSold,
			Revenue:      p.revenue.Round(2),
			RefundOrders: p.refundOrd,
			RefundAmount: p.refundAmt.Round(2),
			SampleSize:   p.paidOrders,
			HasSample:    true,
		})
	}

	totalUnfiltered := len(all)

	// Sort deterministically: value desc, revenue desc, product_key asc
	sort.Slice(all, func(i, j int) bool {
		a, b := all[i], all[j]
		if !a.Value.Equal(*b.Value) {
			return a.Value.GreaterThan(*b.Value)
		}
		if !a.Revenue.Equal(b.Revenue) {
			return a.Revenue.GreaterThan(b.Revenue)
		}
		return a.ProductKey < b.ProductKey
	})

	kw := strings.ToLower(strings.TrimSpace(req.Keyword))
	matched := all
	if kw != "" {
		matched = make([]ProductItem, 0, len(all))
		for _, it := range all {
			if strings.Contains(strings.ToLower(it.ProductName), kw) || strings.Contains(strings.ToLower(it.ProductKey), kw) {
				matched = append(matched, it)
			}
		}
	}

	total := len(matched)
	outOfRange := total == 0 || page-1 > (total-1)/pageSize
	if outOfRange {
		reason := ""
		if req.Metric == MetricGrossProfit && totalUnfiltered == 0 && len(curRows) > 0 {
			if len(curMap) == 0 {
				reason = "no_eligible_profit_rows"
			} else {
				reason = "missing_unit_cost"
			}
		}
		return &ProductsOut{
			Metric:          req.Metric,
			Supported:       true,
			Reason:          reason,
			MinSample:       minSample,
			Total:           total,
			TotalUnfiltered: totalUnfiltered,
			Page:            page,
			PageSize:        pageSize,
			Items:           []ProductItem{},
		}, nil
	}
	start := (page - 1) * pageSize
	end := start + pageSize
	if end > total {
		end = total
	}

	return &ProductsOut{
		Metric:          req.Metric,
		Supported:       true,
		MinSample:       minSample,
		Total:           total,
		TotalUnfiltered: totalUnfiltered,
		Page:            page,
		PageSize:        pageSize,
		Items:           matched[start:end],
	}, nil
}

// RefundAnalysis computes refund overview, 4 delay bands, and 7-category reason breakdown from indexed fact_refunds.
func (e *Engine) RefundAnalysis(ctx context.Context, f Filter, metric MetricKey) (*RefundAnalysisOut, error) {
	if metric == "" {
		metric = MetricRefundAmount
	}
	if metric != MetricRefundOrders && metric != MetricRefundAmount && metric != MetricNetRefundRate {
		return nil, fmt.Errorf("%w: invalid refund-analysis metric %q: want refundOrders | refundAmount | netRefundRate", ErrInvalidInput, metric)
	}
	rf, err := ResolveFilter(f)
	if err != nil {
		return nil, err
	}

	curRows, err := e.repo.ListDwsRows(ctx, dwsQueryForCurrent(rf))
	if err != nil {
		return nil, fmt.Errorf("list current dws rows: %w", err)
	}
	paidMap, err := e.repo.CountPaidOrders(ctx, countQueryForCurrent(rf, e.cfg.timeBasis(), ""))
	if err != nil {
		return nil, fmt.Errorf("count paid orders: %w", err)
	}
	facts, err := e.repo.ListRefundAnalysisRows(ctx, dwsQueryForCurrent(rf))
	if err != nil {
		return nil, fmt.Errorf("list refund analysis facts: %w", err)
	}

	curSum := summarizeRowsWindow(curRows, rf.StartDate, rf.EndDate, rf.CurrentDates, rf.Channels, e.cfg, nil)
	revenue := curSum.revenue
	paidOrders := paidMap[""]

	totalOrderSet := make(map[string]struct{})
	totalRecordSet := make(map[string]struct{})
	totalRefundAmt := decimal.Zero

	type bandAcc struct {
		orders map[string]struct{}
		amt    decimal.Decimal
	}
	bands := make(map[int8]*bandAcc, len(RefundDelayBandDefs))
	for _, b := range RefundDelayBandDefs {
		bands[b.Band] = &bandAcc{orders: make(map[string]struct{})}
	}
	unknownBand := &bandAcc{orders: make(map[string]struct{})}

	type reasonAcc struct {
		reason         string
		isControllable bool
		orders         map[string]struct{}
		records        map[string]struct{}
		amt            decimal.Decimal
	}
	reasons := make(map[string]*reasonAcc)
	ctrlOrders := make(map[string]struct{})
	ctrlAmt := decimal.Zero

	for _, row := range facts {
		ordKey := row.ExtOrderID
		if ordKey == "" {
			ordKey = row.ExtRefundID
		}
		if ordKey != "" {
			totalOrderSet[ordKey] = struct{}{}
		}
		if row.ExtRefundID != "" {
			totalRecordSet[row.ExtRefundID] = struct{}{}
		}
		totalRefundAmt = totalRefundAmt.Add(row.RefundGoodsAmount)

		if ba, ok := bands[row.DelayBand]; ok {
			if ordKey != "" {
				ba.orders[ordKey] = struct{}{}
			}
			ba.amt = ba.amt.Add(row.RefundGoodsAmount)
		} else {
			if ordKey != "" {
				unknownBand.orders[ordKey] = struct{}{}
			}
			unknownBand.amt = unknownBand.amt.Add(row.RefundGoodsAmount)
		}

		reasonName := nonEmptyOr(row.StdReason, StdReasonOther)
		isCtrl := row.IsControllable || DefaultControllableReasons[reasonName]
		ra, ok := reasons[reasonName]
		if !ok {
			ra = &reasonAcc{
				reason:         reasonName,
				isControllable: isCtrl,
				orders:         make(map[string]struct{}),
				records:        make(map[string]struct{}),
			}
			reasons[reasonName] = ra
		}
		if isCtrl {
			ra.isControllable = true
			if ordKey != "" {
				ctrlOrders[ordKey] = struct{}{}
			}
			ctrlAmt = ctrlAmt.Add(row.RefundGoodsAmount)
		}
		if ordKey != "" {
			ra.orders[ordKey] = struct{}{}
		}
		if row.ExtRefundID != "" {
			ra.records[row.ExtRefundID] = struct{}{}
		}
		ra.amt = ra.amt.Add(row.RefundGoodsAmount)
	}

	totalRefundOrders := len(totalOrderSet)
	totalRefundRecords := len(totalRecordSet)
	totalRefundAmt = totalRefundAmt.Round(2)

	var refundOrderRate *decimal.Decimal
	if paidOrders > 0 {
		refundOrderRate = DecPtr(decimal.NewFromInt(int64(totalRefundOrders)).Div(decimal.NewFromInt(int64(paidOrders))).Round(4))
	}
	var netRefundRate *decimal.Decimal
	if revenue.IsPositive() {
		netRefundRate = DecPtr(totalRefundAmt.Div(revenue).Round(4))
	}

	// Build 4 delay bands
	delayOut := make([]RefundDelayBandItem, 0, len(RefundDelayBandDefs))
	for _, def := range RefundDelayBandDefs {
		ba := bands[def.Band]
		delayOut = append(delayOut, buildDelayBandItem(def.Band, def.Label, def.ShortLabel, len(ba.orders), ba.amt, totalRefundOrders, totalRefundAmt, revenue))
	}
	var unknownOut *RefundDelayBandItem
	if len(unknownBand.orders) > 0 || !unknownBand.amt.IsZero() {
		ub := buildDelayBandItem(-1, "未知延迟时间", "未知", len(unknownBand.orders), unknownBand.amt, totalRefundOrders, totalRefundAmt, revenue)
		unknownOut = &ub
	}

	// Build sorted reasons list (amount desc, orders desc, name asc)
	reasonList := make([]RefundReasonItem, 0, len(reasons))
	for _, ra := range reasons {
		ordCnt := len(ra.orders)
		recCnt := len(ra.records)
		amt := ra.amt.Round(2)

		ordShare := decimal.Zero
		if totalRefundOrders > 0 {
			ordShare = decimal.NewFromInt(int64(ordCnt)).Div(decimal.NewFromInt(int64(totalRefundOrders))).Round(4)
		}
		amtShare := decimal.Zero
		if totalRefundAmt.IsPositive() {
			amtShare = amt.Div(totalRefundAmt).Round(4)
		}
		var ratePP *decimal.Decimal
		if revenue.IsPositive() {
			ratePP = DecPtr(amt.Div(revenue).Mul(dec100).Round(2))
		}
		avgAmt := decimal.Zero
		if ordCnt > 0 {
			avgAmt = amt.Div(decimal.NewFromInt(int64(ordCnt))).Round(2)
		}
		reasonList = append(reasonList, RefundReasonItem{
			StdReason:       ra.reason,
			IsControllable:  ra.isControllable,
			RefundOrders:    ordCnt,
			RefundRecords:   recCnt,
			OrderShare:      ordShare,
			RefundAmount:    amt,
			AmountShare:     amtShare,
			NetRefundRatePP: ratePP,
			AvgRefundAmount: avgAmt,
		})
	}

	sort.Slice(reasonList, func(i, j int) bool {
		a, b := reasonList[i], reasonList[j]
		if !a.RefundAmount.Equal(b.RefundAmount) {
			return a.RefundAmount.GreaterThan(b.RefundAmount)
		}
		if a.RefundOrders != b.RefundOrders {
			return a.RefundOrders > b.RefundOrders
		}
		return a.StdReason < b.StdReason
	})

	var topReason *RefundTopReason
	if len(reasonList) > 0 {
		t := reasonList[0]
		topReason = &RefundTopReason{
			Reason:       t.StdReason,
			RefundOrders: t.RefundOrders,
			OrderShare:   t.OrderShare,
			RefundAmount: t.RefundAmount,
			AmountShare:  t.AmountShare,
		}
	}

	ctrlOrdCnt := len(ctrlOrders)
	ctrlOrdShare := decimal.Zero
	if totalRefundOrders > 0 {
		ctrlOrdShare = decimal.NewFromInt(int64(ctrlOrdCnt)).Div(decimal.NewFromInt(int64(totalRefundOrders))).Round(4)
	}
	ctrlAmtShare := decimal.Zero
	if totalRefundAmt.IsPositive() {
		ctrlAmtShare = ctrlAmt.Round(2).Div(totalRefundAmt).Round(4)
	}

	return &RefundAnalysisOut{
		Metric: metric,
		Period: DateWindow{StartDate: rf.StartDate, EndDate: rf.EndDate, Days: len(rf.CurrentDates)},
		Overview: RefundOverview{
			RefundOrders:    totalRefundOrders,
			RefundRecords:   totalRefundRecords,
			PaidOrders:      paidOrders,
			RefundOrderRate: refundOrderRate,
			RefundAmount:    totalRefundAmt,
			Revenue:         revenue,
			NetRefundRate:   netRefundRate,
			TopReason:       topReason,
			ControllableSummary: RefundControllableSummary{
				RefundOrders: ctrlOrdCnt,
				OrderShare:   ctrlOrdShare,
				RefundAmount: ctrlAmt.Round(2),
				AmountShare:  ctrlAmtShare,
			},
		},
		DelayBands:  delayOut,
		UnknownBand: unknownOut,
		Reasons:     reasonList,
	}, nil
}

// TargetGap computes prorated channel targets, completed-month attainment curves, and exact 3-factor gap attribution.
func (e *Engine) TargetGap(ctx context.Context, f Filter) (*TargetGapOut, error) {
	rf, err := ResolveFilter(f)
	if err != nil {
		return nil, err
	}

	curRows, err := e.repo.ListDwsRows(ctx, dwsQueryForCurrent(rf))
	if err != nil {
		return nil, fmt.Errorf("list current dws rows: %w", err)
	}
	cmpRows, err := e.repo.ListDwsRows(ctx, dwsQueryForCompare(rf))
	if err != nil {
		return nil, fmt.Errorf("list compare dws rows: %w", err)
	}
	curPaidByCh, err := e.repo.CountPaidOrders(ctx, countQueryForCurrent(rf, e.cfg.timeBasis(), DimChannel))
	if err != nil {
		return nil, fmt.Errorf("count current paid orders by channel: %w", err)
	}
	cmpPaidByCh, err := e.repo.CountPaidOrders(ctx, countQueryForCompare(rf, e.cfg.timeBasis(), DimChannel))
	if err != nil {
		return nil, fmt.Errorf("count compare paid orders by channel: %w", err)
	}
	curPaidTotalMap, err := e.repo.CountPaidOrders(ctx, countQueryForCurrent(rf, e.cfg.timeBasis(), ""))
	if err != nil {
		return nil, fmt.Errorf("count current paid orders: %w", err)
	}
	cmpPaidTotalMap, err := e.repo.CountPaidOrders(ctx, countQueryForCompare(rf, e.cfg.timeBasis(), ""))
	if err != nil {
		return nil, fmt.Errorf("count compare paid orders: %w", err)
	}

	// Load all monthly targets up to end_date for selected channels (used for period targets + completed monthly curve).
	selTargets, err := e.repo.ListMonthlyTargets(ctx, "", rf.EndDate[:7], rf.Channels)
	if err != nil {
		return nil, fmt.Errorf("list selected monthly targets: %w", err)
	}
	selIdx := BuildTargetIndex(selTargets)

	// Load all-channel targets in current period to compute target_share_of_all accurately even under single-channel filter.
	allPeriodTargets := selTargets
	if len(rf.Channels) > 0 {
		allPeriodTargets, err = e.repo.ListMonthlyTargets(ctx, rf.StartDate[:7], rf.EndDate[:7], nil)
		if err != nil {
			return nil, fmt.Errorf("list all-channel monthly targets: %w", err)
		}
	}
	allIdx := BuildTargetIndex(allPeriodTargets)
	allChannelTarget := allIdx.ProrateTarget(rf.CurrentDates, nil)

	meta := buildTargetMeta(selTargets)
	channels := resolveTargetChannels(rf.Channels, curRows, selTargets)

	daysDec := decimal.NewFromInt(int64(len(rf.CurrentDates)))
	curByCh := groupRowsByDim(curRows, DimChannel)
	cmpByCh := groupRowsByDim(cmpRows, DimChannel)

	chItems := make([]ChannelTargetItem, 0, len(channels))
	totalTarget := decimal.Zero
	totalNet := decimal.Zero
	for _, ch := range channels {
		tg := selIdx.ProrateTarget(rf.CurrentDates, []string{ch})
		chSum := summarizeRowsWindow(curByCh[ch], rf.StartDate, rf.EndDate, rf.CurrentDates, []string{ch}, e.cfg, nil)
		totalTarget = totalTarget.Add(tg)
		totalNet = totalNet.Add(chSum.netRevenue)
		chItems = append(chItems, buildChannelTargetItem(ch, tg, chSum.netRevenue, allChannelTarget, daysDec))
	}

	out := &TargetGapOut{
		Period:         DateWindow{StartDate: rf.StartDate, EndDate: rf.EndDate, Days: len(rf.CurrentDates)},
		ComparePeriod:  DateWindow{StartDate: rf.CompareStart, EndDate: rf.CompareEnd, Days: len(rf.CompareDates)},
		HasTarget:      totalTarget.IsPositive(),
		TargetMeta:     meta,
		ChannelTargets: chItems,
		MonthlyRates:   []MonthlyRateSeries{},
	}

	if !out.HasTarget {
		out.Reason = "no_target"
		return out, nil
	}

	totItem := buildChannelTargetItem("total", totalTarget, totalNet, allChannelTarget, daysDec)
	out.TotalTarget = &totItem

	// Monthly completed attainment curve
	completed := selIdx.CompletedMonths(rf.EndDate)
	if len(completed) > 0 {
		firstStart := completed[0] + "-01"
		lastEnd, err := MonthEndDate(completed[len(completed)-1])
		if err == nil {
			mRows, err := e.repo.ListDwsRows(ctx, DwsQuery{
				StartDate:  firstStart,
				EndDate:    lastEnd,
				Stage:      rf.Stage,
				Channels:   channels,
				Modules:    rf.Modules,
				IPs:        rf.IPs,
				Categories: rf.Categories,
				CleanMode:  rf.CleanMode,
			})
			if err != nil {
				return nil, fmt.Errorf("list monthly curve dws rows: %w", err)
			}
			out.MonthlyRates = buildMonthlyRateSeries(completed, channels, mRows, selIdx)
		}
	}

	// Exact 3-factor gap attribution (overall + per channel)
	curAll := summarizeRowsWindow(curRows, rf.StartDate, rf.EndDate, rf.CurrentDates, rf.Channels, e.cfg, nil)
	cmpAll := summarizeRowsWindow(cmpRows, rf.CompareStart, rf.CompareEnd, rf.CompareDates, rf.Channels, e.cfg, nil)
	overallGap := computeGapDecomposition(
		curAll.revenue,
		curAll.refundAmount,
		curPaidTotalMap[""],
		cmpAll.revenue,
		cmpPaidTotalMap[""],
		totalTarget,
	)

	byChGap := make([]ChannelGapDecomposition, 0, len(channels))
	for _, ch := range channels {
		tg := selIdx.ProrateTarget(rf.CurrentDates, []string{ch})
		cs := summarizeRowsWindow(curByCh[ch], rf.StartDate, rf.EndDate, rf.CurrentDates, []string{ch}, e.cfg, nil)
		ps := summarizeRowsWindow(cmpByCh[ch], rf.CompareStart, rf.CompareEnd, rf.CompareDates, []string{ch}, e.cfg, nil)
		byChGap = append(byChGap, ChannelGapDecomposition{
			Channel: ch,
			GapDecomposition: computeGapDecomposition(
				cs.revenue,
				cs.refundAmount,
				curPaidByCh[ch],
				ps.revenue,
				cmpPaidByCh[ch],
				tg,
			),
		})
	}

	out.GapAttribution = &GapAttributionOut{
		Overall:   overallGap,
		ByChannel: byChGap,
	}
	return out, nil
}

// Filters returns available filter values and data date boundaries.
func (e *Engine) Filters(ctx context.Context, allowedChannels []string) (*FiltersOut, error) {
	res, err := e.repo.GetFilterOptions(ctx, cleanStringSlice(allowedChannels))
	if err != nil {
		return nil, fmt.Errorf("get filter options: %w", err)
	}
	if res == nil {
		res = &FiltersOut{}
	}
	if res.Channels == nil {
		res.Channels = []string{}
	}
	if res.Modules == nil {
		res.Modules = []string{}
	}
	if res.IPs == nil {
		res.IPs = []string{}
	}
	if res.Categories == nil {
		res.Categories = []string{}
	}
	res.Stages = []string{StageAll, StageBefore, StageAfter}
	return res, nil
}

// --- Internal Aggregation Helpers ---

type rowSummary struct {
	revenue             decimal.Decimal
	freightIncome       decimal.Decimal
	refundAmount        decimal.Decimal
	freightRefund       decimal.Decimal
	netRevenue          decimal.Decimal
	totalNetRevenue     decimal.Decimal
	serviceFee          decimal.Decimal
	serviceFeeEstimated bool
	paidOrders          int
	refundOrders        int
	unitsSold           int
	refundUnits         int
	gpSum               decimal.Decimal
	gpHasEligible       bool
	gpComplete          bool
	hasActivity         bool
	hasDrawRows         bool
}

func effectiveProfitDate(r DwsRow) string {
	if r.IsPresale {
		return ""
	}
	if r.ProfitDate != "" {
		return r.ProfitDate
	}
	if r.DrawKind == DrawKindOfficial {
		return UnsettledProfitDateSentinel
	}
	return r.BizDate
}

func hasSubChannelFilter(rf *ResolvedFilter) bool {
	if rf == nil {
		return false
	}
	return rf.CleanMode ||
		(rf.Stage != "" && rf.Stage != StageAll) ||
		len(rf.Modules) > 0 ||
		len(rf.IPs) > 0 ||
		len(rf.Categories) > 0
}

func activeThirdPartyChannels(rows []DwsRow, startDate, endDate string, cfg EngineConfig) []string {
	hasWindow := startDate != "" && endDate != ""
	chSet := make(map[string]struct{})
	for _, r := range rows {
		if hasWindow && (r.BizDate < startDate || r.BizDate > endDate) {
			continue
		}
		if cfg.FeeRateForChannel(r.Channel).IsPositive() {
			chSet[r.Channel] = struct{}{}
		}
	}
	if len(chSet) == 0 {
		return nil
	}
	out := make([]string, 0, len(chSet))
	for ch := range chSet {
		out = append(out, ch)
	}
	sort.Strings(out)
	return out
}

func filterRowsForMetricWindow(rows []DwsRow, metric MetricKey, startDate, endDate string) []DwsRow {
	if len(rows) == 0 {
		return nil
	}
	out := make([]DwsRow, 0, len(rows))
	for _, r := range rows {
		if metric == MetricGrossProfit {
			pDate := effectiveProfitDate(r)
			if !r.IsPresale && pDate != "" && pDate >= startDate && pDate <= endDate {
				out = append(out, r)
			}
		} else if r.BizDate >= startDate && r.BizDate <= endDate {
			out = append(out, r)
		}
	}
	return out
}

func summarizeRows(rows []DwsRow, cfg EngineConfig) rowSummary {
	return summarizeRowsWindow(rows, "", "", nil, nil, cfg, nil)
}

func summarizeRowsWindow(
	rows []DwsRow,
	startDate, endDate string,
	dates []string,
	activeThirdPartyChannels []string,
	cfg EngineConfig,
	settleIdx *SettlementIndex,
) rowSummary {
	s := rowSummary{gpComplete: true, serviceFeeEstimated: true}
	netByDateCh := make(map[string]decimal.Decimal)
	netByCh := make(map[string]decimal.Decimal)
	thirdPartyChs := make(map[string]struct{})
	hasWindow := startDate != "" && endDate != ""

	for _, r := range rows {
		inBiz := !hasWindow || (r.BizDate >= startDate && r.BizDate <= endDate)
		pDate := effectiveProfitDate(r)
		inProfit := !r.IsPresale && pDate != "" && (!hasWindow || (pDate >= startDate && pDate <= endDate))

		if inBiz {
			s.revenue = s.revenue.Add(r.Revenue)
			s.freightIncome = s.freightIncome.Add(r.FreightIncome)
			s.refundAmount = s.refundAmount.Add(r.RefundAmount)
			s.freightRefund = s.freightRefund.Add(r.FreightRefund)
			s.paidOrders += r.PaidOrders
			s.refundOrders += r.RefundOrders
			s.unitsSold += r.UnitsSold
			s.refundUnits += r.RefundUnits
			net := r.Revenue.Sub(r.RefundAmount)
			netByCh[r.Channel] = netByCh[r.Channel].Add(net)
			netByDateCh[r.BizDate+"|"+r.Channel] = netByDateCh[r.BizDate+"|"+r.Channel].Add(net)
			if cfg.FeeRateForChannel(r.Channel).IsPositive() {
				thirdPartyChs[r.Channel] = struct{}{}
			}
			if _, ok := DrawModules[r.Module]; ok {
				s.hasDrawRows = true
			}
		}

		active := !r.Revenue.IsZero() || !r.RefundAmount.IsZero() || r.UnitsSold > 0 || r.RefundUnits > 0
		if active {
			if inBiz {
				s.hasActivity = true
			}
			if inProfit {
				s.gpHasEligible = true
				if r.GrossProfit == nil {
					s.gpComplete = false
				} else {
					s.gpSum = s.gpSum.Add(*r.GrossProfit)
				}
			}
		}
	}
	s.revenue = s.revenue.Round(2)
	s.freightIncome = s.freightIncome.Round(2)
	s.refundAmount = s.refundAmount.Round(2)
	s.freightRefund = s.freightRefund.Round(2)
	s.netRevenue = s.revenue.Sub(s.refundAmount).Round(2)
	s.totalNetRevenue = s.netRevenue.Add(s.freightIncome).Sub(s.freightRefund).Round(2)

	for _, ch := range activeThirdPartyChannels {
		if cfg.FeeRateForChannel(ch).IsPositive() {
			thirdPartyChs[ch] = struct{}{}
		}
	}

	if settleIdx != nil && len(dates) > 0 && len(thirdPartyChs) > 0 {
		fee := decimal.Zero
		allActual := true
		for ch := range thirdPartyChs {
			rate := cfg.FeeRateForChannel(ch)
			chSum := decimal.Zero
			for _, d := range dates {
				if actual, ok := settleIdx.DailyActualFee(d, ch); ok {
					chSum = chSum.Add(actual)
				} else {
					allActual = false
					chSum = chSum.Add(netByDateCh[d+"|"+ch].Mul(rate))
				}
			}
			fee = fee.Add(chSum.Round(2))
		}
		s.serviceFee = fee.Round(2)
		s.serviceFeeEstimated = !allActual
	} else {
		fee := decimal.Zero
		for ch, chNet := range netByCh {
			fee = fee.Add(chNet.Mul(cfg.FeeRateForChannel(ch)).Round(2))
		}
		s.serviceFee = fee.Round(2)
		s.serviceFeeEstimated = true
	}

	s.gpSum = s.gpSum.Round(2)
	if !s.gpHasEligible {
		s.gpComplete = false
	}
	return s
}

func computeGrossProfitCoverage(rows []DwsRow, startDate, endDate string) *GrossProfitCoverage {
	eligibleNet := decimal.Zero
	pendingNet := decimal.Zero
	cohortGP := decimal.Zero
	hasEligibleActive := false
	costComplete := true

	for _, r := range rows {
		if r.BizDate < startDate || r.BizDate > endDate {
			continue
		}
		net := r.Revenue.Sub(r.RefundAmount)
		pDate := effectiveProfitDate(r)
		isReady := !r.IsPresale && pDate != "" && pDate <= endDate
		if isReady {
			eligibleNet = eligibleNet.Add(net)
			active := !r.Revenue.IsZero() || !r.RefundAmount.IsZero() || r.UnitsSold > 0 || r.RefundUnits > 0
			if active {
				hasEligibleActive = true
				if r.GrossProfit == nil {
					costComplete = false
				} else {
					cohortGP = cohortGP.Add(*r.GrossProfit)
				}
			}
		} else {
			pendingNet = pendingNet.Add(net)
		}
	}

	eligibleNet = eligibleNet.Round(2)
	pendingNet = pendingNet.Round(2)
	totalNet := eligibleNet.Add(pendingNet)
	if !hasEligibleActive {
		costComplete = false
	}

	var covRate *decimal.Decimal
	if totalNet.IsPositive() {
		covRate = DecPtr(eligibleNet.Div(totalNet).Round(4))
	}
	var gpPtr, marginPtr *decimal.Decimal
	if costComplete {
		gpVal := cohortGP.Round(2)
		gpPtr = &gpVal
		if eligibleNet.IsPositive() {
			marginPtr = DecPtr(gpVal.Div(eligibleNet).Round(4))
		}
	}
	return &GrossProfitCoverage{
		EligibleNetRevenue: eligibleNet,
		PendingNetRevenue:  pendingNet,
		CoverageRate:       covRate,
		CohortGrossProfit:  gpPtr,
		CohortMarginRate:   marginPtr,
		CostComplete:       costComplete,
	}
}

func (e *Engine) buildSummaryCard(
	key MetricKey,
	cur, cmp rowSummary,
	curRefOrders, cmpRefOrders int,
	curDraw, cmpDraw DrawOrderCount,
	curEv, cmpEv EventOrderStats,
	curInv, cmpInv inventoryAgg,
	curFC, cmpFC freightCostResult,
	curTarget, cmpTarget decimal.Decimal,
	targetRateHint *decimal.Decimal,
) MetricCard {
	def := MetricDefs[key]
	card := MetricCard{
		Key:        key,
		Definition: def,
	}

	var curVal, cmpVal *decimal.Decimal
	var curOK, cmpOK bool

	switch key {
	case MetricNetRevenue:
		curVal, curOK = DecPtr(cur.netRevenue), true
		cmpVal, cmpOK = DecPtr(cmp.netRevenue), true
		card.TargetRateHint = targetRateHint
	case MetricRevenue:
		curVal, curOK = DecPtr(cur.revenue), true
		cmpVal, cmpOK = DecPtr(cmp.revenue), true
	case MetricRefundAmount:
		curVal, curOK = DecPtr(cur.refundAmount), true
		cmpVal, cmpOK = DecPtr(cmp.refundAmount), true
	case MetricRefundOrders:
		curVal, curOK = DecPtr(decimal.NewFromInt(int64(curRefOrders))), true
		cmpVal, cmpOK = DecPtr(decimal.NewFromInt(int64(cmpRefOrders))), true
	case MetricServiceFee:
		curVal, curOK = DecPtr(cur.serviceFee), true
		cmpVal, cmpOK = DecPtr(cmp.serviceFee), true
		card.Estimated = cur.serviceFeeEstimated
	case MetricNetRefundRate:
		if cur.revenue.IsPositive() {
			curVal, curOK = DecPtr(cur.refundAmount.Div(cur.revenue).Round(4)), true
		} else {
			card.Reason = "zero_denominator"
		}
		if cmp.revenue.IsPositive() {
			cmpVal, cmpOK = DecPtr(cmp.refundAmount.Div(cmp.revenue).Round(4)), true
		}
	case MetricTargetRate:
		if curTarget.IsPositive() {
			curVal, curOK = DecPtr(cur.netRevenue.Div(curTarget).Round(4)), true
		} else {
			card.Reason = "no_target"
		}
		if cmpTarget.IsPositive() {
			cmpVal, cmpOK = DecPtr(cmp.netRevenue.Div(cmpTarget).Round(4)), true
		}
	case MetricGapAttr:
		if curTarget.IsPositive() {
			curVal, curOK = DecPtr(curTarget.Sub(cur.netRevenue).Round(2)), true
		} else {
			card.Reason = "no_target"
		}
		if cmpTarget.IsPositive() {
			cmpVal, cmpOK = DecPtr(cmpTarget.Sub(cmp.netRevenue).Round(2)), true
		}
	case MetricGrossProfit:
		if cur.gpComplete {
			curVal, curOK = DecPtr(cur.gpSum), true
		} else {
			card.PendingDefinition = true
			if !cur.gpHasEligible {
				card.Reason = "no_eligible_profit_rows"
			} else {
				card.Reason = "missing_unit_cost"
			}
		}
		if cmp.gpComplete {
			cmpVal, cmpOK = DecPtr(cmp.gpSum), true
		}
	case MetricDrawRepurchaseRate:
		if curDraw.PaidOrders > 0 {
			curVal, curOK = DecPtr(decimal.NewFromInt(int64(curDraw.RepurchaseOrders)).Div(decimal.NewFromInt(int64(curDraw.PaidOrders))).Round(4)), true
		} else if !cur.hasDrawRows {
			card.Reason = "no_draw_channel"
		} else {
			card.Reason = "zero_denominator"
		}
		if cmpDraw.PaidOrders > 0 {
			cmpVal, cmpOK = DecPtr(decimal.NewFromInt(int64(cmpDraw.RepurchaseOrders)).Div(decimal.NewFromInt(int64(cmpDraw.PaidOrders))).Round(4)), true
		}
	case MetricFreightIncome:
		curVal, curOK = DecPtr(cur.freightIncome), true
		cmpVal, cmpOK = DecPtr(cmp.freightIncome), true
	case MetricFreightRefund:
		curVal, curOK = DecPtr(cur.freightRefund), true
		cmpVal, cmpOK = DecPtr(cmp.freightRefund), true
	case MetricFreightCost:
		card.Estimated = curFC.estimated
		if curFC.hasSample {
			curVal, curOK = DecPtr(curFC.value), true
		} else {
			card.Reason = curFC.reason
		}
		if cmpFC.hasSample {
			cmpVal, cmpOK = DecPtr(cmpFC.value), true
		}
	case MetricTotalNetRevenue:
		curVal, curOK = DecPtr(cur.totalNetRevenue), true
		cmpVal, cmpOK = DecPtr(cmp.totalNetRevenue), true
	case MetricPaidOrders:
		curVal, curOK = DecPtr(decimal.NewFromInt(int64(curEv.PaidOrders))), true
		cmpVal, cmpOK = DecPtr(decimal.NewFromInt(int64(cmpEv.PaidOrders))), true
	case MetricTotalOrders:
		curVal, curOK = DecPtr(decimal.NewFromInt(int64(curEv.TotalOrders))), true
		cmpVal, cmpOK = DecPtr(decimal.NewFromInt(int64(cmpEv.TotalOrders))), true
	case MetricUnitsSold:
		curVal, curOK = DecPtr(decimal.NewFromInt(int64(cur.unitsSold))), true
		cmpVal, cmpOK = DecPtr(decimal.NewFromInt(int64(cmp.unitsSold))), true
	case MetricAttachRate:
		if curEv.PaidOrders > 0 {
			netUnits := cur.unitsSold - cur.refundUnits
			curVal, curOK = DecPtr(decimal.NewFromInt(int64(netUnits)).Div(decimal.NewFromInt(int64(curEv.PaidOrders))).Round(2)), true
		} else {
			card.Reason = "zero_denominator"
		}
		if cmpEv.PaidOrders > 0 {
			cmpNetUnits := cmp.unitsSold - cmp.refundUnits
			cmpVal, cmpOK = DecPtr(decimal.NewFromInt(int64(cmpNetUnits)).Div(decimal.NewFromInt(int64(cmpEv.PaidOrders))).Round(2)), true
		}
	case MetricAvgOrderValue:
		if curEv.PaidOrders > 0 {
			curVal, curOK = DecPtr(cur.revenue.Div(decimal.NewFromInt(int64(curEv.PaidOrders))).Round(2)), true
		} else {
			card.Reason = "zero_denominator"
		}
		if cmpEv.PaidOrders > 0 {
			cmpVal, cmpOK = DecPtr(cmp.revenue.Div(decimal.NewFromInt(int64(cmpEv.PaidOrders))).Round(2)), true
		}
	case MetricRepurchaseRate:
		if curEv.BuyerPaidOrders > 0 {
			curVal, curOK = DecPtr(decimal.NewFromInt(int64(curEv.BuyerRepurchaseOrders)).Div(decimal.NewFromInt(int64(curEv.BuyerPaidOrders))).Round(4)), true
		} else {
			card.Reason = "no_buyer_identity"
		}
		if cmpEv.BuyerPaidOrders > 0 {
			cmpVal, cmpOK = DecPtr(decimal.NewFromInt(int64(cmpEv.BuyerRepurchaseOrders)).Div(decimal.NewFromInt(int64(cmpEv.BuyerPaidOrders))).Round(4)), true
		}
	case MetricShippedOrders:
		curVal, curOK = DecPtr(decimal.NewFromInt(int64(curEv.ShippedOrders))), true
		cmpVal, cmpOK = DecPtr(decimal.NewFromInt(int64(cmpEv.ShippedOrders))), true
	case MetricShippingPackages:
		curVal, curOK = DecPtr(decimal.NewFromInt(int64(curEv.ShippingPackages))), true
		cmpVal, cmpOK = DecPtr(decimal.NewFromInt(int64(cmpEv.ShippingPackages))), true
	case MetricConfirmedOrders:
		curVal, curOK = DecPtr(decimal.NewFromInt(int64(curEv.ConfirmedOrders))), true
		cmpVal, cmpOK = DecPtr(decimal.NewFromInt(int64(cmpEv.ConfirmedOrders))), true
	case MetricInventory:
		if curInv.hasSnapshot {
			curVal, curOK = DecPtr(decimal.NewFromInt(int64(curInv.totalQty))), true
		} else {
			card.Reason = "no_inventory_snapshot"
		}
		if cmpInv.hasSnapshot {
			cmpVal, cmpOK = DecPtr(decimal.NewFromInt(int64(cmpInv.totalQty))), true
		}
	case MetricInventoryAmount:
		if !curInv.hasSnapshot {
			card.Reason = "no_inventory_snapshot"
		} else if curInv.costComplete {
			curVal, curOK = DecPtr(curInv.totalAmount), true
		} else {
			card.PendingDefinition = true
			card.Reason = "missing_unit_cost"
		}
		if cmpInv.hasSnapshot && cmpInv.costComplete {
			cmpVal, cmpOK = DecPtr(cmpInv.totalAmount), true
		}
	}

	card.Value = curVal
	card.PrevValue = cmpVal
	card.HasSample = curOK
	card.PrevHasSample = cmpOK

	if curOK && cmpOK && curVal != nil && cmpVal != nil {
		diff := curVal.Sub(*cmpVal)
		switch {
		case key == MetricGapAttr:
			card.Delta = DecPtr(diff.Round(2))
			card.GapChangeMode = classifyGapChangeMode(*curVal, *cmpVal)
			// Omit ChangeRate intentionally for gapAttr since sign flips distort percentage deltas.
		case def.Format == "percent":
			card.Delta = DecPtr(diff.Round(4))
			card.PPChange = PercentPointDiff(*curVal, *cmpVal)
			card.ChangeRate = ChangeRate(*curVal, *cmpVal)
		default:
			card.Delta = DecPtr(diff.Round(2))
			card.ChangeRate = ChangeRate(*curVal, *cmpVal)
		}
	}
	return card
}

func classifyGapChangeMode(cur, prev decimal.Decimal) string {
	curNeg := cur.IsNegative()
	prevNeg := prev.IsNegative()
	if curNeg != prevNeg {
		if prevNeg && !curNeg {
			return "surplus_to_gap"
		}
		return "gap_to_surplus"
	}
	diff := cur.Sub(prev)
	switch {
	case diff.IsPositive():
		return "expanded"
	case diff.IsNegative():
		return "narrowed"
	default:
		return "flat"
	}
}

func buildCumulativeTrend(rows []DwsRow, dates []string, targetIdx *TargetIndex, channels []string, metric MetricKey) []TrendPoint {
	byDate := make(map[string]decimal.Decimal, len(dates))
	for _, r := range rows {
		byDate[r.BizDate] = byDate[r.BizDate].Add(r.Revenue.Sub(r.RefundAmount))
	}
	dailyTargets := targetIdx.DailyTargetsSeries(dates, channels)

	cumNet := decimal.Zero
	cumTarget := decimal.Zero
	points := make([]TrendPoint, 0, len(dates))
	for i, d := range dates {
		cumNet = cumNet.Add(byDate[d])
		cumTarget = cumTarget.Add(dailyTargets[i])
		pt := TrendPoint{
			DayIndex: i + 1,
			Date:     d,
		}
		if cumTarget.IsPositive() {
			pt.HasSample = true
			if metric == MetricTargetRate {
				pt.Value = DecPtr(cumNet.Div(cumTarget).Round(4))
			} else {
				pt.Value = DecPtr(cumTarget.Sub(cumNet).Round(2))
			}
		}
		points = append(points, pt)
	}
	return points
}

func (e *Engine) buildDailyTrend(rows []DwsRow, dates []string, refOrdersByDate map[string]int, metric MetricKey) []TrendPoint {
	return e.buildDailyTrendWithSettle(rows, dates, refOrdersByDate, metric, nil, nil)
}

func (e *Engine) buildDailyTrendWithSettle(
	rows []DwsRow,
	dates []string,
	refOrdersByDate map[string]int,
	metric MetricKey,
	settleIdx *SettlementIndex,
	filterChannels []string,
) []TrendPoint {
	byDate := make(map[string][]DwsRow, len(dates))
	for _, r := range rows {
		keyDate := r.BizDate
		if metric == MetricGrossProfit {
			if r.IsPresale {
				continue
			}
			keyDate = effectiveProfitDate(r)
			if keyDate == "" {
				continue
			}
		}
		byDate[keyDate] = append(byDate[keyDate], r)
	}

	points := make([]TrendPoint, 0, len(dates))
	for i, d := range dates {
		sum := summarizeRowsWindow(byDate[d], d, d, []string{d}, filterChannels, e.cfg, settleIdx)
		pt := TrendPoint{
			DayIndex: i + 1,
			Date:     d,
		}
		switch metric {
		case MetricRevenue:
			pt.Value, pt.HasSample = DecPtr(sum.revenue), true
		case MetricRefundAmount:
			pt.Value, pt.HasSample = DecPtr(sum.refundAmount), true
		case MetricNetRevenue:
			pt.Value, pt.HasSample = DecPtr(sum.netRevenue), true
		case MetricServiceFee:
			pt.Value, pt.HasSample = DecPtr(sum.serviceFee), true
		case MetricRefundOrders:
			cnt := 0
			if refOrdersByDate != nil {
				cnt = refOrdersByDate[d]
			} else {
				cnt = sum.refundOrders
			}
			pt.Value, pt.HasSample = DecPtr(decimal.NewFromInt(int64(cnt))), true
		case MetricNetRefundRate:
			if sum.revenue.IsPositive() {
				pt.Value, pt.HasSample = DecPtr(sum.refundAmount.Div(sum.revenue).Round(4)), true
			}
		case MetricGrossProfit:
			if sum.gpComplete {
				pt.Value, pt.HasSample = DecPtr(sum.gpSum), true
			}
		case MetricFreightIncome:
			pt.Value, pt.HasSample = DecPtr(sum.freightIncome), true
		case MetricFreightRefund:
			pt.Value, pt.HasSample = DecPtr(sum.freightRefund), true
		case MetricTotalNetRevenue:
			pt.Value, pt.HasSample = DecPtr(sum.totalNetRevenue), true
		case MetricUnitsSold:
			pt.Value, pt.HasSample = DecPtr(decimal.NewFromInt(int64(sum.unitsSold))), true
		}
		points = append(points, pt)
	}
	return points
}

func activeChannelsInWindow(rows []DwsRow, startDate, endDate string) []string {
	chSet := make(map[string]struct{})
	for _, r := range rows {
		if r.BizDate >= startDate && r.BizDate <= endDate && r.Channel != "" {
			chSet[r.Channel] = struct{}{}
		}
	}
	out := make([]string, 0, len(chSet))
	for ch := range chSet {
		out = append(out, ch)
	}
	sort.Strings(out)
	return out
}

func hasAnyBuyerCount(m map[string]EventOrderStats) bool {
	for _, st := range m {
		if st.BuyerPaidOrders > 0 {
			return true
		}
	}
	return false
}

func (e *Engine) buildEventDailyTrend(
	rows []DwsRow,
	dates []string,
	evByDate map[string]EventOrderStats,
	metric MetricKey,
	channels []string,
	settleIdx *SettlementIndex,
	allowActual bool,
) []TrendPoint {
	byDate := make(map[string][]DwsRow, len(dates))
	for _, r := range rows {
		byDate[r.BizDate] = append(byDate[r.BizDate], r)
	}
	points := make([]TrendPoint, 0, len(dates))
	for i, d := range dates {
		ev := evByDate[d]
		sum := summarizeRowsWindow(byDate[d], d, d, []string{d}, nil, e.cfg, nil)
		pt := TrendPoint{DayIndex: i + 1, Date: d}
		switch metric {
		case MetricTotalOrders:
			pt.Value, pt.HasSample = DecPtr(decimal.NewFromInt(int64(ev.TotalOrders))), true
		case MetricPaidOrders:
			pt.Value, pt.HasSample = DecPtr(decimal.NewFromInt(int64(ev.PaidOrders))), true
		case MetricShippedOrders:
			pt.Value, pt.HasSample = DecPtr(decimal.NewFromInt(int64(ev.ShippedOrders))), true
		case MetricShippingPackages:
			pt.Value, pt.HasSample = DecPtr(decimal.NewFromInt(int64(ev.ShippingPackages))), true
		case MetricConfirmedOrders:
			pt.Value, pt.HasSample = DecPtr(decimal.NewFromInt(int64(ev.ConfirmedOrders))), true
		case MetricAttachRate:
			if ev.PaidOrders > 0 {
				pt.Value = DecPtr(decimal.NewFromInt(int64(sum.unitsSold - sum.refundUnits)).Div(decimal.NewFromInt(int64(ev.PaidOrders))).Round(2))
				pt.HasSample = true
			}
		case MetricAvgOrderValue:
			if ev.PaidOrders > 0 {
				pt.Value = DecPtr(sum.revenue.Div(decimal.NewFromInt(int64(ev.PaidOrders))).Round(2))
				pt.HasSample = true
			}
		case MetricRepurchaseRate:
			if ev.BuyerPaidOrders > 0 {
				pt.Value = DecPtr(decimal.NewFromInt(int64(ev.BuyerRepurchaseOrders)).Div(decimal.NewFromInt(int64(ev.BuyerPaidOrders))).Round(4))
				pt.HasSample = true
			}
		case MetricFreightCost:
			fc := computeFreightCost(ev, []string{d}, channels, e.cfg, settleIdx, allowActual)
			if fc.hasSample {
				pt.Value, pt.HasSample = DecPtr(fc.value), true
			}
		}
		points = append(points, pt)
	}
	return points
}

func collectDimNamesWithEvents(
	curGroups, cmpGroups map[string][]DwsRow,
	curRefByDim, cmpRefByDim map[string]int,
	curEvByDim, cmpEvByDim map[string]EventOrderStats,
	targetIdx *TargetIndex,
	dim string,
	filterChannels []string,
) []string {
	base := collectDimNames(curGroups, cmpGroups, curRefByDim, cmpRefByDim, targetIdx, dim, filterChannels)
	set := make(map[string]struct{}, len(base)+len(curEvByDim)+len(cmpEvByDim))
	for _, s := range base {
		set[s] = struct{}{}
	}
	for k := range curEvByDim {
		if k != "" {
			set[k] = struct{}{}
		}
	}
	for k := range cmpEvByDim {
		if k != "" {
			set[k] = struct{}{}
		}
	}
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func emptyTrendPoints(dates []string) []TrendPoint {
	out := make([]TrendPoint, len(dates))
	for i, d := range dates {
		out[i] = TrendPoint{DayIndex: i + 1, Date: d, HasSample: false}
	}
	return out
}

func hasAnyDrawCount(m map[string]DrawOrderCount) bool {
	for _, v := range m {
		if v.PaidOrders > 0 {
			return true
		}
	}
	return false
}

func buildDrawRateTrend(dates []string, byDate map[string]DrawOrderCount) []TrendPoint {
	points := make([]TrendPoint, 0, len(dates))
	for i, d := range dates {
		pt := TrendPoint{DayIndex: i + 1, Date: d}
		if cnt, ok := byDate[d]; ok && cnt.PaidOrders > 0 {
			v := decimal.NewFromInt(int64(cnt.RepurchaseOrders)).Div(decimal.NewFromInt(int64(cnt.PaidOrders))).Round(4)
			pt.Value = DecPtr(v)
			pt.HasSample = true
		}
		points = append(points, pt)
	}
	return points
}

func (e *Engine) computeBreakdownItem(
	name, dim string,
	metric MetricKey,
	cRows, pRows []DwsRow,
	curRefOrd, cmpRefOrd int,
	curEv, cmpEv EventOrderStats,
	targetIdx *TargetIndex,
	settleIdx *SettlementIndex,
	rf *ResolvedFilter,
) BreakdownItem {
	var chFilter []string
	if dim == DimChannel && settleIdx != nil {
		chFilter = activeThirdPartyChannels(cRows, rf.StartDate, rf.EndDate, e.cfg)
	}
	var cmpChFilter []string
	if dim == DimChannel && settleIdx != nil {
		cmpChFilter = activeThirdPartyChannels(pRows, rf.CompareStart, rf.CompareEnd, e.cfg)
	}
	cs := summarizeRowsWindow(cRows, rf.StartDate, rf.EndDate, rf.CurrentDates, chFilter, e.cfg, settleIdx)
	ps := summarizeRowsWindow(pRows, rf.CompareStart, rf.CompareEnd, rf.CompareDates, cmpChFilter, e.cfg, settleIdx)
	def := MetricDefs[metric]

	item := BreakdownItem{
		Name:       name,
		SampleSize: cs.paidOrders,
	}

	var curVal, prevVal *decimal.Decimal
	var curOK, prevOK bool

	switch metric {
	case MetricRevenue:
		curVal, curOK = DecPtr(cs.revenue), true
		prevVal, prevOK = DecPtr(ps.revenue), true
	case MetricRefundAmount:
		curVal, curOK = DecPtr(cs.refundAmount), true
		prevVal, prevOK = DecPtr(ps.refundAmount), true
	case MetricNetRevenue:
		curVal, curOK = DecPtr(cs.netRevenue), true
		prevVal, prevOK = DecPtr(ps.netRevenue), true
	case MetricRefundOrders:
		curVal, curOK = DecPtr(decimal.NewFromInt(int64(curRefOrd))), true
		prevVal, prevOK = DecPtr(decimal.NewFromInt(int64(cmpRefOrd))), true
	case MetricServiceFee:
		curVal, curOK = DecPtr(cs.serviceFee), true
		prevVal, prevOK = DecPtr(ps.serviceFee), true
	case MetricNetRefundRate:
		if cs.revenue.IsPositive() {
			curVal, curOK = DecPtr(cs.refundAmount.Div(cs.revenue).Round(4)), true
		}
		if ps.revenue.IsPositive() {
			prevVal, prevOK = DecPtr(ps.refundAmount.Div(ps.revenue).Round(4)), true
		}
	case MetricGrossProfit:
		if cs.gpComplete {
			curVal, curOK = DecPtr(cs.gpSum), true
		}
		if ps.gpComplete {
			prevVal, prevOK = DecPtr(ps.gpSum), true
		}
	case MetricTargetRate:
		curTg := targetIdx.ProrateTarget(rf.CurrentDates, []string{name})
		cmpTg := targetIdx.ProrateTarget(rf.CompareDates, []string{name})
		if curTg.IsPositive() {
			curVal, curOK = DecPtr(cs.netRevenue.Div(curTg).Round(4)), true
		}
		if cmpTg.IsPositive() {
			prevVal, prevOK = DecPtr(ps.netRevenue.Div(cmpTg).Round(4)), true
		}
	case MetricGapAttr:
		curTg := targetIdx.ProrateTarget(rf.CurrentDates, []string{name})
		cmpTg := targetIdx.ProrateTarget(rf.CompareDates, []string{name})
		if curTg.IsPositive() {
			curVal, curOK = DecPtr(curTg.Sub(cs.netRevenue).Round(2)), true
		}
		if cmpTg.IsPositive() {
			prevVal, prevOK = DecPtr(cmpTg.Sub(ps.netRevenue).Round(2)), true
		}
	case MetricFreightIncome:
		curVal, curOK = DecPtr(cs.freightIncome), true
		prevVal, prevOK = DecPtr(ps.freightIncome), true
	case MetricFreightRefund:
		curVal, curOK = DecPtr(cs.freightRefund), true
		prevVal, prevOK = DecPtr(ps.freightRefund), true
	case MetricTotalNetRevenue:
		curVal, curOK = DecPtr(cs.totalNetRevenue), true
		prevVal, prevOK = DecPtr(ps.totalNetRevenue), true
	case MetricFreightCost:
		chScope := rf.Channels
		if dim == DimChannel {
			chScope = []string{name}
		}
		allowActual := dim == DimChannel && !hasSubChannelFilter(rf)
		cfc := computeFreightCost(curEv, rf.CurrentDates, chScope, e.cfg, settleIdx, allowActual)
		pfc := computeFreightCost(cmpEv, rf.CompareDates, chScope, e.cfg, settleIdx, allowActual)
		if cfc.hasSample {
			curVal, curOK = DecPtr(cfc.value), true
		}
		if pfc.hasSample {
			prevVal, prevOK = DecPtr(pfc.value), true
		}
	case MetricPaidOrders:
		curVal, curOK = DecPtr(decimal.NewFromInt(int64(curEv.PaidOrders))), true
		prevVal, prevOK = DecPtr(decimal.NewFromInt(int64(cmpEv.PaidOrders))), true
		item.SampleSize = curEv.PaidOrders
	case MetricTotalOrders:
		curVal, curOK = DecPtr(decimal.NewFromInt(int64(curEv.TotalOrders))), true
		prevVal, prevOK = DecPtr(decimal.NewFromInt(int64(cmpEv.TotalOrders))), true
		item.SampleSize = curEv.TotalOrders
	case MetricUnitsSold:
		curVal, curOK = DecPtr(decimal.NewFromInt(int64(cs.unitsSold))), true
		prevVal, prevOK = DecPtr(decimal.NewFromInt(int64(ps.unitsSold))), true
	case MetricAttachRate:
		item.SampleSize = curEv.PaidOrders
		if curEv.PaidOrders > 0 {
			curVal, curOK = DecPtr(decimal.NewFromInt(int64(cs.unitsSold-cs.refundUnits)).Div(decimal.NewFromInt(int64(curEv.PaidOrders))).Round(2)), true
		}
		if cmpEv.PaidOrders > 0 {
			prevVal, prevOK = DecPtr(decimal.NewFromInt(int64(ps.unitsSold-ps.refundUnits)).Div(decimal.NewFromInt(int64(cmpEv.PaidOrders))).Round(2)), true
		}
	case MetricAvgOrderValue:
		item.SampleSize = curEv.PaidOrders
		if curEv.PaidOrders > 0 {
			curVal, curOK = DecPtr(cs.revenue.Div(decimal.NewFromInt(int64(curEv.PaidOrders))).Round(2)), true
		}
		if cmpEv.PaidOrders > 0 {
			prevVal, prevOK = DecPtr(ps.revenue.Div(decimal.NewFromInt(int64(cmpEv.PaidOrders))).Round(2)), true
		}
	case MetricRepurchaseRate:
		item.SampleSize = curEv.BuyerPaidOrders
		if curEv.BuyerPaidOrders > 0 {
			curVal, curOK = DecPtr(decimal.NewFromInt(int64(curEv.BuyerRepurchaseOrders)).Div(decimal.NewFromInt(int64(curEv.BuyerPaidOrders))).Round(4)), true
		}
		if cmpEv.BuyerPaidOrders > 0 {
			prevVal, prevOK = DecPtr(decimal.NewFromInt(int64(cmpEv.BuyerRepurchaseOrders)).Div(decimal.NewFromInt(int64(cmpEv.BuyerPaidOrders))).Round(4)), true
		}
	case MetricShippedOrders:
		curVal, curOK = DecPtr(decimal.NewFromInt(int64(curEv.ShippedOrders))), true
		prevVal, prevOK = DecPtr(decimal.NewFromInt(int64(cmpEv.ShippedOrders))), true
		item.SampleSize = curEv.ShippedOrders
	case MetricShippingPackages:
		curVal, curOK = DecPtr(decimal.NewFromInt(int64(curEv.ShippingPackages))), true
		prevVal, prevOK = DecPtr(decimal.NewFromInt(int64(cmpEv.ShippingPackages))), true
		item.SampleSize = curEv.ShippingPackages
	case MetricConfirmedOrders:
		curVal, curOK = DecPtr(decimal.NewFromInt(int64(curEv.ConfirmedOrders))), true
		prevVal, prevOK = DecPtr(decimal.NewFromInt(int64(cmpEv.ConfirmedOrders))), true
		item.SampleSize = curEv.ConfirmedOrders
	}

	item.Value = curVal
	item.PrevValue = prevVal
	item.HasSample = curOK
	if curOK && prevOK && curVal != nil && prevVal != nil {
		diff := curVal.Sub(*prevVal)
		if def.Format == "percent" {
			item.Delta = DecPtr(diff.Round(4))
			item.PPChange = PercentPointDiff(*curVal, *prevVal)
			item.ChangeRate = ChangeRate(*curVal, *prevVal)
		} else {
			item.Delta = DecPtr(diff.Round(2))
			if metric != MetricGapAttr {
				item.ChangeRate = ChangeRate(*curVal, *prevVal)
			}
		}
	}
	return item
}

func sortBreakdownItems(items []BreakdownItem) {
	sort.Slice(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if a.Value == nil && b.Value == nil {
			return a.Name < b.Name
		}
		if a.Value == nil {
			return false
		}
		if b.Value == nil {
			return true
		}
		if !a.Value.Equal(*b.Value) {
			return a.Value.GreaterThan(*b.Value)
		}
		return a.Name < b.Name
	})
}

func buildDelayBandItem(
	band int8,
	label, shortLabel string,
	orders int,
	amt decimal.Decimal,
	totalOrders int,
	totalAmt decimal.Decimal,
	revenue decimal.Decimal,
) RefundDelayBandItem {
	amt = amt.Round(2)
	ordShare := decimal.Zero
	if totalOrders > 0 {
		ordShare = decimal.NewFromInt(int64(orders)).Div(decimal.NewFromInt(int64(totalOrders))).Round(4)
	}
	amtShare := decimal.Zero
	if totalAmt.IsPositive() {
		amtShare = amt.Div(totalAmt).Round(4)
	}
	var ratePP *decimal.Decimal
	if revenue.IsPositive() {
		ratePP = DecPtr(amt.Div(revenue).Mul(dec100).Round(2))
	}
	return RefundDelayBandItem{
		Band:            band,
		Label:           label,
		ShortLabel:      shortLabel,
		RefundOrders:    orders,
		OrderShare:      ordShare,
		RefundAmount:    amt,
		AmountShare:     amtShare,
		NetRefundRatePP: ratePP,
	}
}

// computeGapDecomposition enforces exact mathematical closure:
//
//	refundErosion + volumeEffect + aovEffect == gap (to 0.00 yuan).
func computeGapDecomposition(
	rev, rfd decimal.Decimal,
	paidOrders int,
	prevRev decimal.Decimal,
	prevPaidOrders int,
	target decimal.Decimal,
) GapDecomposition {
	rev = rev.Round(2)
	rfd = rfd.Round(2)
	net := rev.Sub(rfd).Round(2)
	tgt := target.Round(2)
	gap := tgt.Sub(net).Round(2)

	pg := decimal.Zero
	if paidOrders > 0 {
		pg = rev.Div(decimal.NewFromInt(int64(paidOrders)))
	}
	p0 := pg
	if prevPaidOrders > 0 && prevRev.IsPositive() {
		p0 = prevRev.Div(decimal.NewFromInt(int64(prevPaidOrders)))
	}

	refundErosion := rfd
	var volumeEffect, aovEffect decimal.Decimal
	neededOrders := 0

	if paidOrders > 0 && p0.IsPositive() {
		neededOrders = int(math.Round(tgt.Div(p0).InexactFloat64()))
		expectedRevAtP0 := decimal.NewFromInt(int64(paidOrders)).Mul(p0).Round(2)
		volumeEffect = tgt.Sub(expectedRevAtP0).Round(2)
		aovEffect = gap.Sub(refundErosion).Sub(volumeEffect).Round(2)
	} else {
		if p0.IsPositive() {
			neededOrders = int(math.Round(tgt.Div(p0).InexactFloat64()))
		}
		volumeEffect = tgt.Sub(rev).Round(2)
		aovEffect = decimal.Zero
	}

	var refundShare *decimal.Decimal
	if !gap.IsZero() {
		refundShare = DecPtr(refundErosion.Div(gap).Round(4))
	}
	var noRefundRate *decimal.Decimal
	if tgt.IsPositive() {
		noRefundRate = DecPtr(rev.Div(tgt).Round(4))
	}

	extraOrders := 0
	if gap.IsPositive() && pg.IsPositive() {
		extraOrders = int(math.Ceil(gap.Div(pg).InexactFloat64()))
	}

	primary := classifyGapPrimaryDriver(gap, refundErosion, volumeEffect, aovEffect)

	return GapDecomposition{
		TargetAmount:       tgt,
		Revenue:            rev,
		RefundAmount:       rfd,
		NetRevenue:         net,
		PaidOrders:         paidOrders,
		CurrentAOV:         pg.Round(2),
		BaselineAOV:        p0.Round(2),
		NeededOrders:       neededOrders,
		Gap:                gap,
		RefundErosion:      refundErosion,
		VolumeEffect:       volumeEffect,
		AOVEffect:          aovEffect,
		RefundErosionShare: refundShare,
		NoRefundTargetRate: noRefundRate,
		ExtraOrdersToClose: extraOrders,
		PrimaryDriver:      primary,
	}
}

func classifyGapPrimaryDriver(gap, refundErosion, volumeEffect, aovEffect decimal.Decimal) string {
	if !gap.IsPositive() {
		return "已超额"
	}
	type pair struct {
		name string
		val  decimal.Decimal
	}
	parts := []pair{
		{name: "退款侵蚀", val: refundErosion},
		{name: "单量不足", val: volumeEffect},
		{name: "客单价不足", val: aovEffect},
	}
	sort.SliceStable(parts, func(i, j int) bool {
		return parts[i].val.GreaterThan(parts[j].val)
	})
	if !parts[0].val.IsPositive() {
		return "无拖累"
	}
	return parts[0].name
}

func buildChannelTargetItem(ch string, tg, net, allTg, daysDec decimal.Decimal) ChannelTargetItem {
	tg = tg.Round(2)
	net = net.Round(2)
	variance := net.Sub(tg).Round(2)
	shortfall := tg.Sub(net).Round(2)

	shareOfAll := decimal.Zero
	if allTg.IsPositive() {
		shareOfAll = tg.Div(allTg).Round(4)
	}
	var rate *decimal.Decimal
	status := "no_target"
	if tg.IsPositive() {
		r := net.Div(tg).Round(4)
		rate = DecPtr(r)
		switch {
		case r.GreaterThanOrEqual(decimal.NewFromInt(1)):
			status = "achieved"
		case r.GreaterThanOrEqual(decimal.RequireFromString("0.9")):
			status = "warning"
		default:
			status = "behind"
		}
	}

	return ChannelTargetItem{
		Channel:          ch,
		TargetAmount:     tg,
		DailyTarget:      tg.Div(daysDec).Round(2),
		TargetShareOfAll: shareOfAll,
		NetRevenue:       net,
		DailyNetRevenue:  net.Div(daysDec).Round(2),
		TargetRate:       rate,
		VarianceAmount:   variance,
		ShortfallAmount:  shortfall,
		Status:           status,
	}
}

func buildMonthlyRateSeries(months []string, channels []string, rows []DwsRow, idx *TargetIndex) []MonthlyRateSeries {
	netByMonthCh := make(map[string]decimal.Decimal)
	for _, r := range rows {
		if len(r.BizDate) < 7 {
			continue
		}
		k := r.BizDate[:7] + "|" + r.Channel
		netByMonthCh[k] = netByMonthCh[k].Add(r.Revenue.Sub(r.RefundAmount))
	}

	buildFor := func(ch string) MonthlyRateSeries {
		pts := make([]MonthlyRatePoint, 0, len(months))
		for _, m := range months {
			endDate, err := MonthEndDate(m)
			if err != nil {
				continue
			}
			dates, err := DateRange(m+"-01", endDate)
			if err != nil {
				continue
			}
			var tg, net decimal.Decimal
			if ch == "total" {
				tg = idx.ProrateTarget(dates, channels)
				for _, c := range channels {
					net = net.Add(netByMonthCh[m+"|"+c])
				}
			} else {
				tg = idx.ProrateTarget(dates, []string{ch})
				net = netByMonthCh[m+"|"+ch]
			}
			net = net.Round(2)
			var rate *decimal.Decimal
			if tg.IsPositive() {
				rate = DecPtr(net.Div(tg).Round(4))
			}
			pts = append(pts, MonthlyRatePoint{
				Month:        m,
				TargetAmount: tg,
				NetRevenue:   net,
				TargetRate:   rate,
			})
		}
		return MonthlyRateSeries{Channel: ch, Points: pts}
	}

	series := make([]MonthlyRateSeries, 0, len(channels)+1)
	for _, ch := range channels {
		series = append(series, buildFor(ch))
	}
	if len(channels) > 1 {
		series = append(series, buildFor("total"))
	}
	return series
}

func buildTargetMeta(rows []MonthlyTargetRow) TargetMeta {
	srcSet := make(map[string]struct{})
	planSet := make(map[string]struct{})
	var lastSynced *time.Time
	minM, maxM := "", ""
	for _, r := range rows {
		if r.Source != "" {
			srcSet[r.Source] = struct{}{}
		}
		if r.PlanName != "" {
			planSet[r.PlanName] = struct{}{}
		}
		if r.SyncedAt != nil && (lastSynced == nil || r.SyncedAt.After(*lastSynced)) {
			t := *r.SyncedAt
			lastSynced = &t
		}
		if r.Month != "" {
			if minM == "" || r.Month < minM {
				minM = r.Month
			}
			if maxM == "" || r.Month > maxM {
				maxM = r.Month
			}
		}
	}
	sources := mapKeysSorted(srcSet)
	plans := mapKeysSorted(planSet)
	return TargetMeta{
		Sources:      sources,
		PlanNames:    plans,
		LastSyncedAt: lastSynced,
		MinMonth:     minM,
		MaxMonth:     maxM,
	}
}

func resolveTargetChannels(filterChs []string, rows []DwsRow, targets []MonthlyTargetRow) []string {
	if len(filterChs) > 0 {
		out := append([]string(nil), filterChs...)
		sortChannelsCanonical(out)
		return out
	}
	set := make(map[string]struct{})
	for _, r := range rows {
		if r.Channel != "" {
			set[r.Channel] = struct{}{}
		}
	}
	for _, t := range targets {
		if t.Channel != "" {
			set[t.Channel] = struct{}{}
		}
	}
	out := make([]string, 0, len(set))
	for ch := range set {
		out = append(out, ch)
	}
	sortChannelsCanonical(out)
	return out
}

func sortChannelsCanonical(chs []string) {
	order := map[string]int{
		ChannelXHS:         1,
		ChannelDouyin:      2,
		ChannelPrivateSite: 3,
	}
	sort.Slice(chs, func(i, j int) bool {
		oi, oki := order[chs[i]]
		oj, okj := order[chs[j]]
		if oki && okj {
			return oi < oj
		}
		if oki {
			return true
		}
		if okj {
			return false
		}
		return chs[i] < chs[j]
	})
}

func groupRowsByDim(rows []DwsRow, dim string) map[string][]DwsRow {
	out := make(map[string][]DwsRow)
	for _, r := range rows {
		var key string
		switch dim {
		case DimChannel:
			key = r.Channel
		case DimIP:
			key = r.IP
		case DimCategory:
			key = r.Category
		case DimModule:
			key = r.Module
		}
		out[key] = append(out[key], r)
	}
	return out
}

func collectDimNames(
	curGroups, cmpGroups map[string][]DwsRow,
	curRefByDim, cmpRefByDim map[string]int,
	targetIdx *TargetIndex,
	dim string,
	filterChs []string,
) []string {
	set := make(map[string]struct{})
	for k := range curGroups {
		set[k] = struct{}{}
	}
	for k := range cmpGroups {
		set[k] = struct{}{}
	}
	for k := range curRefByDim {
		set[k] = struct{}{}
	}
	for k := range cmpRefByDim {
		set[k] = struct{}{}
	}
	if dim == DimChannel && targetIdx != nil {
		if len(filterChs) > 0 {
			for _, ch := range filterChs {
				set[ch] = struct{}{}
			}
		} else {
			for _, ch := range targetIdx.channels {
				set[ch] = struct{}{}
			}
		}
	}
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func dwsQueryForCurrent(rf *ResolvedFilter) DwsQuery {
	return DwsQuery{
		StartDate:  rf.StartDate,
		EndDate:    rf.EndDate,
		Stage:      rf.Stage,
		Channels:   rf.Channels,
		Modules:    rf.Modules,
		IPs:        rf.IPs,
		Categories: rf.Categories,
		CleanMode:  rf.CleanMode,
	}
}

func dwsQueryForCompare(rf *ResolvedFilter) DwsQuery {
	return DwsQuery{
		StartDate:  rf.CompareStart,
		EndDate:    rf.CompareEnd,
		Stage:      rf.Stage,
		Channels:   rf.Channels,
		Modules:    rf.Modules,
		IPs:        rf.IPs,
		Categories: rf.Categories,
		CleanMode:  rf.CleanMode,
	}
}

func countQueryForCurrent(rf *ResolvedFilter, timeBasis, groupBy string) CountQuery {
	return CountQuery{
		StartDate:        rf.StartDate,
		EndDate:          rf.EndDate,
		Stage:            rf.Stage,
		Channels:         rf.Channels,
		Modules:          rf.Modules,
		IPs:              rf.IPs,
		Categories:       rf.Categories,
		CleanMode:        rf.CleanMode,
		RevenueTimeBasis: timeBasis,
		GroupBy:          groupBy,
	}
}

func countQueryForCompare(rf *ResolvedFilter, timeBasis, groupBy string) CountQuery {
	return CountQuery{
		StartDate:        rf.CompareStart,
		EndDate:          rf.CompareEnd,
		Stage:            rf.Stage,
		Channels:         rf.Channels,
		Modules:          rf.Modules,
		IPs:              rf.IPs,
		Categories:       rf.Categories,
		CleanMode:        rf.CleanMode,
		RevenueTimeBasis: timeBasis,
		GroupBy:          groupBy,
	}
}

func applyDimValueToCountQuery(q *CountQuery, dim, val string) {
	switch dim {
	case DimChannel:
		q.Channels = []string{val}
	case DimModule:
		q.Modules = []string{val}
	case DimIP:
		q.IPs = []string{val}
	case DimCategory:
		q.Categories = []string{val}
	}
}

func targetMonthBounds(dates ...string) (string, string) {
	minM, maxM := "", ""
	for _, d := range dates {
		if len(d) < 7 {
			continue
		}
		m := d[:7]
		if minM == "" || m < minM {
			minM = m
		}
		if maxM == "" || m > maxM {
			maxM = m
		}
	}
	return minM, maxM
}

func containsString(list []string, target string) bool {
	for _, s := range list {
		if s == target {
			return true
		}
	}
	return false
}

func mapKeysSorted(m map[string]struct{}) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
