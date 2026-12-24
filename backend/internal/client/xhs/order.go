package xhs

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

const (
	MethodOrderGetList   = "order.getOrderList"
	MethodOrderGetDetail = "order.getOrderDetail"

	// TimeType values for order & after-sale list APIs.
	TimeTypeCreated = 1 // max window 24h
	TimeTypeUpdated = 2 // max window 30min

	MaxWindowCreated = 24 * time.Hour
	MaxWindowUpdated = 30 * time.Minute

	// PackageType values.
	PackageTypeAll           = 0
	PackageTypeNormal        = 1
	PackageTypeDepositPre    = 2
	PackageTypeFullPresale   = 3
	PackageTypeDelayDelivery = 4
	PackageTypeExchange      = 5

	MaxPageSize = 100
	MaxPageNo   = 100
)

// GetOrderListReq defines query parameters for order.getOrderList.
type GetOrderListReq struct {
	StartTime     time.Time
	EndTime       time.Time
	TimeType      int
	PackageType   int
	PackageStatus int
	PageNo        int
	PageSize      int
}

// OrderSummary represents a summary order entry returned by order.getOrderList.
type OrderSummary struct {
	PackageID               string `json:"packageId"`
	OrderID                 string `json:"orderId"`
	OriginalPackageID       string `json:"originalPackageId"`
	PackageType             int    `json:"packageType"`
	PackageStatus           int    `json:"packageStatus"`
	PackageAfterSalesStatus int    `json:"packageAfterSalesStatus"`
	CancelStatus            int    `json:"cancelStatus"`
	CreatedTime             int64  `json:"createdTime"`  // ms
	PaidTime                int64  `json:"paidTime"`     // ms
	UpdateTime              int64  `json:"updateTime"`   // ms
	DeliveryTime            int64  `json:"deliveryTime"` // ms
	CancelTime              int64  `json:"cancelTime"`   // ms
	FinishTime              int64  `json:"finishTime"`   // ms
}

// GetOrderListResp maps the data payload of order.getOrderList.
// Note: Official OpenAPI schema uses "orderList" while examples use "packageList"; UnmarshalJSON supports both.
type GetOrderListResp struct {
	Total     int            `json:"total"`
	PageNo    int            `json:"pageNo"`
	PageSize  int            `json:"pageSize"`
	MaxPageNo int            `json:"maxPageNo"`
	OrderList []OrderSummary `json:"orderList"`
}

func (r *GetOrderListResp) UnmarshalJSON(data []byte) error {
	type rawResp struct {
		Total       int            `json:"total"`
		PageNo      int            `json:"pageNo"`
		PageSize    int            `json:"pageSize"`
		MaxPageNo   int            `json:"maxPageNo"`
		OrderList   []OrderSummary `json:"orderList"`
		PackageList []OrderSummary `json:"packageList"`
	}
	var raw rawResp
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	r.Total = raw.Total
	r.PageNo = raw.PageNo
	r.PageSize = raw.PageSize
	r.MaxPageNo = raw.MaxPageNo
	if len(raw.OrderList) > 0 {
		r.OrderList = raw.OrderList
	} else {
		r.OrderList = raw.PackageList
	}
	return nil
}

// OrderSkuDetail models an element of itemList[].skuList in order.getOrderDetail (monetary fields in cents).
type OrderSkuDetail struct {
	ItemID                 string `json:"itemId"`
	ErpCode                string `json:"erpCode"`
	Barcode                string `json:"barcode"`
	SkuCode                string `json:"skuCode"`
	SCSkuCode              string `json:"scSkuCode"`
	SkuID                  string `json:"skuId"`
	SkuName                string `json:"skuName"`
	Quantity               int    `json:"quantity"`
	RegisterName           string `json:"registerName"`
	ItemName               string `json:"itemName"`
	PricePerSku            int64  `json:"pricePerSku"`            // cents
	TaxPerSku              int64  `json:"taxPerSku"`              // cents
	PaidAmountPerSku       int64  `json:"paidAmountPerSku"`       // cents
	DepositAmountPerSku    int64  `json:"depositAmountPerSku"`    // cents
	MerchantDiscountPerSku int64  `json:"merchantDiscountPerSku"` // cents
	RedDiscountPerSku      int64  `json:"redDiscountPerSku"`      // cents
	RawPricePerSku         int64  `json:"rawPricePerSku"`         // cents
}

