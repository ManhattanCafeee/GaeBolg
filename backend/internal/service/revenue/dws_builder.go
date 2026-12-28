package revenue

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/shopspring/decimal"
)

const dwsRebuildChunkSize = 31

// DwsRebuilder recomputes dws_revenue_daily rows from DWD facts for specified calendar dates.
type DwsRebuilder struct {
	repo DwsRepository
	cfg  EngineConfig
}

// NewDwsRebuilder creates a DwsRebuilder.
func NewDwsRebuilder(repo DwsRepository, cfg EngineConfig) *DwsRebuilder {
	return &DwsRebuilder{
		repo: repo,
		cfg:  cfg,
	}
}

// RebuildRange rebuilds dws_revenue_daily for all calendar dates in [startDate, endDate] (inclusive).
func (b *DwsRebuilder) RebuildRange(ctx context.Context, channel, startDate, endDate string) (int, error) {
	dates, err := DateRange(startDate, endDate)
	if err != nil {
		return 0, err
	}
	return b.RebuildDates(ctx, channel, dates)
}

// RebuildDates rebuilds dws_revenue_daily atomically for a set of YYYY-MM-DD dates (chunked by <=31 days).
func (b *DwsRebuilder) RebuildDates(ctx context.Context, channel string, dates []string) (int, error) {
	if channel == "" {
		return 0, fmt.Errorf("channel is required for DWS rebuild")
	}
	uniqueDates, err := normalizeSortedDates(dates)
	if err != nil {
		return 0, err
	}
	if len(uniqueDates) == 0 {
		return 0, nil
	}

	// Expand rebuild scope with any prior/descendant biz_dates linked via profit_date (batch_completed_at)
	// or refunds of touched orders so cross-month official draw completion and order metadata updates
	// never leave stale profit_date/draw_kind rows in dws_revenue_daily.
	extraDates, err := b.repo.ResolveRelatedBizDates(ctx, channel, uniqueDates, b.cfg.timeBasis())
	if err != nil {
		return 0, fmt.Errorf("resolve related biz dates for %s: %w", channel, err)
	}
	if len(extraDates) > 0 {
		combined := make([]string, 0, len(uniqueDates)+len(extraDates))
		combined = append(combined, uniqueDates...)
		combined = append(combined, extraDates...)
		uniqueDates, err = normalizeSortedDates(combined)
		if err != nil {
			return 0, fmt.Errorf("normalize expanded biz dates: %w", err)
		}
	}

	skuCosts, err := b.repo.LoadSkuUnitCosts(ctx, channel)
	if err != nil {
		return 0, fmt.Errorf("load sku unit costs for %s: %w", channel, err)
	}

	totalRows := 0
	for i := 0; i < len(uniqueDates); i += dwsRebuildChunkSize {
		end := i + dwsRebuildChunkSize
		if end > len(uniqueDates) {
			end = len(uniqueDates)
		}
		chunk := uniqueDates[i:end]
		chunkStart := chunk[0]
		chunkEnd := chunk[len(chunk)-1]

		orders, err := b.repo.LoadOrdersForDates(ctx, channel, chunkStart, chunkEnd, b.cfg.timeBasis())
		if err != nil {
			return totalRows, fmt.Errorf("load orders %s [%s..%s]: %w", channel, chunkStart, chunkEnd, err)
		}
		refunds, err := b.repo.LoadRefundsForDates(ctx, channel, chunkStart, chunkEnd)
		if err != nil {
			return totalRows, fmt.Errorf("load refunds %s [%s..%s]: %w", channel, chunkStart, chunkEnd, err)
		}

		allowedDates := make(map[string]struct{}, len(chunk))
		for _, d := range chunk {
			allowedDates[d] = struct{}{}
		}
		rows := BuildDwsRows(orders, refunds, skuCosts, b.cfg, allowedDates)
		if err := b.repo.ReplaceDwsForDates(ctx, channel, chunk, rows); err != nil {
			return totalRows, fmt.Errorf("replace dws rows %s [%s..%s]: %w", channel, chunkStart, chunkEnd, err)
		}
		totalRows += len(rows)
	}
	return totalRows, nil
}

