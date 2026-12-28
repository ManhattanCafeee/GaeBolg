// Package ingest implements channel-agnostic order & after-sale ingestion, window slicing,
// adaptive pagination, field normalization, and checkpointed idempotent syncing.
// It avoids importing internal/db so core ingestion logic is 100% offline unit-testable.
package ingest

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

const (
	ChannelXHS         = "xhs"
	ChannelPrivateSite = "private_site"

	StageBefore = "before"
	StageAfter  = "after"

	DefaultDimUnknown = "未分类"

	// Mini-program draw business modules eligible for drawRepurchaseRate and draw analytics.
	DrawModuleIchiban      = "一番赏"
	DrawModuleBlindbox     = "盲盒机"
	DrawModuleChigu        = "吃谷机"
	DrawModuleMiniIchiban  = "小程序一番赏"
	DrawModuleMiniBlindbox = "小程序盲盒机"
	DrawModuleMiniChigu    = "小程序吃谷机"
	DrawModuleMiniOfficial = "小程序官方抽赏"
	DrawModuleMiniSelfMade = "小程序自制抽赏"
	DefaultPrivateMod      = "小程序商城"
	PrivateModSpot         = "小程序现货"
	PrivateModPresale      = "小程序预售"
	PrivateModMixed        = "小程序预售/现货"

	// Canonical draw settlement kinds (V9.6).
	DrawKindOfficial = "official"
	DrawKindSelfMade = "self_made"

	// Standard 7 refund reason categories matching the revenue dashboard prototype.
	StdReasonDontWant     = "不想要了"
	StdReasonQualityIssue = "商品质量问题"
	StdReasonWrongMissing = "发错货 / 漏发"
	StdReasonLogisticsDmg = "物流破损"
	StdReasonSlowShipping = "发货太慢"
	StdReasonCSNegotiated = "客服协商退款"
	StdReasonOther        = "其他"

	// Sync business types for sync_checkpoints.
	BizOrderInc          = "order_inc"
	BizOrderBackfill     = "order_backfill"
	BizAfterSaleInc      = "after_sale_inc"
	BizAfterSaleBackfill = "after_sale_backfill"
	BizProductCatalog    = "product_catalog"
	BizInventorySnapshot = "inventory_snapshot"
	BizSettlementMonthly = "settlement_monthly"
	BizOrderCPS          = "order_cps"

	StatusOK      = "ok"
	StatusRunning = "running"
	StatusFailed  = "failed"
)

// SyncMode distinguishes created-time backfill (<=24h windows) from updated-time incremental sync (<=30m windows).
type SyncMode int

const (
	SyncModeBackfill    SyncMode = 1 // timeType=1 (created time)
	SyncModeIncremental SyncMode = 2 // timeType=2 (updated time)
)

// SkuLookupKey uniquely identifies a SKU for dimension lookup.
type SkuLookupKey struct {
	ExtItemID  string
	ExtSkuCode string
}

// SkuDim holds mapped business dimensions and optional cost/presale overrides for a SKU.
type SkuDim struct {
	IP             string
	Category       string
	ModuleOverride string
	IsPresale      *bool
	UnitCost       *decimal.Decimal
}

// RefundReasonDim holds a mapped standard refund reason.
type RefundReasonDim struct {
	StdReason      string
	IsControllable bool
}

// OrderItemRef carries lightweight parent order-line identifiers so after-sale normalization
// can resolve missing item_id / product_name from the parent order (e.g., XHS afterSale returns skuId/scSkucode without itemId).
type OrderItemRef struct {
	ExtItemID   string
	ExtSkuCode  string
	Barcode     string
	ProductName string
	IP          string
	Category    string
}

// OrderTimes holds key timestamps, line references, and draw metadata of an existing order needed for
// after-sale normalization, DWS bucket-shift tracking, and draw repurchase recomputation.
type OrderTimes struct {
	OrderTime        time.Time
	PayTime          *time.Time
	ConfirmTime      *time.Time
	BatchCompletedAt *time.Time
	ShippingFee      decimal.Decimal
	Module           string
	BuyerKey         string
	IsPaid           bool
	Items            []OrderItemRef
}

