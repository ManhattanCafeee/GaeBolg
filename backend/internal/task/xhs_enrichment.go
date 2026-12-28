package task

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/client/xhs"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/conf"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/db"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/service/ingest"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/service/ingest/store"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/service/revenue"

	"github.com/gofiber/fiber/v3/log"
)

// previousCalendarMonth returns the previous calendar month ("YYYY-MM") anchored on day 1
// so month-end dates like Mar 31 never roll forward via AddDate(0, -1, 0).
func previousCalendarMonth(now time.Time) string {
	firstOfMonth := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	return firstOfMonth.AddDate(0, -1, 0).Format("2006-01")
}

// XHSProductCatalogSync runs daily product catalog enrichment for all active Xiaohongshu shops.
func XHSProductCatalogSync() {
	if !conf.App.XHSEnabled || !conf.App.XHSProductSyncEnabled {
		return
	}
	if _, err := RunXHSProductCatalogSync(""); err != nil {
		log.Errorf("[task][xhs] product catalog sync error: %v", err)
	}
}

// XHSInventorySnapshotSync runs end-of-day inventory snapshot capture for all active Xiaohongshu shops.
func XHSInventorySnapshotSync() {
	if !conf.App.XHSEnabled || !conf.App.XHSProductSyncEnabled {
		return
	}
	if _, err := RunXHSInventorySnapshotSync(""); err != nil {
		log.Errorf("[task][xhs] inventory snapshot sync error: %v", err)
	}
}

// XHSSettlementMonthlySync runs monthly settlement bill download/parse for the previous calendar month.
func XHSSettlementMonthlySync() {
	if !conf.App.XHSEnabled || !conf.App.XHSSettlementSyncEnabled {
		return
	}
	prevMonth := previousCalendarMonth(time.Now().In(shanghaiLoc()))
	if _, err := RunXHSSettlementSync("", prevMonth); err != nil {
		log.Errorf("[task][xhs] monthly settlement sync (%s) error: %v", prevMonth, err)
	}
}

// XHSCpsSync runs periodic KOL CPS commission sync when xhs.cps_sync_enabled=true.
func XHSCpsSync() {
	if !conf.App.XHSEnabled || !conf.App.XHSCpsSyncEnabled {
		return
	}
	if _, err := RunXHSCpsSync("", 30, 200); err != nil {
		log.Errorf("[task][xhs] cps sync error: %v", err)
	}
}

func shanghaiLoc() *time.Location {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return time.FixedZone("CST", 8*3600)
	}
	return loc
}

func resolveActiveXHSSellers(sellerFilter string) ([]db.ChannelApp, error) {
	if db.Tx == nil {
		return nil, fmt.Errorf("database connection is nil")
	}
	q := db.Tx.Where("channel = ? AND status = ?", db.ChannelXHS, db.ChannelAppStatusActive)
	if s := strings.TrimSpace(sellerFilter); s != "" {
		q = q.Where("seller_id = ?", s)
	}
	var apps []db.ChannelApp
	if err := q.Order("id asc").Find(&apps).Error; err != nil {
		return nil, err
	}
	if len(apps) == 0 {
		return nil, fmt.Errorf("no active Xiaohongshu shops found (authorize via -xhs-auth-code first)")
	}
	return apps, nil
}

// RunXHSProductCatalogSync synchronizes XHS product catalog + categories into sku_dim_mappings and today's inventory snapshot.
func RunXHSProductCatalogSync(sellerFilter string) ([]*ingest.ProductCatalogReport, error) {
	return runXHSProductOrInventorySync(sellerFilter, false)
}

// RunXHSInventorySnapshotSync captures today's point-in-time SKU inventory snapshot for all active XHS shops.
func RunXHSInventorySnapshotSync(sellerFilter string) ([]*ingest.ProductCatalogReport, error) {
	return runXHSProductOrInventorySync(sellerFilter, true)
}

func runXHSProductOrInventorySync(sellerFilter string, inventoryOnlyCheckpoint bool) ([]*ingest.ProductCatalogReport, error) {
	rt, err := newXHSRuntime()
	if err != nil {
		return nil, err
	}
	apps, err := resolveActiveXHSSellers(sellerFilter)
	if err != nil {
		return nil, err
	}
	repo := store.NewGormRepository(db.Tx)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()

	var reports []*ingest.ProductCatalogReport
	var firstErr error
	for _, app := range apps {
		tok, terr := rt.tokens.GetValidAccessToken(ctx, app.SellerID)
		if terr != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("seller %s token: %w", app.SellerID, terr)
			}
			continue
		}
		var rep *ingest.ProductCatalogReport
		var serr error
		if inventoryOnlyCheckpoint {
			rep, serr = ingest.SyncXHSInventorySnapshot(ctx, rt.client, tok, app.SellerID, repo, time.Now().In(shanghaiLoc()))
		} else {
			rep, serr = ingest.SyncXHSProductCatalog(ctx, rt.client, tok, app.SellerID, repo, time.Now().In(shanghaiLoc()))
		}
		if rep != nil {
			reports = append(reports, rep)
		}
		if serr != nil && firstErr == nil {
			firstErr = fmt.Errorf("seller %s catalog: %w", app.SellerID, serr)
		}
	}
	return reports, firstErr
}

