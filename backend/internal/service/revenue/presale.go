package revenue

import (
	"context"
	"fmt"
	"sort"

	"github.com/shopspring/decimal"
)

const presaleProfitExplanation = "预售商品为先收钱、后采购，无进货价，且预售/现货混合单的预售行无法独立核算成本；因此本页与毛利卡均不对预售行计毛利，毛利率固定显示「—」而非 0%。预售净营业额照常计入净营业额、目标达成率与缺口归因。"

// PresaleOverview computes the V9.6 Presale Operations sub-view (8 KPIs + trend/module/channel/product/pure-vs-mixed charts).
// CleanMode is intentionally ignored on this dedicated sub-view so presale analytics remain inspectable even when CleanMode is toggled on the main Revenue tab.
func (e *Engine) PresaleOverview(ctx context.Context, f Filter) (*PresaleOverviewOut, error) {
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

	curOrdCnt, err := e.repo.CountPresaleOrders(ctx, countQueryForCurrent(rf, e.cfg.timeBasis(), ""))
	if err != nil {
		return nil, fmt.Errorf("count current presale orders: %w", err)
	}
	cmpOrdCnt, err := e.repo.CountPresaleOrders(ctx, countQueryForCompare(rf, e.cfg.timeBasis(), ""))
	if err != nil {
		return nil, fmt.Errorf("count compare presale orders: %w", err)
	}

	filterPresale := func(rows []DwsRow, start, end string) []DwsRow {
		out := make([]DwsRow, 0)
		for _, r := range rows {
			if r.BizDate < start || r.BizDate > end {
				continue
			}
			if r.IsPresale || IsPresaleModule(r.Module) {
				if r.IsMixed && !r.IsPresale {
					continue
				}
				out = append(out, r)
			}
		}
		return out
	}

	cPre := filterPresale(curRows, rf.StartDate, rf.EndDate)
	pPre := filterPresale(cmpRows, rf.CompareStart, rf.CompareEnd)

	type preTotals struct {
		netRev          decimal.Decimal
		mixedNetRev     decimal.Decimal
		pureNetRev      decimal.Decimal
		refundAmt       decimal.Decimal
		netUnits        int
		prePaidFallback int
		preConfFallback int
		hasMixed        bool
	}
	aggTotals := func(rows []DwsRow) preTotals {
		var t preTotals
		for _, r := range rows {
			net := r.Revenue.Sub(r.RefundAmount)
			t.netRev = t.netRev.Add(net)
			t.refundAmt = t.refundAmt.Add(r.RefundAmount)
			t.netUnits += r.UnitsSold - r.RefundUnits
			t.prePaidFallback += r.PrePaidOrders
			t.preConfFallback += r.PreConfirmedOrders
			if r.IsMixed || IsMixedModule(r.Module) {
				t.mixedNetRev = t.mixedNetRev.Add(net)
				t.hasMixed = true
			} else {
				t.pureNetRev = t.pureNetRev.Add(net)
			}
		}
		t.netRev = t.netRev.Round(2)
		t.mixedNetRev = t.mixedNetRev.Round(2)
		t.pureNetRev = t.pureNetRev.Round(2)
		t.refundAmt = t.refundAmt.Round(2)
		return t
	}

	ct := aggTotals(cPre)
	pt := aggTotals(pPre)

	curPaid := curOrdCnt.PaidOrders
	curConf := curOrdCnt.ConfirmedOrders
	if curPaid == 0 && ct.prePaidFallback > 0 {
		curPaid = ct.prePaidFallback
		curConf = ct.preConfFallback
	}
	cmpPaid := cmpOrdCnt.PaidOrders
	cmpConf := cmpOrdCnt.ConfirmedOrders
	if cmpPaid == 0 && pt.prePaidFallback > 0 {
		cmpPaid = pt.prePaidFallback
		cmpConf = pt.preConfFallback
	}

	curPendingConf := curPaid - curConf
	if curPendingConf < 0 {
		curPendingConf = 0
	}
	cmpPendingConf := cmpPaid - cmpConf
	if cmpPendingConf < 0 {
		cmpPendingConf = 0
	}

	hasData := len(cPre) > 0
	var curMixShare, cmpMixShare *decimal.Decimal
	if ct.netRev.IsPositive() {
		curMixShare = DecPtr(ct.mixedNetRev.Div(ct.netRev).Round(4))
	}
	if pt.netRev.IsPositive() {
		cmpMixShare = DecPtr(pt.mixedNetRev.Div(pt.netRev).Round(4))
	}

	cards := []MiniCardOut{
		buildMiniCard("presaleNetRevenue", "预售净营业额", "money", DecPtr(ct.netRev), DecPtr(pt.netRev), hasData, false, "含混合单预售行 · 已扣退款", "预售商品行营业额 − 退款金额"),
		buildMiniCard("presaleOrders", "预售订单数", "int", DecPtr(decimal.NewFromInt(int64(curPaid))), DecPtr(decimal.NewFromInt(int64(cmpPaid))), hasData, false, "按支付日归期 · 混合单整单计 1 笔", "含预售商品的已支付去重订单笔数"),
		buildMiniCard("presaleNetUnits", "预售净件数", "int", DecPtr(decimal.NewFromInt(int64(ct.netUnits))), DecPtr(decimal.NewFromInt(int64(pt.netUnits))), hasData, false, "已扣退货件数", "预售售出件数 − 预售退货件数"),
		buildMiniCard("presaleRefundAmount", "预售退款额", "money", DecPtr(ct.refundAmt), DecPtr(pt.refundAmt), hasData, false, "按退款完成日归期", "预售商品行实际退款金额合计"),
		buildMiniCard("mixedPresaleNetRevenue", "混合订单中预售净营业额", "money", DecPtr(ct.mixedNetRev), DecPtr(pt.mixedNetRev), ct.hasMixed, false, "仅混合单中的预售商品部分", "混合订单预售行营业额 − 退款金额"),
		buildMiniCard("mixedPresaleShare", "混合单占比", "percent", curMixShare, cmpMixShare, curMixShare != nil, false, "混合订单中预售净营业额 ÷ 预售净营业额", "混合单预售净营业额 ÷ 预售净营业额"),
		buildMiniCard("presalePendingConfirm", "待确认订单", "int", DecPtr(decimal.NewFromInt(int64(curPendingConf))), DecPtr(decimal.NewFromInt(int64(cmpPendingConf))), hasData, false, "本期含预售商品已付未确认订单", "预售支付订单数 − 预售已确认收货订单数"),
		{
			Key:               "presaleGrossMargin",
			Title:             "预售毛利率",
			Format:            "percent",
			HasSample:         false,
			PendingDefinition: true,
			Note:              "无进货价 · 不可计算，不纳入毛利卡",
			Formula:           "预售先收钱后采购无进货价，固定显示「—」",
		},
	}

	// Daily net revenue trend
	alignLen := len(rf.CompareDates)
	if len(rf.CurrentDates) < alignLen {
		alignLen = len(rf.CurrentDates)
	}
	curByDate := make(map[string]decimal.Decimal, len(rf.CurrentDates))
	for _, r := range cPre {
		curByDate[r.BizDate] = curByDate[r.BizDate].Add(r.Revenue.Sub(r.RefundAmount))
	}
	cmpByDate := make(map[string]decimal.Decimal, alignLen)
	for _, r := range pPre {
		cmpByDate[r.BizDate] = cmpByDate[r.BizDate].Add(r.Revenue.Sub(r.RefundAmount))
	}
	trendCur := make([]TrendPoint, len(rf.CurrentDates))
	for i, d := range rf.CurrentDates {
		trendCur[i] = TrendPoint{DayIndex: i + 1, Date: d, Value: DecPtr(curByDate[d].Round(2)), HasSample: true}
	}
	trendCmp := make([]TrendPoint, alignLen)
	for i, d := range rf.CompareDates[:alignLen] {
		trendCmp[i] = TrendPoint{DayIndex: i + 1, Date: d, Value: DecPtr(cmpByDate[d].Round(2)), HasSample: true}
	}

	groupPresale := func(dim string, limit int) []PresaleItemStat {
		curM := make(map[string]decimal.Decimal)
		cmpM := make(map[string]decimal.Decimal)
		subM := make(map[string]string)
		for _, r := range cPre {
			k := presaleDimKey(r, dim)
			curM[k] = curM[k].Add(r.Revenue.Sub(r.RefundAmount))
			if dim == DimModule {
				if r.IsMixed || IsMixedModule(r.Module) {
					subM[k] = "混合单：预售行不计毛利，现货行照常计"
				} else {
					subM[k] = "纯预售：不计毛利"
				}
			}
		}
		for _, r := range pPre {
			k := presaleDimKey(r, dim)
			cmpM[k] = cmpM[k].Add(r.Revenue.Sub(r.RefundAmount))
		}
		list := make([]PresaleItemStat, 0, len(curM))
		for k, v := range curM {
			vr := v.Round(2)
			share := decimal.Zero
			if ct.netRev.IsPositive() {
				share = vr.Div(ct.netRev).Round(4)
			}
			list = append(list, PresaleItemStat{
				Name:      k,
				Sub:       subM[k],
				Value:     vr,
				PrevValue: cmpM[k].Round(2),
				Share:     share,
			})
		}
		sort.Slice(list, func(i, j int) bool {
			if !list[i].Value.Equal(list[j].Value) {
				return list[i].Value.GreaterThan(list[j].Value)
			}
			return list[i].Name < list[j].Name
		})
		if limit > 0 && len(list) > limit {
			list = list[:limit]
		}
		return list
	}

	pureShare := decimal.Zero
	mixShareVal := decimal.Zero
	if ct.netRev.IsPositive() {
		pureShare = ct.pureNetRev.Div(ct.netRev).Round(4)
		mixShareVal = ct.mixedNetRev.Div(ct.netRev).Round(4)
	}
	pureVsMixed := []PresaleItemStat{
		{Name: "纯预售", Value: ct.pureNetRev, PrevValue: pt.pureNetRev, Share: pureShare},
		{Name: "预售/现货混合单", Value: ct.mixedNetRev, PrevValue: pt.mixedNetRev, Share: mixShareVal},
	}

	return &PresaleOverviewOut{
		Period:        DateWindow{StartDate: rf.StartDate, EndDate: rf.EndDate, Days: len(rf.CurrentDates)},
		ComparePeriod: DateWindow{StartDate: rf.CompareStart, EndDate: rf.CompareEnd, Days: len(rf.CompareDates)},
		HasData:       hasData,
		Cards:         cards,
		TrendCurrent:  trendCur,
		TrendCompare:  trendCmp,
		ByModule:      groupPresale(DimModule, 0),
		ByChannel:     groupPresale(DimChannel, 0),
		TopProducts:   groupPresale("product", DefaultTopN),
		PureVsMixed:   pureVsMixed,
		ProfitNote:    presaleProfitExplanation,
	}, nil
}

func presaleDimKey(r DwsRow, dim string) string {
	switch dim {
	case DimChannel:
		return r.Channel
	case DimModule:
		return r.Module
	case "product":
		if r.ProductName != "" {
			return r.ProductName
		}
		return r.ProductKey
	default:
		return r.Module
	}
}

func buildMiniCard(key, title, format string, val, prev *decimal.Decimal, hasSample, pendingDef bool, note, formula string) MiniCardOut {
	c := MiniCardOut{
		Key:               key,
		Title:             title,
		Format:            format,
		Value:             val,
		PrevValue:         prev,
		HasSample:         hasSample,
		PendingDefinition: pendingDef,
		Note:              note,
		Formula:           formula,
	}
	if !hasSample {
		c.Value = nil
	}
	if hasSample && val != nil && prev != nil {
		diff := val.Sub(*prev)
		if format == "percent" {
			c.Delta = DecPtr(diff.Round(4))
			c.PPChange = PercentPointDiff(*val, *prev)
			c.ChangeRate = ChangeRate(*val, *prev)
		} else {
			c.Delta = DecPtr(diff.Round(2))
			c.ChangeRate = ChangeRate(*val, *prev)
		}
	}
	return c
}
