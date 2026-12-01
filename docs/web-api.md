# Web API contract (v1)

`konsolai web [--port N] [--no-open]` serves a local UI over the same core. It binds `127.0.0.1` only. The server prints one URL containing a random token and opens the browser when possible. All responses are JSON unless noted; all API/SSE requests require the cookie set by the first exchange. The contract is versioned `v1`.

## Security model

- First exchange: `GET /?token=<256-bit-token>` sets `konsolai_web=<new-token>; HttpOnly; SameSite=Strict; Path=/` and redirects (302) to `/`. The token is compared in constant time. Every later API, SSE and asset request with a cookie value the server issued at an exchange is accepted; a request without one gets `401 {"error":{"code":"unauthorized","message":...}}`.
- `Host` must be `127.0.0.1:<port>` or `localhost:<port>`. `Origin`, when present, must be `http://127.0.0.1:<port>` or `http://localhost:<port>`. A mismatch gets `403`.
- No CORS headers are ever sent. Every response sets:
  - `Content-Security-Policy: default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'`
  - `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`
  - `Cache-Control: no-store` on API and SSE.
- Request bodies are capped at 1 MiB; asset paths are cleaned and must stay under the embedded `dist/`.
- Server-side markdown uses goldmark with raw HTML disabled and unsafe links disabled; output is sanitized HTML with chroma classes. The browser never parses model-controlled HTML otherwise.
- Secrets never cross the API: no environment values, no secrets file, no raw config, no MCP command lines.

## Bootstrap

`GET /api/bootstrap` → `200`
```json
{
  "version": "v1", "app": "0.7.0", "cwd": "/abs/path", "history": "saved",
  "models": [{"name": "main", "model": "…", "remote": false, "status": "up|checking|offline"}],
  "approval": "ask|all_safe",
  "capabilities": {"web": true, "trajectory": true, "commands": true, "files": true}
}
```
`history` is `"saved"` with Postgres and `"not-saved"` with the in-memory backend.

## Sessions

`GET /api/sessions?project=<id|all>&q=<text>` → `200`
```json
{"projects": [{"id": "…", "name": "…", "sessions": [{"id": "…", "title": "…", "status": "finished|failed|active", "age_ms": 120000, "updated_at": "RFC3339"}]}]}
```
`GET /api/sessions/{id}` → `200`
```json
{"id": "…", "title": "…", "status": "…", "created_at": "…", "updated_at": "…",
 "messages": [{"seq": 1, "role": "user|assistant|tool", "content": "…", "html": "<p>…</p>", "tool_calls": [], "tool_call_id": "", "cwd": "…"}],
 "actions": [{"seq": 2, "tool": "…", "kind": "…", "decision": "…", "is_error": false, "duration_ms": 0, "output": "…"}],
 "file_changes": [{"path": "…", "existed": true, "before_hash": "…", "after_hash": "…", "diff": "…"}]}
```
`GET /api/sessions/{id}/trajectory` → `200`
```json
{"events": [{"id": "…", "kind": "USER|ASSISTANT|TOOL|CONTEXT", "lane": "input|model|tools", "summary": "…", "detail": "…", "start": "RFC3339", "duration_ms": 0, "tokens": 0, "result": "…"}]}
```
Fields that were not stored are `null`.

## Turns

`POST /api/turns` body `{"text": "…", "intent": "answer|lookup|act|build", "model": "optional", "approval": "ask|all_safe", "session_id": "optional"}`
→ `201 {"turn_id": "…", "session_id": "…"}`. An absent `session_id` creates a new session; the process never resumes an older session by cwd or idle time. A given `session_id` continues that stored session. An unknown `session_id` returns `404 {"error":{"code":"not_found","message":"session not found"}}` and starts no turn. A second active turn returns `409 {"error":{"code":"busy","message":"one turn is active in this process"}}`. Viewing sessions stays concurrent.
The session row exists before the turn starts: the server creates it with a schema-valid placeholder mode and the configured main model, then the turn writes the routed intent, the serving model and the project onto that row.
The optional `model` is a configured model name from `GET /api/bootstrap`; without it the turn uses the configured main role. The chosen model serves the whole turn on its own endpoint and key, its remote gate applies (a remote choice asks the `remote_confirm` question once per process), `turn_started` names it in `data.model`, and the `stats_ready` serving model is that model. An unknown name returns `400 {"error":{"code":"bad_request","message":"unknown model"}}`.
The optional `approval` overrides the page approval mode for this turn: `ask` always asks the ordinary questions, `all_safe` auto-answers them. Any other value returns `400 {"error":{"code":"bad_request","message":"unknown approval mode"}}`. A per-turn approval never widens the never-auto questions: a code-running write and a run of a file written earlier in the turn are always asked, and the sensitive-write question does not offer approve-all.
`POST /api/turns/{id}/cancel` → `204` (the same cancellation as Ctrl+C).
`POST /api/turns/{id}/answer` body `{"question_id": "…", "decision": "approve|reject|approve_all|quit", "choice": 0}` → `204`. `decision` is required only where the question offers it; `choice` selects an option when `choices` is non-empty. An answer for a turn that is not active, an unknown/expired question, a choice the question does not offer, or a second answer to the same question returns `400 {"error":{"code":"bad_request",...}}` and leaves a pending question answerable. `404` is returned for an unknown turn id on cancel. A question that is never auto-answerable rejects `approve_all`/`quit` only as the core allows (the buttons sent are exactly `Question.Choices`).

