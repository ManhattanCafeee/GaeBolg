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

## Upgrade Gate Rules

1. **RC/beta/personal-library dependencies** (swag rc5, resty beta.6, natools4go): upgrades must pass the full CI (`backend.yml` integration + unit tests); merging on local compile success alone is not allowed.
2. **Generation chain coupling**: `swag` upgrades affect `backend/docs/`; the regenerated diff must be committed in the same PR.

## Supply Chain Hygiene

- `go.sum` must be committed alongside dependency changes
- New Go dependencies: prefer the GA channel; RC/beta requires the rationale to be noted in the PR description
- Dependency audits: CI does not configure Dependabot/Scorecard; add them as needed before release
