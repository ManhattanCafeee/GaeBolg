package ingest

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sort"
	"time"

	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/client/xhs"
)

const (
	SyncLockKeyPrefix = "sync:lock:"
	SyncLockTTL       = 10 * time.Minute
	DefaultLookback   = 7
)

// ErrSyncLocked is returned when another worker already holds the distributed lock for this sync task.
var ErrSyncLocked = errors.New("sync task is already running on another worker")

// SyncSummary reports record counts and affected business calendar dates for one sync execution.
type SyncSummary struct {
	Channel       string
	SellerID      string
	OrdersSynced  int
	RefundSynced  int
	AffectedDates []string
}

// Syncer orchestrates windowed ingestion, enrichment, idempotent persistence, and checkpoints.
type Syncer struct {
	connector ChannelConnector
	repo      Repository
	locker    xhs.DistLocker
	now       func() time.Time
}

// NewSyncer creates a Syncer. locker may be nil for local/unit test execution.
func NewSyncer(connector ChannelConnector, repo Repository, locker xhs.DistLocker) *Syncer {
	return &Syncer{
		connector: connector,
		repo:      repo,
		locker:    locker,
		now:       time.Now,
	}
}

// WithNow overrides the clock function (for deterministic tests).
func (s *Syncer) WithNow(fn func() time.Time) *Syncer {
	if fn != nil {
		s.now = fn
	}
	return s
}

// RunIncremental executes incremental order sync followed by incremental after-sale sync.
func (s *Syncer) RunIncremental(ctx context.Context, sellerID string) (*SyncSummary, error) {
	summary := &SyncSummary{
		Channel:  s.connector.Channel(),
		SellerID: sellerID,
	}
	dates := make(map[string]struct{})
	orderCnt, err := s.runIncrementalBiz(ctx, sellerID, BizOrderInc, true, dates)
	summary.OrdersSynced = orderCnt
	if err != nil {
		summary.AffectedDates = sortedDates(dates)
		return summary, err
	}
	refundCnt, err := s.runIncrementalBiz(ctx, sellerID, BizAfterSaleInc, false, dates)
	summary.RefundSynced = refundCnt
	summary.AffectedDates = sortedDates(dates)
	if err != nil {
		return summary, err
	}
	return summary, nil
}

// RunBackfill backfills orders then after-sales across [from, to] in <=24h slices (with adaptive bisection).
func (s *Syncer) RunBackfill(ctx context.Context, sellerID string, from, to time.Time) (*SyncSummary, error) {
	if !to.After(from) {
		return nil, fmt.Errorf("invalid backfill range: to (%s) must be after from (%s)", to.Format(time.RFC3339), from.Format(time.RFC3339))
	}
	summary := &SyncSummary{
		Channel:  s.connector.Channel(),
		SellerID: sellerID,
	}
	dates := make(map[string]struct{})
	orderCnt, err := s.runRangeBiz(ctx, sellerID, BizOrderBackfill, SyncModeBackfill, from, to, BackfillSliceStep, true, dates)
	summary.OrdersSynced = orderCnt
	if err != nil {
		summary.AffectedDates = sortedDates(dates)
		return summary, err
	}
	refundCnt, err := s.runRangeBiz(ctx, sellerID, BizAfterSaleBackfill, SyncModeBackfill, from, to, BackfillSliceStep, false, dates)
	summary.RefundSynced = refundCnt
	summary.AffectedDates = sortedDates(dates)
	if err != nil {
		return summary, err
	}
	return summary, nil
}

// RunReconcile performs a T-lookbackDays..now backfill reconciliation pass (default 7 days).
func (s *Syncer) RunReconcile(ctx context.Context, sellerID string, lookbackDays int) (*SyncSummary, error) {
	if lookbackDays <= 0 {
		lookbackDays = DefaultLookback
	}
	end := s.now()
	start := end.Add(-time.Duration(lookbackDays) * 24 * time.Hour)
	return s.RunBackfill(ctx, sellerID, start, end)
}

