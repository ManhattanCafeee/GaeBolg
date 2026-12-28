-- =====================================================================
-- Retained migrations after templating (idempotent, safe to re-run)
-- Covers type changes GORM AutoMigrate cannot handle; the schema body is managed by AutoMigrate
-- =====================================================================

-- 1. sys_users: add avatar and WeChat nickname columns (nullable, idempotent)
SET @col_exists = (SELECT COUNT(*) FROM INFORMATION_SCHEMA.COLUMNS
  WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'sys_users' AND COLUMN_NAME = 'avatar_url');
SET @sql = IF(@col_exists = 0,
  'ALTER TABLE sys_users ADD COLUMN avatar_url varchar(500) DEFAULT NULL COMMENT ''Avatar URL''',
  'SELECT 1');
PREPARE stmt FROM @sql; EXECUTE stmt; DEALLOCATE PREPARE stmt;

SET @col_exists = (SELECT COUNT(*) FROM INFORMATION_SCHEMA.COLUMNS
  WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'sys_users' AND COLUMN_NAME = 'wx_nickname');
SET @sql = IF(@col_exists = 0,
  'ALTER TABLE sys_users ADD COLUMN wx_nickname varchar(100) DEFAULT NULL COMMENT ''WeChat nickname''',
  'SELECT 1');
PREPARE stmt FROM @sql; EXECUTE stmt; DEALLOCATE PREPARE stmt;

-- 2. rates.rate: double -> decimal(12,6) (table is fully rebuilt by -sync, no data risk)
ALTER TABLE rates MODIFY COLUMN rate decimal(12,6) DEFAULT NULL COMMENT 'Exchange rate';

-- ---------------------------------------------------------------------------
-- 3. English-ification data migration (2026-08-27): translate system seed
--    values in existing databases. Idempotent: each UPDATE is guarded by the
--    old Chinese value, so re-running is a no-op. Fresh databases get the
--    English values directly from seed.go and need none of these.
-- ---------------------------------------------------------------------------

-- permissions (name/description per slug)
UPDATE permissions SET name='View Admins', description='View admin list and details' WHERE slug='admin.view' AND name='查看管理员';
UPDATE permissions SET name='Create Admin', description='Create admin' WHERE slug='admin.create' AND name='创建管理员';
UPDATE permissions SET name='Edit Admin', description='Edit admin info' WHERE slug='admin.update' AND name='修改管理员';
UPDATE permissions SET name='Delete Admin', description='Delete admin' WHERE slug='admin.delete' AND name='删除管理员';
UPDATE permissions SET name='View User Roles', description='View roles assigned to users' WHERE slug='admin.role.view' AND name='查看用户角色';
UPDATE permissions SET name='View Roles', description='View role list and details' WHERE slug='role.view' AND name='查看角色';
UPDATE permissions SET name='Create Role', description='Create role' WHERE slug='role.create' AND name='创建角色';
UPDATE permissions SET name='Edit Role', description='Edit role info and permissions' WHERE slug='role.update' AND name='修改角色';
UPDATE permissions SET name='Delete Role', description='Delete role' WHERE slug='role.delete' AND name='删除角色';
UPDATE permissions SET name='View Banned IPs', description='View IP ban list' WHERE slug='ipban.view' AND name='查看封禁IP';
UPDATE permissions SET name='Manage Banned IPs', description='Ban and unban IPs' WHERE slug='ipban.manage' AND name='管理封禁IP';
UPDATE permissions SET name='View Stores', description='View store list and details' WHERE slug='store.view' AND name='查看门店';
UPDATE permissions SET name='Create Store', description='Create store' WHERE slug='store.create' AND name='创建门店';
UPDATE permissions SET name='Edit Store', description='Edit store info' WHERE slug='store.update' AND name='修改门店';
UPDATE permissions SET name='Delete Store', description='Delete store' WHERE slug='store.delete' AND name='删除门店';
UPDATE permissions SET name='Toggle Store Status', description='Enable/disable store' WHERE slug='store.status' AND name='切换门店状态';
UPDATE permissions SET name='Upload Media', description='Upload images and videos' WHERE slug='media.upload' AND name='上传媒体';
UPDATE permissions SET name='Manage Media', description='View and delete media files' WHERE slug='media.manage' AND name='管理媒体';