type dwsBucketKey struct {
	BizDate    string
	Channel    string
	Stage      string
	Module     string
	IP         string
	Category   string
	ProductKey string
	IsPresale  bool
	IsMixed    bool
	DrawKind   string
	ProfitDate string
}

type dwsBucketAcc struct {
	key                dwsBucketKey
	productName        string
	paidOrderIDs       map[string]struct{}
	confirmedOrderIDs  map[string]struct{}
	prePaidOrderIDs    map[string]struct{}
	preConfirmOrderIDs map[string]struct{}
	repurchaseOrdIDs   map[string]struct{}
	refundOrdIDs       map[string]struct{}
	unitsSold          int
	revenue            decimal.Decimal
	freightIncome      decimal.Decimal
	refundUnits        int
	refundAmount       decimal.Decimal
	freightRefund      decimal.Decimal
	netCOGS            decimal.Decimal
	hasActivity        bool
	allCostKnown       bool
}

func inferDrawKind(drawKind, module string) string {
	if drawKind != "" {
		return drawKind
	}
	if !IsDrawModule(module) {
		return ""
	}
	if containsSubstring(module, "官方") {
		return DrawKindOfficial
	}
	return DrawKindSelfMade
}

func resolveProfitDate(bizDate string, isPresale bool, drawKind string, batchCompletedAt *time.Time, loc *time.Location) string {
	if isPresale {
		return ""
	}
	if drawKind == DrawKindOfficial {
		if batchCompletedAt != nil && !batchCompletedAt.IsZero() {
			return batchCompletedAt.In(loc).Format(dateLayout)
		}
		return UnsettledProfitDateSentinel
	}
	return bizDate
}