// OrderItemDetail models an element of itemList in order.getOrderDetail (monetary fields in cents).
type OrderItemDetail struct {
	ItemID                string           `json:"itemId"`
	ItemName              string           `json:"itemName"`
	ErpCode               string           `json:"erpcode"`
	ItemSpec              string           `json:"itemSpec"`
	ItemImage             string           `json:"itemImage"`
	ItemQuantity          int              `json:"itemQuantity"`
	SkuList               []OrderSkuDetail `json:"skuList"`
	TotalPaidAmount       int64            `json:"totalPaidAmount"`       // cents
	TotalMerchantDiscount int64            `json:"totalMerchantDiscount"` // cents
	TotalRedDiscount      int64            `json:"totalRedDiscount"`      // cents
	TotalTaxAmount        int64            `json:"totalTaxAmount"`        // cents
	ItemTag               FlexInt          `json:"itemTag"`               // 1=gift, 0=normal
	IsChannel             FlexBool         `json:"isChannel"`
	Channel               FlexString       `json:"channel"`
	TotalNetWeight        int64            `json:"totalNetWeight"`
}

// OrderSkuGroup models an element of skuList in the live order.getOrderDetail payload.
type OrderSkuGroup struct {
	SkuID                 string           `json:"skuId"`
	ItemID                string           `json:"itemId"`
	ItemName              string           `json:"itemName"`
	SkuName               string           `json:"skuName"`
	SkuSpec               string           `json:"skuSpec"`
	SkuImage              string           `json:"skuImage"`
	ErpCode               string           `json:"erpcode"`
	Barcode               string           `json:"barcode"`
	SkuTag                FlexInt          `json:"skuTag"` // 1=gift, 0=normal
	DeliveryMode          FlexString       `json:"deliveryMode"`
	IsChannel             FlexBool         `json:"isChannel"`
	Quantity              int              `json:"skuQuantity"`
	TotalPaidAmount       int64            `json:"totalPaidAmount"`
	TotalMerchantDiscount int64            `json:"totalMerchantDiscount"`
	TotalRedDiscount      int64            `json:"totalRedDiscount"`
	TotalTaxAmount        int64            `json:"totalTaxAmount"`
	TotalDepositAmount    int64            `json:"totalDepositAmount"`
	RawPrice              int64            `json:"rawPrice"`
	SkuDetailList         []OrderSkuDetail `json:"skuDetailList"`
}

// SimpleDeliveryPackage models a split-package entry in simpleDeliveryPackageList.
type SimpleDeliveryPackage struct {
	PackageID          string   `json:"packageId"`
	ExpressTrackingNo  string   `json:"expressTrackingNo"`
	ExpressCompanyCode string   `json:"expressCompanyCode"`
	ExpressCompanyName string   `json:"expressCompanyName"`
	DeliveryTime       int64    `json:"deliveryTime"` // ms
	SkuIDs             []string `json:"skuIds"`
}

// GetOrderDetailResp maps the response data of order.getOrderDetail.
// Timestamps are in milliseconds; monetary fields are in cents.
// The live API returns orderId/orderStatus/orderAfterSalesStatus/skuList while the schema documents packageId/packageStatus/packageAfterSalesStatus/itemList; both are accepted.
type GetOrderDetailResp struct {
	PackageID                   string                  `json:"packageId"`
	OrderID                     string                  `json:"orderId"`
	OriginalPackageID           string                  `json:"originalPackageId"`
	OriginalOrderID             string                  `json:"originalOrderId"`
	OrderType                   int                     `json:"orderType"`
	PackageType                 int                     `json:"packageType"`
	PackageStatus               int                     `json:"packageStatus"`
	OrderStatus                 int                     `json:"orderStatus"`
	PackageAfterSalesStatus     int                     `json:"packageAfterSalesStatus"`
	OrderAfterSalesStatus       int                     `json:"orderAfterSalesStatus"`
	CancelStatus                int                     `json:"cancelStatus"`
	CreatedTime                 int64                   `json:"createdTime"`              // ms
	PaidTime                    int64                   `json:"paidTime"`                 // ms
	UpdateTime                  int64                   `json:"updateTime"`               // ms
	DeliveryTime                int64                   `json:"deliveryTime"`             // ms
	CancelTime                  int64                   `json:"cancelTime"`               // ms
	FinishTime                  int64                   `json:"finishTime"`               // ms
	PromiseLastDeliveryTime     int64                   `json:"promiseLastDeliveryTime"`  // ms
	PresaleDeliveryStartTime    int64                   `json:"presaleDeliveryStartTime"` // ms
	PresaleDeliveryEndTime      int64                   `json:"presaleDeliveryEndTime"`   // ms
	TotalPayAmount              int64                   `json:"totalPayAmount"`           // cents (includes shipping)
	TotalShippingFree           int64                   `json:"totalShippingFree"`        // cents
	TotalDepositAmount          int64                   `json:"totalDepositAmount"`       // cents
	TotalMerchantDiscount       int64                   `json:"totalMerchantDiscount"`    // cents
	TotalRedDiscount            int64                   `json:"totalRedDiscount"`         // cents
	MerchantActualReceiveAmount int64                   `json:"merchantActualReceiveAmount"`
	TotalChangePriceAmount      int64                   `json:"totalChangePriceAmount"`
	PaymentType                 FlexInt                 `json:"paymentType"`
	PlanInfoID                  FlexString              `json:"planInfoId"`
	PlanInfoName                string                  `json:"planInfoName"`
	Logistics                   string                  `json:"logistics"`
	ExpressTrackingNo           string                  `json:"expressTrackingNo"`
	ExpressCompanyCode          string                  `json:"expressCompanyCode"`
	SimpleDeliveryPackageList   []SimpleDeliveryPackage `json:"simpleDeliveryPackageList"`
	ReceiverCountryID           FlexString              `json:"receiverCountryId"`
	ReceiverCountryName         string                  `json:"receiverCountryName"`
	ReceiverProvinceID          FlexString              `json:"receiverProvinceId"`
	ReceiverProvinceName        string                  `json:"receiverProvinceName"`
	ReceiverCityID              FlexString              `json:"receiverCityId"`
	ReceiverCityName            string                  `json:"receiverCityName"`
	ReceiverDistrictID          FlexString              `json:"receiverDistrictId"`
	ReceiverDistrictName        string                  `json:"receiverDistrictName"`
	CustomerRemark              string                  `json:"customerRemark"`
	SellerRemark                string                  `json:"sellerRemark"`
	SellerRemarkFlag            FlexInt                 `json:"sellerRemarkFlag"`
	TotalNetWeightAmount        int64                   `json:"totalNetWeightAmount"`
	OpenAddressID               string                  `json:"openAddressId"`
	Unpack                      bool                    `json:"unpack"`
	BoundExtendInfo             json.RawMessage         `json:"boundExtendInfo"`
	TransferExtendInfo          json.RawMessage         `json:"transferExtendInfo"`
	ItemList                    []OrderItemDetail       `json:"itemList"`
	SkuList                     []OrderSkuGroup         `json:"skuList"`
}

