# Repository Guidelines

Go backend-only repository. English identifiers, English comments/docs. MIT.

- `backend/` — Go 1.25 single binary (module `github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee`). Fiber v3 REST + GORM/MySQL + Redis + cron. OpenAPI 3.1 (swag v2) → Scalar UI.
- `docs/` — migration runbook/sql, ER diagram, dependency matrix.

## Architecture & Data Flow

```text
main.go
  ├─ flag.Setup()               — CLI flags: rstdb / migration / adminadd / sync / httpTest
  ├─ vipers.Watch(conf.Reload, db.Reload)   — conf.toml hot reload (partial)
  └─ concur.Run(srv.Setup, task.Setup)      — HTTP server + cron (exchange rate sync)
```

**⚠️ `init()` side effects run before flags**: `internal/conf` loads conf.toml, `internal/db`'s `init()` runs AutoMigrate + seeds + Redis ping (Fatal on failure) before `main()`. Every command (incl. `-rstdb`) requires MySQL + Redis up and a valid `conf.toml`; missing conf.toml → Fatal. Test binaries skip flag/conf loading via `IsTestBinary()` (`-test.` in os.Args).

`db.Migration()` runs at **every startup**: AutoMigrate (11 models: SysUser, Store, UserStore, Role, Permission, ModelHasRoles, RefreshTokenRecord, IpBan, Media, SystemConfig, Rate) + `SeedRBAC()` + `SeedSystemConfigs()` (`sidebar.hidden`/`sidebar.order` keys) + `ensureDefaultAdmin()` (empty DB → `admin`/`123456`, role super_admin) + `user_stores` backfill.

```text
srv.Setup() → Fiber v3
  ├─ CORS (AllowHeaders: Content-Type, Authorization, X-User-ID, X-Active-Store-ID)
  ├─ static / (skipped when app.nginx=true) → static /media → Scalar /docs/*
  ├─ /api/v1      (public)  → GET /rate/:code, All /webhook/wechat (WeChat Pay signature verify)
  └─ /root/api/v1 (admin)   → FastLogger → JWT → ActiveStoreMiddleware → RequirePermission("slug") per route
```

- **Auth**: outer HS256 JWS whose payload is AES-256-GCM-encrypted claims (key = SHA-256(secret), short field names `ut/uid/rl/si/sp/ust`); read via `c.Locals("auth_claims")`. Refresh tokens: random bytes, SHA-256 hash stored, rotation + blacklist + per-user SETNX lock (`rt:lock:<uid>`); busy → `err.token.refresh.locked`. Passwords: bcrypt (`BeforeSave` hook) + RSA-OAEP-SHA256 client-side encryption (`encrypted:true`), legacy plaintext auto-upgraded; plaintext >20 chars rejected. WeChat login `signin-wechat`/`signin-bind` (`dev-signin` only when `WxSandbox`).
- **RBAC**: users→roles→permissions (polymorphic `model_has_roles`); wildcard slugs (`store.*`); Redis cache `rbac:perm:<roleSlug>` TTL 5min + `__empty__` sentinel + DB fallback; `super_admin` (user 1) bypasses all. Role changes call `EvictPermCache`. Seeds: permissions + `super_admin/admin` roles; seed roles re-synced via `Association("Permissions").Replace`.
- **Multi-store**: `ActiveStoreMiddleware` reads header `X-Active-Store-ID` (invalid → 400 `err.invalid_store_id`, out of scope → 403); `GetEffectiveStoreIDs` (active store else JWT store ids); `AssertStoreAccess` for `:storeId`/`:id` paths.
- **Login defense**: `LoginRateLimiter` (Redis Lua INCR+EXPIRE `login:attempt:<ip>`) auto-bans via `IpBanService.Block` (DB `ip_bans` source of truth + Redis mirror, fail-open); 429 `err.login.throttled` / `err.login.ip.blocked`.
- **OSS** (Aliyun presigned direct upload): key `<prefix>/<module>/<yyyyMM>/<uid>/<file>`, module whitelist `avatar/media`, img `.jpg .jpeg .png .webp` / vid `.mp4`; `Ticket` signs PUT (TTL 900s, content-type is signed — client must echo it) → `ConfirmMedia` checks ownership/size/MIME (5-segment key + `parts[3]==uid`); `oss.enabled=false` → `err.not.implement`.
- **Task**: cron v3 with seconds `0 0 0,12 * * ?` → `Rate()` = TRUNCATE `rates` then refetch per base currency.
- **Config**: `internal/conf` (Viper→struct + defaults + validate tags + `checkPlaceholders`); debug=false rejects `CHANGE_ME`-style placeholders (Fatal); 17 TOML sections (app/smtp/jwt/token/proxy/cors/log/db/redis/resources/wechat/wechat.pay/wechat.pem/exchangerate/oss/crypto/login_rate_limit).

