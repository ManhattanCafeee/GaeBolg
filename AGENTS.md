# Repository Guidelines

Backend-only Go repository for **Web_Repo.Feat_ManhattanCafeee / Smart Store Project**: admin/auth/RBAC/store/media/WeChat Pay/OSS backend plus a Xiaohongshu (XHS) order-and-after-sale ingestion pipeline. English identifiers, comments, and docs. MIT.

## Project Overview

- **Purpose**: Go monolith exposing a Fiber v3 REST API for administration and public endpoints, with MySQL persistence, Redis caching/locking, cron jobs, and external integrations (WeChat, Aliyun OSS, exchange rates, XHS Open Platform).
- **Stack**: Go 1.25.0, Fiber v3.1.0, GORM v1.31.1 + MySQL 8.4, go-redis v9, robfig/cron v3, Viper/TOML, `natools4go` (`fext`, `orms`, `concur`, `vipers`), shopspring/decimal, swag v2 (OpenAPI 3.1) + Scalar UI.
- **Repository layout**: `backend/` is the single Go module `github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee`; `docs/` holds migration SQL/runbook, ER diagram, dependency policy, and XHS design docs; `backend/docs/` holds committed generated Swagger output.
- **Current state**: Phase 1 + Phase 2 (M1–M5) + V9.6 & XHS Enrichment (Phase A/B/C) + V9.6 Stages 2–4 (25 metrics across 4 groups) are complete: XHS client/token manager (Orders, After-Sales, Product 3.0 `product.getDetailSkuList` & Inventory 3.0 `inventory.getSkuStock` catalog/stock enrichment, Monthly Settlement bill download & zero-dep CSV/GBK/ZIP/XLSX parser, KOL CPS commission details, plus `-xhs-probe` live diagnostic CLI), enterprise private-site REST client (`internal/client/private_site/`), multi-channel ingestion pipeline (`XHSConnector`, `PrivateSiteConnector`, offline `ReplayEngine`, automatic draw & all-module buyer repurchase derivation, `package_count` derivation, line-level presale/mixed-order & draw-kind normalization, daily `fact_inventory_daily` stock snapshots), DWS incremental rebuild (`DwsRevenueDaily` with 11-column V9.6 grain `is_presale`/`is_mixed`/`draw_kind`/`profit_date` + `freight_income`/`freight_refund`/`confirmed_orders`/`pre_paid_orders`/`pre_confirmed_orders`/`repurchase_orders`), full 25-metric 4-group (`amount`, `freight`, `trade`, `fulfill`) revenue, freight, trade, fulfillment & inventory aggregation engine (dual date basis `biz_date` vs `profit_date`, strict event dates, strict snapshot dates, `clean_mode`, payment-cohort `GrossProfitCoverage`, actual monthly settlement service fee & freight cost with configurable rate fallback, `drawRepurchaseRate` titled `抽赏复购订单占比`, plus Presale & Draw sub-views), zero-dep `internal/service/tabular` CSV/XLSX bulk import/export for SKU mappings & monthly targets, Go SSR `/dashboard` (3 tabs, 4-group metric pills, 7-card executive overview, `clean_mode` toggle, coverage bar, presale/draw panels), external M2M Open API gateway (`/open/api/v1/*`, 11 endpoints: 9 revenue with `?groups=` filtering + 2 cursor sync with HMAC-SHA256 auth, nonce replay guard, and Redis RPM rate limiting), admin XHS/sync/replay/enrichment/revenue-cfg (incl. bulk CSV/XLSX, freight rates, inventory snapshots)/open-clients routes (`/root/api/v1/*`), and regenerated OpenAPI 3.1 docs (`backend/docs/`) are all wired. `internal/mail` exists but is not imported by handlers/tasks.

## Architecture & Data Flow

### Startup (`backend/main.go`)

