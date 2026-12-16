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
	case "dws":
		return RebuildDWSFromFlags()
	case "all":
		Rate()
		if conf.App.XHSEnabled {
			return SyncXHSFromFlags()
		}
		return nil
	default:
		return fmt.Errorf("unknown -sync-target %q (want all | rate | xhs | dws)", target)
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
	schedule.Start()
}