## SSE

`GET /events?session=<id>` (or `?turn=<id>`) → `text/event-stream`. Each frame:
```
id: <monotonic-id>
event: <event-type>
data: <event JSON as internal/event.Marshal>
```
`event-type` is the versioned `internal/event` type name (`turn_started`, `text_delta`, `tool_started`, …). A question is published as:
```
event: question
data: {"version":1,"type":"question","data":{"question_id":"…","kind":"plan_approval","title":"…","detail":"…","choices":[{"label":"…","decision":"approve"}]}}
```
The remote-model and private MCP-server confirmations reach the page the same way, as `remote_confirm` and `mcp_private` questions; their answers are remembered by the process runtime.
`turn_started` names the session the turn belongs to:
```
event: turn_started
data: {"version":1,"type":"turn_started","data":{"session":"…"}}
```
The stream keeps a per-turn ring buffer; `Last-Event-ID` resumes after that id (a missing/evicted id starts from the live tail with a `context_reset` notice). The stream ends after `turn_ended` plus a final `stream_closed` frame. Comments (`: keepalive`) are sent every 20 s. `GET /events?session=<id>` serves only the active turn of that session and answers `204 No Content` otherwise, so a finished turn is never replayed on a session stream; `GET /events` and `?turn=<id>` keep the replay behaviour (the last finished turn is replayed).

## Errors
`{"error":{"code":"unauthorized|forbidden|busy|not_found|bad_request|internal","message":"…"}}` with the matching 4xx/5xx status. Error messages never contain a URL, key, token or file contents.

## Assets
`GET /` and `/assets/*` serve the embedded `internal/web/dist` build. Unknown paths return `404`. `index.html` is served for `/`, never for API paths. `GET /favicon.ico` answers `204 No Content` (the build ships no icon) through the same cookie, Host/Origin and CSP checks as every other route.

## Additions for the live UI

`GET /api/status` → `200`
```json
{"models": [{"name": "main", "model": "…", "remote": false, "status": "checking", "checked_at": "RFC3339"}]}
```
`status` is `checking`, `online`, `degraded` or `offline`, from the same probe the terminal welcome uses; the answer is cached and refreshed at most every 30 s. `checked_at` is the RFC3339 time that row was last updated. The response never waits for a probe: a stale model keeps its last known status (or `checking` before the first answer) and is re-probed in the background. The endpoint never returns an endpoint URL, a key or a probe error.

`GET /api/sessions/{id}/trajectory` → `200`
```json
{"events": [{"id": "…", "kind": "USER|ASSISTANT|TOOL|CONTEXT", "lane": "input|model|tools", "summary": "…", "detail": "…", "start": "RFC3339", "duration_ms": 0, "tokens": 0, "result": "…"}]}
```
Fields that were not stored are `null`. It reads only the SessionService; no new storage.

Optional commands API: `GET /api/commands` → `200 {"commands":[{"name":"…","description":"…","class":"data"}]}` for the Data-class commands; `POST /api/commands/run` body `{"name":"…","args":["…"]}` runs a Data command through the registry and returns `{"result": <result.Result JSON>}`. Interactive and TerminalOnly commands are refused with `403 {"error":{"code":"forbidden","message":"…"}}`. When absent both answer 501.

`GET /events?session=<id>` returns `204 No Content` unless the ACTIVE turn belongs to that session, so a finished session never produces a spurious "not available" error or a replayed stream. Any other event-stream request keeps the SSE contract.
