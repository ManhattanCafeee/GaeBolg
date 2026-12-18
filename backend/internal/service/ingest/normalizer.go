package ingest

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/client/xhs"
	"github.com/shopspring/decimal"
)

const (
	ModuleXHSSpot    = "小红书现货商城"
	ModuleXHSPresale = "小红书预售商城"
	ModuleXHSOther   = "小红书其他"
)

var (
	dec100   = decimal.NewFromInt(100)
	shanghai = loadShanghaiLocation()
)

func loadShanghaiLocation() *time.Location {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return time.FixedZone("CST", 8*3600)
	}
	return loc
}

// NormalizerConfig controls configurable upstream unit conversions.
type NormalizerConfig struct {
	RefundAmountUnit string // "yuan" or "cent"
	Location         *time.Location
}

func (c NormalizerConfig) loc() *time.Location {
	if c.Location != nil {
		return c.Location
	}
	return shanghai
}

// CentsToYuan converts integer cents into a 2-decimal yuan amount.
func CentsToYuan(cents int64) decimal.Decimal {
	return decimal.NewFromInt(cents).Div(dec100)
}

// ParseRefundAmount parses a json.Number refund amount honoring unit ("yuan" or "cent").
func ParseRefundAmount(num json.Number, unit string) decimal.Decimal {
	s := strings.TrimSpace(num.String())
	if s == "" || s == "null" {
		return decimal.Zero
	}
	d, err := decimal.NewFromString(s)
	if err != nil {
		return decimal.Zero
	}
	if strings.EqualFold(unit, xhs.AmountUnitCent) {
		return d.Div(dec100)
	}
	return d
}

// NormalizeUnixTime converts an upstream Unix timestamp (auto-detecting ms vs s) into the target location.
func NormalizeUnixTime(v int64, loc *time.Location) *time.Time {
	if v <= 0 {
		return nil
	}
	if loc == nil {
		loc = shanghai
	}
	var t time.Time
	if v >= 1e12 {
		t = time.UnixMilli(v).In(loc)
	} else {
		t = time.Unix(v, 0).In(loc)
	}
	return &t
}

// MapXHSModule maps Xiaohongshu packageType to a default business module name.
func MapXHSModule(packageType int) string {
	switch packageType {
	case xhs.PackageTypeNormal:
		return ModuleXHSSpot
	case xhs.PackageTypeDepositPre, xhs.PackageTypeFullPresale:
		return ModuleXHSPresale
	default:
		return ModuleXHSOther
	}
}

// ClassifyDelayBand bins (applyTime - payTime) into 4 prototype bands:
//
//	0: <= 30m, 1: 30m-1h, 2: 1h-24h, 3: > 24h; returns -1 if either timestamp is missing.
func ClassifyDelayBand(payTime, applyTime *time.Time) int8 {
	if payTime == nil || applyTime == nil {
		return -1
	}
	delta := applyTime.Sub(*payTime)
	switch {
	case delta <= 30*time.Minute:
		return 0
	case delta <= time.Hour:
		return 1
	case delta <= 24*time.Hour:
		return 2
	default:
		return 3
	}
}

// DetermineRefundStage classifies whether a refund occurred before or after order receipt confirmation.
func DetermineRefundStage(confirmTime, applyTime *time.Time) string {
	if confirmTime == nil {
		return StageBefore
	}
	if applyTime != nil && applyTime.Before(*confirmTime) {
		return StageBefore
	}
	return StageAfter
}

// FallbackSentinelTime returns a deterministic non-zero timestamp (Unix epoch in loc) valid in MySQL 8.4 DATETIME(3).
func FallbackSentinelTime(loc *time.Location) time.Time {
	if loc == nil {
		loc = shanghai
	}
	return time.Unix(0, 0).In(loc)
}

// IsSentinelTime reports whether t is zero or the Unix-epoch fallback sentinel.
func IsSentinelTime(t time.Time) bool {
	return t.IsZero() || t.Unix() == 0
}

