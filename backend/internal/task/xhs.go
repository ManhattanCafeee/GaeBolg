package task

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/client/xhs"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/conf"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/db"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/service/ingest"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/service/ingest/store"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/service/revenue"
	revstore "github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/service/revenue/store"

	"github.com/gofiber/fiber/v3/log"
	"github.com/shopspring/decimal"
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
		Gateway:              conf.App.XHSGateway,
		AppID:                conf.App.XHSAppID,
		AppSecret:            conf.App.XHSAppSecret,
		RedirectURI:          conf.App.XHSRedirectURI,
		QPSLimit:             conf.App.XHSQPSLimit,
		AfterSaleTimeUnit:    conf.App.XHSAfterSaleTimeUnit,
		RefundAmountUnit:     conf.App.XHSRefundAmountUnit,
		ProductListMethod:    conf.App.XHSProductListMethod,
		SettlementBillMethod: conf.App.XHSSettlementBillMethod,
		CpsDetailMethod:      conf.App.XHSCpsDetailMethod,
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

// XHSForceRefreshToken manually forces a token refresh for sellerID under the distributed refresh lock.
func XHSForceRefreshToken(sellerID string) (*xhs.TokenRecord, error) {
	rt, err := newXHSRuntime()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return rt.tokens.ForceRefresh(ctx, strings.TrimSpace(sellerID))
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

const (
	dwsRebuildLockKeyPrefix = "dws:rebuild:lock:"
	dwsRebuildLockTTL       = 10 * time.Minute
	dwsRebuildTimeout       = 10 * time.Minute
)

// RevenueEngineConfig builds and validates a revenue.EngineConfig from loaded conf.App settings.
func RevenueEngineConfig() (revenue.EngineConfig, error) {
	cfg := revenue.DefaultEngineConfig()

	basis := strings.ToLower(strings.TrimSpace(conf.App.XHSRevenueTimeBasis))
	switch basis {
	case "", revenue.TimeBasisPaidTime:
		cfg.RevenueTimeBasis = revenue.TimeBasisPaidTime
	case revenue.TimeBasisOrderTime:
		cfg.RevenueTimeBasis = revenue.TimeBasisOrderTime
	default:
		return cfg, fmt.Errorf("invalid xhs.revenue_time_basis %q (want paid_time | order_time)", conf.App.XHSRevenueTimeBasis)
	}

	rateRaw := strings.TrimSpace(conf.App.XHSServiceFeeRate)
	if rateRaw != "" {
		r, err := decimal.NewFromString(rateRaw)
		if err != nil || r.IsNegative() || r.GreaterThan(decimal.NewFromInt(1)) {
			return cfg, fmt.Errorf("invalid xhs.service_fee_rate %q (must be a decimal between 0 and 1)", conf.App.XHSServiceFeeRate)
		}
		cfg.ServiceFeeRates[revenue.ChannelXHS] = r
	}

	// Best-effort load configurable freight-cost estimation rates from system_configs.
	if db.Tx != nil {
		var sysCfg db.SystemConfig
		if err := db.Tx.Where("config_key = ?", "revenue.freight_cost_rates").First(&sysCfg).Error; err == nil && strings.TrimSpace(sysCfg.Value) != "" {
			var items []struct {
				Channel           string          `json:"channel"`
				ForwardPerPackage decimal.Decimal `json:"forward_per_package"`
				ReversePerRefund  decimal.Decimal `json:"reverse_per_refund"`
			}
			if uerr := json.Unmarshal([]byte(sysCfg.Value), &items); uerr == nil && len(items) > 0 {
				cfg.FreightCostRates = make(map[string]revenue.FreightCostRate, len(items))
				for _, it := range items {
					if ch := strings.TrimSpace(it.Channel); ch != "" {
						cfg.FreightCostRates[ch] = revenue.FreightCostRate{
							ForwardPerPackage: it.ForwardPerPackage,
							ReversePerRefund:  it.ReversePerRefund,
						}
					}
				}
			}
		}
	}
	return cfg, nil
}

// RebuildChannelDWSDates incrementally rebuilds dws_revenue_daily for channel and the specified YYYY-MM-DD dates,
// guarded by a channel-scoped Redis distributed lock when Redis is initialized.
func RebuildChannelDWSDates(ctx context.Context, channel string, dates []string) (int, error) {
	ch := strings.TrimSpace(channel)
	if ch == "" {
		return 0, fmt.Errorf("channel is required for DWS rebuild")
	}
	if len(dates) == 0 {
		return 0, nil
	}
	cfg, err := RevenueEngineConfig()
	if err != nil {
		return 0, err
	}
	if db.Tx == nil {
		return 0, fmt.Errorf("database connection is not initialized")
	}
	if db.Rx != nil {
		locker := store.NewRedisLocker(db.Rx)
		lockKey := dwsRebuildLockKeyPrefix + ch
		unlock, acquired, lerr := locker.TryLock(ctx, lockKey, dwsRebuildLockTTL)
		if lerr != nil {
			return 0, fmt.Errorf("acquire dws rebuild lock %s: %w", lockKey, lerr)
		}
		if !acquired {
			return 0, fmt.Errorf("%w: %s", ingest.ErrSyncLocked, lockKey)
		}
		defer func() {
			_ = unlock(context.Background())
		}()
	}

	rebuilder := revenue.NewDwsRebuilder(revstore.NewGormRepository(db.Tx), cfg)
	rows, err := rebuilder.RebuildDates(ctx, ch, dates)
	if err != nil {
		return rows, err
	}
	log.Infof("[task][dws] rebuilt %d rows for channel=%s dates=%d", rows, ch, len(dates))
	return rows, nil
}

// RebuildChannelDWSRange rebuilds dws_revenue_daily for channel across inclusive [startDate, endDate] (YYYY-MM-DD).
func RebuildChannelDWSRange(ctx context.Context, channel, startDate, endDate string) (int, error) {
	dates, err := revenue.DateRange(startDate, endDate)
	if err != nil {
		return 0, err
	}
	return RebuildChannelDWSDates(ctx, channel, dates)
}

// RebuildXHSDWSDates incrementally rebuilds dws_revenue_daily for channel="xhs".
func RebuildXHSDWSDates(ctx context.Context, dates []string) (int, error) {
	return RebuildChannelDWSDates(ctx, db.ChannelXHS, dates)
}

// RebuildXHSDWSRange rebuilds dws_revenue_daily for channel="xhs" across inclusive [startDate, endDate].
func RebuildXHSDWSRange(ctx context.Context, startDate, endDate string) (int, error) {
	return RebuildChannelDWSRange(ctx, db.ChannelXHS, startDate, endDate)
}

// RebuildDWSFromFlags dispatches CLI -sync -sync-target=dws using -sync-channel / -sync-from / -sync-to.
func RebuildDWSFromFlags() error {
	if _, err := RevenueEngineConfig(); err != nil {
		return err
	}
	chFlag := strings.ToLower(strings.TrimSpace(conf.Flag.SyncChannel))
	var channels []string
	switch chFlag {
	case "", "all":
		channels = []string{db.ChannelXHS, db.ChannelPrivateSite}
	case db.ChannelXHS, db.ChannelPrivateSite:
		channels = []string{chFlag}
	default:
		return fmt.Errorf("unsupported -sync-channel %q (want all | xhs | private_site)", conf.Flag.SyncChannel)
	}

	fromRaw := strings.TrimSpace(conf.Flag.SyncFrom)
	toRaw := strings.TrimSpace(conf.Flag.SyncTo)

	var startDate, endDate string
	switch {
	case fromRaw == "" && toRaw == "":
		now := time.Now().In(revenue.ShanghaiLocation())
		endDate = now.Format("2006-01-02")
		startDate = now.AddDate(0, 0, -(ingest.DefaultLookback - 1)).Format("2006-01-02")
	case fromRaw != "" && toRaw != "":
		fromT, err := parseCLITime(fromRaw, false)
		if err != nil {
			return fmt.Errorf("invalid -sync-from %q: %w", fromRaw, err)
		}
		toT, err := parseCLITime(toRaw, true)
		if err != nil {
			return fmt.Errorf("invalid -sync-to %q: %w", toRaw, err)
		}
		loc := revenue.ShanghaiLocation()
		startDate = fromT.In(loc).Format("2006-01-02")
		endDate = toT.In(loc).Format("2006-01-02")
		if endDate < startDate {
			return fmt.Errorf("invalid dws rebuild range: -sync-to (%s) must be on or after -sync-from (%s)", endDate, startDate)
		}
	default:
		return fmt.Errorf("both -sync-from and -sync-to must be provided together (or both omitted for last %d days)", ingest.DefaultLookback)
	}

	ctx, cancel := context.WithTimeout(context.Background(), dwsRebuildTimeout)
	defer cancel()
	for _, ch := range channels {
		if _, err := RebuildChannelDWSRange(ctx, ch, startDate, endDate); err != nil {
			return err
		}
	}
	return nil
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
	affected := make(map[string]struct{})
	succeeded := 0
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
		succeeded++
		if sum != nil {
			addDatesToSet(affected, sum.AffectedDates)
		}
		log.Infof("[task][xhs] incremental seller=%s ok: orders=%d refunds=%d", sid, sum.OrdersSynced, sum.RefundSynced)
	}
	if succeeded > 0 {
		rebuildAffectedDWSBestEffort(affected)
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
	affected := make(map[string]struct{})
	succeeded := 0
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
		succeeded++
		if sum != nil {
			addDatesToSet(affected, sum.AffectedDates)
		}
		log.Infof("[task][xhs] backfill seller=%s [%s..%s] ok: orders=%d refunds=%d",
			sid, from.Format(time.RFC3339), to.Format(time.RFC3339), sum.OrdersSynced, sum.RefundSynced)
	}
	if succeeded > 0 {
		loc := revenue.ShanghaiLocation()
		if rangeDates, derr := revenue.DateRange(from.In(loc).Format("2006-01-02"), to.In(loc).Format("2006-01-02")); derr == nil {
			addDatesToSet(affected, rangeDates)
		}
		rebuildAffectedDWSBestEffort(affected)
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
	if lookbackDays <= 0 {
		lookbackDays = ingest.DefaultLookback
	}
	ctx := context.Background()
	affected := make(map[string]struct{})
	succeeded := 0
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
		succeeded++
		if sum != nil {
			addDatesToSet(affected, sum.AffectedDates)
		}
		log.Infof("[task][xhs] reconcile seller=%s ok: orders=%d refunds=%d", sid, sum.OrdersSynced, sum.RefundSynced)
	}
	if succeeded > 0 {
		now := time.Now().In(revenue.ShanghaiLocation())
		if rangeDates, derr := revenue.DateRange(now.AddDate(0, 0, -lookbackDays).Format("2006-01-02"), now.Format("2006-01-02")); derr == nil {
			addDatesToSet(affected, rangeDates)
		}
		rebuildAffectedDWSBestEffort(affected)
	}
	return firstErr
}

func addDatesToSet(dst map[string]struct{}, dates []string) {
	for _, d := range dates {
		if d != "" {
			dst[d] = struct{}{}
		}
	}
}

func rebuildAffectedDWSBestEffort(affected map[string]struct{}) {
	rebuildAffectedDWSForChannelBestEffort(db.ChannelXHS, affected)
}

func rebuildAffectedDWSForChannelBestEffort(channel string, affected map[string]struct{}) {
	if len(affected) == 0 {
		return
	}
	dates := make([]string, 0, len(affected))
	for d := range affected {
		dates = append(dates, d)
	}
	sort.Strings(dates)
	ctx, cancel := context.WithTimeout(context.Background(), dwsRebuildTimeout)
	defer cancel()
	if _, err := RebuildChannelDWSDates(ctx, channel, dates); err != nil {
		log.Errorf("[task][dws] incremental rebuild failed for channel=%s dates=%d: %v", channel, len(dates), err)
	}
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

// ParseSyncTime parses YYYY-MM-DD (in Asia/Shanghai) or RFC3339 timestamps for sync windows.
func ParseSyncTime(raw string, isEndDate bool) (time.Time, error) {
	return parseCLITime(raw, isEndDate)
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