-- roles
UPDATE roles SET name='Super Admin', description='System super admin with all permissions' WHERE slug='super_admin' AND name='超级管理员';
UPDATE roles SET name='Admin', description='Backend admin who manages system users/roles/stores/media etc.' WHERE slug='admin' AND name='管理员';

-- default admin display name
UPDATE sys_users SET name='System Administrator' WHERE username='admin' AND name='系统管理员';

-- system_configs notes
UPDATE system_configs SET note='Sidebar hidden menu item IDs, comma-separated' WHERE config_key='sidebar.hidden' AND note='侧边栏隐藏菜单项ID，逗号分隔';
UPDATE system_configs SET note='Sidebar group ordering, JSON array, e.g. ["Home","System Settings"]' WHERE config_key='sidebar.order' AND note='侧边栏分组排序，JSON数组，如["首页","系统设置"]';

-- auto-ban reason recorded in ip_bans
UPDATE ip_bans SET reason='Too many failed sign-in attempts (auto-banned by system)' WHERE reason='登录失败次数过多（系统自动封禁）';

-- ---------------------------------------------------------------------------
-- 4. Phase 2 (M5) draw repurchase analytics: add dws_revenue_daily.repurchase_orders
--    and composite index fact_orders.idx_buyer_draw (idempotent; also managed by AutoMigrate)
-- ---------------------------------------------------------------------------
SET @col_exists = (SELECT COUNT(*) FROM INFORMATION_SCHEMA.COLUMNS
  WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'dws_revenue_daily' AND COLUMN_NAME = 'repurchase_orders');
SET @sql = IF(@col_exists = 0,
  'ALTER TABLE dws_revenue_daily ADD COLUMN repurchase_orders bigint NOT NULL DEFAULT 0 COMMENT ''Count of draw-module repurchase paid orders attributed to biz_date'' AFTER paid_orders',
  'SELECT 1');
PREPARE stmt FROM @sql; EXECUTE stmt; DEALLOCATE PREPARE stmt;

SET @idx_exists = (SELECT COUNT(*) FROM INFORMATION_SCHEMA.STATISTICS
  WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'fact_orders' AND INDEX_NAME = 'idx_buyer_draw');
SET @sql = IF(@idx_exists = 0,
  'CREATE INDEX idx_buyer_draw ON fact_orders (channel, buyer_key, is_paid)',
  'SELECT 1');
PREPARE stmt FROM @sql; EXECUTE stmt; DEALLOCATE PREPARE stmt;

-- ---------------------------------------------------------------------------
-- 5. V9.6 + XHS Enrichment (Phase A/B/C):
--    GORM AutoMigrate adds all new nullable/default columns on fact_orders,
--    fact_order_items, fact_refunds, fact_refund_items, sku_dim_mappings,
--    dws_revenue_daily, and creates fact_settlement_monthly + fact_order_cps.
--    However, AutoMigrate will NOT drop and recreate an existing composite
--    unique index that keeps the same name (dws_revenue_daily.uk_dws_daily).
--    This idempotent section rebuilds uk_dws_daily with the V9.6 grain
--    (is_presale, is_mixed, draw_kind, profit_date) and creates idx_profit_date.
--    Run AFTER starting the updated binary (or -migration) so AutoMigrate adds
--    the new columns first, then run `-sync -sync-target replay` + `-sync-target dws`.
-- ---------------------------------------------------------------------------
SET @col_exists = (SELECT COUNT(*) FROM INFORMATION_SCHEMA.COLUMNS
  WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'dws_revenue_daily' AND COLUMN_NAME = 'is_presale');
SET @sql = IF(@col_exists = 0,
  'ALTER TABLE dws_revenue_daily ADD COLUMN is_presale tinyint(1) NOT NULL DEFAULT 0 COMMENT ''Whether bucket represents presale lines excluded from gross profit'' AFTER product_key',
  'SELECT 1');