// ValidateTimeWindow checks Xiaohongshu's strict window caps before issuing an HTTP request.
func ValidateTimeWindow(timeType int, start, end time.Time) error {
	if start.IsZero() || end.IsZero() {
		return fmt.Errorf("xhs time window requires non-zero start and end")
	}
	if end.Before(start) {
		return fmt.Errorf("xhs time window end (%s) before start (%s)", end.Format(time.RFC3339), start.Format(time.RFC3339))
	}
	span := end.Sub(start)
	switch timeType {
	case TimeTypeCreated:
		if span > MaxWindowCreated {
			return fmt.Errorf("xhs timeType=1 window %s exceeds 24h cap", span)
		}
	case TimeTypeUpdated:
		if span > MaxWindowUpdated {
			return fmt.Errorf("xhs timeType=2 window %s exceeds 30m cap", span)
		}
	default:
		return fmt.Errorf("unsupported xhs timeType=%d", timeType)
	}
	return nil
}

// GetOrderList calls order.getOrderList with startTime/endTime in Unix seconds.
func (c *Client) GetOrderList(ctx context.Context, accessToken string, req GetOrderListReq) (*GetOrderListResp, error) {
	if err := ValidateTimeWindow(req.TimeType, req.StartTime, req.EndTime); err != nil {
		return nil, err
	}
	pageNo := req.PageNo
	if pageNo <= 0 {
		pageNo = 1
	}
	if pageNo > MaxPageNo {
		return nil, fmt.Errorf("xhs order.getOrderList pageNo=%d exceeds max %d", pageNo, MaxPageNo)
	}
	pageSize := req.PageSize
	if pageSize <= 0 {
		pageSize = 50
	}
	if pageSize > MaxPageSize {
		pageSize = MaxPageSize
	}

	params := map[string]any{
		"startTime": req.StartTime.Unix(),
		"endTime":   req.EndTime.Unix(),
		"timeType":  req.TimeType,
		"pageNo":    pageNo,
		"pageSize":  pageSize,
	}
	if req.PackageType > 0 {
		params["packageType"] = req.PackageType
	}
	if req.PackageStatus > 0 {
		params["packageStatus"] = req.PackageStatus
	}

	var resp GetOrderListResp
	if _, err := c.Call(ctx, MethodOrderGetList, accessToken, params, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// GetOrderDetail calls order.getOrderDetail and returns both parsed DTO and raw JSON payload.
func (c *Client) GetOrderDetail(ctx context.Context, accessToken, orderID string) (*GetOrderDetailResp, json.RawMessage, error) {
	if orderID == "" {
		return nil, nil, fmt.Errorf("xhs orderId is required")
	}
	var resp GetOrderDetailResp
	raw, err := c.Call(ctx, MethodOrderGetDetail, accessToken, map[string]any{"orderId": orderID}, &resp)
	if err != nil {
		return nil, nil, err
	}
	return &resp, raw, nil
}
