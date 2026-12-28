package ingest

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"

	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/client/private_site"

	"github.com/shopspring/decimal"
)

// HashBuyerKey produces a deterministic anonymized buyer key (64-char hex SHA-256) so raw buyer PII is never stored.
func HashBuyerKey(channel, rawBuyerID string) string {
	raw := strings.TrimSpace(rawBuyerID)
	if raw == "" {
		return ""
	}
	sum := sha256.Sum256([]byte("buyer:" + strings.TrimSpace(channel) + ":" + raw))
	return hex.EncodeToString(sum[:])
}

func privateSiteAmount(val private_site.FlexDecimal, amountUnit string) decimal.Decimal {
	if !val.Valid {
		return decimal.Zero
	}
	if strings.EqualFold(strings.TrimSpace(amountUnit), private_site.AmountUnitCent) {
		return val.Value.Div(dec100).Round(2)
	}
	return val.Value.Round(2)
}

func privateSiteAmountPtr(val private_site.FlexDecimal, amountUnit string) *decimal.Decimal {
	if !val.Valid {
		return nil
	}
	d := privateSiteAmount(val, amountUnit)
	return &d
}

// NormalizePrivateSiteOrder converts a private-site order payload into the channel-agnostic DWD NormalizedOrder.
func NormalizePrivateSiteOrder(sellerID string, ord *private_site.Order, raw json.RawMessage, amountUnit string) NormalizedOrder {
	loc := shanghai
	resolvedSeller := strings.TrimSpace(ord.SellerID)
	if resolvedSeller == "" {
		resolvedSeller = strings.TrimSpace(sellerID)
	}
	if resolvedSeller == "" {
		resolvedSeller = "default"
	}

	payTime := ord.PayTime.Ptr()
	deliveryTime := ord.DeliveryTime.Ptr()
	confirmTime := ord.ConfirmTime.Ptr()
	cancelTime := ord.CancelTime.Ptr()

	orderTime := ord.OrderTime.Time
	if orderTime.IsZero() {
		switch {
		case payTime != nil:
			orderTime = *payTime
		case !ord.UpdatedAt.Time.IsZero():
			orderTime = ord.UpdatedAt.Time
		default:
			orderTime = FallbackSentinelTime(loc)
		}
	} else {
		orderTime = orderTime.In(loc)
	}

	extUpdated := ord.UpdatedAt.Time
	if extUpdated.IsZero() {
		switch {
		case confirmTime != nil:
			extUpdated = *confirmTime
		case payTime != nil:
			extUpdated = *payTime
		default:
			extUpdated = orderTime
		}
	} else {
		extUpdated = extUpdated.In(loc)
	}

	shippingFee := privateSiteAmount(ord.ShippingFee, amountUnit)
	goodsAmount := privateSiteAmount(ord.GoodsAmount, amountUnit)
	totalPay := privateSiteAmount(ord.TotalPayAmount, amountUnit)
	if !ord.GoodsAmount.Valid && ord.TotalPayAmount.Valid {
		goodsAmount = totalPay.Sub(shippingFee)
		if goodsAmount.IsNegative() {
			goodsAmount = decimal.Zero
		}
	}
	if !ord.TotalPayAmount.Valid {
		totalPay = goodsAmount.Add(shippingFee)
	}

	isPaid := payTime != nil
	if ord.IsPaid != nil {
		isPaid = *ord.IsPaid
	}
	isConfirmed := confirmTime != nil
	if ord.IsConfirmed != nil {
		isConfirmed = *ord.IsConfirmed
	}
	stage := StageBefore
	if isConfirmed {
		stage = StageAfter
	}

	module := strings.TrimSpace(ord.Module)
	if module == "" {
		module = DefaultPrivateMod
	}

	buyerKey := strings.TrimSpace(ord.BuyerKey)
	if buyerKey == "" && strings.TrimSpace(ord.BuyerID) != "" {
		buyerKey = HashBuyerKey(ChannelPrivateSite, ord.BuyerID)
	}

	isRepurchase := false
	repurchaseExplicit := false
	if ord.IsRepurchase != nil {
		isRepurchase = *ord.IsRepurchase
		repurchaseExplicit = true
	}

	drawKind := NormalizeDrawKind(ord.DrawKind)
	if drawKind == "" && IsDrawModule(module) {
		drawKind = InferDrawKindFromModule(module)
	}
	batchCompletedAt := ord.BatchCompletedAt.Ptr()
	moduleIsPurePresale := IsPresaleModule(module) && !IsMixedModule(module)

	items := make([]NormalizedOrderItem, 0, len(ord.Items))
	hasPresale, hasSpot := false, false
	for _, it := range ord.Items {
		ip := strings.TrimSpace(it.IP)
		if ip == "" {
			ip = DefaultDimUnknown
		}
		cat := strings.TrimSpace(it.Category)
		if cat == "" {
			cat = DefaultDimUnknown
		}
		qty := int(it.Quantity)
		unitPrice := privateSiteAmount(it.UnitPrice, amountUnit)
		paidAmt := privateSiteAmount(it.PaidAmount, amountUnit)
		if !it.PaidAmount.Valid && qty > 0 && it.UnitPrice.Valid {
			paidAmt = unitPrice.Mul(decimal.NewFromInt(int64(qty))).Round(2)
		}
		linePresale := moduleIsPurePresale
		if it.IsPresale != nil {
			linePresale = *it.IsPresale
		}
		if linePresale {
			hasPresale = true
		} else {
			hasSpot = true
		}
		isGift := false
		if it.IsGift != nil {
			isGift = *it.IsGift
		}
		items = append(items, NormalizedOrderItem{
			Channel:          ChannelPrivateSite,
			ExtOrderID:       strings.TrimSpace(ord.OrderID),
			ExtItemID:        strings.TrimSpace(it.ItemID),
			ExtSkuCode:       strings.TrimSpace(it.SkuCode),
			ErpCode:          strings.TrimSpace(it.ErpCode),
			ProductName:      strings.TrimSpace(it.ProductName),
			IP:               ip,
			Category:         cat,
			Quantity:         qty,
			UnitPrice:        unitPrice,
			PaidAmount:       paidAmt,
			IsGift:           isGift,
			IsPresale:        linePresale,
			UnitCostSnapshot: privateSiteAmountPtr(it.UnitCost, amountUnit),
		})
	}

	isMixedOrder := hasPresale && hasSpot
	if isMixedOrder && !IsDrawModule(module) && !IsMixedModule(module) {
		module = PrivateModMixed
	}

	packageCount := 0
	if ord.PackageCount != nil && int(*ord.PackageCount) >= 0 {
		packageCount = int(*ord.PackageCount)
	} else if deliveryTime != nil {
		packageCount = 1
	}

	rawPayload := raw
	if len(rawPayload) == 0 {
		rawPayload = ord.RawJSON
	}

	return NormalizedOrder{
		Channel:            ChannelPrivateSite,
		SellerID:           resolvedSeller,
		ExtOrderID:         strings.TrimSpace(ord.OrderID),
		OriginalOrderID:    strings.TrimSpace(ord.OriginalOrderID),
		Module:             module,
		OrderStatus:        int(ord.OrderStatus),
		AfterSaleStatus:    int(ord.AfterSaleStatus),
		OrderTime:          orderTime,
		PayTime:            payTime,
		DeliveryTime:       deliveryTime,
		ConfirmTime:        confirmTime,
		CancelTime:         cancelTime,
		ExtUpdatedAt:       extUpdated,
		GoodsAmount:        goodsAmount,
		ShippingFee:        shippingFee,
		TotalPayAmount:     totalPay,
		PackageCount:       packageCount,
		IsUnpack:           packageCount > 1,
		IsPaid:             isPaid,
		IsConfirmed:        isConfirmed,
		IsMixedOrder:       isMixedOrder,
		Stage:              stage,
		BuyerKey:           buyerKey,
		IsRepurchase:       isRepurchase,
		RepurchaseExplicit: repurchaseExplicit,
		DrawKind:           drawKind,
		DrawBatchID:        strings.TrimSpace(ord.DrawBatchID),
		BatchCompletedAt:   batchCompletedAt,
		RawJSON:            rawPayload,
		Items:              items,
	}
}

