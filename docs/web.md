# Web UI

`konsolai web [--port N] [--no-open]` serves a local web UI over the same core the terminal uses. The server binds `127.0.0.1` only: `--port` picks the port, otherwise the OS assigns a free one. It prints one URL carrying a random 256-bit token; unless `--no-open` is given, it also tries to open that URL in the browser.

Opening the token URL exchanges it for an `HttpOnly`, `SameSite=Strict` cookie and redirects to the clean `/` URL. The API contract is [docs/web-api.md](web-api.md).

## What the page shows

- The sidebar groups sessions by project, with the title, status and age of each session, a search box that filters on the title and first message, a New session button, and the working directory, version, session count, history state and model list in its footer. The session count reads `1 session` or `N sessions`.
- The top bar shows the current session title and status (`running` while a turn is active), the model chips (each model's label — its id, or the configured model name when it has no id — its role when that differs, the remote marker and a status dot), the event-stream state, the Chat | Trajectory tabs and Stop while a turn is active.
- Chat shows the user and assistant messages, the streamed answer text, the collapsible Activity group with one line per tool call (in-plan and rejected markers included), plan cards with the plan's steps, files, commands and MCP tools, and question cards. An assistant message that only called tools renders as compact one-line tool rows instead of an empty assistant bubble.
- Trajectory shows the events of the selected session on an SVG timeline with input, model and tools lanes, an event list, and an inspector with summary, detail and result tabs. While a turn runs it updates as the turn's frames arrive, with a `live` badge and running durations, so the timeline needs no manual refresh.
- The composer has the message box, the `/` command palette, a model select (configured model names from the bootstrap list), an approval-mode select (`ask` or `all_safe`, applied to the next turn) and Send, which becomes Stop for as long as a turn is active; Enter sends and Shift+Enter inserts a newline. The footer shows the turn stats (steps, tokens, the model that served the turn and tool time), the last turn's exit code with the reason for a failed or aborted turn, and whether history is saved.
- A render error shows an error card with the message and a Reload button instead of a blank page: the shell and each view are wrapped separately, so a broken view does not take the rest of the page down.

The Go server does the work: the agent loop, plan gate, safety rules, memory and MCP are the same code the terminal runs. The browser renders events and returns answers. The build is embedded in the Go binary, so building or installing the CLI needs no Node.

## Turns

A turn starts with `POST /api/turns` and runs on the shared core runner. The page reads it from `GET /events` as SSE frames and renders the activity, plan and answer as they arrive; the stream ends with exactly one `turn_ended` frame and a final `stream_closed` frame carrying the exit code and its status (`finished`, `aborted`, `refused` or `failed`). A failed or aborted turn carries a sanitized reason in `turn_ended`, and the page shows it next to the exit code and in a notice. Reconnecting with `Last-Event-ID` resumes after the last frame the page saw; the server sends a `: keepalive` comment every 20 s and flushes it, so a silent model call or a long tool run does not close the stream, and the ring is replayed to each reader so a slow page drops no frame.

Only one turn is active per process: a second start returns `409` with the busy error. When that happens the page shows a banner whose actions stop the running turn or show it (select its session and reattach), plus Dismiss. Listing sessions and loading a trajectory keep working while a turn runs.

Stop cancels the turn like Ctrl+C: it releases a pending question, ends the stream as aborted and frees the slot for the next turn. Stop is in the top bar and in the composer for as long as a turn is active, including after a reload or in a new tab. `POST /api/turns/active/cancel` stops whatever turn is running in the process and answers `204` even when the process is already idle, so the page's Stop never has to race a turn id; `POST /api/turns/{id}/cancel` stops one named turn.

The page finds a turn that outlived it through `GET /api/turns/active`: `204 No Content` means idle and the page shows Send, otherwise the answer carries the turn and session ids, the intent, the pending question and the last event id. The bootstrap and a session's detail carry the same active-turn row (`null` when idle; the detail names it when that session owns the turn). The page asks on load and while it is visible, and again when the window regains focus, so a turn running in another tab is visible here too. On load, reload or in a new tab it selects the running turn's session, replays the stream from the start with `GET /events?turn=<id>` and shows Stop; a pending question is part of that replay, so its card comes back and an answer reaches the running turn. A turn the page never saw start is therefore visible, answerable and stoppable.

`session_id` in the turn request selects the stored session: absent starts a new session, a stored id continues that session, and an unknown id returns `404` without starting anything. The web path never resumes an older session by cwd or idle time.

## Questions and approvals

Questions arrive on the stream as `question` frames in the same versioned envelope as every other frame, carrying the kind, title, detail, choices and default. A card renders exactly the choices the core offers, and `POST /api/turns/{id}/answer` sends the chosen decision. A malformed body or a choice the question did not offer is refused and leaves the question pending; an answer for a turn that is not active is refused too. The answered card collapses to a one-line summary.

The plan, outside-plan, code-running write, run-after-write, remote-model and MCP private-server questions are the same core questions the terminal asks. Two kinds are never auto-answered:

- the code-running write question (build and task files, hooks, CI configs, root `scripts/`, sensitive `package.json` fields and `safety.extra_sensitive_paths`), and
- the run of a file written or edited earlier in the same turn.

`all_safe` approval mode and an earlier approve-all answer never cover these two: the page always shows the card. The code-running write card offers approve, reject and quit and prints a numbered preview.

The remote-model confirmation is routed to the page: the first remote call in a process shows the host and what leaves the machine, and the answer holds for the rest of the process. `privacy.allow_remote: false` refuses before any question. The private MCP server confirmation is routed to the page the same way.

The composer's model select sends one configured model name from the bootstrap list, and a turn without a chosen model uses the configured main role. The chosen model serves the whole turn on its own endpoint and key; if it is remote, the remote-model confirmation asks the page once per process. The approval select sends `ask` or `all_safe` for the next turn, overriding the configured `agent.approve` default. Neither choice widens the never-auto questions above: a code-running write and a run of a file written earlier in the turn always show their card, and `all_safe` never covers them.

## Security model

- The server binds `127.0.0.1` only and rejects a request whose `Host` is not `127.0.0.1:<port>` or `localhost:<port>`. An `Origin`, when present, must be `http://` on one of those two hosts. No CORS headers are sent, and a mismatch gets `403`. The active-turn lookup, the replayed stream and both cancel routes pass the same checks, so a page can only see and stop the turn of the server it is talking to.
- The first visit compares the random token in constant time, sets an `HttpOnly`, `SameSite=Strict` cookie and redirects to `/`. API, SSE and asset requests without the cookie get `401`.
- Every response carries a strict `Content-Security-Policy` (`default-src 'none'`, same-origin scripts and styles, same-origin or data images) plus `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer` and `Cache-Control: no-store`. The page loads no remote scripts, styles, fonts or images.
- Markdown is rendered on the server with raw HTML omitted and unsafe link schemes stripped, so the browser never parses model-controlled HTML.
- Request bodies are capped at 1 MiB, asset paths stay under the embedded build, and a path containing `..` is refused.
- The API returns no secrets: no environment values, no secrets file content, no raw configuration and no MCP command lines.

## Sessions and history

With a reachable `database.url`, the web server reads and writes sessions through the Postgres-backed session service, so the sidebar, Chat and Trajectory show stored history and a restart keeps it. Without a database URL the server uses the in-memory backend: sessions live for the process only and the page reports history not saved. Memory and RAG are off in that mode.

## Stopping

Ctrl+C shuts the server down cleanly: the active turn is cancelled the same way Stop cancels it, its pending questions are released, the listener closes and the command exits 0. A second Ctrl+C exits immediately with 130. `--no-open` only skips the browser launch; the printed URL still works.
