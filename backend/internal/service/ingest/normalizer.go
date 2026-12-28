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
	ModuleXHSMixed   = "小红书预售/现货混合商城"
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

// MapXHSModule maps Xiaohongshu packageType/orderType to a default business module name.
// Live XHS full-presale / delayed-delivery presale orders carry orderType=4 alongside presaleDeliveryStartTime.
func MapXHSModule(packageType int) string {
	switch packageType {
	case xhs.PackageTypeNormal:
		return ModuleXHSSpot
	case xhs.PackageTypeDepositPre, xhs.PackageTypeFullPresale, xhs.PackageTypeDelayDelivery:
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

// IsPresaleDeliveryMode reports whether an upstream SKU deliveryMode explicitly indicates presale.
func IsPresaleDeliveryMode(mode string) bool {
	m := strings.ToLower(strings.TrimSpace(mode))
	if m == "" {
		return false
	}
	return strings.Contains(m, "presale") || strings.Contains(m, "pre_sale") || strings.Contains(m, "预售")
}

// IsSpotDeliveryMode reports whether an upstream SKU deliveryMode explicitly indicates spot/in-stock fulfillment.
func IsSpotDeliveryMode(mode string) bool {
	m := strings.ToLower(strings.TrimSpace(mode))
	switch m {
	case "spot", "normal", "in_stock", "instock", "regular", "现货":
		return true
	default:
		return strings.Contains(m, "spot") || strings.Contains(m, "现货")
	}
}

// resolveXHSLinePresale resolves line-level presale status while allowing explicit line-level spot
// deliveryMode or per-SKU deposit differentiation to override order-level presale hints.
func resolveXHSLinePresale(delivMode string, lineDeposit decimal.Decimal, orderLevelPresale, lineDepositDifferentiates bool) bool {
	if lineDeposit.IsPositive() || IsPresaleDeliveryMode(delivMode) {
		return true
	}
	if IsSpotDeliveryMode(delivMode) {
		return false
	}
	if lineDepositDifferentiates {
		return false
	}
	return orderLevelPresale
}

// NormalizeXHSOrder converts a Xiaohongshu order.getOrderDetail payload into RawOrderDetail.
func NormalizeXHSOrder(sellerID string, detail *xhs.GetOrderDetailResp, raw json.RawMessage, cfg NormalizerConfig) *RawOrderDetail {
	loc := cfg.loc()

	orderTimePtr := NormalizeUnixTime(detail.CreatedTime, loc)
	payTime := NormalizeUnixTime(detail.PaidTime, loc)
	deliveryTime := NormalizeUnixTime(detail.DeliveryTime, loc)
	confirmTime := NormalizeUnixTime(detail.FinishTime, loc)
	cancelTime := NormalizeUnixTime(detail.CancelTime, loc)
	promiseLastDeliveryTime := NormalizeUnixTime(detail.PromiseLastDeliveryTime, loc)
	presaleDeliveryStartTime := NormalizeUnixTime(detail.PresaleDeliveryStartTime, loc)
	presaleDeliveryEndTime := NormalizeUnixTime(detail.PresaleDeliveryEndTime, loc)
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
	depositAmt := CentsToYuan(detail.TotalDepositAmount)
	merchantDisc := CentsToYuan(detail.TotalMerchantDiscount)
	platformDisc := CentsToYuan(detail.TotalRedDiscount)
	merchantActual := CentsToYuan(detail.MerchantActualReceiveAmount)
	changePrice := CentsToYuan(detail.TotalChangePriceAmount)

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
	originalOrderID := detail.OriginalPackageID
	if originalOrderID == "" {
		originalOrderID = detail.OriginalOrderID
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
	orderLevelPresale := packageType == xhs.PackageTypeDepositPre ||
		packageType == xhs.PackageTypeFullPresale ||
		packageType == xhs.PackageTypeDelayDelivery ||
		presaleDeliveryStartTime != nil ||
		depositAmt.IsPositive()

	// If the order is not explicitly a full-presale package and some SKUs carry per-SKU deposits while
	// others have zero deposit, let per-SKU deposits differentiate presale vs spot lines instead of
	// propagating header-level deposit/presale hints onto every line.
	hasLineDepositPos, hasLineDepositZero := false, false
	for _, it := range detail.ItemList {
		for _, sku := range it.SkuList {
			if sku.DepositAmountPerSku > 0 {
				hasLineDepositPos = true
			} else {
				hasLineDepositZero = true
			}
		}
	}
	for _, g := range detail.SkuList {
		if len(g.SkuDetailList) > 0 {
			for _, sku := range g.SkuDetailList {
				if sku.DepositAmountPerSku > 0 {
					hasLineDepositPos = true
				} else {
					hasLineDepositZero = true
				}
			}
		} else {
			if g.TotalDepositAmount > 0 {
				hasLineDepositPos = true
			} else {
				hasLineDepositZero = true
			}
		}
	}
	lineDepositDifferentiates := packageType != xhs.PackageTypeFullPresale && hasLineDepositPos && hasLineDepositZero

	expressNo := strings.TrimSpace(detail.ExpressTrackingNo)
	expressCode := strings.TrimSpace(detail.ExpressCompanyCode)
	if expressNo == "" && len(detail.SimpleDeliveryPackageList) > 0 {
		expressNo = strings.TrimSpace(detail.SimpleDeliveryPackageList[0].ExpressTrackingNo)
		if expressCode == "" {
			expressCode = strings.TrimSpace(detail.SimpleDeliveryPackageList[0].ExpressCompanyCode)
		}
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
				qtyDec := decimal.NewFromInt(int64(qty))
				unitPrice := CentsToYuan(sku.PricePerSku)
				rawPrice := CentsToYuan(sku.RawPricePerSku)
				linePaid := CentsToYuan(sku.PaidAmountPerSku).Mul(qtyDec)
				lineMerchDisc := CentsToYuan(sku.MerchantDiscountPerSku).Mul(qtyDec)
				linePlatDisc := CentsToYuan(sku.RedDiscountPerSku).Mul(qtyDec)
				lineTax := CentsToYuan(sku.TaxPerSku).Mul(qtyDec)
				lineDeposit := CentsToYuan(sku.DepositAmountPerSku).Mul(qtyDec)
				linePresale := resolveXHSLinePresale("", lineDeposit, orderLevelPresale, lineDepositDifferentiates)
				items = append(items, NormalizedOrderItem{
					Channel:          ChannelXHS,
					ExtOrderID:       extOrderID,
					ExtItemID:        itemID,
					ExtSkuCode:       sku.SkuCode,
					ErpCode:          erp,
					Barcode:          sku.Barcode,
					ProductName:      name,
					SkuSpec:          it.ItemSpec,
					ImageURL:         it.ItemImage,
					IP:               DefaultDimUnknown,
					Category:         DefaultDimUnknown,
					Quantity:         qty,
					RawPrice:         rawPrice,
					UnitPrice:        unitPrice,
					PaidAmount:       linePaid,
					MerchantDiscount: lineMerchDisc,
					PlatformDiscount: linePlatDisc,
					TaxAmount:        lineTax,
					DepositAmount:    lineDeposit,
					IsGift:           int(it.ItemTag) == 1,
					IsPresale:        linePresale,
				})
			}
		} else {
			linePaid := CentsToYuan(it.TotalPaidAmount)
			unitPrice := decimal.Zero
			if it.ItemQuantity > 0 {
				unitPrice = linePaid.Div(decimal.NewFromInt(int64(it.ItemQuantity))).Round(2)
			}
			items = append(items, NormalizedOrderItem{
				Channel:          ChannelXHS,
				ExtOrderID:       extOrderID,
				ExtItemID:        it.ItemID,
				ExtSkuCode:       "",
				ErpCode:          it.ErpCode,
				ProductName:      it.ItemName,
				SkuSpec:          it.ItemSpec,
				ImageURL:         it.ItemImage,
				IP:               DefaultDimUnknown,
				Category:         DefaultDimUnknown,
				Quantity:         it.ItemQuantity,
				UnitPrice:        unitPrice,
				PaidAmount:       linePaid,
				MerchantDiscount: CentsToYuan(it.TotalMerchantDiscount),
				PlatformDiscount: CentsToYuan(it.TotalRedDiscount),
				TaxAmount:        CentsToYuan(it.TotalTaxAmount),
				IsGift:           int(it.ItemTag) == 1,
				IsPresale:        orderLevelPresale,
			})
		}
	}

	// Live order.getOrderDetail returns a top-level skuList (with skuDetailList pricing) instead of itemList.
	if len(items) == 0 {
		for _, group := range detail.SkuList {
			delivMode := strings.TrimSpace(string(group.DeliveryMode))
			groupGift := int(group.SkuTag) == 1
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
					erp := sku.ErpCode
					if erp == "" {
						erp = group.ErpCode
					}
					barcode := sku.Barcode
					if barcode == "" {
						barcode = group.Barcode
					}
					qty := sku.Quantity
					if qty <= 0 {
						qty = group.Quantity
					}
					if qty <= 0 {
						qty = 1
					}
					qtyDec := decimal.NewFromInt(int64(qty))
					unitPrice := CentsToYuan(sku.PricePerSku)
					rawPrice := CentsToYuan(sku.RawPricePerSku)
					linePaid := CentsToYuan(sku.PaidAmountPerSku).Mul(qtyDec)
					lineMerchDisc := CentsToYuan(sku.MerchantDiscountPerSku).Mul(qtyDec)
					linePlatDisc := CentsToYuan(sku.RedDiscountPerSku).Mul(qtyDec)
					lineTax := CentsToYuan(sku.TaxPerSku).Mul(qtyDec)
					lineDeposit := CentsToYuan(sku.DepositAmountPerSku).Mul(qtyDec)
					linePresale := resolveXHSLinePresale(delivMode, lineDeposit, orderLevelPresale, lineDepositDifferentiates)
					items = append(items, NormalizedOrderItem{
						Channel:          ChannelXHS,
						ExtOrderID:       extOrderID,
						ExtItemID:        itemID,
						ExtSkuCode:       skuCode,
						ErpCode:          erp,
						Barcode:          barcode,
						ProductName:      name,
						SkuSpec:          group.SkuSpec,
						ImageURL:         group.SkuImage,
						IP:               DefaultDimUnknown,
						Category:         DefaultDimUnknown,
						Quantity:         qty,
						RawPrice:         rawPrice,
						UnitPrice:        unitPrice,
						PaidAmount:       linePaid,
						MerchantDiscount: lineMerchDisc,
						PlatformDiscount: linePlatDisc,
						TaxAmount:        lineTax,
						DepositAmount:    lineDeposit,
						IsGift:           groupGift,
						IsPresale:        linePresale,
						DeliveryMode:     delivMode,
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
			lineDeposit := CentsToYuan(group.TotalDepositAmount)
			linePresale := resolveXHSLinePresale(delivMode, lineDeposit, orderLevelPresale, lineDepositDifferentiates)
			items = append(items, NormalizedOrderItem{
				Channel:          ChannelXHS,
				ExtOrderID:       extOrderID,
				ExtItemID:        group.ItemID,
				ExtSkuCode:       group.SkuID,
				ErpCode:          group.ErpCode,
				Barcode:          group.Barcode,
				ProductName:      name,
				SkuSpec:          group.SkuSpec,
				ImageURL:         group.SkuImage,
				IP:               DefaultDimUnknown,
				Category:         DefaultDimUnknown,
				Quantity:         qty,
				RawPrice:         CentsToYuan(group.RawPrice),
				UnitPrice:        unitPrice,
				PaidAmount:       linePaid,
				MerchantDiscount: CentsToYuan(group.TotalMerchantDiscount),
				PlatformDiscount: CentsToYuan(group.TotalRedDiscount),
				TaxAmount:        CentsToYuan(group.TotalTaxAmount),
				DepositAmount:    lineDeposit,
				IsGift:           groupGift,
				IsPresale:        linePresale,
				DeliveryMode:     delivMode,
			})
		}
	}

	module := MapXHSModule(packageType)
	hasPresale, hasSpot := false, false
	for _, it := range items {
		if it.IsPresale {
			hasPresale = true
		} else {
			hasSpot = true
		}
	}
	isMixed := hasPresale && hasSpot
	if isMixed {
		module = ModuleXHSMixed
	} else if hasPresale && !hasSpot && (module == ModuleXHSSpot || module == ModuleXHSOther) {
		module = ModuleXHSPresale
	}

	packageCount := len(detail.SimpleDeliveryPackageList)
	if packageCount == 0 && (deliveryTime != nil || expressNo != "") {
		packageCount = 1
	}

	return &RawOrderDetail{
		Order: NormalizedOrder{
			Channel:                  ChannelXHS,
			SellerID:                 sellerID,
			ExtOrderID:               extOrderID,
			OriginalOrderID:          originalOrderID,
			PackageType:              packageType,
			Module:                   module,
			OrderStatus:              orderStatus,
			AfterSaleStatus:          afterSaleStatus,
			OrderTime:                orderTime,
			PayTime:                  payTime,
			DeliveryTime:             deliveryTime,
			ConfirmTime:              confirmTime,
			CancelTime:               cancelTime,
			PromiseLastDeliveryTime:  promiseLastDeliveryTime,
			PresaleDeliveryStartTime: presaleDeliveryStartTime,
			PresaleDeliveryEndTime:   presaleDeliveryEndTime,
			ExtUpdatedAt:             extUpdated,
			GoodsAmount:              goods,
			ShippingFee:              shipping,
			TotalPayAmount:           totalPay,
			DepositAmount:            depositAmt,
			MerchantDiscount:         merchantDisc,
			PlatformDiscount:         platformDisc,
			MerchantActualReceive:    merchantActual,
			ChangePriceAmount:        changePrice,
			PaymentType:              int(detail.PaymentType),
			ExpressCompanyCode:       expressCode,
			ExpressTrackingNo:        expressNo,
			LogisticsMode:            strings.TrimSpace(detail.Logistics),
			PlanInfoName:             strings.TrimSpace(detail.PlanInfoName),
			IsUnpack:                 detail.Unpack || len(detail.SimpleDeliveryPackageList) > 1,
			PackageCount:             packageCount,
			ReceiverCountry:          strings.TrimSpace(detail.ReceiverCountryName),
			ReceiverProvince:         strings.TrimSpace(detail.ReceiverProvinceName),
			ReceiverCity:             strings.TrimSpace(detail.ReceiverCityName),
			ReceiverDistrict:         strings.TrimSpace(detail.ReceiverDistrictName),
			CustomerRemark:           strings.TrimSpace(detail.CustomerRemark),
			SellerRemark:             strings.TrimSpace(detail.SellerRemark),
			SellerRemarkFlag:         int(detail.SellerRemarkFlag),
			OpenAddressID:            strings.TrimSpace(detail.OpenAddressID),
			IsPaid:                   isPaid,
			IsConfirmed:              isConfirmed,
			IsMixedOrder:             isMixed,
			Stage:                    stage,
			RawJSON:                  raw,
			Items:                    items,
		},
	}
}

// NormalizeXHSRefund converts a Xiaohongshu afterSale.getAfterSaleDetail payload into RawRefundDetail.
func NormalizeXHSRefund(sellerID string, detail *xhs.AfterSaleDetailResp, raw json.RawMessage, cfg NormalizerConfig) *RawRefundDetail {
	loc := cfg.loc()

	applyTime := NormalizeUnixTime(detail.CreatedAt, loc)
	refundFinishTime := NormalizeUnixTime(detail.RefundTime, loc)
	fillExpressTime := NormalizeUnixTime(detail.FillExpressTime, loc)
	expressSignTime := NormalizeUnixTime(detail.ExpressSignTime, loc)
	autoReceiveDeadline := NormalizeUnixTime(detail.AutoReceiveDeadline, loc)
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
		skuPrice := ParseRefundAmount(s.Price, cfg.RefundAmountUnit)
		skuSum = skuSum.Add(amt)
		skuCode := strings.TrimSpace(s.SCSkuCode)
		if skuCode == "" {
			skuCode = strings.TrimSpace(s.SkuCode)
		}
		if skuCode == "" {
			skuCode = strings.TrimSpace(s.SkuID)
		}
		prodName := strings.TrimSpace(s.ItemName)
		if prodName == "" {
			prodName = strings.TrimSpace(s.SkuName)
		}
		exchItemID := strings.TrimSpace(s.ExchangeItemID)
		if exchItemID == "" {
			exchItemID = strings.TrimSpace(s.ExchangeSkuID)
		}
		exchName := strings.TrimSpace(s.ExchangeItemName)
		if exchName == "" {
			exchName = strings.TrimSpace(s.ExchangeSkuName)
		}
		exchSkuCode := strings.TrimSpace(s.ExchangeSCSkuCode)
		if exchSkuCode == "" {
			exchSkuCode = strings.TrimSpace(s.ExchangeSkuCode)
		}
		items = append(items, NormalizedRefundItem{
			Channel:          ChannelXHS,
			ExtRefundID:      detail.ReturnsID,
			ExtOrderID:       detail.OrderID,
			ExtItemID:        strings.TrimSpace(s.ItemID),
			ExtSkuCode:       skuCode,
			Barcode:          strings.TrimSpace(s.Barcode),
			ProductName:      prodName,
			ImageURL:         s.Image,
			IP:               DefaultDimUnknown,
			Category:         DefaultDimUnknown,
			UnitPrice:        skuPrice,
			BoughtQty:        s.BoughtCount,
			AppliedQty:       s.AppliedCount,
			RefundedQty:      s.RefundedCount,
			RefundAmount:     amt,
			ExchangeItemID:   exchItemID,
			ExchangeItemName: exchName,
			ExchangeSkuCode:  exchSkuCode,
			ExchangeBarcode:  strings.TrimSpace(s.ExchangeBarcode),
		})
	}

	expressRefunded := bool(detail.ReturnExpressRefunded)

	stdReason, _ := FallbackClassifyRefundReason(detail.Reason)

	goodsRefund := refundFee
	if goodsRefund.IsZero() && skuSum.IsPositive() && isRefunded {
		goodsRefund = skuSum
	}

	var proofPhotosJSON json.RawMessage
	if len(detail.ProofPhotos) > 0 {
		if b, err := json.Marshal(detail.ProofPhotos); err == nil {
			proofPhotosJSON = b
		}
	}

	return &RawRefundDetail{
		Refund: NormalizedRefund{
			Channel:                  ChannelXHS,
			SellerID:                 sellerID,
			ExtRefundID:              detail.ReturnsID,
			ExtOrderID:               detail.OrderID,
			ExchangePackageID:        detail.ExchangePackageID,
			ReturnType:               int(detail.ReturnType),
			AfterSaleStatus:          detail.Status,
			RefundStatus:             detail.RefundStatus,
			IsRefunded:               isRefunded,
			ApplyTime:                applyTime,
			RefundFinishTime:         refundFinishTime,
			FillExpressTime:          fillExpressTime,
			ExpressSignTime:          expressSignTime,
			AutoReceiveDeadline:      autoReceiveDeadline,
			ExtUpdatedAt:             extUpdated,
			RefundGoodsAmount:        goodsRefund,
			RefundFreightAmount:      decimal.Zero,
			ReturnExpressRefundable:  detail.ReturnExpressRefundable,
			ReturnExpressRefunded:    expressRefunded,
			ReceiveAbnormalType:      int(detail.ReceiveAbnormalType),
			ShipNeeded:               bool(detail.ShipNeeded),
			ReturnExpressNo:          strings.TrimSpace(detail.ReturnExpressNo),
			ReturnExpressCompany:     strings.TrimSpace(detail.ReturnExpressCompany),
			ReturnExpressCompanyCode: strings.TrimSpace(detail.ReturnExpressCompanyCode),
			OpenAddressID:            strings.TrimSpace(detail.OpenAddressID),
			Desc:                     strings.TrimSpace(detail.Desc),
			Note:                     strings.TrimSpace(detail.Note),
			ProofPhotos:              proofPhotosJSON,
			Stage:                    StageBefore,
			DelayBand:                -1,
			ExtReasonID:              string(detail.ReasonID),
			ExtReasonText:            detail.Reason,
			StdReason:                stdReason,
			RawJSON:                  raw,
			Items:                    items,
		},
		ReturnExpressRefunded:  expressRefunded,
		ExpectedRefundAmount:   expectedAmt,
		RawRefundTotalReported: refundFee,
	}
}

// EnrichOrderWithMappings applies SKU dimension mappings (IP, category, optional module override, presale flag, unit cost).
func EnrichOrderWithMappings(order *NormalizedOrder, dims map[SkuLookupKey]SkuDim) {
	if order == nil || len(dims) == 0 {
		return
	}
	hasModuleOverride := false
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
			if dim.IsPresale != nil {
				item.IsPresale = *dim.IsPresale
			}
			if dim.ModuleOverride != "" {
				order.Module = dim.ModuleOverride
				hasModuleOverride = true
			}
		}
	}
	// Re-evaluate mixed-order state and reconcile module label after applying SKU-level presale overrides.
	hasPresale, hasSpot := false, false
	for _, it := range order.Items {
		if it.IsPresale {
			hasPresale = true
		} else {
			hasSpot = true
		}
	}
	order.IsMixedOrder = hasPresale && hasSpot
	if !hasModuleOverride && len(order.Items) > 0 {
		switch {
		case order.IsMixedOrder:
			if order.Channel == ChannelXHS {
				order.Module = ModuleXHSMixed
			} else if order.Channel == ChannelPrivateSite && !IsDrawModule(order.Module) {
				order.Module = PrivateModMixed
			}
		case hasPresale && !hasSpot:
			if order.Channel == ChannelXHS {
				if order.Module == ModuleXHSSpot || order.Module == ModuleXHSMixed || order.Module == ModuleXHSOther {
					order.Module = ModuleXHSPresale
				}
			} else if order.Channel == ChannelPrivateSite && !IsDrawModule(order.Module) {
				if order.Module == DefaultPrivateMod || order.Module == PrivateModSpot || order.Module == PrivateModMixed {
					order.Module = PrivateModPresale
				}
			}
		case hasSpot && !hasPresale:
			if order.Channel == ChannelXHS {
				if order.Module == ModuleXHSPresale || order.Module == ModuleXHSMixed {
					order.Module = ModuleXHSSpot
				}
			} else if order.Channel == ChannelPrivateSite && !IsDrawModule(order.Module) {
				if order.Module == PrivateModPresale || order.Module == PrivateModMixed {
					order.Module = PrivateModSpot
				}
			}
		}
	}
}

