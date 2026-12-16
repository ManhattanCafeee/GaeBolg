package task

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/client/xhs"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/conf"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/db"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/service/ingest"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/service/ingest/store"

	"github.com/gofiber/fiber/v3/log"
)

type xhsRuntime struct {
	client *xhs.Client
	tokens *xhs.TokenManager
	syncer *ingest.Syncer
}

func newXHSRuntime() (*xhsRuntime, error) {
	if !conf.App.XHSEnabled {
		return nil, fmt.Errorf("xiaohongshu integration is disabled (set xhs.enabled=true in conf.toml)")
	}
	if err := conf.App.ValidateXHSConfig(); err != nil {
		return nil, err
	}
	encSecret, err := conf.App.EffectiveXHSTokenEncSecret()
	if err != nil {
		return nil, err
	}
	client := xhs.NewClient(xhs.Config{
		Gateway:           conf.App.XHSGateway,
		AppID:             conf.App.XHSAppID,
		AppSecret:         conf.App.XHSAppSecret,
		RedirectURI:       conf.App.XHSRedirectURI,
		QPSLimit:          conf.App.XHSQPSLimit,
		AfterSaleTimeUnit: conf.App.XHSAfterSaleTimeUnit,
		RefundAmountUnit:  conf.App.XHSRefundAmountUnit,
	})
	locker := store.NewRedisLocker(db.Rx)
	tokStore := store.NewDBTokenStore(db.Tx, db.ChannelXHS, encSecret)
	tokMgr := xhs.NewTokenManager(client, tokStore, locker)
	conn := ingest.NewXHSConnector(client, tokMgr, ingest.NormalizerConfig{
		RefundAmountUnit: conf.App.XHSRefundAmountUnit,
	})
	repo := store.NewGormRepository(db.Tx)
	syncer := ingest.NewSyncer(conn, repo, locker)
	return &xhsRuntime{
		client: client,
		tokens: tokMgr,
		syncer: syncer,
	}, nil
}

// XHSExchangeAuthCode exchanges an OAuth2 callback code for tokens and persists them encrypted in channel_apps.
func XHSExchangeAuthCode(code string) (*xhs.TokenRecord, error) {
	rt, err := newXHSRuntime()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return rt.tokens.ExchangeAndSave(ctx, strings.TrimSpace(code))
}

