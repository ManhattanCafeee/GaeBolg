package task

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/conf"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/db"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/service/ingest"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/service/ingest/store"

	"github.com/gofiber/fiber/v3/log"
)

// ReplayRawFromFlags replays persisted raw_json orders & refunds based on CLI flags
// (-sync-channel xhs|private_site|all, optional -sync-from / -sync-to) and rebuilds affected DWS dates.
func ReplayRawFromFlags() error {
	ch := strings.ToLower(strings.TrimSpace(conf.Flag.SyncChannel))
	if ch == "" {
		ch = "all"
	}
	var fromPtr, toPtr *time.Time
	if strings.TrimSpace(conf.Flag.SyncFrom) != "" {
		t, err := ParseSyncTime(conf.Flag.SyncFrom, false)
		if err != nil {
			return fmt.Errorf("invalid -sync-from: %w", err)
		}
		fromPtr = &t
	}
	if strings.TrimSpace(conf.Flag.SyncTo) != "" {
		t, err := ParseSyncTime(conf.Flag.SyncTo, true)
		if err != nil {
			return fmt.Errorf("invalid -sync-to: %w", err)
		}
		toPtr = &t
	}
	if fromPtr != nil && toPtr != nil && !toPtr.After(*fromPtr) {
		return fmt.Errorf("-sync-to must be after -sync-from")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	reports, dwsRows, err := RunRawReplay(ctx, ch, fromPtr, toPtr)
	if err != nil {
		return err
	}
	for _, rep := range reports {
		log.Infof("[task][replay] channel=%s orders=%d/%d refunds=%d/%d affected_dates=%d errors=%d",
			rep.Channel, rep.OrdersReplayed, rep.OrdersScanned, rep.RefundsReplayed, rep.RefundsScanned, len(rep.AffectedDates), len(rep.Errors))
	}
	log.Infof("[task][replay] completed DWS rebuild rows=%d", dwsRows)
	return nil
}

// RunRawReplay re-normalizes stored raw_json facts offline for channel ("xhs"|"private_site"|"all")
// and rebuilds dws_revenue_daily for all affected dates.
func RunRawReplay(ctx context.Context, channel string, from, to *time.Time) ([]*ingest.ReplayReport, int, error) {
	if db.Tx == nil {
		return nil, 0, fmt.Errorf("database connection is nil")
	}
	ch := strings.ToLower(strings.TrimSpace(channel))
	if ch == "" {
		ch = db.ChannelXHS
	}
	var channels []string
	switch ch {
	case db.ChannelXHS, db.ChannelPrivateSite:
		channels = []string{ch}
	case "all":
		channels = []string{db.ChannelXHS, db.ChannelPrivateSite}
	default:
		return nil, 0, fmt.Errorf("unsupported replay channel %q (want xhs | private_site | all)", channel)
	}

	repo := store.NewGormRepository(db.Tx)
	engine := ingest.NewReplayEngine(repo, ingest.ReplayConfig{
		XHSRefundAmountUnit:   conf.App.XHSRefundAmountUnit,
		PrivateSiteAmountUnit: conf.App.PrivateSiteAmountUnit,
		RevenueTimeBasis:      conf.App.XHSRevenueTimeBasis,
	})

	var reports []*ingest.ReplayReport
	totalDWS := 0
	for _, target := range channels {
		rep, err := engine.ReplayChannel(ctx, target, from, to)
		if err != nil {
			return reports, totalDWS, fmt.Errorf("replay %s: %w", target, err)
		}
		reports = append(reports, rep)
		if len(rep.AffectedDates) > 0 {
			rows, rerr := RebuildChannelDWSDates(ctx, target, rep.AffectedDates)
			if rerr != nil {
				return reports, totalDWS, fmt.Errorf("rebuild dws after replay %s: %w", target, rerr)
			}
			totalDWS += rows
		}
	}
	return reports, totalDWS, nil
}
