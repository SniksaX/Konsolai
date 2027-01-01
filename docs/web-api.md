# Web API contract (v1)

`konsolai web [--port N] [--no-open]` serves a local UI over the same core. It binds `127.0.0.1` only. The server prints one URL containing a random token and opens the browser when possible. All responses are JSON unless noted; all API/SSE requests require the key that the link gives (below). The contract is versioned `v1`.

## Security model

- The printed link is `http://127.0.0.1:<port>/#token=<256-bit-token>`. A browser never sends what stands behind `#`. The page takes it out of the address at once and swaps it: `POST /api/key` with `{"token":"..."}` → `200 {"key":"..."}`. The token is compared in constant time and works once; `401` for a used or wrong one. After each use the terminal shows the next link. The key is another random value, counts until the server ends, and is never part of an address.
- Every request needs that key in the header `X-Konsolai-Key`, or gets `401 {"error":{"code":"unauthorized","message":...}}`, also `/events`, files, pictures and unknown paths. Only the page itself needs none, for `GET` and `HEAD`: `/`, `/assets/*`, `/favicon.ico` and `/favicon.svg`. They hold no data.
- No cookie is set and none counts. A browser sends a cookie to every program on the same host name, whatever its port, so any local server that you open would get it.
- `Host` must be `127.0.0.1:<port>` or `localhost:<port>` (when the server has a fixed port, the Host port must be that port); a foreign Host gets `403 {"error":{"code":"forbidden","message":"host is not allowed"}}`.
- `Origin`, when present, must be `http://127.0.0.1:<port>` or `http://localhost:<port>` on every method, including a request that carries a valid key; a foreign `Origin` gets `403 {"error":{"code":"forbidden","message":"origin is not allowed"}}` before any handler runs.
- Every non-GET/HEAD request must carry that loopback `Origin` header: a state-changing request with a valid key but no `Origin` gets `403 {"error":{"code":"forbidden","message":"origin header is required"}}` and no handler runs (a second guard). The key is checked first, so a request with neither key nor `Origin` still gets `401`. `POST /api/key` needs the `Origin` too.
- `GET`/`HEAD` (SSE included) need only the key.
- No CORS headers are ever sent. Every response sets:
  - `Content-Security-Policy: default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; font-src 'self'; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'`, and `frame-src` with the four addresses for shown apps, at the host name of the page
  - `Origin-Agent-Cluster: ?1`
  - `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`
  - `Cross-Origin-Resource-Policy: same-origin`, `Cross-Origin-Opener-Policy: same-origin`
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
  "version": "v1", "app": "0.7.0", "cwd": "/abs/path", "home": "/abs", "history": "saved",
  "models": [{"name": "main", "entry": "…", "model": "…", "remote": false, "status": "up|checking|offline", "vision": false}],
  "approval": "ask|all_safe",
  "capabilities": {"web": true, "trajectory": true, "commands": true, "files": true},
  "active_turns": []
}
```
`home` is the home folder of the user; the page writes a path below it as `~/shop`. It is absent when it is not known. `history` is `"saved"` with Postgres and `"not-saved"` with the in-memory backend. `sandbox` is present only when the model's shell commands run without the sandbox; it is the text of the page's badge, `"no sandbox"` or `"container, no inner sandbox"`. `sandbox_why` and `sandbox_fix` come with it when they are known: the reason, and what the user can do. `sandbox_on` is present, and `true`, only when they run in the sandbox. While both are absent the check is still running. With `"not-saved"` every session route answers with the same fields, from memory: nothing survives a restart, and the oldest data goes first at the limits listed in [web.md](web.md#sessions-and-history).
`models` lists the main and the fast role, and after them, by name, every other configured model. `name` is a label (`main`, `fast` or the name in the config), and `entry` is the name in the config. A config model that is itself named `main` or `fast` has the label `entry:main` or `entry:fast`. `vision` says that a model can read pictures. `GET /api/status` has the same list, as the config is now: a change of the models or the roles counts for the next turn, without a restart.
Since v0.7.0 the bootstrap carries `active_turns`, the list of every running turn in the process (empty when idle); the historical single-turn `active_turn` field is gone. Its entries have exactly the `GET /api/turns/active` item shape below, so a page that reloads can rebuild live state (attach to each turn stream, show the pending question, show Stop) before the first SSE frame arrives.

## First-run setup

`GET /api/bootstrap` carries `"setup_needed": true` while no config file exists and neither `KONSOLAI_ENDPOINT` nor `KONSOLAI_MODEL` is set. Otherwise the field is absent and every request below answers `409 {"error":{"code":"conflict","message":"Konsolai is already configured"}}`. The routes sit behind the same key, Host, Origin and CSRF checks as every other route.

`GET /api/setup/servers` asks the known local servers in parallel (1.5 s each) and writes nothing:
```
{"servers": [{"id": "ollama|llamacpp|vllm", "name": "Ollama", "port": 11434, "endpoint": "http://127.0.0.1:11434/v1",
  "start_command": "ollama serve", "found": true, "models": ["qwen3:8b"]}]}
```
All three servers are always listed, in this order. `found` is true for an OpenAI-style models list, even an empty one. A timeout, another status than 200, a redirect or any other body is `false`. The request takes no address: only these `127.0.0.1` ports are asked, without a proxy and without following redirects.

`POST /api/setup/test` body `{"server": "ollama", "model": "qwen3:8b"}` sends one short chat message to that server and stops at the first output (90 s limit) → `200 {"ok": true, "latency_ms": 840, "message": ""}`. A model that does not answer is `"ok": false` with a readable `message`. `400` for an unknown server id or a missing model id.

`POST /api/config/models` with `"setup": true` saves the choice, detected or typed by hand: `{"setup": true, "name": "ollama", "model": "qwen3:8b", "endpoint": "http://127.0.0.1:11434/v1"}` → `200` with the model row. It creates the config file with this model in the main role and makes it live in the running process. `roles` is ignored. `409` when a config file exists, including one created since the page loaded; the file is never overwritten. Without `setup` the route is unchanged.

## Sessions

`GET /api/sessions?q=<text>` → `200` (the sessions of every project, grouped by project; `q` filters on the title and first message)
```json
{"projects": [{"id": "…", "name": "…", "sessions": [{"id": "…", "title": "…", "status": "finished|failed|active", "age_ms": 120000, "updated_at": "RFC3339"}]}]}
```
The web server attaches a new session row to its project when it is created, using the same project upsert the terminal path uses, so the running session never appears in a catch-all group. Projects group by project id and take the working directory basename as their name; when two projects share that basename each name gets its parent directory as a suffix (`shop · /tmp`, `shop · ~/demo`) and the home directory is shown as `~`, never literally. A session whose project cannot be determined goes into one group named `Other`; there is no catch-all `all` group.
`GET /api/sessions/{id}?limit=<n>&before=<cursor>` → `200`
A stored user message always holds exactly the text the user sent: model-only context the core adds (the terminal's clarification carry-over, internal reminders) is never stored as the user's words. Internal reminders are stored with `"role": "system"` (the `messages_role_check` accepts `system` since migration `0012_messages_system_role.sql`); the page renders them as a small muted note, not a user bubble, and leaves them out of its message counts and titles. A `finish` call's reply is the turn summary, rendered as a summary line rather than a tool row.
```json
{"id": "…", "title": "…", "status": "…", "created_at": "…", "updated_at": "…",
 "messages": [{"seq": 1, "role": "user|assistant|tool", "content": "…", "html": "<p>…</p>", "tool_calls": [], "tool_call_id": "", "cwd": "…", "content_truncated": false, "content_bytes": 42, "created_at": "RFC3339"}],
 "actions": [{"seq": 2, "tool": "…", "kind": "…", "decision": "…", "is_error": false, "duration_ms": 0, "exit_code": 0, "output": "…", "output_truncated": false, "output_bytes": 42, "call_id": "…", "target": "src/db.ts", "path": "src/db.ts", "started_at": "RFC3339", "added": 5, "removed": 0}],
 "file_changes": [{"seq": 3, "path": "…", "existed": true, "before_hash": "…", "after_hash": "…", "diff": "…", "diff_truncated": false, "diff_bytes": 42, "added": 5, "removed": 0, "is_new": true, "is_deleted": false}],
 "file_changes_more": true, "folder": "sub/dir", "branch": "main",
 "turns": [{"turn": 1, "user_seq": 1, "started_at": "RFC3339", "duration_ms": 2600, "prompt_tokens": 0, "completion_tokens": 0, "model_calls": 0, "model": "…", "actions": 7, "files_changed": 2}],
 "turn_stats": {"turn": 1, "user_seq": 1, "…": "the last item of turns"},
 "has_more": false, "next_cursor": null,
 "active_turns": []}
