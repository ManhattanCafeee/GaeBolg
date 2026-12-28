package xhs

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

const (
	MethodAfterSaleList   = "afterSale.listAfterSaleApi"
	MethodAfterSaleDetail = "afterSale.getAfterSaleDetail"

	ReturnTypeReturnRefund    = 1
	ReturnTypeExchange        = 2
	ReturnTypeRefundOnlyOld   = 3
	ReturnTypeRefundOnly      = 4
	ReturnTypeUnshippedRefund = 5

	AfterSaleStatusCompleted = 4
	RefundStatusSuccess      = 2
)

// FlexInt unmarshals JSON fields that Xiaohongshu may serialize as either integer or numeric string (or "").
type FlexInt int

func (f *FlexInt) UnmarshalJSON(data []byte) error {
	s := strings.TrimSpace(string(data))
	if s == "" || s == "null" || s == `""` {
		*f = 0
		return nil
	}
	if strings.HasPrefix(s, `"`) && strings.HasSuffix(s, `"`) {
		unquoted := strings.Trim(s, `"`)
		if unquoted == "" {
			*f = 0
			return nil
		}
		v, err := strconv.Atoi(unquoted)
		if err != nil {
			return fmt.Errorf("FlexInt parse %q: %w", unquoted, err)
		}
		*f = FlexInt(v)
		return nil
	}
	var v int
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	*f = FlexInt(v)
	return nil
}

// FlexString unmarshals JSON fields that Xiaohongshu may serialize as either string or number (or null).
type FlexString string

func (s *FlexString) UnmarshalJSON(data []byte) error {
	raw := strings.TrimSpace(string(data))
	if raw == "" || raw == "null" {
		*s = ""
		return nil
	}
	if strings.HasPrefix(raw, `"`) && strings.HasSuffix(raw, `"`) {
		var v string
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*s = FlexString(v)
		return nil
	}
	var num json.Number
	if err := json.Unmarshal(data, &num); err != nil {
		return fmt.Errorf("FlexString parse %s: %w", raw, err)
	}
	*s = FlexString(num.String())
	return nil
}

// FlexBool unmarshals JSON booleans that Xiaohongshu may serialize as bool, number, or string.
type FlexBool bool

func (f *FlexBool) UnmarshalJSON(data []byte) error {
	raw := strings.TrimSpace(string(data))
	if raw == "" || raw == "null" {
		*f = false
		return nil
	}
	quoted := false
	if strings.HasPrefix(raw, `"`) && strings.HasSuffix(raw, `"`) {
		var v string
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		raw = strings.TrimSpace(v)
		quoted = true
	}
	switch strings.ToLower(raw) {
	case "true", "1", "yes":
		*f = true
	case "", "null", "false", "0", "no":
		*f = false
	default:
		if quoted {
			// Preserve the prior normalizer tolerance for arbitrary string values.
			*f = false
			return nil
		}
		// Xiaohongshu encodes boolean flags as integers; -1 is the unset/not-applicable sentinel.
		if v, err := strconv.ParseFloat(raw, 64); err == nil {
			*f = v > 0
			return nil
		}
		return fmt.Errorf("FlexBool parse %s: invalid boolean", raw)
	}
	return nil
}

// ListAfterSaleReq defines query parameters for afterSale.listAfterSaleApi.
type ListAfterSaleReq struct {
	StartTime  time.Time
	EndTime    time.Time
	TimeType   int
	Status     int
	ReturnType int
	PageNo     int
	PageSize   int
	UseHasNext bool
}

// AfterSaleSummary represents one item in simpleAfterSaleList.
type AfterSaleSummary struct {
	ReturnsID            string      `json:"returnsId"`
	ReturnType           FlexInt     `json:"returnType"`
	ReasonID             FlexString  `json:"reasonId"`
	Reason               string      `json:"reason"`
	Status               int         `json:"status"`
	SubStatus            int         `json:"subStatus"`
	PackageID            string      `json:"packageId"`
	ExchangePackageID    string      `json:"exchangePackageId"`
	UserID               string      `json:"userId"`
	CreatedTime          int64       `json:"createdTime"`
	UpdateTime           int64       `json:"updateTime"`
	Refunded             bool        `json:"refunded"`
	RefundStatus         int         `json:"refundStatus"`
	ExpectedRefundAmount json.Number `json:"expectedRefundAmount"`
}

