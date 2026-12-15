# Repository Guidelines

Multi-platform full-stack template repo ("Smart Store Project"): three independent build units sharing a common infrastructure layer (auth/RBAC/multi-store context/media/OSS/exchange rates/email), with business domains stripped out for second-phase development. English identifiers, English comments/docs (full CN→EN conversion 2026-08-27, see `docs/translation-glossary.md`). MIT.

- `backend/` — Go 1.25 single binary (module `github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee`). Fiber v3 REST + GORM/MySQL + Redis + cron. OpenAPI 3.1 (swag v2) → Scalar UI.
- `frontend/` — standalone pnpm workspace: Nuxt 4 SPA admin (`apps/admin`, srcDir `app/`) + generated alova SDK (`packages/apisdk`) + vendored modules `packages/nuxt-modules` (16 internal `@ws-hmeqo/*` Nuxt modules + prettier config).
- `uniapp/web-repo-feat-manhattan-cafeee/` — independent pnpm 9 uni-app (Vue 3) mobile skeleton: login (password/WeChat) + Workbench + Profile. mp-weixin primary, H5 for dev, App build supported. Based on vitesse-uni-app template.

## Architecture & Data Flow

### Backend

```text
main.go
  ├─ flag.Setup()               — CLI flags: rstdb / migration / adminadd / sync / httpTest
  ├─ vipers.Watch(conf.Reload, db.Reload)   — conf.toml hot reload (partial, see Runtime)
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

### Admin request flow

```text
Page → Apis.aRootAdmin.Admin__list({params}).send()
  → createApis.ts Proxy (records dotted path → apiDefinitions[tag.name]=[METHOD,url]; pathParams {id} substitution; auto FormData when data contains Blobs)
  → alovaInstance: Bearer (localStorage.auth.token) + X-Active-Store-ID
  → baseURL = runtimeConfig.public.apiBase '' → same-origin relative; dev Vite proxy /root/api + /staff/api → :8000
  → HTTP 401 → single-flight refresh (POST /root/api/v1/auth/refresh {user_id, refresh_token}) → retry once
  → unwrap {code:'0', data}; failures throw BizError and emit request:error → authAdapter.client.ts toast + logout + redirect /login