```
Since 0.7.1 an action carries `call_id`, `target` (what the row names: the file, folder or display command), `path` (the workspace-relative link path, only for a real file or folder) and `started_at`; the same server function builds `target` and `path` for the live `tool_started` frame, so a live row and its stored row read the same. A plan-gate refusal adds `"waiting": true`; a refused call adds `"blocked": true` with its `reason`. A file change carries its `seq` (which turn it belongs to), its line counts and the new/deleted flags. Its `path` starts at the project root; `folder` is the session's folder below that root, and is absent at the root. `file_changes_more` is `true` when older changes were left out. `turns` holds one statistics block per loaded turn, keyed by the `seq` of that turn's user message (`user_seq`): `duration_ms` is the time the turn worked, without the time its questions waited for an answer (turns stored by an older version still include that), and `model` is the model that served the turn's last provider call. `turn_stats` stays as the last block for older pages.

A shell action has `place` (`sealed`, `network` or `host`, as in `tool_finished`) when it is known where the command ran; actions stored by older versions do not have it. A command that was running when its turn was stopped is an action too, with its `place`, `"is_error": true`, `"exit_code": null` and `"reason": "stopped"`. A user message with pictures has `"attachments":[{"hash","type","name","width","height"}]`; it is absent without pictures. `created_at` of a message is when it was stored; it is absent when that is not known. A `run_shell` action with `"repeated": true` did not run, because the same command had already run with exit 0 in this turn and nothing changed since; its `reason` says at which step. A finished `write_file` or `edit_file` action has `added` and `removed`, the lines of exactly that edit. Both are absent when the exact numbers are not known, for example when the stored content of a new file was masked. `branch` is the branch of the session's folder, or the first 7 characters of the commit when no branch is checked out. It is `null` when the folder is in no git repository, and absent when it cannot be read. The server reads it from `.git/HEAD` and starts no git process.

An act or build turn also has `flow` in its `turns` block, when its record was loaded: `{"flow":"try_first","outcome":"kept","kept":3,"check":"exit 0","steps":7}`. `flow` is `auto`, `try_first` or `plan_first`. A turn that ended at its plan has the outcome `stopped`. `start`, `{"command","port"}`, is there when the turn named an app that can be started now; `port` is 0 when it is not known. `turn_ended` carries the same `start`. `outcome` of an `auto` or try-first turn is `kept`, `dropped`, `stopped` or `no changes`, or empty when the turn ended before it was known; of a plan-first turn `finished` or `not finished`. `kept` (files) and `check` are there for a try-first turn only. `check` says how the check before the last question ended: `exit <code>`, with `, no tests ran` when no test ran, `none`, `not rechecked` or `sandbox lost`; it is absent when it never came to that. `"undone": true` is added when files were kept and none of the turn's changes is left; when `file_changes_more` is true it is never set.

`active_turn` is the running turn object (same shape as a `GET /api/turns/active` item) when this session owns it, and `null` otherwise. The bootstrap carries the full `active_turns` list instead of a single object.
`limit` is the page size for messages: the default is 200 and a value above 500 is clamped to 500; a value that is not an integer or is below 1 returns `400 {"error":{"code":"bad_request","message":"invalid limit"}}`. The first request returns the newest page; within one page the messages are oldest→newest, so the newest page still reads in order. `has_more` says an older page exists; `next_cursor` is the opaque cursor for it (send it back as `before`) and is `null` on the last page. A `before` value the server did not issue returns `400 {"error":{"code":"bad_request","message":"invalid cursor"}}`. Actions and file changes are bounded but not paged by this cursor: the response carries the newest 200 actions and the newest 100 file changes.
A stored tool-role message content is capped at 8192 bytes: `content_truncated` is then `true`, `content_bytes` always carries the full stored size, and the content ends with `[content truncated: showing the first N of M bytes]`; `html` is rendered from the capped content. An action output is capped at the same 8192 bytes with `output_truncated`, `output_bytes` and the marker `[output truncated: showing the first N of M bytes]`. A file-change diff is capped at 65536 bytes with `diff_truncated`, `diff_bytes` and `[diff truncated: showing the first N of M bytes]`. `N` may be a few bytes below the cap so the cut stays on a UTF-8 boundary. The caps apply to the response only: stored rows are never modified. A store failure while loading the pages returns `500 {"error":{"code":"internal","message":"could not load session messages"}}`.
`PATCH /api/sessions/{id}` body `{"title": "…"}` → `200 {"id": "…", "title": "…"}`. The title is stripped of unicode control runes and trimmed, and must then be 1–120 runes. `400` cases: `invalid title request` (malformed body or missing `title`), `title is required (1-120 characters)` (empty after trimming) and `title is too long (max 120 characters)`; all with code `bad_request`. An unknown or other-profile session returns `404 {"error":{"code":"not_found","message":"session not found"}}`; a store failure returns `500 {"error":{"code":"internal","message":"could not rename session"}}`. Only `sessions.title` changes. The body may also have `model` (as in `POST /api/turns`) and `sub_agents` (`auto`, `on` or `off`), alone or with the other fields. They are saved with the session and count from its next turn; an unknown model is a `400`. The answer and `GET /api/sessions/{id}` have `model`, the name in the config, and `sub_agents`; each is absent while nothing is saved.
`DELETE /api/sessions/{id}` → `204`. An unknown or malformed id, or another profile's session, returns `404 {"error":{"code":"not_found","message":"session not found"}}`. While the target session owns the active turn it returns `409 {"error":{"code":"busy","message":"a turn is running in this session; stop it before deleting"}}` and deletes nothing. The same `409 busy` with `"another Konsolai works with this team; stop it before deleting"` protects a conversation whose team works in another process. The delete removes only that session and its messages, actions, file changes and turn stats (the database cascade); stored facts are never deleted (a project fact that pointed at the session keeps existing with no source), and other sessions and projects are untouched. A store failure returns `500 {"error":{"code":"internal","message":"could not delete session"}}`.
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

## Session file preview (v0.7.1)
Read-only, human-only routes used by the page's file links and right-panel preview. They sit behind the same key, Host/Origin and CSP middleware as every other route, and no model tool exposes them.

`GET /api/sessions/{id}/file?path=<relative-path>` → `200`
```json
{"path": "src/todo.ts", "size": 1240, "binary": false, "truncated": false, "language": "typescript", "text": "…file contents…"}
```
- `path` is always relative to the session workspace; `size` is the full file size.
- Text is capped at the first 1 MiB (`truncated: true`, `size` unchanged). A non-image binary answers `binary: true` with empty text. A raster image (png/jpg/jpeg/gif/webp/bmp/ico) answers `binary: true`, `language: "image"`, and `text` is a `data:image/<type>;base64,…` URI for an `<img>` preview; SVG is returned as text (`language: "svg"`), never as an image document. `404` for an unknown session, `400` for a missing/unsafe path.
- Confinement: the path is cleaned and joined to the session's stored workspace, then `EvalSymlinks` must still resolve inside that root; `..`, absolute paths, symlink escapes, `.git` internals and the existing sensitive read denylist (keys, `.env*`, `.netrc`, the secrets directory, `safety.extra_read_deny`) are refused. Refusals are generic and never echo the target or its contents.
- Trace records one line with the session, relative path and size only; file contents are never logged.

`POST /api/sessions/{id}/files/resolve` body `{"paths": ["src/todo.ts:42", "./src/todo.ts#L42", "src/todo.ts:42-60", …]}` → `200`
```json
{"resolved": [{"input": "src/todo.ts:42", "path": "src/todo.ts", "line_start": 42, "line_end": 42}]}
```
One batch per answer (bounded to 200 paths and 64 KiB); an unresolved or out-of-workspace input, and since v0.8.0 an entry that is not a string, is omitted instead of failing the batch. `400` for a malformed body or too many paths, `404` for an unknown session. The page sends at most 200 paths per session, the user and answer text before tool output, so a long session never exceeds the bound.

Action rows in the session detail were extended for WEB-31/31b: each action may carry `exit_code` (real process exit status, `null` when not recorded), `command` (the display form of a shell action with the workspace root shown as `.` and the home directory as `~`), and `duration_ms`; `last_reason` on a session (list/detail) is the persisted sanitized reason of its last failed turn, cleared by the next successful turn.

## Projects, folder open and @ files (v0.7.1)
The folder behind the composer's "@" menu and the "@" file links is never a path from the request. It is a project the server knows, named by an opaque project id. All four routes below sit behind the same key, Host/Origin and CSP middleware as every other route (`401` without the key, `403` for a foreign Host or Origin, `403` for the POST without an Origin), and no model tool exposes them.

**Project ids.** An id is `w` followed by 16 hex digits: the first 8 bytes of the SHA-256 of the folder's real path (symlinks resolved). A symlink therefore carries the id of the folder it points at and gets no access of its own. An id grants nothing by itself: it only resolves when it matches a project the server knows, which is one of
- the folder `konsolai web` serves,
- a folder with a session in the configured profile (the rows of `GET /api/workspaces`),
- a folder opened with `POST /api/workspaces/open`.

Opened folders are registered in memory only. They are forgotten when the server restarts, and an opened folder stays valid only while its path is still the real folder that was opened (one swapped for a link elsewhere is refused). The page registers a folder again, with the same call, when it needs an id and has none. The `workspace=` parameter the two file routes took before is removed: it is ignored, so a request that only carries it is refused.

`GET /api/workspaces` rows gain `id`: `{"id":"w9e6c11b17e7838cb","path":"/abs","name":"shop","last_activity":"RFC3339","current":bool,"sessions":[sessionRow]}`. Everything else about the route is unchanged.

`POST /api/workspaces/open` body `{"path":"/abs/folder"}` → `200`
```json
{"id": "wc43091e412a365df", "path": "/abs/folder", "name": "folder"}
```
- The folder passes exactly the check of `GET /api/fs/workspace`: an existing, symlink-resolved, writable directory that is not a system root, not below one, and not a sensitive directory. A refusal is `403` with the same plain reason, a missing, relative or unreadable path is `400 "invalid path"`, a malformed body is `400 "invalid request"`, any other method is `405`.
- Registering twice is harmless and answers the same id. It is a human action: key and matching loopback Origin.

`GET /api/files/mentions?project=<id>&q=<typed prefix>` → `200`
```json
{"entries": [{"path": "src/", "dir": true, "sensitive": false}, {"path": "AGENTS.md", "dir": false, "sensitive": false}], "capped": false}
```
- One folder level of the project under the folder part of `q` (`""` lists the project root, `src/d` lists `src/` entries starting with `d`), folders first, then by name. Paths are relative to the project, and a folder ends with `/`. `.git` and git-ignored entries are hidden; a sensitive file is listed with `sensitive: true`. The same listing feeds the terminal "@" menu.
- At most 200 entries; `capped: true` when there were more, so typing more of the name narrows the list. A folder that does not exist lists nothing.
- `400 "invalid mention"` for a `q` that is absolute, contains `\` or a NUL, has a `..` or `.git` segment, or names a folder whose real path (symlinks resolved) is outside the project.
- `400 "invalid path"` for an unknown project id, an empty id, a path given as the id, or an id that does not resolve. The refusal is the same whatever the reason and never says whether a folder exists. Any other method is `405`.

`GET /api/files/read?project=<id>&path=<relative-path>` → `200`, the same payload as `GET /api/sessions/{id}/file` (`path`, `size`, `binary`, `truncated`, `language`, `text`; text capped at 1 MiB, raster images as a `data:` URI, SVG as text). It opens a file picked with "@" in the right panel, including for a new session that has no id yet.
- `400 "invalid path"` and nothing else for everything refused: an unknown project, an absolute path, `..`, a symlink that resolves outside the project, a `.git` component, a sensitive file (keys, `.env*`, `.netrc`, the secrets directory, `safety.extra_read_deny`), a missing file and a path that is not a regular file. The answer never echoes the target. Any other method is `405`.
- Trace records one line with the relative path and size only; file contents are never logged.

## Projects with shared files and rules

What they are is in [projects.md](projects.md). They need a database: without one every route here answers `501` with the code `no_database`. `id` is a number and has nothing to do with the `w…` ids above. A change needs the key and the Origin, like everywhere.

| Route | Answer |
| --- | --- |
| `GET /api/projects` | `200 {"projects":[project]}` |
| `POST /api/projects` `{"name","folder","rules"}` | `201` project; `name` is needed |
| `GET /api/projects/{id}` | `200 {"project":project,"files":[file],"sessions":[sessionRow],"message_tokens":120}`, the newest 200 sessions |
| `PATCH /api/projects/{id}` with one or more of `name`, `folder`, `rules` | `200` project; an empty `folder` or `rules` removes it |
| `POST /api/projects/{id}/notes` `{"text"}` | `201` project; adds a note at the end |
| `PATCH /api/projects/{id}/notes/{n}` `{"was","text"}` | `200` project; changes the note at position `n`, counted from 0. `was` is its text as you saw it |
| `DELETE /api/projects/{id}/notes/{n}` `{"was"}` | `200` project; removes it |
| `DELETE /api/projects/{id}` | `200 {"deleted":true}`; its files go, its sessions stay |
| `POST /api/projects/{id}/files` | `multipart/form-data` with parts `file`: `201 {"files":[file],"refused":[{"name","message"}]}`. Of a PDF only the text is stored, and its file has `"pdf":true` |
| `GET /api/projects/{id}/files/{file}` | the file, text always as `text/plain`, of a PDF its text |
| `DELETE /api/projects/{id}/files/{file}` | `200 {"deleted":true}` |
| `DELETE /api/projects/{id}/hosts/{host}` | `200` project without this host in `remote_hosts`, also when it was not there; the next message asks again |
| `PUT /api/sessions/{id}/project` `{"project":id}` or `{"project":null}` | `200 {"session_id","project"}`; `null` takes the session out |

```json
{"id": 3, "name": "Shop", "named": true, "folder": "", "rules": "Always use Bun.\n\nA week starts on Monday.", "notes": ["Always use Bun.", "A week starts on Monday."], "remote_hosts": [], "sessions": 2, "files": 1, "bytes": 120, "updated_at": "RFC3339"}
{"id": 7, "name": "notes.md", "kind": "text|picture", "size": 120, "updated_at": "RFC3339"}
```

`notes` are the notes under "What every session should know", and `rules` is the same text, joined with one empty line; this is what sessions get. Writing `rules` replaces all notes with one. A value in it that looks like a secret is saved as `[REDACTED:...]`, and the answer has the text as it was saved.

`remote_hosts` are the providers that may read the files. Only a yes to the question in a session adds one; no route does. `named` is `false` for a folder that nobody gave a name; `name` is then the name of the folder. In the answer for one project a file also has `use`, how the main model gets it: `whole` (with every message), `search` (with the tools), `ask` (a picture, with a message that names it) or `none` (a picture, and the model reads none). `message_tokens` is the estimate for the rules and the whole files. Session rows have `project_id`, `project_home` (the project of the folder, when a coding session stands in another one) and the session detail has `project` (`{"id","name","named"}`) when there is one. Both are missing otherwise.

Errors: `400` for a missing or too long name, an empty note, notes over 8,000 characters together, or a file that cannot be shared; `403` for a folder that a session may not work in; `404` for an unknown project, file or session, also one of another profile; `409` for a name or folder that another project has, and for a note that is not `was` any more (read the project again); `413` for a file or project that is too large. When some files of an upload are stored and others not, the answer is `201` and `refused` names the others.

The question before shared files go to a remote model is a normal question of the turn, of the kind `remote_confirm`. Its data has `"shared":{"project":"Shop","host":"models.example","files":["notes.md"]}`.

An item of `turns` in the session detail has `shared` when the turn had shared files or had to go without them: `{"project":3,"name":"Shop","read":[{"id":7,"name":"notes.md","how":"whole|search|ask"}],"refused":"models.example"}`. `refused` is the host that was not allowed to see them. `gone` is `true` on the project or on a file that does not exist any more.

## Teams

What they are is in [teams.md](teams.md). They need a database: without one every route here answers `501 no_database`, except the list and the MCP servers. `id` of a team is a number.

| Route | Answer |
| --- | --- |
| `GET /api/teams` | the teams of all projects with their conversations, see below |
| `POST /api/teams` `{"project_id","general","to_general","card"}` | `201` team. `project_id` is `0` or missing for "No project" |
| `GET /api/teams/{id}` | `200` team |
| `PATCH /api/teams/{id}` `{"updated_at","card","to_general","project_id"}` | `200` team. `updated_at` is needed, a missing other field stays. `project_id` (`0` for "No project") can change until the team has a conversation, then it answers `409 conflict` |
| `DELETE /api/teams/{id}` | `200 {"deleted":true,"conversations":2}`; its conversations go with it |
| `POST /api/teams/{id}/copy` `{"project_id"}` | `201` team in that project, with the card only. `null` or nothing is "No project" |
| `POST /api/teams/suggest` `{"project_id","text","remote_ok"}` | `200 {"card":card,"why":"","note":""}`. Saves and starts nothing. `why` says why the card is empty, `note` which MCP servers could help. No member gets a model that did not answer the last probe. `card.words` is the text as it was sent |
| `GET /api/sessions/{id}/team` | the runs of a conversation, see below |
| `GET /api/sessions/{id}/team/talk?worker=api&turn=2` | `200 {"talk":row}`: what one member said and did, as a row of `agent_runs` in `GET /api/sessions/{id}`, or `null` |
| `GET /api/sessions/{id}/team/talk?worker=api` | `200 {"talks":[row]}`: the same for all runs of the conversation, the oldest first |
| `GET /api/sessions/{id}/team/pages/{hash}` | `200`, a JPEG of the page of a worker, `no-store`; `404` when it is gone, `409 idle` when nobody works |
| `GET /api/sessions/{id}/team/pages/{hash}/parts` | `200 {"parts":[{"element","name","text","x","y","width","height"}]}`: what the picture shows, in pixels of the page |
| `POST /api/sessions/{id}/team/message` `{"text"}` | `204`; the lead reads it before its next step |
| `POST /api/sessions/{id}/team/message` `{"text","worker","pick"?}` | `200 {"said":"To API, who reads it now: …"}`: the worker reads it before its next step, and `said` stands in the conversation. `pick` is `{"element","text","selector"}`, the element that the words are about. `409 idle` while the question at the end is open or nobody works; then send `To API: …` as a normal message |
| `POST /api/sessions/{id}/team/stop` `{"worker"}` | `204`; the others go on |
| `GET /api/mcp` | `200 {"servers":[{"name","on","strangers"}]}` |
| `PATCH /api/mcp/{name}` `{"strangers":false}` | `200` the same list; the question "Can people you don't know write what this shows you?" |

```json
{"on": true, "defaults": {"money": 5, "workers": 4, "tries": 3}, "max_workers": 8,
 "servers": [{"name": "testdb", "on": true, "strangers": false}], "hosts": {"big": "models.example"},
 "teams": [{"id": 4, "project_id": 3, "general": false, "to_general": true, "name": "App", "card": {}, "updated_at": "RFC3339", "conversations": 1,
   "sessions": [{"id": "…", "title": "…", "updated_at": "RFC3339", "needs": "keep",
     "line": {"state": "works", "working": 2, "workers": 3, "spent": 1.13, "money": 5, "asks": "keep_files"}}]}]}
