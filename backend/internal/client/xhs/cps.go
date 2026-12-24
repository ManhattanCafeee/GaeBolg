package xhs

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

const DefaultMethodCpsUserSettleDetail = "order.getCpsUserSettleDetail"

// CpsUserSettleDetail models one creator/KOL commission settlement entry for an order.
type CpsUserSettleDetail struct {
	OrderID                 string      `json:"orderId"`
	PackageID               string      `json:"packageId"`
	ItemID                  string      `json:"itemId"`
	SkuID                   string      `json:"skuId"`
	KolUserID               FlexString  `json:"kolUserId"`
	KolUserName             string      `json:"kolUserName"`
	DealTotalAmount         json.Number `json:"dealTotalAmount"`
	ReturnTotalAmount       json.Number `json:"returnTotalAmount"`
	TaxTotalAmount          json.Number `json:"taxTotalAmount"`
	CarryingTotalAmount     json.Number `json:"carryingTotalAmount"`
	SellerRate              json.Number `json:"sellerRate"`
	KolUserRate             json.Number `json:"kolUserRate"`
	KolUserCommissionAmount json.Number `json:"kolUserCommissionAmount"`
	SettleStatus            FlexInt     `json:"settleStatus"`
	OrderTime               int64       `json:"orderTime"`
	FinishTime              int64       `json:"finishTime"`
	CanSettleTime           int64       `json:"canSettleTime"`
	SettleTime              int64       `json:"settleTime"`
	ReturnIDs               []string    `json:"returnIds"`
}

// CpsUserSettleResp maps the response of the KOL/affiliate CPS settlement detail API.
type CpsUserSettleResp struct {
	CpsUserSettleDetails []CpsUserSettleDetail `json:"cpsUserSettleDetails"`
}

func (c *Client) cpsDetailMethod() string {
	if m := strings.TrimSpace(c.cfg.CpsDetailMethod); m != "" {
		return m
	}
	return DefaultMethodCpsUserSettleDetail
}

// GetCpsUserSettleDetail queries KOL commission settlement details for a single orderId.
func (c *Client) GetCpsUserSettleDetail(ctx context.Context, accessToken, orderID string) (*CpsUserSettleResp, json.RawMessage, error) {
	oid := strings.TrimSpace(orderID)
	if oid == "" {
		return nil, nil, fmt.Errorf("orderId is required for CPS settle detail")
	}
	params := map[string]any{
		"orderId": oid,
	}
	var out CpsUserSettleResp
	raw, err := c.Call(ctx, c.cpsDetailMethod(), accessToken, params, &out)
	if err != nil {
		return nil, raw, err
	}
	return &out, raw, nil
}