// BuildDwsRows aggregates normalized order and refund facts into deterministic DwsRow records.
// If allowedDates is non-nil, only facts attributing to a date in allowedDates are included.
func BuildDwsRows(
	orders []FactOrderSnapshot,
	refunds []FactRefundSnapshot,
	skuCosts map[SkuCostKey]decimal.Decimal,
	cfg EngineConfig,
	allowedDates map[string]struct{},
) []DwsRow {
	loc := cfg.loc()
	basis := cfg.timeBasis()
	buckets := make(map[dwsBucketKey]*dwsBucketAcc)

	getBucket := func(k dwsBucketKey, productName string) *dwsBucketAcc {
		acc, ok := buckets[k]
		if !ok {
			acc = &dwsBucketAcc{
				key:                k,
				productName:        productName,
				paidOrderIDs:       make(map[string]struct{}),
				confirmedOrderIDs:  make(map[string]struct{}),
				prePaidOrderIDs:    make(map[string]struct{}),
				preConfirmOrderIDs: make(map[string]struct{}),
				repurchaseOrdIDs:   make(map[string]struct{}),
				refundOrdIDs:       make(map[string]struct{}),
				allCostKnown:       true,
			}
			buckets[k] = acc
		}
		if acc.productName == "" && productName != "" {
			acc.productName = productName
		}
		return acc
	}

	// 1. Aggregate paid orders
	for _, o := range orders {
		if !o.IsPaid {
			continue
		}
		var basisTime time.Time
		if basis == TimeBasisOrderTime {
			if o.OrderTime.IsZero() {
				continue
			}
			basisTime = o.OrderTime
		} else {
			if o.PayTime == nil || o.PayTime.IsZero() {
				continue
			}
			basisTime = *o.PayTime
		}
		bizDate := basisTime.In(loc).Format(dateLayout)
		if allowedDates != nil {
			if _, ok := allowedDates[bizDate]; !ok {
				continue
			}
		}

		stage := normalizeStage(o.Stage)
		module := nonEmptyOr(o.Module, DefaultModuleUnknown)
		isDrawRepurchase := o.IsRepurchase && IsDrawModule(module)
		drawKind := inferDrawKind(o.DrawKind, module)

		if len(o.Items) == 0 {
			isMixed := o.IsMixedOrder || IsMixedModule(module)
			isPresale := IsPresaleModule(module) && !isMixed
			profitDate := resolveProfitDate(bizDate, isPresale, drawKind, o.BatchCompletedAt, loc)
			k := dwsBucketKey{
				BizDate:    bizDate,
				Channel:    o.Channel,
				Stage:      stage,
				Module:     module,
				IP:         DefaultDimUnknown,
				Category:   DefaultDimUnknown,
				ProductKey: UnmappedProductKey,
				IsPresale:  isPresale,
				IsMixed:    isMixed,
				DrawKind:   drawKind,
				ProfitDate: profitDate,
			}
			acc := getBucket(k, UnmappedProductName)
			if o.ExtOrderID != "" {
				acc.paidOrderIDs[o.ExtOrderID] = struct{}{}
				if o.IsConfirmed {
					acc.confirmedOrderIDs[o.ExtOrderID] = struct{}{}
				}
				if isPresale {
					acc.prePaidOrderIDs[o.ExtOrderID] = struct{}{}
					if o.IsConfirmed {
						acc.preConfirmOrderIDs[o.ExtOrderID] = struct{}{}
					}
				}
				if isDrawRepurchase {
					acc.repurchaseOrdIDs[o.ExtOrderID] = struct{}{}
				}
			}
			acc.revenue = acc.revenue.Add(o.GoodsAmount.Round(2))
			acc.freightIncome = acc.freightIncome.Add(o.ShippingFee.Round(2))
			acc.hasActivity = true
			acc.allCostKnown = false
			continue
		}

		// Determine if order is mixed based on header flag or line composition.
		hasPresaleLine, hasSpotLine := false, false
		for _, it := range o.Items {
			if it.IsPresale {
				hasPresaleLine = true
			} else {
				hasSpotLine = true
			}
		}
		isMixed := o.IsMixedOrder || (hasPresaleLine && hasSpotLine)

		weights := make([]decimal.Decimal, len(o.Items))
		qtys := make([]int, len(o.Items))
		for i, it := range o.Items {
			weights[i] = it.PaidAmount
			qtys[i] = it.Quantity
		}
		allocs := allocateAmount(o.GoodsAmount.Round(2), weights, qtys)
		freightAllocs := allocateAmount(o.ShippingFee.Round(2), weights, qtys)

		for i, it := range o.Items {
			prodKey, prodName := resolveProductIdentity(it.ExtItemID, it.ExtSkuCode, it.ProductName)
			profitDate := resolveProfitDate(bizDate, it.IsPresale, drawKind, o.BatchCompletedAt, loc)
			k := dwsBucketKey{
				BizDate:    bizDate,
				Channel:    o.Channel,
				Stage:      stage,
				Module:     module,
				IP:         nonEmptyOr(it.IP, DefaultDimUnknown),
				Category:   nonEmptyOr(it.Category, DefaultDimUnknown),
				ProductKey: prodKey,
				IsPresale:  it.IsPresale,
				IsMixed:    isMixed,
				DrawKind:   drawKind,
				ProfitDate: profitDate,
			}
			acc := getBucket(k, prodName)
			if o.ExtOrderID != "" {
				// V9.5 P0 #4: For mixed orders, attach order-level counts to spot lines only so global totals never double-count;
				// track presale-containing orders separately in pre_paid_orders / pre_confirmed_orders.
				if !(isMixed && it.IsPresale) {
					acc.paidOrderIDs[o.ExtOrderID] = struct{}{}
					if o.IsConfirmed {
						acc.confirmedOrderIDs[o.ExtOrderID] = struct{}{}
					}
				}
				if it.IsPresale {
					acc.prePaidOrderIDs[o.ExtOrderID] = struct{}{}
					if o.IsConfirmed {
						acc.preConfirmOrderIDs[o.ExtOrderID] = struct{}{}
					}
				}
				if isDrawRepurchase {
					acc.repurchaseOrdIDs[o.ExtOrderID] = struct{}{}
				}
			}
			acc.unitsSold += it.Quantity
			acc.revenue = acc.revenue.Add(allocs[i])
			acc.freightIncome = acc.freightIncome.Add(freightAllocs[i])
			acc.hasActivity = true

			if it.IsPresale {
				acc.allCostKnown = false
			} else {
				cost, ok := lookupUnitCost(skuCosts, it.ExtItemID, it.ExtSkuCode, it.UnitCostSnapshot)
				if !ok {
					acc.allCostKnown = false
				} else {
					acc.netCOGS = acc.netCOGS.Add(cost.Mul(decimal.NewFromInt(int64(it.Quantity))))
				}
			}
		}
	}

	// 2. Aggregate completed refunds
	for _, r := range refunds {
		if !r.IsRefunded {
			continue
		}
		var refTime time.Time
		switch {
		case r.RefundFinishTime != nil && !r.RefundFinishTime.IsZero():
			refTime = *r.RefundFinishTime
		case !r.ExtUpdatedAt.IsZero():
			refTime = r.ExtUpdatedAt
		default:
			continue
		}
		bizDate := refTime.In(loc).Format(dateLayout)
		if allowedDates != nil {
			if _, ok := allowedDates[bizDate]; !ok {
				continue
			}
		}

		stage := normalizeStage(r.Stage)
		module := nonEmptyOr(r.Module, DefaultModuleUnknown)
		drawKind := inferDrawKind(r.DrawKind, module)
		orderKey := r.ExtOrderID
		if orderKey == "" {
			orderKey = r.ExtRefundID
		}

		if len(r.Items) == 0 {
			isMixed := r.IsMixedOrder || IsMixedModule(module)
			isPresale := IsPresaleModule(module) && !isMixed
			profitDate := resolveProfitDate(bizDate, isPresale, drawKind, r.BatchCompletedAt, loc)
			k := dwsBucketKey{
				BizDate:    bizDate,
				Channel:    r.Channel,
				Stage:      stage,
				Module:     module,
				IP:         DefaultDimUnknown,
				Category:   DefaultDimUnknown,
				ProductKey: UnmappedProductKey,
				IsPresale:  isPresale,
				IsMixed:    isMixed,
				DrawKind:   drawKind,
				ProfitDate: profitDate,
			}
			acc := getBucket(k, UnmappedProductName)
			if orderKey != "" {
				acc.refundOrdIDs[orderKey] = struct{}{}
			}
			acc.refundAmount = acc.refundAmount.Add(r.RefundGoodsAmount.Round(2))
			acc.freightRefund = acc.freightRefund.Add(r.RefundFreightAmount.Round(2))
			acc.hasActivity = true
			acc.allCostKnown = false
			continue
		}

		hasPresaleLine, hasSpotLine := false, false
		for _, it := range r.Items {
			if it.IsPresale {
				hasPresaleLine = true
			} else {
				hasSpotLine = true
			}
		}
		isMixed := r.IsMixedOrder || (hasPresaleLine && hasSpotLine)

		weights := make([]decimal.Decimal, len(r.Items))
		qtys := make([]int, len(r.Items))
		for i, it := range r.Items {
			weights[i] = it.RefundAmount
			qtys[i] = it.RefundedQty
		}
		allocs := allocateAmount(r.RefundGoodsAmount.Round(2), weights, qtys)
		freightRefundAllocs := allocateAmount(r.RefundFreightAmount.Round(2), weights, qtys)

		for i, it := range r.Items {
			prodKey, prodName := resolveProductIdentity(it.ExtItemID, it.ExtSkuCode, it.ProductName)
			profitDate := resolveProfitDate(bizDate, it.IsPresale, drawKind, r.BatchCompletedAt, loc)
			k := dwsBucketKey{
				BizDate:    bizDate,
				Channel:    r.Channel,
				Stage:      stage,
				Module:     module,
				IP:         nonEmptyOr(it.IP, DefaultDimUnknown),
				Category:   nonEmptyOr(it.Category, DefaultDimUnknown),
				ProductKey: prodKey,
				IsPresale:  it.IsPresale,
				IsMixed:    isMixed,
				DrawKind:   drawKind,
				ProfitDate: profitDate,
			}
			acc := getBucket(k, prodName)
			if orderKey != "" {
				acc.refundOrdIDs[orderKey] = struct{}{}
			}
			acc.refundUnits += it.RefundedQty
			acc.refundAmount = acc.refundAmount.Add(allocs[i])
			acc.freightRefund = acc.freightRefund.Add(freightRefundAllocs[i])
			acc.hasActivity = true

			if it.IsPresale {
				acc.allCostKnown = false
			} else {
				cost, ok := lookupUnitCost(skuCosts, it.ExtItemID, it.ExtSkuCode, nil)
				if !ok {
					acc.allCostKnown = false
				} else {
					acc.netCOGS = acc.netCOGS.Sub(cost.Mul(decimal.NewFromInt(int64(it.RefundedQty))))
				}
			}
		}
	}

	// 3. Materialize sorted DwsRow slice
	out := make([]DwsRow, 0, len(buckets))
	for _, acc := range buckets {
		rev := acc.revenue.Round(2)
		fInc := acc.freightIncome.Round(2)
		rfd := acc.refundAmount.Round(2)
		fRfd := acc.freightRefund.Round(2)
		netRev := rev.Sub(rfd)
		feeRate := cfg.FeeRateForChannel(acc.key.Channel)
		serviceFee := netRev.Mul(feeRate).Round(2)

		var gp *decimal.Decimal
		if !acc.key.IsPresale && acc.hasActivity && acc.allCostKnown {
			val := netRev.Sub(acc.netCOGS).Round(2)
			gp = &val
		}

		out = append(out, DwsRow{
			BizDate:            acc.key.BizDate,
			Channel:            acc.key.Channel,
			Stage:              acc.key.Stage,
			Module:             acc.key.Module,
			IP:                 acc.key.IP,
			Category:           acc.key.Category,
			ProductKey:         acc.key.ProductKey,
			IsPresale:          acc.key.IsPresale,
			IsMixed:            acc.key.IsMixed,
			DrawKind:           acc.key.DrawKind,
			ProfitDate:         acc.key.ProfitDate,
			ProductName:        acc.productName,
			PaidOrders:         len(acc.paidOrderIDs),
			ConfirmedOrders:    len(acc.confirmedOrderIDs),
			PrePaidOrders:      len(acc.prePaidOrderIDs),
			PreConfirmedOrders: len(acc.preConfirmOrderIDs),
			RepurchaseOrders:   len(acc.repurchaseOrdIDs),
			UnitsSold:          acc.unitsSold,
			Revenue:            rev,
			FreightIncome:      fInc,
			RefundOrders:       len(acc.refundOrdIDs),
			RefundUnits:        acc.refundUnits,
			RefundAmount:       rfd,
			FreightRefund:      fRfd,
			GrossProfit:        gp,
			ServiceFeeEst:      serviceFee,
		})
	}

	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.BizDate != b.BizDate {
			return a.BizDate < b.BizDate
		}
		if a.Channel != b.Channel {
			return a.Channel < b.Channel
		}
		if a.Stage != b.Stage {
			return a.Stage < b.Stage
		}
		if a.Module != b.Module {
			return a.Module < b.Module
		}
		if a.IP != b.IP {
			return a.IP < b.IP
		}
		if a.Category != b.Category {
			return a.Category < b.Category
		}
		if a.ProductKey != b.ProductKey {
			return a.ProductKey < b.ProductKey
		}
		if a.IsPresale != b.IsPresale {
			return !a.IsPresale && b.IsPresale
		}
		if a.IsMixed != b.IsMixed {
			return !a.IsMixed && b.IsMixed
		}
		if a.DrawKind != b.DrawKind {
			return a.DrawKind < b.DrawKind
		}
		return a.ProfitDate < b.ProfitDate
	})
	return out
}

