package task

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/client/private_site"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/conf"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/db"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/service/ingest"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/service/ingest/store"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/service/revenue"

	"github.com/gofiber/fiber/v3/log"
)

type privateSiteRuntime struct {
	client *private_site.Client
	syncer *ingest.Syncer
}

func newPrivateSiteRuntime() (*privateSiteRuntime, error) {
	if !conf.App.PrivateSiteEnabled {
		return nil, fmt.Errorf("private_site integration is disabled (set private_site.enabled=true in conf.toml)")
	}
	if err := conf.App.ValidatePrivateSiteConfig(); err != nil {
		return nil, err
	}
	cli := private_site.NewClient(private_site.Config{
		BaseURL:          conf.App.PrivateSiteBaseURL,
		AuthHeader:       conf.App.PrivateSiteAuthHeader,
		AuthScheme:       conf.App.PrivateSiteAuthScheme,
		APIToken:         conf.App.PrivateSiteAPIToken,
		SellerID:         conf.App.PrivateSiteSellerID,
		OrdersPath:       conf.App.PrivateSiteOrdersPath,
		OrderDetailPath:  conf.App.PrivateSiteOrderDetailPath,
		RefundsPath:      conf.App.PrivateSiteRefundsPath,
		RefundDetailPath: conf.App.PrivateSiteRefundDetailPath,
		AmountUnit:       conf.App.PrivateSiteAmountUnit,
		QPSLimit:         conf.App.PrivateSiteQPSLimit,
		Timeout:          time.Duration(conf.App.PrivateSiteTimeoutSeconds) * time.Second,
	})
	locker := store.NewRedisLocker(db.Rx)
	conn := ingest.NewPrivateSiteConnector(cli)
	repo := store.NewGormRepository(db.Tx)
	syncer := ingest.NewSyncer(conn, repo, locker)
	return &privateSiteRuntime{
		client: cli,
		syncer: syncer,
	}, nil
}

// ResolvePrivateSiteSeller returns the canonical seller ID used for private_site sync tasks and locks.
func ResolvePrivateSiteSeller(sellerID string) string {
	if s := strings.TrimSpace(sellerID); s != "" {
		return s
	}
	if s := strings.TrimSpace(conf.App.PrivateSiteSellerID); s != "" {
		return s
	}
	return "default"
}

func resolvePrivateSiteSeller(sellerID string) string {
	return ResolvePrivateSiteSeller(sellerID)
}

// PrivateSiteIncrementalSync runs scheduled incremental order & after-sale sync for the enterprise private site.
func PrivateSiteIncrementalSync() {
	if !conf.App.PrivateSiteEnabled {
		return
	}
	if err := RunPrivateSiteIncremental(""); err != nil {
		log.Errorf("[task][private_site] incremental sync error: %v", err)
	}
}

// PrivateSiteReconcileSync runs scheduled T-1..T-7 backfill reconciliation for the enterprise private site.
func PrivateSiteReconcileSync() {
	if !conf.App.PrivateSiteEnabled {
		return
	}
	if err := RunPrivateSiteReconcile("", ingest.DefaultLookback); err != nil {
		log.Errorf("[task][private_site] reconcile sync error: %v", err)
	}
}

// RunPrivateSiteIncremental executes incremental sync for sellerID (or configured default seller).
func RunPrivateSiteIncremental(sellerID string) error {
	rt, err := newPrivateSiteRuntime()
	if err != nil {
		return err
	}
	sid := resolvePrivateSiteSeller(sellerID)
	sum, err := rt.syncer.RunIncremental(context.Background(), sid)
	if err != nil {
		log.Errorf("[task][private_site] incremental seller=%s failed: %v", sid, err)
		return err
	}
	affected := make(map[string]struct{})
	if sum != nil {
		addDatesToSet(affected, sum.AffectedDates)
		log.Infof("[task][private_site] incremental seller=%s ok: orders=%d refunds=%d", sid, sum.OrdersSynced, sum.RefundSynced)
	}
	rebuildAffectedDWSForChannelBestEffort(db.ChannelPrivateSite, affected)
	return nil
}

