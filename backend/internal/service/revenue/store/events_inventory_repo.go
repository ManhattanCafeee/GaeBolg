package store

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/service/revenue"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

func (r *GormRepository) applyOrderEventFilters(tx *gorm.DB, q revenue.CountQuery, endT time.Time) *gorm.DB {
	if q.Stage != "" && q.Stage != revenue.StageAll {
		tx = tx.Where("o.stage = ?", q.Stage)
	}
	if len(q.Channels) > 0 {
		tx = tx.Where("o.channel IN ?", q.Channels)
	}
	if len(q.Modules) > 0 {
		tx = tx.Where("o.module IN ?", q.Modules)
	}
	if q.CleanMode {
		tx = tx.Where("NOT (o.draw_kind = ? AND (o.batch_completed_at IS NULL OR o.batch_completed_at >= ?))", revenue.DrawKindOfficial, endT)
	}
	return tx
}

func (r *GormRepository) applyOrderItemExistsFilter(tx *gorm.DB, q revenue.CountQuery) *gorm.DB {
	if len(q.IPs) > 0 || len(q.Categories) > 0 {
		conds := []string{"i.order_id = o.id"}
		args := make([]any, 0, 2)
		if len(q.IPs) > 0 {
			conds = append(conds, "i.ip IN ?")
			args = append(args, q.IPs)
		}
		if len(q.Categories) > 0 {
			conds = append(conds, "i.category IN ?")
			args = append(args, q.Categories)
		}
		if q.CleanMode {
			conds = append(conds, "i.is_presale = 0")
		}
		tx = tx.Where("EXISTS (SELECT 1 FROM fact_order_items AS i WHERE "+strings.Join(conds, " AND ")+")", args...)
	} else if q.CleanMode {
		tx = tx.Where("(EXISTS (SELECT 1 FROM fact_order_items AS i WHERE i.order_id = o.id AND i.is_presale = 0) OR (NOT EXISTS (SELECT 1 FROM fact_order_items AS i WHERE i.order_id = o.id) AND " + sqlOrderNotPurePresale + "))")
	}
	return tx
}

