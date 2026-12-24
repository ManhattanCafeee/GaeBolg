package revenue

import (
	"context"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func d(s string) decimal.Decimal {
	return decimal.RequireFromString(s)
}

func tShanghai(year int, month time.Month, day, hour, min int) time.Time {
	return time.Date(year, month, day, hour, min, 0, 0, ShanghaiLocation())
}

func tPtr(t time.Time) *time.Time {
	return &t
}

func TestBuildDwsRows_CentConservationAndMultiSKU(t *testing.T) {
	payT := tShanghai(2026, 12, 1, 10, 0)

	orders := []FactOrderSnapshot{
		{
			// Order with order-level coupon: items sum to 105.00, actual GoodsAmount = 100.00 -> 33.33 + 33.33 + 33.34
			Channel:     ChannelXHS,
			ExtOrderID:  "O1",
			Module:      "小红书现货商城",
			Stage:       StageBefore,
			OrderTime:   payT.Add(-time.Minute),
			PayTime:     &payT,
			GoodsAmount: d("100.00"),
			IsPaid:      true,
			Items: []FactOrderItemSnapshot{
				{ExtItemID: "I1", ExtSkuCode: "S1", ProductName: "Item 1", IP: "IP-A", Category: "盲盒", Quantity: 1, PaidAmount: d("35.00")},
				{ExtItemID: "I2", ExtSkuCode: "S2", ProductName: "Item 2", IP: "IP-A", Category: "盲盒", Quantity: 1, PaidAmount: d("35.00")},
				{ExtItemID: "I3", ExtSkuCode: "S3", ProductName: "Item 3", IP: "IP-B", Category: "手办", Quantity: 1, PaidAmount: d("35.00")},
			},
		},
		{
			// Same order containing 2 SKU codes under same ExtItemID -> PaidOrders must be 1 for that ProductKey bucket
			Channel:     ChannelXHS,
			ExtOrderID:  "O2",
			Module:      "小红书现货商城",
			Stage:       StageAfter,
			OrderTime:   payT,
			PayTime:     &payT,
			GoodsAmount: d("80.00"),
			IsPaid:      true,
			Items: []FactOrderItemSnapshot{
				{ExtItemID: "I1", ExtSkuCode: "S1", ProductName: "Item 1", IP: "IP-A", Category: "盲盒", Quantity: 1, PaidAmount: d("50.00")},
				{ExtItemID: "I1", ExtSkuCode: "S1-B", ProductName: "Item 1", IP: "IP-A", Category: "盲盒", Quantity: 2, PaidAmount: d("30.00")},
			},
		},
		{
			// Empty-items order -> _unmapped_ fallback
			Channel:     ChannelXHS,
			ExtOrderID:  "O3",
			Module:      "小红书预售商城",
			Stage:       StageBefore,
			OrderTime:   payT,
			PayTime:     &payT,
			GoodsAmount: d("25.50"),
			IsPaid:      true,
		},
		{
			// Unpaid order -> ignored
			Channel:     ChannelXHS,
			ExtOrderID:  "O-UNPAID",
			Module:      "小红书现货商城",
			Stage:       StageBefore,
			OrderTime:   payT,
			GoodsAmount: d("999.00"),
			IsPaid:      false,
		},
	}

	rows := BuildDwsRows(orders, nil, nil, DefaultEngineConfig(), nil)

	// Verify exact cent conservation: total DWS revenue == 100.00 + 80.00 + 25.50 = 205.50
	totalRev := decimal.Zero
	foundO2 := false
	foundUnmapped := false
	for _, r := range rows {
		totalRev = totalRev.Add(r.Revenue)
		if r.Stage == StageAfter && r.ProductKey == "I1" {
			foundO2 = true
			if r.PaidOrders != 1 || r.UnitsSold != 3 || !r.Revenue.Equal(d("80.00")) {
				t.Fatalf("expected O2 bucket PaidOrders=1 UnitsSold=3 Rev=80.00, got %+v", r)
			}
			// 80.00 * 0.06 = 4.80
			if !r.ServiceFeeEst.Equal(d("4.80")) {
				t.Fatalf("expected ServiceFeeEst=4.80, got %s", r.ServiceFeeEst)
			}
		}
		if r.ProductKey == UnmappedProductKey {
			foundUnmapped = true
			if !r.Revenue.Equal(d("25.50")) || r.GrossProfit != nil {
				t.Fatalf("unexpected unmapped row: %+v", r)
			}
		}
	}
	if !totalRev.Equal(d("205.50")) {
		t.Fatalf("cent conservation violated: expected 205.50, got %s", totalRev)
	}
	if !foundO2 || !foundUnmapped {
		t.Fatalf("missing expected rows: foundO2=%v foundUnmapped=%v", foundO2, foundUnmapped)
	}
}

func TestBuildDwsRows_TimeBasisSwitch(t *testing.T) {
	orderT := tShanghai(2026, 11, 30, 23, 55)
	payT := tShanghai(2026, 12, 1, 0, 5)

	orders := []FactOrderSnapshot{
		{
			Channel:     ChannelXHS,
			ExtOrderID:  "O-MIDNIGHT",
			Module:      "小红书现货商城",
			Stage:       StageBefore,
			OrderTime:   orderT,
			PayTime:     &payT,
			GoodsAmount: d("59.00"),
			IsPaid:      true,
			Items:       []FactOrderItemSnapshot{{ExtItemID: "I1", ProductName: "Box", Quantity: 1, PaidAmount: d("59.00")}},
		},
	}

	cfgPaid := DefaultEngineConfig()
	cfgPaid.RevenueTimeBasis = TimeBasisPaidTime
	paidRows := BuildDwsRows(orders, nil, nil, cfgPaid, nil)
	if len(paidRows) != 1 || paidRows[0].BizDate != "2026-12-01" {
		t.Fatalf("paid_time basis should attribute to 2026-12-01, got %+v", paidRows)
	}

	cfgOrder := DefaultEngineConfig()
	cfgOrder.RevenueTimeBasis = TimeBasisOrderTime
	orderRows := BuildDwsRows(orders, nil, nil, cfgOrder, nil)
	if len(orderRows) != 1 || orderRows[0].BizDate != "2026-11-30" {
		t.Fatalf("order_time basis should attribute to 2026-11-30, got %+v", orderRows)
	}
}

func TestBuildDwsRows_RefundsGrossProfitAndPrivateSiteFee(t *testing.T) {
	day1 := tShanghai(2026, 12, 1, 12, 0)
	day2 := tShanghai(2026, 12, 2, 15, 0)

	orders := []FactOrderSnapshot{
		{
			Channel:     ChannelXHS,
			ExtOrderID:  "O1",
			Module:      "小红书现货商城",
			Stage:       StageBefore,
			OrderTime:   day1,
			PayTime:     &day1,
			GoodsAmount: d("100.00"),
			IsPaid:      true,
			Items:       []FactOrderItemSnapshot{{ExtItemID: "I1", ExtSkuCode: "S1", ProductName: "P1", IP: "IP1", Category: "Cat1", Quantity: 1, PaidAmount: d("100.00")}},
		},
		{
			// Private site order: service fee must be 0
			Channel:     ChannelPrivateSite,
			ExtOrderID:  "O-PRIV",
			Module:      "普通商城",
			Stage:       StageBefore,
			OrderTime:   day1,
			PayTime:     &day1,
			GoodsAmount: d("200.00"),
			IsPaid:      true,
			Items:       []FactOrderItemSnapshot{{ExtItemID: "I2", ProductName: "P2", IP: "IP1", Category: "Cat1", Quantity: 1, PaidAmount: d("200.00")}},
		},
	}

	refunds := []FactRefundSnapshot{
		{
			// Full refund of O1 on Day 2 -> Day 1 GP=+60, Day 2 GP=-60 -> total GP=0
			Channel:           ChannelXHS,
			ExtRefundID:       "R1",
			ExtOrderID:        "O1",
			Module:            "小红书现货商城",
			Stage:             StageBefore,
			IsRefunded:        true,
			RefundFinishTime:  &day2,
			ExtUpdatedAt:      day2,
			RefundGoodsAmount: d("100.00"),
			Items:             []FactRefundItemSnapshot{{ExtItemID: "I1", ExtSkuCode: "S1", ProductName: "P1", IP: "IP1", Category: "Cat1", RefundedQty: 1, RefundAmount: d("100.00")}},
		},
		{
			// Pending refund (IsRefunded=false) -> ignored
			Channel:           ChannelXHS,
			ExtRefundID:       "R-PENDING",
			ExtOrderID:        "O1",
			Module:            "小红书现货商城",
			Stage:             StageBefore,
			IsRefunded:        false,
			RefundFinishTime:  &day2,
			ExtUpdatedAt:      day2,
			RefundGoodsAmount: d("50.00"),
		},
	}

	costs := map[SkuCostKey]decimal.Decimal{
		{ExtItemID: "I1", ExtSkuCode: "S1"}: d("40.00"),
		// I2 intentionally has no unit cost -> GrossProfit must be nil
	}

	rows := BuildDwsRows(orders, refunds, costs, DefaultEngineConfig(), nil)

	var xhsTotalGP decimal.Decimal
	foundDay1, foundDay2, foundPriv := false, false, false
	for _, r := range rows {
		if r.Channel == ChannelXHS && r.BizDate == "2026-12-01" {
			foundDay1 = true
			if r.GrossProfit == nil || !r.GrossProfit.Equal(d("60.00")) {
				t.Fatalf("expected Day1 XHS GP=60.00, got %v", r.GrossProfit)
			}
			xhsTotalGP = xhsTotalGP.Add(*r.GrossProfit)
		}
		if r.Channel == ChannelXHS && r.BizDate == "2026-12-02" {
			foundDay2 = true
			if r.GrossProfit == nil || !r.GrossProfit.Equal(d("-60.00")) {
				t.Fatalf("expected Day2 XHS GP=-60.00, got %v", r.GrossProfit)
			}
			if r.RefundOrders != 1 || r.RefundUnits != 1 || !r.RefundAmount.Equal(d("100.00")) {
				t.Fatalf("unexpected Day2 refund bucket: %+v", r)
			}
			xhsTotalGP = xhsTotalGP.Add(*r.GrossProfit)
		}
		if r.Channel == ChannelPrivateSite {
			foundPriv = true
			if !r.ServiceFeeEst.IsZero() {
				t.Fatalf("expected private_site ServiceFeeEst=0, got %s", r.ServiceFeeEst)
			}
			if r.GrossProfit != nil {
				t.Fatalf("expected nil GrossProfit when unit cost is missing, got %v", r.GrossProfit)
			}
		}
	}
	if !foundDay1 || !foundDay2 || !foundPriv {
		t.Fatalf("missing expected rows: day1=%v day2=%v priv=%v", foundDay1, foundDay2, foundPriv)
	}
	if !xhsTotalGP.IsZero() {
		t.Fatalf("expected full-refund net gross profit == 0, got %s", xhsTotalGP)
	}
}

func TestBuildDwsRows_DrawRepurchaseOrders(t *testing.T) {
	day1 := tShanghai(2026, 12, 1, 10, 0)
	orders := []FactOrderSnapshot{
		{
			Channel: ChannelPrivateSite, ExtOrderID: "D1", Module: "一番赏", Stage: StageBefore,
			OrderTime: day1, PayTime: &day1, GoodsAmount: d("59.00"), IsPaid: true, IsRepurchase: false,
			Items: []FactOrderItemSnapshot{{ExtItemID: "I1", ProductName: "赏A", IP: "IP-1", Category: "一番赏", Quantity: 1, PaidAmount: d("59.00")}},
		},
		{
			Channel: ChannelPrivateSite, ExtOrderID: "D2", Module: "一番赏", Stage: StageBefore,
			OrderTime: day1, PayTime: &day1, GoodsAmount: d("59.00"), IsPaid: true, IsRepurchase: true,
			Items: []FactOrderItemSnapshot{{ExtItemID: "I1", ProductName: "赏A", IP: "IP-1", Category: "一番赏", Quantity: 1, PaidAmount: d("59.00")}},
		},
		{
			// Non-draw module with IsRepurchase=true must NOT count toward draw repurchase_orders
			Channel: ChannelPrivateSite, ExtOrderID: "M1", Module: "小程序商城", Stage: StageBefore,
			OrderTime: day1, PayTime: &day1, GoodsAmount: d("99.00"), IsPaid: true, IsRepurchase: true,
			Items: []FactOrderItemSnapshot{{ExtItemID: "I2", ProductName: "普通手办", IP: "IP-1", Category: "手办", Quantity: 1, PaidAmount: d("99.00")}},
		},
	}

	rows := BuildDwsRows(orders, nil, nil, DefaultEngineConfig(), nil)
	if len(rows) != 2 {
		t.Fatalf("expected 2 dws rows, got %d", len(rows))
	}
	for _, r := range rows {
		if r.Module == "一番赏" {
			if r.PaidOrders != 2 || r.RepurchaseOrders != 1 {
				t.Fatalf("expected 一番赏 paid=2 repurchase=1, got %+v", r)
			}
		} else if r.Module == "小程序商城" {
			if r.PaidOrders != 1 || r.RepurchaseOrders != 0 {
				t.Fatalf("expected non-draw module repurchase=0, got %+v", r)
			}
		}
	}
}

type fakeDwsRepo struct {
	orders        []FactOrderSnapshot
	refunds       []FactRefundSnapshot
	costs         map[SkuCostKey]decimal.Decimal
	replaceCalls  int
	persistedRows map[string][]DwsRow // bizDate -> rows
}

func (f *fakeDwsRepo) ResolveRelatedBizDates(_ context.Context, _ string, dates []string, timeBasis string) ([]string, error) {
	dateSet := make(map[string]struct{}, len(dates))
	for _, d := range dates {
		dateSet[d] = struct{}{}
	}
	loc := ShanghaiLocation()
	extra := make(map[string]struct{})
	touchedOrders := make(map[string]struct{})
	orderBizDate := func(o FactOrderSnapshot) string {
		if timeBasis == TimeBasisOrderTime {
			if o.OrderTime.IsZero() {
				return ""
			}
			return o.OrderTime.In(loc).Format(dateLayout)
		}
		if o.PayTime == nil || o.PayTime.IsZero() {
			return ""
		}
		return o.PayTime.In(loc).Format(dateLayout)
	}
	for _, o := range f.orders {
		bd := orderBizDate(o)
		if _, ok := dateSet[bd]; ok && o.ExtOrderID != "" {
			touchedOrders[o.ExtOrderID] = struct{}{}
		}
		if o.BatchCompletedAt != nil && !o.BatchCompletedAt.IsZero() {
			pd := o.BatchCompletedAt.In(loc).Format(dateLayout)
			if _, ok := dateSet[pd]; ok {
				if bd != "" {
					extra[bd] = struct{}{}
				}
				if o.ExtOrderID != "" {
					touchedOrders[o.ExtOrderID] = struct{}{}
				}
			}
		}
	}
	for _, r := range f.refunds {
		if _, ok := touchedOrders[r.ExtOrderID]; !ok {
			continue
		}
		if r.RefundFinishTime != nil && !r.RefundFinishTime.IsZero() {
			extra[r.RefundFinishTime.In(loc).Format(dateLayout)] = struct{}{}
		} else if !r.ExtUpdatedAt.IsZero() {
			extra[r.ExtUpdatedAt.In(loc).Format(dateLayout)] = struct{}{}
		}
	}
	for bd, rows := range f.persistedRows {
		for _, row := range rows {
			if _, ok := dateSet[row.ProfitDate]; ok {
				extra[bd] = struct{}{}
			}
		}
	}
	out := make([]string, 0, len(extra))
	for d := range extra {
		out = append(out, d)
	}
	return out, nil
}

func (f *fakeDwsRepo) LoadOrdersForDates(_ context.Context, _ string, _, _, _ string) ([]FactOrderSnapshot, error) {
	return f.orders, nil
}
func (f *fakeDwsRepo) LoadRefundsForDates(_ context.Context, _ string, _, _ string) ([]FactRefundSnapshot, error) {
	return f.refunds, nil
}
func (f *fakeDwsRepo) LoadSkuUnitCosts(_ context.Context, _ string) (map[SkuCostKey]decimal.Decimal, error) {
	return f.costs, nil
}
func (f *fakeDwsRepo) ReplaceDwsForDates(_ context.Context, _ string, dates []string, rows []DwsRow) error {
	f.replaceCalls++
	if f.persistedRows == nil {
		f.persistedRows = make(map[string][]DwsRow)
	}
	for _, dt := range dates {
		delete(f.persistedRows, dt)
	}
	for _, row := range rows {
		f.persistedRows[row.BizDate] = append(f.persistedRows[row.BizDate], row)
	}
	return nil
}

func TestDwsRebuilder_ChunkingAndIdempotency(t *testing.T) {
	dayA := tShanghai(2026, 10, 15, 10, 0)
	dayB := tShanghai(2026, 11, 20, 10, 0)
	repo := &fakeDwsRepo{
		orders: []FactOrderSnapshot{
			{Channel: ChannelXHS, ExtOrderID: "O1", Module: "小红书现货商城", Stage: StageBefore, OrderTime: dayA, PayTime: &dayA, GoodsAmount: d("50"), IsPaid: true, Items: []FactOrderItemSnapshot{{ExtItemID: "I1", ProductName: "P1", Quantity: 1, PaidAmount: d("50")}}},
			{Channel: ChannelXHS, ExtOrderID: "O2", Module: "小红书现货商城", Stage: StageBefore, OrderTime: dayB, PayTime: &dayB, GoodsAmount: d("70"), IsPaid: true, Items: []FactOrderItemSnapshot{{ExtItemID: "I2", ProductName: "P2", Quantity: 1, PaidAmount: d("70")}}},
		},
	}
	rebuilder := NewDwsRebuilder(repo, DefaultEngineConfig())

	// 45 days across Oct 10 .. Nov 23 -> 2 chunks (31 + 14)
	n1, err := rebuilder.RebuildRange(context.Background(), ChannelXHS, "2026-10-10", "2026-11-23")
	if err != nil {
		t.Fatalf("RebuildRange #1 failed: %v", err)
	}
	if n1 != 2 || repo.replaceCalls != 2 {
		t.Fatalf("expected 2 rows and 2 chunked replace calls, got rows=%d calls=%d", n1, repo.replaceCalls)
	}

	// Re-run identically -> idempotent row count and content
	n2, err := rebuilder.RebuildRange(context.Background(), ChannelXHS, "2026-10-10", "2026-11-23")
	if err != nil {
		t.Fatalf("RebuildRange #2 failed: %v", err)
	}
	if n2 != n1 || len(repo.persistedRows["2026-10-15"]) != 1 || len(repo.persistedRows["2026-11-20"]) != 1 {
		t.Fatalf("rebuild not idempotent: n2=%d persisted=%+v", n2, repo.persistedRows)
	}
}