func (s *Syncer) runIncrementalBiz(ctx context.Context, sellerID, bizType string, isOrder bool, dates map[string]struct{}) (int, error) {
	now := s.now()
	cp, err := s.repo.GetCheckpoint(ctx, s.connector.Channel(), sellerID, bizType)
	if err != nil {
		return 0, fmt.Errorf("get checkpoint %s/%s: %w", sellerID, bizType, err)
	}

	var from time.Time
	if cp != nil && cp.CursorTime != nil && !cp.CursorTime.IsZero() {
		from = cp.CursorTime.Add(-IncrementalOverlap)
	} else {
		from = now.Add(-IncrementalSliceStep)
	}
	if !now.After(from) {
		return 0, nil
	}
	return s.runRangeBiz(ctx, sellerID, bizType, SyncModeIncremental, from, now, IncrementalSliceStep, isOrder, dates)
}

func (s *Syncer) runRangeBiz(
	ctx context.Context,
	sellerID, bizType string,
	mode SyncMode,
	from, to time.Time,
	step time.Duration,
	isOrder bool,
	dates map[string]struct{},
) (int, error) {
	channel := s.connector.Channel()

	if s.locker != nil {
		lockKey := fmt.Sprintf("%s%s:%s:%s", SyncLockKeyPrefix, channel, sellerID, bizType)
		unlock, acquired, err := s.locker.TryLock(ctx, lockKey, SyncLockTTL)
		if err != nil {
			return 0, fmt.Errorf("acquire sync lock %s: %w", lockKey, err)
		}
		if !acquired {
			return 0, fmt.Errorf("%w: %s", ErrSyncLocked, lockKey)
		}
		defer func() {
			_ = unlock(context.Background())
		}()
	}

	existingCP, _ := s.repo.GetCheckpoint(ctx, channel, sellerID, bizType)
	var lastCursor *time.Time
	if existingCP != nil && existingCP.CursorTime != nil {
		t := *existingCP.CursorTime
		lastCursor = &t
	}

	runStart := s.now()
	_ = s.repo.SaveCheckpoint(ctx, &CheckpointRecord{
		Channel:    channel,
		SellerID:   sellerID,
		BizType:    bizType,
		CursorTime: lastCursor,
		LastRunAt:  &runStart,
		LastStatus: StatusRunning,
		LastCount:  0,
		LastError:  "",
	})

	slices := BuildSlices(from, to, step)
	totalSynced := 0

	for _, win := range slices {
		fetchFn := func(c context.Context, st, ed time.Time) ([]string, bool, error) {
			if isOrder {
				return s.connector.FetchOrderIDs(c, sellerID, st, ed, mode)
			}
			return s.connector.FetchAfterSaleIDs(c, sellerID, st, ed, mode)
		}

		ids, err := CollectIDsAdaptive(ctx, win.Start, win.End, fetchFn)
		if err != nil {
			s.saveFailedCheckpoint(ctx, channel, sellerID, bizType, lastCursor, totalSynced, err)
			return totalSynced, err
		}
		log.Printf("[ingest][%s] %s seller=%s window=%s..%s fetched_ids=%d",
			channel, bizType, sellerID,
			win.Start.In(shanghai).Format("2006-01-02 15:04:05"),
			win.End.In(shanghai).Format("2006-01-02 15:04:05"), len(ids))

		for _, id := range ids {
			if isOrder {
				if err := s.syncOrderByID(ctx, sellerID, id, dates); err != nil {
					s.saveFailedCheckpoint(ctx, channel, sellerID, bizType, lastCursor, totalSynced, err)
					return totalSynced, err
				}
			} else {
				if err := s.syncRefundByID(ctx, sellerID, id, dates); err != nil {
					s.saveFailedCheckpoint(ctx, channel, sellerID, bizType, lastCursor, totalSynced, err)
					return totalSynced, err
				}
			}
			totalSynced++
		}

		// Advance watermark after each slice succeeds so failures resume cleanly.
		winEnd := win.End
		lastCursor = &winEnd
		now := s.now()
		if err := s.repo.SaveCheckpoint(ctx, &CheckpointRecord{
			Channel:    channel,
			SellerID:   sellerID,
			BizType:    bizType,
			CursorTime: lastCursor,
			LastRunAt:  &now,
			LastStatus: StatusOK,
			LastCount:  totalSynced,
			LastError:  "",
		}); err != nil {
			return totalSynced, fmt.Errorf("save checkpoint %s/%s: %w", sellerID, bizType, err)
		}
	}

	return totalSynced, nil
}

