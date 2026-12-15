# Web_Repo.Feat_ManhattanCafeee Mobile Skeleton

A uni-app (Vue 3) mobile skeleton (sign-in + Dashboard + Profile): WeChat Mini Program (mp-weixin) primary, H5 for development/debugging, App build supported. Business pages are added under `src/pages/` as needed.

> This directory is a second development of the upstream template [vitesse-uni-app](https://github.com/uni-helper/vitesse-uni-app) (MIT).

## Quick Start

```bash
cp .env.example .env    # API base URL defaults to http://localhost:8000 (backend dev port)
pnpm install            # deps (@ws-hmeqo/util comes from frontend/packages/nuxt-modules in this repo)
pnpm dev                # H5 development
```

## Development Commands

```bash
pnpm dev        # H5 development
pnpm dev wx     # WeChat Mini Program
pnpm build      # H5; pnpm build wx / pnpm build app likewise
pnpm type-check # vue-tsc --noEmit
pnpm test       # vitest (environment: uniapp)
pnpm lint / lint:fix
pnpm gen:api    # alova gen -f → src/api/generated (auto-restores the handwritten index.ts)
```

## Conventions

- `pnpm test` runs pure-logic unit tests (router config, ApiError) with no external dependencies. WeChat DevTools automator smoke testing (boots the compiled miniprogram) is not wired in: the template blanks `manifest.config.ts` `mp-weixin.appid`, so DevTools runs in tourist mode where the automator handshake fails. Add a real appid if you want to restore it.

See the repo root [README.md](../../README.md) for the full architecture and quick start.