// XHSRefreshTokens proactively refreshes any active Xiaohongshu shop token within its 30-minute renewal window.
func XHSRefreshTokens() {
	if !conf.App.XHSEnabled {
		return
	}
	rt, err := newXHSRuntime()
	if err != nil {
		log.Errorf("[task][xhs] init runtime failed: %v", err)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if err := rt.tokens.EnsureFreshAll(ctx); err != nil {
		log.Errorf("[task][xhs] token refresh pass completed with errors: %v", err)
	}
}

// XHSIncrementalSync runs incremental order and after-sale sync for all active Xiaohongshu shops.
func XHSIncrementalSync() {
	if !conf.App.XHSEnabled {
		return
	}
	if err := RunXHSIncremental(""); err != nil {
		log.Errorf("[task][xhs] incremental sync error: %v", err)
	}
}

// XHSReconcileSync runs T-1..T-7 backfill reconciliation for all active Xiaohongshu shops.
func XHSReconcileSync() {
	if !conf.App.XHSEnabled {
		return
	}
	if err := RunXHSReconcile("", ingest.DefaultLookback); err != nil {
		log.Errorf("[task][xhs] reconcile sync error: %v", err)
	}
}

// RunXHSIncremental runs incremental sync for sellerID (or all active XHS shops when sellerID is empty).
func RunXHSIncremental(sellerID string) error {
	rt, err := newXHSRuntime()
	if err != nil {
		return err
	}
	sellers, err := resolveXHSSellers(sellerID)
	if err != nil {
		return err
	}
	ctx := context.Background()
	var firstErr error
	for _, sid := range sellers {
		sum, err := rt.syncer.RunIncremental(ctx, sid)
		if err != nil {
			log.Errorf("[task][xhs] incremental seller=%s failed: %v", sid, err)
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		log.Infof("[task][xhs] incremental seller=%s ok: orders=%d refunds=%d", sid, sum.OrdersSynced, sum.RefundSynced)
	}
	return firstErr
}

// RunXHSBackfill runs historical backfill across [from, to] for sellerID (or all active XHS shops when empty).
func RunXHSBackfill(sellerID string, from, to time.Time) error {
	rt, err := newXHSRuntime()
	if err != nil {
		return err
	}
	sellers, err := resolveXHSSellers(sellerID)
	if err != nil {
		return err
	}
	ctx := context.Background()
	var firstErr error
	for _, sid := range sellers {
		sum, err := rt.syncer.RunBackfill(ctx, sid, from, to)
		if err != nil {
			log.Errorf("[task][xhs] backfill seller=%s [%s..%s] failed: %v", sid, from.Format(time.RFC3339), to.Format(time.RFC3339), err)
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		log.Infof("[task][xhs] backfill seller=%s [%s..%s] ok: orders=%d refunds=%d",
			sid, from.Format(time.RFC3339), to.Format(time.RFC3339), sum.OrdersSynced, sum.RefundSynced)
	}
	return firstErr
}

// RunXHSReconcile runs T-lookbackDays..now reconciliation for sellerID (or all active XHS shops when empty).
func RunXHSReconcile(sellerID string, lookbackDays int) error {
	rt, err := newXHSRuntime()
	if err != nil {
		return err
	}
	sellers, err := resolveXHSSellers(sellerID)
	if err != nil {
		return err
	}
	ctx := context.Background()
	var firstErr error
	for _, sid := range sellers {
		sum, err := rt.syncer.RunReconcile(ctx, sid, lookbackDays)
		if err != nil {
			log.Errorf("[task][xhs] reconcile seller=%s failed: %v", sid, err)
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		log.Infof("[task][xhs] reconcile seller=%s ok: orders=%d refunds=%d", sid, sum.OrdersSynced, sum.RefundSynced)
	}
	return firstErr
}

// SyncXHSFromFlags dispatches CLI -sync invocations for Xiaohongshu using conf.Flag options.
func SyncXHSFromFlags() error {
	mode := strings.ToLower(strings.TrimSpace(conf.Flag.SyncMode))
	seller := strings.TrimSpace(conf.Flag.SyncSeller)
	switch mode {
	case "", "inc", "incremental":
		return RunXHSIncremental(seller)
	case "reconcile":
		return RunXHSReconcile(seller, ingest.DefaultLookback)
	case "backfill":
		from, err := parseCLITime(conf.Flag.SyncFrom, false)
		if err != nil {
			return fmt.Errorf("invalid -sync-from %q: %w", conf.Flag.SyncFrom, err)
		}
		to, err := parseCLITime(conf.Flag.SyncTo, true)
		if err != nil {
			return fmt.Errorf("invalid -sync-to %q: %w", conf.Flag.SyncTo, err)
		}
		return RunXHSBackfill(seller, from, to)
	default:
		return fmt.Errorf("unsupported -sync-mode %q (want inc | backfill | reconcile)", mode)
	}
}

func resolveXHSSellers(sellerID string) ([]string, error) {
	if sellerID != "" {
		return []string{sellerID}, nil
	}
	apps, err := db.ListActiveChannelApps(db.Tx, db.ChannelXHS)
	if err != nil {
		return nil, fmt.Errorf("list active xhs channel apps: %w", err)
	}
	if len(apps) == 0 {
		log.Warnf("[task][xhs] no active Xiaohongshu shops in channel_apps; authorize via -xhs-auth-code first")
		return nil, nil
	}
	ids := make([]string, 0, len(apps))
	for _, a := range apps {
		ids = append(ids, a.SellerID)
	}
	return ids, nil
}

func parseCLITime(raw string, isEndDate bool) (time.Time, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}, fmt.Errorf("timestamp is required")
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		loc = time.Local
	}
	if d, err := time.ParseInLocation("2006-01-02", s, loc); err == nil {
		if isEndDate {
			return d.Add(24*time.Hour - time.Second), nil
		}
		return d, nil
	}
	return time.Time{}, fmt.Errorf("expected YYYY-MM-DD or RFC3339")
}