// allocateAmount distributes total across len(weights) items with cent-exact conservation (sum == total).
func allocateAmount(total decimal.Decimal, weights []decimal.Decimal, quantities []int) []decimal.Decimal {
	n := len(weights)
	if n == 0 {
		return nil
	}
	if n == 1 {
		return []decimal.Decimal{total.Round(2)}
	}

	weightSum := decimal.Zero
	for _, w := range weights {
		if w.IsPositive() {
			weightSum = weightSum.Add(w)
		}
	}
	if weightSum.Round(2).Equal(total.Round(2)) {
		out := make([]decimal.Decimal, n)
		for i, w := range weights {
			out[i] = w.Round(2)
		}
		return out
	}

	out := make([]decimal.Decimal, n)
	running := decimal.Zero

	if weightSum.IsPositive() {
		for i := 0; i < n-1; i++ {
			w := weights[i]
			if !w.IsPositive() {
				out[i] = decimal.Zero
				continue
			}
			part := total.Mul(w).Div(weightSum).Round(2)
			out[i] = part
			running = running.Add(part)
		}
		out[n-1] = total.Sub(running).Round(2)
		return out
	}

	qtySum := 0
	for _, q := range quantities {
		if q > 0 {
			qtySum += q
		}
	}
	if qtySum > 0 {
		qDen := decimal.NewFromInt(int64(qtySum))
		for i := 0; i < n-1; i++ {
			q := quantities[i]
			if q <= 0 {
				out[i] = decimal.Zero
				continue
			}
			part := total.Mul(decimal.NewFromInt(int64(q))).Div(qDen).Round(2)
			out[i] = part
			running = running.Add(part)
		}
		out[n-1] = total.Sub(running).Round(2)
		return out
	}

	nDec := decimal.NewFromInt(int64(n))
	for i := 0; i < n-1; i++ {
		part := total.Div(nDec).Round(2)
		out[i] = part
		running = running.Add(part)
	}
	out[n-1] = total.Sub(running).Round(2)
	return out
}

