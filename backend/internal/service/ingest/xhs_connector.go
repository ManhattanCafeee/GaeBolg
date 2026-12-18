package ingest

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/client/xhs"
)

const (
	xhsDefaultPageSize = 100
	xhsMaxOrderCap     = xhs.MaxPageNo * xhs.MaxPageSize // 10,000 rows
)

// XHSConnector implements ChannelConnector for the Xiaohongshu Open Platform.
type XHSConnector struct {
	client     *xhs.Client
	tokens     *xhs.TokenManager
	normalizer NormalizerConfig
}

// NewXHSConnector constructs a Xiaohongshu ChannelConnector.
func NewXHSConnector(client *xhs.Client, tokens *xhs.TokenManager, normCfg NormalizerConfig) *XHSConnector {
	if normCfg.RefundAmountUnit == "" && client != nil {
		normCfg.RefundAmountUnit = client.Config().RefundAmountUnit
	}
	return &XHSConnector{
		client:     client,
		tokens:     tokens,
		normalizer: normCfg,
	}
}

func (c *XHSConnector) Channel() string {
	return ChannelXHS
}

// withToken executes fn with a valid accessToken and retries once with a forced refresh on token-expired errors.
func (c *XHSConnector) withToken(ctx context.Context, sellerID string, fn func(accessToken string) error) error {
	tok, err := c.tokens.GetValidAccessToken(ctx, sellerID)
	if err != nil {
		return err
	}
	err = fn(tok)
	if err == nil {
		return nil
	}
	var apiErr *xhs.APIError
	if errors.As(err, &apiErr) && apiErr.IsTokenExpired() {
		refreshed, rerr := c.tokens.ForceRefresh(ctx, sellerID)
		if rerr != nil {
			return fmt.Errorf("xhs token expired and force refresh failed: %w (orig: %v)", rerr, err)
		}
		return fn(refreshed.AccessToken)
	}
	return err
}

// FetchOrderIDs pulls all package/order IDs in [start, end] using reverse pagination (maxPageNo -> 1)
// to prevent pagination drift when orders are updated concurrently.
func (c *XHSConnector) FetchOrderIDs(ctx context.Context, sellerID string, start, end time.Time, mode SyncMode) ([]string, bool, error) {
	timeType := int(mode)
	var firstResp *xhs.GetOrderListResp
	err := c.withToken(ctx, sellerID, func(tok string) error {
		var callErr error
		firstResp, callErr = c.client.GetOrderList(ctx, tok, xhs.GetOrderListReq{
			StartTime: start,
			EndTime:   end,
			TimeType:  timeType,
			PageNo:    1,
			PageSize:  xhsDefaultPageSize,
		})
		return callErr
	})
	if err != nil {
		return nil, false, err
	}
	if firstResp == nil || (firstResp.Total == 0 && len(firstResp.OrderList) == 0) {
		return nil, false, nil
	}

	maxPage := firstResp.MaxPageNo
	if maxPage <= 0 {
		if firstResp.Total > 0 {
			maxPage = (firstResp.Total + xhsDefaultPageSize - 1) / xhsDefaultPageSize
		} else {
			maxPage = 1
		}
	}
	// If upstream hit its 100-page / 10,000-order cap, signal caller to bisect the time window.
	if firstResp.Total >= xhsMaxOrderCap || maxPage >= xhs.MaxPageNo {
		return nil, true, nil
	}

	seen := make(map[string]struct{}, firstResp.Total)
	var ids []string
	appendOrders := func(list []xhs.OrderSummary) {
		for _, o := range list {
			id := o.PackageID
			if id == "" {
				id = o.OrderID
			}
			if id == "" {
				continue
			}
			if _, ok := seen[id]; ok {
				continue
			}
			seen[id] = struct{}{}
			ids = append(ids, id)
		}
	}

	// Pull from maxPage down to page 2, then append page 1 (or re-fetch page 1 if multi-page so reverse order is strict).
	if maxPage == 1 {
		appendOrders(firstResp.OrderList)
		return ids, false, nil
	}

	for page := maxPage; page >= 1; page-- {
		var pageResp *xhs.GetOrderListResp
		err := c.withToken(ctx, sellerID, func(tok string) error {
			var callErr error
			pageResp, callErr = c.client.GetOrderList(ctx, tok, xhs.GetOrderListReq{
				StartTime: start,
				EndTime:   end,
				TimeType:  timeType,
				PageNo:    page,
				PageSize:  xhsDefaultPageSize,
			})
			return callErr
		})
		if err != nil {
			return nil, false, fmt.Errorf("xhs order list page %d/%d: %w", page, maxPage, err)
		}
		if pageResp != nil {
			appendOrders(pageResp.OrderList)
		}
	}
	return ids, false, nil
}

// FetchOrderDetail fetches and normalizes one Xiaohongshu order detail.
func (c *XHSConnector) FetchOrderDetail(ctx context.Context, sellerID, extOrderID string) (*RawOrderDetail, error) {
	var detail *xhs.GetOrderDetailResp
	var raw []byte
	err := c.withToken(ctx, sellerID, func(tok string) error {
		var callErr error
		detail, raw, callErr = c.client.GetOrderDetail(ctx, tok, extOrderID)
		return callErr
	})
	if err != nil {
		return nil, err
	}
	return NormalizeXHSOrder(sellerID, detail, raw, c.normalizer), nil
}

// FetchAfterSaleIDs pulls all returnsIds in [start, end] using useHasNext pagination.
func (c *XHSConnector) FetchAfterSaleIDs(ctx context.Context, sellerID string, start, end time.Time, mode SyncMode) ([]string, bool, error) {
	timeType := int(mode)
	seen := make(map[string]struct{})
	var ids []string

	for page := 1; page <= xhs.MaxPageNo; page++ {
		var resp *xhs.ListAfterSaleResp
		err := c.withToken(ctx, sellerID, func(tok string) error {
			var callErr error
			resp, callErr = c.client.ListAfterSales(ctx, tok, xhs.ListAfterSaleReq{
				StartTime:  start,
				EndTime:    end,
				TimeType:   timeType,
				PageNo:     page,
				PageSize:   xhsDefaultPageSize,
				UseHasNext: true,
			})
			return callErr
		})
		if err != nil {
			return nil, false, fmt.Errorf("xhs afterSale list page %d: %w", page, err)
		}
		if resp == nil {
			break
		}
		for _, item := range resp.SimpleAfterSaleList {
			if item.ReturnsID == "" {
				continue
			}
			if _, ok := seen[item.ReturnsID]; ok {
				continue
			}
			seen[item.ReturnsID] = struct{}{}
			ids = append(ids, item.ReturnsID)
		}
		if !resp.HasNext || len(resp.SimpleAfterSaleList) == 0 {
			return ids, false, nil
		}
	}
	// Exhausted MaxPageNo while HasNext was still true -> signal bisection.
	return nil, true, nil
}

// FetchAfterSaleDetail fetches and normalizes one Xiaohongshu after-sale detail.
func (c *XHSConnector) FetchAfterSaleDetail(ctx context.Context, sellerID, extRefundID string) (*RawRefundDetail, error) {
	var detail *xhs.AfterSaleDetailResp
	var raw []byte
	err := c.withToken(ctx, sellerID, func(tok string) error {
		var callErr error
		detail, raw, callErr = c.client.GetAfterSaleDetail(ctx, tok, extRefundID)
		return callErr
	})
	if err != nil {
		return nil, err
	}
	return NormalizeXHSRefund(sellerID, detail, raw, c.normalizer), nil
}
