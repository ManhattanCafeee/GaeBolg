package task

import (
	"strings"
	"testing"
	"time"

	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/conf"
)

func TestSyncGuardsAndErrors(t *testing.T) {
	origTarget := conf.Flag.SyncTarget
	origChannel := conf.Flag.SyncChannel
	origMode := conf.Flag.SyncMode
	origFrom := conf.Flag.SyncFrom
	origTo := conf.Flag.SyncTo
	origEnabled := conf.App.XHSEnabled
	origPrivEnabled := conf.App.PrivateSiteEnabled
	origBasis := conf.App.XHSRevenueTimeBasis
	origRate := conf.App.XHSServiceFeeRate
	t.Cleanup(func() {
		conf.Flag.SyncTarget = origTarget
		conf.Flag.SyncChannel = origChannel
		conf.Flag.SyncMode = origMode
		conf.Flag.SyncFrom = origFrom
		conf.Flag.SyncTo = origTo
		conf.App.XHSEnabled = origEnabled
		conf.App.PrivateSiteEnabled = origPrivEnabled
		conf.App.XHSRevenueTimeBasis = origBasis
		conf.App.XHSServiceFeeRate = origRate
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

	t.Run("dws target rejects partial date flags", func(t *testing.T) {
		conf.Flag.SyncTarget = "dws"
		conf.Flag.SyncFrom = "2026-12-01"
		conf.Flag.SyncTo = ""
		err := Sync()
		if err == nil || !strings.Contains(err.Error(), "must be provided together") {
			t.Fatalf("expected partial date error, got: %v", err)
		}
	})

	t.Run("dws target rejects invalid date format", func(t *testing.T) {
		conf.Flag.SyncTarget = "dws"
		conf.Flag.SyncFrom = "not-a-date"
		conf.Flag.SyncTo = "2026-12-01"
		err := Sync()
		if err == nil || !strings.Contains(err.Error(), "invalid -sync-from") {
			t.Fatalf("expected invalid -sync-from error, got: %v", err)
		}
	})

	t.Run("dws target rejects reversed date range", func(t *testing.T) {
		conf.App.XHSRevenueTimeBasis = "paid_time"
		conf.App.XHSServiceFeeRate = "0.06"
		conf.Flag.SyncTarget = "dws"
		conf.Flag.SyncFrom = "2026-12-10"
		conf.Flag.SyncTo = "2026-12-01"
		err := Sync()
		if err == nil || !strings.Contains(err.Error(), "invalid dws rebuild range") {
			t.Fatalf("expected reversed range error, got: %v", err)
		}
	})

	t.Run("dws target rejects invalid revenue config even when xhs.enabled=false", func(t *testing.T) {
		conf.App.XHSEnabled = false
		conf.Flag.SyncTarget = "dws"
		conf.Flag.SyncFrom = "2026-12-01"
		conf.Flag.SyncTo = "2026-12-02"

		conf.App.XHSRevenueTimeBasis = "bad_basis"
		conf.App.XHSServiceFeeRate = "0.06"
		if err := Sync(); err == nil || !strings.Contains(err.Error(), "revenue_time_basis") {
			t.Fatalf("expected invalid revenue_time_basis error, got: %v", err)
		}

		conf.App.XHSRevenueTimeBasis = "paid_time"
		for _, badRate := range []string{"1.5", "-0.1", "abc"} {
			conf.App.XHSServiceFeeRate = badRate
			if err := Sync(); err == nil || !strings.Contains(err.Error(), "service_fee_rate") {
				t.Fatalf("rate=%q: expected invalid service_fee_rate error, got: %v", badRate, err)
			}
		}
	})

	t.Run("private_site target blocked when private_site.enabled=false", func(t *testing.T) {
		conf.App.PrivateSiteEnabled = false
		conf.Flag.SyncTarget = "private_site"
		err := Sync()
		if err == nil || !strings.Contains(err.Error(), "private_site.enabled is false") {
			t.Fatalf("expected disabled private_site error, got: %v", err)
		}
	})

	t.Run("dws target rejects unsupported -sync-channel", func(t *testing.T) {
		conf.App.XHSRevenueTimeBasis = "paid_time"
		conf.App.XHSServiceFeeRate = "0.06"
		conf.Flag.SyncTarget = "dws"
		conf.Flag.SyncChannel = "unknown_ch"
		conf.Flag.SyncFrom = "2026-12-01"
		conf.Flag.SyncTo = "2026-12-02"
		err := Sync()
		if err == nil || !strings.Contains(err.Error(), "unsupported -sync-channel") {
			t.Fatalf("expected unsupported -sync-channel error, got: %v", err)
		}
	})

	t.Run("xhs enrichment targets blocked when xhs.enabled=false", func(t *testing.T) {
		conf.App.XHSEnabled = false
		for _, target := range []string{"xhs_product", "xhs_inventory", "xhs_settlement", "xhs_cps"} {
			conf.Flag.SyncTarget = target
			err := Sync()
			if err == nil || !strings.Contains(err.Error(), "xhs.enabled is false") {
				t.Fatalf("target=%s: expected disabled xhs error, got: %v", target, err)
			}
		}
	})

	t.Run("replay target rejects invalid date format", func(t *testing.T) {
		conf.Flag.SyncTarget = "replay"
		conf.Flag.SyncChannel = "xhs"
		conf.Flag.SyncFrom = "bad-date"
		conf.Flag.SyncTo = "2026-12-02"
		err := Sync()
		if err == nil || !strings.Contains(err.Error(), "invalid -sync-from") {
			t.Fatalf("expected invalid -sync-from error for replay, got: %v", err)
		}
	})

	t.Run("xhs_settlement rejects malformed month and handles month-end rollover", func(t *testing.T) {
		loc := shanghaiLoc()
		mar31 := time.Date(2026, 3, 31, 10, 0, 0, 0, loc)
		if got := previousCalendarMonth(mar31); got != "2026-02" {
			t.Fatalf("previousCalendarMonth(2026-03-31) = %q, want 2026-02", got)
		}
		jan31 := time.Date(2026, 1, 31, 10, 0, 0, 0, loc)
		if got := previousCalendarMonth(jan31); got != "2025-12" {
			t.Fatalf("previousCalendarMonth(2026-01-31) = %q, want 2025-12", got)
		}

		conf.App.XHSEnabled = true
		conf.Flag.SyncTarget = "xhs_settlement"
		conf.Flag.SyncFrom = "2026-13"
		err := Sync()
		if err == nil || !strings.Contains(err.Error(), "invalid settlement month") {
			t.Fatalf("expected invalid settlement month error, got: %v", err)
		}
	})
}

func TestParseRawProbeSpec(t *testing.T) {
	for _, bad := range []string{"", "   ", `|{"pageNo":1}`, "  |{}", "product.getDetailSkuList|{bad"} {
		if _, _, err := parseRawProbeSpec(bad); err == nil {
			t.Fatalf("expected error for raw probe spec %q, got nil", bad)
		}
	}
	method, params, err := parseRawProbeSpec(`product.getDetailSkuList|{"pageNo":1}`)
	if err != nil || method != "product.getDetailSkuList" || params["pageNo"] != float64(1) {
		t.Fatalf("unexpected parse result: method=%q params=%v err=%v", method, params, err)
	}
	method2, params2, err := parseRawProbeSpec("common.getCategories")
	if err != nil || method2 != "common.getCategories" || len(params2) != 0 {
		t.Fatalf("unexpected bare method parse result: method=%q params=%v err=%v", method2, params2, err)
	}
}