// NormalizeXHSOrder converts a Xiaohongshu order.getOrderDetail payload into RawOrderDetail.
func NormalizeXHSOrder(sellerID string, detail *xhs.GetOrderDetailResp, raw json.RawMessage, cfg NormalizerConfig) *RawOrderDetail {
	loc := cfg.loc()

	orderTimePtr := NormalizeUnixTime(detail.CreatedTime, loc)
	payTime := NormalizeUnixTime(detail.PaidTime, loc)
	deliveryTime := NormalizeUnixTime(detail.DeliveryTime, loc)
	confirmTime := NormalizeUnixTime(detail.FinishTime, loc)
	cancelTime := NormalizeUnixTime(detail.CancelTime, loc)
	extUpdatedPtr := NormalizeUnixTime(detail.UpdateTime, loc)

	// Guard against zero time.Time{} which MySQL 8.4 strict mode rejects for DATETIME(3) NOT NULL columns.
	// Uses deterministic Unix-epoch sentinel when all upstream timestamps are absent so re-syncs remain idempotent.
	var orderTime time.Time
	switch {
	case orderTimePtr != nil:
		orderTime = *orderTimePtr
	case payTime != nil:
		orderTime = *payTime
	case extUpdatedPtr != nil:
		orderTime = *extUpdatedPtr
	default:
		orderTime = FallbackSentinelTime(loc)
	}
	extUpdated := orderTime
	if extUpdatedPtr != nil {
		extUpdated = *extUpdatedPtr
	}

	totalPay := CentsToYuan(detail.TotalPayAmount)
	shipping := CentsToYuan(detail.TotalShippingFree)
	goods := totalPay.Sub(shipping)
	if goods.IsNegative() {
		goods = decimal.Zero
	}

	isPaid := payTime != nil
	isConfirmed := confirmTime != nil
	stage := StageBefore
	if isConfirmed {
		stage = StageAfter
	}

	extOrderID := detail.PackageID
	if extOrderID == "" {
		extOrderID = detail.OrderID
	}
	packageType := detail.PackageType
	if packageType == 0 && detail.OrderType != 0 {
		packageType = detail.OrderType
	}
	orderStatus := detail.PackageStatus
	if orderStatus == 0 {
		orderStatus = detail.OrderStatus
	}
	afterSaleStatus := detail.PackageAfterSalesStatus
	if afterSaleStatus == 0 {
		afterSaleStatus = detail.OrderAfterSalesStatus
	}

	var items []NormalizedOrderItem
	for _, it := range detail.ItemList {
		if len(it.SkuList) > 0 {
			for _, sku := range it.SkuList {
				itemID := sku.ItemID
				if itemID == "" {
					itemID = it.ItemID
				}
				name := sku.ItemName
				if name == "" {
					name = it.ItemName
				}
				erp := sku.ErpCode
				if erp == "" {
					erp = it.ErpCode
				}
				qty := sku.Quantity
				if qty <= 0 {
					qty = it.ItemQuantity
				}
				unitPrice := CentsToYuan(sku.PricePerSku)
				linePaid := CentsToYuan(sku.PaidAmountPerSku).Mul(decimal.NewFromInt(int64(qty)))
				items = append(items, NormalizedOrderItem{
					Channel:     ChannelXHS,
					ExtOrderID:  extOrderID,
					ExtItemID:   itemID,
					ExtSkuCode:  sku.SkuCode,
					ErpCode:     erp,
					ProductName: name,
					IP:          DefaultDimUnknown,
					Category:    DefaultDimUnknown,
					Quantity:    qty,
					UnitPrice:   unitPrice,
					PaidAmount:  linePaid,
				})
			}
		} else {
			linePaid := CentsToYuan(it.TotalPaidAmount)
			unitPrice := decimal.Zero
			if it.ItemQuantity > 0 {
				unitPrice = linePaid.Div(decimal.NewFromInt(int64(it.ItemQuantity))).Round(2)
			}
			items = append(items, NormalizedOrderItem{
				Channel:     ChannelXHS,
				ExtOrderID:  extOrderID,
				ExtItemID:   it.ItemID,
				ExtSkuCode:  "",
				ErpCode:     it.ErpCode,
				ProductName: it.ItemName,
				IP:          DefaultDimUnknown,
				Category:    DefaultDimUnknown,
				Quantity:    it.ItemQuantity,
				UnitPrice:   unitPrice,
				PaidAmount:  linePaid,
			})
		}
	}

	// Live order.getOrderDetail returns a top-level skuList (with skuDetailList pricing) instead of itemList.
	if len(items) == 0 {
		for _, group := range detail.SkuList {
			if len(group.SkuDetailList) > 0 {
				for _, sku := range group.SkuDetailList {
					itemID := sku.ItemID
					if itemID == "" {
						itemID = group.ItemID
					}
					name := sku.SkuName
					if name == "" {
						name = sku.ItemName
					}
					if name == "" {
						name = group.SkuName
					}
					if name == "" {
						name = group.ItemName
					}
					skuCode := sku.SkuCode
					if skuCode == "" {
						skuCode = sku.SCSkuCode
					}
					if skuCode == "" {
						skuCode = sku.SkuID
					}
					if skuCode == "" {
						skuCode = group.SkuID
					}
					qty := sku.Quantity
					if qty <= 0 {
						qty = group.Quantity
					}
					if qty <= 0 {
						qty = 1
					}
					unitPrice := CentsToYuan(sku.PricePerSku)
					linePaid := CentsToYuan(sku.PaidAmountPerSku).Mul(decimal.NewFromInt(int64(qty)))
					items = append(items, NormalizedOrderItem{
						Channel:     ChannelXHS,
						ExtOrderID:  extOrderID,
						ExtItemID:   itemID,
						ExtSkuCode:  skuCode,
						ErpCode:     sku.ErpCode,
						ProductName: name,
						IP:          DefaultDimUnknown,
						Category:    DefaultDimUnknown,
						Quantity:    qty,
						UnitPrice:   unitPrice,
						PaidAmount:  linePaid,
					})
				}
				continue
			}
			qty := group.Quantity
			if qty <= 0 {
				qty = 1
			}
			linePaid := CentsToYuan(group.TotalPaidAmount)
			unitPrice := linePaid.Div(decimal.NewFromInt(int64(qty))).Round(2)
			name := group.SkuName
			if name == "" {
				name = group.ItemName
			}
			items = append(items, NormalizedOrderItem{
				Channel:     ChannelXHS,
				ExtOrderID:  extOrderID,
				ExtItemID:   group.ItemID,
				ExtSkuCode:  group.SkuID,
				ErpCode:     "",
				ProductName: name,
				IP:          DefaultDimUnknown,
				Category:    DefaultDimUnknown,
				Quantity:    qty,
				UnitPrice:   unitPrice,
				PaidAmount:  linePaid,
			})
		}
	}

	return &RawOrderDetail{
		Order: NormalizedOrder{
			Channel:         ChannelXHS,
			SellerID:        sellerID,
			ExtOrderID:      extOrderID,
			OriginalOrderID: detail.OriginalPackageID,
			PackageType:     packageType,
			Module:          MapXHSModule(packageType),
			OrderStatus:     orderStatus,
			AfterSaleStatus: afterSaleStatus,
			OrderTime:       orderTime,
			PayTime:         payTime,
			DeliveryTime:    deliveryTime,
			ConfirmTime:     confirmTime,
			CancelTime:      cancelTime,
			ExtUpdatedAt:    extUpdated,
			GoodsAmount:     goods,
			ShippingFee:     shipping,
			TotalPayAmount:  totalPay,
			IsPaid:          isPaid,
			IsConfirmed:     isConfirmed,
			Stage:           stage,
			RawJSON:         raw,
			Items:           items,
		},
	}
}

