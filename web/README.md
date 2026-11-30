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

Production runs use the contract in `../docs/web-api.md`:

- the composer posts `POST /api/turns` with the selected model and approval mode
  (`ask` or `all_safe`); a second active turn shows the clear `409 busy` message;
- `/events` drives the chat: turns, tool activity, plans, questions, streamed
  text, stats and the final `turn_ended` frame (the footer badge and the notice
  show the exit code, including `refused · exit 6`);
- a session with no active turn answers `204`: the stream is shown as `idle`, not
  as an error, and an active turn gets its own turn-keyed stream;
- the stream is read with `fetch`, keeps the last SSE id and reconnects with the
  `Last-Event-ID` header; `context_reset` resynchronises the session; real
  failures appear in a banner with the HTTP method, path and status;
- question cards render from the `question` frame per kind (plan approval with
  steps/files/commands/MCP tools and a monospace preview, the code-running write
  with a heading and numbered preview, the run-written-file command, the remote
  host and what leaves the machine, the private MCP server, outside-plan,
  index/undo/run/set) with exactly the offered choices; the card collapses to a
  one-line answered summary after `POST /api/turns/{id}/answer` succeeds;
- Stop calls `POST /api/turns/{id}/cancel` and shows a stopping state;
- `GET /api/status` is polled every 30 s while the page is visible (and on
  return to the tab) for the model chip states checking/online/degraded/offline;
  the endpoint is optional and the bootstrap states are kept without it;
- the trajectory tab fetches `GET /api/sessions/{id}/trajectory` only; there is no
  sample fallback, and an absent adapter or an empty session shows the empty
  state;
- the footer shows the version with exactly one leading `v`; `?` opens the
  shortcut overlay and `/` in the composer opens the slash-command palette.

The dev mock mirrors this flow (including the idle session stream), so the UI is
usable without the Go server.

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