1. **Package `init()` side effects run before `main()`**:
   - `internal/conf`: loads `conf.toml` (unless test binary), populates `conf.App`, creates media/log dirs, validates config, rejects example placeholders when `debug=true` is false, configures logging/fext.
   - `internal/db`: creates MySQL `db.Tx` + Redis `db.Rx` (5s ping; fatal on failure), then runs `db.Migration()` immediately.
   - `internal/auth/cache.go`: wires Redis-backed RBAC permission lookup.
   - Package-level `sjwt` (JWT signer) in `internal/srv/root/srv.go` captures JWT config before `main`.
2. `flag.Setup()` dispatches CLI actions. Every command (including `-rstdb`) requires reachable MySQL + Redis and valid `conf.toml`.
3. `vipers.Watch(conf.Reload, db.Reload)` enables partial config hot reload.
4. `concur.Run(srv.Setup, task.Setup)` starts the HTTP server and cron scheduler concurrently.

`db.Migration()` runs on **every** normal startup: AutoMigrate for 25 models (`SysUser`, `Media`, `Rate`, `Store`, `Permission`, `Role`, `ModelHasRoles`, `SystemConfig`, `RefreshTokenRecord`, `IpBan`, `UserStore`, `ChannelApp`, `SyncCheckpoint`, `OpenAPIClient`, `SkuDimMapping`, `RefundReasonMapping`, `MonthlyTarget`, `FactOrder`, `FactOrderItem`, `FactRefund`, `FactRefundItem`, `FactSettlementMonthly`, `FactOrderCps`, `FactInventoryDaily`, `DwsRevenueDaily`) → `SeedRBAC()` → `SeedSystemConfigs()` (`sidebar.hidden`/`sidebar.order`) → create default `admin/123456` only if `sys_users` is empty (assign `super_admin`) → legacy `sys_users.store_id` → `user_stores` backfill when `user_stores` is empty.

### HTTP stack (`backend/internal/srv/srv.go`)

```text
srv.Setup() → Fiber v3 (fext.ErrorHandler, proxy config, IP validation, app.listen_network tcp4|tcp|tcp6)
  ├─ CORS (AllowHeaders: Content-Type, Authorization, X-User-ID, X-Active-Store-ID, X-App-Key, X-Timestamp, X-Nonce, X-Signature)
  ├─ /dashboard   (SSR)     → optional when dashboard.enabled=true (configurable path_prefix, auth_mode: none|token|jwt, Redis cache, go:embed HTML + /api/*)
  ├─ static / (skip when app.nginx=true) → static /media → Scalar /docs/* (OpenAPI 3.1)
  ├─ /api/v1      (public)  → base.Setup: GET /rate/:code, All /webhook/wechat
  ├─ /open/api/v1 (M2M)     → FastLogger → HMAC-SHA256 AuthMiddleware (skew/nonce/IP/RPM) → RequireScope("...") → 9 revenue (incl. presale/draw) + 2 sync endpoints
  └─ /root/api/v1 (admin)   → FastLogger → JWT middleware → ActiveStoreMiddleware → RequirePermission("slug")
```