```

- Route guard: `definePageMeta({ auth: 'authenticated', permissions: ['role.view'] })` (login page `auth:'guest'` + `layout:false`); global `auth` middleware from `@ws-hmeqo/nuxt-infra` (handles `guest`/`authenticated`/`optional` meta + permission checks → 403). Fine-grained in-template gating via `usePermissions().hasPermission()` (`*`/`group.*` wildcards, super_admin bypass).
- Multi-store: `useActiveStore` persists `activeStoreId` → `X-Active-Store-ID` header; `AppStoreSwitcher` in the layout.
- Login: `GET /auth/password-pubkey` (raw fetch, cached) → RSA-OAEP encrypt → `AdminAuth__signIn {username,password,encrypted:true}` → `Auth__me` hydrates roles/stores.

### Uniapp staff client

- Entry `src/main.ts`: createSSRApp + Pinia + `routeInterceptor.install()` + `import '@/api/generated'` (side effect: mounts Apis) + uno.css.
- File-based routing (`@uni-helper/vite-plugin-uni-pages`): every `.vue` under `src/pages/` is a route, `definePage({ layout, type, style })` custom block; `pages.config.ts` = globalStyle (custom nav) + text-only tabBar (Workbench/Profile). `pages.json`/`manifest.json` are **generated and gitignored** — never hand-edit; `unh.config.ts` alias `wx` → mp-weixin.
- Nav guard `src/router/interceptor.ts` (`uni.addInterceptor` on navigateTo/redirectTo/reLaunch/switchTab); path constants `src/router/config.ts` (`PP.*` + `TAB_PATHS`) — never hardcode route strings. ⚠️ the login page's `redirect` param is never consumed.
- API: handwritten alova instance `src/api/generated/index.ts` (@alova/adapter-uniapp, Bearer + X-User-ID + X-Active-Store-ID, 401 single-flight refresh + replay, `code!=='0'` → ApiError, `cacheFor:null`); restored from `index.ts.handwritten` by `gen:api` — edit the `.handwritten` backup. Uniapp call style: `Apis.aRootOss.Oss__ticket({data})` (no `.send()`).
- Auth state: `uni.storage` keys `'token'` ({userId, token, refreshToken, expiresAt}, exp decoded from JWT), `'user'`, `'activeStoreId'`; `isLoggedIn` does not check expiry.

## Key Directories

|Directory|Purpose|
|---|---|
|`backend/internal/conf/`|AppConf/FlagConf; Viper→struct, defaults, reload hook, placeholder gate, IsTestBinary|
|`backend/internal/flag/`|CLI command execution (rstdb/migration/adminadd/sync/httpTest)|
|`backend/internal/db/`|GORM models/queries/migration/seeds (RBAC + default admin + user_stores backfill), orms generic helpers|
|`backend/internal/auth/`|JWT+AES-GCM, RBAC middleware/cache, RSA password crypto, store scope|
|`backend/internal/srv/`|Fiber assembly; `root/` (admin handlers + route table), `base/` (rate + webhook), `internal/` (TokenManager, txtcode, rate limiter, IP-ban, OSS helpers)|
|`backend/internal/client/`|WeChat login/pay/verify, exchange rates, Aliyun OSS presigned, resty|
|`backend/internal/task/`|cron: exchange rate sync|
|`backend/tests/`|Go integration tests + bash smoke script|
|`backend/docs/`|Generated swagger (committed; Scalar UI source, **do not hand-edit**)|
|`frontend/apps/admin/app/`|Nuxt srcDir: `pages/` (8 routes), `components/ui/` (shadcn), `components/admin/`, `composables/`, `layouts/`, `plugins/`, `config/` (menu-registry, perm-labels)|
|`frontend/packages/apisdk/`|Generated alova client (`lib/api/` do not hand-edit) + authState store + composables/utils|
|`frontend/packages/nuxt-modules/`|Vendored internal Nuxt modules (alova, nuxt-infra, shadcn, tailwindcss, unocss, util, … — 16 total; `unocss` + `shadcn-unocss` excluded from workspace) + `.prettierrc.json`|
|`uniapp/.../src/pages/`|File-based routes: `login/`, `staff/` (Workbench/Profile)|
|`uniapp/.../src/{router,stores,composables,components,api,style}/`|Nav guard, Pinia stores (uni.storage persistence), auto-imported composables, AppNavbar etc., handwritten alova instance, SCSS tokens|
|`docs/`|CODING-STANDARDS.md (uni-app conventions audit), DEPENDENCIES.md (dependency matrix), migrations.md/sql (runbook), er-diagram.mmd (11 entities), translation-glossary.md (CN→EN source of truth)|

## Development Commands

### Backend (run in `backend/`)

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

### Admin frontend (workspace scripts in `frontend/`, dev/build scripts in `frontend/apps/admin/`)

```bash
pnpm install                        # postinstall runs nuxt prepare (generates .nuxt, needed by lint)
pnpm --filter admin dev             # or cd apps/admin && pnpm dev — Nuxt dev :3000, proxy /root/api → :8000
pnpm --filter admin build           # SPA (es2020, drop_console)
pnpm --filter admin generate        # static generation (prerenders / and /login)
pnpm check                          # lint + prettier (config in packages/nuxt-modules)
pnpm type-check                     # --filter admin vue-tsc
npx vue-tsc                         # manual type-check (from apps/admin)
pnpm gen:api                        # alova gen -f: backend/docs/swagger.json → packages/apisdk/lib/api
```

⚠️ `frontend/package.json` only has lint/format/check/type-check/gen:api; dev/build live in `apps/admin` (README's bare `pnpm dev` at workspace root is stale).

### Uniapp (run in `uniapp/web-repo-feat-manhattan-cafeee/`, pnpm@9.15.4)

```bash
cp .env.example .env                # VITE_API_BASE_URL=http://localhost:8000
pnpm install                        # @ws-hmeqo/util is a file: dep into packages/nuxt-modules; postinstall installs simple-git-hooks
pnpm dev                            # H5 (unh dev; also `pnpm dev wx` for WeChat Mini Program)
pnpm build / pnpm build wx / pnpm build app
pnpm type-check                     # vue-tsc --noEmit
pnpm test                           # vitest (watch mode; single pass: pnpm vitest run)
pnpm lint / pnpm lint:fix
pnpm gen:api                        # alova gen -f → src/api/generated, then restores handwritten index.ts
```

### Root

```bash
pnpm exec backlog ...               # AI-agent orchestrator CLI (init/board/serve/task/subtask/claim/runs/...)
                                    # repo has no .backlog/ state (stripped from template) → backlog init first
