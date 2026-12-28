package revenue

import (
	"context"
	"errors"
	"math"
	"sort"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

// memRepo is a full in-memory implementation of Repository for offline unit tests.
type memRepo struct {
	dws          []DwsRow
	paidCounts   func(q CountQuery) map[string]int
	refCounts    func(q CountQuery) map[string]int
	drawCounts   func(q CountQuery) map[string]DrawOrderCount
	presaleCount func(q CountQuery) PresaleOrderCount
	eventCounts  func(q CountQuery) map[string]EventOrderStats
	inventories  []InventorySnapshotRow
	refundFacts  []RefundAnalysisFactRow
	targets      []MonthlyTargetRow
	settlements  []MonthlySettlementRow
}

func (m *memRepo) ListDwsRows(_ context.Context, q DwsQuery) ([]DwsRow, error) {
	var out []DwsRow
	for _, r := range m.dws {
		inBiz := r.BizDate >= q.StartDate && r.BizDate <= q.EndDate
		pDate := effectiveProfitDate(r)
		inProfit := !r.IsPresale && pDate != "" && pDate >= q.StartDate && pDate <= q.EndDate
		if !inBiz && !inProfit {
			continue
		}
		if q.Stage != "" && q.Stage != StageAll && r.Stage != q.Stage {
			continue
		}
		if len(q.Channels) > 0 && !containsString(q.Channels, r.Channel) {
			continue
		}
		if len(q.Modules) > 0 && !containsString(q.Modules, r.Module) {
			continue
		}
		if len(q.IPs) > 0 && !containsString(q.IPs, r.IP) {
			continue
		}
		if len(q.Categories) > 0 && !containsString(q.Categories, r.Category) {
			continue
		}
		if q.CleanMode {
			if r.IsPresale || (r.DrawKind == DrawKindOfficial && (pDate == "" || pDate > q.EndDate)) {
				continue
			}
		}
		out = append(out, r)
	}
	return out, nil
}

func (m *memRepo) ListOfficialDrawWaitingRows(_ context.Context, q DwsQuery) ([]DwsRow, error) {
	var out []DwsRow
	for _, r := range m.dws {
		pDate := effectiveProfitDate(r)
		if r.DrawKind != DrawKindOfficial || r.BizDate > q.EndDate || (pDate != "" && pDate <= q.EndDate) {
			continue
		}
		if q.Stage != "" && q.Stage != StageAll && r.Stage != q.Stage {
			continue
		}
		if len(q.Channels) > 0 && !containsString(q.Channels, r.Channel) {
			continue
		}
		if len(q.Modules) > 0 && !containsString(q.Modules, r.Module) {
			continue
		}
		if len(q.IPs) > 0 && !containsString(q.IPs, r.IP) {
			continue
		}
		if len(q.Categories) > 0 && !containsString(q.Categories, r.Category) {
			continue
		}
		out = append(out, r)
	}
	return out, nil
}

func (m *memRepo) CountPaidOrders(ctx context.Context, q CountQuery) (map[string]int, error) {
	if m.paidCounts != nil {
		return m.paidCounts(q), nil
	}
	rows, _ := m.ListDwsRows(ctx, DwsQuery{
		StartDate: q.StartDate, EndDate: q.EndDate, Stage: q.Stage,
		Channels: q.Channels, Modules: q.Modules, IPs: q.IPs, Categories: q.Categories,
		CleanMode: q.CleanMode,
	})
	out := make(map[string]int)
	for _, r := range rows {
		if r.BizDate < q.StartDate || r.BizDate > q.EndDate {
			continue
		}
		out[groupKeyOf(r, q.GroupBy)] += r.PaidOrders
	}
	return out, nil
}

func (m *memRepo) CountRefundOrders(ctx context.Context, q CountQuery) (map[string]int, error) {
	if m.refCounts != nil {
		return m.refCounts(q), nil
	}
	rows, _ := m.ListDwsRows(ctx, DwsQuery{
		StartDate: q.StartDate, EndDate: q.EndDate, Stage: q.Stage,
		Channels: q.Channels, Modules: q.Modules, IPs: q.IPs, Categories: q.Categories,
		CleanMode: q.CleanMode,
	})
	out := make(map[string]int)
	for _, r := range rows {
		if r.BizDate < q.StartDate || r.BizDate > q.EndDate {
			continue
		}
		out[groupKeyOf(r, q.GroupBy)] += r.RefundOrders
	}
	return out, nil
}

func (m *memRepo) CountDrawOrders(ctx context.Context, q CountQuery) (map[string]DrawOrderCount, error) {
	if m.drawCounts != nil {
		return m.drawCounts(q), nil
	}
	rows, _ := m.ListDwsRows(ctx, DwsQuery{
		StartDate: q.StartDate, EndDate: q.EndDate, Stage: q.Stage,
		Channels: q.Channels, Modules: q.Modules, IPs: q.IPs, Categories: q.Categories,
		CleanMode: q.CleanMode,
	})
	out := make(map[string]DrawOrderCount)
	for _, r := range rows {
		if r.BizDate < q.StartDate || r.BizDate > q.EndDate || !IsDrawModule(r.Module) {
			continue
		}
		k := groupKeyOf(r, q.GroupBy)
		c := out[k]
		c.PaidOrders += r.PaidOrders
		c.RepurchaseOrders += r.RepurchaseOrders
		out[k] = c
	}
	return out, nil
}

func (m *memRepo) CountPresaleOrders(ctx context.Context, q CountQuery) (PresaleOrderCount, error) {
	if m.presaleCount != nil {
		return m.presaleCount(q), nil
	}
	rows, _ := m.ListDwsRows(ctx, DwsQuery{
		StartDate: q.StartDate, EndDate: q.EndDate, Stage: q.Stage,
		Channels: q.Channels, Modules: q.Modules, IPs: q.IPs, Categories: q.Categories,
	})
	var res PresaleOrderCount
	for _, r := range rows {
		if r.BizDate < q.StartDate || r.BizDate > q.EndDate || !r.IsPresale {
			continue
		}
		res.PaidOrders += r.PrePaidOrders
		res.ConfirmedOrders += r.PreConfirmedOrders
	}
	return res, nil
}

func (m *memRepo) CountEventOrders(ctx context.Context, q CountQuery) (map[string]EventOrderStats, error) {
	if m.eventCounts != nil {
		return m.eventCounts(q), nil
	}
	rows, _ := m.ListDwsRows(ctx, DwsQuery{
		StartDate: q.StartDate, EndDate: q.EndDate, Stage: q.Stage,
		Channels: q.Channels, Modules: q.Modules, IPs: q.IPs, Categories: q.Categories,
		CleanMode: q.CleanMode,
	})
	out := make(map[string]EventOrderStats)
	for _, r := range rows {
		if r.BizDate < q.StartDate || r.BizDate > q.EndDate {
			continue
		}
		k := groupKeyOf(r, q.GroupBy)
		st := out[k]
		st.TotalOrders += r.PaidOrders
		st.PaidOrders += r.PaidOrders
		st.ShippedOrders += r.ConfirmedOrders
		st.ShippingPackages += r.ConfirmedOrders
		st.ConfirmedOrders += r.ConfirmedOrders
		if r.Channel == ChannelXHS {
			st.XhsRefundOrders += r.RefundOrders
		}
		out[k] = st
	}
	return out, nil
}

func (m *memRepo) ListInventorySnapshots(_ context.Context, q InventoryQuery) ([]InventorySnapshotRow, error) {
	var filtered []InventorySnapshotRow
	for _, row := range m.inventories {
		if len(q.Channels) > 0 && !containsString(q.Channels, row.Channel) {
			continue
		}
		if len(q.IPs) > 0 && !containsString(q.IPs, row.IP) {
			continue
		}
		if len(q.Categories) > 0 && !containsString(q.Categories, row.Category) {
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
	for _, r := range filtered {
		k := r.Channel + "|" + r.SellerID
		if r.SnapshotDate > maxDateByKey[k] {
			maxDateByKey[k] = r.SnapshotDate
		}
	}
	var out []InventorySnapshotRow
	for _, r := range filtered {
		if r.SnapshotDate == maxDateByKey[r.Channel+"|"+r.SellerID] {
			out = append(out, r)
		}
	}
	return out, nil
}

func groupKeyOf(r DwsRow, groupBy string) string {
	switch groupBy {
	case "date":
		return r.BizDate
	case DimChannel:
		return r.Channel
	case DimModule:
		return r.Module
	case DimIP:
		return r.IP
	case DimCategory:
		return r.Category
	default:
		return ""
	}
}

func (m *memRepo) ListRefundAnalysisRows(_ context.Context, q DwsQuery) ([]RefundAnalysisFactRow, error) {
	var out []RefundAnalysisFactRow
	for _, r := range m.refundFacts {
		if len(q.Channels) > 0 && !containsString(q.Channels, r.Channel) {
			continue
		}
		out = append(out, r)
	}
	return out, nil
}

func (m *memRepo) ListMonthlyTargets(_ context.Context, fromMonth, toMonth string, channels []string) ([]MonthlyTargetRow, error) {
	var out []MonthlyTargetRow
	for _, r := range m.targets {
		if fromMonth != "" && r.Month < fromMonth {
			continue
		}
		if toMonth != "" && r.Month > toMonth {
			continue
		}
		if len(channels) > 0 && !containsString(channels, r.Channel) {
			continue
		}
		out = append(out, r)
	}
	return out, nil
}

func (m *memRepo) ListMonthlySettlements(_ context.Context, fromMonth, toMonth string, channels []string) ([]MonthlySettlementRow, error) {
	var out []MonthlySettlementRow
	for _, r := range m.settlements {
		if fromMonth != "" && r.Month < fromMonth {
			continue
		}
		if toMonth != "" && r.Month > toMonth {
			continue
		}
		if len(channels) > 0 && !containsString(channels, r.Channel) {
			continue
		}
		out = append(out, r)
	}
	return out, nil
}

func (m *memRepo) GetFilterOptions(_ context.Context, allowedChannels []string) (*FiltersOut, error) {
	chSet, modSet, ipSet, catSet := map[string]struct{}{}, map[string]struct{}{}, map[string]struct{}{}, map[string]struct{}{}
	minD, maxD := "", ""
	for _, r := range m.dws {
		if len(allowedChannels) > 0 && !containsString(allowedChannels, r.Channel) {
			continue
		}
		chSet[r.Channel] = struct{}{}
		modSet[r.Module] = struct{}{}
		ipSet[r.IP] = struct{}{}
		catSet[r.Category] = struct{}{}
		if minD == "" || r.BizDate < minD {
			minD = r.BizDate
		}
		if maxD == "" || r.BizDate > maxD {
			maxD = r.BizDate
		}
	}
	keys := func(s map[string]struct{}) []string {
		out := make([]string, 0, len(s))
		for k := range s {
			out = append(out, k)
		}
		sort.Strings(out)
		return out
	}
	return &FiltersOut{
		Channels:   keys(chSet),
		Modules:    keys(modSet),
		IPs:        keys(ipSet),
		Categories: keys(catSet),
		MinDate:    minD,
		MaxDate:    maxD,
	}, nil
}

func findCard(t *testing.T, out *SummaryOut, key MetricKey) MetricCard {
	t.Helper()
	for _, c := range out.Metrics {
		if c.Key == key {
			return c
		}
	}
	t.Fatalf("metric card %s not found", key)
	return MetricCard{}
}

func TestResolveFilter_DefaultsAndValidation(t *testing.T) {
	rf, err := ResolveFilter(Filter{StartDate: "2026-11-08", EndDate: "2026-12-07"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(rf.CurrentDates) != 30 || rf.CompareStart != "2026-10-09" || rf.CompareEnd != "2026-11-07" || rf.LengthDiff || rf.Stage != StageAll {
		t.Fatalf("unexpected resolved filter: %+v", rf)
	}

	badCases := []Filter{
		{StartDate: "2026-12-10", EndDate: "2026-12-01"},
		{StartDate: "2026-01-01", EndDate: "2027-01-05"},
		{StartDate: "2026-12-01", EndDate: "2026-12-05", CompareStart: "2026-11-01"},
		{StartDate: "2026-12-01", EndDate: "2026-12-05", Stage: "unknown"},
	}
	for _, bc := range badCases {
		if _, err := ResolveFilter(bc); err == nil {
			t.Fatalf("expected validation error for %+v", bc)
		}
	}
}

func TestProrateTarget_CrossMonthAndLeapYear(t *testing.T) {
	idx := BuildTargetIndex([]MonthlyTargetRow{
		{Month: "2024-02", Channel: ChannelXHS, TargetAmount: d("29000.00")}, // 2024 leap year -> 1000/day
		{Month: "2024-03", Channel: ChannelXHS, TargetAmount: d("31000.00")}, // 31 days -> 1000/day
	})
	dates, err := DateRange("2024-02-28", "2024-03-02") // 2 days in Feb (28,29) + 2 days in Mar (1,2) = 4000.00
	if err != nil {
		t.Fatalf("DateRange failed: %v", err)
	}
	got := idx.ProrateTarget(dates, []string{ChannelXHS})
	if !got.Equal(d("4000.00")) {
		t.Fatalf("expected prorated leap-year cross-month target 4000.00, got %s", got)
	}
}

func TestEngine_Summary_All10MetricsAndEdgeCases(t *testing.T) {
	// Current period: 2026-12-01..2026-12-10 (10 days), target = 31000/31*10 = 10000.00
	// Compare period: 2026-11-21..2026-11-30 (10 days), target = 30000/30*10 = 10000.00
	// Current: rev=10000, rfd=1140 -> net=8860 -> targetRate=0.8860 (88.6%), netRefundRate=0.1140 (11.4%), gap=+1140
	// Compare: rev=10000, rfd=500  -> net=9500 -> targetRate=0.9500 (95.0%), netRefundRate=0.0500 (5.0%),  gap=+500
	// targetRate delta = -0.0640 -> pp_change = -6.40, change_rate = -6.4/95 = -0.0674
	gpCur := d("4500.00")
	gpCmp := d("4800.00")
	repo := &memRepo{
		dws: []DwsRow{
			{BizDate: "2026-12-01", Channel: ChannelXHS, Stage: StageBefore, Module: "小红书现货商城", IP: "IP-A", Category: "盲盒", ProductKey: "P1", ProductName: "Box1", PaidOrders: 50, UnitsSold: 60, Revenue: d("10000.00"), RefundOrders: 5, RefundUnits: 6, RefundAmount: d("1140.00"), GrossProfit: &gpCur},
			{BizDate: "2026-11-25", Channel: ChannelXHS, Stage: StageBefore, Module: "小红书现货商城", IP: "IP-A", Category: "盲盒", ProductKey: "P1", ProductName: "Box1", PaidOrders: 48, UnitsSold: 58, Revenue: d("10000.00"), RefundOrders: 3, RefundUnits: 3, RefundAmount: d("500.00"), GrossProfit: &gpCmp},
		},
		refCounts: func(q CountQuery) map[string]int {
			if q.StartDate == "2026-12-01" {
				return map[string]int{"": 4} // distinct order count differs from item-sum 5
			}
			return map[string]int{"": 3}
		},
		targets: []MonthlyTargetRow{
			{Month: "2026-11", Channel: ChannelXHS, TargetAmount: d("30000.00")},
			{Month: "2026-12", Channel: ChannelXHS, TargetAmount: d("31000.00")},
		},
	}

	eng := NewEngine(repo, DefaultEngineConfig())
	out, err := eng.Summary(context.Background(), Filter{
		StartDate: "2026-12-01",
		EndDate:   "2026-12-10",
		Channels:  []string{ChannelXHS},
	})
	if err != nil {
		t.Fatalf("Summary failed: %v", err)
	}
	if len(out.Metrics) != len(AllMetricKeys) {
		t.Fatalf("expected %d metrics, got %d", len(AllMetricKeys), len(out.Metrics))
	}

	// 1. netRevenue + target_rate_hint
	net := findCard(t, out, MetricNetRevenue)
	if !net.HasSample || !net.Value.Equal(d("8860.00")) || net.TargetRateHint == nil || !net.TargetRateHint.Equal(d("0.8860")) {
		t.Fatalf("unexpected netRevenue card: %+v", net)
	}
	// 2. targetRate pp_change = -6.40, change_rate = -0.0674
	tr := findCard(t, out, MetricTargetRate)
	if !tr.HasSample || !tr.Value.Equal(d("0.8860")) || !tr.PPChange.Equal(d("-6.40")) || !tr.ChangeRate.Equal(d("-0.0674")) {
		t.Fatalf("unexpected targetRate card: val=%v pp=%v chg=%v", tr.Value, tr.PPChange, tr.ChangeRate)
	}
	// 3. netRefundRate pp_change = +6.40
	nrr := findCard(t, out, MetricNetRefundRate)
	if !nrr.HasSample || !nrr.Value.Equal(d("0.1140")) || !nrr.PPChange.Equal(d("6.40")) {
		t.Fatalf("unexpected netRefundRate card: %+v", nrr)
	}
	// 4. refundOrders uses exact distinct count (4, not item-sum 5)
	ro := findCard(t, out, MetricRefundOrders)
	if !ro.Value.Equal(d("4")) || !ro.PrevValue.Equal(d("3")) {
		t.Fatalf("expected exact distinct refundOrders 4 vs 3, got %v vs %v", ro.Value, ro.PrevValue)
	}
	// 5. serviceFee = 8860 * 0.06 = 531.60, estimated = true
	sf := findCard(t, out, MetricServiceFee)
	if !sf.Estimated || !sf.Value.Equal(d("531.60")) {
		t.Fatalf("unexpected serviceFee card: %+v", sf)
	}
	// 6. grossProfit populated when all active rows have cost
	gp := findCard(t, out, MetricGrossProfit)
	if !gp.HasSample || gp.PendingDefinition || !gp.Value.Equal(d("4500.00")) {
		t.Fatalf("unexpected grossProfit card: %+v", gp)
	}
	// 7. drawRepurchaseRate -> null + no_draw_channel
	draw := findCard(t, out, MetricDrawRepurchaseRate)
	if draw.HasSample || draw.Value != nil || draw.Reason != "no_draw_channel" {
		t.Fatalf("expected drawRepurchaseRate no_draw_channel, got %+v", draw)
	}
	// 8. gapAttr -> +1140 vs +500 => expanded, ChangeRate must be nil
	gap := findCard(t, out, MetricGapAttr)
	if !gap.HasSample || !gap.Value.Equal(d("1140.00")) || gap.GapChangeMode != "expanded" || gap.ChangeRate != nil {
		t.Fatalf("unexpected gapAttr card: %+v", gap)
	}

	// Zero-denominator, missing-target, and missing-unit-cost checks
	emptyRepo := &memRepo{
		dws: []DwsRow{
			{BizDate: "2026-12-01", Channel: ChannelXHS, Stage: StageBefore, Module: "小红书现货商城", ProductKey: "P1", Revenue: d("0.00"), RefundAmount: d("50.00"), GrossProfit: nil},
		},
	}
	emptyOut, err := NewEngine(emptyRepo, DefaultEngineConfig()).Summary(context.Background(), Filter{StartDate: "2026-12-01", EndDate: "2026-12-01"})
	if err != nil {
		t.Fatalf("empty Summary failed: %v", err)
	}
	if c := findCard(t, emptyOut, MetricNetRefundRate); c.HasSample || c.Value != nil || c.Reason != "zero_denominator" {
		t.Fatalf("expected zero_denominator for netRefundRate, got %+v", c)
	}
	if c := findCard(t, emptyOut, MetricTargetRate); c.HasSample || c.Value != nil || c.Reason != "no_target" {
		t.Fatalf("expected no_target for targetRate, got %+v", c)
	}
	if c := findCard(t, emptyOut, MetricGapAttr); c.HasSample || c.Value != nil || c.Reason != "no_target" {
		t.Fatalf("expected no_target for gapAttr, got %+v", c)
	}
	if c := findCard(t, emptyOut, MetricGrossProfit); c.HasSample || c.Value != nil || !c.PendingDefinition {
		t.Fatalf("expected pending_definition=true for grossProfit, got %+v", c)
	}
}

func TestEngine_Trend_DayIndexAlignmentAndCumulative(t *testing.T) {
	repo := &memRepo{
		dws: []DwsRow{
			{BizDate: "2026-12-01", Channel: ChannelXHS, Stage: StageBefore, Module: "小红书现货商城", ProductKey: "P1", Revenue: d("1000"), RefundAmount: d("100")},
			{BizDate: "2026-12-02", Channel: ChannelXHS, Stage: StageBefore, Module: "小红书现货商城", ProductKey: "P1", Revenue: d("0"), RefundAmount: d("0")},
			{BizDate: "2026-12-03", Channel: ChannelXHS, Stage: StageBefore, Module: "小红书现货商城", ProductKey: "P1", Revenue: d("1100"), RefundAmount: d("0")},
			{BizDate: "2026-11-01", Channel: ChannelXHS, Stage: StageBefore, Module: "小红书现货商城", ProductKey: "P1", Revenue: d("500"), RefundAmount: d("50")},
			{BizDate: "2026-11-02", Channel: ChannelXHS, Stage: StageBefore, Module: "小红书现货商城", ProductKey: "P1", Revenue: d("600"), RefundAmount: d("0")},
		},
		targets: []MonthlyTargetRow{
			{Month: "2026-11", Channel: ChannelXHS, TargetAmount: d("30000")}, // 1000/day
			{Month: "2026-12", Channel: ChannelXHS, TargetAmount: d("31000")}, // 1000/day
		},
	}
	eng := NewEngine(repo, DefaultEngineConfig())

	// Different lengths: 3 days vs 2 days -> DayIndexAligned=true, compare length=2
	trOut, err := eng.Trend(context.Background(), Filter{
		StartDate: "2026-12-01", EndDate: "2026-12-03",
		CompareStart: "2026-11-01", CompareEnd: "2026-11-02",
	}, MetricTargetRate)
	if err != nil {
		t.Fatalf("Trend targetRate failed: %v", err)
	}
	if !trOut.DayIndexAligned || !trOut.Cumulative || len(trOut.Current) != 3 || len(trOut.Compare) != 2 {
		t.Fatalf("unexpected trend meta: aligned=%v cum=%v curLen=%d cmpLen=%d", trOut.DayIndexAligned, trOut.Cumulative, len(trOut.Current), len(trOut.Compare))
	}
	// Day 1: cumNet=900 / 1000 = 0.9000; Day 2: 900 / 2000 = 0.4500; Day 3: 2000 / 3000 = 0.6667
	if !trOut.Current[0].Value.Equal(d("0.9000")) || !trOut.Current[1].Value.Equal(d("0.4500")) || !trOut.Current[2].Value.Equal(d("0.6667")) {
		t.Fatalf("unexpected cumulative targetRate series: %+v", trOut.Current)
	}

	// Daily netRefundRate on zero-revenue day (2026-12-02) must be nil / has_sample=false
	nrrOut, err := eng.Trend(context.Background(), Filter{
		StartDate: "2026-12-01", EndDate: "2026-12-03",
		CompareStart: "2026-11-01", CompareEnd: "2026-11-02",
	}, MetricNetRefundRate)
	if err != nil {
		t.Fatalf("Trend netRefundRate failed: %v", err)
	}
	if !nrrOut.Current[0].HasSample || nrrOut.Current[1].HasSample || nrrOut.Current[1].Value != nil {
		t.Fatalf("expected day 2 zero-denominator to have nil value, got %+v", nrrOut.Current)
	}
}

func TestEngine_Breakdown_AdditiveVsRatioAndRestrictedDims(t *testing.T) {
	repo := &memRepo{
		dws: []DwsRow{
			{BizDate: "2026-12-01", Channel: ChannelXHS, Stage: StageBefore, Module: "M1", IP: "IP1", Category: "C1", ProductKey: "P1", PaidOrders: 20, Revenue: d("500"), RefundAmount: d("50")},
			{BizDate: "2026-12-01", Channel: ChannelXHS, Stage: StageBefore, Module: "M1", IP: "IP2", Category: "C1", ProductKey: "P2", PaidOrders: 20, Revenue: d("300"), RefundAmount: d("60")},
			{BizDate: "2026-12-01", Channel: ChannelXHS, Stage: StageBefore, Module: "M1", IP: "IP3", Category: "C1", ProductKey: "P3", PaidOrders: 20, Revenue: d("150"), RefundAmount: d("45")},
			{BizDate: "2026-12-01", Channel: ChannelXHS, Stage: StageBefore, Module: "M1", IP: "IP4", Category: "C1", ProductKey: "P4", PaidOrders: 20, Revenue: d("50"), RefundAmount: d("5")},
		},
	}
	eng := NewEngine(repo, DefaultEngineConfig())
	f := Filter{StartDate: "2026-12-01", EndDate: "2026-12-01"}

	// Additive metric with top_n=2 -> IP1, IP2, 其他 (150+50=200)
	addOut, err := eng.Breakdown(context.Background(), f, BreakdownRequest{Metric: MetricRevenue, Dim: DimIP, View: ViewSummary, TopN: 2})
	if err != nil {
		t.Fatalf("Breakdown revenue failed: %v", err)
	}
	if !addOut.Supported || !addOut.Additive || len(addOut.Items) != 3 {
		t.Fatalf("unexpected additive breakdown: %+v", addOut)
	}
	if addOut.Items[2].Name != OtherBucketLabel || !addOut.Items[2].Value.Equal(d("200.00")) || !addOut.Items[0].Share.Equal(d("0.5000")) {
		t.Fatalf("unexpected additive topN+其他 items: %+v", addOut.Items)
	}

	// Ratio metric with top_n=2 -> additive=false, NO "其他", sorted by rate desc (IP3=30%, IP2=20%)
	ratioOut, err := eng.Breakdown(context.Background(), f, BreakdownRequest{Metric: MetricNetRefundRate, Dim: DimIP, View: ViewSummary, TopN: 2})
	if err != nil {
		t.Fatalf("Breakdown netRefundRate failed: %v", err)
	}
	if ratioOut.Additive || len(ratioOut.Items) != 2 || ratioOut.Items[0].Name != "IP3" || !ratioOut.Items[0].Value.Equal(d("0.3000")) {
		t.Fatalf("unexpected ratio breakdown: %+v", ratioOut)
	}

	// Restricted dim: serviceFee only allows channel
	unOut, err := eng.Breakdown(context.Background(), f, BreakdownRequest{Metric: MetricServiceFee, Dim: DimIP})
	if err != nil {
		t.Fatalf("Breakdown restricted dim failed: %v", err)
	}
	if unOut.Supported || len(unOut.SupportedDims) != 1 || unOut.SupportedDims[0] != DimChannel {
		t.Fatalf("expected unsupported dim response for serviceFee by ip, got %+v", unOut)
	}
}

func TestEngine_Products_MinSampleSearchAndUnsupported(t *testing.T) {
	repo := &memRepo{
		dws: []DwsRow{
			// Low-sample 1-order 100% refund noise -> filtered out by MIN_SAMPLE=10
			{BizDate: "2026-12-01", Channel: ChannelXHS, Stage: StageBefore, Module: "M1", IP: "IP1", Category: "C1", ProductKey: "NOISE", ProductName: "Noise Box", PaidOrders: 1, UnitsSold: 1, Revenue: d("200"), RefundOrders: 1, RefundAmount: d("200")},
			// Eligible product A: 12 orders, 25% refund
			{BizDate: "2026-12-01", Channel: ChannelXHS, Stage: StageBefore, Module: "M1", IP: "IP1", Category: "C1", ProductKey: "PA", ProductName: "Labubu Alpha", PaidOrders: 12, UnitsSold: 15, Revenue: d("1000"), RefundOrders: 3, RefundAmount: d("250")},
			// Eligible product B: 20 orders, 10% refund
			{BizDate: "2026-12-01", Channel: ChannelXHS, Stage: StageBefore, Module: "M1", IP: "IP2", Category: "C1", ProductKey: "PB", ProductName: "Molly Beta", PaidOrders: 20, UnitsSold: 25, Revenue: d("2000"), RefundOrders: 2, RefundAmount: d("200")},
		},
	}
	eng := NewEngine(repo, DefaultEngineConfig())
	f := Filter{StartDate: "2026-12-01", EndDate: "2026-12-01"}

	// Unsupported channel-level metrics
	for _, m := range []MetricKey{MetricTargetRate, MetricServiceFee, MetricGapAttr} {
		out, err := eng.Products(context.Background(), f, ProductsRequest{Metric: m})
		if err != nil || out.Supported {
			t.Fatalf("expected supported=false for %s, got err=%v out=%+v", m, err, out)
		}
	}

	// Default MIN_SAMPLE=10 excludes NOISE
	out, err := eng.Products(context.Background(), f, ProductsRequest{Metric: MetricNetRefundRate})
	if err != nil {
		t.Fatalf("Products netRefundRate failed: %v", err)
	}
	if out.MinSample != DefaultMinSample || out.Total != 2 || out.Items[0].ProductKey != "PA" || out.Items[1].ProductKey != "PB" {
		t.Fatalf("unexpected MIN_SAMPLE=10 ranking: %+v", out)
	}

	// Keyword filter keeps TotalUnfiltered=2, Total=1
	kwOut, err := eng.Products(context.Background(), f, ProductsRequest{Metric: MetricNetRefundRate, Keyword: "molly"})
	if err != nil {
		t.Fatalf("Products keyword search failed: %v", err)
	}
	if kwOut.TotalUnfiltered != 2 || kwOut.Total != 1 || kwOut.Items[0].ProductKey != "PB" {
		t.Fatalf("unexpected keyword search result: %+v", kwOut)
	}

	// Overriding min_sample=1 includes NOISE at rank #1
	one := 1
	lowOut, err := eng.Products(context.Background(), f, ProductsRequest{Metric: MetricNetRefundRate, MinSample: &one})
	if err != nil || lowOut.Total != 3 || lowOut.Items[0].ProductKey != "NOISE" {
		t.Fatalf("expected NOISE at rank #1 with min_sample=1, got err=%v out=%+v", err, lowOut)
	}
}

func TestEngine_RefundAnalysis_OverviewDelayBandsAndReasons(t *testing.T) {
	repo := &memRepo{
		dws: []DwsRow{
			{BizDate: "2026-12-01", Channel: ChannelXHS, Stage: StageBefore, Module: "M1", ProductKey: "P1", PaidOrders: 100, Revenue: d("10000.00")},
		},
		refundFacts: []RefundAnalysisFactRow{
			// Same order O1 has 2 partial refunds -> distinct refund_orders=1 for O1, refund_records=2
			{Channel: ChannelXHS, ExtRefundID: "R1", ExtOrderID: "O1", DelayBand: 0, StdReason: StdReasonQualityIssue, IsControllable: true, RefundGoodsAmount: d("200.00")},
			{Channel: ChannelXHS, ExtRefundID: "R2", ExtOrderID: "O1", DelayBand: 0, StdReason: StdReasonQualityIssue, IsControllable: true, RefundGoodsAmount: d("100.00")},
			{Channel: ChannelXHS, ExtRefundID: "R3", ExtOrderID: "O2", DelayBand: 2, StdReason: StdReasonDontWant, IsControllable: false, RefundGoodsAmount: d("500.00")},
			{Channel: ChannelXHS, ExtRefundID: "R4", ExtOrderID: "O3", DelayBand: 3, StdReason: StdReasonLogisticsDmg, IsControllable: false, RefundGoodsAmount: d("200.00")}, // controllable via default set
		},
	}

	eng := NewEngine(repo, DefaultEngineConfig())
	out, err := eng.RefundAnalysis(context.Background(), Filter{StartDate: "2026-12-01", EndDate: "2026-12-01"}, MetricNetRefundRate)
	if err != nil {
		t.Fatalf("RefundAnalysis failed: %v", err)
	}

	// Overview: 3 distinct orders, 4 refund records, 1000.00 refund amount, 10% net refund rate
	ov := out.Overview
	if ov.RefundOrders != 3 || ov.RefundRecords != 4 || !ov.RefundAmount.Equal(d("1000.00")) || !ov.NetRefundRate.Equal(d("0.1000")) {
		t.Fatalf("unexpected overview: %+v", ov)
	}
	if ov.TopReason == nil || ov.TopReason.Reason != StdReasonDontWant {
		t.Fatalf("expected TOP reason %s, got %+v", StdReasonDontWant, ov.TopReason)
	}
	// Controllable = O1 (300) + O3 (200) -> 2 orders, 500.00 (50% amount share)
	if ov.ControllableSummary.RefundOrders != 2 || !ov.ControllableSummary.RefundAmount.Equal(d("500.00")) || !ov.ControllableSummary.AmountShare.Equal(d("0.5000")) {
		t.Fatalf("unexpected controllable summary: %+v", ov.ControllableSummary)
	}

	// 4 delay bands sum of NetRefundRatePP must equal NetRefundRate * 100 = 10.00
	if len(out.DelayBands) != 4 {
		t.Fatalf("expected 4 delay bands, got %d", len(out.DelayBands))
	}
	ppSum := decimal.Zero
	for _, b := range out.DelayBands {
		if b.NetRefundRatePP != nil {
			ppSum = ppSum.Add(*b.NetRefundRatePP)
		}
	}
	if !ppSum.Equal(d("10.00")) {
		t.Fatalf("expected delay band NetRefundRatePP sum == 10.00, got %s", ppSum)
	}

	// Reasons NetRefundRatePP sum also equals 10.00
	rPPSum := decimal.Zero
	for _, r := range out.Reasons {
		if r.NetRefundRatePP != nil {
			rPPSum = rPPSum.Add(*r.NetRefundRatePP)
		}
	}
	if !rPPSum.Equal(d("10.00")) {
		t.Fatalf("expected reason NetRefundRatePP sum == 10.00, got %s", rPPSum)
	}
}

func TestEngine_TargetGap_ExactClosureAndCompletedMonths(t *testing.T) {
	// Test exact 3-factor closure across tricky repeating-decimal AOVs and edge cases
	cases := []struct {
		name           string
		rev, rfd       decimal.Decimal
		paid           int
		prevRev        decimal.Decimal
		prevPaid       int
		target         decimal.Decimal
		wantDriver     string
		wantZeroAOVGap bool
	}{
		{
			name: "shortfall with repeating decimal AOVs",
			rev:  d("10000.00"), rfd: d("1333.33"), paid: 73,
			prevRev: d("9500.00"), prevPaid: 67, target: d("12345.67"),
			wantDriver: "单量不足",
		},
		{
			name: "surplus achievement (negative gap)",
			rev:  d("15000.00"), rfd: d("500.00"), paid: 100,
			prevRev: d("12000.00"), prevPaid: 90, target: d("12000.00"),
			wantDriver: "已超额",
		},
		{
			name: "zero current orders",
			rev:  d("0.00"), rfd: d("0.00"), paid: 0,
			prevRev: d("5000.00"), prevPaid: 25, target: d("8000.00"),
			wantDriver:     "单量不足",
			wantZeroAOVGap: true,
		},
		{
			name: "zero compare orders (baseline falls back to current AOV)",
			rev:  d("6000.00"), rfd: d("1000.00"), paid: 30,
			prevRev: d("0.00"), prevPaid: 0, target: d("8000.00"),
			wantDriver:     "单量不足",
			wantZeroAOVGap: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g := computeGapDecomposition(tc.rev, tc.rfd, tc.paid, tc.prevRev, tc.prevPaid, tc.target)
			sum := g.RefundErosion.Add(g.VolumeEffect).Add(g.AOVEffect)
			if !sum.Equal(g.Gap) {
				t.Fatalf("closure identity broken: refund(%s) + vol(%s) + aov(%s) = %s != gap(%s)",
					g.RefundErosion, g.VolumeEffect, g.AOVEffect, sum, g.Gap)
			}
			if tc.wantZeroAOVGap && !g.AOVEffect.IsZero() {
				t.Fatalf("expected zero AOVEffect, got %s", g.AOVEffect)
			}
			if g.PrimaryDriver != tc.wantDriver {
				t.Fatalf("expected primary driver %q, got %q", tc.wantDriver, g.PrimaryDriver)
			}
		})
	}

	// End-to-end TargetGap with completed months check (end_date=2026-12-07 -> Oct & Nov completed, Dec excluded)
	syncedAt := tShanghai(2026, 12, 1, 8, 0)
	repo := &memRepo{
		dws: []DwsRow{
			{BizDate: "2026-10-15", Channel: ChannelXHS, Stage: StageBefore, Module: "M1", ProductKey: "P1", PaidOrders: 50, Revenue: d("10000.00"), RefundAmount: d("500.00")},
			{BizDate: "2026-11-15", Channel: ChannelXHS, Stage: StageBefore, Module: "M1", ProductKey: "P1", PaidOrders: 60, Revenue: d("12000.00"), RefundAmount: d("600.00")},
			{BizDate: "2026-12-02", Channel: ChannelXHS, Stage: StageBefore, Module: "M1", ProductKey: "P1", PaidOrders: 20, Revenue: d("5000.00"), RefundAmount: d("400.00")},
		},
		targets: []MonthlyTargetRow{
			{Month: "2026-10", Channel: ChannelXHS, TargetAmount: d("10000.00"), PlanName: "H2 Plan", Source: "manual", SyncedAt: &syncedAt},
			{Month: "2026-11", Channel: ChannelXHS, TargetAmount: d("10000.00"), PlanName: "H2 Plan", Source: "manual", SyncedAt: &syncedAt},
			{Month: "2026-12", Channel: ChannelXHS, TargetAmount: d("31000.00"), PlanName: "H2 Plan", Source: "manual", SyncedAt: &syncedAt},
		},
	}

	eng := NewEngine(repo, DefaultEngineConfig())
	out, err := eng.TargetGap(context.Background(), Filter{StartDate: "2026-12-01", EndDate: "2026-12-07", Channels: []string{ChannelXHS}})
	if err != nil {
		t.Fatalf("TargetGap failed: %v", err)
	}
	if !out.HasTarget || out.TotalTarget == nil || !out.TotalTarget.TargetAmount.Equal(d("7000.00")) {
		t.Fatalf("expected 7-day Dec target 7000.00, got %+v", out.TotalTarget)
	}
	if len(out.MonthlyRates) != 1 || len(out.MonthlyRates[0].Points) != 2 {
		t.Fatalf("expected 2 completed months (2026-10, 2026-11), got %+v", out.MonthlyRates)
	}
	if out.MonthlyRates[0].Points[0].Month != "2026-10" || out.MonthlyRates[0].Points[1].Month != "2026-11" {
		t.Fatalf("unexpected completed months: %+v", out.MonthlyRates[0].Points)
	}
	ov := out.GapAttribution.Overall
	if !ov.RefundErosion.Add(ov.VolumeEffect).Add(ov.AOVEffect).Equal(ov.Gap) {
		t.Fatalf("end-to-end TargetGap closure failed: %+v", ov)
	}
}

func TestEngine_Filters(t *testing.T) {
	repo := &memRepo{
		dws: []DwsRow{
			{BizDate: "2026-12-05", Channel: ChannelXHS, Module: "小红书预售商城", IP: "IP-B", Category: "手办"},
			{BizDate: "2026-12-01", Channel: ChannelXHS, Module: "小红书现货商城", IP: "IP-A", Category: "盲盒"},
		},
	}
	out, err := NewEngine(repo, DefaultEngineConfig()).Filters(context.Background(), []string{ChannelXHS})
	if err != nil {
		t.Fatalf("Filters failed: %v", err)
	}
	if out.MinDate != "2026-12-01" || out.MaxDate != "2026-12-05" || len(out.Stages) != 3 || len(out.IPs) != 2 {
		t.Fatalf("unexpected Filters output: %+v", out)
	}
}

func TestEngine_Products_HugePageNoOverflow(t *testing.T) {
	repo := &memRepo{
		dws: []DwsRow{
			{BizDate: "2026-12-01", Channel: ChannelXHS, Stage: StageBefore, ProductKey: "P1", ProductName: "Item 1", PaidOrders: 5, Revenue: d("100.00")},
		},
	}
	eng := NewEngine(repo, DefaultEngineConfig())
	out, err := eng.Products(context.Background(), Filter{StartDate: "2026-12-01", EndDate: "2026-12-01"}, ProductsRequest{
		Metric:   MetricRevenue,
		Page:     math.MaxInt/10 + 1,
		PageSize: 20,
	})
	if err != nil {
		t.Fatalf("Products with huge page failed: %v", err)
	}
	if len(out.Items) != 0 || out.Total != 1 {
		t.Fatalf("expected empty page with total=1, got %+v", out)
	}
}

func TestCalendar_DateErrorPreservesUnwrapChain(t *testing.T) {
	_, err := ParseDate("2026-99-99")
	if err == nil {
		t.Fatal("expected error")
	}
	if !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected errors.Is(ErrInvalidInput), got %v", err)
	}
	var parseErr *time.ParseError
	if !errors.As(err, &parseErr) {
		t.Fatalf("expected errors.As(*time.ParseError), got %v", err)
	}

	_, merr := DaysInMonth("2026-99")
	if !errors.Is(merr, ErrInvalidInput) || !errors.As(merr, &parseErr) {
		t.Fatalf("DaysInMonth must preserve both ErrInvalidInput and *time.ParseError, got %v", merr)
	}
}

func TestEngine_DrawRepurchaseRate_AndMultiChannel(t *testing.T) {
	repo := &memRepo{
		dws: []DwsRow{
			// Compare period (2026-11-29..2026-11-30)
			{BizDate: "2026-11-29", Channel: ChannelPrivateSite, Stage: StageBefore, Module: "一番赏", IP: "IP-A", Category: "一番赏", ProductKey: "D-1", ProductName: "赏品1", PaidOrders: 10, RepurchaseOrders: 2, UnitsSold: 10, Revenue: d("590.00")},
			{BizDate: "2026-11-30", Channel: ChannelPrivateSite, Stage: StageBefore, Module: "盲盒机", IP: "IP-B", Category: "盲盒", ProductKey: "D-2", ProductName: "盲盒2", PaidOrders: 10, RepurchaseOrders: 3, UnitsSold: 10, Revenue: d("690.00")},
			// Current period (2026-12-01..2026-12-02): private_site draw + XHS normal
			{BizDate: "2026-12-01", Channel: ChannelPrivateSite, Stage: StageBefore, Module: "一番赏", IP: "IP-A", Category: "一番赏", ProductKey: "D-1", ProductName: "赏品1", PaidOrders: 12, RepurchaseOrders: 6, UnitsSold: 12, Revenue: d("708.00")},
			{BizDate: "2026-12-02", Channel: ChannelPrivateSite, Stage: StageBefore, Module: "盲盒机", IP: "IP-B", Category: "盲盒", ProductKey: "D-2", ProductName: "盲盒2", PaidOrders: 8, RepurchaseOrders: 2, UnitsSold: 8, Revenue: d("552.00")},
			{BizDate: "2026-12-01", Channel: ChannelXHS, Stage: StageBefore, Module: "小红书现货商城", IP: "IP-A", Category: "手办", ProductKey: "X-1", ProductName: "小红书手办", PaidOrders: 20, UnitsSold: 20, Revenue: d("1000.00")},
		},
	}

	eng := NewEngine(repo, DefaultEngineConfig())
	f := Filter{
		StartDate: "2026-12-01",
		EndDate:   "2026-12-02",
		Channels:  []string{ChannelXHS, ChannelPrivateSite},
	}

	// 1. Summary: drawRepurchaseRate = (6+2)/(12+8) = 8/20 = 0.4000 vs compare 5/20 = 0.2500 (+15pp)
	//    serviceFee = XHS 1000*0.06 (60.00) + private_site 1260*0 (0.00) = 60.00
	sum, err := eng.Summary(context.Background(), f)
	if err != nil {
		t.Fatalf("Summary failed: %v", err)
	}
	drawCard := findCard(t, sum, MetricDrawRepurchaseRate)
	if !drawCard.HasSample || drawCard.PendingDefinition || drawCard.Value == nil || !drawCard.Value.Equal(d("0.4000")) {
		t.Fatalf("expected drawRepurchaseRate=0.4000, got %+v", drawCard)
	}
	if drawCard.PPChange == nil || !drawCard.PPChange.Equal(d("15.00")) {
		t.Fatalf("expected drawRepurchaseRate pp_change=+15.00, got %+v", drawCard.PPChange)
	}
	sfCard := findCard(t, sum, MetricServiceFee)
	if sfCard.Value == nil || !sfCard.Value.Equal(d("60.00")) {
		t.Fatalf("expected multi-channel serviceFee=60.00 (xhs 6%% + private_site 0%%), got %+v", sfCard)
	}

	// 2. Trend: 2026-12-01 = 6/12 = 0.5000, 2026-12-02 = 2/8 = 0.2500
	tr, err := eng.Trend(context.Background(), f, MetricDrawRepurchaseRate)
	if err != nil {
		t.Fatalf("Trend failed: %v", err)
	}
	if tr.PendingDef || len(tr.Current) != 2 || !tr.Current[0].Value.Equal(d("0.5000")) || !tr.Current[1].Value.Equal(d("0.2500")) {
		t.Fatalf("unexpected drawRepurchaseRate trend: %+v", tr)
	}

	// 3. Breakdown by module (summary & trend views)
	bd, err := eng.Breakdown(context.Background(), f, BreakdownRequest{Metric: MetricDrawRepurchaseRate, Dim: DimModule, View: ViewSummary})
	if err != nil {
		t.Fatalf("Breakdown summary failed: %v", err)
	}
	if bd.Additive || len(bd.Items) != 2 || bd.Items[0].Name != "一番赏" || !bd.Items[0].Value.Equal(d("0.5000")) || bd.Items[0].SampleSize != 12 {
		t.Fatalf("unexpected drawRepurchaseRate breakdown summary: %+v", bd)
	}
	bdTrend, err := eng.Breakdown(context.Background(), f, BreakdownRequest{Metric: MetricDrawRepurchaseRate, Dim: DimModule, View: ViewTrend})
	if err != nil {
		t.Fatalf("Breakdown trend failed: %v", err)
	}
	if len(bdTrend.Series) != 2 {
		t.Fatalf("expected 2 trend series, got %+v", bdTrend.Series)
	}

	// 4. Products with MIN_SAMPLE=10: D-1 (paid=12, rate=0.5000) included; D-2 (paid=8) filtered out; X-1 (non-draw) excluded
	prods, err := eng.Products(context.Background(), f, ProductsRequest{Metric: MetricDrawRepurchaseRate})
	if err != nil {
		t.Fatalf("Products failed: %v", err)
	}
	if !prods.Supported || len(prods.Items) != 1 || prods.Items[0].ProductKey != "D-1" || !prods.Items[0].Value.Equal(d("0.5000")) {
		t.Fatalf("unexpected drawRepurchaseRate products: %+v", prods)
	}
}