PREPARE stmt FROM @sql; EXECUTE stmt; DEALLOCATE PREPARE stmt;

SET @col_exists = (SELECT COUNT(*) FROM INFORMATION_SCHEMA.COLUMNS
  WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'dws_revenue_daily' AND COLUMN_NAME = 'is_mixed');
SET @sql = IF(@col_exists = 0,
  'ALTER TABLE dws_revenue_daily ADD COLUMN is_mixed tinyint(1) NOT NULL DEFAULT 0 COMMENT ''Whether originating order is a mixed spot+presale order'' AFTER is_presale',
  'SELECT 1');
PREPARE stmt FROM @sql; EXECUTE stmt; DEALLOCATE PREPARE stmt;

SET @col_exists = (SELECT COUNT(*) FROM INFORMATION_SCHEMA.COLUMNS
  WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'dws_revenue_daily' AND COLUMN_NAME = 'draw_kind');
SET @sql = IF(@col_exists = 0,
  'ALTER TABLE dws_revenue_daily ADD COLUMN draw_kind varchar(16) NOT NULL DEFAULT '''' COMMENT ''Draw settlement kind (official, self_made, or empty)'' AFTER is_mixed',
  'SELECT 1');
PREPARE stmt FROM @sql; EXECUTE stmt; DEALLOCATE PREPARE stmt;

SET @col_exists = (SELECT COUNT(*) FROM INFORMATION_SCHEMA.COLUMNS
  WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'dws_revenue_daily' AND COLUMN_NAME = 'profit_date');
SET @sql = IF(@col_exists = 0,
  'ALTER TABLE dws_revenue_daily ADD COLUMN profit_date varchar(10) NOT NULL DEFAULT '''' COMMENT ''Gross profit recognition date (YYYY-MM-DD, 9999-12-31 for open official draw, empty for presale)'' AFTER draw_kind',
  'SELECT 1');
PREPARE stmt FROM @sql; EXECUTE stmt; DEALLOCATE PREPARE stmt;

SET @col_exists = (SELECT COUNT(*) FROM INFORMATION_SCHEMA.COLUMNS
  WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'dws_revenue_daily' AND COLUMN_NAME = 'confirmed_orders');
SET @sql = IF(@col_exists = 0,
  'ALTER TABLE dws_revenue_daily ADD COLUMN confirmed_orders bigint NOT NULL DEFAULT 0 COMMENT ''Count of confirmed paid orders attributed to biz_date'' AFTER paid_orders',
  'SELECT 1');
PREPARE stmt FROM @sql; EXECUTE stmt; DEALLOCATE PREPARE stmt;

SET @col_exists = (SELECT COUNT(*) FROM INFORMATION_SCHEMA.COLUMNS
  WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'dws_revenue_daily' AND COLUMN_NAME = 'pre_paid_orders');
SET @sql = IF(@col_exists = 0,
  'ALTER TABLE dws_revenue_daily ADD COLUMN pre_paid_orders bigint NOT NULL DEFAULT 0 COMMENT ''Count of paid orders containing presale items'' AFTER confirmed_orders',
  'SELECT 1');
PREPARE stmt FROM @sql; EXECUTE stmt; DEALLOCATE PREPARE stmt;

SET @col_exists = (SELECT COUNT(*) FROM INFORMATION_SCHEMA.COLUMNS
  WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'dws_revenue_daily' AND COLUMN_NAME = 'pre_confirmed_orders');
SET @sql = IF(@col_exists = 0,
  'ALTER TABLE dws_revenue_daily ADD COLUMN pre_confirmed_orders bigint NOT NULL DEFAULT 0 COMMENT ''Count of confirmed paid orders containing presale items'' AFTER pre_paid_orders',
  'SELECT 1');
PREPARE stmt FROM @sql; EXECUTE stmt; DEALLOCATE PREPARE stmt;

-- Backfill legacy non-presale DWS rows with profit_date = biz_date before rebuilding unique key
UPDATE dws_revenue_daily SET profit_date = biz_date WHERE profit_date = '' AND is_presale = 0;

