// Package task
package task

import (
	"fmt"
	"strings"

	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/conf"

	"github.com/robfig/cron/v3"
)

var dispatchSchedulerStarted bool

func Sync() error {
	target := strings.ToLower(strings.TrimSpace(conf.Flag.SyncTarget))
	if target == "" {
		target = "all"
	}
	switch target {
	case "rate":
		Rate()
		return nil
	case "xhs":
		if !conf.App.XHSEnabled {
			return fmt.Errorf("xhs sync requested but xhs.enabled is false")
		}
		return SyncXHSFromFlags()
	case "private_site":
		if !conf.App.PrivateSiteEnabled {
			return fmt.Errorf("private_site sync requested but private_site.enabled is false")
		}
		return SyncPrivateSiteFromFlags()
	case "dws":
		return RebuildDWSFromFlags()
	case "all":
		Rate()
		var firstErr error
		if conf.App.XHSEnabled {
			if err := SyncXHSFromFlags(); err != nil && firstErr == nil {
				firstErr = err
			}
		}
		if conf.App.PrivateSiteEnabled {
			if err := SyncPrivateSiteFromFlags(); err != nil && firstErr == nil {
				firstErr = err
			}
		}
		return firstErr
	default:
		return fmt.Errorf("unknown -sync-target %q (want all | rate | xhs | private_site | dws)", target)
	}
}

func Setup() {
	schedule := cron.New(cron.WithSeconds())
	schedule.AddFunc("0 0 0,12 * * ?", Rate)
	if conf.App.XHSEnabled {
		// Token keep-alive every 20 minutes (honors XHS <=30min refresh rule).
		schedule.AddFunc("0 */20 * * * ?", XHSRefreshTokens)
		// Incremental order & after-sale sync every 6 minutes (respects >=5min polling guideline).
		schedule.AddFunc("0 */6 * * * ?", XHSIncrementalSync)
		// Daily T-1..T-7 backfill reconciliation at 02:15 local time.
		schedule.AddFunc("0 15 2 * * ?", XHSReconcileSync)
	}
	if conf.App.PrivateSiteEnabled {
		// Incremental order & after-sale sync every 6 minutes.
		schedule.AddFunc("0 */6 * * * ?", PrivateSiteIncrementalSync)
		// Daily T-1..T-7 backfill reconciliation at 02:25 local time (staggered after XHS).
		schedule.AddFunc("0 25 2 * * ?", PrivateSiteReconcileSync)
	}
	schedule.Start()
}
