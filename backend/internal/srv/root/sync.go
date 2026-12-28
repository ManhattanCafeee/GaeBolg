package root

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/conf"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/db"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/service/ingest"
	ingeststore "github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/service/ingest/store"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/service/revenue"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/srv/internal"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/task"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/log"
	"github.com/natholdallas/natools4go/fext"
)

const (
	syncTriggerLockPrefix = "sync:trigger:"
	syncTriggerLockTTL    = 10 * time.Minute
	dwsHTTPRebuildTimeout = 2 * time.Minute
)

type SyncCheckpointOut struct {
	ID         uint           `json:"id"`
	Channel    string         `json:"channel"`
	SellerID   string         `json:"seller_id"`
	BizType    db.SyncBizType `json:"biz_type"`
	CursorTime *time.Time     `json:"cursor_time,omitempty"`
	LastRunAt  *time.Time     `json:"last_run_at,omitempty"`
	LastStatus db.SyncStatus  `json:"last_status"`
	LastCount  int            `json:"last_count"`
	LastError  string         `json:"last_error,omitempty"`
	UpdatedAt  time.Time      `json:"updated_at"`
}

type SyncTriggerIn struct {
	Channel      string `json:"channel"       validate:"omitempty,oneof=xhs private_site"`
	Mode         string `json:"mode"          validate:"required,oneof=inc backfill reconcile"`
	SellerID     string `json:"seller_id"     validate:"max=64"`
	From         string `json:"from"          validate:"max=64"`
	To           string `json:"to"            validate:"max=64"`
	LookbackDays int    `json:"lookback_days" validate:"gte=0,lte=90"`
}

type SyncTriggerOut struct {
	Accepted bool   `json:"accepted"`
	Channel  string `json:"channel"`
	Mode     string `json:"mode"`
	SellerID string `json:"seller_id,omitempty"`
	Message  string `json:"message"`
}

type RebuildDWSIn struct {
	Channel   string `json:"channel"    validate:"omitempty,oneof=xhs private_site all"`
	StartDate string `json:"start_date" validate:"required"`
	EndDate   string `json:"end_date"   validate:"required"`
}

type RebuildDWSOut struct {
	Channel     string `json:"channel"`
	StartDate   string `json:"start_date"`
	EndDate     string `json:"end_date"`
	Days        int    `json:"days"`
	RowsWritten int    `json:"rows_written"`
}

// @Summary		List Sync Checkpoints
// @Description	Lists ingestion watermarks, last execution statuses, and errors across channels and sellers.
// @Tags			a-root-sync
// @ID				Sync__listCheckpoints
// @Produce		json
// @Param			channel		query	string	false	"Channel filter"
// @Param			seller_id	query	string	false	"Seller ID filter"
// @Security		Bearer
// @Success		200	{array}		SyncCheckpointOut
// @Failure		500	{object}	fext.Fail
// @Router			/root/api/v1/sync/checkpoints [get]
func ListSyncCheckpoints(c fiber.Ctx) error {
	channel := strings.TrimSpace(c.Query("channel"))
	sellerID := strings.TrimSpace(c.Query("seller_id"))
	list, err := db.ListSyncCheckpoints(db.Tx, channel, sellerID)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.OperationFailed, Message: "Failed to list sync checkpoints", System: err}
	}
	out := make([]SyncCheckpointOut, len(list))
	for i, cp := range list {
		out[i] = SyncCheckpointOut{
			ID:         cp.ID,
			Channel:    cp.Channel,
			SellerID:   cp.SellerID,
			BizType:    cp.BizType,
			CursorTime: cp.CursorTime,
			LastRunAt:  cp.LastRunAt,
			LastStatus: cp.LastStatus,
			LastCount:  cp.LastCount,
			LastError:  cp.LastError,
			UpdatedAt:  cp.UpdatedAt,
		}
	}
	return c.JSON(out)
}