```

Root `package.json` has **no scripts and is not a workspace** — only devDependency `backlog ^1.4.56` + devEngines `pnpm ^11.8.0`.

## Code Conventions & Common Patterns

### Backend (Go)

- **Error handling**: every handler returns `error`; `fext.ErrorHandler` renders `*fext.Fail{Status, Code, Message, System}` (System shown only in debug, always logged); default 400. String codes centralized in `internal/srv/internal/txtcode.go`, style `err.<noun>.<verb>` dot-separated lowercase (`err.record.not.found`, `err.sign.in.failed`; `err.verfication.code`'s typo is canonical). Frontend matches these strings.
- **Parsing**: `fext.BodyVarser[T]` / `fext.QueryVarser[orms.Pagination]` with validator tags; 201 via `fext.Status(c, fiber.StatusCreated)`.
- **Transactions**: multi-step writes use `db.Tx.Transaction(func(tx *gorm.DB) error {...})` (DeleteAdmin, SetStoreIDs/SetModelRoles, token rotation, SignInBind).
- **DTOs**: per-resource `XxxIn`/`XxxOut` + mapping funcs (`toUserOut` etc.); swagger `@ID = Resource__action` (`Admin__list`, `Oss__ticket`), `@Tags a-root-<resource>`, `@Security Bearer`; decimal fields `swaggertype:"string"`.
- **Models**: embed `orms.Model[uint]`/`orms.IDModel[uint]`; snake_case columns with English `comment`; status as string-const types (`SysUserStatus` normal/disabled etc.); polymorphic `ModelHasRoles{RoleID, ModelType, ModelID}`; queries via `orms` generics (`orms.First/IFirst/Create/UpdatesByID/Delete/Exists/Page/Pagination`).
- **CRUD**: pre-check (`orms.Exists`/GetX → 404 `err.record.not.found`) → create/update → return DTO; deletes return `c.JSON(map[string]string{"message":"ok"})`.
- **RBAC**: `rp("xxx.view")` after JWT; field masking `auth.HasAnyPermission(roleSlugs, "admin.role.view")`; store scope `ActiveStoreMiddleware` + `GetEffectiveStoreIDs`.
- **Naming**: handlers `ListAdmins/GetAdmin/CreateAdmin/UpdateAdmin/DeleteAdmin`; tabs, `go fmt` only, no linter.

### Admin frontend (Vue 3 + Nuxt 4 SPA)

- **API**: `Apis.<tag>.<Controller>__<action>({ params, data, pathParams }).send()` → unwrapped business data. Lists: `useRequest(() => Apis...({params}), { immediate: false })` + `extractData`/`extractTotal` (`utils/pagination.ts`: `content ?? list ?? items ?? data`); simple pages use manual `ref<T[]>` + `async load()` (do **not** use `useAsyncData` in SPA).
- **Permissions**: `hasPermission('spu.view')` / `hasAnyPermission` / `isSuperAdmin` (wildcards supported) — guard both templates and scripts.
- **Forms/dialogs**: inline `ref` + `v-model` (no vee-validate in pages); Dialog components `props(record|null)` + `defineModel<boolean>('open')` + `defineEmits<{save:[data]}>` + `watch(open, resetForm)`; parent owns CRUD: `try { await send(); notify.success(); refresh() } catch { notify.apiError(err) }`; deletes via `ConfirmDelete` (AlertDialog).
- **Tables**: `useTableColumns` composable — permission-filtered columns, pinning, ResizeObserver sticky offsets; `AppPagination` (shown when total>size).
- **UI**: shadcn-vue (Reka UI), `cn()` = twMerge(clsx(...)), Tailwind v4 (oklch CSS vars, `.dark` class), `@lucide/vue` icons.
- **Auth storage**: localStorage `auth` = `{token, refreshToken, userId, user, roles, permissions}` (synced with `authState` store via `useState('auth')` + watch); separate key `activeStoreId`; session-level `sidebar_configs` (sessionStorage); theme cookie `color-mode`.
- **Menu**: `config/menu-registry.ts` (`MenuItemDef{id,to,label,desc,icon:markRaw(Component),perm?,group}`) + `config/perm-labels.ts`; `useDashboardShortcuts` (localStorage `dashboard-shortcuts`).
- **Generated SDK files** (`packages/apisdk/lib/api/{apiDefinitions,globals,defaults,to,createApis}.ts`) are never hand-edited.

### Uniapp (Vue 3 + uni-app)

- **Auto-imports**: `definePage`, `ref`, `computed`, `onShow`, `uni.*`, Pinia stores, composables, components (incl. `components/staff/`) are all global — pages need no imports. Manual imports only: `Apis`, `import type { Root_* }`, `PP`.
- **SFC rules** (docs/CODING-STANDARDS.md): `<script setup lang="ts">` only; tag order script→template→style; `defineProps<T>()` + `withDefaults`; emit shorthand `defineEmits<{ close: [] }>`; function declarations over arrows; definePage right after imports.
- **Tab pages fetch data in `onShow`** (tabs stay alive; not `onMounted`); errors → `uni.showToast({icon:'none'})`.
- **Platform forks**: `// #ifdef H5` / `// #ifdef MP-WEIXIN` conditional compilation for real platform divergence (login flow, image upload, avatar picker, canvas compress). ⚠️ keep both branches in any conditional-compilation block — stripping one branch breaks the other platform (see useImageCompress comments).
- **Routing/global config never conditional**: everything lives in `pages.config.ts`; navigate via `PP.*` constants + `uni.switchTab`/`uni.navigateTo`.
- **Styling**: SCSS tokens `$app-*` + mixins (`app-card`, `app-safe-top/bottom`, `app-flex-*`) in `src/style/tokens.scss`, globally injected via vite `additionalData`; `rpx` units; UnoCSS `i-carbon-*` icons for one-off spacing/colors, scoped SCSS for structure (≤2-3 nesting); page styles `lang="scss" scoped`.
- **State**: Pinia setup stores persisted via `uni.getStorageSync` (no plugin, `readPersisted()` factory); `effectiveStoreID = activeStoreId ?? store_id ?? 0`; stale activeStoreId cleared when stores change.
- **Naming**: kebab-case pages, PascalCase components, stores `useXxxStore` (feature-name file), composables `useXxx` (file = function name), constants `UPPER_SNAKE_CASE`, CSS classes kebab-case (+ `.is-*` variants).

