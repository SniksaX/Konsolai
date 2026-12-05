# Konsolai v0.7.1

This release makes the web page read like a report instead of a log.

- Answers are readable: the tool work folds into one Work card and the turn ends with a Markdown summary (result, Changes, Verification, Notes).
- File names in an answer open a right-panel preview with line numbers, highlighting and rendered Markdown.
- Failed turns keep the user message and show a specific, persisted reason: checks failed with the command and exit code, steps exhausted, rejected actions, or a silent model.
- When a turn ends without a final message, Konsolai writes a short summary from the recorded files and commands and labels it as generated.
- Commands and tests use their real exit codes; a successful command is never marked failed because its output contains "fail".
- `konsolai web --trace` writes a redacted structured trace you can read when a turn goes wrong.
- Dead model hosts fail immediately, a check that needs a stopped local service asks once instead of retrying, and piped output is plain text without badges or ANSI codes.
- Markdown answers support tables, task lists and code blocks with wrap/copy, in every theme.

The web page was audited end to end against a running server before this release. What changed:

- The chat reads one turn at a time, oldest first, and follows new output; "Jump to latest" brings you back when you scrolled up.
- Each tool call is one row naming its real file, folder or command, the same while the turn runs and after a reload. The Work card header says how long the turn worked and how many actions, files and commands it took, and the summary lists files and commands with exit, blocked or timeout chips.
- Web turns run on the main role you configured, even when another model entry is literally named "main". A failing fast model falls back to main for that step, and Konsolai works with no fast model or embeddings model at all.
- The system prompt describes the session folder, not the folder `konsolai web` was started from.
- A request that cannot reach the server names the method, path and reason, keeps your draft and offers Retry; the event stream reconnects by itself.
- An opened folder shows in the sidebar at once, a reload reopens the session you were reading, and the sidebar and Details panel can be resized by pointer or keyboard.
- Questions show one clear primary choice while they wait and fold into one line once answered; an approved plan shows once.
- Konsolai installs no shell hook. If an editor terminal starts a turn on its own, check your shell startup file for a line like `kns ="konsolai"` (the space before `=` runs the alias); Konsolai now ignores input made only of terminal control codes.

New session, files and sidebar:

- A new session asks where it works first: pick a project or choose another folder. The session works only in that folder, never in the folder the server was started from.
- Type `@` in the message box to pick a file or folder of the session's folder. A picked file is a chip above the box and a link in the sent message; click it to open the file in the right panel.
- The sidebar is simpler: a Workspaces list of folder rows with short ages, a search button and an Open folder button. Collapse all and Expand all are gone.
- File previews read only from projects Konsolai knows, never from a path in the request. Folders you open are remembered by the running server only, so after a restart Konsolai registers them again when you use them.

Upgrade with the same install path you used for v0.7.0; the embedded web build is in the binary.
