package task

import (
	"strings"
	"testing"

	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/conf"
)

func TestSyncGuardsAndErrors(t *testing.T) {
	origTarget := conf.Flag.SyncTarget
	origMode := conf.Flag.SyncMode
	origFrom := conf.Flag.SyncFrom
	origTo := conf.Flag.SyncTo
	origEnabled := conf.App.XHSEnabled
	t.Cleanup(func() {
		conf.Flag.SyncTarget = origTarget
		conf.Flag.SyncMode = origMode
		conf.Flag.SyncFrom = origFrom
		conf.Flag.SyncTo = origTo
		conf.App.XHSEnabled = origEnabled
	})

	t.Run("unknown sync target returns error", func(t *testing.T) {
		conf.Flag.SyncTarget = "bogus"
		err := Sync()
		if err == nil || !strings.Contains(err.Error(), "unknown -sync-target") {
			t.Fatalf("expected unknown target error, got: %v", err)
		}
	})

	t.Run("xhs target blocked when xhs.enabled=false", func(t *testing.T) {
		conf.App.XHSEnabled = false
		conf.Flag.SyncTarget = "xhs"
		err := Sync()
		if err == nil || !strings.Contains(err.Error(), "xhs.enabled is false") {
			t.Fatalf("expected disabled xhs error, got: %v", err)
		}
	})

	t.Run("xhs auth code exchange blocked when xhs.enabled=false", func(t *testing.T) {
		conf.App.XHSEnabled = false
		if _, err := XHSExchangeAuthCode("code-123"); err == nil || !strings.Contains(err.Error(), "disabled") {
			t.Fatalf("expected disabled error for XHSExchangeAuthCode, got: %v", err)
		}
	})

	t.Run("xhs backfill rejects invalid date format", func(t *testing.T) {
		conf.App.XHSEnabled = true
		conf.Flag.SyncTarget = "xhs"
		conf.Flag.SyncMode = "backfill"
		conf.Flag.SyncFrom = "bad-date"
		conf.Flag.SyncTo = "2026-12-01"
		err := Sync()
		if err == nil || !strings.Contains(err.Error(), "invalid -sync-from") {
			t.Fatalf("expected invalid -sync-from error, got: %v", err)
		}
	})
}