// @Summary		Trigger Manual Channel Sync
// @Description	Validates parameters, acquires an auto-renewing Redis re-entry lock, and launches an asynchronous incremental, backfill, or reconcile sync task for xhs or private_site.
// @Tags			a-root-sync
// @ID				Sync__trigger
// @Accept			json
// @Produce		json
// @Param			data	body	SyncTriggerIn	true	"Sync trigger parameters"
// @Security		Bearer
// @Success		202	{object}	SyncTriggerOut
// @Failure		400	{object}	fext.Fail
// @Failure		409	{object}	fext.Fail
// @Failure		500	{object}	fext.Fail
// @Failure		503	{object}	fext.Fail
// @Router			/root/api/v1/sync/trigger [post]
func TriggerSync(c fiber.Ctx) error {
	d, err := fext.BodyVarser[SyncTriggerIn](c)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: err.Error()}
	}

	channel := strings.ToLower(strings.TrimSpace(d.Channel))
	if channel == "" {
		channel = db.ChannelXHS
	}
	switch channel {
	case db.ChannelXHS:
		if !conf.App.XHSEnabled {
			return &fext.Fail{
				Status:  fiber.StatusServiceUnavailable,
				Code:    internal.XHSDisabled,
				Message: "Xiaohongshu integration is disabled",
			}
		}
		if err := conf.App.ValidateXHSConfig(); err != nil {
			return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: err.Error()}
		}
	case db.ChannelPrivateSite:
		if !conf.App.PrivateSiteEnabled {
			return &fext.Fail{
				Status:  fiber.StatusServiceUnavailable,
				Code:    internal.PrivateSiteDisabled,
				Message: "Enterprise private-site integration is disabled",
			}
		}
		if err := conf.App.ValidatePrivateSiteConfig(); err != nil {
			return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: err.Error()}
		}
	default:
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: "channel must be xhs or private_site"}
	}

	mode := strings.ToLower(strings.TrimSpace(d.Mode))
	sellerID := strings.TrimSpace(d.SellerID)

	var fromT, toT time.Time
	if mode == "backfill" {
		fromT, err = task.ParseSyncTime(d.From, false)
		if err != nil {
			return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: fmt.Sprintf("invalid from: %v", err)}
		}
		toT, err = task.ParseSyncTime(d.To, true)
		if err != nil {
			return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: fmt.Sprintf("invalid to: %v", err)}
		}
		if !toT.After(fromT) {
			return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: "to must be after from"}
		}
		if toT.Sub(fromT) > time.Duration(revenue.MaxRangeDays)*24*time.Hour {
			return &fext.Fail{
				Status:  fiber.StatusBadRequest,
				Code:    internal.InvalidData,
				Message: fmt.Sprintf("backfill range must not exceed %d days", revenue.MaxRangeDays),
			}
		}
	}

	lookback := d.LookbackDays
	if lookback <= 0 {
		lookback = ingest.DefaultLookback
	}

	lockTarget := sellerID
	if channel == db.ChannelPrivateSite {
		lockTarget = task.ResolvePrivateSiteSeller(sellerID)
	} else if lockTarget == "" {
		lockTarget = "all"
	}
	syncFailCode := internal.XHSSyncFailed
	if channel == db.ChannelPrivateSite {
		syncFailCode = internal.PrivateSiteSyncFailed
	}
	lockKey := fmt.Sprintf("%s%s:%s:%s", syncTriggerLockPrefix, channel, mode, lockTarget)
	var unlock func(context.Context) error
	if db.Rx != nil {
		locker := ingeststore.NewRedisLocker(db.Rx)
		var acquired bool
		unlock, acquired, err = locker.TryLockWithRenew(c.Context(), lockKey, syncTriggerLockTTL)
		if err != nil {
			return &fext.Fail{Status: fiber.StatusInternalServerError, Code: syncFailCode, Message: "Failed to acquire sync trigger lock", System: err}
		}
		if !acquired {
			return &fext.Fail{Status: fiber.StatusConflict, Code: internal.XHSSyncLocked, Message: "A sync task with the same channel, mode, and seller is already running"}
		}
	}

	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Errorf("[root][sync] panic in async sync channel=%s mode=%s seller=%s: %v", channel, mode, sellerID, r)
			}
			if unlock != nil {
				_ = unlock(context.Background())
			}
		}()

		var runErr error
		switch channel {
		case db.ChannelXHS:
			switch mode {
			case "inc":
				runErr = task.RunXHSIncremental(sellerID)
			case "backfill":
				runErr = task.RunXHSBackfill(sellerID, fromT, toT)
			case "reconcile":
				runErr = task.RunXHSReconcile(sellerID, lookback)
			}
		case db.ChannelPrivateSite:
			switch mode {
			case "inc":
				runErr = task.RunPrivateSiteIncremental(sellerID)
			case "backfill":
				runErr = task.RunPrivateSiteBackfill(sellerID, fromT, toT)
			case "reconcile":
				runErr = task.RunPrivateSiteReconcile(sellerID, lookback)
			}
		}
		if runErr != nil {
			log.Errorf("[root][sync] async sync channel=%s mode=%s seller=%s finished with error: %v", channel, mode, sellerID, runErr)
		} else {
			log.Infof("[root][sync] async sync channel=%s mode=%s seller=%s completed", channel, mode, sellerID)
		}
	}()

	fext.Status(c, fiber.StatusAccepted)
	return c.JSON(SyncTriggerOut{
		Accepted: true,
		Channel:  channel,
		Mode:     mode,
		SellerID: sellerID,
		Message:  "sync task accepted",
	})
}

