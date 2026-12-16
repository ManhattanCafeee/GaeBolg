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
