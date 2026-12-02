# Web API contract (v1)

`konsolai web [--port N] [--no-open]` serves a local UI over the same core. It binds `127.0.0.1` only. The server prints one URL containing a random token and opens the browser when possible. All responses are JSON unless noted; all API/SSE requests require the cookie set by the first exchange. The contract is versioned `v1`.

## Security model

- First exchange: `GET /?token=<256-bit-token>` (it passes the same Host and present-Origin checks) sets `konsolai_web=<new-token>; HttpOnly; SameSite=Strict; Path=/` and redirects (302) to `/`. The token is compared in constant time. Every later API, SSE and asset request with a cookie value the server issued at an exchange is accepted; a request without one gets `401 {"error":{"code":"unauthorized","message":...}}`.
- `Host` must be `127.0.0.1:<port>` or `localhost:<port>` (when the server has a fixed port, the Host port must be that port); a foreign Host gets `403 {"error":{"code":"forbidden","message":"host is not allowed"}}`.
- `Origin`, when present, must be `http://127.0.0.1:<port>` or `http://localhost:<port>` on every method, including a non-GET request that carries a valid cookie; a foreign `Origin` gets `403 {"error":{"code":"forbidden","message":"origin is not allowed"}}` before any handler runs.
- Every non-GET/HEAD request must carry that loopback `Origin` header: a state-changing request with a valid cookie but no `Origin` gets `403 {"error":{"code":"forbidden","message":"origin header is required"}}` and no handler runs (this is the CSRF guard). The cookie is checked first, so a request with neither cookie nor `Origin` still gets `401`.
- `GET`/`HEAD` (SSE included) need only the cookie; the token exchange is the only cookie-less route.
- No CORS headers are ever sent. Every response sets:
  - `Content-Security-Policy: default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'`
  - `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`
  - `Cache-Control: no-store` on API and SSE.
  These headers are set on every response, including errors and the favicon route.
- Request bodies are capped at 1 MiB on every mutating route; asset paths are cleaned and must stay under the embedded `dist/`.
- Server-side markdown uses goldmark with raw HTML disabled and unsafe links disabled; output is sanitized HTML with chroma classes. The browser never parses model-controlled HTML otherwise.
- Secrets never cross the API: no environment values, no secrets file, no raw config, no MCP command lines, no SQL and no file contents in an error message.
- A web process can see and control only its own active turn: another process's turn id answers `404`, its cancel does nothing here, and the event streams stay isolated.
- Destructive history routes are `DELETE`/`POST` only and there is no model tool for them. The commands route runs only the read-only Data-class commands: never a shell command, a tool or a model request.

## Bootstrap

`GET /api/bootstrap` → `200`
```json
{
  "version": "v1", "app": "0.7.0", "cwd": "/abs/path", "history": "saved",
  "models": [{"name": "main", "model": "…", "remote": false, "status": "up|checking|offline"}],
  "approval": "ask|all_safe",
  "capabilities": {"web": true, "trajectory": true, "commands": true, "files": true},
  "active_turn": null
}
```
`history` is `"saved"` with Postgres and `"not-saved"` with the in-memory backend.
`active_turn` is the running turn of this process, or `null` when idle. Its shape is exactly the `GET /api/turns/active` body below, so a page that reloads can rebuild live state (attach to the turn stream, show the pending question, show Stop) before the first SSE frame arrives.

## Sessions

