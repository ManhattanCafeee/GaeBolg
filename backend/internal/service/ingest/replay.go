package ingest

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/client/private_site"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/client/xhs"
)

const defaultReplayBatchSize = 200

// RawOrderRecord is a minimal persisted order row scanned during offline raw_json replay.
type RawOrderRecord struct {
	ID         uint
	Channel    string
	SellerID   string
	ExtOrderID string
	OrderTime  time.Time
	PayTime    *time.Time
	RawJSON    json.RawMessage
}

// RawRefundRecord is a minimal persisted refund row scanned during offline raw_json replay.
type RawRefundRecord struct {
	ID               uint
	Channel          string
	SellerID         string
	ExtRefundID      string
	RefundFinishTime *time.Time
	ExtUpdatedAt     time.Time
	RawJSON          json.RawMessage
}

// ReplayRepository extends Repository with cursor-based raw_json scanning for offline replay.
type ReplayRepository interface {
	Repository
	ListRawOrdersBatch(ctx context.Context, channel string, from, to *time.Time, timeBasis string, afterID uint, limit int) ([]RawOrderRecord, error)
	ListRawRefundsBatch(ctx context.Context, channel string, from, to *time.Time, afterID uint, limit int) ([]RawRefundRecord, error)
}

// ReplayConfig controls channel-specific unit settings during offline replay.
type ReplayConfig struct {
	XHSRefundAmountUnit   string // "yuan" or "cent"
	PrivateSiteAmountUnit string // "yuan" or "cent"
	RevenueTimeBasis      string // "paid_time" (default) or "order_time"
	BatchSize             int
	Location              *time.Location
}

// ReplayReport summarizes an offline raw_json replay execution.
type ReplayReport struct {
	Channel         string
	OrdersScanned   int
	OrdersReplayed  int
	OrdersSkipped   int
	RefundsScanned  int
	RefundsReplayed int
	RefundsSkipped  int
	AffectedDates   []string
	Errors          []string
}

// ReplayEngine re-normalizes persisted raw_json payloads offline without calling external APIs.
type ReplayEngine struct {
	repo ReplayRepository
	cfg  ReplayConfig
}

// NewReplayEngine constructs a ReplayEngine.
func NewReplayEngine(repo ReplayRepository, cfg ReplayConfig) *ReplayEngine {
	if cfg.BatchSize <= 0 {
		cfg.BatchSize = defaultReplayBatchSize
	}
	if cfg.XHSRefundAmountUnit == "" {
		cfg.XHSRefundAmountUnit = xhs.AmountUnitYuan
	}
	if cfg.PrivateSiteAmountUnit == "" {
		cfg.PrivateSiteAmountUnit = private_site.AmountUnitYuan
	}
	if cfg.Location == nil {
		cfg.Location = shanghai
	}
	return &ReplayEngine{repo: repo, cfg: cfg}
}

