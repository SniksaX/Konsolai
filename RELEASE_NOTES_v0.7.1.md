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

Upgrade with the same install path you used for v0.7.0; the embedded web build is in the binary.
