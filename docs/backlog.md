# Backlog

Items found or deferred while shipping v0.7.1 and v0.8.0. None of them blocks those releases.

## POST /api/turns still takes a raw workspace path

`POST /api/turns` accepts `workspace` as an absolute path and checks it only against the Open folder rules, so the first turn of a new project can create it. The `@` file routes now take a project id and refuse anything the server does not know. Do the same here: a new session should name a project id, and a folder becomes a project only through `POST /api/workspaces/open`. The page already registers folders that way. Needs a decision on the stored-session mismatch rule (`workspace does not match the session`) and a migration path for scripts that post a path.

## Narration between tool calls

The act loop does not stream the assistant text that comes with tool calls, so a live turn cannot show it, and a finished turn skips it so both sides read the same. Showing it needs a new server frame (a core change), then the same row on both the live and the stored side.

## A27: confirm_required frame leaks Go field names

`interaction.Question` has no JSON tags, so the `confirm_required` frame carries `Kind`, `Title`, `Detail` and `Choices`. The page ignores it and uses the separate `question` frame. Give the frame the `question` frame's shape (question id, string kind) with a test over the real stream, so the reducer never shows a duplicate card.

## Playwright as a devDependency

The browser checks of v0.7.1 ran from a local npx cache, with scripts and screenshots outside the repo. Add Playwright and Chromium as a devDependency with a small e2e script (new session chooser, `@` menu, `@` links, sidebar) so the checks run in CI and report as a dev-only dependency. No runtime dependency.

## local_service question kind

The page recognises the "start the local service?" question by matching 127.0.0.1, localhost or [::1] in its title and detail (`ChatView.tsx`). Give the core a real question kind for it, so the card does not depend on the wording of the prompt.

## Command display cap: 160 on the page, 120 on the server

The server shortens a display command to 120 runes (`internal/web/live.go`) while the page cuts summary text at 160 characters (`answerView.ts`). A long command is therefore cut twice, at two different lengths, in the Work card and the trajectory. Pick one cap, keep it in one place, and show the full command on expand.

## v0.8: Enter typed before the REPL sets raw mode

A key typed before the child sets raw mode goes through the terminal's line discipline, which turns Enter (`\r`) into a line feed. Readline binds a line feed (Ctrl+J) to insert a newline, so that Enter adds a line and does not submit; the typed text is kept. This only happens in the first moments of startup, the Ctrl+J newline binding is intended, and no fix is planned. The PTY tests wait for the prompt before typing.

## v0.8.1: start a scout from the chat

In v0.8.0 only the main agent starts scouts, through its `scout` tool. Add a chat button (and a terminal form) that starts one scout with a task the user types, shown in the same Details rows and Trajectory lanes and stored in `agent_runs` like the others.

## v0.8.1: mask tool arguments and command output in live events and llm_calls

Live web frames reach the page as produced: `tool_started` (args, arguments, target, summary), streamed `tool_output` deltas, `file_changed` diffs and the tool calls and reasoning of `model_call`, for the main agent and for scouts. The main agent's tool calls and reasoning are also stored unmasked in `llm_calls` and returned by the trajectory route. Messages, actions, `agent_runs` and the trace are masked. Run the same redaction on these frames before they are sent (`internal/web/live.go`, `internal/web/agents.go` frameArguments, `internal/turn/trace.go` modelCallEvent and toolCallBlocks) and on the `llm_calls` row before it is stored, with a test that plants a fake key in a tool argument and in shell output and checks the live stream, the stored row and the trajectory route.

## v0.8.1: turn-scoped scout lane names

Scout ids restart at `a1` in every turn, and the Trajectory lanes of different turns show `a1`, `a2` again with no turn label, so two turns' scouts look alike. Name the lanes by turn (for example `turn 2 · a1`) in both the live and the reloaded view (`web/src/agents.ts` agentLanes), keeping the ids the stop route uses.

## v0.8.1: 429 in the Trajectory

Trajectory: record 429 as its own step with Retry-After and attempt number

Show a 429 as a collapsed span nested in the call step it delayed, with the Retry-After value and the attempt number, in the live and the reloaded Trajectory. Today the wait appears only as the stderr line "rate limited, retrying in Ns" and in the trace.

## v0.8.1: mcp_find_tool needs every query word to match

`mcp_find_tool` keeps a tool only when every query word is a substring of the server name, tool name or description (`internal/tools/mcp.go` search). A natural-language query such as "count tickets per priority" finds nothing even when the catalog is loaded, and the model reads that as "no such tool". Rank by the number of matching words, fall back to any-word matching, and say how many tools the catalog holds when nothing matches.

## v0.8.1: leaked tool-call markup exits 0

When a model still prints `<tool_call>` markup after the one nudge, the turn shows one plain line as its answer and exits 0 (`internal/agent/stall.go`, `markupLine`). Give that case its own exit code and a failure status on the page, the way a stalled turn already has, so a script can tell it from a real answer.

## v0.8.1: redaction check on stored tool-call arguments