-- Drop legacy uk_dws_daily if it does not yet include profit_date, then recreate with 11-column V9.6 grain
SET @uk_has_profit = (SELECT COUNT(*) FROM INFORMATION_SCHEMA.STATISTICS
  WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'dws_revenue_daily'
    AND INDEX_NAME = 'uk_dws_daily' AND COLUMN_NAME = 'profit_date');
SET @uk_exists = (SELECT COUNT(*) FROM INFORMATION_SCHEMA.STATISTICS
  WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'dws_revenue_daily'
    AND INDEX_NAME = 'uk_dws_daily');
SET @sql = IF(@uk_exists > 0 AND @uk_has_profit = 0,
  'ALTER TABLE dws_revenue_daily DROP INDEX uk_dws_daily',
  'SELECT 1');
PREPARE stmt FROM @sql; EXECUTE stmt; DEALLOCATE PREPARE stmt;

SET @uk_exists_after = (SELECT COUNT(*) FROM INFORMATION_SCHEMA.STATISTICS
  WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'dws_revenue_daily'
    AND INDEX_NAME = 'uk_dws_daily');
SET @sql = IF(@uk_exists_after = 0,
  'ALTER TABLE dws_revenue_daily ADD UNIQUE INDEX uk_dws_daily (biz_date, channel, stage, module, ip, category, product_key, is_presale, is_mixed, draw_kind, profit_date)',
  'SELECT 1');
PREPARE stmt FROM @sql; EXECUTE stmt; DEALLOCATE PREPARE stmt;

SET @idx_exists = (SELECT COUNT(*) FROM INFORMATION_SCHEMA.STATISTICS
  WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'dws_revenue_daily' AND INDEX_NAME = 'idx_profit_date');
SET @sql = IF(@idx_exists = 0,
  'CREATE INDEX idx_profit_date ON dws_revenue_daily (channel, profit_date, stage)',
  'SELECT 1');
PREPARE stmt FROM @sql; EXECUTE stmt; DEALLOCATE PREPARE stmt;

-- ------------------------------------------------------------
-- 6. Stages 2-4 (Freight, Trade, Fulfillment & Inventory 3.0)
--    Additive columns/indexes on fact_orders, dws_revenue_daily,
--    fact_settlement_monthly plus fact_inventory_daily (all also
--    handled by GORM AutoMigrate; safe & idempotent to re-run).
-- ------------------------------------------------------------
SET @col_exists = (SELECT COUNT(*) FROM INFORMATION_SCHEMA.COLUMNS
  WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'fact_orders' AND COLUMN_NAME = 'package_count');
SET @sql = IF(@col_exists = 0,
  'ALTER TABLE fact_orders ADD COLUMN package_count int NOT NULL DEFAULT 0 COMMENT ''Split shipping package count (0 when unshipped)'' AFTER express_company_code',
  'SELECT 1');
PREPARE stmt FROM @sql; EXECUTE stmt; DEALLOCATE PREPARE stmt;

SET @col_exists = (SELECT COUNT(*) FROM INFORMATION_SCHEMA.COLUMNS
  WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'fact_orders' AND COLUMN_NAME = 'is_buyer_repurchase');
SET @sql = IF(@col_exists = 0,
  'ALTER TABLE fact_orders ADD COLUMN is_buyer_repurchase tinyint(1) NOT NULL DEFAULT 0 COMMENT ''Whether buyer has an earlier paid order in any module'' AFTER is_repurchase',
  'SELECT 1');
PREPARE stmt FROM @sql; EXECUTE stmt; DEALLOCATE PREPARE stmt;

SET @idx_exists = (SELECT COUNT(*) FROM INFORMATION_SCHEMA.STATISTICS
  WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'fact_orders' AND INDEX_NAME = 'idx_delivery_time');
SET @sql = IF(@idx_exists = 0,
  'CREATE INDEX idx_delivery_time ON fact_orders (channel, delivery_time)',
  'SELECT 1');
PREPARE stmt FROM @sql; EXECUTE stmt; DEALLOCATE PREPARE stmt;

SET @idx_exists = (SELECT COUNT(*) FROM INFORMATION_SCHEMA.STATISTICS
  WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'fact_orders' AND INDEX_NAME = 'idx_confirm_time');