```

- With `agent.team` off the list is `{"on":false,"teams":[]}`. `why` and `fix` say why no team can start here and what helps.
- `hosts` has the host of each model that is remote, by its name in the settings.
- `state` of a run is `queued` (waits for another team), `works`, `paused` or `over`. `why` in `line` says which limit paused it. A run that no Konsolai does any more is `paused`, with "Konsolai was closed."
- `needs` is what waits for the user: `keep` (the question about the work), `yes` (another question), `decision` (choices of the general lead) or `go_on`. It is missing when nothing waits, also after the user's own stop.
- The list has the newest 500 conversations of all teams, `conversations` counts all of a team.

A card has the fields of [the YAML card](design/teams.md#the-team-card), as JSON: `title`, `goal`, `lead`, `workers`, `limits` and `fixed` ("The lead may not change the team"). A worker has `title`, `role`, `model`, `effort`, `may` (`reads`, `changes` or `web`) and `mcp`. The server makes the short `name` from `title`. A card of a general lead has no workers. It can have `starts` ("May start teams") with `limits.all_teams`, the most dollars for all teams of one plan; both are refused on another card.

A new conversation is `POST /api/turns` with `"team": 4`, and without `workspace`, `project` or `kind`. A message to a stored one needs no `team`. `"text":"continue"` goes on with a run that paused. Stop all is `POST /api/turns/{id}/cancel`.

`GET /api/sessions/{id}/team` answers `{"team":{"id","name","general","project_id"},"hears":true,"runs":[run]}`. `hears` says that a message to the lead is read now; it is `false` as soon as `team/message` would answer `409 idle`, also while the question at the end is open.

```json
{"turn": 2, "user_seq": 9, "live": true, "report": "", "started_at": "RFC3339", "ended_at": null,
 "board": {"team": "App", "goal": "…", "line": {}, "limits": {}, "check": "npm test", "outside": 0, "began": "RFC3339",
   "lead": [{"what": "agreement", "from": "RFC3339", "to": "RFC3339"}],
   "members": [{"name": "api", "title": "API", "role": "…", "model": "…", "effort": "low", "spent": 0.4, "state": "working", "task": "routes", "files": ["api.js"], "added": 41, "removed": 0}],
   "tasks": [{"id": "routes", "title": "…", "worker": "api", "status": "working", "needs": [], "why": "", "tries": 0, "caught": 0, "spans": [{"from": "RFC3339"}]}]}}
