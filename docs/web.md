# Web UI

`konsolai web [--port N] [--no-open] [--max-turns N]` serves a local web UI over the same core the terminal uses. The server binds `127.0.0.1` only: `--port` picks the port, otherwise the OS assigns a free one; `--no-open` only skips the browser launch; `--max-turns` caps how many turns may be active in the process at once (default 4). It prints one URL carrying a random 256-bit token.

Opening the token URL exchanges it for an `HttpOnly`, `SameSite=Strict` cookie and redirects to the clean `/` URL. The API contract is [docs/web-api.md](web-api.md).

## What the page shows

The page shows each fact once (R7): the selected model only in the composer selector and the model chips; the top bar only the session title, its status (`running`/`waiting for you`, or nothing when idle), the Chat | Trajectory | Changes tabs, the running indicator, the details-panel toggle, a New session button and Stop; the event-stream state only while reconnecting or offline; the "history not saved" warning only when history is not saved; the version only in Settings → About. The sidebar footer keeps only New session, Open folder…, the Running section and the Settings gear.

- The sidebar groups sessions by workspace/project with the title, status and age of each session, a search box, a New session button, the collapsible Running section with one row per running turn (phase, workspace, model, elapsed and its own Stop), and Open folder…/Settings in the footer. A running session's row says `running` even before the turn stores its first message. New session stays enabled while other turns run: it only changes what the page is looking at.
- The top bar shows the current session's title and status, the tabs, the running indicator (the running turns with their Stop), the details-panel toggle, New session and Stop for the selected session's turn. The composer has the message box, the `/` command palette, the model selector (name, status dot, remote marker), the Ask / Don't ask approval selector, and Send or Stop.
- The right details panel (R4/R13) shows the approved plan with live progress (each file and command marked done or current) and the Running section. On narrow windows it slides over the chat.
- Chat is chronological (R4): user and assistant messages in the order the conversation happened, a collapsed one-line "plan approved" row instead of the whole plan repeated, question cards, the streamed answer text and tool lines. Activity is a collapsible group with one line per tool call (in-plan, rejected and running markers included); clicking a running tool line opens its live output in the details panel. After a turn that changed files the group links to Changes.
- While a question is pending the top bar says "waiting for you" and the matching activity line says "waiting for your answer". Only a plan approval is tagged "Plan approval"; a per-action confirmation is "Confirm action"; outside-plan, code-running-write and run-written-file keep their own tags. An answer clears only the card it answered, so a second question the core asks immediately after stays visible; a page that missed a question frame self-heals after 5 s through the active-turn snapshot.
- Live progress (R13): a running turn shows the model phase (`waiting for the first token`, `thinking`, `streaming · N tokens` when known), each running tool with its live stdout/stderr and a `output truncated` marker after 256 KiB, and the elapsed time of the turn and of each tool. A turn that waits for an answer reads "waiting for your answer". The Running section and the top-bar indicator keep every running turn of the process, with its own Stop.
- Chat shows only the selected session's live turn; other sessions' turns keep running in the background and stay visible in the Running section.
- A stored user bubble always shows exactly what the user typed; internal reminders appear as a small muted note and are not counted as messages or used for titles. A `finish` call renders as the turn summary line, never as a tool row. Clearing history also removes the local last-session copy the terminal keeps.
- Fenced code is highlighted on the server and carries a Copy button that reports Copied or Copy failed; long un-capped code and tool output start collapsed behind Show more, and server-capped output shows its truncation marker and size instead of collapsing again. A Load older messages button pages the session detail.
- Changes (R6) lists the files the selected session wrote or edited with the changed-file count and total added/removed lines. During a turn it updates live: each file arrives as it is written, with its `new`, `truncated` and `no diff` badges, the cwd-relative path, and the highlighted unified diff when expanded. The Activity group's View changes opens it.
- Trajectory shows the session's events on a timeline with input, model and tools lanes, the event list and an inspector; while a turn runs it follows the frames live with a `live` badge and running durations.
- The page is keyboard-operable: a skip link, accessible names on icon actions, arrow keys on tabs and the palette, and labelled dialogs that trap Tab, close on Escape and return focus to the control that opened them. A render error shows an error card with a Reload button instead of a blank page.
- The rotate icon marks regenerate controls (R1). Regenerating is never a check mark action: the answer's Regenerate control and the regenerate dialog use the rotating-arrow icon.

The Go server does the work: the agent loop, plan gate, safety rules, memory and MCP are the same code the terminal runs. The browser renders the typed event stream and returns answers.