// @Summary		Rebuild DWS Revenue Daily Table
// @Description	Recomputes dws_revenue_daily for an inclusive YYYY-MM-DD date range (max 366 days) for xhs, private_site, or all channels under a Redis distributed lock.
// @Tags			a-root-sync
// @ID				Sync__rebuildDws
// @Accept			json
// @Produce		json
// @Param			data	body	RebuildDWSIn	true	"Date range and optional channel to rebuild"
// @Security		Bearer
// @Success		200	{object}	RebuildDWSOut
// @Failure		400	{object}	fext.Fail
// @Failure		409	{object}	fext.Fail
// @Failure		500	{object}	fext.Fail
// @Router			/root/api/v1/sync/rebuild-dws [post]
func RebuildDWS(c fiber.Ctx) error {
	d, err := fext.BodyVarser[RebuildDWSIn](c)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: err.Error()}
	}
	dates, err := revenue.DateRange(d.StartDate, d.EndDate)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: err.Error()}
	}
	if len(dates) > revenue.MaxRangeDays {
		return &fext.Fail{
			Status:  fiber.StatusBadRequest,
			Code:    internal.InvalidData,
			Message: fmt.Sprintf("date range spans %d days, exceeding maximum %d days", len(dates), revenue.MaxRangeDays),
		}
	}

	channel := strings.ToLower(strings.TrimSpace(d.Channel))
	if channel == "" {
		channel = db.ChannelXHS
	}
	var targets []string
	switch channel {
	case db.ChannelXHS, db.ChannelPrivateSite:
		targets = []string{channel}
	case "all":
		targets = []string{db.ChannelXHS, db.ChannelPrivateSite}
	default:
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: "channel must be xhs, private_site, or all"}
	}

	ctx, cancel := context.WithTimeout(c.Context(), dwsHTTPRebuildTimeout)
	defer cancel()
	totalRows := 0
	for _, ch := range targets {
		rows, rerr := task.RebuildChannelDWSDates(ctx, ch, dates)
		if rerr != nil {
			if errors.Is(rerr, ingest.ErrSyncLocked) {
				return &fext.Fail{Status: fiber.StatusConflict, Code: internal.XHSSyncLocked, Message: "DWS rebuild is already running", System: rerr}
			}
			failCode := internal.XHSSyncFailed
			if ch == db.ChannelPrivateSite {
				failCode = internal.PrivateSiteSyncFailed
			}
			return &fext.Fail{Status: fiber.StatusInternalServerError, Code: failCode, Message: "DWS rebuild failed", System: rerr}
		}
		totalRows += rows
	}
	return c.JSON(RebuildDWSOut{
		Channel:     channel,
		StartDate:   dates[0],
		EndDate:     dates[len(dates)-1],
		Days:        len(dates),
		RowsWritten: totalRows,
	})
}

type ReplayRawIn struct {
	Channel string `json:"channel" validate:"omitempty,oneof=xhs private_site all"`
	From    string `json:"from"    validate:"max=64"`
	To      string `json:"to"      validate:"max=64"`
}

type ReplayChannelSummary struct {
	Channel         string   `json:"channel"`
	OrdersScanned   int      `json:"orders_scanned"`
	OrdersReplayed  int      `json:"orders_replayed"`
	OrdersSkipped   int      `json:"orders_skipped"`
	RefundsScanned  int      `json:"refunds_scanned"`
	RefundsReplayed int      `json:"refunds_replayed"`
	RefundsSkipped  int      `json:"refunds_skipped"`
	AffectedDates   int      `json:"affected_dates"`
	ErrorCount      int      `json:"error_count"`
	Errors          []string `json:"errors,omitempty"`
}