// CountEventOrders computes exact deduplicated order & fulfillment metrics using strict event-date boundaries
// (order_time for totalOrders, pay_time/order_time for paidOrders & repurchase, delivery_time for shippedOrders &
// shippingPackages, confirm_time for confirmedOrders, and refund_finish_time for XHS return counts).
func (r *GormRepository) CountEventOrders(ctx context.Context, q revenue.CountQuery) (map[string]revenue.EventOrderStats, error) {
	startT, endT, err := dateBounds(q.StartDate, q.EndDate)
	if err != nil {
		return nil, err
	}

	out := make(map[string]revenue.EventOrderStats)
	itemDimGroup := q.GroupBy == revenue.DimIP || q.GroupBy == revenue.DimCategory

	grpExprForOrder := func(timeCol string) (string, error) {
		switch q.GroupBy {
		case "":
			return "''", nil
		case "date":
			return "DATE_FORMAT(" + timeCol + ", '%Y-%m-%d')", nil
		case revenue.DimChannel:
			return "o.channel", nil
		case revenue.DimModule:
			return "COALESCE(NULLIF(o.module, ''), '" + revenue.DefaultModuleUnknown + "')", nil
		case revenue.DimIP:
			return "COALESCE(NULLIF(i.ip, ''), '" + revenue.DefaultDimUnknown + "')", nil
		case revenue.DimCategory:
			return "COALESCE(NULLIF(i.category, ''), '" + revenue.DefaultDimUnknown + "')", nil
		default:
			return "", fmt.Errorf("unsupported group_by %q", q.GroupBy)
		}
	}

	runOrderCount := func(timeCol string, extraWhere string, extraArgs []any, apply func(st *revenue.EventOrderStats, cnt int)) error {
		grpExpr, gerr := grpExprForOrder(timeCol)
		if gerr != nil {
			return gerr
		}
		tx := r.tx.WithContext(ctx).Table("fact_orders AS o").
			Where(timeCol+" >= ? AND "+timeCol+" < ?", startT, endT)
		if extraWhere != "" {
			tx = tx.Where(extraWhere, extraArgs...)
		}
		tx = r.applyOrderEventFilters(tx, q, endT)
		if itemDimGroup {
			tx = tx.Joins("INNER JOIN fact_order_items AS i ON i.order_id = o.id")
			if len(q.IPs) > 0 {
				tx = tx.Where("i.ip IN ?", q.IPs)
			}
			if len(q.Categories) > 0 {
				tx = tx.Where("i.category IN ?", q.Categories)
			}
			if q.CleanMode {
				tx = tx.Where("i.is_presale = ?", false)
			}
		} else {
			tx = r.applyOrderItemExistsFilter(tx, q)
		}

		type rowT struct {
			Grp string `gorm:"column:grp"`
			Cnt int    `gorm:"column:cnt"`
		}
		var rows []rowT
		if q.GroupBy == "" {
			var cnt int64
			if err := tx.Select("COUNT(DISTINCT o.ext_order_id)").Scan(&cnt).Error; err != nil {
				return err
			}
			st := out[""]
			apply(&st, int(cnt))
			out[""] = st
			return nil
		}
		if err := tx.Select(grpExpr + " AS grp, COUNT(DISTINCT o.ext_order_id) AS cnt").Group("grp").Scan(&rows).Error; err != nil {
			return err
		}
		for _, row := range rows {
			st := out[row.Grp]
			apply(&st, row.Cnt)
			out[row.Grp] = st
		}
		return nil
	}

	// 1. Total submitted orders (by order_time, includes unpaid/cancelled)
	if err := runOrderCount("o.order_time", "", nil, func(st *revenue.EventOrderStats, cnt int) {
		st.TotalOrders = cnt
	}); err != nil {
		return nil, err
	}

	// 2. Paid orders & all-module buyer repurchase counts (by active revenue_time_basis)
	payCol := "o.pay_time"
	if q.RevenueTimeBasis == revenue.TimeBasisOrderTime {
		payCol = "o.order_time"
	}
	if err := runOrderCount(payCol, "o.is_paid = ?", []any{true}, func(st *revenue.EventOrderStats, cnt int) {
		st.PaidOrders = cnt
	}); err != nil {
		return nil, err
	}
	if err := runOrderCount(payCol, "o.is_paid = ? AND o.buyer_key != ''", []any{true}, func(st *revenue.EventOrderStats, cnt int) {
		st.BuyerPaidOrders = cnt
	}); err != nil {
		return nil, err
	}
	if err := runOrderCount(payCol, "o.is_paid = ? AND o.buyer_key != '' AND o.is_buyer_repurchase = ?", []any{true, true}, func(st *revenue.EventOrderStats, cnt int) {
		st.BuyerRepurchaseOrders = cnt
	}); err != nil {
		return nil, err
	}

	// 3. Shipped orders & outbound shipping packages (by delivery_time, deduplicated so multi-SKU orders never multiply package_count)
	{
		grpExpr, gerr := grpExprForOrder("o.delivery_time")
		if gerr != nil {
			return nil, gerr
		}
		tx := r.tx.WithContext(ctx).Table("fact_orders AS o").
			Where("o.delivery_time >= ? AND o.delivery_time < ?", startT, endT)
		tx = r.applyOrderEventFilters(tx, q, endT)
		pkgExpr := "CASE WHEN o.package_count > 0 THEN o.package_count ELSE 1 END"

		type shipRow struct {
			Grp  string `gorm:"column:grp"`
			Ords int    `gorm:"column:ords"`
			Pkgs int    `gorm:"column:pkgs"`
		}
		if !itemDimGroup {
			tx = r.applyOrderItemExistsFilter(tx, q)
			if q.GroupBy == "" {
				var row shipRow
				if err := tx.Select("COUNT(DISTINCT o.ext_order_id) AS ords, COALESCE(SUM(" + pkgExpr + "), 0) AS pkgs").Scan(&row).Error; err != nil {
					return nil, err
				}
				st := out[""]
				st.ShippedOrders = row.Ords
				st.ShippingPackages = row.Pkgs
				out[""] = st
			} else {
				var rows []shipRow
				if err := tx.Select(grpExpr + " AS grp, COUNT(DISTINCT o.ext_order_id) AS ords, COALESCE(SUM(" + pkgExpr + "), 0) AS pkgs").
					Group("grp").Scan(&rows).Error; err != nil {
					return nil, err
				}
				for _, row := range rows {
					st := out[row.Grp]
					st.ShippedOrders = row.Ords
					st.ShippingPackages = row.Pkgs
					out[row.Grp] = st
				}
			}
		} else {
			tx = tx.Joins("INNER JOIN fact_order_items AS i ON i.order_id = o.id")
			if len(q.IPs) > 0 {
				tx = tx.Where("i.ip IN ?", q.IPs)
			}
			if len(q.Categories) > 0 {
				tx = tx.Where("i.category IN ?", q.Categories)
			}
			if q.CleanMode {
				tx = tx.Where("i.is_presale = ?", false)
			}
			sub := tx.Select("DISTINCT o.ext_order_id AS ext_order_id, " + pkgExpr + " AS pkg, " + grpExpr + " AS grp")
			var rows []shipRow
			if err := r.tx.WithContext(ctx).
				Table("(?) AS dedup", sub).
				Select("grp, COUNT(DISTINCT ext_order_id) AS ords, COALESCE(SUM(pkg), 0) AS pkgs").
				Group("grp").
				Scan(&rows).Error; err != nil {
				return nil, err
			}
			for _, row := range rows {
				st := out[row.Grp]
				st.ShippedOrders = row.Ords
				st.ShippingPackages = row.Pkgs
				out[row.Grp] = st
			}
		}
	}

	// 4. Confirmed orders (by confirm_time)
	if err := runOrderCount("o.confirm_time", "o.is_confirmed = ?", []any{true}, func(st *revenue.EventOrderStats, cnt int) {
		st.ConfirmedOrders = cnt
	}); err != nil {
		return nil, err
	}

	// 5. XHS refund orders (for reverse freight cost estimation; reuse CountRefundOrders restricted to xhs)
	xhsAllowed := len(q.Channels) == 0
	for _, ch := range q.Channels {
		if ch == revenue.ChannelXHS {
			xhsAllowed = true
			break
		}
	}
	if xhsAllowed {
		xhsQ := q
		xhsQ.Channels = []string{revenue.ChannelXHS}
		xhsRefMap, rerr := r.CountRefundOrders(ctx, xhsQ)
		if rerr != nil {
			return nil, rerr
		}
		for k, cnt := range xhsRefMap {
			st := out[k]
			st.XhsRefundOrders = cnt
			out[k] = st
		}
	}

	return out, nil
}

