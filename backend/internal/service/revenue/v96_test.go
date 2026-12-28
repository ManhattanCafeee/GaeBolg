package revenue

import (
	"context"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func TestV96MixedOrderAndDualProfitDateDwsBuilder(t *testing.T) {
	loc := ShanghaiLocation()
	payNov := time.Date(2026, 11, 28, 12, 0, 0, 0, loc)
	doneDec := time.Date(2026, 12, 3, 18, 0, 0, 0, loc)
	payDec := time.Date(2026, 12, 2, 14, 0, 0, 0, loc)

	skuCosts := map[SkuCostKey]decimal.Decimal{
		{ExtItemID: "I-SPOT", ExtSkuCode: "S1"}: decimal.RequireFromString("40.00"),
		{ExtItemID: "I-DRAW", ExtSkuCode: "D1"}: decimal.RequireFromString("30.00"),
	}
	orders := []FactOrderSnapshot{
		{
			Channel:      ChannelXHS,
			ExtOrderID:   "MIX-1",
			Module:       "小红书预售/现货混合商城",
			Stage:        StageAfter,
			OrderTime:    payDec,
			PayTime:      &payDec,
			GoodsAmount:  decimal.RequireFromString("300.00"),
			IsPaid:       true,
			IsConfirmed:  true,
			IsMixedOrder: true,
			Items: []FactOrderItemSnapshot{
				{ExtItemID: "I-SPOT", ExtSkuCode: "S1", ProductName: "现货A", IP: "IP1", Category: "手办", Quantity: 1, PaidAmount: decimal.RequireFromString("100.00"), IsPresale: false},
				{ExtItemID: "I-PRE", ExtSkuCode: "P1", ProductName: "预售B", IP: "IP1", Category: "手办", Quantity: 1, PaidAmount: decimal.RequireFromString("200.00"), IsPresale: true},
			},
		},
		{
			Channel:          ChannelPrivateSite,
			ExtOrderID:       "OFF-DONE",
			Module:           "一番赏",
			Stage:            StageAfter,
			OrderTime:        payNov,
			PayTime:          &payNov,
			GoodsAmount:      decimal.RequireFromString("100.00"),
			IsPaid:           true,
			IsConfirmed:      true,
			DrawKind:         DrawKindOfficial,
			BatchCompletedAt: &doneDec,
			Items: []FactOrderItemSnapshot{
				{ExtItemID: "I-DRAW", ExtSkuCode: "D1", ProductName: "官方赏A", IP: "IP1", Category: "抽赏", Quantity: 1, PaidAmount: decimal.RequireFromString("100.00")},
			},
		},
		{
			Channel:     ChannelPrivateSite,
			ExtOrderID:  "OFF-OPEN",
			Module:      "一番赏",
			Stage:       StageAfter,
			OrderTime:   payDec,
			PayTime:     &payDec,
			GoodsAmount: decimal.RequireFromString("80.00"),
			IsPaid:      true,
			IsConfirmed: true,
			DrawKind:    DrawKindOfficial,
			Items: []FactOrderItemSnapshot{
				{ExtItemID: "I-DRAW", ExtSkuCode: "D1", ProductName: "官方赏A", IP: "IP1", Category: "抽赏", Quantity: 1, PaidAmount: decimal.RequireFromString("80.00")},
			},
		},
	}

	rows := BuildDwsRows(orders, nil, skuCosts, DefaultEngineConfig(), nil)
	if len(rows) != 4 {
		t.Fatalf("expected 4 DWS rows, got %d: %+v", len(rows), rows)
	}

	// Verify mixed order: spot row has PaidOrders=1 & GP=60.00; presale row has PaidOrders=0, PrePaidOrders=1 & GP=nil.
	var spotRow, preRow, offDoneRow, offOpenRow *DwsRow
	for i := range rows {
		r := &rows[i]
		switch {
		case r.ProductKey == "I-SPOT":
			spotRow = r
		case r.ProductKey == "I-PRE":
			preRow = r
		case r.BizDate == "2026-11-28" && r.DrawKind == DrawKindOfficial:
			offDoneRow = r
		case r.BizDate == "2026-12-02" && r.DrawKind == DrawKindOfficial:
			offOpenRow = r
		}
	}
	if spotRow == nil || preRow == nil || offDoneRow == nil || offOpenRow == nil {
		t.Fatalf("missing expected rows: %+v", rows)
	}
	if spotRow.PaidOrders != 1 || spotRow.GrossProfit == nil || spotRow.GrossProfit.StringFixed(2) != "60.00" {
		t.Fatalf("unexpected spot mixed row: %+v", spotRow)
	}
	if preRow.PaidOrders != 0 || preRow.PrePaidOrders != 1 || preRow.GrossProfit != nil || preRow.ProfitDate != "" {
		t.Fatalf("unexpected presale mixed row: %+v", preRow)
	}
	if offDoneRow.ProfitDate != "2026-12-03" || offDoneRow.GrossProfit == nil || offDoneRow.GrossProfit.StringFixed(2) != "70.00" {
		t.Fatalf("unexpected completed official draw row: %+v", offDoneRow)
	}
	if offOpenRow.ProfitDate != UnsettledProfitDateSentinel {
		t.Fatalf("expected sentinel profit_date %q for open official draw, got %q", UnsettledProfitDateSentinel, offOpenRow.ProfitDate)
	}

	// Now query [2026-12-01, 2026-12-07] through Engine:
	// - NetRevenue (paid_date in Dec) = 100 (spot) + 200 (presale) + 80 (open official draw) = 380.00 (Nov order excluded!)
	// - GrossProfit (profit_date in Dec) = 60 (spot) + 70 (Nov official draw completed Dec 3!) = 130.00 (presale & open official draw excluded!)
	// - CleanMode=true excludes presale (200) + open official draw (80) -> NetRevenue = 100.00!
	feeActual := decimal.RequireFromString("310.00") // 31-day Dec -> 10.00/day -> 70.00 for 7 days
	repo := &memRepo{
		dws: rows,
		settlements: []MonthlySettlementRow{
			{Month: "2026-12", Channel: ChannelXHS, SellerID: "s1", BillStatus: "parsed", ServiceFeeActual: &feeActual},
		},
	}
	eng := NewEngine(repo, DefaultEngineConfig())
	sumOut, err := eng.Summary(context.Background(), Filter{StartDate: "2026-12-01", EndDate: "2026-12-07"})
	if err != nil {
		t.Fatalf("Summary failed: %v", err)
	}
	if c := findCard(t, sumOut, MetricNetRevenue); c.Value.StringFixed(2) != "380.00" {
		t.Fatalf("expected Dec netRevenue=380.00, got %v", c.Value)
	}
	if c := findCard(t, sumOut, MetricGrossProfit); !c.HasSample || c.Value.StringFixed(2) != "130.00" {
		t.Fatalf("expected Dec grossProfit=130.00 (dual profit_date), got %+v", c)
	}
	if c := findCard(t, sumOut, MetricServiceFee); c.Estimated || c.Value.StringFixed(2) != "70.00" {
		t.Fatalf("expected actual settled Dec serviceFee=70.00 with estimated=false, got %+v", c)
	}
	if c := findCard(t, sumOut, MetricDrawRepurchaseRate); c.Definition.Name != "抽赏复购订单占比" {
		t.Fatalf("expected renamed drawRepurchaseRate title, got %q", c.Definition.Name)
	}
	if sumOut.GrossProfitCoverage == nil || sumOut.GrossProfitCoverage.EligibleNetRevenue.StringFixed(2) != "100.00" || sumOut.GrossProfitCoverage.PendingNetRevenue.StringFixed(2) != "280.00" {
		t.Fatalf("unexpected GrossProfitCoverage: %+v", sumOut.GrossProfitCoverage)
	}

	// CleanMode=true
	cleanSum, err := eng.Summary(context.Background(), Filter{StartDate: "2026-12-01", EndDate: "2026-12-07", CleanMode: true})
	if err != nil {
		t.Fatalf("Summary clean_mode failed: %v", err)
	}
	if c := findCard(t, cleanSum, MetricNetRevenue); c.Value.StringFixed(2) != "100.00" {
		t.Fatalf("expected clean_mode netRevenue=100.00, got %v", c.Value)
	}

	// PresaleOverview
	ps, err := eng.PresaleOverview(context.Background(), Filter{StartDate: "2026-12-01", EndDate: "2026-12-07"})
	if err != nil {
		t.Fatalf("PresaleOverview failed: %v", err)
	}
	if !ps.HasData || len(ps.Cards) != 8 || ps.Cards[0].Value.StringFixed(2) != "200.00" || ps.Cards[1].Value.StringFixed(0) != "1" {
		t.Fatalf("unexpected PresaleOverview: %+v", ps)
	}

	// DrawOverview
	dr, err := eng.DrawOverview(context.Background(), Filter{StartDate: "2026-12-01", EndDate: "2026-12-07"})
	if err != nil {
		t.Fatalf("DrawOverview failed: %v", err)
	}
	if !dr.HasData || dr.OfficialNetRevenue.StringFixed(2) != "80.00" || dr.OfficialWaitingNetRev.StringFixed(2) != "80.00" || dr.OfficialRecognizedGP == nil || dr.OfficialRecognizedGP.StringFixed(2) != "70.00" {
		t.Fatalf("unexpected DrawOverview: %+v", dr)
	}
}

func TestV96ReviewRegressions(t *testing.T) {
	// #1: DwsRebuilder.RebuildDates on completion date discovers and rebuilds prior-month biz_date + descendant refund biz_date.
	novPay := tShanghai(2026, 11, 28, 10, 0)
	novRef := tShanghai(2026, 11, 30, 12, 0)
	decComplete := tShanghai(2026, 12, 5, 18, 0)
	dwsRepo := &fakeDwsRepo{
		orders: []FactOrderSnapshot{
			{
				Channel: ChannelPrivateSite, ExtOrderID: "OFF-CROSS-1", Module: "小程序官方抽赏", Stage: StageAfter,
				OrderTime: novPay, PayTime: &novPay, GoodsAmount: d("200"), IsPaid: true, IsConfirmed: true,
				DrawKind: DrawKindOfficial, BatchCompletedAt: &decComplete,
				Items: []FactOrderItemSnapshot{{ExtItemID: "D1", ProductName: "官方赏", Quantity: 1, PaidAmount: d("200"), UnitCostSnapshot: DecPtr(d("100"))}},
			},
		},
		refunds: []FactRefundSnapshot{
			{
				Channel: ChannelPrivateSite, ExtRefundID: "RF-CROSS-1", ExtOrderID: "OFF-CROSS-1", Module: "小程序官方抽赏", Stage: StageAfter,
				IsRefunded: true, DrawKind: DrawKindOfficial, BatchCompletedAt: &decComplete,
				RefundFinishTime: &novRef, ExtUpdatedAt: novRef, RefundGoodsAmount: d("50"),
				Items: []FactRefundItemSnapshot{{ExtItemID: "D1", ProductName: "官方赏", RefundedQty: 0, RefundAmount: d("50")}},
			},
		},
	}
	rebuilder := NewDwsRebuilder(dwsRepo, DefaultEngineConfig())
	if _, err := rebuilder.RebuildDates(context.Background(), ChannelPrivateSite, []string{"2026-12-05"}); err != nil {
		t.Fatalf("RebuildDates failed: %v", err)
	}
	if len(dwsRepo.persistedRows["2026-11-28"]) == 0 || dwsRepo.persistedRows["2026-11-28"][0].ProfitDate != "2026-12-05" {
		t.Fatalf("expected prior-month biz_date 2026-11-28 rebuilt with profit_date 2026-12-05, got %+v", dwsRepo.persistedRows)
	}
	if len(dwsRepo.persistedRows["2026-11-30"]) == 0 || dwsRepo.persistedRows["2026-11-30"][0].ProfitDate != "2026-12-05" {
		t.Fatalf("expected descendant refund biz_date 2026-11-30 rebuilt with profit_date 2026-12-05, got %+v", dwsRepo.persistedRows)
	}

	// #10: Empty-item mixed-module paid order and refund both classify identically as non-presale mixed.
	mixRows := BuildDwsRows(
		[]FactOrderSnapshot{{Channel: ChannelXHS, ExtOrderID: "OM1", Module: "小红书预售/现货混合商城", Stage: StageBefore, OrderTime: novPay, PayTime: &novPay, GoodsAmount: d("100"), IsPaid: true}},
		[]FactRefundSnapshot{{Channel: ChannelXHS, ExtRefundID: "RM1", ExtOrderID: "OM1", Module: "小红书预售/现货混合商城", Stage: StageBefore, IsRefunded: true, RefundFinishTime: &novPay, ExtUpdatedAt: novPay, RefundGoodsAmount: d("40")}},
		nil, DefaultEngineConfig(), nil,
	)
	if len(mixRows) != 1 || mixRows[0].IsPresale || !mixRows[0].IsMixed || mixRows[0].Revenue.Sub(mixRows[0].RefundAmount).StringFixed(2) != "60.00" {
		t.Fatalf("expected empty-item mixed order & refund merged in same non-presale mixed bucket, got %+v", mixRows)
	}

	// #6, #7, #8, #9: Settlement completeness, sub-channel filter fallback, quiet-day Trend==Summary parity, Breakdown out-of-window profit_date filtering.
	fee1 := d("155.00") // 5.00/day in Dec
	gpNov := d("70.00")
	gpSpot := d("40.00")
	repo := &memRepo{
		dws: []DwsRow{
			{
				BizDate: "2026-12-01", ProfitDate: "2026-12-01", Channel: ChannelXHS, Stage: StageAfter,
				Module: "小红书现货商城", IP: "IP-A", Category: "手办", ProductKey: "S1", ProductName: "现货1",
				PaidOrders: 1, UnitsSold: 1, Revenue: d("100"), GrossProfit: &gpSpot,
			},
			// Quiet day 2026-12-02 has no rows; 2026-12-03 has rows.
			{
				BizDate: "2026-12-03", ProfitDate: "2026-12-03", Channel: ChannelXHS, Stage: StageAfter,
				Module: "小红书现货商城", IP: "IP-B", Category: "手办", ProductKey: "S2", ProductName: "现货2",
				PaidOrders: 1, UnitsSold: 1, Revenue: d("200"), GrossProfit: &gpSpot,
			},
			// Prior-month biz_date whose profit_date falls in Dec (must NOT emit zero dimension in Revenue breakdown).
			{
				BizDate: "2026-11-20", ProfitDate: "2026-12-02", Channel: ChannelPrivateSite, Stage: StageAfter,
				Module: "小程序官方抽赏", IP: "IP-OLD", Category: "一番赏", ProductKey: "D-OLD", ProductName: "跨月官方赏",
				DrawKind: DrawKindOfficial, PaidOrders: 1, UnitsSold: 1, Revenue: d("150"), GrossProfit: &gpNov,
			},
		},
		settlements: []MonthlySettlementRow{
			{Month: "2026-12", Channel: ChannelXHS, SellerID: "S1", BillStatus: "parsed", ServiceFeeActual: &fee1},
		},
	}
	eng := NewEngine(repo, DefaultEngineConfig())

	// #7: Trend sum across 3 days (including quiet Dec 2) must equal Summary actual fee (15.00).
	sumAll, err := eng.Summary(context.Background(), Filter{StartDate: "2026-12-01", EndDate: "2026-12-03", Channels: []string{ChannelXHS}})
	if err != nil {
		t.Fatal(err)
	}
	feeCard := findCard(t, sumAll, MetricServiceFee)
	if feeCard.Estimated || feeCard.Value.StringFixed(2) != "15.00" {
		t.Fatalf("expected settled Summary serviceFee=15.00 (estimated=false), got %+v", feeCard)
	}
	trFee, err := eng.Trend(context.Background(), Filter{StartDate: "2026-12-01", EndDate: "2026-12-03", Channels: []string{ChannelXHS}}, MetricServiceFee)
	if err != nil {
		t.Fatal(err)
	}
	trTotal := decimal.Zero
	for _, pt := range trFee.Current {
		if pt.Value != nil {
			trTotal = trTotal.Add(*pt.Value)
		}
	}
	if trFee.Estimated || trTotal.StringFixed(2) != "15.00" {
		t.Fatalf("expected Trend serviceFee sum=15.00 (estimated=false) across quiet day, got est=%v sum=%s pts=%+v", trFee.Estimated, trTotal, trFee.Current)
	}

	// #6: Sub-channel filter (IP=IP-A) must NOT apply full channel-month actual fee; falls back to 6% estimate (100 * 0.06 = 6.00).
	sumIP, err := eng.Summary(context.Background(), Filter{StartDate: "2026-12-01", EndDate: "2026-12-03", Channels: []string{ChannelXHS}, IPs: []string{"IP-A"}})
	if err != nil {
		t.Fatal(err)
	}
	feeIP := findCard(t, sumIP, MetricServiceFee)
	if !feeIP.Estimated || feeIP.Value.StringFixed(2) != "6.00" {
		t.Fatalf("expected sub-channel filtered serviceFee=6.00 (estimated=true), got %+v", feeIP)
	}

	// #8: Partial seller settlement (S1 parsed + S2 pending) must fall back to estimate (300 * 0.06 = 18.00, estimated=true).
	repo.settlements = append(repo.settlements, MonthlySettlementRow{Month: "2026-12", Channel: ChannelXHS, SellerID: "S2", BillStatus: "pending"})
	sumPartial, err := eng.Summary(context.Background(), Filter{StartDate: "2026-12-01", EndDate: "2026-12-03", Channels: []string{ChannelXHS}})
	if err != nil {
		t.Fatal(err)
	}
	feePartial := findCard(t, sumPartial, MetricServiceFee)
	if !feePartial.Estimated || feePartial.Value.StringFixed(2) != "18.00" {
		t.Fatalf("expected partial seller settlement fallback to 18.00 (estimated=true), got %+v", feePartial)
	}

	// #9: Breakdown(MetricRevenue, DimModule) must NOT emit zero-value row for 小程序官方抽赏 (biz_date=2026-11-20, profit_date=2026-12-02).
	bdRev, err := eng.Breakdown(context.Background(), Filter{StartDate: "2026-12-01", EndDate: "2026-12-03"}, BreakdownRequest{Metric: MetricRevenue, Dim: DimModule})
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range bdRev.Items {
		if it.Name == "小程序官方抽赏" {
			t.Fatalf("unexpected out-of-biz-window module %q emitted in Revenue breakdown: %+v", it.Name, bdRev.Items)
		}
	}
}

func TestStages2And3FreightTradeFulfillAndInventory(t *testing.T) {
	loc := ShanghaiLocation()
	payDec1 := time.Date(2026, 12, 1, 10, 0, 0, 0, loc)
	refDec1 := time.Date(2026, 12, 1, 14, 0, 0, 0, loc)

	// 1. DwsBuilder cent-conserving FreightIncome & FreightRefund allocation across multi-SKU order.
	orders := []FactOrderSnapshot{
		{
			Channel: ChannelXHS, ExtOrderID: "O-FRT-1", Module: "小红书现货", Stage: StageAfter,
			OrderTime: payDec1, PayTime: &payDec1,
			GoodsAmount: d("100.00"), ShippingFee: d("10.00"), IsPaid: true, IsConfirmed: true,
			Items: []FactOrderItemSnapshot{
				{ExtItemID: "I-1", ExtSkuCode: "S-1", ProductName: "现货A", IP: "IP1", Category: "手办", Quantity: 1, PaidAmount: d("33.33")},
				{ExtItemID: "I-2", ExtSkuCode: "S-2", ProductName: "现货B", IP: "IP1", Category: "手办", Quantity: 2, PaidAmount: d("66.67")},
			},
		},
	}
	refunds := []FactRefundSnapshot{
		{
			Channel: ChannelXHS, ExtRefundID: "R-FRT-1", ExtOrderID: "O-FRT-1", Module: "小红书现货", Stage: StageAfter,
			IsRefunded: true, RefundFinishTime: &refDec1, ExtUpdatedAt: refDec1,
			RefundGoodsAmount: d("20.00"), RefundFreightAmount: d("5.00"),
			Items: []FactRefundItemSnapshot{
				{ExtItemID: "I-1", ExtSkuCode: "S-1", ProductName: "现货A", IP: "IP1", Category: "手办", RefundedQty: 1, RefundAmount: d("20.00")},
			},
		},
	}
	dwsRows := BuildDwsRows(orders, refunds, nil, DefaultEngineConfig(), nil)
	var sumFrtIn, sumFrtRef decimal.Decimal
	for _, r := range dwsRows {
		sumFrtIn = sumFrtIn.Add(r.FreightIncome)
		sumFrtRef = sumFrtRef.Add(r.FreightRefund)
	}
	if sumFrtIn.StringFixed(2) != "10.00" || sumFrtRef.StringFixed(2) != "5.00" {
		t.Fatalf("expected cent-conserved freightIncome=10.00 refund=5.00, got in=%s ref=%s", sumFrtIn, sumFrtRef)
	}

	// 2. Engine Summary / Trend / Breakdown / Products across all 25 metrics (freight, trade, fulfill, inventory).
	costA := d("25.00")
	costB := d("40.00")
	repo := &memRepo{
		dws: dwsRows,
		eventCounts: func(q CountQuery) map[string]EventOrderStats {
			if q.StartDate == "2026-12-01" && q.EndDate == "2026-12-02" {
				switch q.GroupBy {
				case "":
					return map[string]EventOrderStats{"": {
						TotalOrders: 5, PaidOrders: 4, ShippedOrders: 3, ShippingPackages: 4, ConfirmedOrders: 2,
						BuyerPaidOrders: 4, BuyerRepurchaseOrders: 1, XhsRefundOrders: 1,
					}}
				case "date":
					return map[string]EventOrderStats{
						"2026-12-01": {TotalOrders: 3, PaidOrders: 2, ShippedOrders: 2, ShippingPackages: 3, ConfirmedOrders: 1, BuyerPaidOrders: 2, BuyerRepurchaseOrders: 1, XhsRefundOrders: 1},
						"2026-12-02": {TotalOrders: 2, PaidOrders: 2, ShippedOrders: 1, ShippingPackages: 1, ConfirmedOrders: 1, BuyerPaidOrders: 2, BuyerRepurchaseOrders: 0},
					}
				case DimChannel:
					return map[string]EventOrderStats{
						ChannelXHS: {TotalOrders: 5, PaidOrders: 4, ShippedOrders: 3, ShippingPackages: 4, ConfirmedOrders: 2, BuyerPaidOrders: 4, BuyerRepurchaseOrders: 1, XhsRefundOrders: 1},
					}
				}
			}
			return map[string]EventOrderStats{}
		},
		inventories: []InventorySnapshotRow{
			{SnapshotDate: "2026-12-01", Channel: ChannelXHS, SellerID: "S1", ExtItemID: "I-1", ExtSkuCode: "S-1", ProductName: "现货A", IP: "IP1", Category: "手办", StockQty: 10, UnitCost: &costA},
			{SnapshotDate: "2026-12-01", Channel: ChannelXHS, SellerID: "S1", ExtItemID: "I-2", ExtSkuCode: "S-2", ProductName: "现货B", IP: "IP1", Category: "手办", StockQty: 5, UnitCost: &costB},
			// Note: 2026-12-02 intentionally has NO inventory snapshot -> Trend must mark 2026-12-02 HasSample=false.
		},
	}

	// 2a. With configured freight rate (forward=6.00/pkg, return=8.00/xhs_refund -> 4*6 + 1*8 = 32.00).
	cfg := DefaultEngineConfig()
	cfg.FreightCostRates = map[string]FreightCostRate{
		ChannelXHS: {ForwardPerPackage: d("6.00"), ReversePerRefund: d("8.00")},
	}
	eng := NewEngine(repo, cfg)
	f := Filter{StartDate: "2026-12-01", EndDate: "2026-12-02"}

	sumOut, err := eng.Summary(context.Background(), f)
	if err != nil {
		t.Fatalf("Summary failed: %v", err)
	}
	if len(sumOut.Metrics) != len(AllMetricKeys) {
		t.Fatalf("expected %d metrics, got %d", len(AllMetricKeys), len(sumOut.Metrics))
	}
	checkVal := func(key MetricKey, want string, wantEst bool) {
		t.Helper()
		c := findCard(t, sumOut, key)
		if !c.HasSample || c.Value == nil || c.Value.StringFixed(2) != want || c.Estimated != wantEst {
			t.Fatalf("metric %s: got hasSample=%v val=%v est=%v reason=%q, want val=%s est=%v",
				key, c.HasSample, c.Value, c.Estimated, c.Reason, want, wantEst)
		}
	}
	checkVal(MetricFreightIncome, "10.00", false)
	checkVal(MetricFreightRefund, "5.00", false)
	checkVal(MetricFreightCost, "32.00", true)
	// totalNetRevenue = (100 - 20) + (10 - 5) = 85.00
	checkVal(MetricTotalNetRevenue, "85.00", false)
	checkVal(MetricTotalOrders, "5.00", false)
	checkVal(MetricPaidOrders, "4.00", false)
	checkVal(MetricUnitsSold, "3.00", false)      // gross units sold (1 + 2)
	checkVal(MetricAttachRate, "0.50", false)     // (3 sold - 1 refunded) / 4 paid orders
	checkVal(MetricAvgOrderValue, "25.00", false) // 100 revenue / 4 paid orders
	checkVal(MetricRepurchaseRate, "0.25", false) // 1 / 4 = 25% (stored as 0..1 ratio)
	checkVal(MetricShippedOrders, "3.00", false)
	checkVal(MetricShippingPackages, "4.00", false)
	checkVal(MetricConfirmedOrders, "2.00", false)
	checkVal(MetricInventory, "15.00", false)        // 10 + 5
	checkVal(MetricInventoryAmount, "450.00", false) // 10*25 + 5*40

	// 2b. Actual monthly freight settlement replaces estimated rate.
	frtActual := d("310.00") // 10.00/day in Dec -> 20.00 for 2 days
	repo.settlements = []MonthlySettlementRow{
		{Month: "2026-12", Channel: ChannelXHS, SellerID: "S1", BillStatus: "parsed", FreightCostActual: &frtActual},
	}
	sumActual, err := eng.Summary(context.Background(), f)
	if err != nil {
		t.Fatalf("Summary with actual freight failed: %v", err)
	}
	fcAct := findCard(t, sumActual, MetricFreightCost)
	if !fcAct.HasSample || fcAct.Estimated || fcAct.Value.StringFixed(2) != "20.00" {
		t.Fatalf("expected actual freightCost=20.00 estimated=false, got %+v", fcAct)
	}
	repo.settlements = nil

	// 2c. Groups filter returns only requested groups.
	sumSub, err := eng.Summary(context.Background(), Filter{StartDate: "2026-12-01", EndDate: "2026-12-02", Groups: []string{GroupFreight, GroupFulfill}})
	if err != nil {
		t.Fatalf("Summary with groups failed: %v", err)
	}
	if len(sumSub.Metrics) != 9 { // 4 freight + 5 fulfill
		t.Fatalf("expected 9 metrics for freight+fulfill, got %d", len(sumSub.Metrics))
	}

	// 2d. Missing buyer identity & missing freight rate & missing inventory unit cost produce expected EmptyReasons.
	repoNoExtras := &memRepo{
		dws: dwsRows,
		eventCounts: func(q CountQuery) map[string]EventOrderStats {
			return map[string]EventOrderStats{"": {TotalOrders: 2, PaidOrders: 1, ShippedOrders: 1, ShippingPackages: 1, ConfirmedOrders: 1}}
		},
		inventories: []InventorySnapshotRow{
			{SnapshotDate: "2026-12-01", Channel: ChannelXHS, SellerID: "S1", ExtItemID: "I-1", ExtSkuCode: "S-1", ProductName: "现货A", IP: "IP1", Category: "手办", StockQty: 10, UnitCost: nil},
		},
	}
	engPlain := NewEngine(repoNoExtras, DefaultEngineConfig())
	sumPlain, err := engPlain.Summary(context.Background(), f)
	if err != nil {
		t.Fatalf("Summary plain failed: %v", err)
	}
	if c := findCard(t, sumPlain, MetricFreightCost); c.HasSample || c.Reason != "no_freight_rate" {
		t.Fatalf("expected no_freight_rate, got %+v", c)
	}
	if c := findCard(t, sumPlain, MetricRepurchaseRate); c.HasSample || c.Reason != "no_buyer_identity" {
		t.Fatalf("expected no_buyer_identity, got %+v", c)
	}
	if c := findCard(t, sumPlain, MetricInventoryAmount); c.HasSample || !c.PendingDefinition || c.Reason != "missing_unit_cost" {
		t.Fatalf("expected missing_unit_cost pending_definition, got %+v", c)
	}

	// 2e. Inventory Trend uses strict snapshot dates (Dec 1 has sample 15, Dec 2 has_sample=false).
	trInv, err := eng.Trend(context.Background(), f, MetricInventory)
	if err != nil {
		t.Fatalf("Trend inventory failed: %v", err)
	}
	if len(trInv.Current) != 2 || !trInv.Current[0].HasSample || trInv.Current[0].Value.StringFixed(0) != "15" || trInv.Current[1].HasSample {
		t.Fatalf("expected strict snapshot trend [15, missing], got %+v", trInv.Current)
	}

	// 2f. Inventory Breakdown & Products work by latest snapshot.
	bdInv, err := eng.Breakdown(context.Background(), f, BreakdownRequest{Metric: MetricInventoryAmount, Dim: DimIP})
	if err != nil {
		t.Fatalf("Breakdown inventoryAmount failed: %v", err)
	}
	if len(bdInv.Items) != 1 || bdInv.Items[0].Name != "IP1" || bdInv.Items[0].Value == nil || bdInv.Items[0].Value.StringFixed(2) != "450.00" {
		t.Fatalf("unexpected inventory breakdown: %+v", bdInv)
	}
	prodInv, err := eng.Products(context.Background(), f, ProductsRequest{Metric: MetricInventory, Page: 1, PageSize: 10})
	if err != nil {
		t.Fatalf("Products inventory failed: %v", err)
	}
	if prodInv.Total != 2 || prodInv.Items[0].Value.StringFixed(0) != "10" {
		t.Fatalf("unexpected inventory products: %+v", prodInv)
	}

	// 2g. Event metric Trend & Breakdown (shippedOrders / shippingPackages).
	trShip, err := eng.Trend(context.Background(), f, MetricShippingPackages)
	if err != nil {
		t.Fatalf("Trend shippingPackages failed: %v", err)
	}
	if len(trShip.Current) != 2 || trShip.Current[0].Value.StringFixed(0) != "3" || trShip.Current[1].Value.StringFixed(0) != "1" {
		t.Fatalf("unexpected shippingPackages trend: %+v", trShip.Current)
	}
	bdShip, err := eng.Breakdown(context.Background(), f, BreakdownRequest{Metric: MetricShippedOrders, Dim: DimChannel})
	if err != nil {
		t.Fatalf("Breakdown shippedOrders failed: %v", err)
	}
	if len(bdShip.Items) != 1 || bdShip.Items[0].Value == nil || bdShip.Items[0].Value.StringFixed(0) != "3" {
		t.Fatalf("unexpected shippedOrders breakdown: %+v", bdShip)
	}
}
