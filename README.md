# Web_Repo.Feat_ManhattanCafeee

Go backend template built with Fiber v3, GORM/MySQL, Redis, cron jobs, and OpenAPI/Scalar docs.

## Repository Structure

| Directory | Description |
| --- | --- |
| `backend/` | Go 1.25 monolith (Fiber v3 + GORM/MySQL + Redis + cron), module `github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee` |
| `docs/` | Database migration runbook, ER diagram, dependency policy |

## Quick Start

Prerequisites: Go 1.25+, Docker.

```bash
# 1. Start local MySQL + Redis (accounts/ports aligned with conf.example.toml)
docker compose up -d

# 2. Backend: copy the example config, create the DB, start
cd backend
cp conf.example.toml conf.toml    # fill in jwt and other fields as needed
go run main.go -rstdb             # create DB + migrate + seed (auto-creates default admin admin/123456 on an empty DB; change it after first sign-in)
go run main.go                    # listen on :8000
```

> Production deployment: after setting `debug = false` in `conf.toml`, startup rejects example placeholder configs (`checkPlaceholders`); all real secrets must be filled in.

## API Documentation

`swag init -g main.go --parseInternal --parseDependency --v3.1` regenerates `backend/docs/` (OpenAPI 3.1, served via Scalar UI at `/docs/*`).

## Dependency & Version Policy

Version pinning and upgrade gates for non-GA and privately sourced dependencies are in [docs/DEPENDENCIES.md](docs/DEPENDENCIES.md).

## License

MIT, see [LICENSE](LICENSE).
