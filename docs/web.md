# Web UI

`konsolai web [--port N] [--no-open] [--max-turns N]` serves a local web UI over the same core the terminal uses. The server binds `127.0.0.1` only: `--port` picks the port, otherwise the OS assigns a free one; `--no-open` only skips the browser launch; `--max-turns` caps how many turns may be active in the process at once (default 4). It prints one URL carrying a random 256-bit token.

Opening the token URL exchanges it for an `HttpOnly`, `SameSite=Strict` cookie and redirects to the clean `/` URL. The API contract is [docs/web-api.md](web-api.md).

## First run

While no config file exists, the page opens on a setup screen instead of the chat.

- It looks for OpenAI-compatible servers on this machine only: Ollama on port 11434, llama.cpp on 8080 and vLLM on 8000. Each `127.0.0.1` port gets one `GET /v1/models`, in parallel, with a 1.5 s limit.
- It lists the servers that answer and their models. Pick a model, press Test model (Konsolai sends it one short message), then Save and open chat. Save is available once the model has answered.
- When nothing answers, it shows the start command of each server and a Retry button.
- Enter a server by hand takes an endpoint, a model id and a name. That entry is saved without a test. A remote address still needs your permission before the first message leaves the machine.
- Save writes the config file, with that model as the main one, and the chat opens on it without a restart. Nothing is written before Save, and an existing file is never overwritten.
- Skip opens the chat on the built-in defaults. The tab remembers it; the screen comes back in a new tab until a config file exists.

The screen is not shown when `KONSOLAI_ENDPOINT` or `KONSOLAI_MODEL` is set, because they override the file.

## What the page shows

The page is one panel beside the sidebar, and each fact and each button has one place in it. At a width of 900 px or less the sidebar slides over the page. At 390 px only code scrolls sideways. A page that is higher than the window scrolls.