`internal/memory/local.go` (line 54) masks stored tool-call arguments with `redact.JSON`, and `internal/scout/scout.go` (line 161) uses `redact.String` on them. Check that neither can leave invalid JSON (a mask containing a quote or a backslash inside a string value), now that replayed arguments must always be valid JSON, and add a test that stores and replays an argument holding a planted fake key.

## v0.8.1: "connecting <server>..." during a long warm-up

The MCP warm-up waits up to the server's own timeout (30 s by default) for a server the request names, with no sign of life. Print a "connecting <server>..." status line (and the web `busy` frame) while the wait lasts, and a "<server> did not answer in Ns" line when it ends without a catalog.

## v0.8.1: the model does not choose scouts on its own

In the v0.8.0 measurement (`docs/performance.md`, 18 lookup runs on the local llama.cpp server, 9 with agents on) the `scout` tool was offered in every agents-on run and the model called it in none. Tune the `scout` tool description and the system prompt guidance on when to start scouts (broad, independent searches), then measure again on the local llama.cpp server with the same method: same questions plus at least one broad question, three runs each, medians and raw values.

## v0.8.1: a truncated step cuts every read to 400 bytes without saying so

When a model reply ends with `finish_reason: length` (the output hit max tokens), the agent retries once after `aggressiveTrim` (`internal/agent/elision.go:372`, called from `internal/agent/agent.go:626` and `:724`). The trim keeps the system message, the task, the plan and the last 4 messages, and cuts every kept tool result to its first 400 bytes (`elision.go:425`). There is no marker, and a `read_file` result keeps its header, so `web/src/App.tsx (lines 1860-1990 of 3364)` is followed by 11 lines and the model reports that reads return only the first few lines. Reproduced with a fake provider on dev and on v0.7.5, identically (pre-existing since 3df7c1c). The other read limits tell the model what happened: the 2000 line or 32 KiB cap appends `... [truncated; set start_line to read the rest]`, the per-turn dedupe answers `already read and unchanged since step N (lines a-b); its content is above.`, and elision (over 60% of the window, down to 40%, the last 6 messages kept) replaces a read with `[elided] <path> (<N> lines). Outline: ... Re-read only the specific line ranges you need.`

Fix in `aggressiveTrim`: replace a cut `read_file` or `outline` result with the same `[elided]` placeholder elision uses (`fileElidePlaceholder`), and end any other cut result with a marker such as `... [cut to 400 bytes after a truncated reply; re-run the call if you need the rest]`. Test: a scripted reply with `finish_reason: length` after a read, then check the retry request names the cut.

## v0.8.1: the kv redaction rule masks ordinary source code

The `kv` rule (`internal/redact/redact.go:62-66`) masks the value after any identifier that contains KEY, TOKEN, SECRET, PASS, PASSWD, CREDENTIAL or PRIVATE (any case, anywhere in the word), or `auth`/`authorization`, followed by `=` or `: `. So `const currentKey = sessionKey(...)` becomes `const currentKey = [REDACTED:kv]`, and the same happens to `keys = append(keys, k)`, `apiKey: string;`, `sessionKey: id,`, `tokenCount = 0`, `maxTokens = room`, `passed = true`, `bypass = cfg.Bypass`, `monkey = 3`, `keyboard = layout`, `private = false`, `token: tok,` and `if key == other {` (becomes `if key =[REDACTED:kv] other {`). `key := value`, `for key := range m` and `const x = y` are not matched. The rule is identical in v0.7.5 (pre-existing).

Where it applies: the model's own reads in a turn are not masked. Masking happens when messages are stored (`internal/store/store.go:600`, every role, so the stored answer and stored tool rows), so the page shows `[REDACTED:kv]` once it reloads the stored turn. The model sees masked text in two cases: assistant messages of earlier turns, loaded from the store as history, and scout summaries (`internal/scout/scout.go:335`), which reach the parent masked.

Proposed rule: in the `kv` rule, mask the value only when it looks like a secret literal: a quoted string, or a bare token of at least 16 characters with letters and digits and no `(`, `.`, `[` or spaces. Never match `==`. Keep the current behavior for `.env`-style lines, config files and text that is not source code. Test: the code lines above stay unchanged, and `password = "hunter2hunter2"`, `API_KEY=8f14e45fceea167a5a36dedd4bea2543` and `token: "sk-..."` are still masked.

## v0.9: host-keyed remote consent

The remote-model consent is one decision per process (`corestate.RemoteDecision`): an answer given for one host also covers another. v0.8.0 works around it for scouts by limiting `agents.model` to the main model's host or a loopback or private host. Key the decision by host, so a scout (or a fast model) on another public host asks its own question, and then lift the scout host rule.

## v0.9: writer agents

Scouts are read-only. Agents that edit files or run mutating commands need conflict handling between agents, per-agent undo, and routing of each agent's approval questions to the user; none of that is in v0.8.0 (see `docs/design/agents-v0.8.md`).
