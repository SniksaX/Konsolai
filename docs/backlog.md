# Backlog

Items found or deferred while shipping v0.7.1 and v0.8.0. None of them blocks those releases.

## POST /api/turns still takes a raw workspace path

`POST /api/turns` accepts `workspace` as an absolute path and checks it only against the Open folder rules, so the first turn of a new project can create it. The `@` file routes now take a project id and refuse anything the server does not know. Do the same here: a new session should name a project id, and a folder becomes a project only through `POST /api/workspaces/open`. The page already registers folders that way. Needs a decision on the stored-session mismatch rule (`workspace does not match the session`) and a migration path for scripts that post a path.

## v0.8.2: unattended web turns and the clarifying question

The web page always counts as someone who can answer, so a `clarify` question in a web turn waits until it is answered, skipped or the turn is cancelled, even when no tab is open. The one-shot CLI and piped stdin skip it at once. There is no signal today for "no tab is watching this turn". Add one (for example no SSE subscriber for N seconds) and treat the question as skipped, with the same muted line, when it fires.

## v0.8.3: the replay ring loses frames in very long turns

The live ring keeps the last 4096 frames of a turn (`ringMax` in `internal/web/live.go`). In a very long turn (many tool calls with streamed output and reasoning) the oldest frames fall out, and a page that reattaches with an older Last-Event-ID gets `context_reset` ("history evicted") and replays only what is left, so early rows and reasoning are missing until the turn is stored. Bound the ring by turn phase or keep the structural frames (tool rows, plan, plan_progress) apart from the streamed ones.

## Narration between tool calls

The act loop does not stream the assistant text that comes with tool calls, so a live turn cannot show it, and a finished turn skips it so both sides read the same. Showing it needs a new server frame (a core change), then the same row on both the live and the stored side.

## A27: confirm_required frame leaks Go field names

`interaction.Question` has no JSON tags, so the `confirm_required` frame carries `Kind`, `Title`, `Detail` and `Choices`. The page ignores it and uses the separate `question` frame. Give the frame the `question` frame's shape (question id, string kind) with a test over the real stream, so the reducer never shows a duplicate card.

## Playwright as a devDependency

The browser checks of v0.7.1 ran from a local npx cache, with scripts and screenshots outside the repo. Add Playwright and Chromium as a devDependency with a small e2e script (new session chooser, `@` menu, `@` links, sidebar) so the checks run in CI and report as a dev-only dependency. No runtime dependency.

## local_service question kind

The page recognises the "start the local service?" question by the labels of its choices (`isLocalServiceQuestion` in `web/src/review.ts`), because it shares its kind with the question about a remote model. Give the core a real question kind for it, so the card does not depend on the wording of the choices.

## Command display cap: 160 on the page, 120 on the server

The server shortens a display command to 120 runes (`internal/web/live.go`) while the page cuts summary text at 160 characters (`answerView.ts`). A long command is therefore cut twice, at two different lengths, in the Work card and the trajectory. Pick one cap, keep it in one place, and show the full command on expand.

## v0.8: Enter typed before the REPL sets raw mode

A key typed before the child sets raw mode goes through the terminal's line discipline, which turns Enter (`\r`) into a line feed. Readline binds a line feed (Ctrl+J) to insert a newline, so that Enter adds a line and does not submit; the typed text is kept. This only happens in the first moments of startup, the Ctrl+J newline binding is intended, and no fix is planned. The PTY tests wait for the prompt before typing.

## v0.8.1: start a scout from the chat

Only the main agent starts sub-agents, with the tool `agent_spawn`. Add a chat button (and a terminal form) that starts one with a task the user types, shown in the same Details rows and Trajectory lanes and stored in `agent_runs` like the others.

## v0.8.1: the model does not choose scouts on its own

In the v0.8.0 measurement (`docs/performance.md`, 18 lookup runs on the local llama.cpp server, 9 with agents on) the `scout` tool was offered in every agents-on run and the model called it in none. The tools are `agent_spawn` and `agent_wait` now, and by default they are offered only in a big project; that was not measured again. Tune their descriptions and the system prompt guidance on when to start scouts (broad, independent searches), then measure again on the local llama.cpp server with the same method: same questions plus at least one broad question, three runs each, medians and raw values.

## Scouts on another remote host

The remote-model consent is one decision per host (`corestate.RemoteDecision`). `agents.model` is still limited to the main model's host or a loopback or private host, because a scout never asks a question. Let the parent turn ask for the scout's host first, then lift that rule.

## v0.9: writer agents

The workers of a [team](teams.md) change files, each in a copy of its own. The sub-agents of a normal session still only read. For them to write, a session needs the same: a copy for each, joining, and one question at the end (see `docs/design/agents-v0.8.md` and `docs/design/teams.md`).

## v0.9.0: persist the effort preset per session

`/set effort` is kept in memory, and the Effort select of the page in its tab of the browser: a restart of the terminal, `/new` in another process or a new tab starts again at `medium`, and all sessions of a tab share one choice. Store the preset on the session row (a new nullable column, so a migration), return it in the session detail, and let the page and the REPL restore it when a session is continued. Agent names are already stored, in the `name` column of `agent_runs` (migration 0021).