// NormalizeXHSRefund converts a Xiaohongshu afterSale.getAfterSaleDetail payload into RawRefundDetail.
func NormalizeXHSRefund(sellerID string, detail *xhs.AfterSaleDetailResp, raw json.RawMessage, cfg NormalizerConfig) *RawRefundDetail {
	loc := cfg.loc()

	applyTime := NormalizeUnixTime(detail.CreatedAt, loc)
	refundFinishTime := NormalizeUnixTime(detail.RefundTime, loc)
	extUpdatedPtr := NormalizeUnixTime(detail.UpdatedAt, loc)
	var extUpdated time.Time
	switch {
	case extUpdatedPtr != nil:
		extUpdated = *extUpdatedPtr
	case refundFinishTime != nil:
		extUpdated = *refundFinishTime
	case applyTime != nil:
		extUpdated = *applyTime
	default:
		extUpdated = FallbackSentinelTime(loc)
	}

	isRefunded := detail.Refunded || detail.RefundStatus == xhs.RefundStatusSuccess
	refundFee := ParseRefundAmount(detail.RefundFee, cfg.RefundAmountUnit)
	expectedAmt := ParseRefundAmount(detail.ExpectedRefundAmount, cfg.RefundAmountUnit)
	if expectedAmt.IsZero() {
		expectedAmt = ParseRefundAmount(detail.ExpectRefundFee, cfg.RefundAmountUnit)
	}

	var items []NormalizedRefundItem
	skuSum := decimal.Zero
	for _, s := range detail.Skus {
		amt := ParseRefundAmount(s.ReturnPrice, cfg.RefundAmountUnit)
		skuSum = skuSum.Add(amt)
		items = append(items, NormalizedRefundItem{
			Channel:      ChannelXHS,
			ExtRefundID:  detail.ReturnsID,
			ExtOrderID:   detail.OrderID,
			ExtItemID:    s.ItemID,
			ExtSkuCode:   s.SkuCode,
			ProductName:  s.ItemName,
			IP:           DefaultDimUnknown,
			Category:     DefaultDimUnknown,
			AppliedQty:   s.AppliedCount,
			RefundedQty:  s.RefundedCount,
			RefundAmount: amt,
		})
	}

	expressRefunded := bool(detail.ReturnExpressRefunded)

	stdReason, _ := FallbackClassifyRefundReason(detail.Reason)

	goodsRefund := refundFee
	if goodsRefund.IsZero() && skuSum.IsPositive() && isRefunded {
		goodsRefund = skuSum
	}

	return &RawRefundDetail{
		Refund: NormalizedRefund{
			Channel:             ChannelXHS,
			SellerID:            sellerID,
			ExtRefundID:         detail.ReturnsID,
			ExtOrderID:          detail.OrderID,
			ReturnType:          int(detail.ReturnType),
			AfterSaleStatus:     detail.Status,
			RefundStatus:        detail.RefundStatus,
			IsRefunded:          isRefunded,
			ApplyTime:           applyTime,
			RefundFinishTime:    refundFinishTime,
			ExtUpdatedAt:        extUpdated,
			RefundGoodsAmount:   goodsRefund,
			RefundFreightAmount: decimal.Zero,
			Stage:               StageBefore,
			DelayBand:           -1,
			ExtReasonID:         string(detail.ReasonID),
			ExtReasonText:       detail.Reason,
			StdReason:           stdReason,
			RawJSON:             raw,
			Items:               items,
		},
		ReturnExpressRefunded:  expressRefunded,
		ExpectedRefundAmount:   expectedAmt,
		RawRefundTotalReported: refundFee,
	}
}