// RunPrivateSiteBackfill executes historical backfill across [from, to] for the private site.
func RunPrivateSiteBackfill(sellerID string, from, to time.Time) error {
	rt, err := newPrivateSiteRuntime()
	if err != nil {
		return err
	}
	sid := resolvePrivateSiteSeller(sellerID)
	sum, err := rt.syncer.RunBackfill(context.Background(), sid, from, to)
	if err != nil {
		log.Errorf("[task][private_site] backfill seller=%s [%s..%s] failed: %v", sid, from.Format(time.RFC3339), to.Format(time.RFC3339), err)
		return err
	}
	affected := make(map[string]struct{})
	if sum != nil {
		addDatesToSet(affected, sum.AffectedDates)
		log.Infof("[task][private_site] backfill seller=%s [%s..%s] ok: orders=%d refunds=%d",
			sid, from.Format(time.RFC3339), to.Format(time.RFC3339), sum.OrdersSynced, sum.RefundSynced)
	}
	loc := revenue.ShanghaiLocation()
	if rangeDates, derr := revenue.DateRange(from.In(loc).Format("2006-01-02"), to.In(loc).Format("2006-01-02")); derr == nil {
		addDatesToSet(affected, rangeDates)
	}
	rebuildAffectedDWSForChannelBestEffort(db.ChannelPrivateSite, affected)
	return nil
}

// RunPrivateSiteReconcile executes T-lookbackDays..now backfill reconciliation for the private site.
func RunPrivateSiteReconcile(sellerID string, lookbackDays int) error {
	rt, err := newPrivateSiteRuntime()
	if err != nil {
		return err
	}
	if lookbackDays <= 0 {
		lookbackDays = ingest.DefaultLookback
	}
	sid := resolvePrivateSiteSeller(sellerID)
	sum, err := rt.syncer.RunReconcile(context.Background(), sid, lookbackDays)
	if err != nil {
		log.Errorf("[task][private_site] reconcile seller=%s failed: %v", sid, err)
		return err
	}
	affected := make(map[string]struct{})
	if sum != nil {
		addDatesToSet(affected, sum.AffectedDates)
		log.Infof("[task][private_site] reconcile seller=%s ok: orders=%d refunds=%d", sid, sum.OrdersSynced, sum.RefundSynced)
	}
	now := time.Now().In(revenue.ShanghaiLocation())
	if rangeDates, derr := revenue.DateRange(now.AddDate(0, 0, -lookbackDays).Format("2006-01-02"), now.Format("2006-01-02")); derr == nil {
		addDatesToSet(affected, rangeDates)
	}
	rebuildAffectedDWSForChannelBestEffort(db.ChannelPrivateSite, affected)
	return nil
}

// SyncPrivateSiteFromFlags dispatches CLI -sync -sync-target=private_site invocations using conf.Flag options.
func SyncPrivateSiteFromFlags() error {
	mode := strings.ToLower(strings.TrimSpace(conf.Flag.SyncMode))
	seller := strings.TrimSpace(conf.Flag.SyncSeller)
	switch mode {
	case "", "inc", "incremental":
		return RunPrivateSiteIncremental(seller)
	case "reconcile":
		return RunPrivateSiteReconcile(seller, ingest.DefaultLookback)
	case "backfill":
		from, err := parseCLITime(conf.Flag.SyncFrom, false)
		if err != nil {
			return fmt.Errorf("invalid -sync-from %q: %w", conf.Flag.SyncFrom, err)
		}
		to, err := parseCLITime(conf.Flag.SyncTo, true)
		if err != nil {
			return fmt.Errorf("invalid -sync-to %q: %w", conf.Flag.SyncTo, err)
		}
		return RunPrivateSiteBackfill(seller, from, to)
	default:
		return fmt.Errorf("unsupported -sync-mode %q (want inc | backfill | reconcile)", mode)
	}
}