// BackfillRefundItemsFromOrder resolves missing ExtItemID / ExtSkuCode / ProductName / dimensions on refund lines
// by matching parent order items via ExtSkuCode, Barcode, ExtItemID, or unambiguous single-item fallback.
func BackfillRefundItemsFromOrder(r *NormalizedRefund, orderTimes *OrderTimes) {
	if r == nil || orderTimes == nil || len(orderTimes.Items) == 0 || len(r.Items) == 0 {
		return
	}
	bySku := make(map[string][]OrderItemRef, len(orderTimes.Items))
	byBarcode := make(map[string][]OrderItemRef, len(orderTimes.Items))
	byItemID := make(map[string][]OrderItemRef, len(orderTimes.Items))
	distinctItemID := ""
	singleDistinctItem := true
	for _, oi := range orderTimes.Items {
		if oi.ExtSkuCode != "" {
			bySku[oi.ExtSkuCode] = append(bySku[oi.ExtSkuCode], oi)
		}
		if oi.Barcode != "" {
			byBarcode[oi.Barcode] = append(byBarcode[oi.Barcode], oi)
		}
		if oi.ExtItemID == "" {
			// Any parent line with an unknown item ID prevents unambiguous single-item attribution.
			singleDistinctItem = false
			continue
		}
		byItemID[oi.ExtItemID] = append(byItemID[oi.ExtItemID], oi)
		if distinctItemID == "" {
			distinctItemID = oi.ExtItemID
		} else if distinctItemID != oi.ExtItemID {
			singleDistinctItem = false
		}
	}

	applyRef := func(it *NormalizedRefundItem, ref OrderItemRef) {
		if it.ExtItemID == "" && ref.ExtItemID != "" {
			it.ExtItemID = ref.ExtItemID
		}
		if it.ExtSkuCode == "" && ref.ExtSkuCode != "" {
			it.ExtSkuCode = ref.ExtSkuCode
		}
		if it.ProductName == "" && ref.ProductName != "" {
			it.ProductName = ref.ProductName
		}
		if (it.IP == "" || it.IP == DefaultDimUnknown) && ref.IP != "" && ref.IP != DefaultDimUnknown {
			it.IP = ref.IP
		}
		if (it.Category == "" || it.Category == DefaultDimUnknown) && ref.Category != "" && ref.Category != DefaultDimUnknown {
			it.Category = ref.Category
		}
	}

	for i := range r.Items {
		it := &r.Items[i]
		hasResolvedIP := it.IP != "" && it.IP != DefaultDimUnknown
		hasResolvedCat := it.Category != "" && it.Category != DefaultDimUnknown
		if it.ExtItemID != "" && it.ExtSkuCode != "" && it.ProductName != "" && hasResolvedIP && hasResolvedCat {
			continue
		}
		if it.ExtSkuCode != "" {
			if matches := bySku[it.ExtSkuCode]; len(matches) == 1 {
				applyRef(it, matches[0])
				continue
			}
		}
		if it.Barcode != "" {
			if matches := byBarcode[it.Barcode]; len(matches) == 1 {
				applyRef(it, matches[0])
				continue
			}
		}
		if it.ExtItemID != "" {
			if matches := byItemID[it.ExtItemID]; len(matches) == 1 {
				applyRef(it, matches[0])
				continue
			}
		}
		if len(orderTimes.Items) == 1 && (it.ExtItemID == "" || orderTimes.Items[0].ExtItemID == "" || it.ExtItemID == orderTimes.Items[0].ExtItemID) {
			applyRef(it, orderTimes.Items[0])
		} else if singleDistinctItem && distinctItemID != "" && it.ExtItemID == "" {
			it.ExtItemID = distinctItemID
		}
	}
}

// EnrichRefund applies order timestamps (stage, delay_band, freight stripping), parent item backfill, SKU dims, and reason mapping.
func EnrichRefund(raw *RawRefundDetail, orderTimes *OrderTimes, dims map[SkuLookupKey]SkuDim, reasonDim *RefundReasonDim) {
	if raw == nil {
		return
	}
	r := &raw.Refund
	BackfillRefundItemsFromOrder(r, orderTimes)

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