- **Home** is a new session: a title and the message box. The folder is a menu in the box, with the recent folders and Open another folder. You can write first; Send opens that menu while no folder is chosen. Three examples stand below the box until there is a first session.
- **The message box** has the menus of a turn: how it works, the effort and the model. Try first (the default) and Plan first are saved as `agent.flow`; without a sandbox Try first cannot be picked, because trying needs one. "Skip the ordinary questions" in the same menu is the old choice Don't ask. The ring with a percent is how full the context of the model is; it is there once a turn ran in this page. While a turn runs the box has Stop.
- **The chat follows** new text while you are at its end. Any move up stops that at once, and the page then keeps your place, also when older messages load or steps fold. It follows again when you scroll back to the end, press Jump to latest or send a message.
- **Chat** has one line for each step: what was done, on what, the lines of that edit, and how it ended. A note says where a command ran when it was not in the sandbox: `network` or `your machine`. The steps are listed while the turn runs. After it they fold into one line, such as `7 steps in a sealed copy`, and a click opens them. When a step ran on your machine although there is a sandbox, the line says it in the warn color: `8 steps, 1 on your machine`. A step shows its output by itself only when it failed. A step marked `not run` is a call that was refused before it ran, after which the model did something else; a click shows why. The time of a turn is the time it worked: it stands still while a question waits for you. An agent is a step too; its name opens its own view.
- **A question** stands under the answer, in the place of the message box. Its buttons are the answers the server offers. It is announced to a screen reader and does not take the focus from a field you type in. The row of the session in the sidebar says what it waits for. A page that missed a question finds it within 5 s.
- **Under the last answer** one line says what became of the changes: `Kept in your project`, `Changed in your project`, `Undone.` or that nothing was kept. Beside it are Undo and, in a git repository, Commit, which sends the message "commit these changes". Commit is not there after a reload of the page. After Keep nothing there is Bring it back, see [Turns](#turns).
- **Changes** lists the files of the last question or the last turn first, then the packages, then what was left out, and the files of earlier turns after them, with their diffs. A diff shows its first 400 lines, then Show all. While a question about files waits, its answers are at the bottom of this page too. The number on the tab is the files of the last turn that changed any, or of the open question; packages and their lock files are not counted, and while a turn works in a sealed copy there is no number yet. After a reload of the page, installs, the last check and what stayed out are gone: they are not stored.
- **Trajectory** shows the events of the session on a timeline, with a list and an inspector. While a turn runs it follows it live.
- **The sidebar** has New session and Search. "Now" lists the sessions that wait for you, then those that run, and nothing else; another session has its Stop there. Below are the projects with their sessions, the one that ended last first. At the bottom are Consumption and Settings. The button that closes the sidebar is in its head; while it is closed, the header of the page has the button that opens it.
- **The header** has the title of the session, its folder with the git branch, and the three tabs.
- A file that you open from a link stands at the right side, below the header, with a button to close it. Drag its line, or use the arrow keys on it, to change its width. At 900 px or less it covers the page but not the header, and a tab closes it.
- One line above the message box says when commands run without the sandbox, and one when the history is not saved. Otherwise neither is there.
- The page shows only the turn of the selected session. Turns of other sessions go on in the background, and New session stays available.
- A message of yours is shown exactly as you typed it. Internal reminders are small muted notes and count neither as messages nor for titles.
- The version is in Settings, About.
- Code has a Copy button. Long output starts folded behind Show more; a command or a diff that waits for your answer never does.
- The page works with the keyboard alone: a skip link, arrow keys on tabs and menus, and dialogs that keep Tab inside, close on Escape and give the focus back. Escape first closes what is open and only then stops a turn. With "reduce motion" set in the system, nothing moves. A fault in the page shows an error card with Reload instead of a blank page.

The fonts, Geist and Geist Mono, come with the program. Their license is served at `/assets/OFL.txt`.

The Go server does the work: the agent loop, plan gate, safety rules, memory and MCP are the same code the terminal runs. The browser renders the typed event stream and returns answers.

## Several turns at once (R8)

The process runs up to `--max-turns` turns at the same time (default 4), and one turn per session. Starting a turn in a session that already runs one is refused with `409` (`a turn is running in this session; stop it first`); starting above the process cap is refused with `429` (`too many turns are running in this process (max N); stop one first`) and `Retry-After: 1`. The page shows a banner for each refusal: the 409 banner offers to stop the running turn or show it, and the 429 banner says to stop a turn first. Open folder… and session selection stay usable while turns run; opening another workspace while a turn runs there shows "Another turn is running in this folder", and deleting/clearing a workspace's history is refused while its turn runs (`409`). Each turn has its own runner state; Stop in a running row stops only that turn, and `POST /api/turns/active/cancel` (the top-bar Stop) stops every turn in this process.

## Regenerate (R2)

The last answer can be regenerated without retyping the prompt: Regenerate deletes every stored assistant/tool message, action, file change and turn-statistics row after the last user message, keeps that user message, and runs a new turn from it; no new user message is added. When the replaced answer changed files, the page first asks "The last answer changed N file(s)." with `[Undo them and regenerate] [Regenerate and keep the files] [Cancel]`; undo restores those files before the new turn starts and never happens silently, and Cancel restores the previous answer. Regenerate is disabled while the session's turn runs and reports `404`/`409`/`429`/`400` from the server as banners. Regenerated answers keep the same session, project and approval mode.

## Approval mode (R3)

"Skip the ordinary questions" in the first menu of the message box switches the selected session between Ask and Don't ask (`ask` / `all_safe` in the API). The choice applies to that session's next turn and is stored on the session; answering "Yes for all" on a plan or ordinary confirmation also sets the session to Don't ask. Don't ask auto-answers EVERY question: plan approvals, per-action confirmations, outside-the-plan actions and command questions included, EXCEPT code-running writes (`sensitive_write`), runs of a file written earlier in the turn (`run_written_file`), commands that leave the sandbox (`host_command`), keeping files (`keep_files`), the card of the last check (`check_running`), the remote-model confirmation (`remote_confirm`) and the private-MCP-server consent (`mcp_private`), which always ask. The menu says it in short: "Network, your machine and files that run code still ask."

Changing the mode also switches a RUNNING turn of that session from its next question on: answering "Yes for all" on a plan, action or outside-plan question while a turn runs makes that same turn stop asking; switching it on or off mid-turn applies to the next question of that turn only, leaves other sessions' running turns alone, and never resolves a question that is already on screen. The never-auto questions still always ask.

The questions of the shell sandbox ([safety.md](safety.md)):

- **Allow the network for one command?** or **outside the sandbox**: the whole command, the waiting files it gets with their diffs, the waiting files it does not see, which of them can run scripts, and what the network allows. The answers are Allow once, Refuse and Stop the turn.
- **Keep these changes?** at the end of a turn: the last check, and whether the same command failed earlier in the turn, one row for each file with its lines, and one for each package folder. With more than 12 files there is one row for each top folder; a click opens it. Always on the card are a check that failed, is unclear or did not run, files that run code later, packages with an install script, what is refused and why, conflicts, and package folders that are not copied. The diffs, what the lock file lists, the numbers of the packages and what was left out are in Changes. The answers are Keep all, Change something (it opens a text field) and Keep nothing, and Go on after a limit. When the check failed, Change something is the main answer.
- With `agent.flow: plan_first`, the same question lists only what is outside the plan; with more than one group you check those to keep.
- While the last check runs, a card shows its command and Skip the check. It goes away with the check.

A question survives a reload of the page. A restart of the server loses the turn and what waited in its sandbox.

## Undo

"Undo" in the line under the last answer takes back the file changes of the last turn, with the same code as `/undo`. It asks first. When a file changed after the turn, nothing is written: the page names those files, and only the ones you check are overwritten. The result lists what went back to the version before, what was removed and what was skipped, and always what an undo does not cover. It says that everything is as it was before only when nothing was skipped.

## Consumption

Consumption in the sidebar shows what the models used in the last 7 or 30 days: the total, one bar for each day, and one table by project, model or session, the most expensive first. A click on a day, or Enter on it, shows only that day in the total and in the table; a second click or Show all days goes back. Pointing at a bar or reaching it with Tab shows its date, cost and tokens.

- All numbers are added up from the same rows (`GET /api/usage`), so the table gives the total. They come from the stored model calls of the active profile, so without a database there are none.
- Costs use the prices of today's config: `price_in`, `price_out` and `price_cached` in USD for a million tokens ([configuration.md](configuration.md)). A model on this machine costs $0.00. A model without a price shows "no price", and the total says how many models it leaves out.
- When no model has a price the page starts with the tokens.

## Sidebar project layout (F4)

Projects are the session working directories the sidebar groups sessions under. Every project is listed, except while all its sessions stand under "Now"; a chevron on the project title (or clicking the title) collapses and expands only that project's session list (`aria-expanded`), and the collapsed set is remembered in the page's own storage (no config key, no migration). A project can be renamed (a display label only; the folder on disk is never renamed), reordered by dragging, and dropped onto another project to nest it one level under it; a cycle or a two-level nest is refused. The stored server layout (label, position, parent) is per profile, so every tab and reload shows the same order, labels and nesting; a failed save reverts and shows the error. The old per-project Hide/Show control and "Show hidden projects" checkbox are gone (a stored hidden flag from older versions is ignored, so previously hidden projects reappear). A project row for the selected session shows the session title; when that project is collapsed a small marker keeps the selection visible. An empty project says "No sessions in this project yet."

## Workspaces (R5)

The folder menu on Home has the recent workspaces, at most 8. Open another folder lists all of them (the recent distinct session working directories of the configured profile plus the server's own directory, newest first, each with its sessions) and browses directories through the confined file browser: directories only, no sizes or contents, hidden entries only on request, at most 1000 entries. A new folder can be created from the picker; an existing name is refused rather than overwritten. The picker can browse ANY directory the server can read, starting at the home directory, with `/` and `/etc` and other readable folders reachable; entries are directories only, names only, no sizes or contents, hidden entries only on request, at most 1000 with a truncated marker. The picker is exactly TWO panes: the left lists the folder containing the selection (the selected folder highlighted) and the right lists the selected folder's subfolders (or "No subfolders"); selecting a right-pane folder slides the panes one step left (animated, reduced-motion respected), selecting a left-pane folder selects that sibling, and clicking any breadcrumb segment (including Home and `/`) re-centres both panes. Arrow keys move the highlighted subfolder (Right descends, Left ascends) and Enter opens; the New folder form creates inside the selected folder. The dialog fits the window (Cancel and Open always visible). Symlinks are resolved first, and sensitive directories (SSH/GPG/cloud keys, password stores, browser profiles, the Konsolai secrets directory and every `safety.extra_read_deny` pattern) are refused for themselves and everything below them. Opening a folder as a workspace is refused for system locations (`/` exactly, `/etc`, `/usr`, `/bin`, `/sbin`, `/lib*`, `/boot`, `/dev`, `/proc`, `/sys`, `/run`, `/var`, `/root`, `/opt`, `/srv` and everything below them) and for sensitive directories, with a plain reason instead of an internal error; the dialog stays open. A new session starts in the chosen workspace; the turn's safety root is that folder's repository root, exactly like the terminal started there.

## Settings and themes (R9, R11)

Settings is a full page (not a cramped overlay) with a header "Back to chat" button (Esc also closes), a search box that filters every key by name and description across all sections (results show their section), and a left navigation: Configuration, Models, API keys, Profiles, Appearance, Notifications, About; the Configuration sub-navigation lists one section at a time with key counts (on narrow windows the navigation becomes top tabs). Search works from every view: a non-empty search replaces the active view with cross-section results labelled by section (the navigation shows no current item while searching) and Esc clears the search first, then closes the page. `ui.answer_panel` and `ui.json_max_lines` are not listed: they change nothing any more. Each configuration row is a two-column grid: key name (monospace), wrapping description and source/restart/read-only badges on the left, the control on the right: a real labelled toggle switch (click it or press Space) for booleans, number inputs with limits, selects for enums, text inputs, and list editors (removable chips plus an add field) for list values. Under the control are the wrapped "Default:" value (full text in the tooltip) and Reset to default when it differs; a row becomes dirty when edited with Save/Revert shown only while dirty, Enter saves, switches/selects may save on change, success shows "Saved" (+ restart hint), errors show inline, and environment- or flag-overridden rows are read-only with the reason. Models are cards with the configured name exactly as stored (for example `openai_api`, never title-cased), id, badges, roles, a Model id/Endpoint form, Main/Fast role choice, Test connection with an inline status/latency chip, Save and a confirmed Delete, plus a collapsible Add-a-model card. API keys are one row per provider with set/not-set chips, Replace key (a write-only password field revealed on demand) and Add provider key; values are never displayed. Profiles and About are clean cards; About shows the version, config/state/secrets paths with Copy buttons, whether a database is configured, and the plain warning that this page is as powerful as editing `config.yaml` and only the holder of the local token can use it. Clear history is there too, and asks before it deletes. Appearance uses theme swatch cards that preview each palette plus a segmented Auto/Dark/Light control applied instantly; Notifications holds the sound toggle. Every input/select/textarea uses one global readable control style (input background, readable text, visible border, focus ring, placeholder and disabled states).

Settings is discoverable: a labelled "Settings" entry at the bottom of the sidebar, reachable with the keyboard. The sidebar starts OPEN on windows wider than 900px (remembering the user's last open/closed choice in the page's own storage) and starts collapsed as an overlay at or below 900px; collapsing it never squeezes the main area; the chat always fills the window. Themes default to the terminal's amber and always use the configured `ui.theme` / `ui.appearance` (unset means amber, Auto). Every CSS variable the page uses is derived from the exported palette with `color-mix()` formulas (surfaces, borders, text, inputs, badges, shadows, overlays), so all six palettes repaint everything and nothing stays amber; light appearance switches the whole page (including inputs and chips) and sets `color-scheme`, with a contrast-checked palette fixture in the test suite. The sidebar/boot/error logo is the real Konsolai K from the README/GitHub KONSOLAI wordmark (the terminal banner's 5x7 `font['K']`, the first letter of the wordmark), and the generated tab favicon badges use the same K coloured from the palette.

**The settings page is as powerful as editing `config.yaml` by hand.** It can change MCP server definitions (which start programs), model endpoints, roles, safety paths, the database connection and application behaviour; a saved change has exactly the effect the same key would have in the file. It is protected only by the local random token: **anyone who can open this page on this machine has the same power as the user running Konsolai**. Keep the token URL private, do not share it, and only use the settings page on a machine you trust.

## Commands from the page

Typing `/` opens the palette with every command in registry order, showing name, argument usage and summary. A Data-class command (`/status`, `/history`, `/facts`, `/diff`, …) runs only while no turn is active; its result appears as a card above the composer with a running/done/failed badge and a Dismiss action, and any question it asks is auto-refused, so no command has a side effect. Interactive and Terminal-only commands are marked `terminal only` and disabled; an unknown name says so. The page never runs a shell command, a tool or a model request through this path.

## History actions

A session title is renamed inline from its row (control characters stripped, trimmed, 1–120 characters; Escape cancels). Deleting a session asks for confirmation, says its messages, actions, file changes and turn statistics go and remembered facts are kept, and is refused while that session's turn runs. Clear history covers This project and All sessions, requires typing the server's exact phrase (`clear project history` / `clear all history`) and keeps remembered facts unless `Also delete remembered facts` is checked; it is refused while a turn is active. The same actions exist in the terminal as `/history delete <n>` and `/history clear --project|--all [--facts]`; the model has no tool that deletes, renames or clears history.

## Turns

A turn starts with `POST /api/turns`; the page reads it as SSE frames and renders it live. The stream ends with exactly one `turn_ended` (with a sanitized reason for a failed or aborted turn) and a final `stream_closed`; keepalive comments are flushed every 20 s and a slow reader loses no frame because the ring is replayed. Reconnecting with `Last-Event-ID` resumes after the last seen frame. A reload or a new tab finds the running turn through `GET /api/turns/active`, selects its session, replays its stream (a pending question included once) and keeps Stop visible. The page never uses a workspace or idle time to resume an older session: a `session_id` continues exactly that session.

Stop works like Ctrl+C. In a turn that works first and has changes it ends the running step and asks "You stopped it. What about the work so far?": Go on, Keep anyway, Change something or Keep nothing (see [safety.md](safety.md#work-first-ask-at-the-end)). The question stays when you press Stop again or reload the page. In every other turn Stop releases a pending question, ends the turn as aborted and frees the slot.

After Keep nothing, the line at the end of the turn has Bring it back. It opens the question again with the same changes, for one hour and until the next message of the session, while the server runs. A short message such as "continue" does the same and lets the model go on.

Stop is in the message box, and for another session in its row in the sidebar. `POST /api/turns/active/cancel` (idempotent) stops every turn of the process; the page has no button for it.

## Questions and approvals

Questions arrive on the stream in the versioned envelope with kind, title, detail, choices and default; the card has one button for each answer the server offers, and the answer sends the question id and the stable decision id. A plan shows its numbered steps, then its files, commands and MCP tools; "Run it and ask less" runs it and lists what is still asked. Characters that a page would not draw are named in the text of a question, as `<U+202E>`. A malformed body or a choice the question did not offer is refused and leaves the question pending. The plan, outside-plan, ordinary per-action, code-running write, run-after-write, remote-model and MCP private-server questions are the same core questions the terminal asks. The code-running write question offers no approve-all, and it and the run-after-write (plus the remote confirmation) are never auto-answered whatever the approval mode says. A remote-model choice asks the page once per process; `privacy.allow_remote: false` refuses before any question.

## Trajectory depth

The Trajectory tab is a detailed timeline: an overview with Input, Model and Tools lanes, filters for Duration, Turns, Calls and Subcalls plus a search, and one row per event with its kind tag, a one-line payload and a result preview. Selecting a row opens a detail panel with tabs: a tool shows Summary, Payload, Result, Schema and Timing; a model step shows Summary, Preview and Raw, including the provider-returned thinking block when there was one, the tool-call blocks, and request timing (started, total duration, time to first token, generation time, throughput, tokens). Every event says "Turn N · Step M". Data that the core did not record is shown as "not recorded"; nothing is invented. Live turns feed the same view through versioned `model_call` frames.

## Attention signals and turn end

When a question waits for an answer the page plays a short generated "ding" (Web Audio, no audio file and no network; it only starts after a user gesture, plays once per question, and can be switched off in Settings → Notifications, stored in the page itself, no config key). The sidebar logo and the browser tab reflect the state: orange with a title prefix while a question waits, red when the turn failed or the connection is lost, green while a turn works, the plain logo when idle; the browser tab uses the real same-origin favicon plus a generated badge. At the end of a turn the page shows the agent's finish summary in full (markdown, never cut off with an ellipsis), and a line with the files and commands of the turn that opens to the list. The old synthetic "summary · not executed: turn ended" row is gone; the approved plan stays as one line that opens.

## Shell process groups

A `run_shell` command runs in its own process group. When the call ends (normal exit, failure, timeout), the turn ends or is stopped, the whole group is terminated: background children started with `&` (dev servers, watchers, redirected jobs) do not survive the call. A child that deliberately detaches into a new session (`setsid`, `daemon()`) escapes the group by design; see `docs/safety.md`.

## Security model

- The server binds `127.0.0.1` only and rejects a request whose `Host` is not `127.0.0.1:<port>` or `localhost:<port>`; every `Origin`, when present, must be `http://` on one of those hosts, and every non-GET/HEAD request must also send that loopback `Origin` (the browser does). A state-changing request without it is refused with `403` before any handler runs, so a cross-site form post cannot rename, delete, clear, configure or start a turn through the cookie. The cookie is checked first, so a request with neither cookie nor `Origin` gets `401`. No CORS headers are sent. Only this process's turns are visible and controllable; another web process's turn is `404` here and its stream is not served.
- The first and only token exchange compares the random token in constant time, sets an `HttpOnly`, `SameSite=Strict` cookie and redirects to `/`; API, SSE and asset requests without the cookie get `401`.
- Every response carries a strict `Content-Security-Policy` (`default-src 'none'`, same-origin scripts, styles and fonts, same-origin or data images, `frame-ancestors 'none'`) plus `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer` and `Cache-Control: no-store`, including error responses and the favicon.
- Markdown is rendered on the server with raw HTML omitted and unsafe link schemes stripped, so model-controlled HTML never reaches the browser; the page only adds Copy buttons and highlighting.
- Request bodies are capped at 1 MiB, asset paths stay under the embedded build, file-browser paths are confined to `$HOME` or `/tmp`, and configuration writes go through the same validation and atomic write as `/set`.
- The API returns no secrets: no environment values, secrets content, raw configuration, MCP command lines, endpoint keys or SQL and file contents in errors.
- Destructive history actions are `DELETE`/`POST` only, never reachable from GET or from a model tool. The command palette runs only Data-class commands, never a shell command, a tool or a model request. Every state-changing route (config, secrets, models, workspaces, file browser) is human-only behind the same middleware.

## Sessions and history

With a reachable `database.url` the page reads and writes sessions through the Postgres-backed session service, so the sidebar, Chat, Changes and Regenerate show stored history and a restart keeps it. Without one, or when the database cannot be reached at start, it uses the in-memory backend.

Without a database, a session keeps what the database would keep for it: messages, answers, tool calls with their output, file changes, model calls (Trajectory), scouts, the compact summary and remembered facts, with the same secret masking. Follow-up questions see the earlier exchange, and reloading the page changes nothing. No copy of a conversation is written to disk, so everything is lost when Konsolai restarts. The footer says so. `/stats`, `/recall`, `/index` and RAG still need the database.

Memory use is bounded (approximate sizes, counted on the stored text):

| Limit | What is dropped |
|---|---|
| 16 MiB or 2000 messages in one session | The oldest whole turns, when a new message is sent, until a quarter of the limit is free. If one running turn passes the limit alone, its oldest rows of the largest kind (replies and tool messages, tool output, diffs, model calls, scout runs), never your messages or the newest row |
| 2000 tool calls, 1000 file changes, 512 model calls, 256 scout runs, 256 agent tasks in one session | The oldest ones |
| 64 sessions, or 64 MiB for all sessions | The whole session that was idle the longest, never the one being written |
| 1 MiB for one text, 8 MiB for one JSON value | The end of the text; the whole JSON value |
| 512 facts of 8 KiB (user, and each project), 256 cached web pages or 8 MiB | The oldest facts; the cached pages that expire first |

A session detail is paged: the newest 200 messages first (up to 500 per page), older pages by the `next_cursor` value; Load older messages asks for the next page. Stored tool output is capped at 8 KiB and a file diff at 64 KiB in the response only, with truncation flags and full sizes. The response carries the newest 200 actions and newest 100 file changes. Every session records its owner (host, pid, process start marker) while a turn runs; on startup the REPL, a one-shot run and `konsolai web` close abandoned `active` sessions as `aborted` (dead owner on this host, or unknown owner older than 24 h), print `konsolai: closed N session(s) left active by a dead process` when they closed any, and never touch another live process's session, so two web servers can share one database.

## Stopping

Ctrl+C shuts the server down cleanly: every active turn is cancelled, pending questions are released, the listener closes and the command exits 0. When changes wait for an answer or could still be brought back, one line says how many sessions lose them. A second Ctrl+C exits immediately with 130.