// RunXHSSettlementSync downloads and parses monthly settlement bills for month ("YYYY-MM", default previous month).
func RunXHSSettlementSync(sellerFilter, month string) ([]*ingest.SettlementRecord, error) {
	m := strings.TrimSpace(month)
	if m == "" {
		m = previousCalendarMonth(time.Now().In(shanghaiLoc()))
	}
	if _, err := revenue.DaysInMonth(m); err != nil {
		return nil, fmt.Errorf("invalid settlement month %q (want YYYY-MM): %w", m, err)
	}
	rt, err := newXHSRuntime()
	if err != nil {
		return nil, err
	}
	apps, err := resolveActiveXHSSellers(sellerFilter)
	if err != nil {
		return nil, err
	}
	repo := store.NewGormRepository(db.Tx)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	var records []*ingest.SettlementRecord
	var firstErr error
	for _, app := range apps {
		tok, terr := rt.tokens.GetValidAccessToken(ctx, app.SellerID)
		if terr != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("seller %s token: %w", app.SellerID, terr)
			}
			continue
		}
		rec, serr := ingest.SyncXHSSettlementMonth(ctx, rt.client, tok, app.SellerID, m, repo, time.Now().In(shanghaiLoc()))
		if rec != nil {
			records = append(records, rec)
		}
		if serr != nil && firstErr == nil {
			firstErr = fmt.Errorf("seller %s settlement(%s): %w", app.SellerID, m, serr)
		}
	}
	return records, firstErr
}

// RunXHSCpsSync queries KOL CPS commission settlement details for recent paid XHS orders.
func RunXHSCpsSync(sellerFilter string, lookbackDays, limit int) ([]*ingest.CpsSyncReport, error) {
	rt, err := newXHSRuntime()
	if err != nil {
		return nil, err
	}
	apps, err := resolveActiveXHSSellers(sellerFilter)
	if err != nil {
		return nil, err
	}
	repo := store.NewGormRepository(db.Tx)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()

	var reports []*ingest.CpsSyncReport
	var firstErr error
	for _, app := range apps {
		tok, terr := rt.tokens.GetValidAccessToken(ctx, app.SellerID)
		if terr != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("seller %s token: %w", app.SellerID, terr)
			}
			continue
		}
		rep, serr := ingest.SyncXHSCpsOrders(ctx, rt.client, tok, app.SellerID, lookbackDays, limit, repo, time.Now().In(shanghaiLoc()))
		if rep != nil {
			reports = append(reports, rep)
		}
		if serr != nil && firstErr == nil {
			firstErr = fmt.Errorf("seller %s cps: %w", app.SellerID, serr)
		}
	}
	return reports, firstErr
}