`GET /api/sessions?project=<id|all>&q=<text>` → `200`
```json
{"projects": [{"id": "…", "name": "…", "sessions": [{"id": "…", "title": "…", "status": "finished|failed|active", "age_ms": 120000, "updated_at": "RFC3339"}]}]}
```
The web server attaches a new session row to its project when it is created, using the same project upsert the terminal path uses, so the running session never appears in a catch-all group. Projects group by project id and take the working directory basename as their name; when two projects share that basename each name gets its parent directory as a suffix (`shop · /tmp`, `shop · ~/demo`) and the home directory is shown as `~`, never literally. A session whose project cannot be determined goes into one group named `Other`; there is no catch-all `all` group.
`GET /api/sessions/{id}?limit=<n>&before=<cursor>` → `200`
A stored user message always holds exactly the text the user sent: model-only context the core adds (the terminal's clarification carry-over, internal reminders) is never stored as the user's words. Internal reminders are stored with `"role": "system"` (the `messages_role_check` accepts `system` since migration `0012_messages_system_role.sql`); the page renders them as a small muted note, not a user bubble, and leaves them out of its message counts and titles. A `finish` call's reply is the turn summary, rendered as a summary line rather than a tool row.
```json
{"id": "…", "title": "…", "status": "…", "created_at": "…", "updated_at": "…",
 "messages": [{"seq": 1, "role": "user|assistant|tool", "content": "…", "html": "<p>…</p>", "tool_calls": [], "tool_call_id": "", "cwd": "…", "content_truncated": false, "content_bytes": 42}],
 "actions": [{"seq": 2, "tool": "…", "kind": "…", "decision": "…", "is_error": false, "duration_ms": 0, "output": "…", "output_truncated": false, "output_bytes": 42}],
 "file_changes": [{"path": "…", "existed": true, "before_hash": "…", "after_hash": "…", "diff": "…", "diff_truncated": false, "diff_bytes": 42}],
 "has_more": false, "next_cursor": null,
 "active_turn": null}
```
`active_turn` is the running turn object (same shape as `GET /api/turns/active`) when this session owns it, and `null` otherwise.
`limit` is the page size for messages: the default is 200 and a value above 500 is clamped to 500; a value that is not an integer or is below 1 returns `400 {"error":{"code":"bad_request","message":"invalid limit"}}`. The first request returns the newest page; within one page the messages are oldest→newest, so the newest page still reads in order. `has_more` says an older page exists; `next_cursor` is the opaque cursor for it (send it back as `before`) and is `null` on the last page. A `before` value the server did not issue returns `400 {"error":{"code":"bad_request","message":"invalid cursor"}}`. Actions and file changes are bounded but not paged by this cursor: the response carries the newest 200 actions and the newest 100 file changes.
A stored tool-role message content is capped at 8192 bytes: `content_truncated` is then `true`, `content_bytes` always carries the full stored size, and the content ends with `[content truncated: showing the first N of M bytes]`; `html` is rendered from the capped content. An action output is capped at the same 8192 bytes with `output_truncated`, `output_bytes` and the marker `[output truncated: showing the first N of M bytes]`. A file-change diff is capped at 65536 bytes with `diff_truncated`, `diff_bytes` and `[diff truncated: showing the first N of M bytes]`. `N` may be a few bytes below the cap so the cut stays on a UTF-8 boundary. The caps apply to the response only: stored rows are never modified. A store failure while loading the pages returns `500 {"error":{"code":"internal","message":"could not load session messages"}}`.
`PATCH /api/sessions/{id}` body `{"title": "…"}` → `200 {"id": "…", "title": "…"}`. The title is stripped of unicode control runes and trimmed, and must then be 1–120 runes. `400` cases: `invalid title request` (malformed body or missing `title`), `title is required (1-120 characters)` (empty after trimming) and `title is too long (max 120 characters)`; all with code `bad_request`. An unknown or other-profile session returns `404 {"error":{"code":"not_found","message":"session not found"}}`; a store failure returns `500 {"error":{"code":"internal","message":"could not rename session"}}`. Only `sessions.title` changes.
`DELETE /api/sessions/{id}` → `204`. An unknown or malformed id, or another profile's session, returns `404 {"error":{"code":"not_found","message":"session not found"}}`. While the target session owns the active turn it returns `409 {"error":{"code":"busy","message":"a turn is running in this session; stop it before deleting"}}` and deletes nothing. The delete removes only that session and its messages, actions, file changes and turn stats (the database cascade); stored facts are never deleted (a project fact that pointed at the session keeps existing with no source), and other sessions and projects are untouched. A store failure returns `500 {"error":{"code":"internal","message":"could not delete session"}}`.
Both routes answer `501 {"error":{"code":"internal","message":"history is not wired in this adapter yet"}}` when the server has no session service.
`GET /api/sessions/clear` → `200` metadata, and never deletes (`501` with `history is not wired in this adapter yet` when unwired):
```json
{"scopes": [{"scope": "project", "confirm": "clear project history"}, {"scope": "all", "confirm": "clear all history"}],
 "include_facts_default": false, "facts": "kept unless include_facts is true"}
```
`POST /api/sessions/clear` body `{"scope": "project|all", "include_facts": false, "confirm": "<phrase>"}` → `200`
```json
{"scope": "project", "include_facts": false,
 "deleted": {"sessions": 1, "messages": 2, "actions": 3, "file_changes": 1, "turn_stats": 4, "user_facts": 0, "project_facts": 0}}
```
The `confirm` phrase is case-sensitive and trimmed: `clear project history` for `project` and `clear all history` for `all`, otherwise `400` with `invalid clear request`, `scope must be "project" or "all"` or `confirmation phrase does not match; type "clear project history"` (the shape for the requested scope). While a turn is active in this process it returns `409 {"error":{"code":"busy","message":"a turn is active in this process; stop it before clearing history"}}`; a store failure returns `500 {"error":{"code":"internal","message":"could not clear history"}}` and an unwired adapter `501 {"error":{"code":"internal","message":"history is not wired in this adapter yet"}}`. `project` follows the existing session-list project rule: the git root's project when inside a repository, else the sessions whose `cwd` equals the server's CWD. `all` covers every session of the configured profile only, so other profiles are untouched. Stored facts are kept by default; `include_facts` with `project` deletes that project's project facts, and with `all` deletes the profile's user facts plus the project facts of projects that owned at least one cleared session.

### Session ownership and startup cleanup

Migration `0011_session_owner.sql` adds `owner_host text`, `owner_pid integer` and `owner_start text` to `sessions` (each `NOT NULL DEFAULT ''` or `0`) and the `sessions_owner_activity (status, last_activity_at)` index; it is additive and safe on a populated database. A running turn records the owner and refreshes `last_activity_at` every 30 s, so another process's startup cleanup never mistakes it for abandoned.
The owner identity is the host, the pid and a process start marker; on Linux the marker is the `/proc` start time plus the boot id, and it is the empty string when it cannot be read. On startup the REPL, a one-shot run and `konsolai web` (before it serves) call the shared `session.CleanupDeadSessions(ctx, svc, owner, logw)`: it closes only `active` sessions, sets them to `aborted` and updates `ended_at` and `last_activity_at`, and it examines at most 500 candidates per startup. A row owned by another host is never closed. A row owned by this host is dead when its pid is not live, or when the pid is live but its start marker differs from the recorded one (the pid was reused); when both start markers are unknown only the pid is probed. A row with no recorded owner (`owner_host=''`) is closed when `last_activity_at` is older than `session.UnknownOwnerStaleAfter` = 24 h. The local short rule shortens that to one hour for rows created on this host before migration 0011: when no other Konsolai process is alive on this host (`store.OtherKonsolaiProcessAlive`, conservative `true` on platforms without `/proc`), an unknown-owner session of this profile whose `cwd` is this project root or below is closed after `session.UnknownOwnerLocalStaleAfter` = 1 h. Rows of other profiles or other project roots keep the 24 h rule, and a session with a recorded live owner is never closed.
Cleanup is best-effort and bounded by a 5 s timeout: a store error prints `konsolai: session cleanup skipped: store error` and the run continues. When rows were closed the log line is `konsolai: closed N session(s) left active by a dead process`. Two web servers can therefore share one database: each keeps its own active turn, a cancel of the other process's turn answers `404`, and the streams stay isolated.

`GET /api/sessions/{id}/trajectory` → `200`
```json
{"events": [{"id": "…", "kind": "USER|ASSISTANT|TOOL|CONTEXT", "lane": "input|model|tools", "summary": "…", "detail": "…", "start": "RFC3339", "duration_ms": 0, "tokens": 0, "result": "…"}]}
```
Fields that were not stored are `null`.

## Commands

`GET /api/commands` → `200`
```json
{"commands": [{"name": "history", "summary": "List recent sessions", "args_usage": "history [n] [--here]", "class": "data", "runnable": true}]}
```
The list holds every command in registry order — `class` follows the registry rule: `terminal_only` is a REPL-only command, `data` is a command with a `RunResult` and no `UseResult` (the 18 documented Data commands, including `/history`), and `interactive` is everything else (a command with both a `RunResult` and a `UseResult`, such as `/set`, is interactive). `runnable` is true only for `data`; the page shows the other classes as marked and disabled. A server with no command registry answers `501 {"error":{"code":"internal","message":"commands are not wired in this adapter yet"}}`.
`POST /api/commands/run` body `{"name": "history", "args": ["5"]}` → `200 {"command": "history", "result": {"version": 1, "items": []}, "exit_code": 0}` where `result` is the version-1 `internal/result` payload. Errors: `501` as above when the registry or the command runner is not wired; a malformed body or missing name is `400 {"error":{"code":"bad_request","message":"invalid command request"}}`; a running turn is `409 {"error":{"code":"busy","message":"a turn is active in this process; stop it before running a command"}}`; an unknown name is `400 {"error":{"code":"bad_request","message":"unknown command"}}`; a non-Data command is `403 {"error":{"code":"forbidden","message":"command is not runnable from the web page"}}`; a command that fails or cannot be marshalled is `500 {"error":{"code":"internal","message":"command failed"}}` without leaking the underlying error. Any other method on either commands route answers `405 {"error":{"code":"bad_request","message":"method not allowed"}}`. Only a Data-class RunResult is returned. A command runs with its output discarded and a non-interactive interactor, so a question it asks is refused and has no side effect: `/history` stays class `data`, but its `delete`/`clear` forms are terminal-intent and are therefore refused rather than performed from the page. The route never runs a shell command, a tool or a model request.

## Turns

`POST /api/turns` body `{"text": "…", "intent": "answer|lookup|act|build", "model": "optional", "approval": "ask|all_safe", "session_id": "optional"}`
→ `201 {"turn_id": "…", "session_id": "…"}`. An absent `session_id` creates a new session; the process never resumes an older session by cwd or idle time. A given `session_id` continues that stored session. An unknown `session_id` returns `404 {"error":{"code":"not_found","message":"session not found"}}` and starts no turn. A second active turn returns `409 {"error":{"code":"busy","message":"one turn is active in this process"}}`. Viewing sessions stays concurrent.
The session row exists before the turn starts: the server creates it with a schema-valid placeholder mode and the configured main model, then the turn writes the routed intent, the serving model and the project onto that row.
The optional `model` is a configured model name from `GET /api/bootstrap`; without it the turn uses the configured main role. The chosen model serves the whole turn on its own endpoint and key, its remote gate applies (a remote choice asks the `remote_confirm` question once per process), `turn_started` names it in `data.model`, and the `stats_ready` serving model is that model. An unknown name returns `400 {"error":{"code":"bad_request","message":"unknown model"}}`.
The optional `approval` overrides the page approval mode for this turn: `ask` always asks the ordinary questions, `all_safe` auto-answers them. Any other value returns `400 {"error":{"code":"bad_request","message":"unknown approval mode"}}`. A per-turn approval never widens the never-auto questions: a code-running write and a run of a file written earlier in the turn are always asked, and the sensitive-write question does not offer approve-all.
`GET /api/turns/active` → `204 No Content` when no turn runs; otherwise `200`
```json
{
  "turn_id": "…", "session_id": "…", "status": "running",
  "started_at": "RFC3339", "intent": "build", "model": "…",
  "pending_question": null,
  "last_event_id": 17
}
```
`intent` is the intent the request carried (empty when the page sent none; the core routes it during the turn). `model` is the per-turn model name when chosen, else the configured main model id. `pending_question` is the same object the `question` SSE frame carries (see SSE) while the turn waits for the page, else `null`. `last_event_id` is the id of the newest frame in the turn's ring, usable as `Last-Event-ID` when reattaching. The same object is served as `active_turn` in the bootstrap and in the owning session's detail; both are `null` when idle.

`POST /api/turns/{id}/cancel` → `204` (the same cancellation as Ctrl+C). The turn always ends with exactly one `turn_ended` frame (`status: "aborted"`, `exit_code: 130`) followed by `stream_closed`, whatever it was doing at the time (model call, tool, pending question); the pending question is released and a later answer to it returns `400`. `404` is returned for an unknown turn id.

`POST /api/turns/active/cancel` → `204` in every case: it cancels the running turn without naming its id, and answers `204` when the process is already idle. This is the route a page's Stop button uses for the turn it discovered through `GET /api/turns/active`; it is idempotent so a second press is harmless.
The pending question is `data` of the SSE `question` frame: `{"question_id","kind","title","detail","choices","default"}`. Question kinds: `plan_approval` is ONLY the approval of a `propose_plan` call; a per-action confirmation after the plan (an ordinary write or command the core asks about) is `confirm_action` ("Confirm action"); `outside_plan`, `sensitive_write` ("runs code later") and `run_written_file` keep their kinds and never-auto rules. The page tags from the kind, never from the text. `GET /api/turns/active` returns the same pending question in `pending_question`, which also lets a page that missed a frame self-heal: while a turn is active and no question is shown, after 5 s without any frame it asks this route and renders the pending question once by its id.
An answer success clears only the question it answered: the core may emit the next question frame before the answer POST returns 204 (the server flushes the frame first), and that newer card must stay. Errors, `turn_ended` and replay handle questions by id the same way.
`POST /api/turns/{id}/answer` body `{"question_id": "…", "decision": "…"}` → `204` (empty body). This is the ONE documented answer shape for every question kind: `question_id` is the pending question's id from the question frame or the active-turn snapshot, and `decision` is the stable decision id of one of the question's `choices` (`approve`, `reject`, `approve_all`, `quit`, `yes`, `no`). The choice's `label` is presentation only; the answer never carries a label, a choice index or any other field (an unknown field is rejected). The server validates the exact same way for every kind: the turn must be active, the question must still be pending, and the decision must be one the question offered — otherwise `400 {"error":{"code":"bad_request","message":"invalid answer"|"question is not pending"|"choice is not offered"|"already answered"}}`, and a question that is still pending stays answerable. Never-auto questions are never auto-answered: their buttons are exactly the choices the core sent (`sensitive_write` offers no `approve_all`); `approve_all`/`quit` are accepted only where offered. A question frame's data is `{"question_id","kind","title","detail","choices":[{"label","decision"}],"default"}` with human labels (`Yes`, `No`, `Yes for all`, `Quit`, or `Yes`/`No` for yes/no questions); the page renders the server's labels and never invents a choice.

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
The stream keeps a per-turn ring buffer; `Last-Event-ID` resumes after that id (a missing/evicted id starts from the live tail with a `context_reset` notice). Frame ids are monotonic and never repeat, even after the ring evicts its oldest frames. The stream ends after exactly one `turn_ended` plus a final `stream_closed` frame. Comments (`: keepalive`) are sent every 20 s and are flushed immediately; a silent model call never causes the connection to close. Frames are never dropped for a slow consumer: the server replays its ring to the subscriber, so a page that stalls receives every frame when it reads again.
`GET /events?session=<id>` serves only the active turn of that session and answers `204 No Content` otherwise, so a finished turn is never replayed on a session stream.
`GET /events?turn=<id>` names exactly one turn: the running one, or the last finished one (which is replayed from its first frame so a reattaching page rebuilds the live state, including a pending question exactly once). An unknown turn id answers `204 No Content`; it never silently streams a different turn. Plain `GET /events` keeps the historical behaviour (active turn, else the last finished turn).

`turn_ended` carries the outcome and, for a failed or aborted turn, a short sanitized reason:
```
event: turn_ended
data: {"version":1,"type":"turn_ended","data":{"status":"finished|aborted|failed","exit_code":0,"reason":"the model server stopped responding"}}
```
`reason` is omitted for a finished turn (and for `refused`/exit 6, whose status already says it). It never contains a URL, a connection string, SQL, a credential or a file path; unknown failures are flattened to one short line. Examples: `canceled by user`, `aborted`, `the model server is unreachable`, `the model server stopped responding`, `the model call timed out`, `the model returned no answer`, `the model proposed no plan`, `the step limit was reached`, `the remote model was declined`, `the session store failed`, `internal error`.
The final `stream_closed` frame stays a plain object: `data: {"exit_code":0,"status":"finished"}`. The server publishes exactly one `turn_ended` and one `stream_closed` for every turn it accepts, then frees the active slot: `GET /api/turns/active` is `204` as soon as `stream_closed` is visible, and the next `POST /api/turns` is accepted instead of a stale `409`. A dropped client connection does not cancel a turn: it keeps running and stays discoverable through `GET /api/turns/active` until it ends or is cancelled.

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

`GET /events?session=<id>` returns `204 No Content` unless the ACTIVE turn belongs to that session, so a finished session never produces a spurious "not available" error or a replayed stream. Any other event-stream request keeps the SSE contract.