## Important Files

|File|Purpose|
|---|---|
|`backend/main.go`|Entry: flags → config watch → concurrent srv+task; swagger annotations|
|`backend/conf.example.toml`|Committed config template (all placeholders; `cp` to conf.toml; debug=false rejects placeholders)|
|`backend/internal/conf/app.go`|AppConf struct — maps every Viper key + defaults + placeholder gate|
|`backend/internal/db/db.go`|GORM+Redis init, AutoMigrate, reload|
|`backend/internal/db/seed.go`|Idempotent RBAC seeds + default admin + super_admin(user 1) + user_stores backfill|
|`backend/internal/srv/srv.go`|Fiber assembly: CORS/static/Scalar/two route groups|
|`backend/internal/srv/root/srv.go`|Admin route table (endpoint → permission slug) — add endpoints here first|
|`backend/internal/srv/internal/txtcode.go`|All error-code constants|
|`backend/internal/srv/internal/token.go`|Refresh token rotation/blacklist/distributed lock|
|`backend/internal/auth/{jwt,rbac,cache,store,password_crypto}.go`|JWT/AES-GCM, permission middleware, Redis cache, store scope, RSA|
|`backend/internal/client/{wechat,oss,rate}.go`|WeChat login/pay/verify, OSS presigned, exchange rates|
|`backend/internal/task/task.go`|cron (rates 00:00/12:00)|
|`frontend/apps/admin/nuxt.config.ts`|SPA config, modules, proxy, build target, apiBase|
|`frontend/apps/admin/app/pages/sys-user.vue`|Canonical CRUD page: guard, useRequest, useTableColumns, dialog CRUD|
|`frontend/apps/admin/app/config/menu-registry.ts`|Sidebar menu single source of truth|
|`frontend/packages/apisdk/lib/api/index.ts`|alovaInstance: auth headers, 401 single-flight refresh, unwrap|
|`frontend/packages/apisdk/lib/api/createApis.ts`|Generated `Apis.*` proxy chain|
|`frontend/apps/admin/app/plugins/authAdapter.client.ts`|401 toast/logout/redirect; auth adapter for route guards|
|`uniapp/.../pages.config.ts`|Global style + tabBar source of truth (pages.json generated)|
|`uniapp/.../src/router/interceptor.ts`|Auth nav guard|
|`uniapp/.../src/api/generated/index.ts`|Handwritten alova instance (`index.ts.handwritten` is the backup — edit that)|
|`uniapp/.../vite.config.ts`|uni-helper plugin stack + SCSS token injection|
|`docs/CODING-STANDARDS.md`|uni-app coding conventions (audit report, authoritative details)|
|`docs/DEPENDENCIES.md`|Non-GA/private dependency matrix + upgrade gates|
|`docs/migrations.md` + `migrations.sql`|Manual prod migrations (2 schema + 1 English-ification data migration; rest of schema owned by AutoMigrate)|
|`docs/er-diagram.mmd`|11-entity ER diagram|
|`.github/workflows/{backend,frontend}.yml`|Backend/frontend CI; uniapp has its own check.yml|