## Key Directories

| Directory | Purpose |
|---|---|
| `backend/internal/conf/` | AppConf/FlagConf; Viper→struct, defaults, reload hook, placeholder gate, IsTestBinary |
| `backend/internal/flag/` | CLI command execution (rstdb/migration/adminadd/sync/httpTest) |
| `backend/internal/db/` | GORM models/queries/migration/seeds (RBAC + default admin + user_stores backfill), orms generic helpers |
| `backend/internal/auth/` | JWT+AES-GCM, RBAC middleware/cache, RSA password crypto, store scope |
| `backend/internal/srv/` | Fiber assembly; `root/` (admin handlers + route table), `base/` (rate + webhook), `internal/` (TokenManager, txtcode, rate limiter, IP-ban, OSS helpers) |
| `backend/internal/client/` | WeChat login/pay/verify, exchange rates, Aliyun OSS presigned, resty |
| `backend/internal/task/` | cron: exchange rate sync |
| `backend/tests/` | Go integration tests + bash smoke script |
| `backend/docs/` | Generated swagger (committed; Scalar UI source, **do not hand-edit**) |
| `docs/` | migrations.md/sql (runbook), er-diagram.mmd (11 entities), DEPENDENCIES.md |

## Development Commands (run in `backend/`)

```bash
docker compose up -d                # root: MySQL 8.4 :3306 (root/changeme, db web_repo_feat_manhattan_cafeee) + Redis 7 :6379
cp conf.example.toml conf.toml      # required (gitignored); missing = startup Fatal
go run main.go                      # server :8000
go run main.go -rstdb               # drop & recreate DB (runs AFTER one migrate+seed pass)
go run main.go -migration           # AutoMigrate + seeds (also runs at every startup)
go run main.go -adminadd            # interactive super_admin creation
go run main.go -sync                # run exchange-rate sync now
go run main.go -httpTest            # boot server + run integration tests (refuses busy :8000)
go fmt ./...                        # format only — no linter
go vet ./...
swag init -g main.go --parseInternal --parseDependency --v3.1   # regenerate backend/docs/
```

## Code Conventions & Common Patterns

### Backend (Go)