// ListInventorySnapshots loads point-in-time SKU inventory rows joined with the latest sku_dim_mappings
// so newly imported unit costs and curated IP/Category dimensions apply immediately.
func (r *GormRepository) ListInventorySnapshots(ctx context.Context, q revenue.InventoryQuery) ([]revenue.InventorySnapshotRow, error) {
	tx := r.tx.WithContext(ctx).
		Table("fact_inventory_daily AS inv").
		Joins("LEFT JOIN sku_dim_mappings AS m_exact ON m_exact.channel = inv.channel AND m_exact.ext_item_id = inv.ext_item_id AND m_exact.ext_sku_code = inv.ext_sku_code").
		Joins("LEFT JOIN sku_dim_mappings AS m_item ON m_item.channel = inv.channel AND m_item.ext_item_id = inv.ext_item_id AND m_item.ext_sku_code = ''")

	if q.LatestOnly {
		if q.EndDate == "" {
			return nil, nil
		}
		sub := r.tx.WithContext(ctx).
			Table("fact_inventory_daily").
			Select("channel, seller_id, MAX(snapshot_date) AS max_d").
			Where("snapshot_date <= ?", q.EndDate)
		if len(q.Channels) > 0 {
			sub = sub.Where("channel IN ?", q.Channels)
		}
		sub = sub.Group("channel, seller_id")
		tx = tx.Joins("INNER JOIN (?) AS latest ON latest.channel = inv.channel AND latest.seller_id = inv.seller_id AND latest.max_d = inv.snapshot_date", sub)
	} else {
		if q.StartDate != "" {
			tx = tx.Where("inv.snapshot_date >= ?", q.StartDate)
		}
		if q.EndDate != "" {
			tx = tx.Where("inv.snapshot_date <= ?", q.EndDate)
		}
		if len(q.Channels) > 0 {
			tx = tx.Where("inv.channel IN ?", q.Channels)
		}
	}

	resolvedIP := "COALESCE(NULLIF(NULLIF(m_exact.ip, ''), '" + revenue.DefaultDimUnknown + "'), NULLIF(NULLIF(m_item.ip, ''), '" + revenue.DefaultDimUnknown + "'), NULLIF(inv.ip, ''), '" + revenue.DefaultDimUnknown + "')"
	resolvedCat := "COALESCE(NULLIF(NULLIF(m_exact.category, ''), '" + revenue.DefaultDimUnknown + "'), NULLIF(NULLIF(m_item.category, ''), '" + revenue.DefaultDimUnknown + "'), NULLIF(inv.category, ''), '" + revenue.DefaultDimUnknown + "')"
	resolvedCost := "COALESCE(m_exact.unit_cost, m_item.unit_cost, inv.unit_cost_snapshot)"

	if len(q.IPs) > 0 {
		tx = tx.Where(resolvedIP+" IN ?", q.IPs)
	}
	if len(q.Categories) > 0 {
		tx = tx.Where(resolvedCat+" IN ?", q.Categories)
	}

	type scanRow struct {
		SnapshotDate string           `gorm:"column:snapshot_date"`
		Channel      string           `gorm:"column:channel"`
		SellerID     string           `gorm:"column:seller_id"`
		ExtItemID    string           `gorm:"column:ext_item_id"`
		ExtSkuCode   string           `gorm:"column:ext_sku_code"`
		ProductName  string           `gorm:"column:product_name"`
		IP           string           `gorm:"column:ip"`
		Category     string           `gorm:"column:category"`
		StockQty     int              `gorm:"column:stock_qty"`
		Buyable      bool             `gorm:"column:buyable"`
		UnitCost     *decimal.Decimal `gorm:"column:unit_cost"`
	}
	var rows []scanRow
	if err := tx.Select(
		"inv.snapshot_date, inv.channel, inv.seller_id, inv.ext_item_id, inv.ext_sku_code, inv.product_name, " +
			resolvedIP + " AS ip, " +
			resolvedCat + " AS category, " +
			"inv.stock_qty, inv.buyable, " +
			resolvedCost + " AS unit_cost",
	).Order("inv.snapshot_date asc, inv.channel asc, inv.ext_item_id asc, inv.ext_sku_code asc").Scan(&rows).Error; err != nil {
		return nil, err
	}

	out := make([]revenue.InventorySnapshotRow, 0, len(rows))
	for _, row := range rows {
		out = append(out, revenue.InventorySnapshotRow{
			SnapshotDate: row.SnapshotDate,
			Channel:      row.Channel,
			SellerID:     row.SellerID,
			ExtItemID:    row.ExtItemID,
			ExtSkuCode:   row.ExtSkuCode,
			ProductName:  row.ProductName,
			IP:           row.IP,
			Category:     row.Category,
			StockQty:     row.StockQty,
			Buyable:      row.Buyable,
			UnitCost:     row.UnitCost,
		})
	}
	return out, nil
}
