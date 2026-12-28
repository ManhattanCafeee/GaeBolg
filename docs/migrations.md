# Database Migration Records

The templated schema is fully managed by GORM AutoMigrate (`go run main.go -migration`, run automatically at startup); `docs/migrations.sql` only records the type changes and data migrations that AutoMigrate cannot cover.

> Note: GORM model comment-tag translations cause a one-time ALTER TABLE MODIFY COLUMN churn on the next AutoMigrate (schema comments only).

## Retained Migrations

| # | Table | Operation | Column |
|---|---|---|---|
| 1 | `sys_users` | ADD | `avatar_url`, `wx_nickname` |
| 2 | `rates` | MODIFY | `rate`: `double` → `decimal(12,6)` |
| 3 | `permissions`, `roles`, `sys_users`, `system_configs`, `ip_bans` | UPDATE | English-ification data migration (2026-08-27) |
| 4 | `dws_revenue_daily`, `fact_orders` | ADD / INDEX | `dws_revenue_daily.repurchase_orders`, `fact_orders.idx_buyer_draw` (M5 draw repurchase) |
| 5 | `dws_revenue_daily` | ADD / REBUILD UK / INDEX | V9.6 grain columns (`is_presale`, `is_mixed`, `draw_kind`, `profit_date`, `confirmed_orders`, `pre_paid_orders`, `pre_confirmed_orders`), drop & recreate `uk_dws_daily`, add `idx_profit_date` |
| 6 | `fact_orders`, `dws_revenue_daily`, `fact_settlement_monthly`, `fact_inventory_daily` | ADD / INDEX / CREATE | Stages 2–4 freight/trade/fulfillment columns (`package_count`, `is_buyer_repurchase`, `idx_delivery_time`, `idx_confirm_time`, `freight_income`, `freight_refund`, `freight_cost_actual`) and `fact_inventory_daily` table |

---

## 1. `sys_users` — Add avatar and WeChat nickname columns

- **Go change**: `SysUser` adds `AvatarUrl *string`, `WxNickname *string`
- **Data risk**: none. The new columns are all nullable.

```sql
ALTER TABLE sys_users
    ADD COLUMN avatar_url varchar(500) DEFAULT NULL COMMENT 'Avatar URL',
    ADD COLUMN wx_nickname varchar(100) DEFAULT NULL COMMENT 'WeChat nickname';
```

---

## 2. `rates.rate` — column type change

- **Go change**: `Rate.Rate` changes from `float64` to `decimal.Decimal`; the GORM tag gains `type:decimal(12,6)`
- **Data risk**: very low. The table is fully rebuilt by `-sync` (`TRUNCATE` + write).

```sql
ALTER TABLE rates MODIFY COLUMN rate decimal(12,6) DEFAULT NULL COMMENT 'Exchange rate';
```

---

## 3. English-ification data migration (2026-08-27)

- **Go change**: seeds emit English names/descriptions/notes directly
- **Data risk**: none. Each `UPDATE` is guarded by the old Chinese value, so re-running is a no-op; fresh databases get the English values from `seed.go` and need none of these.

```sql
-- See docs/migrations.sql section 3 for the full idempotent UPDATE list
```

---

## 4. Phase 2 (M5) — Draw repurchase column and buyer lookup index

- **Go change**: `DwsRevenueDaily` adds `RepurchaseOrders int` (`default:0`), `FactOrder` adds composite index `idx_buyer_draw (channel, buyer_key, is_paid)`.
- **Data risk**: none. Additive non-null default `0` column and non-unique lookup index (also covered by AutoMigrate on fresh/upgraded DBs).

```sql
ALTER TABLE dws_revenue_daily
    ADD COLUMN repurchase_orders bigint NOT NULL DEFAULT 0
    COMMENT 'Count of draw-module repurchase paid orders attributed to biz_date' AFTER paid_orders;
CREATE INDEX idx_buyer_draw ON fact_orders (channel, buyer_key, is_paid);
```