```

A member with the state `gone` is not in the team any more; `why` is the reason of the lead, when it gave one. A member that makes pages has `page` after its first look: `{"at","path","why","did","found":[],"notes":[],"views":[{"name","width","hash","picture_width","picture_height"}]}`. `did` are the steps that were done on the page, in words. A view without `hash` has no picture any more. A board can also have `new_card` (the run goes on with a changed card), `look` (whether somebody looked at the page, or why not) and `waits`, the times in which a member waited for an answer of the user, or the whole run stood still; they do not count as work. In `line`, `trouble` says that a model does not answer, `why` says it in one sentence, and `details` is the error of the program.

The board never has the content of a file. One of a general lead has `"general":true` with `reports` (`team`, `session_id`, `turn`, `title`, `ended_at`: those that it read) and `choices` (`title`, `line`, `team`, `team_id`, `message`). A choice with `team_id` 0 and no `team` is a new team, and `message` says what it should do. After the user agreed to a plan it has `plan`: `rows`, `money` (the most for all teams) and `spent`. A row has `team`, `team_id`, `message`, `after` (names of teams), `session_id` (empty before it starts), `state`, `why`, `spent` and `backs` (how often it was sent back). `state` is `waits`, `queued`, `works`, `asks` (the user has to answer in its conversation), `kept`, `done` (no files to keep), `no` (the user kept nothing), `paused` or `never` (it did not start). Stopping the turn of the general lead stops its teams too.

While the run works, the stream of its turn has `event: team_run` with `{"board":…,"report":…}`, at most twice a second. Only the newest one is kept for a page that attaches later.

Between the steps of a member comes `event: agent_now` with `{"agent":"api","phase":"waiting_first_token|thinking|streaming","tokens":N,"text":"…"}`: what its model call does now. `text` is the end of its thoughts, at most 6,000 bytes, masked. An empty `phase` means that no call runs. It comes at most twice a second while the phase stays the same, and the stream keeps only the newest one of each member. The lead is `"agent":"lead"`, and has `model_status`, `reasoning_delta` and `tool_output` too, like a turn without a team.

Conversations of teams are not in `GET /api/sessions`, in `/api/projects/{id}`, or in the active turns of the bootstrap. A search (`q`) has them apart, as `"team_sessions":[{"id","title","team","team_id","project_id","updated_at"}]`. A row of `GET /api/usage` has `team`, the name, when it belongs to one, and the session detail has `team`.

Errors have a code: `409 changed` when `updated_at` is old (read the team again), `409 conflict` for a name that is taken or a second general lead, `409 busy` when a team that works should be deleted, `409 off` with `agent.team` off, `409 no_sandbox`, `409 idle` when nobody works, `409 team` when a message to a team should be answered again or an agent of a team should get a message outside its team, `409 refused` when the privacy settings do not let the words for a card go to a remote model, `409 ask_remote` with `host` when the words for a card would go to a remote model (send the host back in `remote_ok` after a yes), `409 teams` when a project with teams should be deleted, `422 card` with one sentence about what is wrong with a card, `404 not_found`.

## Commands

`GET /api/commands` → `200`
```json
{"commands": [{"name": "history", "summary": "List recent sessions", "args_usage": "history [n] [--here]", "class": "data", "runnable": true}]}
```
The list holds every command in registry order; `class` follows the registry rule: `terminal_only` is a REPL-only command, `data` is a command with a `RunResult` and no `UseResult` (the 19 documented Data commands, including `/history` and, since v0.8.0, `/agents`), and `interactive` is everything else (a command with both a `RunResult` and a `UseResult`, such as `/set`, is interactive). `runnable` is true only for `data`; the page shows the other classes as marked and disabled. A server with no command registry answers `501 {"error":{"code":"internal","message":"commands are not wired in this adapter yet"}}`.
`POST /api/commands/run` body `{"name": "history", "args": ["5"]}` → `200 {"command": "history", "result": {"version": 1, "items": []}, "exit_code": 0}` where `result` is the version-1 `internal/result` payload. Errors: `501` as above when the registry or the command runner is not wired; a malformed body or missing name is `400 {"error":{"code":"bad_request","message":"invalid command request"}}`; a running turn is `409 {"error":{"code":"busy","message":"a turn is active in this process; stop it before running a command"}}`; an unknown name is `400 {"error":{"code":"bad_request","message":"unknown command"}}`; a non-Data command is `403 {"error":{"code":"forbidden","message":"command is not runnable from the web page"}}`; a command that fails or cannot be marshalled is `500 {"error":{"code":"internal","message":"command failed"}}` without leaking the underlying error. Any other method on either commands route answers `405 {"error":{"code":"bad_request","message":"method not allowed"}}`. Only a Data-class RunResult is returned. A command runs with its output discarded and a non-interactive interactor, so a question it asks is refused and has no side effect: `/history` stays class `data`, but its `delete`/`clear` forms are terminal-intent and are therefore refused rather than performed from the page. The route never runs a shell command, a tool or a model request.

## Turns

`POST /api/turns` body `{"text": "…", "intent": "answer|lookup|act|build", "model": "optional", "approval": "ask|all_safe", "effort": "low|medium|max", "sub_agents": "auto|on|off", "session_id": "optional", "kind": "code|chat"}`

`project` is the id of a project with shared files and rules, for a new session only (`400` with a stored one, `404` for an unknown project). A coding session without a `workspace` then starts in the folder of the project.

`kind` is for a new session only, `code` when it is missing. `chat` starts a chat without a folder; with a `workspace` it is a `400`. A stored session keeps its own kind. Session rows and the session detail have `kind`.
→ `201 {"turn_id": "…", "session_id": "…"}`. An absent `session_id` creates a new session; the process never resumes an older session by cwd or idle time. A given `session_id` continues that stored session. An unknown `session_id` returns `404 {"error":{"code":"not_found","message":"session not found"}}` and starts no turn. A second active turn returns `409 {"error":{"code":"busy","message":"one turn is active in this process"}}`. Viewing sessions stays concurrent.
The session row exists before the turn starts: the server creates it with a schema-valid placeholder mode and the configured main model, then the turn writes the routed intent, the serving model and the project onto that row.
The optional `model` names one of the models of `GET /api/bootstrap`. The page sends `entry:<entry>`, so the turn gets the model that was shown, also when the roles changed since. The model is saved with the session: a turn without `model` uses the saved one, and the first turn of a session without `model` uses the main role. So a session keeps its model when the main role changes in the settings; a new session gets the new one. The chosen model serves the whole turn on its own endpoint and key: it writes every answer, `turn_started` names it in `data.model`, and the `stats_ready` serving model is that model. The fast role only helps, for example with reading what kind of request it is, and only while the session is on the main model. When the chosen model fails, the turn ends as `failed` with the reason; no other model takes its place. A saved or named entry that is not in the settings any more returns `409 {"error":{"code":"model_gone","message":"…"}}` and starts no turn. Its remote gate applies: a remote model asks the `remote_confirm` question once per process, and a session that ran on this machine asks once more before something of it goes to a remote model (see [safety.md](safety.md#remote-models)). Any other unknown name returns `400 {"error":{"code":"bad_request","message":"unknown model"}}`. The page's role labels resolve through the configured roles before any name lookup (0.7.1): `"main"` (or no model) is the main role, even when another config entry is literally named `main`, and `"fast"` is the model of the fast role; any other value is a configured model name. While a turn runs, a fast-role step that fails (unreachable, timeout, server error, broken tool call or empty output) is retried once on the main role and the trace records `fallback fast -> main` with the reason.
With pictures the body is `multipart/form-data`: first the part `request` (the same JSON), then 1 to 6 parts `picture`, each with a file name. PNG, JPEG, GIF and WebP, at most 8 MiB each. Errors: `400` for another type or more than 6, `413` for a too large one, and `400 {"error":{"code":"no_vision",…}}` when the model cannot read pictures; nothing is stored then. `@shot.png` in `text` attaches a picture of the session's folder in the same way.
The optional `pick` is an element that the user picked in a shown app, exactly as `POST /api/apps/{id}/pick` returned it: `{"element","name","text","selector","components","file","line","code","around"}`. The server reads the line again. When it is not the one in `code` any more, or the file is gone, the answer is `409 {"error":{"code":"pick_changed","message":"…"}}` and nothing starts. A team takes one too. A chat takes no pick (`400`). It is stored at the end of the text of the message, as one JSON object in a `<picked_element>` block, and the model gets it there as data. A stored message has it as `picked`; `content` is only what the user wrote. No other part of the turn uses it, and the choice of the model and of the kind of request gets only its file and line.
The optional `effort` (v0.9.0) is the turn's effort preset; without it the turn uses the runner's session preset, else `medium`. The presets are described in [commands.md](commands.md#effort). Any other value returns `400 {"error":{"code":"bad_request","message":"unknown effort"}}` and starts no turn.
The optional `sub_agents` says whether this turn may use sub-agents: `auto` (only in a big project), `on` or `off`. Without it `agents.mode` decides. Any other value returns `400` and starts no turn.
The optional `approval` overrides the page approval mode for this turn: `ask` always asks the ordinary questions, `all_safe` auto-answers them. Any other value returns `400 {"error":{"code":"bad_request","message":"unknown approval mode"}}`. A per-turn approval never widens the never-auto questions: a code-running write and a run of a file written earlier in the turn are always asked, and the sensitive-write question does not offer approve-all.
`GET /api/turns/active` → `204 No Content` when no turn runs; otherwise `200`
```json
{
  "turn_id": "…", "session_id": "…", "status": "running",
  "started_at": "RFC3339", "user_seq": 12, "intent": "build", "model": "…",
  "pending_question": null,
  "last_event_id": 17
}
```
`user_seq` is the `seq` of the stored user message the turn answers; the stored rows from there on belong to the running turn. A regenerated turn names the message it uses again. It is absent when nothing is stored. `try_first` is the value of the turn's last `turn_flow` frame (see SSE), and is absent until there was one. `intent` is the intent the request carried (empty when the page sent none; the core routes it during the turn). `model` is the per-turn model name when chosen, else the configured main model id. `pending_question` is the same object the `question` SSE frame carries (see SSE) while the turn waits for the page, else `null`. `waited_ms` is how long the questions of this turn have waited so far, the open one too; it is absent when it is 0. `last_event_id` is the id of the newest frame in the turn's ring, usable as `Last-Event-ID` when reattaching. The same object is served as the list item in `GET /api/turns/active`, in the bootstrap's `active_turns`, and as the owning session detail's `active_turn` (`null` when that session has none).

`POST /api/turns/{id}/cancel` → `204` (the same cancellation as Ctrl+C). The turn always ends with exactly one `turn_ended` frame (`status: "aborted"`, `exit_code: 130`) followed by `stream_closed`, whatever it was doing at the time (model call, tool, pending question); the pending question is released and a later answer to it returns `400`. A turn that worked first and has changes does not end yet: it asks again with a new `question` frame whose `review` has `"by_user": true`, and ends after the answer. A cancel at that question leaves it open. `404` is returned for an unknown turn id.

`POST /api/turns/active/cancel` → `204` in every case: it cancels the running turn without naming its id, and answers `204` when the process is already idle. This is the route a page's Stop button uses for the turn it discovered through `GET /api/turns/active`; it is idempotent so a second press is harmless. It asks about waiting changes like the route above.

`POST /api/sessions/{id}/bring-back` → `201 {"turn_id":"…","session_id":"…"}`: starts a turn that opens the last question again, with the changes the user did not keep. No model is called before the answer. `404` unknown session; `409` when a turn is running in the session, or `"There is nothing to bring back: the changes are gone, or another turn has started since."`; `429` as for every start. `"bring_back": true` in the session detail and in `turn_ended` says that it would work now.
The pending question is `data` of the SSE `question` frame: `{"question_id","kind","title","detail","choices","default"}`. Question kinds: `plan_approval` is ONLY the approval of a `propose_plan` call; a per-action confirmation after the plan (an ordinary write or command the core asks about) is `confirm_action` ("Confirm action"); `outside_plan`, `sensitive_write` ("runs code later") and `run_written_file` keep their kinds and never-auto rules. `clarify` (v0.8.2) is the model's one clarifying question before its plan: its frame and `pending_question` add `"options"`, the three option texts, and its choices are `option_1`, `option_2`, `option_3`, `option_4` ("Something else") and `skip`; it is never auto-answered, in any approval mode. `show_plan` asks about the direction before the first change of an `auto` turn. It adds `"plan":{"title","steps":[{"what","how"}],"why","needs_network","because"}`; `because` is empty, `this is a new project` or `the plan of the turn before`. Choices: `approve`, `change` (needs a `text`) and `reject`, the default. `start_app` asks before an app starts. It adds `"app":{"command","folder","port","replaces"}`, with the choices `approve` and `reject`. Neither is ever auto-answered. `start_teams` asks before a general lead starts teams. It adds `"teams":{"parts":[{"team","message","after","money"}],"teams","lead","back"}`: the most dollars for each team, for all teams and for the general lead. Choices: `approve`, `change` (needs a `text`) and `reject`, the default. With `"back":true` it asks about one team that goes back with a new message, without `change`. It is never auto-answered. A `sensitive_write` question about files in the sandbox adds `"plain": true`: its `detail` is a diff or Konsolai's own text and gets no line numbers. `host_command` asks before one command gets more than the sandbox gives (the network, the whole machine, or a machine without a sandbox): `title` says what a yes allows, `detail` is the command; one with several lines comes after a line `Command:`, each line marked with `  | `. While files wait in the sandbox, `detail` also lists the files that a command with network gets, those it does not see and those that can run scripts, then the command marked in the same way, and `"diff"` holds the git diffs of the files it gets, one after the other. Both are the real text, never masked; after the answer the frame keeps neither. A `host_command` question adds `"access"` and the `keep_files` question of a try-first turn adds `"review"`: the same facts as `title` and `detail`, for a page that draws them (see "The facts of a question"). `keep_files` comes at the end of a turn and asks which files that commands changed outside the plan go to the project: its frame and `pending_question` add `"options"`, one label per group, `detail` lists the files, and its choices are `approve` (all), `keep_some` and `reject` (none). When some of them can run code later it adds `"matters"`, these files as in `review.files`, and `"diff"` with their git diffs. At the end of a turn that worked first (`agent.flow: try_first`) it has no `"options"`, except for the list of files that need a yes of their own, which comes before it: one label for each file, `path · why`. It then adds `"diff"`, the git diffs of all files one after the other, and its choices are `approve` (all of it), `change` (go on with the text the user typed), `continue` (go on with new limits; offered only after a limit) and `reject`; `approve` is missing when nothing can be copied. `check_running` is shown while the last check of such a turn runs: `detail` is the command and its only choice is `skip`. Nobody has to answer it. It ends when a `busy` frame with id `last-check` and `on: false` arrives, or with the next question. The three are never auto-answered and offer no `approve_all`. Cancel is `POST /api/turns/{id}/cancel`, like Stop. The page tags from the kind, never from the text. `GET /api/turns/active` returns the same pending question in `pending_question`, which also lets a page that missed a frame self-heal: while a turn is active and no question is shown, after 5 s without any frame it asks this route and renders the pending question once by its id.
#### The facts of a question
`review` and `access` say the same as the text, field by field. The text stays complete: a frontend without them shows `detail`. Like `detail` they are the real text and are gone from the frame after the answer. They are never logged, and they are never stored as they are: only the kind, the title and the sentences of a question are, masked and without diffs and file contents, with the answer (see [safety.md](safety.md#work-first-ask-at-the-end)). A field that is empty, `0` or `false` is absent, unless the list below says "always".

`review` (the end of a try-first turn):
- `by_user`: the user stopped the turn; the question asks about the work so far. `stopped`: why the turn stopped early. `same_again`: it stopped the same way as before the last `continue`, so `change` is a better main answer than `continue`; the order of `choices` stays the same. `not_whole`: a sentence that nobody checked the whole, for a turn that stopped early. `problem`: why the last yes copied nothing. `conflicts`: files that changed in the project too, so nothing can be copied.
- `check`: `command`, `folder`, `again` (always; it ran again on exactly these files), `why` (why it did not), `result` (`passed`, `failed`, `unclear`), `text` (how it ended, in words), `exit` (always), `failed_before` (it passed now, and the same command failed earlier in this turn), `millis`, `output` (the last lines) and `notes` (sentences that weaken the result). Without a check, `not_tested` says why.
- `look`: what Konsolai saw when it opened the page of the changes in a browser. `page` (the address in the app), `views` (one for each width: `name`, `width` and, with a picture, `hash`, `picture_width`, `picture_height`), `found` (what can be wrong), `notes` (what was not checked, and what the model got), `millis`. When nobody looked it has only `why`, `notes`, and `output` with the last lines of an app that did not start. It is absent when no page changed. The pictures come from `GET /api/questions/{question}/pictures/{hash}`.
- `files`: `path`, `kind` (`changed`, `new`, `deleted`, `link`), `added` and `removed` (always), `files` (above zero for a folder, which has no diff), `test`, `approved` (the user already said yes to this file alone), `runs_later`, `matters` (why to look at it first, in words: `can run code later`, `808 lines`, or both with a comma; these files come first), `why` (why it needs a yes of its own) and `hidden` (why its diff is not shown).
- `installs`, one for each approved install: `command`, `packages`, `files`, `programs` (always), `replaced`, `deleted`, `folders` (the same numbers for each folder, and `old`: packages that were there before) and `lock` (the lock files: `path`, `text`, `added`, `removed`, `approved`).
- `parts`: other new things in folders of packages: `why`, `what`, `names`. `locks`: lock files that another command left. `stays`: folders of packages that are not copied: `path`, `why`, `text`, and `command`, which brings the packages. `left_out`: `path`, `text`. `links`: a sentence about links to other packages. `refused` (`path`, `text`) and `refused_parts` (as `parts`) are never kept.
- `commands`: the last result of each command: `command`, `place` (`sealed`, `network`, `host`), `exit` (always), `no_exit` (the exit code is unknown), `note`, `partly` (it ran without some of these changes, so it is no check). All of them are here, also where the text only counts them.
- `extras` (it was `built` before v1.1.1, when a yes kept it): what a yes does not keep, one for each folder of build output (or a `*.tsbuildinfo` file) and one with `"tests": true` for what test commands left. `folder` (its name), `files` (always), `no_diff` (how many of them no diff can show), `left` (how many cannot be copied), `command` (what made it), `network` (that command had network), `names` (of a large folder only the first ones; with `tests` all), and `ignored` when git ignores the folder. Their files are not in `files`; the diffs of the named ones are in `diff` of the question. `keep_some` with `"text": "1,2"` keeps all changes and these extras, counted from 1.
- `size` (what a yes keeps, such as `"3 files"`), `added`, `removed`, `packages` (always).

`access` (`host_command`): `command` (always), `folder`, `network`, `host` (outside the sandbox), `no_sandbox`, `install_scripts`, `why` (the reason for `host`), `notes`, `lent` (the waiting files it gets, as `files` above, with `deleted` and `scripts`: what of it can run; `kind` is also `packages`), `unseen` (waiting changes it does not see) and `downloads` (files of earlier downloads that it can replace).

An answer success clears only the question it answered: the core may emit the next question frame before the answer POST returns 204 (the server flushes the frame first), and that newer card must stay. Errors, `turn_ended` and replay handle questions by id the same way.
`POST /api/turns/{id}/answer` body `{"question_id": "…", "decision": "…"}` → `204` (empty body). This is the ONE documented answer shape for every question kind: `question_id` is the pending question's id from the question frame or the active-turn snapshot, and `decision` is the stable decision id of one of the question's `choices` (`approve`, `reject`, `approve_all`, `quit`, `yes`, `no`, `always`, `keep_some`, `change`, `continue`, `skip`). The choice's `label` is presentation only; the answer never carries a label, a choice index or any other field (an unknown field is rejected). The one exception is an optional `"text"`. With `option_4` of a `clarify` question it is the typed answer: it is trimmed, cut to 500 characters and must not be empty. With `keep_some` of a `keep_files` question it holds the numbers of the chosen `options`, or of `review.extras` at the end of a turn that worked first, counted from 1, such as `"1,3"`: at least one, and no number the question did not offer. With `change` it is what the user wants: trimmed, cut to 4000 characters, not empty. `text` on any other kind or decision is `400`. The server validates the exact same way for every kind: the turn must be active, the question must still be pending, and the decision must be one the question offered; otherwise `400 {"error":{"code":"bad_request","message":"invalid answer"|"question is not pending"|"choice is not offered"|"already answered"}}`, and a question that is still pending stays answerable. Never-auto questions are never auto-answered: their buttons are exactly the choices the core sent (`sensitive_write` offers no `approve_all`); `approve_all`/`quit` are accepted only where offered. A question frame's data is `{"question_id","kind","title","detail","choices":[{"label","decision"}],"default"}` with human labels (`Yes`, `No`, `Yes for all`, `Quit`, or `Yes`/`No` for yes/no questions); the page renders the server's labels and never invents a choice.

### Apps
Apps that a turn started, see [safety.md](safety.md#starting-an-app). They live in this process and are never stored.

- `POST /api/sessions/{id}/start-app` → `201 {"turn_id":"…","session_id":"…"}`: starts a turn that asks about the start command of the session's last turn (`start`) and starts it after a yes. It has no body; the command is the stored one, and no model is called. With `?again=<app id>` it asks about that app instead, with the command, folder and port it had: one of the same project that ended, else `409`. With `?dev=<app id>` it asks about the dev version of that app, with the command that `POST /api/apps/{id}/view` names; `409` when it has none. `404` unknown session; `409` when a turn is running in the session, or `"There is nothing to start: the last turn named no app, or its changes are gone."`.
- `GET /api/apps` → `200 {"apps":[{"id","session_id","project","name","command","folder","port","url","state","exit_code","reason","started_at"}]}`. `state` is `starting`, `running` or `ended`; `url` is empty until the port answered, and `exit_code` is `null` until the app ended. `reason` is only there when the memory limit stopped the app, and says so in a sentence for the user.
- `GET /api/apps/{id}/output` → `200 {"output":"…","truncated":false}`: the last 64 KB, masked. `404` unknown app.
- `POST /api/apps/{id}/stop` → `204`: ends the app, or takes one that ended off the list. `404` unknown app.
- `POST /api/apps/{id}/view` → `200 {"url":"http://127.0.0.1:…","dev":"npm run dev"}`: the address at which the page can show this running app in a frame, at the host name of the request. `dev` is the command of its dev version, and it is missing when the project has no script for one or when the app is it already. The same app gets the same address again. When the app ends, that address answers `404`. `404` the app does not run, `409` four other apps are shown.
- `POST /api/apps/{id}/pick` → `200` with the picked element (see `pick` in `POST /api/turns`). The body is what the app said about it: `{"tag","name","text","selector","components","clues":[{"url","file","line","column","tag","outer"}]}`. Every part is checked and shortened; `file`, `line` and `code` are only there for a normal file of the project. Nothing is stored or sent. `404` this app is not shown.

### Pictures
`GET /api/sessions/{id}/pictures/{hash}` → the picture, when a message of this session carries it, else `404`.

`GET /api/questions/{question}/pictures/{hash}` → a picture of `review.look.views` as `image/jpeg`, with `Cache-Control: no-store`, while this question is open, else `404`. It is only in memory: no frame and no log has it.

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
When the last check of a turn that worked first is over, or its last question or the plan of an `auto` turn was answered in any tab, or a `remote_confirm` or `mcp_private` question, `event: question_ended` with `{"question_id":"…"}` follows, because the same turn can go on for a long time. The other questions have no such frame.
Once it is decided whether a turn that uses tools works in the sandbox first and asks at the end, `event: turn_flow` with `data: {"version":1,"type":"turn_flow","data":{"try_first":true}}` follows. `false` is a turn that asks for a plan first, or a lookup. The frame comes again only when the value changes, as when a lookup goes on as an act turn. A plain answer has none.
The `notice` that says what a turn kept carries the same as facts: `"kept":{"size":["3 files","35 packages"],"commit":true,"undo":true}`. `commit` says that the project is a git repository, `undo` that the terminal's `/undo` can take it back. The page's own undo works without it. Other notices have no `kept`.
The remote-model and private MCP-server confirmations reach the page the same way, as `remote_confirm` and `mcp_private` questions. `remote_confirm` also asks before the first web search; its title starts with `Search the web with`. An answer counts for the session of the turn that asked, and for the host or the server that the question names, while the process runs. `POST /api/turns/{id}/cancel` at such a question ends the turn, sends nothing and leaves no answer.
`turn_started` names the session the turn belongs to:
```
event: turn_started
data: {"version":1,"type":"turn_started","data":{"session":"…","started_at":"RFC3339"}}
```
Since 0.7.1 `turn_started` carries the server's `started_at`, so a page that attaches late or reattaches times the turn from its real start. `tool_started` adds `target`, `path` (as on the stored action) and `started_at`; `tool_rejected` adds `target`, `path` and `outcome` (`blocked`, `denied` or `waiting` for a plan-gate refusal), and `repeated: true` for a command that already ran with exit 0 in this turn while nothing changed. Since 0.8.3 a call the user refused at the approval prompt is a `tool_rejected` frame too, with `refused: true` and the reason `approval refused` (plus the reason the user typed), and a stored refused action of any kind carries its `reason`.
The stream keeps a per-turn ring buffer; `Last-Event-ID` resumes after that id (a missing/evicted id starts from the live tail with a `context_reset` notice). Frame ids are monotonic and never repeat, even after the ring evicts its oldest frames. The stream ends after exactly one `turn_ended` plus a final `stream_closed` frame. Comments (`: keepalive`) are sent every 20 s and are flushed immediately; a silent model call never causes the connection to close. Frames are never dropped for a slow consumer: the server replays its ring to the subscriber, so a page that stalls receives every frame when it reads again.
`GET /events?session=<id>` serves only the active turn of that session and answers `204 No Content` otherwise, so a finished turn is never replayed on a session stream.
`GET /events?turn=<id>` names exactly one turn: the running one, or the last finished one (which is replayed from its first frame so a reattaching page rebuilds the live state, including a pending question exactly once). An unknown turn id answers `204 No Content`; it never silently streams a different turn. Plain `GET /events` keeps the historical behaviour (active turn, else the last finished turn).

`turn_ended` carries the outcome and, for a failed or aborted turn, a short sanitized reason:
```
event: turn_ended
data: {"version":1,"type":"turn_ended","data":{"status":"finished|aborted|failed|refused|done_with_warnings","exit_code":0,"reason":"the model server stopped responding"}}
```
`reason` is omitted for a finished turn (and for `refused`/exit 6, whose status already says it). It never contains a URL, a connection string, SQL, a credential or a home path; a workspace root is shown as `.`; unknown failures are flattened to one short line. The terminal of `konsolai web` gets the real reason, also without secrets. `the session store failed` is only an error of the database itself. Examples: `canceled by user`, `aborted`, `the model server is unreachable`, `the model server is not available right now`, `the model server stopped responding`, `the model call timed out`, `the model returned no answer`, `the model proposed no plan`, `step limit reached (40 steps)`, `checks failed: bun test (exit 1)`, `model stopped without finishing`, `the remote model was declined`, `the session store failed`, `internal error`.
`"use_model":{"entry","model","wrong"}` is added to a failed turn whose saved model id (`wrong`, of the model `entry` in the config) is not on the server, when the server offers exactly one model. `model` is its full id; `PATCH /api/config/models/{entry}` with `{"model":"<id>"}` saves it. The session detail has the same `use_model` until the config has another id, the next turn ends or the server restarts.
`"go_on":true` is added to a failed turn when only the connection to the model or its server failed: it dropped, the server stopped responding, could not be reached or answered 500, 502, 503, 504 or 529 at every try. It is also there when the model spent all its output on thinking and wrote no answer. The work so far stays, and a turn with the text `continue` goes on from there. The session detail has the same `go_on` until the next turn ends.

Exit codes (also the process exit of a one-shot turn; a web turn carries the same number in `turn_ended`/`stream_closed`):

| code | meaning |
|---|---|
| 0 | finished: the turn completed and the answer was delivered. |
| 1 | failed: an unrecoverable error (provider/model, configuration, session store) before or during the turn. |
| 2 | usage: no request text (an empty prompt). |
| 3 | aborted: the user/interaction aborted the turn. |
| 4 | step limit reached: the agent stopped after the configured maximum steps (`step limit reached (N steps)`), or a turn that worked first reached its time limit. |
| 5 | not completed: the model stopped without finishing or went round in circles (the specific reason names a failing check when one exists, e.g. `checks failed: bun test (exit 1)`), or the approved plan names files and nothing was changed (`The plan was approved, but nothing was changed`). |
| 6 | refused: a safety/policy refusal (remote model consent, a refused action, etc.); no reason is attached because the status says it. |
| 7 | done_with_warnings: the turn stopped (stall rule or step limit) right after its most recent check passed, e.g. `stopped after steps with no new result · last check passed: pytest -q (exit 0)`. Also a turn that works first, stopped early, and whose changes the user kept: the reason says why it stopped and that nobody checked the whole. The session is stored as `finished` and keeps the reason in `last_reason`. |

The final `stream_closed` frame stays a plain object: `data: {"exit_code":0,"status":"finished"}`. The server publishes exactly one `turn_ended` and one `stream_closed` for every turn it accepts, then frees the active slot: `GET /api/turns/active` is `204` as soon as `stream_closed` is visible, and the next `POST /api/turns` is accepted instead of a stale `409`. A dropped client connection does not cancel a turn: it keeps running and stays discoverable through `GET /api/turns/active` until it ends or is cancelled.

## Errors
`{"error":{"code":"unauthorized|forbidden|busy|not_found|bad_request|internal","message":"…"}}` with the matching 4xx/5xx status. Error messages never contain a URL, key, token or file contents.

## Assets
`GET /` and `/assets/*` serve the embedded `internal/web/dist` build. Unknown paths return `404`. `index.html` is served for `/`, never for API paths. `GET /favicon.ico` answers `200 image/svg+xml` with the embedded amber brand icon (see F11 below) through the same Host/Origin and CSP checks as every other route, without a key; HEAD answers the GET headers with no body.

## Additions for the live UI

`GET /api/status` → `200`
```json
{"models": [{"name": "main", "model": "…", "remote": false, "entry": "…", "served": "…", "status": "checking", "checked_at": "RFC3339"}]}
```
`served` is the first model id that the server offers. It is there only when the config has no id for the model. When the model behind a label changes, its row starts again at `checking`. `status` is `checking`, `online`, `degraded` or `offline`, from the same probe the terminal welcome uses; the answer is cached and refreshed at most every 30 s. `checked_at` is the RFC3339 time that row was last updated. The response never waits for a probe: a stale model keeps its last known status (or `checking` before the first answer) and is re-probed in the background. The endpoint never returns an endpoint URL, a key or a probe error. `"sandbox"` is added with the same text as in the bootstrap while shell commands run without the sandbox, and `"sandbox_on": true` while they run in it, so an open page follows a changed setting.

`GET /api/sessions/{id}/trajectory` → `200`
```json
{"events": [{"id": "…", "kind": "USER|ASSISTANT|TOOL|CONTEXT", "lane": "input|model|tools", "summary": "…", "detail": "…", "start": "RFC3339", "duration_ms": 0, "tokens": 0, "result": "…"}]}
```
Fields that were not stored are `null`. It reads only the SessionService; no new storage.

`GET /events?session=<id>` returns `204 No Content` unless the ACTIVE turn belongs to that session, so a finished session never produces a spurious "not available" error or a replayed stream. Any other event-stream request keeps the SSE contract.

## Session concurrency, workspaces, regenerate, approval mode, config and live visibility (v0.7.0 contract)

This section is the contract the 0.8 web work implements. The shapes below are additive to the routes above; the page is the only consumer.

### Concurrency (R8)
`konsolai web [--port N] [--no-open] [--max-turns N]`: `--max-turns` is a per-process cap on ACTIVE TURNS (default 4). One active turn per session; a second turn in the same session keeps the existing `409 {"error":{"code":"busy","message":"a turn is running in this session; stop it first"}}`. A team that waits in line takes no place, but when N teams wait nothing new starts either. Above the process cap a new turn answers `429 {"error":{"code":"busy","message":"too many turns are running in this process (max N); stop one first"}}` with `Retry-After: 1`. Every turn has its own runner state; shared state is concurrency-safe (llm clients, corestate.Runtime, session service, MCP runtime).
`GET /api/turns/active` → `200 {"turns": [activeTurn, ...]}` (idle: `{"turns": []}`; no more `204`). Each `activeTurn` has the previous object shape plus `workspace` (the session cwd) and `running`: `{"turn_id","session_id","workspace","status":"running","started_at","user_seq","intent","model","pending_question":null|questionData,"last_event_id":<number>,"model_state":{"phase":"waiting_first_token|thinking|streaming","elapsed_ms":N,"tokens":N},"running_tools":[{"id","tool","summary","started_at":"RFC3339","elapsed_ms":N,"waiting_for_answer":bool,"output":"live output so far, capped","truncated":bool}]}`.
`GET /api/bootstrap` gains `active_turns` (same list) and `session_status` is no longer a single active turn. `GET /api/sessions/{id}` keeps `active_turn` (its own turn or null). `POST /api/turns/{id}/cancel` unchanged; `POST /api/turns/active/cancel` cancels EVERY active turn in this process (idempotent 204).
`POST /api/turns` body gains optional `"workspace": "<absolute directory>"`: for a NEW session it is the session cwd (validated like `/api/fs/list`); with a `session_id` the stored session cwd wins and a different workspace is `400 "workspace does not match the session"`. The turn's guard root is `repo.Root(workspace)` with base `workspace`, exactly like the terminal started there.

### Regenerate (R2)
`GET /api/sessions/{id}/regenerate` → `200 {"can_regenerate":bool,"running":bool,"last_user_message":"…","files_changed":N}`; `404` unknown session; `409` while the session's turn runs (`"a turn is running in this session; stop it first"`).
`POST /api/sessions/{id}/regenerate` body `{"undo_files":false}` (and `sub_agents`, as for a new turn) → `201 {"turn_id","session_id"}`. It deletes every stored assistant/tool message, action, file-change and turn_stats row after the last user message, KEEPS that user row, and starts a new turn in the same session with `turn.Request.ReuseUserMessage` reading the stored history up to (and including) that user message; no new user row is appended. `undo_files:true` first runs the same undo machinery as `/undo` (via `interaction`), then deletes/reports. Errors: `404` no last user message session; `409` session turn running; `429` process cap; `400` bad body/undo refused; `500 {"error":{"code":"internal","message":"could not regenerate"}}` (no SQL/credential leak).
The page asks before replacing an answer that changed files: `"The last answer changed N files."` with `[Undo them and regenerate] [Regenerate and keep the files] [Cancel]`; undo never happens silently.

### Undo
`POST /api/sessions/{id}/undo` body `{"seq":12,"restore_changed":["slug.js"]}` takes the file changes of one turn back, with the same code as `/undo`. Both fields and the body itself are optional. `seq` is the `seq` of the user message that starts the turn; absent or `0` is the last turn. The turn's changes are those after that message and before the next user message.

`restore_changed` names files and folders to undo although they changed since, with the `path` of the answer. Without the field, a turn with such files is not touched: the answer names them in `changed`, and the page asks and sends the request again. With the field, also when it is empty, a changed file that is not in the list is skipped and the rest is undone. So a file that changed only after the first answer is never overwritten without a question.

`200`:
```json
{"undone": false, "changed": [{"path": "slug.js", "folder": false}], "restored": [], "removed": [], "already": [], "skipped": [], "not_covered": "…"}
{"undone": true, "changed": [], "restored": ["slug.js", "package.json"], "removed": [{"path": "node_modules", "files": 601}, {"path": "slug.test.mjs"}],
 "already": [], "skipped": [{"path": "big.bin", "reason": "too large"}], "not_covered": "…"}
```
- A path is in one list only, also when the turn changed it several times. All lists are always arrays.
- `restored` went back to the version before, `removed` was created by the turn (`files` only for a folder), `already` was as before without this undo, and `skipped` stays as it is: `too large`, `sensitive file`, `redacted content`, `changed since`, `it is not a folder anymore` or `it cannot be checked: …`.
- `undone` is `false` when nothing is in `restored`, `removed` and `already`. `"nothing": true` is added when the turn has no change to undo.
- `not_covered` is one sentence about what an undo does not take back.

Undone changes leave `file_changes`. When a file was restored or removed, one system message is stored: `Changes of this turn: undone. …`, or `Changes of this turn: an earlier turn was undone. …` when `seq` named an earlier turn, because the message stands among the rows of the last one.

Errors: `400` `"invalid undo request"`; `404` `"session not found"` (also another profile's) or `"turn not found"`; `409` `"a turn is running in this session; stop it first"`, also while its question waits; `501` without a session service; `500` `"the undo stopped after N files; the rest stays as it is"` when a file could not be written. What was done until then stays done, and the next request goes on. Any other method is `405`.

### Session approval mode (R3)
Migration `0013_session_approval_mode.sql`: `ALTER TABLE sessions ADD COLUMN approval_mode text NOT NULL DEFAULT 'ask';` plus `CHECK (approval_mode IN ('ask','all_safe'))`. In-memory backend has the same field.
`GET /api/sessions` rows and `GET /api/sessions/{id}` gain `"approval_mode":"ask|all_safe"`. Answering `approve_all` on a plan or per-action confirmation sets that session's row to `all_safe` (server-side, additive to the answer path) and later turns of that session default to it when the turn body has no `approval`; `sensitive_write`, `run_written_file`, `host_command`, `keep_files` and `remote_confirm` still always ask (never-auto rule stays in `interaction.Policy`; "all_safe" only changes the policy auto predicate, and only for questions `interaction.Policy` may auto-answer). `PATCH /api/sessions/{id}` accepts `{"approval_mode":"ask"|"all_safe"}` in addition to `{"title": "…"}` (either or both); response `{"id","title","approval_mode"}`. The page's composer selector shows `Ask` / `Don't ask` for the selected session; tooltip: "Don't ask never covers code-running writes, written-file runs, commands that leave the sandbox, keeping files outside the plan, remote confirmations or private MCP server consents.".
### Workspaces and file browser (R5)
`GET /api/workspaces` → `200 {"current":"/abs/current","workspaces":[{"path":"/abs","name":"shop","last_activity":"RFC3339","current":bool,"sessions":[sessionRow]}]}`: workspaces are the recent distinct session cwds of the configured profile plus the server cwd, newest first; `sessions` are the numbered sessions of that cwd, newest first (max 100 total). `chats` has the chats without a folder, newest first, at most 100; they are in no workspace. In `GET /api/sessions` they are in the group with the id `chats`.

`GET /api/fs/list?path=<abs>&hidden=0|1` → `200 {"path":"/abs/cur","entries":[{"name":"folder","path":"/abs/cur/folder"}]}` (directories only, names only, no sizes/contents). Without `path` it lists `$HOME`. Hidden entries only when `hidden=1`. Constraints: path must resolve (symlinks resolved) inside `$HOME` or `/tmp`; at most 1000 entries (`"truncated":true` when more); `400` invalid/missing/not a directory; `403` for a sensitive directory or anything below it: `$HOME/.ssh`, `$HOME/.gnupg`, `$HOME/.aws`, `$HOME/.azure`, `$HOME/.kube`, `$HOME/.docker`, `$HOME/.password-store`, `$HOME/.local/share/keyrings`, the configured Konsolai secrets file's directory, `$HOME/.mozilla`, `$HOME/.config/google-chrome`, `$HOME/.config/chromium`, `$HOME/.config/BraveSoftware`, and every `safety.extra_read_deny` pattern.
`POST /api/fs/mkdir` body `{"path":"/abs/parent","name":"new-folder"}` → `201 {"path":"/abs/parent/new-folder"}`. Same path limits and refusals; `name` must be one plain segment (1–64 runes, no `/`, `\`, `.`/`..`, no control characters); `409` when it exists; `400` invalid name; no overwrite ever.
Human actions only: no model-facing tool, every route behind the key/Host/Origin middleware and within the 1 MiB body cap.
### Live visibility (R6, R13)
`event.FileChanged` frames (`file_changed`) are forwarded live with the diff; they carry the `path` below the project root (absolute for a file outside it), `is_new`, `is_deleted`, `lines_added`, `lines_removed`, `diff` (server-capped like the stored file changes, with `truncated` and `original_bytes`).
`tool_finished` carries `place` for a shell command that ran: `sealed` (in the sandbox), `network` (in the sandbox, with network) or `host` (outside the sandbox, also when there is none). For `write_file` and `edit_file` it carries `added` and `removed`, the lines of exactly that edit. A command that was running when the turn was stopped gets a `tool_finished` with `"ok": false`, `"error": "stopped"` and its `place`.
New versioned event kinds (terminal sink ignores them; frozen recordings unchanged):
- `model_status`: `{"phase":"waiting_first_token|thinking|streaming","tokens":N,"elapsed_ms":N}` (coalesced to ≤1 frame per 250 ms; `tokens` is the streamed delta count).
- `model_retry`: `{"reason":"the connection to the provider dropped","attempt":1,"of":3,"wait_ms":2000,"agent":"a1"}`: a model call failed on its way, or its reasoning left no room for the answer, and is made again after `wait_ms`, which can be 0. The text and the reasoning of that call count for nothing, so a client drops them. `agent` is there for a sub-agent.
- `tool_output`: `{"id":"<tool-call id>","delta":"…","truncated":false}`: live stdout/stderr deltas for a running shell tool, coalesced to about 50 ms or 8 KiB and capped at 256 KiB per tool, after which one frame with `"truncated":true` is sent and further deltas dropped.
`GET /api/turns/active` reports the same running information (see Concurrency).
### Config, models, secrets, themes (R9, R11)
`GET /api/config` → `200 {"sections":[{"name":"models|safety|agent|ui|router|memory|rag|database|mcp|privacy","keys":[{"key":"ui.theme","value":…,"default":…,"type":"switch|number|select|text|list|secret", "description":"…","source":"default|file|profile|environment|flag","editable":bool,"restart_needed":bool,"limits":{"min":…,"max":…},"options":["amber",…]}]}]}`. Values are the current effective ones; a secret key's `value` is never present (`"set":true|false` instead). `source` environment/flag ⇒ `editable:false` plus `"note":"set by …"`.
`POST /api/config` body `{"key":"ui.theme","value":…}` → `200 {"key","value","source","restart_needed"}` through `internal/configsvc` (same validation/atomic write/comment preservation as `/set`); this includes models lists and role choices (the key table's model keys). Errors: `400 {"error":{"code":"bad_request","message":"invalid value"|"unknown key"}}`, `409` restart-blocked write, `403` for `secrets.*` keys (use the secrets route). One server log line per change, key name only.
`GET /api/config/secrets` → `200 {"secrets":[{"name":"<provider>","set":bool}],"unused":["old"]}`. `unused` are the names of stored keys that no model of any profile has any more, without `exa_search`; it is empty when the configuration does not say it for sure. `DELETE /api/config/secrets/{name}` deletes one of them → `204`; `404` when no key of this name is stored, `409 conflict` when a model of any profile, or the web search, uses it. `POST /api/config/secrets` body `{"name":"<provider>","value":"…"}` → `204`; value is write-only, saved through the same secrets path `/set key` uses; never returned, never logged. While `tools.web.search` is `exa`, the list also has `exa_search`, the optional key for web searches; `POST` accepts this name too.
`GET /api/config/profiles` → `200 {"current":"default","profiles":["default",…]}`; `POST /api/config/profiles` `{"name":"…"}` → `200 {"current","restart_needed":true}`.
`GET /api/config/models` → `200 {"models":[{name,model,endpoint,remote,key_set,roles:["main"|"fast"|""],price_in,price_out,price_cached,day_limit,thinking_kwargs,context,provider_context}],"roles":{"main":"name","fast":"name|null"}}` (never an endpoint key). `POST /api/config/models` (add), `PATCH /api/config/models/{name}` (edit; body may include any model field and `roles`; a field that is left out keeps its value). `price_cached` is a number or `null` for not set, in answers and in bodies: `"price_cached":null` unsets it. `day_limit` is in USD, `0` for none, and is refused without a price or for a model on this machine. `context` is the window in tokens, `0` for not set, otherwise at least 4096. `provider_context` is the window of the provider's preset, and is missing for an unknown provider. `vision` is `true`, `false`, or missing when not set; `"vision":null` in a body unsets it. `DELETE /api/config/models/{name}` → `204` (400 when it is the only model or the main role); with `?key=delete` its stored key goes too. When another profile or config file has a model of this name, the model goes, its key stays, and the answer is `200 {"note":"…"}` with the reason. A model of the chosen profile is changed and removed there, and in the defaults too when it stands in both. A model that is added without a price gets the known price of its provider, if there is one. `POST /api/config/models/{name}/probe` → `200 {"status":"online|degraded|offline|checking","latency_ms":N|null,"context":N}` (`context`, only while the server answers, is the window it reports, `0` when it does not say it) using the same probe as the welcome screen/`GET /api/status`. Human actions only; every route behind the key/Host/Origin middleware and body caps.
`GET /api/remote-hosts` → `200 {"hosts":["models.example"]}`: the hosts that need no question, for the profile of this server. Only the answer `always` to the question about a remote model host adds one. `DELETE /api/remote-hosts/{host}` takes one back and answers with the hosts that are left, also when it was not there. Every chat then asks again before its next request to the host.

`GET /api/about` → `200 {"version":"…","config_path":"…","state_path":"…","secrets_path":"…","database_url_set":bool}` (no password, no DSN).
`GET /api/bootstrap` gains `themes:[{"name":"amber|glacier|nebula|jade|rose|mono","label":"Amber","colors":{...},"light":{...}}]` exported from the terminal palette definitions (`internal/ui/theme`, source of truth; amber first), `theme:{"current":"amber","options":["amber","glacier","nebula","jade","rose","mono"]}` (effective config `ui.theme`, unset/invalid → amber), `appearance:{"current":"auto|dark|light","options":["auto","dark","light"]}` from the current config, and `approval_mode` (process default). Theme/appearance are changed through `POST /api/config` on `ui.theme`/`ui.appearance` and apply instantly in the page.
### Usage
`GET /api/usage?days=7|30&tz=Europe/Paris` → `200 {"days":7,"tz":"Europe/Paris","from":"2026-01-01","to":"2026-01-07","rows":[{"day":"2026-01-07","session_id":"…","title":"…","project":"…","model":"…","turns":2,"input_tokens":1,"cached_tokens":0,"output_tokens":1,"cost":0.0012|null,"shared_tokens":0,"shared_cost":0|null,"local":false}]}`: one row per day, session and model, ordered by these, from the stored model calls of the active profile.
- `from` and `to` are the first and the last of the last `days` calendar days in `tz`, today included. A call belongs to the day it started. Without `days` it is 7, without `tz` UTC. Other `days`, an unknown `tz`, an empty one and `Local` answer `400`.
- `model` is the id the server was asked for. Calls of sub-agents belong to their session. `project` is `Chats` for a chat without a folder. `turns` counts the user turns of the session with calls on that day with that model.
- `cached_tokens` is part of `input_tokens`; a call without a reported number counts as not cached.
- `cost` is in USD at the prices of today's config, with the formula in [configuration.md](configuration.md). It is `null` for a model without a price and for a model that the config no longer has. A model on this machine has `"local":true` and cost `0`. When several entries have the same id, the last recorded address of the session decides.
- `project` is the name of the folder, or the label it has in the sidebar.
- `shared_tokens` is the part of `input_tokens` that shared files of a project took, estimated, and `shared_cost` its part of `cost`.
- Deleting a session deletes its calls. Without a database the rows hold what is still in memory.

### R7 (client only, no server change)
The page shows each fact once: model only in the composer selector (name + status dot + cloud icon when remote); top bar only session title, status ("running"/"waiting for you" or nothing when idle), tabs, running indicator and Stop; connection state only when reconnecting/offline; "history not saved" only as a warning when not saved; version moves to the settings About section; sidebar footer keeps only "New session", "Open folder…", settings gear and the collapsible "Running" section.

### Additive clarifications after implementation (v0.7.0)

These lines pin the exact behaviour shipped in the v0.7.0 web work; they add detail to, and never loosen, the sections above.

As-built workspaces and file browser (R5):
- `GET /api/workspaces`: `current` is the server's working directory (cleaned); `workspaces` holds the recent distinct session cwds of the configured profile plus `current`, newest activity first (the current workspace wins an exact timestamp tie, then the path is deterministic); each row's `sessions` are that cwd's numbered sessions newest first, and the whole list carries at most 100 sessions. A store failure answers `500 {"error":{"code":"internal","message":"could not list sessions"}}`. Only `GET` is routed; other methods answer `405 {"error":{"code":"bad_request","message":"method not allowed"}}`.
- `GET /api/fs/list`: an absent `path` lists the home directory; a present `path` must be absolute, existing, a directory and symlink-resolved. The resolved path must be inside `$HOME` or `/tmp` and not be a sensitive prefix or below one; anything else answers `403 {"error":{"code":"forbidden","message":"path is not allowed"}}`. A relative or nonexistent path, an unreadable directory, a file, an invalid `hidden` value (anything but absent/0/1) or a home directory that cannot be resolved answers `400` with `invalid path`, `could not read directory`, `path is not a directory`, `invalid hidden flag` or `home directory is not available` respectively. Entries are directories only, sorted by name; `truncated` is omitted unless true; at most 1000 entries are returned. A `~` in a request path is not expanded: request paths must be absolute (the `~` display applies only to project names, and `~` is expanded only inside `safety.extra_read_deny` patterns and the secrets-directory rule).
- `POST /api/fs/mkdir`: a malformed body or an empty parent answers `400 "invalid request"`; a parent outside the confinement follows the listing rule (`403 "path is not allowed"`); a `name` that is empty, `.`/`..`, longer than 64 runes, contains `/`, `\` or control characters, or has leading/trailing whitespace answers `400 "invalid name"`. An existing target answers `409 {"error":{"code":"bad_request","message":"already exists"}}` and is never overwritten (nothing is renamed or replaced). Success answers `201 {"path":"/abs/parent/name"}`. Every attempt writes exactly one path-free log line to the server log: `konsolai web: fs mkdir: created|exists|invalid|refused|failed`. Wrong methods answer the JSON `405` above.
- Both file-browser routes and the workspace list are human actions only: no model-facing tool reaches them.

As-built configuration, models and secrets (R9, R11):
- `POST /api/config` does not answer `409` for a restart-needing write: the write succeeds and the response carries `"restart_needed": true` (the page says so); validation and unknown keys stay `400 "invalid value"`/`"unknown key"`, and `secrets.*` keys stay `403` (use the secrets route).
- `GET /api/config/models`: a model assigned no role reports `"roles": []`, and `roles.main`/`roles.fast` are the assigned model names (`fast` is `null` when unset); a model field the page must not display (the endpoint key) is never returned.
- `GET /api/config/secrets`: `secrets` is the provider superset (every known provider name, including one not currently used by a model), each with `set: bool`; a value is never returned and never logged.

As-built live visibility (R6, R13):
- The three live kinds are optional to a frontend: only the page's SSE stream opts in, so the terminal sink and the headless event stream stay byte-identical and their frozen event sequences are unchanged. The page publishes every typed event; the new kinds are forwarded with the versioned envelope shown above.
- `model_status` is emitted once as `waiting_first_token` before each model call and then coalesced to at most one `thinking`/`streaming` frame per 250 ms; `tokens` is the streamed delta count of the reported phase and `elapsed_ms` is measured from the call start. The agent's step calls emit it directly; the turn's streaming answer emits the same phases through `agent.TrackModelStatus`.
- `tool_output` exists for the running `run_shell` tool only; `id` is its tool-call id, `delta` is the stdout/stderr bytes since the previous frame in arrival order, and after 256 KiB exactly one frame with `"truncated": true` is sent and every later delta of that call is dropped. It arrives between that call's `tool_started` and `tool_finished`.
- `file_changed` carries the path below the project root (absolute for a file outside it) and is emitted after the matching `tool_finished`. `lines_added`/`lines_removed` are counted from the unified diff (`---`/`+++` headers excluded); an oversized diff is cut on a UTF-8 boundary at 64 KiB and gets the same `[diff truncated: showing the first N of M bytes]` marker the stored file-change view uses, with `original_bytes` reporting the full size. `is_deleted` is `true` when a shell command deleted the file. A new folder that git ignores (`node_modules`) is one frame with `file_count`, the number of its files, and no contents in `diff`; `file_count` is absent for a file. The stored `file_changes` rows have the same fields. The `diff` is masked like the stored one, because a shell command can change `.env`.

### Final as-built clarifications for v0.7.0 (merged tracks)

Concurrency (R8) as shipped:
- `GET /api/bootstrap` carries `active_turns` (the same list as `GET /api/turns/active`); the old singular `active_turn` key is gone. A session's own detail keeps `active_turn`.
- `GET /api/turns/active` always answers `200 {"turns": [...]}` (idle: `{"turns": []}`); it never answers 204. Each entry adds `workspace` (the session cwd), `model_state {"phase","elapsed_ms","tokens"}` and `running_tools [{"id","tool","summary","started_at","elapsed_ms","waiting_for_answer","output","truncated"}]` to the original fields; `output` is capped like `tool_output` and `truncated` marks it.
- A second turn in the same session answers `409 {"error":{"code":"busy","message":"a turn is running in this session; stop it first"}}`; above `--max-turns` (default 4) a start answers `429 {"error":{"code":"busy","message":"too many turns are running in this process (max N); stop one first"}}` with `Retry-After: 1`. `POST /api/turns/active/cancel` cancels every active turn (204, idempotent); `POST /api/turns/{id}/cancel` cancels one (404 when it is not active).
- `POST /api/turns` `workspace` is validated exactly like an `/api/fs/list` path (absolute, existing directory, symlink-resolved, inside `$HOME` or `/tmp`, sensitive/`extra_read_deny` prefixes refused): `400 "invalid path"`/`"workspace must be an absolute path"`, `403 {"code":"forbidden","message":"path is not allowed"}`, and with a `session_id` a different resolved cwd is `400 "workspace does not match the session"`. The turn's guard root is `repo.Root(workspace)` with base `workspace`.
- Streams are per turn: `/events?turn=…` replays only that turn, `/events?session=…` only that session's active turn, and an unnamed stream follows all active turns. A process-wide stop cancels every turn.

Regenerate (R2) as shipped:
- `GET /api/sessions/{id}/regenerate` → `200 {"can_regenerate":bool,"running":bool,"last_user_message":"…","files_changed":N}`; a session without a user message answers `200` with `can_regenerate:false` and an empty last message (not 404); unknown id 404; the session's own turn running → 409 message "a turn is running in this session; stop it first".
- `POST /api/sessions/{id}/regenerate` body `{"undo_files":false}` (empty body allowed) → `201 {"turn_id","session_id"}`; it deletes the stored assistant/tool messages, actions, file changes and turn stats after the last user message, keeps that user row, and starts a turn that reuses the stored user message (no new user row); history ends at that user message. `undo_files:true` first runs the same undo machinery as `/undo` (refuses with 400 when a file changed since the answer was written; never silent). 404 unknown/no user message, 409 the session's turn running or the process busy, 429 the process cap, 400 bad body, 500 `{"error":{"code":"internal","message":"could not regenerate"}}` with no internal detail.
- A new session's stored message list after regenerate has exactly the old user row plus the new answer rows; the deleted tail includes the old assistant answer and any tool activity after the prompt.

Session approval mode (R3) as shipped:
- Migration `0013_session_approval_mode.sql` adds `approval_mode text NOT NULL DEFAULT 'ask'` with `CHECK (approval_mode IN ('ask','all_safe'))` to `sessions` (additive; in-memory backend mirrors it).
- Session rows and detail carry `"approval_mode"`. `PATCH /api/sessions/{id}` accepts `{"title"?:string,"approval_mode"?:"ask"|"all_safe"}` (either or both) → `200 {"id","title","approval_mode"}`; 400 empty/invalid; 404 unknown.
- Answering `approve_all` on a `plan_approval`, `confirm_action` or `outside_plan` question stores `all_safe` for that session before the 204. Every other kind leaves the mode unchanged. Later turns default to the stored mode; an explicit `approval` in the turn body wins, and a brand-new web session inherits the process default.
- The web interactor uses `interaction.NewApprovalModePolicy`, which never auto-answers `sensitive_write`, `run_written_file`, `host_command`, `keep_files`, `check_running`, `remote_confirm` or `mcp_private` even under `all_safe`; ordinary plan/confirm/outside-plan questions still auto-approve. Since C1 the never-auto list in `interaction.Question.NeverAutoAnswered` also covers `remote_confirm`, and since WEB-25 it covers `mcp_private` too, for every policy: `--yes`, `/yes`, one-shot approve-all state and `all_safe` never answer a consent; a TTY asks explicitly, a non-interactive run refuses (except the explicit `--allow-remote` entry flag, which only consents to the remote model for that process and never overrides `privacy.allow_remote: false`). The frozen terminal bytes/event sequences stay as before.
- MID-TURN (WEB-25 G1): answering `approve_all` on a `plan_approval`, `confirm_action` or `outside_plan` question, or `PATCH /api/sessions/{id} {"approval_mode": …}`, also switches that session's RUNNING turn in this process from its NEXT question on (the already-pending question is not retroactively answered); switching back to `ask` makes the next question ask again. Another session's running turn and the stored mode for later turns are unaffected, and the never-auto questions are unaffected. The mode lives in the per-turn `interaction.Policy` (`SetMode`/`Mode`, mutex-protected); no web-layer rule logic.
- Live visibility final: the streaming answer also emits the `model_status` frames through `agent.TrackModelStatus` (gated by the sink's `WantsLiveEvents` opt-in, so terminal/headless event lists are unchanged). `file_changed.path` is the tool's display path: normally cwd-relative, but an out-of-project write passes the absolute path through (the stored file-change view uses the same display path).
- `konsolai web` gained the `--max-turns N` FLAG (default 4, invalid → exit 2); no config key was added. The settings page's routes are behind the same key/Host/Origin middleware; a model probe takes the injected welcome-style probe seam, and no key material is ever returned.

## Sidebar layout, workspace open safety, deeper trajectory and favicon (WEB-24 additions)

Sidebar project layout (F4):
- Migration `0015_project_prefs.sql` creates `project_prefs (profile text NOT NULL, path text NOT NULL, label text NOT NULL DEFAULT '', hidden boolean NOT NULL DEFAULT false, position integer NOT NULL DEFAULT 0, parent text NOT NULL DEFAULT '', updated_at timestamptz NOT NULL DEFAULT now(), PRIMARY KEY (profile, path))` (additive; in-memory store mirrors it).
- `GET /api/project-prefs` → `200 {"profile":"default","projects":[{"path":"/abs","label":"shop","hidden":false,"position":0,"parent":""}]}` (only the configured profile; unknown/unwired 501 as the other history routes).
- `PUT /api/project-prefs` body `{"path":"/abs","label"?:string,"hidden"?:bool,"parent"?:string|null}` upserts one row and returns the row. `path` must be an absolute directory path stored as given (display key only; the folder is never renamed); `label` is trimmed, 0–80 runes, empty means "use the folder name"; `hidden` defaults to the stored value; `parent` is an absolute path of another top-level project or null/"" for none, one level only (a parent that itself has a parent, itself, or a path that would create a cycle is `400 {"error":{"code":"bad_request","message":"invalid project parent"}}`). Unknown bodies are `400 "invalid project request"`.
- `PUT /api/project-prefs/order` body `{"paths":["/abs/a","/abs/b"]}` assigns positions 0..n-1 in that order (paths without a stored pref are created) and returns `200 {"profile":"default","projects":[{"path","label","hidden","position","parent"}]}` (same list shape as GET); a malformed body is `400 "invalid project order"`.
- Mutations are human actions only: key + matching loopback Origin, no model-facing tool, no rename of any folder on disk, per-profile isolation.
- The page merges these prefs with the session-derived project groups: label/hidden/order are the prefs, sessions stay grouped by their cwd. "Show hidden projects" is a page toggle; dragging reorders; dropping onto another project sets `parent` (nest one level).

Folder browsing and workspace opening (F2, F3):
- `GET /api/fs/list?path=<abs>&hidden=0|1` now lists ANY directory the server process can read, not only `$HOME`/`/tmp`. Without `path` it lists `$HOME`; the path must be absolute and symlink-resolved; directories only, names only, sorted, hidden only with `hidden=1`, at most 1000 entries with `truncated` only when true. Sensitive directories are still refused for the directory itself (and everything below) with `403 {"error":{"code":"forbidden","message":"path is not allowed"}}`: `$HOME/.ssh`, `$HOME/.gnupg`, `$HOME/.aws`, `$HOME/.azure`, `$HOME/.kube`, `$HOME/.docker`, `$HOME/.password-store`, `$HOME/.local/share/keyrings`, the Konsolai secrets directory, `$HOME/.mozilla`, `$HOME/.config/google-chrome`, `$HOME/.config/chromium`, `$HOME/.config/BraveSoftware`, and every `safety.extra_read_deny` prefix. A parent listing may show such a name; selecting it is refused. The same 400 invalid/missing/not-a-directory responses stay.
- As shipped, `/` is refused EXACTLY as a workspace (not "and everything below it", since every path is below "/"); every other system root listed below is refused together with its descendants. `POST /api/fs/mkdir` is unchanged: its parent must still be inside `$HOME` or `/tmp`. A path that is both system and sensitive reports the sensitive message (protected wins). A missing/empty `path` is `400 "invalid path"` (it does not default to `$HOME`).
- `GET /api/fs/workspace?path=<abs>` checks whether a folder may be OPENED as a workspace and returns `200 {"path":"<resolved>","allowed":true}` when it is safe, or `403 {"error":{"code":"forbidden","message":"<plain reason>"}}` when it is not. A workspace must be an existing, symlink-resolved, writable directory that is NOT one of these roots or anything below them: `/`, `/etc`, `/usr`, `/bin`, `/sbin`, `/lib`, `/lib32`, `/lib64`, `/boot`, `/dev`, `/proc`, `/sys`, `/run`, `/var`, `/root`, `/opt`, `/srv`, and every sensitive directory listed above. The message names the reason in plain words (for example `That folder is a system location; the agent could not safely write there. Pick a folder under your home or a project directory.`), never a path list or internals.
- `POST /api/turns` with `workspace` uses the same workspace rule (`403` with the plain reason) and keeps the existing session-cwd mismatch `400 "workspace does not match the session"`. Browsing and validation are GET-only; opening is a human action with key + Origin; no model-facing tool.

Approval mode (F8):
- No route change. The web-only `interaction.NewApprovalModePolicy` used by the page auto-answers EVERY question kind when the session mode is `all_safe` EXCEPT `sensitive_write`, `run_written_file`, `host_command`, `keep_files`, `check_running`, `remote_confirm` and `mcp_private`, which always reach the user (the never-auto rule stays in interaction.Policy only). This includes `outside_plan`, `confirm_action`, plan approvals and command questions. The selector/tooltip text states exactly this.

Deeper trajectory (F9):
- Migration `0014_trajectory_detail.sql` (additive) creates `llm_calls (id bigserial PRIMARY KEY, session_id uuid NOT NULL REFERENCES sessions(id) ON DELETE CASCADE, seq integer NOT NULL, turn integer NOT NULL DEFAULT 0, step integer NOT NULL DEFAULT 0, model text NOT NULL DEFAULT '', started_at timestamptz NOT NULL, duration_ms bigint NOT NULL DEFAULT 0, first_token_ms bigint, generation_ms bigint, prompt_tokens integer, completion_tokens integer, reasoning_tokens integer, reasoning_text text NOT NULL DEFAULT '', tool_calls jsonb, created_at timestamptz NOT NULL DEFAULT now())` with `llm_calls (session_id, seq)` unique; in-memory store mirrors it. Migration `0019_llm_call_rate_limits.sql` (v0.8.1, additive) adds `rate_limits jsonb NULL` with no default: the call's 429 waits as `[{"attempt","retry_after_s","waited_ms"}]`, NULL when there was none or the row is older. The trajectory route returns them as `rate_limits` on the call's ASSISTANT event and their sum as `timing.rate_limit_wait_ms`; both keys are absent for a NULL row.
- `GET /api/sessions/{id}/trajectory` keeps its shape and extends every event object with: `turn` (1-based turn number), `step` (1-based model/tool step within the turn), `schema` (`""` for non-tool, the tool name otherwise), `result_preview` (one line, already-capped), `timing` (`null` or `{"started_at":"RFC3339","duration_ms":N,"first_token_ms":N|null,"generation_ms":N|null,"throughput_tps":N|null}`), `tokens` (`null` or `{"prompt":N|null,"completion":N|null,"reasoning":N|null}`), `reasoning` (the provider-returned reasoning text the core already keeps, `null` otherwise), `tool_calls` (`null` or the event's tool-call blocks with `id`,`name`,`arguments`). Fields not recorded are `null`; nothing is invented.
- New versioned SSE event kind `model_call`: `{"version":1,"type":"model_call","data":{"model":"…","started_at":"RFC3339","duration_ms":N,"first_token_ms":N|null,"generation_ms":N|null,"prompt_tokens":N|null,"completion_tokens":N|null,"reasoning_tokens":N|null,"reasoning":"…or empty","tool_calls":[{"id","name","arguments"}],"rate_limits":[{"attempt":N,"retry_after_s":N,"waited_ms":N}]}}`, emitted after each model call; `rate_limits` (v0.8.1) lists the 429 waits spent before the call answered and is absent when there was none, and `duration_ms` never includes them; the terminal/headless sinks ignore it (bytes unchanged). Per-tool timing/args/results are already in `tool_started`/`tool_finished` and the stored actions; the page's tool detail tabs read them from the trajectory response.
- Terminal bytes and frozen recordings stay unchanged (the new kind is opt-in/ignored, and storage additions are additive).

Attention signals and favicon (F11):
- `GET /favicon.ico` now serves a real icon (`200`, `image/svg+xml`, same-origin) instead of `204`; the CSP `img-src` allows exactly `'self'` and `data:`. No new API for the ding/badge: the page derives the favicon badge, the tab title prefix and the sidebar marker from its current turn/question state, and stores the ding on/off switch in the page's own settings storage (no config key, no server route).

Turn end summary (F12):
- No new route; the page renders the agent's stored finish summary in full (markdown, never truncated with an ellipsis) as the final message and builds a "Turn summary" card from the stored turn data (file changes with counts and Changes links, actions with exit codes, visible test results, turn stats for duration/tokens). The synthetic stored finish tool reply with content `not executed: turn ended` is not rendered as a row anymore; real finish replies and the finish summary are. Answered question cards and the collapsed approved plan keep their place in the event order.

Privacy (C1, G2): no route change. The remote-model confirmation and the private-MCP consent are never auto-answered by approve-all memory, `--yes`/`/yes`, the one-shot approve-all predicate or `all_safe`; they are only approved by an explicit `y` answer, the configured privacy setting, or (for the remote model only) the process-scoped `--allow-remote` entry flag; `privacy.allow_remote: false` still wins over that flag; a non-interactive run refuses otherwise, and a decline is remembered per process, on the page per session.
Shell process groups (F14): no route change; one behaviour fix (documented in `docs/safety.md`): a `run_shell` call's process group is terminated when the call ends, the turn ends or is cancelled, so background children do not survive.
Version wording (C2): the unreleased web work ships as v0.7.0; public docs/CHANGELOG/AGENTS and page strings say v0.7.0 (or no version).

## Sub-agents (v0.8.0)

All additive: a page that ignores the new fields and frames keeps working, and in a turn without sub-agents none of them appear except `started_at` on the frames listed below.

Frames. A sub-agent is one child turn of the main agent, started by the main agent's `scout` tool call. It opens with `agent_started` and closes with exactly one `agent_ended`:
```
event: agent_started
data: {"version":1,"type":"agent_started","data":{"agent":"a1","call_id":"…","task":"…","model":"…","started_at":"RFC3339"}}
event: agent_ended
data: {"version":1,"type":"agent_ended","data":{"agent":"a1","status":"done|partial|failed|stopped","summary":"…","error":"…","tokens_in":0,"tokens_out":0,"duration_ms":0}}
```
`agent` matches `^a[0-9]{1,4}$` and is unique within its turn: the numbers start at `a1` again in each turn. The routes that take an agent of a finished turn mean the newest run with that id; `call_id` is the main agent's `scout` call. `partial` means the token budget, the step limit or a stop cut the sub-agent short and `summary` is marked as such; `error` is set only on `failed`. The sub-agent's own `model_call`, `tool_started`, `tool_output`, `tool_finished` and `tool_rejected` frames carry the same `agent` field; a frame without `agent` belongs to the main agent. The server keys live tool rows by agent and call id, so two agents that reuse a call id never share a row. A sub-agent never emits a `question` frame: it has only read tools and runs under the parent's guard, a call to any other tool fails as an unknown tool, and an action that would need a question is refused and shows as a `tool_rejected` frame. Changing the session approval mode while a sub-agent runs does not change that sub-agent. Child frames pass through the same trace redaction as the main agent's.

Frame fields. `tool_started` adds `arguments`, the raw tool-call arguments capped at 4096 bytes on a UTF-8 boundary. The plan of `plan_shown` has `later`, those of its `files` that run code later, so that each asks again, and `sealed`, which is `true` when commands run in the sandbox; both are absent when there is nothing to say. `started_at` (server time, RFC3339 with nanoseconds) is added to `tool_started`, `tool_rejected`, `plan_shown`, `text_delta`, `question` and `turn_ended`. A `running_tools` entry of `GET /api/turns/active` adds `agent` for a sub-agent's tool.

`POST /api/turns/{id}/agents/{agent}/cancel` → `204` when that sub-agent was running and is now stopping; the main agent and the other sub-agents go on, and the stopped sub-agent ends with `agent_ended` status `stopped`. `404 {"error":{"code":"not_found","message":"turn not found"|"agent not running"|"agent not found"}}` for an unknown or finished turn, a sub-agent that is not running, or a malformed agent id; any other method answers `405`. `POST /api/turns/{id}/cancel` still stops the whole turn, sub-agents included.

Session detail. `GET /api/sessions/{id}` adds `agent_runs` when the session has stored sub-agents (the key is absent otherwise):
```json
"agent_runs": [{"agent": "a1", "call_id": "…", "turn": 1, "task": "…", "status": "done", "model": "…",
  "tokens_in": 0, "tokens_out": 0, "started_at": "RFC3339", "ended_at": "RFC3339", "duration_ms": 0,
  "summary": "…", "error": "…",
  "steps": [{"call_id": "…", "tool": "search", "target": "…", "path": "…", "arguments": "…", "ok": true, "result_preview": "…"}],
  "transcript": [{"role": "user", "content": "…"}, {"role": "assistant", "content": "…",
    "tool_calls": [{"id": "…", "type": "function", "function": {"name": "read_file", "arguments": "…"}}]},
    {"role": "tool", "content": "…", "tool_call_id": "…"}]}]
```
`ended_at` and `duration_ms` are `null` while unknown; `error` is omitted when empty. `steps` are built from the stored sub-agent transcript with the same target and path rules as live rows, so a reloaded page shows the same Details rows and Trajectory lanes as the live turn.
`transcript` (additive, v0.9.0) is the stored masked `llm.Message` array of the sub-agent run, so a reloaded page rebuilds the same v0.8.3 Work rows (tool calls, tool results, narration and command blocks) the live turn showed; it is omitted when the run stored no transcript. The block is masked again on the way out and bounded with the session-detail caps: at most the newest 200 messages, 8 KiB per message body, 4 KiB per tool-call arguments, and the whole block at most 256 KiB (the oldest messages are dropped beyond that, the newest message is always kept). The stored row is not changed. Sub-agent runs are stored in the `agent_runs` table (migration `0018_agent_runs.sql`), one row per sub-agent, linked to the session and turn. They never appear in `messages`, `actions`, `turns` or `turn_stats`, are not resumed and are not touched by `/undo`; the main agent's `scout` call is an ordinary action. Deleting or clearing a session deletes its sub-agent runs, and regenerating a turn deletes the sub-agent runs of that turn and later ones.

Commands. `/agents` is a Data command: it lists the sub-agents of the running turn, or of the latest turn of the most recent session when none runs, with status, tokens, time and task.

## Agent names (v0.9.0)

Additive. `agent_started` and `agent_ended` carry `name`, the sub-agent's readable name, omitted when empty (the main agent never has one):
```
data: {"version":1,"type":"agent_started","data":{"agent":"a1","name":"config-loader-reads","call_id":"…","task":"…","model":"…","started_at":"RFC3339"}}
```
The default name comes from the task: its first two or three telling words, lowercased and joined with `-` (at most 32 bytes), made unique in the session with `-2`, `-3`; a task with fewer than two such words gets the id (`a3`). The task is masked before the name is made, and `name` passes through the live masking like the other free-text fields. `agent_ended` carries the name at the time the sub-agent ends, so a rename while it runs shows there. The id stays the key everywhere: frames, `agent_runs`, the stop route and the rename route. Since migration 0021 a finished sub-agent's name (masked) and effort are stored with its run, and the session detail's `agent_runs` entries carry `name` and `effort` (omitted when empty, as on rows stored before).

`POST /api/turns/{id}/agents/{agent}/rename` with body `{"name": "…"}` → `200 {"agent": "a1", "name": "config-reader"}`, the name as stored (slugged). `400 {"error":{"code":"bad_request","message":"…"}}` for a bad body or a refused name (empty after slugging, shaped like another sub-agent's id, or taken by another sub-agent of the session). `404 {"error":{"code":"not_found","message":"turn not found"|"agent not found"}}` for an unknown or finished turn, a malformed agent id, or an id the session never started; any other method answers `405`. The route needs the turn to be running; the page shows the returned name and no frame is sent.

## Agents panel (v0.9.0)

Additive; in a turn without sub-agents nothing here appears.

Agent frames are forwarded. Every frame a sub-agent produces that the page needs reaches it tagged with `agent`: `model_call`, `tool_started`, `tool_output`, `tool_finished`, `tool_rejected` and, new for sub-agents, `reasoning_delta`. The reasoning text is masked as a stream where the sub-agent's loop builds it, like the main agent's. The page feeds each agent's frames to that agent's row (live tokens from `model_call`, current step from `tool_started`'s `description`) and to its own view; none of them reach the main agent's rows, step counter or reasoning.

`agent_started` and the entries of `agent_runs` have `why`, the reason for sub-agents in this turn: `On`, or `Auto: this project has more than 100,000 tokens of code` (a smaller number for a model with a small window). It is omitted when unknown, as on runs stored before.

`agent_started` adds `effort` (`low`, `medium` or `max`), omitted when unknown, masked like the other free-text fields:
```
data: {"version":1,"type":"agent_started","data":{"agent":"a1","name":"repo-scan","call_id":"…","task":"…","model":"…","effort":"max","started_at":"RFC3339"}}
```

Rename. `POST /api/turns/{id}/agents/{agent}/rename` (see Agent names above) is what the panel's inline edit calls; the stop route is unchanged.

Model calls. A sub-agent's completed model calls are stored in `llm_calls` with `agent` set to its id (migration `0021_agent_tasks.sql` adds the nullable column; the main agent's rows keep it NULL). Their `turn` is the main agent's turn and their `step` counts that agent's calls. `GET /api/sessions/{id}/trajectory` never joins them to the main agent's steps: each is its own `ASSISTANT` event with `"agent":"a1"`, followed by one `TOOL` event per tool call it made (id `c<seq>t<n>`, `agent` set, `result` from the sub-agent's masked transcript), placed after the main agent's events of the same turn. The main agent's events have no `agent` key, so older pages see no change.
