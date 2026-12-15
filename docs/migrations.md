# Database Migration Records

The templated schema is fully managed by GORM AutoMigrate (`go run main.go -migration`, run automatically at startup); `docs/migrations.sql` only records the type changes and data migrations that AutoMigrate cannot cover.

> Note: GORM model comment-tag translations cause a one-time ALTER TABLE MODIFY COLUMN churn on the next AutoMigrate (schema comments only).

## Retained Migrations

| # | Table | Operation | Column |
|---|---|---|---|
| 1 | `sys_users` | ADD | `avatar_url`, `wx_nickname` |
| 2 | `rates` | MODIFY | `rate`: `double` → `decimal(12,6)` |
| 3 | `permissions`, `roles`, `sys_users`, `system_configs`, `ip_bans` | UPDATE | English-ification data migration (2026-08-27) |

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
