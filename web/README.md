# Konsolai web

The local web frontend for Konsolai. It is a small React + Vite + TypeScript app
that talks to the `konsolai web` server over the contract in
[`../docs/web-api.md`](../docs/web-api.md). The server binds loopback only and
serves the committed build from `../internal/web/dist`.

## Development

```sh
cd web
npm ci --ignore-scripts
npm run dev        # Vite on http://127.0.0.1:5173
npm run build      # tsc --noEmit && vite build into ../internal/web/dist
npx tsc --noEmit
```

`import.meta.env.DEV` selects the fixture mock in `src/mock.ts`. The mock is
imported dynamically and only under Vite's dev mode, so it is never part of the
production bundle: the built `assets/app.js` has no fixture strings. In the dev
mock a scripted turn demonstrates the SSE event sequence (tool activity, plan
question, streamed answer, stats, notices); the trajectory tab is served from
`src/fixtures/trajectory.json`.

## Build output

The build writes exactly three committed files:

- `internal/web/dist/index.html` (no inline script or style; CSP-safe)
- `internal/web/dist/assets/app.js`
- `internal/web/dist/assets/app.css`

The Vite config pins those names. The server sets the CSP, `nosniff` and
`no-referrer` headers; the app adds no remote assets, fonts, icons or CSS
frameworks.

## Fixtures and types

`src/types.ts` mirrors the v1 contract. `src/fixtures/` holds one fixture per
endpoint (`bootstrap.json`, `sessions.json`, `session.json`, `trajectory.json`,
`turn.json`, `error.json`) and `events.json` covers every wire event type,
question, `context_reset` and `stream_closed` frame. The intended source of truth
for these fixtures is a Go test on the `internal/web` side (Track S); the current
files are hand-written mirrors and can be regenerated in place at the same paths
without changing the frontend imports.