---

## 5. V9.6 + XHS Enrichment (Phase A/B/C) — `dws_revenue_daily` unique index rebuild

- **Go change**:
  - `FactOrder`, `FactOrderItem`, `FactRefund`, `FactRefundItem`, and `SkuDimMapping` add Phase A/B/C enrichment columns (all nullable or with defaults, handled by AutoMigrate).
  - Two new tables `fact_settlement_monthly` and `fact_order_cps` are created by AutoMigrate (total 24 models).
  - `DwsRevenueDaily` adds V9.6 grain & presale/draw columns (`is_presale`, `is_mixed`, `draw_kind`, `profit_date`, `confirmed_orders`, `pre_paid_orders`, `pre_confirmed_orders`), expands `uk_dws_daily` from 7 to 11 columns (~1,450 bytes in `utf8mb4`), and adds `idx_profit_date (channel, profit_date, stage)`.
- **Why manual SQL is required on existing DBs**: GORM AutoMigrate does **not** drop and recreate an existing composite unique index when its name (`uk_dws_daily`) stays unchanged.
- **Data risk**: low. Section 5 of `docs/migrations.sql` backfills `profit_date = biz_date` on legacy non-presale rows and rebuilds `uk_dws_daily` idempotently. After applying, replay raw facts and rebuild DWS:
  ```bash
  cd backend
  go run main.go -sync -sync-target replay -sync-channel all
  go run main.go -sync -sync-target dws -sync-channel all -sync-from <YYYY-MM-DD> -sync-to <YYYY-MM-DD>
  ```

---

## 6. Stages 2–4 — Freight, Trade, Fulfillment & Daily Inventory Snapshots

- **Go change**:
  - `FactOrder` adds `PackageCount int`, `IsBuyerRepurchase bool`, `idx_delivery_time`, `idx_confirm_time`.
  - `DwsRevenueDaily` adds `FreightIncome` and `FreightRefund` (`decimal(14,2)`).
  - `FactSettlementMonthly` adds nullable `FreightCostActual *decimal.Decimal`.
  - New table `fact_inventory_daily` (`FactInventoryDaily`, total 25 AutoMigrate models) stores point-in-time SKU stock snapshots (`uk_inv_daily`).
- **Data risk**: none. All columns/indexes/table are additive and handled by AutoMigrate (Section 6 of `docs/migrations.sql` provides idempotent SQL for DBA-managed deployments). After upgrading, replay raw orders to backfill `package_count`, capture today's inventory snapshot, and rebuild DWS:
  ```bash
  cd backend
  go run main.go -sync -sync-target replay -sync-channel xhs
  go run main.go -sync -sync-target xhs_inventory
  go run main.go -sync -sync-target dws -sync-channel all -sync-from <YYYY-MM-DD> -sync-to <YYYY-MM-DD>
  ```

---

## Suggested Execution Order

1. Deploy the code (AutoMigrate + SeedRBAC run automatically at startup)
2. Run `docs/migrations.sql` — covers the type changes and data migrations AutoMigrate does not handle; all idempotent, safe to re-run

```sql
-- Run everything at once (equivalent to docs/migrations.sql, idempotent):
-- mysql -u<user> -p web_repo_feat_manhattan_cafeee < docs/migrations.sql
```

### Verification

```sql
SELECT COLUMN_NAME, COLUMN_TYPE, IS_NULLABLE, COLUMN_DEFAULT, COLUMN_COMMENT
FROM INFORMATION_SCHEMA.COLUMNS
WHERE TABLE_SCHEMA = 'web_repo_feat_manhattan_cafeee'
  AND TABLE_NAME IN ('sys_users', 'rates')
  AND COLUMN_NAME IN ('avatar_url', 'wx_nickname', 'rate')
ORDER BY TABLE_NAME, ORDINAL_POSITION;
```
