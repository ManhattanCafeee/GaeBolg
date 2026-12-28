package revenue

import (
	"context"
	"errors"
	"time"

	"github.com/shopspring/decimal"
)

// ErrInvalidInput marks caller input validation errors (mapped to HTTP 400).
var ErrInvalidInput = errors.New("invalid input")

// MetricKey identifies one of the 10 revenue & after-sales metrics (group: amount).
type MetricKey string

// MetricGroup identifies one of the 4 V9.6 dashboard metric groups.
const (
	GroupAmount  = "amount"
	GroupFreight = "freight"
	GroupTrade   = "trade"
	GroupFulfill = "fulfill"
)

const (
	// Group 1: amount (营收与售后 · 10 metrics)
	MetricNetRevenue         MetricKey = "netRevenue"
	MetricRevenue            MetricKey = "revenue"
	MetricTargetRate         MetricKey = "targetRate"
	MetricRefundAmount       MetricKey = "refundAmount"
	MetricNetRefundRate      MetricKey = "netRefundRate"
	MetricRefundOrders       MetricKey = "refundOrders"
	MetricServiceFee         MetricKey = "serviceFee"
	MetricGrossProfit        MetricKey = "grossProfit"
	MetricDrawRepurchaseRate MetricKey = "drawRepurchaseRate"
	MetricGapAttr            MetricKey = "gapAttr"

	// Group 2: freight (运费 · 4 metrics)
	MetricFreightIncome   MetricKey = "freightIncome"
	MetricFreightRefund   MetricKey = "freightRefund"
	MetricFreightCost     MetricKey = "freightCost"
	MetricTotalNetRevenue MetricKey = "totalNetRevenue"

	// Group 3: trade (交易与用户 · 6 metrics)
	MetricPaidOrders     MetricKey = "paidOrders"
	MetricTotalOrders    MetricKey = "totalOrders"
	MetricAttachRate     MetricKey = "attachRate"
	MetricAvgOrderValue  MetricKey = "avgOrderValue"
	MetricRepurchaseRate MetricKey = "repurchaseRate"
	MetricUnitsSold      MetricKey = "unitsSold"

	// Group 4: fulfill (履约与库存 · 5 metrics)
	MetricShippedOrders    MetricKey = "shippedOrders"
	MetricShippingPackages MetricKey = "shippingPackages"
	MetricConfirmedOrders  MetricKey = "confirmedOrders"
	MetricInventory        MetricKey = "inventory"
	MetricInventoryAmount  MetricKey = "inventoryAmount"
)

const (
	StageAll    = "all"
	StageBefore = "before"
	StageAfter  = "after"

	DimChannel  = "channel"
	DimIP       = "ip"
	DimCategory = "category"
	DimModule   = "module"

	ViewSummary = "summary"
	ViewTrend   = "trend"

	TimeBasisPaidTime  = "paid_time"
	TimeBasisOrderTime = "order_time"

	ChannelXHS         = "xhs"
	ChannelDouyin      = "douyin"
	ChannelPrivateSite = "private_site"

	DefaultDimUnknown    = "未分类"
	DefaultModuleUnknown = "小红书其他"
	UnmappedProductKey   = "_unmapped_"
	UnmappedProductName  = "未匹配商品"
	OtherBucketLabel     = "其他"

	DefaultMinSample = 10
	DefaultTopN      = 8
	MaxTopN          = 50
	DefaultPageSize  = 20
	MaxPageSize      = 200
	MaxRangeDays     = 366

	// V9.6 draw settlement kinds and unsettled official-draw profit date sentinel.
	DrawKindOfficial            = "official"
	DrawKindSelfMade            = "self_made"
	UnsettledProfitDateSentinel = "9999-12-31"
)

// Standard 7 refund reason labels matching db/dim_mapping.go and the prototype.
const (
	StdReasonDontWant     = "不想要了"
	StdReasonQualityIssue = "商品质量问题"
	StdReasonWrongMissing = "发错货 / 漏发"
	StdReasonLogisticsDmg = "物流破损"
	StdReasonSlowShipping = "发货太慢"
	StdReasonCSNegotiated = "客服协商退款"
	StdReasonOther        = "其他"
)

// AmountMetricKeys preserves the canonical display order of the 10 group=amount metrics.
var AmountMetricKeys = []MetricKey{
	MetricNetRevenue,
	MetricRevenue,
	MetricTargetRate,
	MetricRefundAmount,
	MetricNetRefundRate,
	MetricRefundOrders,
	MetricServiceFee,
	MetricGrossProfit,
	MetricDrawRepurchaseRate,
	MetricGapAttr,
}

// AllMetricKeys preserves the canonical display order of all 25 V9.6 metrics across 4 groups
// (keeping the original 10 amount metrics first for backward compatibility).
var AllMetricKeys = []MetricKey{
	// amount (10)
	MetricNetRevenue,
	MetricRevenue,
	MetricTargetRate,
	MetricRefundAmount,
	MetricNetRefundRate,
	MetricRefundOrders,
	MetricServiceFee,
	MetricGrossProfit,
	MetricDrawRepurchaseRate,
	MetricGapAttr,
	// freight (4)
	MetricFreightIncome,
	MetricFreightRefund,
	MetricFreightCost,
	MetricTotalNetRevenue,
	// trade (6)
	MetricPaidOrders,
	MetricTotalOrders,
	MetricAttachRate,
	MetricAvgOrderValue,
	MetricRepurchaseRate,
	MetricUnitsSold,
	// fulfill (5)
	MetricShippedOrders,
	MetricShippingPackages,
	MetricConfirmedOrders,
	MetricInventory,
	MetricInventoryAmount,
}

// MetricGroupInfo describes one of the 4 V9.6 metric groups.
type MetricGroupInfo struct {
	Key  string `json:"key"`
	Name string `json:"name"`
}

// AllMetricGroups lists the 4 ordered V9.6 metric groups.
var AllMetricGroups = []MetricGroupInfo{
	{Key: GroupAmount, Name: "营收与售后"},
	{Key: GroupFreight, Name: "运费"},
	{Key: GroupTrade, Name: "交易与用户"},
	{Key: GroupFulfill, Name: "履约与库存"},
}

// MetricKeysForGroups returns the ordered subset of AllMetricKeys matching groups (empty or "all" -> all 25).
func MetricKeysForGroups(groups []string) []MetricKey {
	if len(groups) == 0 {
		return AllMetricKeys
	}
	allow := make(map[string]bool, len(groups))
	for _, g := range groups {
		if g == "all" {
			return AllMetricKeys
		}
		allow[g] = true
	}
	out := make([]MetricKey, 0, len(AllMetricKeys))
	for _, k := range AllMetricKeys {
		if allow[MetricDefs[k].Group] {
			out = append(out, k)
		}
	}
	return out
}

// DrawModules are mini-program lottery/draw business modules (supporting both plain and prefixed module names).
var DrawModules = map[string]struct{}{
	"一番赏":     {},
	"盲盒机":     {},
	"吃谷机":     {},
	"小程序一番赏":  {},
	"小程序盲盒机":  {},
	"小程序吃谷机":  {},
	"小程序官方抽赏": {},
	"小程序自制抽赏": {},
}