func (s *Syncer) syncOrderByID(ctx context.Context, sellerID, extOrderID string, dates map[string]struct{}) error {
	raw, err := s.connector.FetchOrderDetail(ctx, sellerID, extOrderID)
	if err != nil {
		return fmt.Errorf("fetch order detail %s: %w", extOrderID, err)
	}
	return s.persistOrder(ctx, &raw.Order, dates)
}

func (s *Syncer) persistOrder(ctx context.Context, order *NormalizedOrder, dates map[string]struct{}) error {
	// Capture previous persisted state before upsert so bucket-date shifts and draw repurchase flips rebuild old DWS dates too.
	var prevOrder *OrderTimes
	if prev, found, err := s.repo.FindOrderTimesByExtID(ctx, order.Channel, order.ExtOrderID); err != nil {
		return fmt.Errorf("lookup previous order times for %s: %w", order.ExtOrderID, err)
	} else if found && prev != nil {
		prevOrder = prev
		recordDate(dates, prev.OrderTime)
		recordDatePtr(dates, prev.PayTime)
		recordDatePtr(dates, prev.BatchCompletedAt)
	}

	keys := make([]SkuLookupKey, 0, len(order.Items)*2)
	for _, it := range order.Items {
		keys = append(keys, SkuLookupKey{ExtItemID: it.ExtItemID, ExtSkuCode: it.ExtSkuCode})
		if it.ExtSkuCode != "" {
			keys = append(keys, SkuLookupKey{ExtItemID: it.ExtItemID, ExtSkuCode: ""})
		}
	}
	if len(keys) > 0 {
		dims, err := s.repo.LookupSkuMappings(ctx, order.Channel, keys)
		if err != nil {
			return fmt.Errorf("lookup sku mappings for order %s: %w", order.ExtOrderID, err)
		}
		EnrichOrderWithMappings(order, dims)
	}
	if err := s.repo.UpsertOrderWithItems(ctx, order); err != nil {
		return fmt.Errorf("upsert order %s: %w", order.ExtOrderID, err)
	}
	logNormalizedOrder(order)
	recordOrderDates(dates, order)

	// Recompute draw-module is_repurchase across all sibling orders of affected buyer(s) so out-of-order backfills
	// and paid/unpaid or module flips never leave stale is_repurchase flags on newer sibling orders.
	buyersToRecompute := make(map[string]struct{})
	if order.BuyerKey != "" && IsDrawModule(order.Module) {
		buyersToRecompute[order.BuyerKey] = struct{}{}
	}
	if prevOrder != nil && prevOrder.BuyerKey != "" && IsDrawModule(prevOrder.Module) {
		buyersToRecompute[prevOrder.BuyerKey] = struct{}{}
	}
	for bk := range buyersToRecompute {
		changedDates, err := s.repo.RecomputeBuyerDrawRepurchase(ctx, order.Channel, bk)
		if err != nil {
			return fmt.Errorf("recompute draw repurchase for buyer %s (order %s): %w", bk, order.ExtOrderID, err)
		}
		for _, d := range changedDates {
			if d != "" {
				dates[d] = struct{}{}
			}
		}
	}
	return nil
}

