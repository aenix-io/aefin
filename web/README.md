# aefin web interface

The finance screens of aefin: Home, Review, Transactions, Invoices, Reports, Plan, Close and Setup. They are built with React 19 and Vite 6 on the aemarket platform's interface kit, and the Go binary serves the built files from `web/dist` (see `embed.go`).

## The interface kit

The kit lives in the aemarket repository, which this repository includes as a git submodule at `web/vendor/aemarket`, pinned to one commit. Two import aliases point into it: `@kit` is `vendor/aemarket/web/src/ui` (components, shell, palette, tables, toasts) and `@kit-src` is `vendor/aemarket/web/src` (charts, CSV, theme, the access policy logic, the stylesheets and fonts). Pieces the kit does not have yet are in `src/parts/`.

A fresh clone needs the submodule before the first build:

```sh
git submodule update --init
cd web
npm ci
npm run build        # writes web/dist, which the Go binary embeds
```

To move the kit to a newer aemarket, check out the wanted commit inside `web/vendor/aemarket` and commit the submodule change.

## Working on it

```sh
npm run dev                    # http://localhost:5175, API proxied to 127.0.0.1:8090
npm run dev -- --mode fixtures # the screens on invented data, without a backend
npm run typecheck
TZ=UTC npx vitest run          # unit tests, a smoke test per screen, axe, the 10k-line filter
```

All test data in `src/fixtures.ts` is invented.