func lookupUnitCost(skuCosts map[SkuCostKey]decimal.Decimal, itemID, skuCode string, snapshot *decimal.Decimal) (decimal.Decimal, bool) {
	if skuCosts != nil {
		if c, ok := skuCosts[SkuCostKey{ExtItemID: itemID, ExtSkuCode: skuCode}]; ok {
			return c, true
		}
		if skuCode != "" {
			if c, ok := skuCosts[SkuCostKey{ExtItemID: itemID, ExtSkuCode: ""}]; ok {
				return c, true
			}
		}
	}
	if snapshot != nil {
		return *snapshot, true
	}
	return decimal.Zero, false
}

func resolveProductIdentity(itemID, skuCode, productName string) (string, string) {
	key := itemID
	if key == "" {
		key = skuCode
	}
	if key == "" {
		key = productName
	}
	if key == "" {
		key = UnmappedProductKey
	}
	name := productName
	if name == "" {
		if key == UnmappedProductKey {
			name = UnmappedProductName
		} else {
			name = key
		}
	}
	return key, name
}

func normalizeStage(stage string) string {
	if stage == StageAfter {
		return StageAfter
	}
	return StageBefore
}

func nonEmptyOr(v, fallback string) string {
	if v != "" {
		return v
	}
	return fallback
}

func normalizeSortedDates(dates []string) ([]string, error) {
	if len(dates) == 0 {
		return nil, nil
	}
	seen := make(map[string]struct{}, len(dates))
	out := make([]string, 0, len(dates))
	for _, raw := range dates {
		t, err := ParseDate(raw)
		if err != nil {
			return nil, err
		}
		d := t.Format(dateLayout)
		if _, ok := seen[d]; ok {
			continue
		}
		seen[d] = struct{}{}
		out = append(out, d)
	}
	sort.Strings(out)
	return out, nil
}