// RefundTimes holds key timestamps of an existing refund needed when tracking DWS date shifts.
type RefundTimes struct {
	RefundFinishTime *time.Time
	ExtUpdatedAt     time.Time
}

// CheckpointRecord tracks the watermark and status for one (channel, seller, biz_type) pipeline.
type CheckpointRecord struct {
	Channel    string
	SellerID   string
	BizType    string
	CursorTime *time.Time
	LastRunAt  *time.Time
	LastStatus string
	LastCount  int
	LastError  string
}

// NormalizedOrder is the channel-agnostic DWD order representation.
type NormalizedOrder struct {
	Channel                  string
	SellerID                 string
	ExtOrderID               string
	OriginalOrderID          string
	PackageType              int
	Module                   string
	OrderStatus              int
	AfterSaleStatus          int
	OrderTime                time.Time
	PayTime                  *time.Time
	DeliveryTime             *time.Time
	ConfirmTime              *time.Time
	CancelTime               *time.Time
	PromiseLastDeliveryTime  *time.Time
	PresaleDeliveryStartTime *time.Time
	PresaleDeliveryEndTime   *time.Time
	ExtUpdatedAt             time.Time
	GoodsAmount              decimal.Decimal
	ShippingFee              decimal.Decimal
	TotalPayAmount           decimal.Decimal
	DepositAmount            decimal.Decimal
	MerchantDiscount         decimal.Decimal
	PlatformDiscount         decimal.Decimal
	MerchantActualReceive    decimal.Decimal
	ChangePriceAmount        decimal.Decimal
	PaymentType              int
	ExpressCompanyCode       string
	ExpressTrackingNo        string
	LogisticsMode            string
	PlanInfoName             string
	IsUnpack                 bool
	PackageCount             int
	ReceiverCountry          string
	ReceiverProvince         string
	ReceiverCity             string
	ReceiverDistrict         string
	CustomerRemark           string
	SellerRemark             string
	SellerRemarkFlag         int
	OpenAddressID            string
	IsPaid                   bool
	IsConfirmed              bool
	IsMixedOrder             bool
	Stage                    string
	BuyerKey                 string
	IsRepurchase             bool
	IsBuyerRepurchase        bool
	RepurchaseExplicit       bool // true when upstream explicitly supplied is_repurchase
	DrawKind                 string
	DrawBatchID              string
	BatchCompletedAt         *time.Time
	RawJSON                  json.RawMessage
	Items                    []NormalizedOrderItem
}

// NormalizedOrderItem is the channel-agnostic DWD order line representation.
type NormalizedOrderItem struct {
	Channel          string
	ExtOrderID       string
	ExtItemID        string
	ExtSkuCode       string
	ErpCode          string
	Barcode          string
	ProductName      string
	SkuSpec          string
	ImageURL         string
	IP               string
	Category         string
	Quantity         int
	RawPrice         decimal.Decimal
	UnitPrice        decimal.Decimal
	PaidAmount       decimal.Decimal
	MerchantDiscount decimal.Decimal
	PlatformDiscount decimal.Decimal
	TaxAmount        decimal.Decimal
	DepositAmount    decimal.Decimal
	IsGift           bool
	IsPresale        bool
	DeliveryMode     string
	UnitCostSnapshot *decimal.Decimal
}