- **Auth**: outer HS256 JWS whose payload field `ed` is AES-256-GCM-encrypted claims (key = `SHA-256(secret)`; short fields `ut/uid/rl/si/sp/ust`); read via `c.Locals("auth_claims")` / `sjwt.Claims(c)`. Sign-in response returns `token`, `refresh_token`, `token_type`, `expires_in`.
- **Refresh tokens**: random token, SHA-256 hash stored, Redis key + DB `refresh_token_records`; rotation with per-user Redis lock (`rt:lock:<uid>`), blacklist (`rt:blacklist:<hash>`), rotation/revocation in a transaction. Busy lock → `err.token.refresh.locked`. `token.device_bind`/`max_devices_per_user` are loaded but not enforced.
- **Passwords**: bcrypt (`DefaultCost`) via `BeforeSave` hook + legacy plaintext auto-upgrade; optional client-side RSA-OAEP-SHA256 (`/auth/password-pubkey`; key from config or Redis `crypto:password_rsa_private_key`). Plaintext sign-in passwords >20 chars rejected.
- **WeChat**: `signin-wechat` / `signin-bind`; `/auth/dev-signin` only when `WxSandbox`; payment forces amount 1 in debug; webhook verifies signature.
- **RBAC**: users→roles→permissions via polymorphic `model_has_roles`; wildcard slugs (`store.*`); Redis cache `rbac:perm:<roleSlug>` TTL 5min with `__empty__` sentinel + DB fallback; `super_admin` bypasses all; `EvictPermCache` on role changes. Seed roles `super_admin`/`admin` re-synced with `Association("Permissions").Replace`; system roles protected in handlers.
- **Multi-store**: `ActiveStoreMiddleware` reads `X-Active-Store-ID` (invalid → 400 `err.invalid_store_id`, out of scope → 403); helpers `GetEffectiveStoreIDs`/`AssertStoreAccess`; `super_admin` claims omit store IDs. No global GORM tenant scope — handlers must filter explicitly.
- **Login defense**: `LoginRateLimiter` middleware checks `IpBanService.IsBlocked` always; Redis Lua `login:attempt:<ip>` INCR+EXPIRE triggers auto-ban; 429 `err.login.throttled` / `err.login.ip.blocked`. `ip_bans` DB is source of truth, Redis `login:blocked:<ip>` is mirror (fail-open).
- **OSS**: Aliyun presigned direct upload; key `<prefix>/<module>/<yyyyMM>/<uid>/<file>`; module whitelist `avatar`, `media`; image `.jpg .jpeg .png .webp`, video `.mp4`; `Ticket` signs PUT (TTL 900s, content-type signed); `ConfirmMedia` checks ownership/size/MIME (5-segment key, `parts[3]==uid`); `oss.enabled=false` → `err.not.implement`; `InitOSS` failure is fatal at startup.

### Data layer (`backend/internal/db`)

- Globals `db.Tx *gorm.DB`, `db.Rx *redis.Client`; query helpers use generic `orms` functions (`First`, `IFirst`, `Create`, `UpdatesByID`, `Delete`, `Exists`, `Page`, `Pagination`, `QE`). No repository layer for CRUD handlers.
- Use `db.Tx.Transaction(...)` for multi-step atomic writes; `clause.OnConflict` upserts for configs/checkpoints/facts; GORM hooks handle password hashing and local media cleanup.
- `SystemConfig` uses upsert on `config_key`; `Rate` uses `TRUNCATE TABLE rates` then reinsert; `JSONRaw` implements Scanner/Valuer for MySQL JSON; decimals use `shopspring/decimal` with `swaggertype:"string"`.

### External clients, tasks, ingestion

