package ingest

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/client/private_site"
)

const (
	privateSitePageSize    = 100
	privateSiteMaxPages    = 100 // 10,000 rows per slice before triggering Syncer adaptive bisection
	privateSiteMaxCacheLen = 10000
)

// PrivateSiteConnector adapts private_site.Client to the channel-agnostic ChannelConnector interface.
// When detail paths are omitted, it caches full embedded records returned by list endpoints so Syncer
// incurs zero N+1 detail calls while still supporting on-demand detail fetches when detail paths are set.
type PrivateSiteConnector struct {
	client     *private_site.Client
	amountUnit string

	mu          sync.Mutex
	orderCache  map[string]*RawOrderDetail
	refundCache map[string]*RawRefundDetail
}

// NewPrivateSiteConnector creates a ChannelConnector for ChannelPrivateSite.
func NewPrivateSiteConnector(client *private_site.Client) *PrivateSiteConnector {
	unit := private_site.AmountUnitYuan
	if client != nil && client.Config().AmountUnit != "" {
		unit = client.Config().AmountUnit
	}
	return &PrivateSiteConnector{
		client:      client,
		amountUnit:  unit,
		orderCache:  make(map[string]*RawOrderDetail),
		refundCache: make(map[string]*RawRefundDetail),
	}
}

func (c *PrivateSiteConnector) Channel() string {
	return ChannelPrivateSite
}

func privateSiteTimeType(mode SyncMode) string {
	if mode == SyncModeBackfill {
		return "created"
	}
	return "updated"
}

func (c *PrivateSiteConnector) FetchOrderIDs(ctx context.Context, sellerID string, start, end time.Time, mode SyncMode) ([]string, bool, error) {
	seen := make(map[string]struct{})
	type orderedEntry struct {
		id  string
		ts  time.Time
		ord NormalizedOrder
	}
	var entries []orderedEntry
	hitCap := false
	useEmbedded := !c.client.HasOrderDetailEndpoint()

	for page := 1; page <= privateSiteMaxPages; page++ {
		resp, err := c.client.ListOrders(ctx, private_site.ListRequest{
			SellerID:  sellerID,
			TimeType:  privateSiteTimeType(mode),
			StartTime: start,
			EndTime:   end,
			Page:      page,
			PageSize:  privateSitePageSize,
		})
		if err != nil {
			return nil, false, err
		}
		orders, err := resp.DecodeOrders()
		if err != nil {
			return nil, false, err
		}
		for i := range orders {
			id := strings.TrimSpace(orders[i].OrderID)
			if id == "" {
				continue
			}
			if _, ok := seen[id]; ok {
				continue
			}
			seen[id] = struct{}{}
			norm := NormalizePrivateSiteOrder(sellerID, &orders[i], orders[i].RawJSON, c.amountUnit)
			pivot := norm.OrderTime
			if norm.PayTime != nil && !norm.PayTime.IsZero() {
				pivot = *norm.PayTime
			}
			entries = append(entries, orderedEntry{id: id, ts: pivot, ord: norm})
		}

		if !resp.HasMore || len(orders) == 0 {
			break
		}
		if page == privateSiteMaxPages {
			hitCap = true
			break
		}
	}

	// Sort chronologically so earlier draw orders are persisted before later ones for accurate repurchase derivation.
	sort.Slice(entries, func(i, j int) bool {
		if !entries[i].ts.Equal(entries[j].ts) {
			return entries[i].ts.Before(entries[j].ts)
		}
		return entries[i].id < entries[j].id
	})

	ids := make([]string, 0, len(entries))
	if useEmbedded {
		c.mu.Lock()
		if len(c.orderCache)+len(entries) > privateSiteMaxCacheLen {
			c.orderCache = make(map[string]*RawOrderDetail, len(entries))
		}
		for _, e := range entries {
			ordCopy := e.ord
			c.orderCache[e.id] = &RawOrderDetail{Order: ordCopy}
			ids = append(ids, e.id)
		}
		c.mu.Unlock()
	} else {
		for _, e := range entries {
			ids = append(ids, e.id)
		}
	}
	return ids, hitCap, nil
}

func (c *PrivateSiteConnector) FetchOrderDetail(ctx context.Context, sellerID, extOrderID string) (*RawOrderDetail, error) {
	id := strings.TrimSpace(extOrderID)
	c.mu.Lock()
	if cached, ok := c.orderCache[id]; ok {
		delete(c.orderCache, id)
		c.mu.Unlock()
		return cached, nil
	}
	c.mu.Unlock()

	if !c.client.HasOrderDetailEndpoint() {
		return nil, fmt.Errorf("private_site order %s not in embedded list cache and order_detail_path is unset", id)
	}
	ord, raw, err := c.client.GetOrderDetail(ctx, id)
	if err != nil {
		return nil, err
	}
	return &RawOrderDetail{
		Order: NormalizePrivateSiteOrder(sellerID, ord, raw, c.amountUnit),
	}, nil
}

func (c *PrivateSiteConnector) FetchAfterSaleIDs(ctx context.Context, sellerID string, start, end time.Time, mode SyncMode) ([]string, bool, error) {
	seen := make(map[string]struct{})
	var ids []string
	var embedded []RawRefundDetail
	hitCap := false
	useEmbedded := !c.client.HasRefundDetailEndpoint()

	for page := 1; page <= privateSiteMaxPages; page++ {
		resp, err := c.client.ListRefunds(ctx, private_site.ListRequest{
			SellerID:  sellerID,
			TimeType:  privateSiteTimeType(mode),
			StartTime: start,
			EndTime:   end,
			Page:      page,
			PageSize:  privateSitePageSize,
		})
		if err != nil {
			return nil, false, err
		}
		refunds, err := resp.DecodeRefunds()
		if err != nil {
			return nil, false, err
		}
		for i := range refunds {
			id := strings.TrimSpace(refunds[i].RefundID)
			if id == "" {
				continue
			}
			if _, ok := seen[id]; ok {
				continue
			}
			seen[id] = struct{}{}
			ids = append(ids, id)
			if useEmbedded {
				embedded = append(embedded, NormalizePrivateSiteRefund(sellerID, &refunds[i], refunds[i].RawJSON, c.amountUnit))
			}
		}

		if !resp.HasMore || len(refunds) == 0 {
			break
		}
		if page == privateSiteMaxPages {
			hitCap = true
			break
		}
	}

	if useEmbedded && len(embedded) > 0 {
		c.mu.Lock()
		if len(c.refundCache)+len(embedded) > privateSiteMaxCacheLen {
			c.refundCache = make(map[string]*RawRefundDetail, len(embedded))
		}
		for i := range embedded {
			cp := embedded[i]
			c.refundCache[cp.Refund.ExtRefundID] = &cp
		}
		c.mu.Unlock()
	}
	return ids, hitCap, nil
}

func (c *PrivateSiteConnector) FetchAfterSaleDetail(ctx context.Context, sellerID, extRefundID string) (*RawRefundDetail, error) {
	id := strings.TrimSpace(extRefundID)
	c.mu.Lock()
	if cached, ok := c.refundCache[id]; ok {
		delete(c.refundCache, id)
		c.mu.Unlock()
		return cached, nil
	}
	c.mu.Unlock()

	if !c.client.HasRefundDetailEndpoint() {
		return nil, fmt.Errorf("private_site refund %s not in embedded list cache and refund_detail_path is unset", id)
	}
	rf, raw, err := c.client.GetRefundDetail(ctx, id)
	if err != nil {
		return nil, err
	}
	norm := NormalizePrivateSiteRefund(sellerID, rf, raw, c.amountUnit)
	return &norm, nil
}
