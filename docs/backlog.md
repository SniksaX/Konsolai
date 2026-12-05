# Backlog

Items found or deferred while shipping v0.7.1. None of them blocks v0.7.1.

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

## v0.8: run `go test -race` in CI

CI runs `go test` without `-race`, so a data race only shows when someone runs the race detector locally (the REPL welcome banner and probe updater wrote one writer concurrently until v0.7.2). Add a separate CI job that runs `go test -race ./...`, so the default job stays fast. Expect the first runs to report races that were never visible.

## v0.8: Enter typed before the REPL sets raw mode

A key typed before the child sets raw mode goes through the terminal's line discipline, which turns Enter (`\r`) into a line feed. Readline binds a line feed (Ctrl+J) to insert a newline, so that Enter adds a line and does not submit; the typed text is kept. This only happens in the first moments of startup, the Ctrl+J newline binding is intended, and no fix is planned. The PTY tests wait for the prompt before typing.