- `internal/client/wechat.go`: `wechatpay-go` client + raw HTTP for revoke; lazy re-init guarded by mutex; init errors log and continue.
- `internal/client/rate.go` + `internal/task/rates.go`: fetch exchange rates, truncate `rates`, insert per configured currency.
- `internal/client/xhs/`: standalone XHS Open Platform client (intentionally no `internal/db` import): MD5 signing, QPS spacing, retry/backoff, OAuth `TokenManager` (30-min refresh window, Redis distributed lock, tokens encrypted at rest with `auth.DeriveKey(xhs.token_enc_secret)`), order reverse pagination/adaptive bisection, after-sale quirks (`haxNext` typo, ms/s, cent/yuan), product catalog (`product.go`), monthly settlement bill download & zero-dep CSV/GBK/ZIP/XLSX parser (`settlement.go`), and KOL CPS details (`cps.go`), with configurable method overrides.
- `internal/client/private_site/`: standalone configurable REST client for enterprise private-site internal order & after-sale APIs (Bearer/API-Key auth, embedded-list or detail paths, optional V9.6 draw/presale fields, flexible timestamp/decimal parsing, QPS spacing & retry; zero `internal/db` import).
- `internal/service/ingest/`: channel-agnostic `ChannelConnector` (`XHSConnector` + `PrivateSiteConnector`), `Repository`, `Syncer`, `ReplayEngine` (offline `raw_json` replay), XHS enrichment workflows (`SyncXHSProductCatalog`, `SyncXHSInventorySnapshot`, `SyncXHSSettlementMonth`, `SyncXHSCpsOrders`), normalizers (including SHA-256 `buyer_key` hashing, `package_count`, line-level `is_presale`/`is_mixed_order`, and sibling draw & all-module buyer repurchase recomputation via `RecomputeBuyerDrawRepurchase`), window slicer (backfill `24h-1s`, incremental `25m` overlap `5m`), adaptive ID collection, and `AffectedDates` tracking; `ingest/store` provides GORM repository, enrichment repository, Redis locker (with auto-renew), encrypted token store. Core `ingest` package avoids `internal/db` so it is offline-testable with fakes.
- `internal/service/revenue/`: channel-agnostic `DwsRebuilder` (incremental `dws_revenue_daily` rebuild with cent-conserving SKU allocation incl. `freight_income`/`freight_refund`, line-level presale/mixed split, dual `biz_date`/`profit_date` with open official draw sentinel `"9999-12-31"`, and `repurchase_orders`) and `Engine` (all 25 metrics across 4 groups `amount`/`freight`/`trade`/`fulfill` with `?groups=` filtering, strict event dates, strict inventory snapshot dates, `clean_mode`, payment-cohort `GrossProfitCoverage`, actual monthly settlement service fee & freight cost, trend, breakdown, products, refund analysis, target/3-factor gap attribution, presale & draw sub-views, filters); `revenue/store` provides GORM persistence/query adapter (`gorm_repo.go` + `events_inventory_repo.go`). Core `revenue` package avoids `internal/db` for offline unit testing.
- `internal/service/tabular/`: zero-dependency CSV (UTF-8/BOM/GB18030) and XLSX reader + formula-injection-safe UTF-8-BOM CSV writer used by admin bulk import/export endpoints.
- `internal/task/task.go` (`cron.WithSeconds()`): always `0 0 0,12 * * ?` → `Rate()`; when `xhs.enabled=true`: every 20 min token refresh, every 6 min incremental sync, `0 15 2 * * ?` reconcile (T-1..T-7), plus optional P1 enrichment schedules (`product_sync_enabled` 03:10 daily + 23:50 EOD inventory snapshot, `settlement_sync_enabled` 04:10 days 2–5, `cps_sync_enabled` every 30 min); when `private_site.enabled=true`: every 6 min incremental sync, `0 25 2 * * ?` reconcile (T-1..T-7); channel sync jobs trigger best-effort incremental DWS rebuild on affected dates. `task.Sync` supports `all | rate | xhs | private_site | dws | replay | xhs_product | xhs_inventory | xhs_settlement | xhs_cps` (with `-sync-channel` for `dws`/`replay`) and returns first error.
- **Hot-reload boundary**: `conf.Reload` reloads `conf.App`; `db.Reload` updates GORM log level. OSS is rebuilt per call; XHS runtime per task/command. JWT signer, WeChat client, RSA key, token manager, password crypto, and routes are startup-fixed (restart required).

## Key Directories

