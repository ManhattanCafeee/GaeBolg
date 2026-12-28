package revenue

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/shopspring/decimal"
)

func isInventoryMetric(m MetricKey) bool {
	return m == MetricInventory || m == MetricInventoryAmount
}

func isEventMetric(m MetricKey) bool {
	switch m {
	case MetricFreightCost,
		MetricPaidOrders,
		MetricTotalOrders,
		MetricAttachRate,
		MetricAvgOrderValue,
		MetricRepurchaseRate,
		MetricShippedOrders,
		MetricShippingPackages,
		MetricConfirmedOrders:
		return true
	default:
		return false
	}
}

func (c EngineConfig) hasConfiguredFreightRate(channels []string) bool {
	if len(c.FreightCostRates) == 0 {
		return false
	}
	if len(channels) == 0 {
		for _, r := range c.FreightCostRates {
			if r.ForwardPerPackage.IsPositive() || r.ReversePerRefund.IsPositive() {
				return true
			}
		}
		return false
	}
	for _, ch := range channels {
		if r, ok := c.FreightCostRates[ch]; ok && (r.ForwardPerPackage.IsPositive() || r.ReversePerRefund.IsPositive()) {
			return true
		}
	}
	return false
}

func (c EngineConfig) freightRateFor(channel string) FreightCostRate {
	if c.FreightCostRates == nil {
		return FreightCostRate{}
	}
	if r, ok := c.FreightCostRates[channel]; ok {
		return r
	}
	if r, ok := c.FreightCostRates["default"]; ok {
		return r
	}
	return FreightCostRate{}
}

type freightCostResult struct {
	value     decimal.Decimal
	hasSample bool
	estimated bool
	reason    string
}

func computeFreightCost(
	stats EventOrderStats,
	dates []string,
	channels []string,
	cfg EngineConfig,
	settleIdx *SettlementIndex,
	allowActual bool,
) freightCostResult {
	// 1. Check complete actual monthly freight bills across requested channels & dates.
	if allowActual && settleIdx != nil && len(dates) > 0 && len(channels) > 0 {
		totalActual := decimal.Zero
		allActual := true
		for _, ch := range channels {
			chSum := decimal.Zero
			for _, d := range dates {
				if v, ok := settleIdx.DailyActualFreightCost(d, ch); ok {
					chSum = chSum.Add(v)
				} else {
					allActual = false
					break
				}
			}
			if !allActual {
				break
			}
			totalActual = totalActual.Add(chSum.Round(2))
		}
		if allActual {
			return freightCostResult{
				value:     totalActual.Round(2),
				hasSample: true,
				estimated: false,
			}
		}
	}

	// 2. Fallback to configured per-package forward + XHS reverse freight rates.
	if !cfg.hasConfiguredFreightRate(channels) {
		return freightCostResult{
			hasSample: false,
			estimated: true,
			reason:    "no_freight_rate",
		}
	}

	// Resolve representative forward/reverse rates (single channel if scoped, else xhs/default).
	var rate FreightCostRate
	if len(channels) == 1 {
		rate = cfg.freightRateFor(channels[0])
	} else {
		rate = cfg.freightRateFor(ChannelXHS)
		if !rate.ForwardPerPackage.IsPositive() && !rate.ReversePerRefund.IsPositive() {
			rate = cfg.freightRateFor("default")
		}
	}
	revRate := cfg.freightRateFor(ChannelXHS).ReversePerRefund
	if !revRate.IsPositive() {
		revRate = rate.ReversePerRefund
	}

	fwd := rate.ForwardPerPackage.Mul(decimal.NewFromInt(int64(stats.ShippingPackages)))
	rev := revRate.Mul(decimal.NewFromInt(int64(stats.XhsRefundOrders)))
	return freightCostResult{
		value:     fwd.Add(rev).Round(2),
		hasSample: true,
		estimated: true,
	}
}

type inventoryAgg struct {
	hasSnapshot  bool
	snapshotDate string
	totalQty     int
	totalAmount  decimal.Decimal
	costComplete bool
	hasInStock   bool
}

func aggregateInventoryRows(rows []InventorySnapshotRow) inventoryAgg {
	agg := inventoryAgg{costComplete: true}
	if len(rows) == 0 {
		agg.costComplete = false
		return agg
	}
	agg.hasSnapshot = true
	for _, r := range rows {
		if r.SnapshotDate > agg.snapshotDate {
			agg.snapshotDate = r.SnapshotDate
		}
		if r.StockQty <= 0 {
			continue
		}
		agg.hasInStock = true
		agg.totalQty += r.StockQty
		if r.UnitCost == nil {
			agg.costComplete = false
		} else {
			agg.totalAmount = agg.totalAmount.Add(r.UnitCost.Mul(decimal.NewFromInt(int64(r.StockQty))))
		}
	}
	agg.totalAmount = agg.totalAmount.Round(2)
	if !agg.hasInStock {
		agg.costComplete = true
	}
	return agg
}