// NormalizePrivateSiteRefund converts a private-site refund payload into a RawRefundDetail prior to enrichment.
func NormalizePrivateSiteRefund(sellerID string, rf *private_site.Refund, raw json.RawMessage, amountUnit string) RawRefundDetail {
	loc := shanghai
	resolvedSeller := strings.TrimSpace(rf.SellerID)
	if resolvedSeller == "" {
		resolvedSeller = strings.TrimSpace(sellerID)
	}
	if resolvedSeller == "" {
		resolvedSeller = "default"
	}

	applyTime := rf.ApplyTime.Ptr()
	finishTime := rf.RefundFinishTime.Ptr()
	extUpdated := rf.UpdatedAt.Time
	if extUpdated.IsZero() {
		switch {
		case finishTime != nil:
			extUpdated = *finishTime
		case applyTime != nil:
			extUpdated = *applyTime
		default:
			extUpdated = FallbackSentinelTime(loc)
		}
	} else {
		extUpdated = extUpdated.In(loc)
	}

	goodsAmt := privateSiteAmount(rf.RefundGoodsAmount, amountUnit)
	freightAmt := privateSiteAmount(rf.RefundFreightAmount, amountUnit)

	isRefunded := finishTime != nil
	if rf.IsRefunded != nil {
		isRefunded = *rf.IsRefunded
	}

	stdReason := strings.TrimSpace(rf.StdReason)
	if stdReason == "" {
		stdReason, _ = FallbackClassifyRefundReason(rf.ReasonText)
	}

	items := make([]NormalizedRefundItem, 0, len(rf.Items))
	for _, it := range rf.Items {
		ip := strings.TrimSpace(it.IP)
		if ip == "" {
			ip = DefaultDimUnknown
		}
		cat := strings.TrimSpace(it.Category)
		if cat == "" {
			cat = DefaultDimUnknown
		}
		items = append(items, NormalizedRefundItem{
			Channel:      ChannelPrivateSite,
			ExtRefundID:  strings.TrimSpace(rf.RefundID),
			ExtOrderID:   strings.TrimSpace(rf.OrderID),
			ExtItemID:    strings.TrimSpace(it.ItemID),
			ExtSkuCode:   strings.TrimSpace(it.SkuCode),
			ProductName:  strings.TrimSpace(it.ProductName),
			IP:           ip,
			Category:     cat,
			AppliedQty:   int(it.AppliedQty),
			RefundedQty:  int(it.RefundedQty),
			RefundAmount: privateSiteAmount(it.RefundAmount, amountUnit),
		})
	}

	rawPayload := raw
	if len(rawPayload) == 0 {
		rawPayload = rf.RawJSON
	}

	return RawRefundDetail{
		Refund: NormalizedRefund{
			Channel:             ChannelPrivateSite,
			SellerID:            resolvedSeller,
			ExtRefundID:         strings.TrimSpace(rf.RefundID),
			ExtOrderID:          strings.TrimSpace(rf.OrderID),
			ReturnType:          int(rf.ReturnType),
			AfterSaleStatus:     int(rf.AfterSaleStatus),
			RefundStatus:        int(rf.RefundStatus),
			IsRefunded:          isRefunded,
			ApplyTime:           applyTime,
			RefundFinishTime:    finishTime,
			ExtUpdatedAt:        extUpdated,
			RefundGoodsAmount:   goodsAmt,
			RefundFreightAmount: freightAmt,
			Stage:               StageBefore,
			DelayBand:           -1,
			ExtReasonID:         strings.TrimSpace(rf.ReasonID),
			ExtReasonText:       strings.TrimSpace(rf.ReasonText),
			StdReason:           stdReason,
			RawJSON:             rawPayload,
			Items:               items,
		},
		RawRefundTotalReported: goodsAmt.Add(freightAmt),
	}
}