func (s *Syncer) syncRefundByID(ctx context.Context, sellerID, extRefundID string, dates map[string]struct{}) error {
	raw, err := s.connector.FetchAfterSaleDetail(ctx, sellerID, extRefundID)
	if err != nil {
		return fmt.Errorf("fetch after-sale detail %s: %w", extRefundID, err)
	}
	r := &raw.Refund

	// Look up associated order timestamps; if missing, pull order detail on demand so stage/delay_band are accurate.
	var orderTimes *OrderTimes
	if r.ExtOrderID != "" {
		ot, found, err := s.repo.FindOrderTimesByExtID(ctx, r.Channel, r.ExtOrderID)
		if err != nil {
			return fmt.Errorf("lookup order times for refund %s (order %s): %w", extRefundID, r.ExtOrderID, err)
		}
		if found {
			orderTimes = ot
		} else {
			if rawOrder, ferr := s.connector.FetchOrderDetail(ctx, sellerID, r.ExtOrderID); ferr == nil && rawOrder != nil {
				if perr := s.persistOrder(ctx, &rawOrder.Order, dates); perr == nil {
					itemRefs := make([]OrderItemRef, 0, len(rawOrder.Order.Items))
					for _, oi := range rawOrder.Order.Items {
						itemRefs = append(itemRefs, OrderItemRef{
							ExtItemID:   oi.ExtItemID,
							ExtSkuCode:  oi.ExtSkuCode,
							Barcode:     oi.Barcode,
							ProductName: oi.ProductName,
							IP:          oi.IP,
							Category:    oi.Category,
						})
					}
					orderTimes = &OrderTimes{
						PayTime:     rawOrder.Order.PayTime,
						ConfirmTime: rawOrder.Order.ConfirmTime,
						ShippingFee: rawOrder.Order.ShippingFee,
						Items:       itemRefs,
					}
				}
			} else if ferr != nil {
				log.Printf("[ingest][WARN] failed to on-demand fetch parent order %s for refund %s: %v", r.ExtOrderID, extRefundID, ferr)
			}
		}
	}

	BackfillRefundItemsFromOrder(r, orderTimes)

	keys := make([]SkuLookupKey, 0, len(r.Items)*2)
	for _, it := range r.Items {
		keys = append(keys, SkuLookupKey{ExtItemID: it.ExtItemID, ExtSkuCode: it.ExtSkuCode})
		if it.ExtSkuCode != "" {
			keys = append(keys, SkuLookupKey{ExtItemID: it.ExtItemID, ExtSkuCode: ""})
		}
	}
	var dims map[SkuLookupKey]SkuDim
	if len(keys) > 0 {
		var derr error
		dims, derr = s.repo.LookupSkuMappings(ctx, r.Channel, keys)
		if derr != nil {
			return fmt.Errorf("lookup sku mappings for refund %s: %w", extRefundID, derr)
		}
	}

	var reasonDim *RefundReasonDim
	if r.ExtReasonID != "" {
		var rerr error
		reasonDim, rerr = s.repo.LookupRefundReasonMapping(ctx, r.Channel, r.ExtReasonID)
		if rerr != nil {
			return fmt.Errorf("lookup reason mapping for refund %s: %w", extRefundID, rerr)
		}
	}

	// Capture previous persisted refund bucket date before upsert so a NULL->populated refund_finish_time shift rebuilds the old DWS date too.
	if prevRef, found, err := s.repo.FindRefundTimesByExtID(ctx, r.Channel, r.ExtRefundID); err != nil {
		return fmt.Errorf("lookup previous refund times for %s: %w", extRefundID, err)
	} else if found && prevRef != nil {
		recordRefundTimePair(dates, prevRef.RefundFinishTime, prevRef.ExtUpdatedAt)
	}

	EnrichRefund(raw, orderTimes, dims, reasonDim)

	if err := s.repo.UpsertRefundWithItems(ctx, r); err != nil {
		return fmt.Errorf("upsert refund %s: %w", extRefundID, err)
	}
	logNormalizedRefund(r)
	recordRefundDates(dates, r)
	return nil
}