// ReplayChannel scans and re-normalizes all orders and refunds for channel in [from, to] (nil bounds = all).
func (e *ReplayEngine) ReplayChannel(ctx context.Context, channel string, from, to *time.Time) (*ReplayReport, error) {
	ch := strings.ToLower(strings.TrimSpace(channel))
	if ch != ChannelXHS && ch != ChannelPrivateSite {
		return nil, fmt.Errorf("unsupported replay channel %q (want xhs or private_site)", channel)
	}
	rep := &ReplayReport{Channel: ch}
	dateSet := make(map[string]struct{})
	buyerSet := make(map[string]struct{})
	addDate := func(t time.Time) {
		if t.IsZero() || IsSentinelTime(t) {
			return
		}
		dateSet[t.In(e.cfg.Location).Format("2006-01-02")] = struct{}{}
	}
	addTimePtr := func(t *time.Time) {
		if t != nil {
			addDate(*t)
		}
	}

	// 1. Replay orders in primary-key batches.
	var lastOrderID uint
	for {
		batch, err := e.repo.ListRawOrdersBatch(ctx, ch, from, to, e.cfg.RevenueTimeBasis, lastOrderID, e.cfg.BatchSize)
		if err != nil {
			return rep, fmt.Errorf("list raw orders (after_id=%d): %w", lastOrderID, err)
		}
		if len(batch) == 0 {
			break
		}
		for _, rec := range batch {
			lastOrderID = rec.ID
			rep.OrdersScanned++
			if len(rec.RawJSON) == 0 || string(rec.RawJSON) == "null" {
				rep.OrdersSkipped++
				continue
			}

			var norm *NormalizedOrder
			switch ch {
			case ChannelXHS:
				var detail xhs.GetOrderDetailResp
				if err := json.Unmarshal(rec.RawJSON, &detail); err != nil {
					rep.OrdersSkipped++
					rep.Errors = append(rep.Errors, fmt.Sprintf("order %s unmarshal: %v", rec.ExtOrderID, err))
					continue
				}
				rawDetail := NormalizeXHSOrder(rec.SellerID, &detail, rec.RawJSON, NormalizerConfig{
					RefundAmountUnit: e.cfg.XHSRefundAmountUnit,
					Location:         e.cfg.Location,
				})
				norm = &rawDetail.Order
			case ChannelPrivateSite:
				var ord private_site.Order
				if err := json.Unmarshal(rec.RawJSON, &ord); err != nil {
					rep.OrdersSkipped++
					rep.Errors = append(rep.Errors, fmt.Sprintf("order %s unmarshal: %v", rec.ExtOrderID, err))
					continue
				}
				o := NormalizePrivateSiteOrder(rec.SellerID, &ord, rec.RawJSON, e.cfg.PrivateSiteAmountUnit)
				norm = &o
			}

			if norm == nil || norm.ExtOrderID == "" {
				rep.OrdersSkipped++
				continue
			}

			// Enrich with latest SKU dimension mappings.
			if len(norm.Items) > 0 {
				keys := make([]SkuLookupKey, 0, len(norm.Items))
				for _, it := range norm.Items {
					keys = append(keys, SkuLookupKey{ExtItemID: it.ExtItemID, ExtSkuCode: it.ExtSkuCode})
				}
				dims, err := e.repo.LookupSkuMappings(ctx, ch, keys)
				if err != nil {
					return rep, fmt.Errorf("lookup sku mappings for order %s: %w", norm.ExtOrderID, err)
				}
				EnrichOrderWithMappings(norm, dims)
			}

			if err := e.repo.UpsertOrderWithItems(ctx, norm); err != nil {
				return rep, fmt.Errorf("upsert replayed order %s: %w", norm.ExtOrderID, err)
			}
			rep.OrdersReplayed++
			addDate(rec.OrderTime)
			addTimePtr(rec.PayTime)
			addDate(norm.OrderTime)
			addTimePtr(norm.PayTime)
			addTimePtr(norm.BatchCompletedAt)
			if norm.BuyerKey != "" && IsDrawModule(norm.Module) {
				buyerSet[norm.BuyerKey] = struct{}{}
			}
		}
		if len(batch) < e.cfg.BatchSize {
			break
		}
	}

	// Recompute draw repurchase flags for any draw buyers touched during replay.
	for buyerKey := range buyerSet {
		changed, err := e.repo.RecomputeBuyerDrawRepurchase(ctx, ch, buyerKey)
		if err != nil {
			return rep, fmt.Errorf("recompute draw repurchase for buyer %s: %w", buyerKey, err)
		}
		for _, d := range changed {
			dateSet[d] = struct{}{}
		}
	}

	// 2. Replay refunds in primary-key batches.
	var lastRefundID uint
	for {
		batch, err := e.repo.ListRawRefundsBatch(ctx, ch, from, to, lastRefundID, e.cfg.BatchSize)
		if err != nil {
			return rep, fmt.Errorf("list raw refunds (after_id=%d): %w", lastRefundID, err)
		}
		if len(batch) == 0 {
			break
		}
		for _, rec := range batch {
			lastRefundID = rec.ID
			rep.RefundsScanned++
			if len(rec.RawJSON) == 0 || string(rec.RawJSON) == "null" {
				rep.RefundsSkipped++
				continue
			}

			var rawRef *RawRefundDetail
			switch ch {
			case ChannelXHS:
				var detail xhs.AfterSaleDetailResp
				if err := json.Unmarshal(rec.RawJSON, &detail); err != nil {
					rep.RefundsSkipped++
					rep.Errors = append(rep.Errors, fmt.Sprintf("refund %s unmarshal: %v", rec.ExtRefundID, err))
					continue
				}
				rawRef = NormalizeXHSRefund(rec.SellerID, &detail, rec.RawJSON, NormalizerConfig{
					RefundAmountUnit: e.cfg.XHSRefundAmountUnit,
					Location:         e.cfg.Location,
				})
			case ChannelPrivateSite:
				var rf private_site.Refund
				if err := json.Unmarshal(rec.RawJSON, &rf); err != nil {
					rep.RefundsSkipped++
					rep.Errors = append(rep.Errors, fmt.Sprintf("refund %s unmarshal: %v", rec.ExtRefundID, err))
					continue
				}
				r := NormalizePrivateSiteRefund(rec.SellerID, &rf, rec.RawJSON, e.cfg.PrivateSiteAmountUnit)
				rawRef = &r
			}

			if rawRef == nil || rawRef.Refund.ExtRefundID == "" {
				rep.RefundsSkipped++
				continue
			}

			var orderTimes *OrderTimes
			if rawRef.Refund.ExtOrderID != "" {
				ot, found, err := e.repo.FindOrderTimesByExtID(ctx, ch, rawRef.Refund.ExtOrderID)
				if err != nil {
					return rep, fmt.Errorf("find order times for refund %s: %w", rawRef.Refund.ExtRefundID, err)
				}
				if found {
					orderTimes = ot
				}
			}
			BackfillRefundItemsFromOrder(&rawRef.Refund, orderTimes)
			var dims map[SkuLookupKey]SkuDim
			if len(rawRef.Refund.Items) > 0 {
				keys := make([]SkuLookupKey, 0, len(rawRef.Refund.Items)*2)
				for _, it := range rawRef.Refund.Items {
					keys = append(keys, SkuLookupKey{ExtItemID: it.ExtItemID, ExtSkuCode: it.ExtSkuCode})
					if it.ExtSkuCode != "" {
						keys = append(keys, SkuLookupKey{ExtItemID: it.ExtItemID, ExtSkuCode: ""})
					}
				}
				var err error
				dims, err = e.repo.LookupSkuMappings(ctx, ch, keys)
				if err != nil {
					return rep, fmt.Errorf("lookup sku mappings for refund %s: %w", rawRef.Refund.ExtRefundID, err)
				}
			}
			var reasonDim *RefundReasonDim
			if rawRef.Refund.ExtReasonID != "" {
				var err error
				reasonDim, err = e.repo.LookupRefundReasonMapping(ctx, ch, rawRef.Refund.ExtReasonID)
				if err != nil {
					return rep, fmt.Errorf("lookup refund reason for %s: %w", rawRef.Refund.ExtRefundID, err)
				}
			}
			EnrichRefund(rawRef, orderTimes, dims, reasonDim)

			if err := e.repo.UpsertRefundWithItems(ctx, &rawRef.Refund); err != nil {
				return rep, fmt.Errorf("upsert replayed refund %s: %w", rawRef.Refund.ExtRefundID, err)
			}
			rep.RefundsReplayed++
			addTimePtr(rec.RefundFinishTime)
			addDate(rec.ExtUpdatedAt)
			addTimePtr(rawRef.Refund.RefundFinishTime)
			addDate(rawRef.Refund.ExtUpdatedAt)
		}
		if len(batch) < e.cfg.BatchSize {
			break
		}
	}

	rep.AffectedDates = make([]string, 0, len(dateSet))
	for d := range dateSet {
		rep.AffectedDates = append(rep.AffectedDates, d)
	}
	sort.Strings(rep.AffectedDates)
	return rep, nil
}