| Directory | Purpose |
|---|---|
| `backend/main.go` | Entry point, Swagger general annotations, startup wiring |
| `backend/internal/conf/` | `AppConf`/`FlagConf`, TOML loader, defaults, validation/placeholder gate, `IsTestBinary` |
| `backend/internal/flag/` | CLI command dispatch (`rstdb`/`migration`/`adminadd`/`sync`/`httpTest`/XHS auth) |
| `backend/internal/db/` | GORM models/queries/migrations/seeds (25 models; one file per domain) |
| `backend/internal/auth/` | JWT+AES-GCM, claims, RBAC middleware/cache, store scope, RSA password crypto |
| `backend/internal/srv/` | Fiber assembly; `root/` admin routes/handlers; `base/` public routes; `internal/` token manager, error codes, rate limiter, IP ban, OSS helpers |
| `backend/internal/client/` | WeChat, OSS, exchange rate, resty downloader; `xhs/` XHS API/OAuth client |
| `backend/internal/task/` | Cron jobs and sync orchestration (`Rate`, XHS refresh/inc/reconcile/backfill) |
| `backend/internal/service/ingest/` | Channel-agnostic ingestion contracts/normalizer/slicer/syncer; `store/` GORM/Redis adapters |
| `backend/internal/service/revenue/` | DWS incremental builder + 25-metric 4-group revenue/freight/trade/fulfillment/inventory aggregation engine; `store/` GORM adapter |
| `backend/internal/service/tabular/` | Zero-dependency UTF-8/GB18030 CSV & XLSX parser + CSV-BOM writer for admin bulk import/export |
| `backend/internal/mail/` | SMTP send + verification-code template (currently unwired) |
| `backend/tests/` | Go integration API tests + bash smoke script |
| `backend/docs/` | Generated Swagger (`docs.go`, `swagger.json`, `swagger.yaml`); **do not hand-edit** |
| `docs/` | `migrations.md`/`migrations.sql`, `er-diagram.mmd`, `DEPENDENCIES.md`, `xhs-revenue-api-plan.md`, `redbookapi.md` (XHS API reference dump), prototype HTML dashboard |
| `backend/conf.example.toml` | Committed template for all config sections (copy to gitignored `conf.toml`) |
| `docker-compose.yml` | Local MySQL 8.4 + Redis 7 services |

## Development Commands

Run from `backend/` unless noted.

```bash
# Local infrastructure (repo root)
docker compose up -d                # MySQL 8.4 :3306 (root/changeme, web_repo_feat_manhattan_cafeee), Redis 7 :6379
cp backend/conf.example.toml backend/conf.toml   # required; missing conf → startup Fatal

# Server / CLI (cd backend first)
go run main.go                      # HTTP server :8000
go run main.go -rstdb               # drop & recreate DB (one migrate+seed pass already ran in init)
go run main.go -migration           # AutoMigrate + seeds (also runs at every startup)
go run main.go -adminadd            # interactive super_admin creation
go run main.go -sync                # exchange-rate sync (+ XHS/private_site if enabled); flags: -sync-target all|rate|xhs|private_site|dws|replay|xhs_product|xhs_inventory|xhs_settlement|xhs_cps, -sync-channel, -sync-mode inc|backfill|reconcile, -sync-from, -sync-to, -sync-seller
go run main.go -xhs-auth-code <code>
go run main.go -xhs-probe <order|after_sale|product|inventory|categories|settlement|cps|raw> [-xhs-probe-id <id>] [-sync-seller <seller>]
go run main.go -httpTest            # boots server in-process (refuses busy port) + runs integration tests

# Format / static / build (CI parity)
go fmt ./...
test -z "$(gofmt -l .)"
go vet ./...
go build ./...

# Swagger regeneration (no CI check)
swag init -g main.go --parseInternal --parseDependency --v3.1
```

Other flags defined in `internal/conf/flag.go`: `-conf`, `-type`, `-confname`.

### Testing commands

```bash
# CI offline unit tests (with race detector)
go test -race ./internal/auth/ ./internal/client/... ./internal/conf/ ./internal/service/ingest/ ./internal/service/revenue/ ./internal/service/tabular/ ./internal/srv/dashboard/... ./internal/srv/open/... ./internal/task/

# Integration tests against a live server (needs conf.toml + MySQL + Redis)
go test -v ./tests/ -timeout 120s
# env overrides: BASE_URL (default http://127.0.0.1:8000), ADMIN_USER (admin), ADMIN_PASS (123456)

# Shell smoke suite (requires curl + jq)
bash tests/api_test.sh [base_url] [admin_username] [admin_password]
```

## Code Conventions & Common Patterns