// NormalizedRefund is the channel-agnostic DWD after-sale refund representation.
type NormalizedRefund struct {
	Channel                  string
	SellerID                 string
	ExtRefundID              string
	ExtOrderID               string
	ExchangePackageID        string
	ReturnType               int
	AfterSaleStatus          int
	RefundStatus             int
	IsRefunded               bool
	ApplyTime                *time.Time
	RefundFinishTime         *time.Time
	FillExpressTime          *time.Time
	ExpressSignTime          *time.Time
	AutoReceiveDeadline      *time.Time
	ExtUpdatedAt             time.Time
	RefundGoodsAmount        decimal.Decimal
	RefundFreightAmount      decimal.Decimal
	ReturnExpressRefundable  bool
	ReturnExpressRefunded    bool
	ReceiveAbnormalType      int
	ShipNeeded               bool
	ReturnExpressNo          string
	ReturnExpressCompany     string
	ReturnExpressCompanyCode string
	OpenAddressID            string
	Desc                     string
	Note                     string
	ProofPhotos              json.RawMessage
	Stage                    string
	DelayBand                int8
	ExtReasonID              string
	ExtReasonText            string
	StdReason                string
	RawJSON                  json.RawMessage
	Items                    []NormalizedRefundItem
}

// NormalizedRefundItem is the channel-agnostic DWD refund line representation.
type NormalizedRefundItem struct {
	Channel          string
	ExtRefundID      string
	ExtOrderID       string
	ExtItemID        string
	ExtSkuCode       string
	Barcode          string
	ProductName      string
	ImageURL         string
	IP               string
	Category         string
	UnitPrice        decimal.Decimal
	BoughtQty        int
	AppliedQty       int
	RefundedQty      int
	RefundAmount     decimal.Decimal
	ExchangeItemID   string
	ExchangeItemName string
	ExchangeSkuCode  string
	ExchangeBarcode  string
}

// RawOrderDetail is returned by ChannelConnector before enrichment with DB dimension mappings.
type RawOrderDetail struct {
	Order NormalizedOrder
}

// RawRefundDetail is returned by ChannelConnector before enrichment with order times and mappings.
type RawRefundDetail struct {
	Refund                 NormalizedRefund
	ReturnExpressRefunded  bool
	ExpectedRefundAmount   decimal.Decimal
	RawRefundTotalReported decimal.Decimal
}

// ChannelConnector defines the multi-channel ingestion contract (Xiaohongshu in Phase 1, enterprise private site in Phase 2).
type ChannelConnector interface {
	Channel() string
	// FetchOrderIDs returns deduplicated external order IDs within [start, end].
	// hitCap=true signals that the upstream pagination limit (e.g., 10,000 rows / 100 pages) was reached and the caller should bisect the window.
	FetchOrderIDs(ctx context.Context, sellerID string, start, end time.Time, mode SyncMode) (ids []string, hitCap bool, err error)
	FetchOrderDetail(ctx context.Context, sellerID, extOrderID string) (*RawOrderDetail, error)
	FetchAfterSaleIDs(ctx context.Context, sellerID string, start, end time.Time, mode SyncMode) (ids []string, hitCap bool, err error)
	FetchAfterSaleDetail(ctx context.Context, sellerID, extRefundID string) (*RawRefundDetail, error)
}

// Repository abstracts DWD persistence, dimension lookup, and checkpoint storage.
type Repository interface {
	GetCheckpoint(ctx context.Context, channel, sellerID, bizType string) (*CheckpointRecord, error)
	SaveCheckpoint(ctx context.Context, cp *CheckpointRecord) error
	UpsertOrderWithItems(ctx context.Context, order *NormalizedOrder) error
	UpsertRefundWithItems(ctx context.Context, refund *NormalizedRefund) error
	FindOrderTimesByExtID(ctx context.Context, channel, extOrderID string) (*OrderTimes, bool, error)
	FindRefundTimesByExtID(ctx context.Context, channel, extRefundID string) (*RefundTimes, bool, error)
	LookupSkuMappings(ctx context.Context, channel string, keys []SkuLookupKey) (map[SkuLookupKey]SkuDim, error)
	LookupRefundReasonMapping(ctx context.Context, channel, extReasonID string) (*RefundReasonDim, error)
	// RecomputeBuyerDrawRepurchase recalculates is_repurchase for all paid draw-module orders of (channel, buyerKey)
	// in chronological (DATETIME(3)-truncated pivot, ext_order_id) order while preserving orders whose raw_json
	// explicitly specifies a non-null boolean is_repurchase. Returns YYYY-MM-DD dates of any rows whose flag changed.
	RecomputeBuyerDrawRepurchase(ctx context.Context, channel, buyerKey string) ([]string, error)
}

