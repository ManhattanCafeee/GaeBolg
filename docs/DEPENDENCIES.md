# Supply Chain & Version Policy

As a public template, this repository pins a set of dependencies from non-GA channels or private sources. Read this table before upgrading and follow the gates.

## Version Matrix (verified 2026-08-27)

### backend (`backend/go.mod`)

| Dependency | Version | Channel | Purpose | Upgrade flow |
|---|---|---|---|---|
| `github.com/natholdallas/natools4go` | v1.24.4 | personal library (public) | fext/orms/ask/flags infrastructure | `go get` → `go build ./...` + `go test ./internal/...` |
| `github.com/swaggo/swag/v2` | v2.0.0-rc5 | RC | docs generation chain (`swag init`) | After upgrading, regenerate and compare the `docs/` diff |
| `resty.dev/v3` | v3.0.0-beta.6 | beta | wechat/rate/oss client HTTP | `go get` → full integration tests (`-httpTest`) |
| `github.com/gofiber/fiber/v3` | v3.1.0 | GA | Web framework | routine |
| `gorm.io/gorm` / `gorm.io/driver/mysql` | v1.31.1 / v1.5.7 | GA | ORM | routine |
| `github.com/redis/go-redis/v9` | v9.18.0 | GA | cache/token/rate limiting | routine |
| `github.com/shopspring/decimal` | v1.4.0 | GA | money arithmetic | routine |

### uniapp (`uniapp/web-repo-feat-manhattan-cafeee/package.json`)

| Dependency | Version | Channel | Upgrade flow |
|---|---|---|---|
| `@dcloudio/*` (uni-app family) | `3.0.0-4080720251210001` (exact pin) | alpha channel | Bump all together → `pnpm build` + `pnpm build wx` + `pnpm build app` full verification across all three ends |

- `packageManager: pnpm@9.15.4` is pinned by package.json
- Version format `<alpha>-<build date>`: upgrade the whole group in sync (H5/MP/App must stay on the same version); never upgrade a single package alone

### frontend (`frontend/` workspace)

| Dependency | Version | Channel | Notes |
|---|---|---|---|
| `@ws-hmeqo/*` (14 packages) | `workspace:^` | source vendored in-repo | Upgrade = edit the in-repo `frontend/packages/nuxt-modules` packages |
| `nuxt` | ^4.4.8 | GA | routine |
| `vue` | ^3.5.38 | GA | routine |
| `typescript` / `vue-tsc` | ^6.0.3 / ^3.3.6 | GA | type-check gate |

## Upgrade Gate Rules

1. **RC/beta/personal-library dependencies** (swag rc5, resty beta.6, natools4go): upgrades must pass the full CI (backend.yml integration tests + frontend.yml + uniapp check.yml); merging on local compile success alone is not allowed.
2. **dcloudio pinned version**: every upgrade must be fully verified by building all three ends (the CI build matrix already covers wx/app); upgrading a single package is treated as an error.
3. **14 packages vendored in-repo**: `@ws-hmeqo/*` sources live in `frontend/packages/nuxt-modules`; upgrades are edited there and verified in the frontend CI.
4. **Generation chain coupling**: `swag` upgrades affect `docs/` and the `gen:api` artifacts of both ends; the regenerated diffs must be committed in the same PR.

## Supply Chain Hygiene

- `go.sum` / `pnpm-lock.yaml` (frontend and uniapp separately) must be committed alongside dependency changes
- New Go dependencies: prefer the GA channel; RC/beta requires the rationale to be noted in the PR description
- Dependency audits: CI does not configure Dependabot/Scorecard; add them as needed before release