## Runtime/Tooling Preferences

- **Go**: 1.25.0; Fiber v3.1.0, GORM v1.31.1/mysql v1.5.7, go-redis v9.18.0, shopspring/decimal v1.4.0, cron v3, viper. Non-GA pins: `natools4go v1.24.4` (personal lib), `swag v2.0.0-rc5`, `resty v3.0.0-beta.6` (upgrades need full CI, see DEPENDENCIES.md).
- **Node**: uniapp `.node-version` 22; frontend CI node 22.x (Nuxt 4 needs ≥20.19 / ≥22.12).
- **pnpm**: root devEngines `^11.8.0` (root only); `frontend/` has its own workspace + v9 lockfile (pnpm 11.9.0); **uniapp is independent**: `pnpm@9.15.4`, own lockfile, `.npmrc` (strict-peer-dependencies=false, shamefully-hoist) — always run separately inside `uniapp/web-repo-feat-manhattan-cafeee/`. Mixing directories with pnpm hits lockfile conflicts.
- **Config**: TOML via Viper, fsnotify hot reload is **partial** — JWT secret/WeChat client/RSA key captured at boot (restart required); OSS client rebuilt per call; gorm log level follows reload.
- **API docs**: swag v2 → OpenAPI 3.1, Scalar UI `/docs/*`.
- **Codegen chain**: `swag init` (backend) → `pnpm gen:api` (frontend and uniapp separately). Regenerate both SDKs in the same PR when contracts change; a swag upgrade must regenerate docs + both SDKs together. Generated files never hand-edited (uniapp's `index.ts` restored from `.handwritten` — edit that).
- **Git**: no submodules — `frontend/packages/nuxt-modules` is vendored in-repo (inlined 2026-08-27; uniapp `@ws-hmeqo/util` is a `file:` link into it; uniapp's alova.config.ts imports the plugin from `frontend/packages/nuxt-modules/alova`).
- **Formatting**: backend tabs/go fmt (no linter); frontend Prettier (semi:false, singleQuote, printWidth:120, trailingComma:all — config in packages/nuxt-modules); uniapp ESLint (`@uni-helper/eslint-config`, ignores `src/api/generated/**`) + simple-git-hooks pre-commit → lint-staged `eslint --fix` (no prettier in uniapp).
- **Not enforced**: `token.device_bind`/`max_devices_per_user` loaded but unused; import/export hard cap 50000 rows (legacy).

## Testing & QA

|Area|Framework|Command|Notes|
|---|---|---|---|
|Backend integration|Go stdlib `testing`|`go run main.go -httpTest`, or `go test -v ./tests/ -timeout 120s` against a live server|Needs MySQL+Redis; env `BASE_URL` (default `http://127.0.0.1:8000`), `ADMIN_USER`/`ADMIN_PASS` (default admin/123456, seeded). Style: top-level `TestXxx` + `t.Run`; helpers `signin(t)`/`req(...)`/`mustOK/must400/must401/must404`; data self-provisioned via API with `time.Now().UnixMilli()` suffixes + inline deletes (no t.Cleanup, no t.Parallel); HTTP-status assertions only, never body codes. Covers auth, store CRUD, admin CRUD, role/permission, public rate, 401 sweep, 404.|
|Backend unit|Go stdlib `testing`|`go test ./internal/client/ ./internal/conf/`|Offline: OSS signing/Ticket (fake AK/SK, seeds global conf.App — sequential only), checkPlaceholders gate (in-memory, IsTestBinary skips conf.toml).|
|Backend smoke|bash + curl + jq|`bash tests/api_test.sh [base] [user] [pass]`|Covers auth/store/sys-user/role/permission/ip-ban/rate/oss-ticket; exit 0/1. ⚠️ uses FIXED data (code TEST001, testadmin, test_role) — re-running against a dirty DB can fail on collisions; asserts error-code strings.|
|Uniapp|Vitest 4 (node env)|`pnpm test` (watch) / `pnpm vitest run`|5 pure-TS tests (router config constants, ApiError) — no uni-app platform APIs, so `node` environment suffices (vitest-environment-uniapp installed but unused). No component/store tests. **CI never runs this suite.**|
|Admin frontend|No tests|`pnpm check` (lint+prettier), `npx vue-tsc`|Manual type-check.|

**CI** (`.github/workflows/`):
- `backend.yml`: mysql:8.4 + redis:7-alpine service containers → gofmt -l / go vet / go build → `cp conf.example.toml conf.toml` → `go run main.go -httpTest` → unit tests.
- `frontend.yml`: Node 22 + pnpm → install → check / type-check / `--filter admin build`.
- `uniapp/web-repo-feat-manhattan-cafeee/.github/workflows/check.yml`: matrix Node 18/20/22 × ubuntu/windows/macos × lint/typecheck/build (build_cmd: build / build wx / build app, 27 jobs, fail-fast false); no test job.

**Known gaps**: no rate-limit/IP-ban behavior tests, no media/OSS success flow, no system-config CRUD tests; uniapp vitest is CI-blind; admin SPA untested.

## Gotchas

- **`backend/conf.toml` is gitignored** — copy from conf.example.toml; production mode (debug=false) refuses example placeholders; local dev conf.toml carries dev credentials.
- **`-rstdb` timing**: the db package init already ran one migrate+seed pass before the drop/recreate executes.
- **Seed idempotency**: permissions insert-if-slug-absent; system roles get permission associations `Replace`d to seed defs (non-system roles untouched); `CleanSeededWildcards` removes stale `%.*` permissions; default admin created only when sys_users is fully empty.
- **Hot-reload boundary**: JWT/WeChat/RSA keys are startup-fixed; OSS config follows reload.
- **Sandbox**: dev conf commonly sets `app.nginx=true` (skips static dir); `WxSandbox` opens `/auth/dev-signin`; `WxPay` forces amount 1 in debug.
- **`RateCurrencies=[]`** → TRUNCATE with no inserts; `GET /rate/:code` returns 200 `{}`.
- **Uniapp build trap (fixed 2026-08-27)**: a stale 0-byte `src/pages.json` (generated artifact from an interrupted run) crashes dcloudio's `parsePagesJson` → `Cannot read properties of undefined (reading 'subPackages')` during vite config load. `predev`/`prebuild` scripts now auto-remove it; the failure also fixed `pnpm build wx`/`pnpm build` (H5), both verified green.
- **Root is not a workspace**: frontend commands must run inside `frontend/`; mixing directories with pnpm hits lockfile conflicts.
- **Stale READMEs**: root README advertises bare `pnpm dev` in `frontend/` (no such script) and `pnpm dev wx`/`build wx`/`build app` as package scripts (they work only via unh positional forwarding); `docs/migrations.md` omits migrations.sql's 3rd section (2026-08-27 English-ification UPDATEs).
- **`packages/nuxt-modules` inlined 2026-08-27**: the former `nuxt-modules` submodule (incl. English-ification + lint fixes) is now vendored in-repo — no submodule init needed, CI sees the same content.