- **Error handling**: every handler returns `error`; `fext.ErrorHandler` renders `*fext.Fail{Status, Code, Message, System}` (System shown only in debug, always logged); default 400. String codes centralized in `internal/srv/internal/txtcode.go`, style `err.<noun>.<verb>` dot-separated lowercase (`err.record.not.found`, `err.sign.in.failed`; `err.verfication.code`'s typo is canonical).
- **Parsing**: `fext.BodyVarser[T]` / `fext.QueryVarser[orms.Pagination]` with validator tags; 201 via `fext.Status(c, fiber.StatusCreated)`.
- **Transactions**: multi-step writes use `db.Tx.Transaction(func(tx *gorm.DB) error {...})` (DeleteAdmin, SetStoreIDs/SetModelRoles, token rotation, SignInBind).
- **DTOs**: per-resource `XxxIn`/`XxxOut` + mapping funcs (`toUserOut` etc.); swagger `@ID = Resource__action` (`Admin__list`, `Oss__ticket`), `@Tags a-root-<resource>`, `@Security Bearer`; decimal fields `swaggertype:"string"`.
- **Models**: embed `orms.Model[uint]`/`orms.IDModel[uint]`; snake_case columns with English `comment`; status as string-const types (`SysUserStatus` normal/disabled etc.); polymorphic `ModelHasRoles{RoleID, ModelType, ModelID}`; queries via `orms` generics (`orms.First/IFirst/Create/UpdatesByID/Delete/Exists/Page/Pagination`).
- **CRUD**: pre-check (`orms.Exists`/GetX → 404 `err.record.not.found`) → create/update → return DTO; deletes return `c.JSON(map[string]string{"message":"ok"})`.
- **RBAC**: `rp("xxx.view")` after JWT; field masking `auth.HasAnyPermission(roleSlugs, "admin.role.view")`; store scope `ActiveStoreMiddleware` + `GetEffectiveStoreIDs`.
- **Naming**: handlers `ListAdmins/GetAdmin/CreateAdmin/UpdateAdmin/DeleteAdmin`; tabs, `go fmt` only, no linter.

## Important Files

| File | Purpose |
|---|---|
| `backend/main.go` | Entry: flags → config watch → concurrent srv+task; swagger annotations |
| `backend/conf.example.toml` | Committed config template (all placeholders; `cp` to conf.toml; debug=false rejects placeholders) |
| `backend/internal/conf/app.go` | AppConf struct — maps every Viper key + defaults + placeholder gate |
| `backend/internal/db/db.go` | GORM+Redis init, AutoMigrate, reload |
| `backend/internal/db/seed.go` | Idempotent RBAC seeds + default admin + super_admin(user 1) + user_stores backfill |
| `backend/internal/srv/srv.go` | Fiber assembly: CORS/static/Scalar/two route groups |
| `backend/internal/srv/root/srv.go` | Admin route table (endpoint → permission slug) — add endpoints here first |
| `backend/internal/srv/internal/txtcode.go` | All error-code constants |
| `backend/internal/srv/internal/token.go` | Refresh token rotation/blacklist/distributed lock |
| `backend/internal/auth/{jwt,rbac,cache,store,password_crypto}.go` | JWT/AES-GCM, permission middleware, Redis cache, store scope, RSA |
| `backend/internal/client/{wechat,oss,rate}.go` | WeChat login/pay/verify, OSS presigned, exchange rates |
| `backend/internal/task/task.go` | cron (rates 00:00/12:00) |
| `docs/migrations.md` + `migrations.sql` | Manual prod migrations (2 schema + 1 English-ification data migration; rest owned by AutoMigrate) |
| `docs/er-diagram.mmd` | 11-entity ER diagram |
| `.github/workflows/backend.yml` | Backend CI |

## Runtime/Tooling Preferences

- **Go**: 1.25.0; Fiber v3.1.0, GORM v1.31.1/mysql v1.5.7, go-redis v9.18.0, shopspring/decimal v1.4.0, cron v3, viper. Non-GA pins: `natools4go v1.24.4` (personal lib), `swag v2.0.0-rc5`, `resty v3.0.0-beta.6` (upgrades need full CI, see DEPENDENCIES.md).
- **Config**: TOML via Viper, fsnotify hot reload is **partial** — JWT secret/WeChat client/RSA key captured at boot (restart required); OSS client rebuilt per call; gorm log level follows reload.
- **API docs**: swag v2 → OpenAPI 3.1, Scalar UI `/docs/*`. Regenerate `backend/docs/` with `swag init`; never hand-edit generated docs.
- **Formatting**: backend tabs/go fmt (no linter).
- **Git**: no submodules.

## Testing & QA

| Area | Framework | Command | Notes |
|---|---|---|---|
| Backend integration | Go stdlib `testing` | `go run main.go -httpTest`, or `go test -v ./tests/ -timeout 120s` against a live server | Needs MySQL+Redis; env `BASE_URL` (default `http://127.0.0.1:8000`), `ADMIN_USER`/`ADMIN_PASS` (default admin/123456, seeded). Style: top-level `TestXxx` + `t.Run`; helpers `signin(t)`/`req(...)`/`mustOK/must400/must401/must404`; data self-provisioned via API with `time.Now().UnixMilli()` suffixes + inline deletes (no t.Cleanup, no t.Parallel); HTTP-status assertions only, never body codes. Covers auth, store CRUD, admin CRUD, role/permission, public rate, 401 sweep, 404. |
| Backend unit | Go stdlib `testing` | `go test ./internal/client/ ./internal/conf/` | Offline: OSS signing/Ticket (fake AK/SK, seeds global conf.App — sequential only), checkPlaceholders gate (in-memory, IsTestBinary skips conf.toml). |
| Backend smoke | bash + curl + jq | `bash tests/api_test.sh [base] [user] [pass]` | Covers auth/store/sys-user/role/permission/ip-ban/rate/oss-ticket; exit 0/1. ⚠️ uses FIXED data (code TEST001, testadmin, test_role) — re-running against a dirty DB can fail on collisions; asserts error-code strings. |

**CI** (`.github/workflows/backend.yml`): mysql:8.4 + redis:7-alpine service containers → gofmt -l / go vet / go build → `cp conf.example.toml conf.toml` → `go run main.go -httpTest` → unit tests.

**Known gaps**: no rate-limit/IP-ban behavior tests, no media/OSS success flow, no system-config CRUD tests.

## Gotchas

- **`backend/conf.toml` is gitignored** — copy from conf.example.toml; production mode (debug=false) refuses example placeholders; local dev conf.toml carries dev credentials.
- **`-rstdb` timing**: the db package init already ran one migrate+seed pass before the drop/recreate executes.
- **Seed idempotency**: permissions insert-if-slug-absent; system roles get permission associations `Replace`d to seed defs (non-system roles untouched); `CleanSeededWildcards` removes stale `%.*` permissions; default admin created only when sys_users is fully empty.
- **Hot-reload boundary**: JWT/WeChat/RSA keys are startup-fixed; OSS config follows reload.
- **Sandbox**: dev conf commonly sets `app.nginx=true` (skips static dir); `WxSandbox` opens `/auth/dev-signin`; `WxPay` forces amount 1 in debug.
- **`RateCurrencies=[]`** → TRUNCATE with no inserts; `GET /rate/:code` returns 200 `{}`.
- **Not enforced**: `token.device_bind`/`max_devices_per_user` loaded but unused; import/export hard cap 50000 rows (legacy).