// DrawModuleList returns the canonical list of draw-game modules eligible for drawRepurchaseRate.
var DrawModuleList = []string{
	DrawModuleIchiban, DrawModuleBlindbox, DrawModuleChigu,
	DrawModuleMiniIchiban, DrawModuleMiniBlindbox, DrawModuleMiniChigu,
	DrawModuleMiniOfficial, DrawModuleMiniSelfMade,
}

// IsDrawModule reports whether module is one of the mini-program draw modules (exact match with SQL IN).
func IsDrawModule(module string) bool {
	switch module {
	case DrawModuleIchiban, DrawModuleBlindbox, DrawModuleChigu,
		DrawModuleMiniIchiban, DrawModuleMiniBlindbox, DrawModuleMiniChigu,
		DrawModuleMiniOfficial, DrawModuleMiniSelfMade:
		return true
	default:
		return false
	}
}

// InferDrawKindFromModule infers canonical draw kind ("official" or "self_made") from a draw module name.
func InferDrawKindFromModule(module string) string {
	if !IsDrawModule(module) {
		return ""
	}
	if strings.Contains(module, "官方") {
		return DrawKindOfficial
	}
	return DrawKindSelfMade
}

// IsPresaleModule reports whether module denotes a pure-presale or mixed presale/spot module.
func IsPresaleModule(module string) bool {
	return strings.Contains(module, "预售")
}

// IsMixedModule reports whether module denotes a mixed presale/spot module.
func IsMixedModule(module string) bool {
	return strings.Contains(module, "/") || strings.Contains(module, "混合")
}

// NormalizeDrawKind maps upstream draw kind variants into canonical "official" or "self_made" (or "").
func NormalizeDrawKind(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "official", "官方赏":
		return DrawKindOfficial
	case "self_made", "self-made", "selfmade", "自制赏":
		return DrawKindSelfMade
	default:
		return ""
	}
}

// ExplicitRawRepurchase inspects raw_json for an explicit non-null boolean "is_repurchase" field.
func ExplicitRawRepurchase(raw json.RawMessage) (val bool, explicit bool) {
	if len(raw) == 0 {
		return false, false
	}
	var obj struct {
		IsRepurchase *bool `json:"is_repurchase"`
	}
	if err := json.Unmarshal(raw, &obj); err != nil || obj.IsRepurchase == nil {
		return false, false
	}
	return *obj.IsRepurchase, true
}

// FallbackClassifyRefundReason maps an unmapped upstream refund reason text into one of the 7 standard categories.
func FallbackClassifyRefundReason(reasonText string) (stdReason string, isControllable bool) {
	t := strings.TrimSpace(reasonText)
	switch {
	case containsAny(t, "质量", "瑕疵", "坏了", "故障", "做工", "缺件", "掉漆", "官瑕", "功能"):
		return StdReasonQualityIssue, true
	case containsAny(t, "破损", "压坏", "碎", "快递损坏", "物流损坏", "包装破"):
		return StdReasonLogisticsDmg, true
	case containsAny(t, "发错", "错发", "漏发", "少件", "少发", "货不对板", "不一致"):
		return StdReasonWrongMissing, true
	case containsAny(t, "发货慢", "发货时间太长", "发货太长", "发货时间长", "未按约定时间发货", "延迟发货", "超时发货", "太慢", "催发货"):
		return StdReasonSlowShipping, false
	case containsAny(t, "协商", "客服", "补差价", "退差价"):
		return StdReasonCSNegotiated, false
	case containsAny(t, "不想要", "拍错", "多拍", "不喜欢", "买错", "七天无理由", "7天无理由", "重拍", "地址错", "买多"):
		return StdReasonDontWant, false
	default:
		return StdReasonOther, false
	}
}

func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}
