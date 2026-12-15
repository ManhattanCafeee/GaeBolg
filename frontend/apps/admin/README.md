# Web_Repo.Feat_ManhattanCafeee Admin Dashboard

Nuxt 4 SPA admin dashboard (`apps/admin`, srcDir `app/`) in the frontend pnpm workspace.

## Development Commands

```bash
# Run from the frontend/ workspace root (this directory has no standalone lockfile)
pnpm install    # postinstall runs nuxt prepare (generates .nuxt)
pnpm dev        # Nuxt dev :3000, proxies /root/api and /staff/api → :8000
pnpm build      # SPA build (es2020, drop_console)
pnpm generate   # Static generation (prerenders / and /login)
pnpm gen:api    # alova gen -f (backend/docs/swagger.json → packages/apisdk)
npx vue-tsc     # Manual type check
```

Full architecture and quick start: see the repository root [README.md](../../../README.md).