## Several turns at once (R8)

The process runs up to `--max-turns` turns at the same time (default 4), and one turn per session. Starting a turn in a session that already runs one is refused with `409` (`a turn is running in this session; stop it first`); starting above the process cap is refused with `429` (`too many turns are running in this process (max N); stop one first`) and `Retry-After: 1`. The page shows a banner for each refusal: the 409 banner offers to stop the running turn or show it, and the 429 banner says to stop a turn first. Open folder… and session selection stay usable while turns run; opening another workspace while a turn runs there shows "Another turn is running in this folder", and deleting/clearing a workspace's history is refused while its turn runs (`409`). Each turn has its own runner state; Stop in a running row stops only that turn, and `POST /api/turns/active/cancel` (the top-bar Stop) stops every turn in this process.

## Regenerate (R2)

The last answer can be regenerated without retyping the prompt: Regenerate deletes every stored assistant/tool message, action, file change and turn-statistics row after the last user message, keeps that user message, and runs a new turn from it — no new user message is added. When the replaced answer changed files, the page first asks "The last answer changed N file(s)." with `[Undo them and regenerate] [Regenerate and keep the files] [Cancel]`; undo restores those files before the new turn starts and never happens silently, and Cancel restores the previous answer. Regenerate is disabled while the session's turn runs and reports `404`/`409`/`429`/`400` from the server as banners. Regenerated answers keep the same session, project and approval mode.

## Approval mode (R3)

The composer selector shows Ask / Don't ask for the selected session (`ask` / `all_safe` in the API). The choice applies to that session's next turn and is stored on the session; answering "Yes for all" on a plan or ordinary confirmation also sets the session to Don't ask. Don't ask never covers the code-running write, a run of a file written earlier in the turn, or the remote-model confirmation: those questions always appear. Its tooltip says "Don't ask never covers code-running writes, written-file runs or remote confirmations".

## Workspaces (R5)