func (e *Engine) inventoryTrend(ctx context.Context, rf *ResolvedFilter, metric MetricKey) (*TrendOut, error) {
	curRows, err := e.repo.ListInventorySnapshots(ctx, InventoryQuery{
		StartDate:  rf.StartDate,
		EndDate:    rf.EndDate,
		Channels:   rf.Channels,
		IPs:        rf.IPs,
		Categories: rf.Categories,
		LatestOnly: false,
	})
	if err != nil {
		return nil, fmt.Errorf("list current inventory snapshots: %w", err)
	}
	cmpRows, err := e.repo.ListInventorySnapshots(ctx, InventoryQuery{
		StartDate:  rf.CompareStart,
		EndDate:    rf.CompareEnd,
		Channels:   rf.Channels,
		IPs:        rf.IPs,
		Categories: rf.Categories,
		LatestOnly: false,
	})
	if err != nil {
		return nil, fmt.Errorf("list compare inventory snapshots: %w", err)
	}

	buildPoints := func(rows []InventorySnapshotRow, dates []string) ([]TrendPoint, bool, string) {
		byDate := make(map[string][]InventorySnapshotRow, len(dates))
		for _, r := range rows {
			byDate[r.SnapshotDate] = append(byDate[r.SnapshotDate], r)
		}
		pts := make([]TrendPoint, 0, len(dates))
		anySnapshot := false
		anyMissingCost := false
		for i, d := range dates {
			pt := TrendPoint{DayIndex: i + 1, Date: d}
			dayRows := byDate[d]
			if len(dayRows) == 0 {
				pts = append(pts, pt)
				continue
			}
			anySnapshot = true
			agg := aggregateInventoryRows(dayRows)
			if metric == MetricInventory {
				pt.Value = DecPtr(decimal.NewFromInt(int64(agg.totalQty)))
				pt.HasSample = true
			} else {
				if agg.costComplete {
					pt.Value = DecPtr(agg.totalAmount)
					pt.HasSample = true
				} else {
					anyMissingCost = true
				}
			}
			pts = append(pts, pt)
		}
		if !anySnapshot {
			return pts, false, "no_inventory_snapshot"
		}
		if metric == MetricInventoryAmount && anyMissingCost {
			return pts, true, "missing_unit_cost"
		}
		return pts, false, ""
	}

	alignLen := len(rf.CompareDates)
	if len(rf.CurrentDates) < alignLen {
		alignLen = len(rf.CurrentDates)
	}
	curPts, pendDef, reason := buildPoints(curRows, rf.CurrentDates)
	cmpPts, _, _ := buildPoints(cmpRows, rf.CompareDates[:alignLen])

	return &TrendOut{
		Metric:          metric,
		Period:          DateWindow{StartDate: rf.StartDate, EndDate: rf.EndDate, Days: len(rf.CurrentDates)},
		ComparePeriod:   DateWindow{StartDate: rf.CompareStart, EndDate: rf.CompareEnd, Days: len(rf.CompareDates)},
		DayIndexAligned: rf.LengthDiff,
		PendingDef:      pendDef,
		Reason:          reason,
		Current:         curPts,
		Compare:         cmpPts,
		Definition:      MetricDefs[metric],
	}, nil
}

