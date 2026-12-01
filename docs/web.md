# Web UI

`konsolai web [--port N] [--no-open]` serves a local web UI over the same core the terminal uses. The server binds `127.0.0.1` only: `--port` picks the port, otherwise the OS assigns a free one. It prints one URL carrying a random 256-bit token; unless `--no-open` is given, it also tries to open that URL in the browser.

Opening the token URL exchanges it for an `HttpOnly`, `SameSite=Strict` cookie and redirects to the clean `/` URL. The API contract is [docs/web-api.md](web-api.md).

## What the page shows

- The sidebar groups sessions by project, with the title, status and age of each session, a search box that filters on the title and first message, a New session button, and the working directory, version, session count, history state and model list in its footer. The session count reads `1 session` or `N sessions`. A session can be renamed in place and deleted from the sidebar; a history menu clears the project's or all stored history.
- The top bar shows the current session title and status (`running` while a turn is active), the model chips (each model's label — its id, or the configured model name when it has no id — its role when that differs, the remote marker and a status dot), the event-stream state, the Chat | Changes | Trajectory tabs and Stop while a turn is active.
- Chat shows the user and assistant messages, the streamed answer text, the collapsible Activity group with one line per tool call (in-plan and rejected markers included), plan cards with the plan's steps, files, commands and MCP tools, and question cards. An assistant message that only called tools renders as compact one-line tool rows instead of an empty assistant bubble. Fenced code blocks are highlighted on the server, carry a copy button and collapse when long; a long tool output collapses until it is opened.
- Changes lists the files the selected session wrote or edited with the total added and removed lines; each file starts collapsed with its own counts and opens into the highlighted unified diff, which says so when the server capped it.
- Trajectory shows the events of the selected session on an SVG timeline with input, model and tools lanes, an event list, and an inspector with summary, detail and result tabs. While a turn runs it updates as the turn's frames arrive, with a `live` badge and running durations, so the timeline needs no manual refresh.
- The composer has the message box, the `/` command palette, a model select (configured model names from the bootstrap list), an approval-mode select (`ask` or `all_safe`, applied to the next turn) and Send, which becomes Stop for as long as a turn is active; Enter sends and Shift+Enter inserts a newline. The footer shows the turn stats (steps, tokens, the model that served the turn and tool time), the last turn's exit code with the reason for a failed or aborted turn, and whether history is saved.
- The page is keyboard-operable: every action has a focusable control and an accessible name, Escape closes the palette, dialogs and overlays, and focus returns to the control that opened them. A render error shows an error card with the message and a Reload button instead of a blank page: the shell and each view are wrapped separately, so a broken view does not take the rest of the page down.

The Go server does the work: the agent loop, plan gate, safety rules, memory and MCP are the same code the terminal runs. The browser renders events and returns answers. The build is embedded in the Go binary, so building or installing the CLI needs no Node.

## Commands from the page

The composer's `/` palette lists every command in registry order with its summary and argument usage. A Data-class command (for example `/status`, `/history`, `/facts`, `/diff` and `/models`) runs from the page and its result appears as a card in the chat; Interactive and Terminal-only commands are marked as not runnable and stay in the terminal. A command runs only while no turn is active, its output is not printed to the server terminal, and a question the command asks is auto-refused because the page path is non-interactive. `/history` is a Data-class command, but its destructive `delete`/`clear` forms are terminal-intent: asking for them from the page performs nothing, so history is changed through the page's own dialogs or the terminal. The page never runs a shell command, a tool or a model request through this path.

## History actions

A session title is renamed inline: control characters are stripped, the title is trimmed, and it must be 1–120 characters. Deleting a session asks for a plain confirmation that states the session's messages, actions, file changes and turn statistics are deleted and remembered facts are kept; only that session's rows are removed and a session that owns the running turn cannot be deleted (stop the turn first). Clearing history asks for a scope (This project or All sessions) and requires the exact phrase the dialog prints — `clear project history` or `clear all history`, case-sensitive — with an "Also delete remembered facts" checkbox that is off by default, so the facts stay unless it is checked. The project scope means this project's sessions (the git root's project when inside a repository, else sessions in the server's working directory); the all scope is every session of the configured profile, so other profiles are untouched, and a clear is refused while a turn is active in the process. The clear dialog's scopes, phrases, default and facts rule come from a metadata request that never deletes. The same actions exist in the terminal through `/history delete <n>` (a shared confirmation question; a reject exits 3) and `/history clear --project|--all [--facts]` (the same shared confirmation, then the counts; a reject exits 3 and bad usage exits 2). The model has no tool that deletes, renames or clears sessions or facts: only the page and the terminal user can.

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

- The server binds `127.0.0.1` only and rejects a request whose `Host` is not `127.0.0.1:<port>` or `localhost:<port>`, and every `Origin`, when present, must be `http://` on one of those two hosts; a mismatch gets `403` before any handler runs. Every non-GET/HEAD request must also send that loopback `Origin` — the browser does — and a state-changing request without it is refused with `403` and does nothing, so a cross-site form post cannot rename, delete or clear through the cookie. The cookie is checked first, so a request with neither cookie nor `Origin` still gets `401`. No CORS headers are sent. The active-turn, history and command routes pass the same checks, so a page can only see and change the server it is talking to; a turn running in another web process on the same database is not visible here.
- The first and only token exchange compares the random token in constant time, sets an `HttpOnly`, `SameSite=Strict` cookie and redirects to `/`. API, SSE and asset requests without the cookie get `401`; the token URL is the only cookie-less route.
- Every response carries a strict `Content-Security-Policy` (`default-src 'none'`, same-origin scripts and styles, same-origin or data images, `frame-ancestors 'none'`) plus `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer` and `Cache-Control: no-store`, including error responses and the favicon route. The page loads no remote scripts, styles, fonts or images.
- Markdown is rendered on the server with raw HTML omitted and unsafe link schemes stripped, so the browser never parses model-controlled HTML.
- Request bodies are capped at 1 MiB, asset paths stay under the embedded build, and a path containing `..` is refused.
- The API returns no secrets: no environment values, no secrets file content, no raw configuration and no MCP command lines.
- Destructive history actions are POST or DELETE routes only, never GET, and are never reachable by a model tool. The page's command palette runs only the Data-class commands, never a shell command, a tool or a model request.

## Sessions and history

With a reachable `database.url`, the web server reads and writes sessions through the Postgres-backed session service, so the sidebar, Chat and Trajectory show stored history and a restart keeps it. Without a database URL the server uses the in-memory backend: sessions live for the process only and the page reports history not saved. Memory and RAG are off in that mode.

A session detail is paged: the first request returns the newest 200 messages (a `limit` up to 500 picks a larger page) and older pages load by sending `next_cursor` back as `before` while `has_more` says one exists, so a long session opens quickly; the messages inside one page stay in reading order. A stored tool output is capped at 8 KiB and marked as truncated, with the full size reported; a file diff is capped at 64 KiB the same way. The caps apply to the API response only, so the stored rows keep the full output.

Every session records its owner (host, pid and a process start marker) while a turn runs. On startup the REPL, a one-shot run and `konsolai web` close abandoned `active` sessions as `aborted`: a session whose owner is dead on this host, or whose owner is unknown and last active more than 24 h ago. They examine at most 500 candidates with a 5 s bound, print `konsolai: closed N session(s) left active by a dead process` when they closed any, and never touch a session owned by another live process. Two web servers can therefore share one database without closing each other's running sessions; the page shows an abandoned session as aborted after the restart.

## Stopping

Ctrl+C shuts the server down cleanly: the active turn is cancelled the same way Stop cancels it, its pending questions are released, the listener closes and the command exits 0. A second Ctrl+C exits immediately with 130. `--no-open` only skips the browser launch; the printed URL still works.
