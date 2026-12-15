# Web_Repo.Feat_ManhattanCafeee

A template monorepo build with nuxt framework and go backend comes with CI/CD flows and alova, swagger for go toolchains to help your Agent coding

## Repository Structure (Three Independent Build Units)

| Directory | Description |
| --- | --- |
| `backend/` | Go 1.25 monolith (Fiber v3 + GORM/MySQL + Redis + cron), module `github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee` |
| `frontend/` | pnpm workspace: Nuxt 4 SPA admin dashboard (`apps/admin`) + alova-generated SDK (`packages/apisdk`) |
| `uniapp/web-repo-feat-manhattan-cafeee/` | Standalone pnpm 9 uni-app mobile skeleton (WeChat Mini Program / H5 / App; Sign In + Dashboard + Profile) |

## Quick Start (Running in 5 Minutes)

Prerequisites: Go 1.25+, Node 22+, pnpm, Docker.

```bash
# 1. Start local MySQL + Redis (accounts/ports aligned with conf.example.toml)
docker compose up -d

# 2. Backend: copy the example config, create the DB, start
cd backend
cp conf.example.toml conf.toml    # fill in jwt and other fields as needed
go run main.go -rstdb             # create DB + migrate + seed (auto-creates default admin admin/123456 on an empty DB; change it after first sign-in)
go run main.go                    # listen on :8000

# 3. Frontend admin dashboard (:3000, dev proxy /root/api → :8000)
cd frontend && pnpm install && pnpm dev
```

## 4. Mobile client (H5 development; pnpm dev wx for WeChat Mini Program)

cd uniapp/web-repo-feat-manhattan-cafeee && pnpm install && pnpm dev

```bash

> Production deployment: after setting `debug = false` in `conf.toml`, startup rejects example placeholder configs (`checkPlaceholders`); all real secrets must be filled in.

## API Generation Chain

`swag init` (backend generates swagger.json) → `pnpm gen:api` (frontend / uniapp generate typed alova clients). Generated files must not be edited by hand; uniapp's `gen:api` automatically restores the handwritten instance `src/api/generated/index.ts`.

## Dependency & Version Policy

Version pinning and upgrade gates for non-GA and privately sourced dependencies are in [docs/DEPENDENCIES.md](docs/DEPENDENCIES.md) (natools4go personal library, swag v2 rc5, resty beta.6, dcloudio alpha pinned).

## License

MIT, see [LICENSE](LICENSE).