type ReplayRawOut struct {
	Channel string                 `json:"channel"`
	Reports []ReplayChannelSummary `json:"reports"`
	DwsRows int                    `json:"dws_rows"`
}

// @Summary		Replay Raw Facts Offline
// @Description	Re-normalizes persisted raw_json orders and refunds offline (zero upstream API calls) and incrementally rebuilds affected dws_revenue_daily dates.
// @Tags			a-root-sync
// @ID				Sync__replayRaw
// @Accept			json
// @Produce		json
// @Param			data	body	ReplayRawIn	true	"Replay channel and optional time window"
// @Security		Bearer
// @Success		200	{object}	ReplayRawOut
// @Failure		400	{object}	fext.Fail
// @Failure		409	{object}	fext.Fail
// @Failure		500	{object}	fext.Fail
// @Router			/root/api/v1/sync/replay [post]
func ReplayRawFacts(c fiber.Ctx) error {
	d, err := fext.BodyVarser[ReplayRawIn](c)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: err.Error()}
	}
	channel := strings.ToLower(strings.TrimSpace(d.Channel))
	if channel == "" {
		channel = db.ChannelXHS
	}
	var fromPtr, toPtr *time.Time
	if strings.TrimSpace(d.From) != "" {
		t, perr := task.ParseSyncTime(d.From, false)
		if perr != nil {
			return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: fmt.Sprintf("invalid from: %v", perr)}
		}
		fromPtr = &t
	}
	if strings.TrimSpace(d.To) != "" {
		t, perr := task.ParseSyncTime(d.To, true)
		if perr != nil {
			return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: fmt.Sprintf("invalid to: %v", perr)}
		}
		toPtr = &t
	}
	if fromPtr != nil && toPtr != nil && !toPtr.After(*fromPtr) {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: "to must be after from"}
	}

	var unlock func(context.Context) error
	if db.Rx != nil {
		locker := ingeststore.NewRedisLocker(db.Rx)
		var acquired bool
		unlock, acquired, err = locker.TryLockWithRenew(c.Context(), syncTriggerLockPrefix+"replay:"+channel, syncTriggerLockTTL)
		if err != nil {
			return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.OperationFailed, Message: "Failed to acquire replay lock", System: err}
		}
		if !acquired {
			return &fext.Fail{Status: fiber.StatusConflict, Code: internal.XHSSyncLocked, Message: "A raw_json replay task is already running for this channel"}
		}
		defer func() {
			if unlock != nil {
				_ = unlock(context.Background())
			}
		}()
	}

	ctx, cancel := context.WithTimeout(c.Context(), 15*time.Minute)
	defer cancel()
	reports, dwsRows, rerr := task.RunRawReplay(ctx, channel, fromPtr, toPtr)
	if rerr != nil {
		if errors.Is(rerr, ingest.ErrSyncLocked) {
			return &fext.Fail{Status: fiber.StatusConflict, Code: internal.XHSSyncLocked, Message: "DWS rebuild lock is busy", System: rerr}
		}
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.OperationFailed, Message: "Offline raw_json replay failed", System: rerr}
	}

	summaries := make([]ReplayChannelSummary, 0, len(reports))
	for _, rep := range reports {
		var sampleErrs []string
		if len(rep.Errors) > 0 {
			limit := len(rep.Errors)
			if limit > 20 {
				limit = 20
			}
			sampleErrs = append([]string(nil), rep.Errors[:limit]...)
			log.Warnf("[root][sync] replay channel=%s encountered %d row error(s); first=%s", rep.Channel, len(rep.Errors), rep.Errors[0])
		}
		summaries = append(summaries, ReplayChannelSummary{
			Channel:         rep.Channel,
			OrdersScanned:   rep.OrdersScanned,
			OrdersReplayed:  rep.OrdersReplayed,
			OrdersSkipped:   rep.OrdersSkipped,
			RefundsScanned:  rep.RefundsScanned,
			RefundsReplayed: rep.RefundsReplayed,
			RefundsSkipped:  rep.RefundsSkipped,
			AffectedDates:   len(rep.AffectedDates),
			ErrorCount:      len(rep.Errors),
			Errors:          sampleErrs,
		})
	}
	return c.JSON(ReplayRawOut{
		Channel: channel,
		Reports: summaries,
		DwsRows: dwsRows,
	})
}