// ListAfterSaleResp maps the response of afterSale.listAfterSaleApi.
// Note: Xiaohongshu's API has a known typo "haxNext"; UnmarshalJSON accepts both "hasNext" and "haxNext".
type ListAfterSaleResp struct {
	Total               int                `json:"total"`
	PageNo              int                `json:"pageNo"`
	PageSize            int                `json:"pageSize"`
	MaxPageNo           int                `json:"maxPageNo"`
	HasNext             bool               `json:"hasNext"`
	SimpleAfterSaleList []AfterSaleSummary `json:"simpleAfterSaleList"`
}

func (r *ListAfterSaleResp) UnmarshalJSON(data []byte) error {
	type rawResp struct {
		Total               int                `json:"total"`
		PageNo              int                `json:"pageNo"`
		PageSize            int                `json:"pageSize"`
		MaxPageNo           int                `json:"maxPageNo"`
		HasNext             *bool              `json:"hasNext"`
		HaxNext             *bool              `json:"haxNext"`
		SimpleAfterSaleList []AfterSaleSummary `json:"simpleAfterSaleList"`
	}
	var raw rawResp
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	r.Total = raw.Total
	r.PageNo = raw.PageNo
	r.PageSize = raw.PageSize
	r.MaxPageNo = raw.MaxPageNo
	r.SimpleAfterSaleList = raw.SimpleAfterSaleList
	if raw.HasNext != nil {
		r.HasNext = *raw.HasNext
	} else if raw.HaxNext != nil {
		r.HasNext = *raw.HaxNext
	}
	return nil
}

// AfterSaleSku models an element of skus in afterSale.getAfterSaleDetail.
// Live payloads return skuId/skuName/scSkucode/exchangeSku* while schema docs list itemId/itemName/skucode/exchangeItem*; both are accepted.
type AfterSaleSku struct {
	ItemID            string      `json:"itemId"`
	SkuID             string      `json:"skuId"`
	ItemName          string      `json:"itemName"`
	SkuName           string      `json:"skuName"`
	Image             string      `json:"image"`
	Price             json.Number `json:"price"`
	BoughtCount       int         `json:"boughtCount"`
	AppliedCount      int         `json:"appliedCount"`
	ReturnedCount     int         `json:"returnedCount"`
	RefundedCount     int         `json:"refundedCount"`
	ReturnPrice       json.Number `json:"returnPrice"`
	SkuCode           string      `json:"skucode"`
	SCSkuCode         string      `json:"scSkucode"`
	Barcode           string      `json:"barcode"`
	ExchangeItemID    string      `json:"exchangeItemId"`
	ExchangeSkuID     string      `json:"exchangeSkuId"`
	ExchangeItemName  string      `json:"exchangeItemName"`
	ExchangeSkuName   string      `json:"exchangeSkuName"`
	ExchangeItemImage string      `json:"exchangeItemImage"`
	ExchangeSkuImage  string      `json:"exchangeSkuImage"`
	ExchangeSkuCode   string      `json:"exchangeSkucode"`
	ExchangeSCSkuCode string      `json:"exchangeScskuCode"`
	ExchangeBarcode   string      `json:"exchangeBarcode"`
}