func (e *Engine) inventoryBreakdown(ctx context.Context, rf *ResolvedFilter, req BreakdownRequest, dim, view string, topN int) (*BreakdownOut, error) {
	def := MetricDefs[req.Metric]
	out := &BreakdownOut{
		Metric:        req.Metric,
		Dim:           dim,
		View:          view,
		Supported:     true,
		SupportedDims: append([]string(nil), def.AllowedDims...),
		Additive:      def.Additive,
	}

	curRows, err := e.repo.ListInventorySnapshots(ctx, InventoryQuery{
		EndDate:    rf.EndDate,
		Channels:   rf.Channels,
		IPs:        rf.IPs,
		Categories: rf.Categories,
		LatestOnly: true,
	})
	if err != nil {
		return nil, fmt.Errorf("list current latest inventory: %w", err)
	}
	cmpRows, err := e.repo.ListInventorySnapshots(ctx, InventoryQuery{
		EndDate:    rf.CompareEnd,
		Channels:   rf.Channels,
		IPs:        rf.IPs,
		Categories: rf.Categories,
		LatestOnly: true,
	})
	if err != nil {
		return nil, fmt.Errorf("list compare latest inventory: %w", err)
	}
	if len(curRows) == 0 && len(cmpRows) == 0 {
		out.Reason = "no_inventory_snapshot"
		out.Items = []BreakdownItem{}
		return out, nil
	}

	groupInv := func(rows []InventorySnapshotRow) map[string][]InventorySnapshotRow {
		m := make(map[string][]InventorySnapshotRow)
		for _, r := range rows {
			k := r.IP
			if dim == DimCategory {
				k = r.Category
			}
			if strings.TrimSpace(k) == "" {
				k = DefaultDimUnknown
			}
			m[k] = append(m[k], r)
		}
		return m
	}

	curGroups := groupInv(curRows)
	cmpGroups := groupInv(cmpRows)
	nameSet := make(map[string]struct{}, len(curGroups)+len(cmpGroups))
	for k := range curGroups {
		nameSet[k] = struct{}{}
	}
	for k := range cmpGroups {
		nameSet[k] = struct{}{}
	}
	names := make([]string, 0, len(nameSet))
	for k := range nameSet {
		names = append(names, k)
	}
	sort.Strings(names)

	rawItems := make([]BreakdownItem, 0, len(names))
	totalCur := decimal.Zero
	for _, name := range names {
		ca := aggregateInventoryRows(curGroups[name])
		pa := aggregateInventoryRows(cmpGroups[name])
		item := BreakdownItem{
			Name:       name,
			SampleSize: ca.totalQty,
		}
		var cv, pv *decimal.Decimal
		if req.Metric == MetricInventory {
			if ca.hasSnapshot {
				cv = DecPtr(decimal.NewFromInt(int64(ca.totalQty)))
				item.HasSample = true
			}
			if pa.hasSnapshot {
				pv = DecPtr(decimal.NewFromInt(int64(pa.totalQty)))
			}
		} else {
			if ca.hasSnapshot && ca.costComplete {
				cv = DecPtr(ca.totalAmount)
				item.HasSample = true
			}
			if pa.hasSnapshot && pa.costComplete {
				pv = DecPtr(pa.totalAmount)
			}
		}
		item.Value = cv
		item.PrevValue = pv
		if cv != nil && pv != nil {
			item.Delta = DecPtr(cv.Sub(*pv).Round(2))
			item.ChangeRate = ChangeRate(*cv, *pv)
		}
		if cv != nil && cv.IsPositive() {
			totalCur = totalCur.Add(*cv)
		}
		rawItems = append(rawItems, item)
	}

	sortBreakdownItems(rawItems)

	if view == ViewTrend {
		allTrendRows, err := e.repo.ListInventorySnapshots(ctx, InventoryQuery{
			StartDate:  rf.StartDate,
			EndDate:    rf.EndDate,
			Channels:   rf.Channels,
			IPs:        rf.IPs,
			Categories: rf.Categories,
			LatestOnly: false,
		})
		if err != nil {
			return nil, fmt.Errorf("list trend inventory snapshots: %w", err)
		}
		byDimDate := make(map[string]map[string][]InventorySnapshotRow)
		for _, r := range allTrendRows {
			k := r.IP
			if dim == DimCategory {
				k = r.Category
			}
			if strings.TrimSpace(k) == "" {
				k = DefaultDimUnknown
			}
			if byDimDate[k] == nil {
				byDimDate[k] = make(map[string][]InventorySnapshotRow)
			}
			byDimDate[k][r.SnapshotDate] = append(byDimDate[k][r.SnapshotDate], r)
		}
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
			pts := make([]TrendPoint, 0, len(rf.CurrentDates))
			for idx, d := range rf.CurrentDates {
				pt := TrendPoint{DayIndex: idx + 1, Date: d}
				if dayRows := byDimDate[name][d]; len(dayRows) > 0 {
					agg := aggregateInventoryRows(dayRows)
					if req.Metric == MetricInventory {
						pt.Value = DecPtr(decimal.NewFromInt(int64(agg.totalQty)))
						pt.HasSample = true
					} else if agg.costComplete {
						pt.Value = DecPtr(agg.totalAmount)
						pt.HasSample = true
					}
				}
				pts = append(pts, pt)
			}
			series = append(series, BreakdownTrendSeries{Name: name, Points: pts})
		}
		out.Series = series
		return out, nil
	}

	for i := range rawItems {
		if rawItems[i].Value != nil && totalCur.IsPositive() {
			rawItems[i].Share = DecPtr(rawItems[i].Value.Div(totalCur).Round(4))
		}
	}
	if len(rawItems) > topN {
		rawItems = rawItems[:topN]
	}
	out.Items = rawItems
	return out, nil
}

