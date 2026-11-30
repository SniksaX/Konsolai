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

## Live wiring

Production runs use the same contract the server will expose:

- the composer posts `POST /api/turns`; a second start while one is active shows
  the server's `409 busy` message instead of a generic error;
- `/events` drives the chat: turns, tool activity, plans, questions, streamed
  text, stats and the final `turn_ended` frame (the footer badge and the notice
  show the exit code, including `refused · exit 6`);
- the stream is read with `fetch`, keeps the last SSE id and reconnects with the
  `Last-Event-ID` header; `context_reset` resynchronises the session, and a
  missing live adapter (`404`/`501`) is shown as an offline stream rather than
  retried forever;
- question cards post `POST /api/turns/{id}/answer` and disable while the answer
  is in flight; the same question is not shown again if the stream replays it;
- Stop calls `POST /api/turns/{id}/cancel` and shows a stopping state;
- the trajectory tab fetches `GET /api/sessions/{id}/trajectory`; while that
  endpoint is missing (the current adapter answers 404/501) it shows the
  committed sample and labels it `sample data`.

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