// RunXHSProbe invokes a single live XHS API call and returns pretty-printed raw JSON + diagnostic summary
// so operators can lock upstream field formats (e.g. refundFee unit, skuList fields, P1 method names) directly from this repo.
func RunXHSProbe(probeType, targetID, sellerFilter string) (string, error) {
	rt, err := newXHSRuntime()
	if err != nil {
		return "", err
	}
	apps, err := resolveActiveXHSSellers(sellerFilter)
	if err != nil {
		return "", err
	}
	sellerID := apps[0].SellerID
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	tok, err := rt.tokens.GetValidAccessToken(ctx, sellerID)
	if err != nil {
		return "", fmt.Errorf("get valid token for seller %s: %w", sellerID, err)
	}

	kind := strings.ToLower(strings.TrimSpace(probeType))
	id := strings.TrimSpace(targetID)
	var raw json.RawMessage
	var diag string

	switch kind {
	case "order":
		if id == "" {
			return "", fmt.Errorf("-xhs-probe-id (orderId/packageId) is required for order probe")
		}
		det, r, cerr := rt.client.GetOrderDetail(ctx, tok, id)
		raw, err = r, cerr
		if err == nil && det != nil {
			diag = fmt.Sprintf("seller=%s packageId=%q orderId=%q totalPay=%d(cents) shipping=%d(cents) deposit=%d merchantDisc=%d redDisc=%d items=%d skuList=%d",
				sellerID, det.PackageID, det.OrderID, det.TotalPayAmount, det.TotalShippingFree, det.TotalDepositAmount,
				det.TotalMerchantDiscount, det.TotalRedDiscount, len(det.ItemList), len(det.SkuList))
		}
	case "after_sale":
		if id == "" {
			return "", fmt.Errorf("-xhs-probe-id (returnsId) is required for after_sale probe")
		}
		det, r, cerr := rt.client.GetAfterSaleDetail(ctx, tok, id)
		raw, err = r, cerr
		if err == nil && det != nil {
			diag = fmt.Sprintf("seller=%s returnsId=%q orderId=%q refundFee=%s expectRefundFee=%s expectedRefundAmount=%s returnExpressRefundable=%v returnExpressRefunded=%v configUnit=%s",
				sellerID, det.ReturnsID, det.OrderID, det.RefundFee.String(), det.ExpectRefundFee.String(), det.ExpectedRefundAmount.String(),
				det.ReturnExpressRefundable, det.ReturnExpressRefunded, conf.App.XHSRefundAmountUnit)
		}
	case "product":
		resp, r, cerr := rt.client.ListDetailItems(ctx, tok, xhs.ListDetailItemsReq{PageNo: 1, PageSize: 5})
		raw, err = r, cerr
		if err == nil && resp != nil {
			diag = fmt.Sprintf("seller=%s method=%s total=%d sampleItems=%d", sellerID, conf.App.XHSProductListMethod, resp.Total, len(resp.EffectiveItems()))
		}
	case "categories":
		resp, r, cerr := rt.client.GetCategories(ctx, tok, id)
		raw, err = r, cerr
		if err == nil && resp != nil {
			diag = fmt.Sprintf("seller=%s parent=%q categories=%d", sellerID, id, len(resp.EffectiveCategories()))
		}
	case "settlement":
		if id == "" {
			id = previousCalendarMonth(time.Now().In(shanghaiLoc()))
		}
		resp, r, cerr := rt.client.GetMonthlySettlementURL(ctx, tok, id)
		raw, err = r, cerr
		if err == nil && resp != nil {
			diag = fmt.Sprintf("seller=%s method=%s month=%s hasURL=%v", sellerID, conf.App.XHSSettlementBillMethod, id, resp.EffectiveURL() != "")
		}
	case "cps":
		if id == "" {
			return "", fmt.Errorf("-xhs-probe-id (orderId) is required for cps probe")
		}
		resp, r, cerr := rt.client.GetCpsUserSettleDetail(ctx, tok, id)
		raw, err = r, cerr
		if err == nil && resp != nil {
			diag = fmt.Sprintf("seller=%s method=%s orderId=%s details=%d", sellerID, conf.App.XHSCpsDetailMethod, id, len(resp.CpsUserSettleDetails))
		}
	case "inventory":
		if id == "" {
			return "", fmt.Errorf("-xhs-probe-id (skuId) is required for inventory probe")
		}
		resp, r, cerr := rt.client.GetSkuStock(ctx, tok, id)
		raw, err = r, cerr
		if err == nil && resp != nil {
			diag = fmt.Sprintf("seller=%s skuId=%s stock=%d", sellerID, id, resp.EffectiveStock())
		}
	case "raw":
		method, params, perr := parseRawProbeSpec(id)
		if perr != nil {
			return "", perr
		}
		r, cerr := rt.client.Call(ctx, method, tok, params, nil)
		raw, err = r, cerr
		if err == nil {
			diag = fmt.Sprintf("seller=%s method=%s bytes=%d", sellerID, method, len(raw))
		}
	default:
		return "", fmt.Errorf("unknown -xhs-probe %q (want order | after_sale | product | categories | settlement | cps | raw)", probeType)
	}

	if err != nil {
		return "", err
	}
	var pretty bytes.Buffer
	if len(raw) > 0 && json.Indent(&pretty, raw, "", "  ") == nil {
		return fmt.Sprintf("[probe:%s] %s\n%s", kind, diag, pretty.String()), nil
	}
	return fmt.Sprintf("[probe:%s] %s\n%s", kind, diag, string(raw)), nil
}

func parseRawProbeSpec(rawSpec string) (string, map[string]any, error) {
	id := strings.TrimSpace(rawSpec)
	if id == "" {
		return "", nil, fmt.Errorf("-xhs-probe-id (method or method|{json}) is required for raw probe")
	}
	method := id
	params := map[string]any{}
	if sep := strings.IndexByte(id, '|'); sep >= 0 {
		method = strings.TrimSpace(id[:sep])
		rawBody := strings.TrimSpace(id[sep+1:])
		if rawBody != "" {
			if err := json.Unmarshal([]byte(rawBody), &params); err != nil {
				return "", nil, fmt.Errorf("invalid raw probe JSON params: %w", err)
			}
		}
	}
	if method == "" {
		return "", nil, fmt.Errorf("-xhs-probe-id requires a non-empty method before '|'")
	}
	return method, params, nil
}