- **Error handling**: handlers return `error`; use `&fext.Fail{Status, Code, Message, System}` rendered by `fext.ErrorHandler` (400 default; `System` shown only in debug, always logged). Centralize codes in `backend/internal/srv/internal/txtcode.go`, style `err.<noun>.<verb>` lowercase dot-separated (e.g. `err.record.not.found`, `err.sign.in.failed`; `err.verfication.code`'s typo is canonical).
- **Parsing/validation**: `fext.BodyVarser[T](c)` / `fext.QueryVarser[orms.Pagination](c)` with `validate:"..."` tags; pagination via `orms.Page[T]` (`page`/`size`); bad input → 400 `internal.InvalidData`. Creations use `fext.Status(c, fiber.StatusCreated)`.
- **Responses/DTOs**: return JSON with `c.JSON(...)`; deletes return `map[string]string{"message":"ok"}`. Per-resource `XxxIn`/`XxxOut` + mapping funcs (`toUserOut`, `toStoreOut`, `toRoleOut`, `mapRoles`). Decimal fields use `swaggertype:"string"`.
- **CRUD flow**: pre-check (`orms.Exists`/Get → 404 `err.record.not.found`) → create/update → return DTO.
- **Routes & permissions**: add routes in `backend/internal/srv/root/srv.go` (`rp("slug")` after `sjwt.Middleware()` + `ActiveStoreMiddleware`); handlers retrieve claims from `sjwt.Claims(c)`, mask fields with `auth.HasAnyPermission`, and enforce store scope explicitly. Never trust client-supplied user/store IDs.
- **Naming**: handlers `ListAdmins/GetAdmin/CreateAdmin/UpdateAdmin/DeleteAdmin`; files grouped by domain (`sys_user_model.go`, `sys_user_query.go`, `sys_user_role.go`); status values as named string types (`SysUserStatus`, `StoreStatus`, etc.); snake_case DB columns/JSON; some ingest domain constants contain Chinese literals — preserve exact strings.
- **Swagger annotations**: `@ID Resource__action` (e.g. `Admin__list`), `@Tags a-root-<resource>`, `@Security Bearer`, `@Accept/@Produce`, `@Success 200 {object} ...`, `@Failure 400 {object} fext.Fail`, `@Router /root/api/v1/... [verb]`. Regenerate `backend/docs/` with `swag init`; never hand-edit.
- **State/DI style**: package globals (`conf.App/Flag`, `db.Tx/Rx`, `sjwt`, token manager, IP ban service) initialized via `init()` or `InitX` functions; service structs (`TokenManager`, `IpBanService`, `LoginRateLimiter`, XHS client/token manager, `ingest.Syncer`, `GormRepository`) take explicit dependencies. `auth.GetGrantedPermissions` is a replaceable package variable wired by `auth/cache.go`.
- **Concurrency/async**: in-process cron; distributed locks via Redis SETNX + Lua compare-and-delete; login attempts via Redis Lua; XHS QPS limiter uses mutex/timer; WeChat init mutex; XHS sync loops sellers sequentially. Use `context` timeouts around external calls.
- **Config/feature gates**: validation centralized in `internal/conf/app.go` (`ValidateXHSConfig`, `ValidateOpenAPIConfig`, `EffectiveXHSTokenEncSecret`); `xhs.enabled` gates XHS cron/runtime; `oss.enabled` gates ticket/confirm and startup validation; `debug=false` rejects placeholder config (production mode).

## Important Files

- `backend/main.go` — entry point and Swagger general annotations.
- `backend/internal/conf/{conf,app,flag}.go` — config loading/defaults/validation, placeholder gate, `IsTestBinary`, CLI flag definitions.
- `backend/internal/flag/flag.go` — CLI action dispatch (`RstDB`, `Migration`, `RootAdd`, `Sync`, `XHSAuthExchange`, `HTTPAPITest`).
- `backend/internal/db/db.go` — MySQL/Redis init, GORM logger, `Migration()` AutoMigrate + seeds + default admin + store backfill.
- `backend/internal/db/seed.go` — idempotent RBAC permission/role seeds, wildcard cleanup, super_admin assignment.
- `backend/internal/db/sys_user_model.go`, `sys_user_query.go`, `sys_user_role.go`, `password.go` — user model, bcrypt/legacy upgrade, roles/stores bindings.
- `backend/internal/db/` core models — `role.go`, `permission.go`, `model_has_role.go`, `store.go`, `media.go`, `system_config.go`, `rate.go`, `refresh_token_record.go`, `ip_ban.go`, `user_store.go`; XHS/warehouse — `channel_app.go`, `sync_checkpoint.go`, `open_api_client.go`, `dim_mapping.go`, `monthly_target.go`, `fact_order.go`, `fact_refund.go`, `dws_revenue_daily.go`, `json_raw.go`.
- `backend/internal/auth/jwt.go`, `crypto.go`, `claims.go`, `rbac.go`, `cache.go`, `store.go`, `password_crypto.go` — JWT/AES-GCM, RBAC cache, store scope, RSA password crypto.
- `backend/internal/srv/srv.go` — Fiber assembly, CORS/static/Scalar, route groups, `app.listen_network` dual-stack config.
- `backend/internal/srv/dashboard/` — Go SSR revenue dashboard (`srv.go`, `handler.go`, `middleware.go`, `cache.go`, `assets/dashboard.html`, `dashboard_test.go`).
- `backend/internal/srv/open/` — external M2M Open API gateway (`signer.go`, `middleware.go`, `redis_store.go`, `db_store.go`, `revenue.go`, `sync.go`, `srv.go`, `open_test.go`).
- `backend/internal/srv/root/srv.go` — admin route table + permission mapping; `root/*.go` handlers (including `xhs.go`, `sync.go`, `revenue_cfg.go`, `open_client.go`); `base/*.go` public rate/webhook.
- `backend/internal/srv/internal/token.go`, `txtcode.go`, `login_rate_limiter.go`, `ip_ban.go`, `oss.go`, `conv.go` — shared HTTP/service helpers.
- `backend/internal/client/wechat.go`, `oss.go`, `rate.go`, `client.go`; `client/xhs/{client,oauth,order,after_sale}.go`; `client/private_site/{client,types}.go` — external integrations.
- `backend/internal/task/{task,rates,xhs,private_site}.go` — cron schedule and multi-channel sync CLI.
- `backend/internal/service/ingest/{types,normalizer,private_site_normalizer,slicer,syncer,xhs_connector,private_site_connector}.go` + `store/{gorm_repo,redis_locker,token_store}.go` — ingestion pipeline/adapters.
- `backend/internal/service/revenue/{types,calendar,dws_builder,engine}.go` + `store/gorm_repo.go` — DWS incremental rebuild and 10-metric revenue/after-sales aggregation engine.
- `backend/internal/mail/{mail,template}.go` — unused SMTP/verification helpers.
- `backend/conf.example.toml`, `docker-compose.yml` — config template and local services.
- `backend/docs/{docs.go,swagger.json,swagger.yaml}` — generated OpenAPI consumed by `/docs/*` (don't hand-edit).
- `docs/migrations.md` + `docs/migrations.sql`, `docs/er-diagram.mmd`, `docs/DEPENDENCIES.md`, `docs/xhs-revenue-api-plan.md` (Phase 1 + Phase 2 M1–M5 implemented), `docs/private-site-api-contract.md` (enterprise private-site REST contract), `docs/redbookapi.md` (XHS API documentation links/notes).

## Runtime/Tooling Preferences

- **Runtime/package manager**: Go 1.25.0 + Go modules (`backend/go.mod`, committed `go.sum`, no vendoring, no `go.work`). No Node/Bun runtime.
- **Notable non-GA dependencies** (see `docs/DEPENDENCIES.md`): personal lib `natools4go v1.24.4` (supplies `fext`, `orms`, `concur`, `flags`, `vipers`), `swag v2.0.0-rc5` (regenerating/committing `backend/docs/` required), `resty v3.0.0-beta.6`. Non-GA/personal-lib upgrades must pass full CI, not just local compile.
- **Formatting/lint**: tabs/`gofmt` (`backend/.editorconfig`), `go fmt ./...`; no linter config exists; CI enforces `gofmt -l .` and `go vet ./...`. No Makefile/justfile.
- **Local services**: MySQL 8.4 and Redis 7 via `docker-compose.yml`; default DB `web_repo_feat_manhattan_cafeee`, root password `changeme`, Redis db 15 used by app config. Config defaults: port `8000`, debug true in template, OSS disabled, seeded admin `admin/123456`.
- **CI** (`.github/workflows/backend.yml`): triggers on push/PR to `main` for `backend/**` or workflow changes; Go 1.25.x, `ubuntu-latest`, MySQL 8.4 + Redis 7 service containers; runs `gofmt -l .` check → `go vet ./...` → `go build ./...` → `cp conf.example.toml conf.toml` → `go run main.go -httpTest` → `go test -race ./internal/auth/ ./internal/client/... ./internal/conf/ ./internal/service/ingest/ ./internal/service/revenue/ ./internal/srv/open/... ./internal/task/`.

## Testing & QA

- **Frameworks**: Go stdlib `testing` only (no testify). Integration tests use HTTP against a live server; unit tests use in-memory fakes and `httptest`.
- **Test-binary isolation**: `internal/conf/flag.go:IsTestBinary()` detects `-test.` args; `conf` skips loading `conf.toml` and `db` skips MySQL/Redis init for test binaries. Tests must set `conf.App` themselves. Tests mutating package globals (`conf`, `task`, `client`, `auth`) must stay sequential (no `t.Parallel`).
- **Integration tests** (`backend/tests/api_test.go`): style `TestXxx` + `t.Run`; helpers `signin(t)`, `req(method, path, body, token)`, `mustOK/must400/must401/must404`; data self-provisioned via API with `time.Now().UnixMilli()` suffixes and inline DELETE cleanup (no `t.Cleanup`, no `t.Parallel`), though some fixed values remain (`TSTORE01`, `updatedadmin`). Covers auth, store CRUD, admin CRUD, role/permission CRUD, public rate, 401 sweep, 404. Requires server + MySQL + Redis; `go run main.go -httpTest` boots server and runs them. Note `-httpTest` does not pass `BASE_URL` to the spawned test process, so a non-8000 app port breaks default targeting.
- **Offline unit tests**: `internal/client/oss_test.go` (OSS signing/ticket/normalization with fake AK/SK, mutates global conf), `internal/conf/app_test.go` (placeholders, XHS/OpenAPI validation), `internal/auth/crypto_test.go` (AES round-trip/wrong key), `internal/task/task_test.go` (sync/DWS guards/errors), `internal/client/xhs/*_test.go` (signing/retry/OAuth refresh under concurrency/order+after-sale quirks with `httptest`), `internal/service/ingest/ingest_test.go` (slicing, adaptive bisection/dedup, normalization, syncer pagination/idempotency/AffectedDates with in-memory fakes/clock), `internal/service/revenue/{dws_builder_test,engine_test}.go` (cent-conserving DWS rebuild, all 10 metrics, zero-denominator null handling, exact 3-factor gap closure, `MIN_SAMPLE=10`, refund analysis), `internal/srv/open/open_test.go` (HMAC canonical signing, skew/nonce replay/IP whitelist/RPM rate limit/scope/channel enforcement, all 7 revenue + 2 cursor sync handlers via Fiber `app.Test`).
- **Shell smoke** (`backend/tests/api_test.sh`): bash + curl + jq; covers auth/store/sys-user/role/permission/ip-ban list/rate/OSS-ticket reachability; asserts some error-code strings; uses **fixed data** (`TEST001`, `testadmin`, `test_role`), so dirty-DB reruns can collide; not run in CI.
- **CI coverage gap**: smoke script is not run; no coverage thresholds/tooling; GORM store adapters (`ingest/store`, `revenue/store`) have compile/vet checks only without live DB unit tests.
- **Known untested/unwired areas**: actual IP-ban behavior, media/OSS confirm flow, system-config CRUD, webhook handling, mail, RSA password flow, refresh-token/device binding, real Redis/GORM store adapters, seed/migration query paths, live XHS sandbox/shop sync (pending merchant credentials).