// AfterSaleDetailResp maps the response of afterSale.getAfterSaleDetail.
// Monetary fields use json.Number because upstream docs specify "yuan" while OpenAPI schema declares integer.
type AfterSaleDetailResp struct {
	ReturnsID                string         `json:"returnsId"`
	ReturnType               FlexInt        `json:"returnType"`
	ReasonID                 FlexString     `json:"reasonId"`
	Reason                   string         `json:"reason"`
	Status                   int            `json:"status"`
	SubStatus                int            `json:"subStatus"`
	OrderID                  string         `json:"orderId"`
	ExchangePackageID        string         `json:"exchangePackageId"`
	UserID                   string         `json:"userId"`
	CreatedAt                int64          `json:"createdAt"`
	RefundTime               int64          `json:"refundTime"`
	UpdatedAt                int64          `json:"updatedAt"`
	FillExpressTime          int64          `json:"fillExpressTime"`
	ExpressSignTime          int64          `json:"expressSignTime"`
	AutoReceiveDeadline      int64          `json:"autoReceiveDeadline"`
	Refunded                 bool           `json:"refunded"`
	RefundStatus             int            `json:"refundStatus"`
	RefundFee                json.Number    `json:"refundFee"`
	ExpectRefundFee          json.Number    `json:"expectRefundFee"`
	ExpectedRefundAmount     json.Number    `json:"expectedRefundAmount"`
	ReturnExpressRefundable  bool           `json:"returnExpressRefundable"`
	ReturnExpressRefunded    FlexBool       `json:"returnExpressRefunded"`
	ReceiveAbnormalType      FlexInt        `json:"receiveAbnormalType"`
	ReturnExpressNo          string         `json:"returnExpressNo"`
	ReturnExpressCompany     string         `json:"returnExpressCompany"`
	ReturnExpressCompanyCode string         `json:"returnExpressCompanyCode"`
	ReturnAddress            string         `json:"returnAddress"`
	ShipNeeded               FlexBool       `json:"shipNeeded"`
	ProofPhotos              []string       `json:"proofPhotos"`
	Desc                     string         `json:"desc"`
	Note                     string         `json:"note"`
	OpenAddressID            string         `json:"openAddressId"`
	Skus                     []AfterSaleSku `json:"skus"`
}

// ListAfterSales calls afterSale.listAfterSaleApi using Config.AfterSaleTimeUnit ("ms" or "s") for startTime/endTime.
func (c *Client) ListAfterSales(ctx context.Context, accessToken string, req ListAfterSaleReq) (*ListAfterSaleResp, error) {
	if err := ValidateTimeWindow(req.TimeType, req.StartTime, req.EndTime); err != nil {
		return nil, err
	}
	pageNo := req.PageNo
	if pageNo <= 0 {
		pageNo = 1
	}
	pageSize := req.PageSize
	if pageSize <= 0 {
		pageSize = 50
	}
	if pageSize > MaxPageSize {
		pageSize = MaxPageSize
	}

	var startVal, endVal int64
	if strings.EqualFold(c.cfg.AfterSaleTimeUnit, TimeUnitS) {
		startVal = req.StartTime.Unix()
		endVal = req.EndTime.Unix()
	} else {
		startVal = req.StartTime.UnixMilli()
		endVal = req.EndTime.UnixMilli()
	}

	params := map[string]any{
		"startTime":  startVal,
		"endTime":    endVal,
		"timeType":   req.TimeType,
		"pageNo":     pageNo,
		"pageSize":   pageSize,
		"useHasNext": req.UseHasNext,
	}
	if req.Status > 0 {
		params["status"] = req.Status
	}
	if req.ReturnType > 0 {
		params["returnType"] = strconv.Itoa(req.ReturnType)
	}

	var resp ListAfterSaleResp
	if _, err := c.Call(ctx, MethodAfterSaleList, accessToken, params, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// GetAfterSaleDetail calls afterSale.getAfterSaleDetail and returns both parsed DTO and raw JSON payload.
func (c *Client) GetAfterSaleDetail(ctx context.Context, accessToken, afterSaleID string) (*AfterSaleDetailResp, json.RawMessage, error) {
	if afterSaleID == "" {
		return nil, nil, fmt.Errorf("xhs afterSaleId is required")
	}
	var resp AfterSaleDetailResp
	raw, err := c.Call(ctx, MethodAfterSaleDetail, accessToken, map[string]any{"afterSaleId": afterSaleID}, &resp)
	if err != nil {
		return nil, nil, err
	}
	return &resp, raw, nil
}