func (e *Engine) inventoryProducts(ctx context.Context, rf *ResolvedFilter, req ProductsRequest, page, pageSize int) (*ProductsOut, error) {
	curRows, err := e.repo.ListInventorySnapshots(ctx, InventoryQuery{
		EndDate:    rf.EndDate,
		Channels:   rf.Channels,
		IPs:        rf.IPs,
		Categories: rf.Categories,
		LatestOnly: true,
	})
	if err != nil {
		return nil, fmt.Errorf("list current inventory products: %w", err)
	}
	cmpRows, err := e.repo.ListInventorySnapshots(ctx, InventoryQuery{
		EndDate:    rf.CompareEnd,
		Channels:   rf.Channels,
		IPs:        rf.IPs,
		Categories: rf.Categories,
		LatestOnly: true,
	})
	if err != nil {
		return nil, fmt.Errorf("list compare inventory products: %w", err)
	}
	if len(curRows) == 0 {
		return &ProductsOut{
			Metric:    req.Metric,
			Supported: true,
			Reason:    "no_inventory_snapshot",
			Page:      page,
			PageSize:  pageSize,
			Items:     []ProductItem{},
		}, nil
	}

	type invProd struct {
		key      string
		name     string
		ip       string
		category string
		qty      int
		amount   decimal.Decimal
		costOK   bool
		hasStock bool
	}
	buildInvMap := func(rows []InventorySnapshotRow) map[string]*invProd {
		m := make(map[string]*invProd)
		for _, r := range rows {
			pk := r.ExtItemID
			if pk == "" {
				pk = r.ExtSkuCode
			}
			if pk == "" {
				pk = UnmappedProductKey
			}
			p, ok := m[pk]
			if !ok {
				p = &invProd{key: pk, name: r.ProductName, ip: r.IP, category: r.Category, costOK: true}
				m[pk] = p
			}
			if p.name == "" && r.ProductName != "" {
				p.name = r.ProductName
			}
			if r.StockQty > 0 {
				p.hasStock = true
				p.qty += r.StockQty
				if r.UnitCost == nil {
					p.costOK = false
				} else {
					p.amount = p.amount.Add(r.UnitCost.Mul(decimal.NewFromInt(int64(r.StockQty))))
				}
			}
		}
		return m
	}

	curMap := buildInvMap(curRows)
	cmpMap := buildInvMap(cmpRows)
	kw := strings.ToLower(strings.TrimSpace(req.Keyword))

	all := make([]ProductItem, 0, len(curMap))
	missingCostCount := 0
	for _, p := range curMap {
		if kw != "" && !strings.Contains(strings.ToLower(p.name), kw) && !strings.Contains(strings.ToLower(p.key), kw) {
			continue
		}
		var val, prevVal *decimal.Decimal
		if req.Metric == MetricInventory {
			val = DecPtr(decimal.NewFromInt(int64(p.qty)))
			if cp, ok := cmpMap[p.key]; ok {
				prevVal = DecPtr(decimal.NewFromInt(int64(cp.qty)))
			}
		} else {
			if p.hasStock && !p.costOK {
				missingCostCount++
				continue
			}
			val = DecPtr(p.amount.Round(2))
			if cp, ok := cmpMap[p.key]; ok && (!cp.hasStock || cp.costOK) {
				prevVal = DecPtr(cp.amount.Round(2))
			}
		}
		var delta, chgRate *decimal.Decimal
		if val != nil && prevVal != nil {
			delta = DecPtr(val.Sub(*prevVal).Round(2))
			chgRate = ChangeRate(*val, *prevVal)
		}
		all = append(all, ProductItem{
			ProductKey:  p.key,
			ProductName: p.name,
			IP:          p.ip,
			Category:    p.category,
			Value:       val,
			PrevValue:   prevVal,
			Delta:       delta,
			ChangeRate:  chgRate,
			UnitsSold:   p.qty,
			SampleSize:  p.qty,
		})
	}

	sort.Slice(all, func(i, j int) bool {
		vi, vj := decimal.Zero, decimal.Zero
		if all[i].Value != nil {
			vi = *all[i].Value
		}
		if all[j].Value != nil {
			vj = *all[j].Value
		}
		if !vi.Equal(vj) {
			return vi.GreaterThan(vj)
		}
		return all[i].ProductKey < all[j].ProductKey
	})

	total := len(all)
	offset := int64(page-1) * int64(pageSize)
	if offset >= int64(total) {
		reason := ""
		if req.Metric == MetricInventoryAmount && total == 0 && missingCostCount > 0 {
			reason = "missing_unit_cost"
		}
		return &ProductsOut{
			Metric:    req.Metric,
			Supported: true,
			Reason:    reason,
			Total:     total,
			Page:      page,
			PageSize:  pageSize,
			Items:     []ProductItem{},
		}, nil
	}
	end := offset + int64(pageSize)
	if end > int64(total) {
		end = int64(total)
	}
	return &ProductsOut{
		Metric:    req.Metric,
		Supported: true,
		Total:     total,
		Page:      page,
		PageSize:  pageSize,
		Items:     all[offset:end],
	}, nil
}