// EnrichOrderWithMappings applies SKU dimension mappings (IP, category, optional module override, unit cost).
func EnrichOrderWithMappings(order *NormalizedOrder, dims map[SkuLookupKey]SkuDim) {
	if order == nil || len(dims) == 0 {
		return
	}
	for i := range order.Items {
		item := &order.Items[i]
		if dim, ok := lookupSkuDim(dims, item.ExtItemID, item.ExtSkuCode); ok {
			if dim.IP != "" {
				item.IP = dim.IP
			}
			if dim.Category != "" {
				item.Category = dim.Category
			}
			if dim.UnitCost != nil {
				cp := *dim.UnitCost
				item.UnitCostSnapshot = &cp
			}
			if dim.ModuleOverride != "" {
				order.Module = dim.ModuleOverride
			}
		}
	}
}

// EnrichRefund applies order timestamps (stage, delay_band, freight stripping), SKU dims, and reason mapping.
func EnrichRefund(raw *RawRefundDetail, orderTimes *OrderTimes, dims map[SkuLookupKey]SkuDim, reasonDim *RefundReasonDim) {
	if raw == nil {
		return
	}
	r := &raw.Refund

	// 1. Apply order-dependent stage, delay band, and freight stripping.
	if orderTimes != nil {
		r.Stage = DetermineRefundStage(orderTimes.ConfirmTime, r.ApplyTime)
		r.DelayBand = ClassifyDelayBand(orderTimes.PayTime, r.ApplyTime)
	}
	skuSum := decimal.Zero
	for _, it := range r.Items {
		skuSum = skuSum.Add(it.RefundAmount)
	}
	if raw.RawRefundTotalReported.IsPositive() {
		if raw.ReturnExpressRefunded && skuSum.IsPositive() && raw.RawRefundTotalReported.GreaterThan(skuSum) {
			r.RefundGoodsAmount = skuSum
			r.RefundFreightAmount = raw.RawRefundTotalReported.Sub(skuSum)
		} else if raw.ReturnExpressRefunded && orderTimes != nil && orderTimes.ShippingFee.IsPositive() &&
			raw.RawRefundTotalReported.GreaterThan(orderTimes.ShippingFee) && skuSum.IsZero() {
			r.RefundFreightAmount = orderTimes.ShippingFee
			r.RefundGoodsAmount = raw.RawRefundTotalReported.Sub(orderTimes.ShippingFee)
		} else {
			r.RefundGoodsAmount = raw.RawRefundTotalReported
			r.RefundFreightAmount = decimal.Zero
		}
	}

	// 2. Apply SKU dimension mappings.
	for i := range r.Items {
		item := &r.Items[i]
		if dim, ok := lookupSkuDim(dims, item.ExtItemID, item.ExtSkuCode); ok {
			if dim.IP != "" {
				item.IP = dim.IP
			}
			if dim.Category != "" {
				item.Category = dim.Category
			}
		}
	}

	// 3. Apply explicit refund reason table mapping if present.
	if reasonDim != nil && reasonDim.StdReason != "" {
		r.StdReason = reasonDim.StdReason
	}
}

func lookupSkuDim(dims map[SkuLookupKey]SkuDim, itemID, skuCode string) (SkuDim, bool) {
	if d, ok := dims[SkuLookupKey{ExtItemID: itemID, ExtSkuCode: skuCode}]; ok {
		return d, true
	}
	if skuCode != "" {
		if d, ok := dims[SkuLookupKey{ExtItemID: itemID, ExtSkuCode: ""}]; ok {
			return d, true
		}
	}
	return SkuDim{}, false
}