Open folder… lists recent workspaces (the recent distinct session working directories of the configured profile plus the server's own directory, newest first, each with its sessions) and browses directories through the confined file browser: directories only, no sizes or contents, hidden entries only on request, at most 1000 entries. A new folder can be created from the picker; an existing name is refused rather than overwritten. Only paths inside `$HOME` or `/tmp` are listed, symlinks are resolved first, and sensitive directories (SSH/GPG/cloud keys, password stores, browser profiles, the Konsolai secrets directory and every `safety.extra_read_deny` pattern) are refused for themselves and everything below them. A new session starts in the chosen workspace; the turn's safety root is that folder's repository root, exactly like the terminal started there. A chosen workspace must be an existing absolute directory.

## Settings and themes (R9, R11)

Settings edits the configuration the terminal would edit: every scalar key in its section with the effective value, its default, type, source (default, file, profile, environment, flag), description, restart flag and limits, and only writable keys are editable (a secret key shows only whether it is set; environment/flag values say who set them). Model entries can be added, edited and deleted, roles assigned, and a model probed for status; API keys are written through the secrets route and are never displayed. Profile selection and About (version, config path, state path, secrets path, whether a database URL is set) live here. A write that needs a restart reports `restart_needed` instead of blocking. Themes are the six terminal palettes (Amber, Glacier, Nebula, Jade, Rose, Mono) plus the appearance mode (Auto/Dark/Light); changing either applies instantly, and the terminal palette definitions are the source of truth.

## Commands from the page

Typing `/` opens the palette with every command in registry order, showing name, argument usage and summary. A Data-class command (`/status`, `/history`, `/facts`, `/diff`, …) runs only while no turn is active; its result appears as a card above the composer with a running/done/failed badge and a Dismiss action, and any question it asks is auto-refused, so no command has a side effect. Interactive and Terminal-only commands are marked `terminal only` and disabled; an unknown name says so. The page never runs a shell command, a tool or a model request through this path.

## History actions

A session title is renamed inline from its row (control characters stripped, trimmed, 1–120 characters; Escape cancels). Deleting a session asks for confirmation, says its messages, actions, file changes and turn statistics go and remembered facts are kept, and is refused while that session's turn runs. Clear history covers This project and All sessions, requires typing the server's exact phrase (`clear project history` / `clear all history`) and keeps remembered facts unless `Also delete remembered facts` is checked; it is refused while a turn is active. The same actions exist in the terminal as `/history delete <n>` and `/history clear --project|--all [--facts]`; the model has no tool that deletes, renames or clears history.

## Turns

A turn starts with `POST /api/turns`; the page reads it as SSE frames and renders it live. The stream ends with exactly one `turn_ended` (with a sanitized reason for a failed or aborted turn) and a final `stream_closed`; keepalive comments are flushed every 20 s and a slow reader loses no frame because the ring is replayed. Reconnecting with `Last-Event-ID` resumes after the last seen frame. A reload or a new tab finds the running turn through `GET /api/turns/active`, selects its session, replays its stream (a pending question included once) and keeps Stop visible. The page never uses a workspace or idle time to resume an older session: a `session_id` continues exactly that session.

Stop cancels like Ctrl+C: it releases a pending question, ends the turn as aborted and frees the slot. Stop exists in the top bar, in the composer, in every running row and in the details panel; the top-bar Stop stops every turn in this process (`POST /api/turns/active/cancel`, idempotent).

## Questions and approvals

Questions arrive on the stream in the versioned envelope with kind, title, detail, choices and default; the card renders the server's own labels (`Yes`, `No`, `Yes for all`, `Quit`, or `Yes`/`No`) and the answer sends the question id and the stable decision id. A malformed body or a choice the question did not offer is refused and leaves the question pending. The plan, outside-plan, ordinary per-action, code-running write, run-after-write, remote-model and MCP private-server questions are the same core questions the terminal asks. The code-running write question offers no approve-all, and it and the run-after-write (plus the remote confirmation) are never auto-answered whatever the approval mode says. A remote-model choice asks the page once per process; `privacy.allow_remote: false` refuses before any question.

## Security model

- The server binds `127.0.0.1` only and rejects a request whose `Host` is not `127.0.0.1:<port>` or `localhost:<port>`; every `Origin`, when present, must be `http://` on one of those hosts, and every non-GET/HEAD request must also send that loopback `Origin` (the browser does). A state-changing request without it is refused with `403` before any handler runs, so a cross-site form post cannot rename, delete, clear, configure or start a turn through the cookie. The cookie is checked first, so a request with neither cookie nor `Origin` gets `401`. No CORS headers are sent. Only this process's turns are visible and controllable; another web process's turn is `404` here and its stream is not served.
- The first and only token exchange compares the random token in constant time, sets an `HttpOnly`, `SameSite=Strict` cookie and redirects to `/`; API, SSE and asset requests without the cookie get `401`.
- Every response carries a strict `Content-Security-Policy` (`default-src 'none'`, same-origin scripts/styles, same-origin or data images, `frame-ancestors 'none'`) plus `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer` and `Cache-Control: no-store`, including error responses and the favicon.
- Markdown is rendered on the server with raw HTML omitted and unsafe link schemes stripped, so model-controlled HTML never reaches the browser; the page only adds Copy buttons and highlighting.
- Request bodies are capped at 1 MiB, asset paths stay under the embedded build, file-browser paths are confined to `$HOME` or `/tmp`, and configuration writes go through the same validation and atomic write as `/set`.
- The API returns no secrets: no environment values, secrets content, raw configuration, MCP command lines, endpoint keys or SQL and file contents in errors.
- Destructive history actions are `DELETE`/`POST` only, never reachable from GET or from a model tool. The command palette runs only Data-class commands, never a shell command, a tool or a model request. Every state-changing route (config, secrets, models, workspaces, file browser) is human-only behind the same middleware.

## Sessions and history

With a reachable `database.url` the page reads and writes sessions through the Postgres-backed session service, so the sidebar, Chat, Changes and Regenerate show stored history and a restart keeps it. Without one it uses the in-memory backend: sessions live for the process only, history is not saved and memory/RAG are off.

A session detail is paged: the newest 200 messages first (up to 500 per page), older pages by the `next_cursor` value; Load older messages asks for the next page. Stored tool output is capped at 8 KiB and a file diff at 64 KiB in the response only, with truncation flags and full sizes. The response carries the newest 200 actions and newest 100 file changes. Every session records its owner (host, pid, process start marker) while a turn runs; on startup the REPL, a one-shot run and `konsolai web` close abandoned `active` sessions as `aborted` (dead owner on this host, or unknown owner older than 24 h), print `konsolai: closed N session(s) left active by a dead process` when they closed any, and never touch another live process's session, so two web servers can share one database.

## Stopping

Ctrl+C shuts the server down cleanly: every active turn is cancelled, pending questions are released, the listener closes and the command exits 0. A second Ctrl+C exits immediately with 130.