SET @sql = IF(@idx_exists = 0,
  'CREATE INDEX idx_confirm_time ON fact_orders (channel, confirm_time)',
  'SELECT 1');
PREPARE stmt FROM @sql; EXECUTE stmt; DEALLOCATE PREPARE stmt;

SET @col_exists = (SELECT COUNT(*) FROM INFORMATION_SCHEMA.COLUMNS
  WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'dws_revenue_daily' AND COLUMN_NAME = 'freight_income');
SET @sql = IF(@col_exists = 0,
  'ALTER TABLE dws_revenue_daily ADD COLUMN freight_income decimal(14,2) NOT NULL DEFAULT 0.00 COMMENT ''Allocated buyer shipping fee income'' AFTER service_fee_est',
  'SELECT 1');
PREPARE stmt FROM @sql; EXECUTE stmt; DEALLOCATE PREPARE stmt;

SET @col_exists = (SELECT COUNT(*) FROM INFORMATION_SCHEMA.COLUMNS
  WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'dws_revenue_daily' AND COLUMN_NAME = 'freight_refund');
SET @sql = IF(@col_exists = 0,
  'ALTER TABLE dws_revenue_daily ADD COLUMN freight_refund decimal(14,2) NOT NULL DEFAULT 0.00 COMMENT ''Allocated refunded buyer shipping fee'' AFTER freight_income',
  'SELECT 1');
PREPARE stmt FROM @sql; EXECUTE stmt; DEALLOCATE PREPARE stmt;

SET @col_exists = (SELECT COUNT(*) FROM INFORMATION_SCHEMA.COLUMNS
  WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'fact_settlement_monthly' AND COLUMN_NAME = 'freight_cost_actual');
SET @sql = IF(@col_exists = 0,
  'ALTER TABLE fact_settlement_monthly ADD COLUMN freight_cost_actual decimal(14,2) DEFAULT NULL COMMENT ''Actual monthly merchant freight cost'' AFTER refund_amount_actual',
  'SELECT 1');
PREPARE stmt FROM @sql; EXECUTE stmt; DEALLOCATE PREPARE stmt;

CREATE TABLE IF NOT EXISTS fact_inventory_daily (
  id bigint unsigned NOT NULL AUTO_INCREMENT,
  created_at datetime(3) DEFAULT NULL,
  updated_at datetime(3) DEFAULT NULL,
  snapshot_date varchar(10) NOT NULL COMMENT 'YYYY-MM-DD Asia/Shanghai snapshot date',
  channel varchar(32) NOT NULL COMMENT 'Channel identifier (xhs / private_site)',
  seller_id varchar(64) NOT NULL DEFAULT '' COMMENT 'Seller / shop identifier',
  ext_item_id varchar(64) NOT NULL COMMENT 'External item/SPU ID',
  ext_sku_code varchar(64) NOT NULL DEFAULT '' COMMENT 'External SKU ID/code',
  product_name varchar(255) NOT NULL DEFAULT '' COMMENT 'Product display name',
  ip varchar(64) NOT NULL DEFAULT '未分类' COMMENT 'Business IP at snapshot time',
  category varchar(64) NOT NULL DEFAULT '未分类' COMMENT 'Business category at snapshot time',
  stock_qty int NOT NULL DEFAULT 0 COMMENT 'Available sellable stock quantity',
  buyable tinyint(1) NOT NULL DEFAULT 1 COMMENT 'Whether SKU is buyable',
  unit_cost_snapshot decimal(12,2) DEFAULT NULL COMMENT 'Nullable unit cost snapshot',
  source varchar(32) NOT NULL DEFAULT 'xhs_product_30' COMMENT 'Snapshot source',
  synced_at datetime(3) NOT NULL COMMENT 'Snapshot capture timestamp',
  PRIMARY KEY (id),
  UNIQUE KEY uk_inv_daily (snapshot_date, channel, seller_id, ext_item_id, ext_sku_code),
  KEY idx_inv_date_ch (snapshot_date, channel),
  KEY idx_inv_ip_cat (channel, ip, category)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