type XHSEnrichmentTriggerIn struct {
	Target       string `json:"target"        validate:"required,oneof=product inventory settlement cps"`
	SellerID     string `json:"seller_id"     validate:"max=64"`
	Month        string `json:"month"         validate:"max=7"` // optional YYYY-MM for settlement
	LookbackDays int    `json:"lookback_days" validate:"gte=0,lte=90"`
	Limit        int    `json:"limit"         validate:"gte=0,lte=1000"`
}

type XHSEnrichmentTriggerOut struct {
	Accepted bool   `json:"accepted"`
	Target   string `json:"target"`
	SellerID string `json:"seller_id,omitempty"`
	Month    string `json:"month,omitempty"`
	Message  string `json:"message"`
}

// @Summary		Trigger XHS P1 Enrichment Sync
// @Description	Launches an asynchronous XHS product catalog, monthly settlement bill, or KOL CPS commission sync guarded by a Redis lock.
// @Tags			a-root-sync
// @ID				Sync__triggerXHSEnrichment
// @Accept			json
// @Produce		json
// @Param			data	body	XHSEnrichmentTriggerIn	true	"Enrichment target and optional filters"
// @Security		Bearer
// @Success		202	{object}	XHSEnrichmentTriggerOut
// @Failure		400	{object}	fext.Fail
// @Failure		409	{object}	fext.Fail
// @Failure		500	{object}	fext.Fail
// @Failure		503	{object}	fext.Fail
// @Router			/root/api/v1/sync/xhs-enrichment [post]
func TriggerXHSEnrichment(c fiber.Ctx) error {
	d, err := fext.BodyVarser[XHSEnrichmentTriggerIn](c)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: err.Error()}
	}
	if !conf.App.XHSEnabled {
		return &fext.Fail{Status: fiber.StatusServiceUnavailable, Code: internal.XHSDisabled, Message: "Xiaohongshu integration is disabled"}
	}
	if err := conf.App.ValidateXHSConfig(); err != nil {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: err.Error()}
	}
	target := strings.ToLower(strings.TrimSpace(d.Target))
	sellerID := strings.TrimSpace(d.SellerID)
	month := strings.TrimSpace(d.Month)
	if target == "settlement" && month != "" {
		if _, merr := revenue.DaysInMonth(month); merr != nil {
			return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: "month must be YYYY-MM"}
		}
	}
	lookback := d.LookbackDays
	if lookback <= 0 {
		lookback = 30
	}
	limit := d.Limit
	if limit <= 0 {
		limit = 200
	}

	lockTarget := sellerID
	if lockTarget == "" {
		lockTarget = "all"
	}
	lockKey := fmt.Sprintf("%sxhs:enrich:%s:%s", syncTriggerLockPrefix, target, lockTarget)
	var unlock func(context.Context) error
	if db.Rx != nil {
		locker := ingeststore.NewRedisLocker(db.Rx)
		var acquired bool
		unlock, acquired, err = locker.TryLockWithRenew(c.Context(), lockKey, syncTriggerLockTTL)
		if err != nil {
			return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.XHSSyncFailed, Message: "Failed to acquire enrichment lock", System: err}
		}
		if !acquired {
			return &fext.Fail{Status: fiber.StatusConflict, Code: internal.XHSSyncLocked, Message: "An XHS enrichment sync task is already running"}
		}
	}

	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Errorf("[root][sync] panic in async xhs enrichment target=%s: %v", target, r)
			}
			if unlock != nil {
				_ = unlock(context.Background())
			}
		}()
		var runErr error
		switch target {
		case "product":
			_, runErr = task.RunXHSProductCatalogSync(sellerID)
		case "inventory":
			_, runErr = task.RunXHSInventorySnapshotSync(sellerID)
		case "settlement":
			_, runErr = task.RunXHSSettlementSync(sellerID, month)
		case "cps":
			_, runErr = task.RunXHSCpsSync(sellerID, lookback, limit)
		}
		if runErr != nil {
			log.Errorf("[root][sync] async xhs enrichment target=%s seller=%s error: %v", target, sellerID, runErr)
		} else {
			log.Infof("[root][sync] async xhs enrichment target=%s seller=%s completed", target, sellerID)
		}
	}()

	fext.Status(c, fiber.StatusAccepted)
	return c.JSON(XHSEnrichmentTriggerOut{
		Accepted: true,
		Target:   target,
		SellerID: sellerID,
		Month:    month,
		Message:  "xhs enrichment task accepted",
	})
}