// DrawModuleList enumerates the canonical draw-game modules for SQL IN filters.
var DrawModuleList = []string{"一番赏", "盲盒机", "吃谷机", "小程序一番赏", "小程序盲盒机", "小程序吃谷机", "小程序官方抽赏", "小程序自制抽赏"}

// IsDrawModule reports whether module belongs to the draw-game modules.
func IsDrawModule(module string) bool {
	_, ok := DrawModules[module]
	return ok
}

// IsPresaleModule reports whether module name denotes presale or mixed presale/spot.
func IsPresaleModule(module string) bool {
	return len(module) > 0 && containsSubstring(module, "预售")
}

// IsMixedModule reports whether module name denotes a mixed presale/spot module.
func IsMixedModule(module string) bool {
	return containsSubstring(module, "/") || containsSubstring(module, "混合")
}

func containsSubstring(s, sub string) bool {
	if len(sub) == 0 {
		return true
	}
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

// DefaultControllableReasons marks the 3 product/fulfillment controllable refund reasons.
var DefaultControllableReasons = map[string]bool{
	StdReasonQualityIssue: true,
	StdReasonLogisticsDmg: true,
	StdReasonWrongMissing: true,
}

// RefundDelayBandDef describes one of the 4 refund delay bands.
type RefundDelayBandDef struct {
	Band       int8
	Label      string
	ShortLabel string
}

// RefundDelayBandDefs defines the 4 ordered refund delay bands matching the prototype.
var RefundDelayBandDefs = []RefundDelayBandDef{
	{Band: 0, Label: "支付后 30 分钟内", ShortLabel: "≤30分钟"},
	{Band: 1, Label: "支付后 30 分钟–1 小时", ShortLabel: "30分–1小时"},
	{Band: 2, Label: "支付后 1–24 小时", ShortLabel: "1–24小时"},
	{Band: 3, Label: "支付后 1–7 天", ShortLabel: "1–7天"},
}

// MetricDefinition stores static metadata and business rules for a metric.
type MetricDefinition struct {
	Key              MetricKey `json:"key"`
	Group            string    `json:"group"` // amount | freight | trade | fulfill
	Name             string    `json:"name"`
	Type             string    `json:"type"`      // sum | calc | ratio | stock | stockAmt
	Format           string    `json:"format"`    // money | percent | int | decimal
	Direction        string    `json:"direction"` // positive | reverse | neutral | range
	Core             bool      `json:"core"`
	Additive         bool      `json:"additive"`
	SupportsProducts bool      `json:"supports_products"`
	AllowedDims      []string  `json:"allowed_dims"`
	Formula          string    `json:"formula"`
	Cycle            string    `json:"cycle"`
	Source           string    `json:"source"`
	Note             string    `json:"note"`
}

// MetricDefs maps each MetricKey to its business definition.
var MetricDefs = map[MetricKey]MetricDefinition{
	MetricNetRevenue: {
		Key:              MetricNetRevenue,
		Group:            GroupAmount,
		Name:             "净营业额",
		Type:             "calc",
		Format:           "money",
		Direction:        "positive",
		Core:             true,
		Additive:         true,
		SupportsProducts: true,
		AllowedDims:      []string{DimChannel, DimIP, DimCategory, DimModule},
		Formula:          "营业额 − 退款金额；扣退款后的营收口径",
		Cycle:            "查询时间区间累计",
		Source:           "订单明细 + 退款流水派生",
		Note:             "退款按退款完成日归期、不含运费退款；V9.6 口径下预售、混合单、抽赏（官方赏/自制赏）均按支付日实时计入营收，仅毛利按行剔除预售与未完售官方赏",
	},
	MetricRevenue: {
		Key:              MetricRevenue,
		Group:            GroupAmount,
		Name:             "营业额",
		Type:             "sum",
		Format:           "money",
		Direction:        "positive",
		Core:             false,
		Additive:         true,
		SupportsProducts: true,
		AllowedDims:      []string{DimChannel, DimIP, DimCategory, DimModule},
		Formula:          "所选周期内成交订单的商品营业额合计（未扣退款，不含运费）",
		Cycle:            "查询时间区间累计",
		Source:           "各渠道订单明细",
		Note:             "未扣退款，决策请优先看净营业额",
	},
	MetricTargetRate: {
		Key:              MetricTargetRate,
		Group:            GroupAmount,
		Name:             "目标达成率",
		Type:             "calc",
		Format:           "percent",
		Direction:        "positive",
		Core:             true,
		Additive:         false,
		SupportsProducts: false,
		AllowedDims:      []string{DimChannel},
		Formula:          "净营业额 ÷ 本期目标；目标按「月 × 渠道」下发并按自然日折算到查询区间",
		Cycle:            "查询时间区间计算",
		Source:           "月度目标配置 + 净营业额",
		Note:             "目标仅按「月 × 渠道」下发，不随品类 / IP / 模块变化",
	},
	MetricRefundAmount: {
		Key:              MetricRefundAmount,
		Group:            GroupAmount,
		Name:             "退款金额",
		Type:             "sum",
		Format:           "money",
		Direction:        "reverse",
		Core:             false,
		Additive:         true,
		SupportsProducts: true,
		AllowedDims:      []string{DimChannel, DimIP, DimCategory, DimModule},
		Formula:          "所选周期内实际退回买家的商品金额合计（不含运费退款）",
		Cycle:            "查询时间区间累计",
		Source:           "退款流水",
		Note:             "按退款完成日归期；不含运费退款",
	},
	MetricNetRefundRate: {
		Key:              MetricNetRefundRate,
		Group:            GroupAmount,
		Name:             "净退款率",
		Type:             "ratio",
		Format:           "percent",
		Direction:        "reverse",
		Core:             true,
		Additive:         false,
		SupportsProducts: true,
		AllowedDims:      []string{DimChannel, DimIP, DimCategory, DimModule},
		Formula:          "退款金额 ÷ 营业额；金额口径退款率，可跨周期 / 渠道比较",
		Cycle:            "查询时间区间计算",
		Source:           "订单明细 + 退款流水派生",
		Note:             "分母为 0 时返回 null（无有效样本）；比率不可跨维度相加",
	},
	MetricRefundOrders: {
		Key:              MetricRefundOrders,
		Group:            GroupAmount,
		Name:             "退款单数",
		Type:             "sum",
		Format:           "int",
		Direction:        "reverse",
		Core:             false,
		Additive:         true,
		SupportsProducts: true,
		AllowedDims:      []string{DimChannel, DimIP, DimCategory, DimModule},
		Formula:          "所选周期内发生成功退款的关联订单去重笔数（含部分退款）",
		Cycle:            "查询时间区间累计",
		Source:           "退款流水",
		Note:             "按退款完成日归期；跨品类比较请优先看净退款率",
	},
	MetricServiceFee: {
		Key:              MetricServiceFee,
		Group:            GroupAmount,
		Name:             "平台服务费",
		Type:             "calc",
		Format:           "money",
		Direction:        "reverse",
		Core:             false,
		Additive:         true,
		SupportsProducts: false,
		AllowedDims:      []string{DimChannel},
		Formula:          "第三方平台优先取月度结算单真实服务费（按查询自然日折算），未出账月份按净营业额 × 配置费率（默认 6%）估算；自营小程序为 0",
		Cycle:            "查询时间区间累计",
		Source:           "月度结算单 / 费率估算",
		Note:             "仅按渠道拆分，不做商品分摊；全部查询月份均有已解析月结单时 estimated=false，否则 estimated=true",
	},
	MetricGrossProfit: {
		Key:              MetricGrossProfit,
		Group:            GroupAmount,
		Name:             "毛利",
		Type:             "calc",
		Format:           "money",
		Direction:        "neutral",
		Core:             false,
		Additive:         true,
		SupportsProducts: true,
		AllowedDims:      []string{DimChannel, DimIP, DimCategory, DimModule},
		Formula:          "可核算范围（现售非预售 + 自制赏 + 完售日在区间的官方赏）净营业额 − 净售出件数 × SKU 单位成本",
		Cycle:            "按 profit_date 归期 · 查询区间累计",
		Source:           "订单与退款明细 + SKU 成本映射",
		Note:             "V9.6 口径：① 预售商品与混合单中的预售行不计毛利，混合单现货行照常计；② 官方赏按整套完售日 profit_date 归期，未完售挂待核算；③ 可核算范围内缺单位成本时返回 null 并标记 pending_definition=true",
	},
	MetricDrawRepurchaseRate: {
		Key:              MetricDrawRepurchaseRate,
		Group:            GroupAmount,
		Name:             "抽赏复购订单占比",
		Type:             "ratio",
		Format:           "percent",
		Direction:        "positive",
		Core:             false,
		Additive:         false,
		SupportsProducts: true,
		AllowedDims:      []string{DimIP, DimModule},
		Formula:          "一番赏 / 盲盒机 / 吃谷机的复购订单数 ÷ 这三个模块的支付订单数",
		Cycle:            "查询时间区间计算",
		Source:           "企业私有网站（小程序）订单明细",
		Note:             "订单维度占比，非用户去重复购率；仅统计抽赏模块，纯小红书渠道返回 null（reason=no_draw_channel）",
	},
	MetricGapAttr: {
		Key:              MetricGapAttr,
		Group:            GroupAmount,
		Name:             "缺口归因",
		Type:             "calc",
		Format:           "money",
		Direction:        "reverse",
		Core:             false,
		Additive:         true,
		SupportsProducts: false,
		AllowedDims:      []string{DimChannel},
		Formula:          "缺口 = 本期目标 − 净营业额 = 退款侵蚀 + 单量效应 + 客单价效应",
		Cycle:            "查询时间区间计算",
		Source:           "月度目标 × 订单表 × 退款流水",
		Note:             "正数=缺口，负数=超额；三因素相加严格等于缺口",
	},

	// ---- Group 2: freight (运费) ----
	MetricFreightIncome: {
		Key:              MetricFreightIncome,
		Group:            GroupFreight,
		Name:             "运费收入",
		Type:             "sum",
		Format:           "money",
		Direction:        "positive",
		Core:             false,
		Additive:         true,
		SupportsProducts: true,
		AllowedDims:      []string{DimChannel, DimModule, DimCategory},
		Formula:          "所选周期内支付订单买家支付的运费合计（按商品实付占比分摊到维度行）",
		Cycle:            "查询时间区间累计",
		Source:           "订单运费明细（fact_orders.shipping_fee）",
		Note:             "按渠道 / 模块 / 品类拆解，包邮店铺该项为 0",
	},
	MetricFreightRefund: {
		Key:              MetricFreightRefund,
		Group:            GroupFreight,
		Name:             "运费退款",
		Type:             "sum",
		Format:           "money",
		Direction:        "reverse",
		Core:             false,
		Additive:         true,
		SupportsProducts: true,
		AllowedDims:      []string{DimChannel, DimModule, DimCategory},
		Formula:          "所选周期内随商品退款一并退回买家的运费合计",
		Cycle:            "查询时间区间累计",
		Source:           "退款流水运费部分（fact_refunds.refund_freight_amount）",
		Note:             "按退款完成日归期；按渠道 / 模块 / 品类拆解",
	},
	MetricFreightCost: {
		Key:              MetricFreightCost,
		Group:            GroupFreight,
		Name:             "运费成本",
		Type:             "calc",
		Format:           "money",
		Direction:        "reverse",
		Core:             false,
		Additive:         true,
		SupportsProducts: false,
		AllowedDims:      []string{DimChannel, DimCategory},
		Formula:          "优先取月度真实物流账单运费成本；未录入账单时按正向发货包裹数 × 正向单价 + 小红书退单笔数 × 逆向单价估算",
		Cycle:            "查询时间区间累计",
		Source:           "物流账单 / 发货包裹数与退单费率估算",
		Note:             "未配置真实账单且未设置估算费率时返回 null（reason=no_freight_rate）；按渠道 / 品类拆解",
	},
	MetricTotalNetRevenue: {
		Key:              MetricTotalNetRevenue,
		Group:            GroupFreight,
		Name:             "综合净营业额",
		Type:             "calc",
		Format:           "money",
		Direction:        "positive",
		Core:             true,
		Additive:         true,
		SupportsProducts: true,
		AllowedDims:      []string{DimChannel, DimIP, DimCategory, DimModule},
		Formula:          "净营业额 + 运费收入 − 运费退款；含运费的完整营收",
		Cycle:            "查询时间区间累计",
		Source:           "订单 + 退款 + 运费明细派生",
		Note:             "商品口径净营业额 + 运费收支；不含物流成本项",
	},

	// ---- Group 3: trade (交易与用户) ----
	MetricPaidOrders: {
		Key:              MetricPaidOrders,
		Group:            GroupTrade,
		Name:             "支付订单数",
		Type:             "sum",
		Format:           "int",
		Direction:        "positive",
		Core:             true,
		Additive:         true,
		SupportsProducts: true,
		AllowedDims:      []string{DimChannel, DimIP, DimCategory, DimModule},
		Formula:          "所选周期内支付成功的去重订单笔数（含后续全额退款）",
		Cycle:            "查询时间区间累计",
		Source:           "支付成功订单流水",
		Note:             "未扣全额退款单，为毛口径；归期与营收基准日一致",
	},
	MetricTotalOrders: {
		Key:              MetricTotalOrders,
		Group:            GroupTrade,
		Name:             "提交订单数",
		Type:             "sum",
		Format:           "int",
		Direction:        "positive",
		Core:             false,
		Additive:         true,
		SupportsProducts: false,
		AllowedDims:      []string{DimChannel, DimIP, DimCategory, DimModule},
		Formula:          "所选周期内提交成功的订单笔数（含未支付 / 已取消订单）",
		Cycle:            "按下单日（order_time）归期 · 查询区间累计",
		Source:           "订单提交记录",
		Note:             "严格按下单日归期，用于计算支付转化率分母",
	},
	MetricAttachRate: {
		Key:              MetricAttachRate,
		Group:            GroupTrade,
		Name:             "连带率",
		Type:             "ratio",
		Format:           "decimal",
		Direction:        "positive",
		Core:             true,
		Additive:         false,
		SupportsProducts: false,
		AllowedDims:      []string{DimChannel, DimIP, DimCategory, DimModule},
		Formula:          "净售出商品件数（售出件数 − 退货件数）÷ 支付订单数",
		Cycle:            "查询时间区间计算",
		Source:           "订单商品明细 + 退款商品明细",
		Note:             "件/单；分母为 0 时返回 null；比率不可跨维度相加",
	},
	MetricAvgOrderValue: {
		Key:              MetricAvgOrderValue,
		Group:            GroupTrade,
		Name:             "客单价",
		Type:             "ratio",
		Format:           "money",
		Direction:        "neutral",
		Core:             false,
		Additive:         false,
		SupportsProducts: false,
		AllowedDims:      []string{DimChannel, DimIP, DimCategory, DimModule},
		Formula:          "营业额 ÷ 支付订单数；比率指标，不可跨维度相加",
		Cycle:            "查询时间区间计算",
		Source:           "订单维度派生",
		Note:             "与缺口归因客单价同口径（未扣退款），高低受商品结构影响",
	},
	MetricRepurchaseRate: {
		Key:              MetricRepurchaseRate,
		Group:            GroupTrade,
		Name:             "订单复购占比",
		Type:             "ratio",
		Format:           "percent",
		Direction:        "positive",
		Core:             false,
		Additive:         false,
		SupportsProducts: false,
		AllowedDims:      []string{DimChannel, DimIP, DimCategory, DimModule},
		Formula:          "全模块复购支付订单数 ÷ 具备买家身份的支付订单数",
		Cycle:            "查询时间区间计算",
		Source:           "用户历史订单派生（需 buyer_key）",
		Note:             "订单维度占比；小红书开放平台不返回买家 ID，纯小红书渠道返回 null（reason=no_buyer_identity）",
	},
	MetricUnitsSold: {
		Key:              MetricUnitsSold,
		Group:            GroupTrade,
		Name:             "售出商品数",
		Type:             "sum",
		Format:           "int",
		Direction:        "positive",
		Core:             false,
		Additive:         true,
		SupportsProducts: true,
		AllowedDims:      []string{DimChannel, DimIP, DimCategory, DimModule},
		Formula:          "所选周期内成交订单中包含的商品总件数（gross，未扣退货）",
		Cycle:            "查询时间区间累计",
		Source:           "订单商品明细",
		Note:             "gross 件数口径；连带率分子已扣减退货件数",
	},

	// ---- Group 4: fulfill (履约与库存) ----
	MetricShippedOrders: {
		Key:              MetricShippedOrders,
		Group:            GroupFulfill,
		Name:             "发货订单",
		Type:             "sum",
		Format:           "int",
		Direction:        "positive",
		Core:             false,
		Additive:         true,
		SupportsProducts: false,
		AllowedDims:      []string{DimChannel, DimIP, DimCategory, DimModule},
		Formula:          "所选周期内已发货的去重订单笔数",
		Cycle:            "按发货日（delivery_time）归期 · 查询区间累计",
		Source:           "订单发货流水",
		Note:             "严格按发货事件日归期，与仓储日发货统计一致",
	},
	MetricShippingPackages: {
		Key:              MetricShippingPackages,
		Group:            GroupFulfill,
		Name:             "发货包裹数",
		Type:             "sum",
		Format:           "int",
		Direction:        "positive",
		Core:             false,
		Additive:         true,
		SupportsProducts: false,
		AllowedDims:      []string{DimChannel, DimIP, DimCategory, DimModule},
		Formula:          "所选周期内发出的物流包裹个数（一单拆多包按实际包裹数计，未拆包默认 1）",
		Cycle:            "按发货日（delivery_time）归期 · 查询区间累计",
		Source:           "订单拆包明细（simpleDeliveryPackageList / package_count）",
		Note:             "严格按发货事件日归期，避免多商品行重复累加",
	},
	MetricConfirmedOrders: {
		Key:              MetricConfirmedOrders,
		Group:            GroupFulfill,
		Name:             "确认收货订单",
		Type:             "sum",
		Format:           "int",
		Direction:        "positive",
		Core:             false,
		Additive:         true,
		SupportsProducts: false,
		AllowedDims:      []string{DimChannel, DimIP, DimCategory, DimModule},
		Formula:          "所选周期内买家已确认收货 / 交易完成的去重订单笔数",
		Cycle:            "按确认收货日（confirm_time）归期 · 查询区间累计",
		Source:           "订单状态流水",
		Note:             "严格按确认收货事件日归期",
	},
	MetricInventory: {
		Key:              MetricInventory,
		Group:            GroupFulfill,
		Name:             "库存件数",
		Type:             "stock",
		Format:           "int",
		Direction:        "range",
		Core:             true,
		Additive:         true,
		SupportsProducts: true,
		AllowedDims:      []string{DimIP, DimCategory},
		Formula:          "所选周期最后一天（或最近可用快照日）的在库商品件数（时点存量，非累计）",
		Cycle:            "期末时点快照",
		Source:           "库存日终快照（商品 3.0 SKU 库存）",
		Note:             "非越低越好：过低断货风险、过高占资金；仅按 IP / 品类拆解",
	},
	MetricInventoryAmount: {
		Key:              MetricInventoryAmount,
		Group:            GroupFulfill,
		Name:             "库存金额",
		Type:             "stockAmt",
		Format:           "money",
		Direction:        "range",
		Core:             false,
		Additive:         true,
		SupportsProducts: true,
		AllowedDims:      []string{DimIP, DimCategory},
		Formula:          "期末在库件数 × SKU 单位成本（sku_dim_mappings.unit_cost）",
		Cycle:            "期末时点快照",
		Source:           "库存日终快照 + SKU 成本映射",
		Note:             "反映库存资金占用；若在库 SKU 存在缺失单位成本则返回 null 并标记 pending_definition=true",
	},
}

// IsValidMetric checks whether key is one of the 10 supported revenue & after-sales metrics.
func IsValidMetric(key MetricKey) bool {
	_, ok := MetricDefs[key]
	return ok
}

// FreightCostRate defines configurable estimated logistics unit rates for a channel.
type FreightCostRate struct {
	ForwardPerPackage decimal.Decimal `json:"forward_per_package" swaggertype:"string"`
	ReversePerRefund  decimal.Decimal `json:"reverse_per_refund" swaggertype:"string"`
}

// EngineConfig configures revenue aggregation and DWS building rules.
type EngineConfig struct {
	RevenueTimeBasis string                     // "paid_time" (default) or "order_time"
	ServiceFeeRates  map[string]decimal.Decimal // per-channel fee rate overrides
	DefaultFeeRate   decimal.Decimal            // fallback fee rate for third-party channels (default 0.06)
	FreightCostRates map[string]FreightCostRate // per-channel estimated freight cost rates
	Location         *time.Location             // defaults to Asia/Shanghai
}

// DefaultEngineConfig returns Phase 1 default settings (paid_time basis, 6% XHS service fee).
func DefaultEngineConfig() EngineConfig {
	rate := decimal.RequireFromString("0.06")
	return EngineConfig{
		RevenueTimeBasis: TimeBasisPaidTime,
		ServiceFeeRates: map[string]decimal.Decimal{
			ChannelXHS:         rate,
			ChannelDouyin:      rate,
			ChannelPrivateSite: decimal.Zero,
			"小程序":              decimal.Zero,
		},
		DefaultFeeRate: rate,
		Location:       ShanghaiLocation(),
	}
}

func (c EngineConfig) timeBasis() string {
	if c.RevenueTimeBasis == TimeBasisOrderTime {
		return TimeBasisOrderTime
	}
	return TimeBasisPaidTime
}

func (c EngineConfig) loc() *time.Location {
	if c.Location != nil {
		return c.Location
	}
	return ShanghaiLocation()
}

// FeeRateForChannel returns the estimated service fee rate for a channel.
func (c EngineConfig) FeeRateForChannel(channel string) decimal.Decimal {
	if c.ServiceFeeRates != nil {
		if r, ok := c.ServiceFeeRates[channel]; ok {
			return r
		}
	}
	if channel == ChannelPrivateSite || channel == "小程序" {
		return decimal.Zero
	}
	if !c.DefaultFeeRate.IsZero() {
		return c.DefaultFeeRate
	}
	return decimal.RequireFromString("0.06")
}

// Filter captures common query parameters shared by all revenue aggregation endpoints.
type Filter struct {
	StartDate    string   `json:"start_date"`
	EndDate      string   `json:"end_date"`
	CompareStart string   `json:"compare_start,omitempty"`
	CompareEnd   string   `json:"compare_end,omitempty"`
	Stage        string   `json:"stage,omitempty"` // all | before | after
	Channels     []string `json:"channels,omitempty"`
	Modules      []string `json:"modules,omitempty"`
	IPs          []string `json:"ips,omitempty"`
	Categories   []string `json:"categories,omitempty"`
	Groups       []string `json:"groups,omitempty"`     // optional metric group filter: amount | freight | trade | fulfill | all
	CleanMode    bool     `json:"clean_mode,omitempty"` // V9.6: exclude presale lines and open official-draw batches without changing module selection
}

// ResolvedFilter is a validated, normalized Filter with expanded date lists.
type ResolvedFilter struct {
	StartDate    string
	EndDate      string
	CompareStart string
	CompareEnd   string
	CurrentDates []string
	CompareDates []string
	LengthDiff   bool
	Stage        string
	Channels     []string
	Modules      []string
	IPs          []string
	Categories   []string
	Groups       []string
	CleanMode    bool
}

// DateWindow returns a sub-window query descriptor.
type DateWindow struct {
	StartDate string `json:"start_date"`
	EndDate   string `json:"end_date"`
	Days      int    `json:"days"`
}

// --- Summary DTOs ---

// GrossProfitCoverage summarizes V9.6 payment-cohort gross profit eligibility and coverage.
type GrossProfitCoverage struct {
	EligibleNetRevenue decimal.Decimal  `json:"eligible_net_revenue" swaggertype:"string"`
	PendingNetRevenue  decimal.Decimal  `json:"pending_net_revenue" swaggertype:"string"`
	CoverageRate       *decimal.Decimal `json:"coverage_rate" swaggertype:"string"`
	CohortGrossProfit  *decimal.Decimal `json:"cohort_gross_profit" swaggertype:"string"`
	CohortMarginRate   *decimal.Decimal `json:"cohort_margin_rate" swaggertype:"string"`
	CostComplete       bool             `json:"cost_complete"`
}

type SummaryOut struct {
	Period              DateWindow           `json:"period"`
	ComparePeriod       DateWindow           `json:"compare_period"`
	LengthMismatch      bool                 `json:"length_mismatch"`
	Stage               string               `json:"stage"`
	CleanMode           bool                 `json:"clean_mode"`
	Metrics             []MetricCard         `json:"metrics"`
	GrossProfitCoverage *GrossProfitCoverage `json:"gross_profit_coverage,omitempty"`
}

type MetricCard struct {
	Key               MetricKey        `json:"key"`
	Value             *decimal.Decimal `json:"value" swaggertype:"string"`
	PrevValue         *decimal.Decimal `json:"prev_value" swaggertype:"string"`
	Delta             *decimal.Decimal `json:"delta" swaggertype:"string"`
	ChangeRate        *decimal.Decimal `json:"change_rate" swaggertype:"string"`
	PPChange          *decimal.Decimal `json:"pp_change,omitempty" swaggertype:"string"`
	GapChangeMode     string           `json:"gap_change_mode,omitempty"`
	HasSample         bool             `json:"has_sample"`
	PrevHasSample     bool             `json:"prev_has_sample"`
	Estimated         bool             `json:"estimated,omitempty"`
	PendingDefinition bool             `json:"pending_definition,omitempty"`
	Reason            string           `json:"reason,omitempty"`
	TargetRateHint    *decimal.Decimal `json:"target_rate_hint,omitempty" swaggertype:"string"`
	Definition        MetricDefinition `json:"definition"`
}

// --- Trend DTOs ---

type TrendOut struct {
	Metric          MetricKey        `json:"metric"`
	Period          DateWindow       `json:"period"`
	ComparePeriod   DateWindow       `json:"compare_period"`
	DayIndexAligned bool             `json:"day_index_aligned"`
	Cumulative      bool             `json:"cumulative"`
	Estimated       bool             `json:"estimated,omitempty"`
	PendingDef      bool             `json:"pending_definition,omitempty"`
	Reason          string           `json:"reason,omitempty"`
	Current         []TrendPoint     `json:"current"`
	Compare         []TrendPoint     `json:"compare"`
	Definition      MetricDefinition `json:"definition"`
}

type TrendPoint struct {
	DayIndex  int              `json:"day_index"`
	Date      string           `json:"date"`
	Value     *decimal.Decimal `json:"value" swaggertype:"string"`
	HasSample bool             `json:"has_sample"`
}

// --- Breakdown DTOs ---

type BreakdownRequest struct {
	Metric MetricKey
	Dim    string // channel | ip | category | module
	View   string // summary | trend
	TopN   int
}

type BreakdownOut struct {
	Metric        MetricKey              `json:"metric"`
	Dim           string                 `json:"dim"`
	View          string                 `json:"view"`
	Supported     bool                   `json:"supported"`
	SupportedDims []string               `json:"supported_dims"`
	Additive      bool                   `json:"additive"`
	Reason        string                 `json:"reason,omitempty"`
	Total         *decimal.Decimal       `json:"total,omitempty" swaggertype:"string"`
	PrevTotal     *decimal.Decimal       `json:"prev_total,omitempty" swaggertype:"string"`
	Items         []BreakdownItem        `json:"items,omitempty"`
	Series        []BreakdownTrendSeries `json:"series,omitempty"`
}

type BreakdownItem struct {
	Name          string           `json:"name"`
	Value         *decimal.Decimal `json:"value" swaggertype:"string"`
	PrevValue     *decimal.Decimal `json:"prev_value" swaggertype:"string"`
	Delta         *decimal.Decimal `json:"delta" swaggertype:"string"`
	ChangeRate    *decimal.Decimal `json:"change_rate,omitempty" swaggertype:"string"`
	PPChange      *decimal.Decimal `json:"pp_change,omitempty" swaggertype:"string"`
	Share         *decimal.Decimal `json:"share,omitempty" swaggertype:"string"`
	PrevShare     *decimal.Decimal `json:"prev_share,omitempty" swaggertype:"string"`
	SharePPChange *decimal.Decimal `json:"share_pp_change,omitempty" swaggertype:"string"`
	SampleSize    int              `json:"sample_size,omitempty"`
	HasSample     bool             `json:"has_sample"`
}

type BreakdownTrendSeries struct {
	Name   string       `json:"name"`
	Points []TrendPoint `json:"points"`
}

// --- Products DTOs ---

type ProductsRequest struct {
	Metric    MetricKey
	Keyword   string
	MinSample *int // nil -> DefaultMinSample for ratio metrics, 0 for non-ratio
	Page      int
	PageSize  int
}

type ProductsOut struct {
	Metric          MetricKey     `json:"metric"`
	Supported       bool          `json:"supported"`
	Reason          string        `json:"reason,omitempty"`
	MinSample       int           `json:"min_sample"`
	Total           int           `json:"total"`
	TotalUnfiltered int           `json:"total_unfiltered"`
	Page            int           `json:"page"`
	PageSize        int           `json:"page_size"`
	Items           []ProductItem `json:"items"`
}

type ProductItem struct {
	ProductKey   string           `json:"product_key"`
	ProductName  string           `json:"product_name"`
	IP           string           `json:"ip"`
	Category     string           `json:"category"`
	Value        *decimal.Decimal `json:"value" swaggertype:"string"`
	PrevValue    *decimal.Decimal `json:"prev_value" swaggertype:"string"`
	Delta        *decimal.Decimal `json:"delta" swaggertype:"string"`
	ChangeRate   *decimal.Decimal `json:"change_rate,omitempty" swaggertype:"string"`
	PPChange     *decimal.Decimal `json:"pp_change,omitempty" swaggertype:"string"`
	PaidOrders   int              `json:"paid_orders"`
	UnitsSold    int              `json:"units_sold"`
	Revenue      decimal.Decimal  `json:"revenue" swaggertype:"string"`
	RefundOrders int              `json:"refund_orders"`
	RefundAmount decimal.Decimal  `json:"refund_amount" swaggertype:"string"`
	SampleSize   int              `json:"sample_size"`
	HasSample    bool             `json:"has_sample"`
}

// --- Refund Analysis DTOs ---

type RefundAnalysisOut struct {
	Metric      MetricKey             `json:"metric"`
	Period      DateWindow            `json:"period"`
	Overview    RefundOverview        `json:"overview"`
	DelayBands  []RefundDelayBandItem `json:"delay_bands"`
	UnknownBand *RefundDelayBandItem  `json:"unknown_band,omitempty"`
	Reasons     []RefundReasonItem    `json:"reasons"`
}

type RefundOverview struct {
	RefundOrders        int                       `json:"refund_orders"`
	RefundRecords       int                       `json:"refund_records"`
	PaidOrders          int                       `json:"paid_orders"`
	RefundOrderRate     *decimal.Decimal          `json:"refund_order_rate" swaggertype:"string"`
	RefundAmount        decimal.Decimal           `json:"refund_amount" swaggertype:"string"`
	Revenue             decimal.Decimal           `json:"revenue" swaggertype:"string"`
	NetRefundRate       *decimal.Decimal          `json:"net_refund_rate" swaggertype:"string"`
	TopReason           *RefundTopReason          `json:"top_reason,omitempty"`
	ControllableSummary RefundControllableSummary `json:"controllable_summary"`
}

type RefundTopReason struct {
	Reason       string          `json:"reason"`
	RefundOrders int             `json:"refund_orders"`
	OrderShare   decimal.Decimal `json:"order_share" swaggertype:"string"`
	RefundAmount decimal.Decimal `json:"refund_amount" swaggertype:"string"`
	AmountShare  decimal.Decimal `json:"amount_share" swaggertype:"string"`
}

type RefundControllableSummary struct {
	RefundOrders int             `json:"refund_orders"`
	OrderShare   decimal.Decimal `json:"order_share" swaggertype:"string"`
	RefundAmount decimal.Decimal `json:"refund_amount" swaggertype:"string"`
	AmountShare  decimal.Decimal `json:"amount_share" swaggertype:"string"`
}

type RefundDelayBandItem struct {
	Band            int8             `json:"band"`
	Label           string           `json:"label"`
	ShortLabel      string           `json:"short_label"`
	RefundOrders    int              `json:"refund_orders"`
	OrderShare      decimal.Decimal  `json:"order_share" swaggertype:"string"`
	RefundAmount    decimal.Decimal  `json:"refund_amount" swaggertype:"string"`
	AmountShare     decimal.Decimal  `json:"amount_share" swaggertype:"string"`
	NetRefundRatePP *decimal.Decimal `json:"net_refund_rate_pp" swaggertype:"string"`
}

type RefundReasonItem struct {
	StdReason       string           `json:"std_reason"`
	IsControllable  bool             `json:"is_controllable"`
	RefundOrders    int              `json:"refund_orders"`
	RefundRecords   int              `json:"refund_records"`
	OrderShare      decimal.Decimal  `json:"order_share" swaggertype:"string"`
	RefundAmount    decimal.Decimal  `json:"refund_amount" swaggertype:"string"`
	AmountShare     decimal.Decimal  `json:"amount_share" swaggertype:"string"`
	NetRefundRatePP *decimal.Decimal `json:"net_refund_rate_pp" swaggertype:"string"`
	AvgRefundAmount decimal.Decimal  `json:"avg_refund_amount" swaggertype:"string"`
}

// --- Target & Gap Attribution DTOs ---

type TargetGapOut struct {
	Period         DateWindow          `json:"period"`
	ComparePeriod  DateWindow          `json:"compare_period"`
	HasTarget      bool                `json:"has_target"`
	Reason         string              `json:"reason,omitempty"`
	TargetMeta     TargetMeta          `json:"target_meta"`
	ChannelTargets []ChannelTargetItem `json:"channel_targets"`
	TotalTarget    *ChannelTargetItem  `json:"total_target,omitempty"`
	MonthlyRates   []MonthlyRateSeries `json:"monthly_rates"`
	GapAttribution *GapAttributionOut  `json:"gap_attribution,omitempty"`
}

type TargetMeta struct {
	Sources      []string   `json:"sources"`
	PlanNames    []string   `json:"plan_names"`
	LastSyncedAt *time.Time `json:"last_synced_at,omitempty"`
	MinMonth     string     `json:"min_month,omitempty"`
	MaxMonth     string     `json:"max_month,omitempty"`
}

type ChannelTargetItem struct {
	Channel          string           `json:"channel"`
	TargetAmount     decimal.Decimal  `json:"target_amount" swaggertype:"string"`
	DailyTarget      decimal.Decimal  `json:"daily_target" swaggertype:"string"`
	TargetShareOfAll decimal.Decimal  `json:"target_share_of_all" swaggertype:"string"`
	NetRevenue       decimal.Decimal  `json:"net_revenue" swaggertype:"string"`
	DailyNetRevenue  decimal.Decimal  `json:"daily_net_revenue" swaggertype:"string"`
	TargetRate       *decimal.Decimal `json:"target_rate" swaggertype:"string"`
	VarianceAmount   decimal.Decimal  `json:"variance_amount" swaggertype:"string"`  // net - target (+ surplus, - shortfall)
	ShortfallAmount  decimal.Decimal  `json:"shortfall_amount" swaggertype:"string"` // target - net (+ shortfall, - surplus)
	Status           string           `json:"status"`                                // achieved | warning | behind | no_target
}

type MonthlyRateSeries struct {
	Channel string             `json:"channel"` // channel name or "total"
	Points  []MonthlyRatePoint `json:"points"`
}

type MonthlyRatePoint struct {
	Month        string           `json:"month"`
	TargetAmount decimal.Decimal  `json:"target_amount" swaggertype:"string"`
	NetRevenue   decimal.Decimal  `json:"net_revenue" swaggertype:"string"`
	TargetRate   *decimal.Decimal `json:"target_rate" swaggertype:"string"`
}

type GapAttributionOut struct {
	Overall   GapDecomposition          `json:"overall"`
	ByChannel []ChannelGapDecomposition `json:"by_channel"`
}

type GapDecomposition struct {
	TargetAmount       decimal.Decimal  `json:"target_amount" swaggertype:"string"`
	Revenue            decimal.Decimal  `json:"revenue" swaggertype:"string"`
	RefundAmount       decimal.Decimal  `json:"refund_amount" swaggertype:"string"`
	NetRevenue         decimal.Decimal  `json:"net_revenue" swaggertype:"string"`
	PaidOrders         int              `json:"paid_orders"`
	CurrentAOV         decimal.Decimal  `json:"current_aov" swaggertype:"string"`
	BaselineAOV        decimal.Decimal  `json:"baseline_aov" swaggertype:"string"`
	NeededOrders       int              `json:"needed_orders"`
	Gap                decimal.Decimal  `json:"gap" swaggertype:"string"`
	RefundErosion      decimal.Decimal  `json:"refund_erosion" swaggertype:"string"`
	VolumeEffect       decimal.Decimal  `json:"volume_effect" swaggertype:"string"`
	AOVEffect          decimal.Decimal  `json:"aov_effect" swaggertype:"string"`
	RefundErosionShare *decimal.Decimal `json:"refund_erosion_share,omitempty" swaggertype:"string"`
	NoRefundTargetRate *decimal.Decimal `json:"no_refund_target_rate,omitempty" swaggertype:"string"`
	ExtraOrdersToClose int              `json:"extra_orders_to_close"`
	PrimaryDriver      string           `json:"primary_driver"`
}

type ChannelGapDecomposition struct {
	Channel string `json:"channel"`
	GapDecomposition
}

// --- Filters Metadata DTO ---

type FiltersOut struct {
	Channels   []string `json:"channels"`
	Modules    []string `json:"modules"`
	IPs        []string `json:"ips"`
	Categories []string `json:"categories"`
	Stages     []string `json:"stages"`
	MinDate    string   `json:"min_date"`
	MaxDate    string   `json:"max_date"`
}

// --- Presale & Draw Sub-View DTOs (V9.6) ---

// MiniCardOut represents one KPI card in the V9.6 Presale or Draw sub-views.
type MiniCardOut struct {
	Key               string           `json:"key"`
	Title             string           `json:"title"`
	Format            string           `json:"format"` // money | int | percent
	Value             *decimal.Decimal `json:"value" swaggertype:"string"`
	PrevValue         *decimal.Decimal `json:"prev_value" swaggertype:"string"`
	Delta             *decimal.Decimal `json:"delta" swaggertype:"string"`
	ChangeRate        *decimal.Decimal `json:"change_rate,omitempty" swaggertype:"string"`
	PPChange          *decimal.Decimal `json:"pp_change,omitempty" swaggertype:"string"`
	HasSample         bool             `json:"has_sample"`
	PendingDefinition bool             `json:"pending_definition,omitempty"`
	Note              string           `json:"note,omitempty"`
	Formula           string           `json:"formula,omitempty"`
}

// PresaleItemStat represents one ranked row in Presale breakdowns or Pure-vs-Mixed comparison.
type PresaleItemStat struct {
	Name      string          `json:"name"`
	Sub       string          `json:"sub,omitempty"`
	Value     decimal.Decimal `json:"value" swaggertype:"string"`
	PrevValue decimal.Decimal `json:"prev_value" swaggertype:"string"`
	Share     decimal.Decimal `json:"share" swaggertype:"string"`
}

// PresaleOverviewOut bundles all KPIs and charts for the V9.6 Presale Operations sub-view.
type PresaleOverviewOut struct {
	Period        DateWindow        `json:"period"`
	ComparePeriod DateWindow        `json:"compare_period"`
	HasData       bool              `json:"has_data"`
	Cards         []MiniCardOut     `json:"cards"`
	TrendCurrent  []TrendPoint      `json:"trend_current"`
	TrendCompare  []TrendPoint      `json:"trend_compare"`
	ByModule      []PresaleItemStat `json:"by_module"`
	ByChannel     []PresaleItemStat `json:"by_channel"`
	TopProducts   []PresaleItemStat `json:"top_products"`
	PureVsMixed   []PresaleItemStat `json:"pure_vs_mixed"`
	ProfitNote    string            `json:"profit_note"`
}

// DrawKindRow represents one (module, draw_kind) row in the V9.6 Official vs Self-Made table.
type DrawKindRow struct {
	Module           string           `json:"module"`
	DrawKind         string           `json:"draw_kind"`       // official | self_made
	DrawKindLabel    string           `json:"draw_kind_label"` // 官方赏 | 自制赏
	NetRevenue       decimal.Decimal  `json:"net_revenue" swaggertype:"string"`
	RecognizedProfit *decimal.Decimal `json:"recognized_profit" swaggertype:"string"`
	WaitingNetRev    decimal.Decimal  `json:"waiting_net_revenue" swaggertype:"string"`
	StatusLabel      string           `json:"status_label"` // 实时计 | 整套已抽完 | 等整套抽完
	Settled          bool             `json:"settled"`
}

// DrawOverviewOut bundles all KPIs, Official/Self-Made summary, table, and trend for the V9.6 Draw Operations sub-view.
type DrawOverviewOut struct {
	Period                DateWindow       `json:"period"`
	ComparePeriod         DateWindow       `json:"compare_period"`
	HasData               bool             `json:"has_data"`
	Cards                 []MiniCardOut    `json:"cards"`
	OfficialNetRevenue    decimal.Decimal  `json:"official_net_revenue" swaggertype:"string"`
	SelfMadeNetRevenue    decimal.Decimal  `json:"self_made_net_revenue" swaggertype:"string"`
	OfficialRecognizedGP  *decimal.Decimal `json:"official_recognized_gp" swaggertype:"string"`
	OfficialWaitingNetRev decimal.Decimal  `json:"official_waiting_net_revenue" swaggertype:"string"`
	SelfMadeRecognizedGP  *decimal.Decimal `json:"self_made_recognized_gp" swaggertype:"string"`
	Table                 []DrawKindRow    `json:"table"`
	TrendCurrent          []TrendPoint     `json:"trend_current"`
	TrendCompare          []TrendPoint     `json:"trend_compare"`
	Note                  string           `json:"note"`
}

// --- Persistence / Repository Transfer Models (decoupled from internal/db) ---

// DwsRow mirrors one row of dws_revenue_daily.
type DwsRow struct {
	BizDate            string
	Channel            string
	Stage              string
	Module             string
	IP                 string
	Category           string
	ProductKey         string
	IsPresale          bool
	IsMixed            bool
	DrawKind           string
	ProfitDate         string
	ProductName        string
	PaidOrders         int
	ConfirmedOrders    int
	PrePaidOrders      int
	PreConfirmedOrders int
	RepurchaseOrders   int
	UnitsSold          int
	Revenue            decimal.Decimal
	FreightIncome      decimal.Decimal
	RefundOrders       int
	RefundUnits        int
	RefundAmount       decimal.Decimal
	FreightRefund      decimal.Decimal
	GrossProfit        *decimal.Decimal
	ServiceFeeEst      decimal.Decimal
}

// SkuCostKey uniquely identifies a SKU cost entry within a channel.
type SkuCostKey struct {
	ExtItemID  string
	ExtSkuCode string
}

// FactOrderSnapshot holds order header + lines needed to build dws_revenue_daily.
type FactOrderSnapshot struct {
	Channel          string
	ExtOrderID       string
	Module           string
	Stage            string
	OrderTime        time.Time
	PayTime          *time.Time
	GoodsAmount      decimal.Decimal
	ShippingFee      decimal.Decimal
	IsPaid           bool
	IsConfirmed      bool
	IsMixedOrder     bool
	IsRepurchase     bool
	DrawKind         string
	BatchCompletedAt *time.Time
	Items            []FactOrderItemSnapshot
}

type FactOrderItemSnapshot struct {
	ExtItemID        string
	ExtSkuCode       string
	ProductName      string
	IP               string
	Category         string
	Quantity         int
	PaidAmount       decimal.Decimal
	IsPresale        bool
	UnitCostSnapshot *decimal.Decimal
}

// FactRefundSnapshot holds refund header + lines + parent order metadata needed to build dws_revenue_daily.
type FactRefundSnapshot struct {
	Channel             string
	ExtRefundID         string
	ExtOrderID          string
	Module              string // joined from parent fact_orders.module
	Stage               string
	IsRefunded          bool
	IsMixedOrder        bool
	DrawKind            string
	BatchCompletedAt    *time.Time
	RefundFinishTime    *time.Time
	ExtUpdatedAt        time.Time
	RefundGoodsAmount   decimal.Decimal
	RefundFreightAmount decimal.Decimal
	Items               []FactRefundItemSnapshot
}

type FactRefundItemSnapshot struct {
	ExtItemID    string
	ExtSkuCode   string
	ProductName  string
	IP           string
	Category     string
	RefundedQty  int
	RefundAmount decimal.Decimal
	IsPresale    bool
}

// MonthlyTargetRow mirrors one row of monthly_targets.
type MonthlyTargetRow struct {
	Month        string
	Channel      string
	TargetAmount decimal.Decimal
	PlanName     string
	Source       string
	SyncedAt     *time.Time
}

// MonthlySettlementRow mirrors one parsed row of fact_settlement_monthly used for actual platform service fees and freight costs.
type MonthlySettlementRow struct {
	Month             string
	Channel           string
	SellerID          string
	BillStatus        string
	ServiceFeeActual  *decimal.Decimal
	FreightCostActual *decimal.Decimal
}

// EventOrderStats holds exact deduplicated order & fulfillment counts grouped by event date or dimension.
type EventOrderStats struct {
	TotalOrders           int
	PaidOrders            int
	ShippedOrders         int
	ShippingPackages      int
	ConfirmedOrders       int
	BuyerPaidOrders       int
	BuyerRepurchaseOrders int
	XhsRefundOrders       int
}

// InventoryQuery specifies filter criteria for reading point-in-time inventory snapshots.
type InventoryQuery struct {
	StartDate  string
	EndDate    string
	Channels   []string
	IPs        []string
	Categories []string
	LatestOnly bool // true -> latest snapshot_date <= EndDate per (channel, seller_id); false -> all dates in [StartDate, EndDate]
}

// InventorySnapshotRow mirrors one SKU inventory row joined with latest sku_dim_mappings dimensions/costs.
type InventorySnapshotRow struct {
	SnapshotDate string
	Channel      string
	SellerID     string
	ExtItemID    string
	ExtSkuCode   string
	ProductName  string
	IP           string
	Category     string
	StockQty     int
	Buyable      bool
	UnitCost     *decimal.Decimal
}

// RefundAnalysisFactRow represents one filtered refund record (or filtered item slice) for refund-analysis.
type RefundAnalysisFactRow struct {
	Channel           string
	ExtRefundID       string
	ExtOrderID        string
	DelayBand         int8
	StdReason         string
	IsControllable    bool
	RefundGoodsAmount decimal.Decimal
}

// DwsQuery specifies filter criteria for reading dws_revenue_daily.
type DwsQuery struct {
	StartDate  string
	EndDate    string
	Stage      string
	Channels   []string
	Modules    []string
	IPs        []string
	Categories []string
	CleanMode  bool
}

// CountQuery specifies filter and optional grouping for exact distinct order/refund counting.
type CountQuery struct {
	StartDate        string
	EndDate          string
	Stage            string
	Channels         []string
	Modules          []string
	IPs              []string
	Categories       []string
	CleanMode        bool
	RevenueTimeBasis string
	GroupBy          string // "" (total) | "date" | "channel" | "module" | "ip" | "category"
}

// DwsRepository abstracts DWD reads and atomic DWS writes for DwsRebuilder.
type DwsRepository interface {
	// ResolveRelatedBizDates discovers additional biz_dates impacted when rebuilding dates
	// (e.g., orders whose batch_completed_at/profit_date falls in dates, existing DWS rows with
	// profit_date in dates, and descendant refunds of orders touched by dates).
	ResolveRelatedBizDates(ctx context.Context, channel string, dates []string, timeBasis string) ([]string, error)
	LoadOrdersForDates(ctx context.Context, channel string, startDate, endDate, timeBasis string) ([]FactOrderSnapshot, error)
	LoadRefundsForDates(ctx context.Context, channel string, startDate, endDate string) ([]FactRefundSnapshot, error)
	LoadSkuUnitCosts(ctx context.Context, channel string) (map[SkuCostKey]decimal.Decimal, error)
	ReplaceDwsForDates(ctx context.Context, channel string, dates []string, rows []DwsRow) error
}

// DrawOrderCount holds exact distinct paid and repurchase order counts for draw modules.
type DrawOrderCount struct {
	PaidOrders       int
	RepurchaseOrders int
}

// PresaleOrderCount holds exact distinct paid and confirmed order counts for orders containing presale lines.
type PresaleOrderCount struct {
	PaidOrders      int
	ConfirmedOrders int
}

// Repository abstracts read queries required by Engine.
type Repository interface {
	ListDwsRows(ctx context.Context, q DwsQuery) ([]DwsRow, error)
	ListOfficialDrawWaitingRows(ctx context.Context, q DwsQuery) ([]DwsRow, error)
	CountPaidOrders(ctx context.Context, q CountQuery) (map[string]int, error)
	CountRefundOrders(ctx context.Context, q CountQuery) (map[string]int, error)
	CountDrawOrders(ctx context.Context, q CountQuery) (map[string]DrawOrderCount, error)
	CountPresaleOrders(ctx context.Context, q CountQuery) (PresaleOrderCount, error)
	CountEventOrders(ctx context.Context, q CountQuery) (map[string]EventOrderStats, error)
	ListInventorySnapshots(ctx context.Context, q InventoryQuery) ([]InventorySnapshotRow, error)
	ListRefundAnalysisRows(ctx context.Context, q DwsQuery) ([]RefundAnalysisFactRow, error)
	ListMonthlyTargets(ctx context.Context, fromMonth, toMonth string, channels []string) ([]MonthlyTargetRow, error)
	ListMonthlySettlements(ctx context.Context, fromMonth, toMonth string, channels []string) ([]MonthlySettlementRow, error)
	GetFilterOptions(ctx context.Context, allowedChannels []string) (*FiltersOut, error)
}