func logNormalizedOrder(o *NormalizedOrder) {
	if o == nil {
		return
	}
	payTime := "-"
	if o.PayTime != nil {
		payTime = o.PayTime.In(shanghai).Format("2006-01-02 15:04:05")
	}
	firstItem, firstQty, firstSKU := "-", 0, ""
	if len(o.Items) > 0 {
		it := o.Items[0]
		firstItem = truncateLogText(it.ProductName, 40)
		firstQty = it.Quantity
		firstSKU = it.ExtSkuCode
	}
	log.Printf("[ingest][%s] order seller=%s order_id=%s status=%d after_sale=%d module=%s order_time=%s pay_time=%s paid=%t goods=%s shipping=%s total=%s items=%d first_item=%q qty=%d sku=%s",
		o.Channel, o.SellerID, o.ExtOrderID, o.OrderStatus, o.AfterSaleStatus, o.Module,
		o.OrderTime.In(shanghai).Format("2006-01-02 15:04:05"), payTime, o.IsPaid,
		o.GoodsAmount.StringFixed(2), o.ShippingFee.StringFixed(2), o.TotalPayAmount.StringFixed(2),
		len(o.Items), firstItem, firstQty, firstSKU)
}

func logNormalizedRefund(r *NormalizedRefund) {
	if r == nil {
		return
	}
	refundTime := "-"
	if r.RefundFinishTime != nil {
		refundTime = r.RefundFinishTime.In(shanghai).Format("2006-01-02 15:04:05")
	}
	firstItem := "-"
	if len(r.Items) > 0 {
		firstItem = truncateLogText(r.Items[0].ProductName, 40)
	}
	log.Printf("[ingest][%s] refund seller=%s refund_id=%s order_id=%s status=%d refund_status=%d refunded=%t refund_time=%s goods_amount=%s reason=%s(%s) std_reason=%s items=%d first_item=%q",
		r.Channel, r.SellerID, r.ExtRefundID, r.ExtOrderID, r.AfterSaleStatus, r.RefundStatus, r.IsRefunded,
		refundTime, r.RefundGoodsAmount.StringFixed(2), r.ExtReasonText, r.ExtReasonID, r.StdReason,
		len(r.Items), firstItem)
}

func truncateLogText(s string, max int) string {
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max]) + "..."
}

func recordDate(dst map[string]struct{}, t time.Time) {
	if dst == nil || IsSentinelTime(t) {
		return
	}
	dst[t.In(shanghai).Format("2006-01-02")] = struct{}{}
}

func recordDatePtr(dst map[string]struct{}, t *time.Time) {
	if t == nil {
		return
	}
	recordDate(dst, *t)
}

func recordOrderDates(dst map[string]struct{}, order *NormalizedOrder) {
	if dst == nil || order == nil {
		return
	}
	recordDate(dst, order.OrderTime)
	recordDatePtr(dst, order.PayTime)
	recordDatePtr(dst, order.BatchCompletedAt)
}

func recordRefundTimePair(dst map[string]struct{}, finishTime *time.Time, extUpdatedAt time.Time) {
	if dst == nil {
		return
	}
	if finishTime != nil && !IsSentinelTime(*finishTime) {
		recordDate(dst, *finishTime)
		return
	}
	recordDate(dst, extUpdatedAt)
}

func recordRefundDates(dst map[string]struct{}, refund *NormalizedRefund) {
	if dst == nil || refund == nil {
		return
	}
	recordRefundTimePair(dst, refund.RefundFinishTime, refund.ExtUpdatedAt)
}

func sortedDates(set map[string]struct{}) []string {
	if len(set) == 0 {
		return nil
	}
	out := make([]string, 0, len(set))
	for d := range set {
		out = append(out, d)
	}
	sort.Strings(out)
	return out
}

func (s *Syncer) saveFailedCheckpoint(ctx context.Context, channel, sellerID, bizType string, cursor *time.Time, count int, syncErr error) {
	now := s.now()
	_ = s.repo.SaveCheckpoint(ctx, &CheckpointRecord{
		Channel:    channel,
		SellerID:   sellerID,
		BizType:    bizType,
		CursorTime: cursor,
		LastRunAt:  &now,
		LastStatus: StatusFailed,
		LastCount:  count,
		LastError:  syncErr.Error(),
	})
}
