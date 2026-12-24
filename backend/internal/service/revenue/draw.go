package revenue

import (
	"context"
	"fmt"
	"sort"

	"github.com/shopspring/decimal"
)

const drawOverviewNote = "官方赏由上级供应商整套供货，利润按「整套完售日 profit_date」归期：只有完售日落在查询区间内才计入本期毛利，截至查询期末仍未整套抽完的累计支付净额单列为「待核算净营业额」；自制赏利润按支付日实时计入。两类抽赏营收均按支付日实时计入净营业额与目标达成率。"

// DrawOverview computes the V9.6 Draw Operations sub-view (Official vs Self-Made KPIs, breakdown table, and trend).
// CleanMode is intentionally ignored on this dedicated sub-view so unsettled official-draw waiting amounts remain visible.
func (e *Engine) DrawOverview(ctx context.Context, f Filter) (*DrawOverviewOut, error) {
	f.CleanMode = false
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
	waitRows, err := e.repo.ListOfficialDrawWaitingRows(ctx, dwsQueryForCurrent(rf))
	if err != nil {
		return nil, fmt.Errorf("list official draw waiting rows: %w", err)
	}

	onlyDraw := func(rows []DwsRow) []DwsRow {
		out := make([]DwsRow, 0)
		for _, r := range rows {
			if IsDrawModule(r.Module) || r.DrawKind != "" {
				out = append(out, r)
			}
		}
		return out
	}

	cDraw := onlyDraw(curRows)
	pDraw := onlyDraw(cmpRows)
	wDraw := onlyDraw(waitRows)

	drawKindOf := func(r DwsRow) string {
		if r.DrawKind == DrawKindOfficial {
			return DrawKindOfficial
		}
		return DrawKindSelfMade
	}

	type drawAgg struct {
		totalNet    decimal.Decimal
		officialNet decimal.Decimal
		selfMadeNet decimal.Decimal
		totalGP     decimal.Decimal
		offGP       decimal.Decimal
		selfGP      decimal.Decimal
		hasRev      bool
		hasOffRev   bool
		hasSelfRev  bool
		hasTotalGP  bool
		totalGPOK   bool
		hasOffGP    bool
		offGPOK     bool
		hasSelfGP   bool
		selfGPOK    bool
	}
	evalDraw := func(rows []DwsRow, start, end string) drawAgg {
		a := drawAgg{totalGPOK: true, offGPOK: true, selfGPOK: true}
		for _, r := range rows {
			kind := drawKindOf(r)
			inBiz := r.BizDate >= start && r.BizDate <= end
			pDate := effectiveProfitDate(r)
			inProfit := !r.IsPresale && pDate != "" && pDate >= start && pDate <= end

			if inBiz {
				net := r.Revenue.Sub(r.RefundAmount)
				a.totalNet = a.totalNet.Add(net)
				a.hasRev = true
				if kind == DrawKindOfficial {
					a.officialNet = a.officialNet.Add(net)
					a.hasOffRev = true
				} else {
					a.selfMadeNet = a.selfMadeNet.Add(net)
					a.hasSelfRev = true
				}
			}
			active := !r.Revenue.IsZero() || !r.RefundAmount.IsZero() || r.UnitsSold > 0 || r.RefundUnits > 0
			if active && inProfit {
				a.hasTotalGP = true
				if r.GrossProfit == nil {
					a.totalGPOK = false
				} else {
					a.totalGP = a.totalGP.Add(*r.GrossProfit)
				}
				if kind == DrawKindOfficial {
					a.hasOffGP = true
					if r.GrossProfit == nil {
						a.offGPOK = false
					} else {
						a.offGP = a.offGP.Add(*r.GrossProfit)
					}
				} else {
					a.hasSelfGP = true
					if r.GrossProfit == nil {
						a.selfGPOK = false
					} else {
						a.selfGP = a.selfGP.Add(*r.GrossProfit)
					}
				}
			}
		}
		a.totalNet = a.totalNet.Round(2)
		a.officialNet = a.officialNet.Round(2)
		a.selfMadeNet = a.selfMadeNet.Round(2)
		a.totalGP = a.totalGP.Round(2)
		a.offGP = a.offGP.Round(2)
		a.selfGP = a.selfGP.Round(2)
		if !a.hasTotalGP {
			a.totalGPOK = false
		}
		if !a.hasOffGP {
			a.offGPOK = false
		}
		if !a.hasSelfGP {
			a.selfGPOK = false
		}
		return a
	}

	ca := evalDraw(cDraw, rf.StartDate, rf.EndDate)
	pa := evalDraw(pDraw, rf.CompareStart, rf.CompareEnd)

	waitNet := decimal.Zero
	for _, r := range wDraw {
		waitNet = waitNet.Add(r.Revenue.Sub(r.RefundAmount))
	}
	waitNet = waitNet.Round(2)

	var curGP, cmpGP, offGPPtr, selfGPPtr *decimal.Decimal
	if ca.totalGPOK {
		curGP = DecPtr(ca.totalGP)
	}
	if pa.totalGPOK {
		cmpGP = DecPtr(pa.totalGP)
	}
	if ca.offGPOK {
		offGPPtr = DecPtr(ca.offGP)
	}
	if ca.selfGPOK {
		selfGPPtr = DecPtr(ca.selfGP)
	}

	cards := []MiniCardOut{
		buildMiniCard("drawNetRevenue", "抽赏净营业额", "money", DecPtr(ca.totalNet), DecPtr(pa.totalNet), ca.hasRev, false, "官方赏 + 自制赏 · 按支付日 · 已扣退款", "抽赏模块营业额 − 退款金额（按支付日实时计）"),
		buildMiniCard("drawGrossProfit", "抽赏毛利", "money", curGP, cmpGP, ca.totalGPOK, !ca.totalGPOK, "自制实时 + 官方整套完售后按完售日归期", "自制赏实时毛利 + 完售日在区间的官方赏毛利"),
		buildMiniCard("officialDrawNetRevenue", "官方赏净营业额", "money", DecPtr(ca.officialNet), DecPtr(pa.officialNet), ca.hasOffRev, false, "按支付日入账；利润等整套抽完才计", "官方赏营业额 − 退款金额"),
		buildMiniCard("selfMadeDrawNetRevenue", "自制赏净营业额", "money", DecPtr(ca.selfMadeNet), DecPtr(pa.selfMadeNet), ca.hasSelfRev, false, "按支付日入账；利润实时计算", "自制赏营业额 − 退款金额"),
	}

	// Build (module, draw_kind) table
	modSet := make(map[string]struct{})
	for _, r := range cDraw {
		modSet[r.Module] = struct{}{}
	}
	for _, r := range wDraw {
		modSet[r.Module] = struct{}{}
	}
	mods := make([]string, 0, len(modSet))
	for m := range modSet {
		mods = append(mods, m)
	}
	sort.Strings(mods)

	table := make([]DrawKindRow, 0, len(mods)*2)
	for _, mod := range mods {
		for _, kind := range []string{DrawKindOfficial, DrawKindSelfMade} {
			net := decimal.Zero
			gp := decimal.Zero
			hasGP := false
			gpOK := true
			hasAny := false
			for _, r := range cDraw {
				if r.Module != mod || drawKindOf(r) != kind {
					continue
				}
				if r.BizDate >= rf.StartDate && r.BizDate <= rf.EndDate {
					net = net.Add(r.Revenue.Sub(r.RefundAmount))
					hasAny = true
				}
				pDate := effectiveProfitDate(r)
				if !r.IsPresale && pDate != "" && pDate >= rf.StartDate && pDate <= rf.EndDate {
					hasAny = true
					hasGP = true
					if r.GrossProfit == nil {
						gpOK = false
					} else {
						gp = gp.Add(*r.GrossProfit)
					}
				}
			}
			wAmt := decimal.Zero
			hasWait := false
			if kind == DrawKindOfficial {
				for _, r := range wDraw {
					if r.Module != mod {
						continue
					}
					wAmt = wAmt.Add(r.Revenue.Sub(r.RefundAmount))
					hasWait = true
					hasAny = true
				}
			}
			if !hasAny {
				continue
			}
			var gpOut *decimal.Decimal
			if hasGP && gpOK {
				gpOut = DecPtr(gp.Round(2))
			}
			label := "自制赏"
			statusLabel := "实时计"
			settled := true
			if kind == DrawKindOfficial {
				label = "官方赏"
				if hasWait {
					statusLabel = "等整套抽完"
					settled = false
				} else {
					statusLabel = "整套已抽完"
					settled = true
				}
			}
			table = append(table, DrawKindRow{
				Module:           mod,
				DrawKind:         kind,
				DrawKindLabel:    label,
				NetRevenue:       net.Round(2),
				RecognizedProfit: gpOut,
				WaitingNetRev:    wAmt.Round(2),
				StatusLabel:      statusLabel,
				Settled:          settled,
			})
		}
	}

	// Daily net revenue trend (paid date)
	alignLen := len(rf.CompareDates)
	if len(rf.CurrentDates) < alignLen {
		alignLen = len(rf.CurrentDates)
	}
	curByDate := make(map[string]decimal.Decimal, len(rf.CurrentDates))
	for _, r := range cDraw {
		if r.BizDate >= rf.StartDate && r.BizDate <= rf.EndDate {
			curByDate[r.BizDate] = curByDate[r.BizDate].Add(r.Revenue.Sub(r.RefundAmount))
		}
	}
	cmpByDate := make(map[string]decimal.Decimal, alignLen)
	for _, r := range pDraw {
		if r.BizDate >= rf.CompareStart && r.BizDate <= rf.CompareEnd {
			cmpByDate[r.BizDate] = cmpByDate[r.BizDate].Add(r.Revenue.Sub(r.RefundAmount))
		}
	}
	trendCur := make([]TrendPoint, len(rf.CurrentDates))
	for i, d := range rf.CurrentDates {
		trendCur[i] = TrendPoint{DayIndex: i + 1, Date: d, Value: DecPtr(curByDate[d].Round(2)), HasSample: true}
	}
	trendCmp := make([]TrendPoint, alignLen)
	for i, d := range rf.CompareDates[:alignLen] {
		trendCmp[i] = TrendPoint{DayIndex: i + 1, Date: d, Value: DecPtr(cmpByDate[d].Round(2)), HasSample: true}
	}

	return &DrawOverviewOut{
		Period:                DateWindow{StartDate: rf.StartDate, EndDate: rf.EndDate, Days: len(rf.CurrentDates)},
		ComparePeriod:         DateWindow{StartDate: rf.CompareStart, EndDate: rf.CompareEnd, Days: len(rf.CompareDates)},
		HasData:               ca.hasRev || len(wDraw) > 0,
		Cards:                 cards,
		OfficialNetRevenue:    ca.officialNet,
		SelfMadeNetRevenue:    ca.selfMadeNet,
		OfficialRecognizedGP:  offGPPtr,
		OfficialWaitingNetRev: waitNet,
		SelfMadeRecognizedGP:  selfGPPtr,
		Table:                 table,
		TrendCurrent:          trendCur,
		TrendCompare:          trendCmp,
		Note:                  drawOverviewNote,
	}, nil
}
