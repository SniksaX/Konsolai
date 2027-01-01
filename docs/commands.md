# Commands

```
konsolai [--yes] [--allow-remote] [--profile NAME] [--config FILE] [--intent answer|lookup|act|build] [--trace] [--plain] [--version] [new] ["<request>"]
konsolai /<command> [args]
```

The request is one argument. `new` closes resumable sessions so the next request starts fresh. `--plain` turns styled output off. `--trace` prints per-call timing and tokens.

## REPL

`/` opens the slash menu from the registry. A bare `/name` is not a readline completion. The grey placeholder is an inline suggestion; Enter does not submit it.

`!ls` runs that line in `bash` in the working directory. `/cmd` toggles shell mode (`exit` or `/cmd` leaves it). Commands from that mode are attached as context on the next model request.

`@path` attaches a file (32 KiB) or a directory outline. `\@path` stays literal. A missing path is left as text. Lines that begin with `> ` at the start of a message are a quote, and a quote attaches nothing: no file, no folder and no shared picture. An email address is not an attachment. When the file is a PNG, JPEG, GIF or WebP picture, `@shot.png` attaches the picture itself, for a model that can read pictures (see [configuration.md](configuration.md#models)): up to 6 in a message, 8 MiB each. Konsolai looks at the content, not at the name. An SVG is attached as text. Its place, camera and text data are removed before it is stored or sent.

A paste of at least `ui.paste_chip_lines` lines (default 11) or `ui.paste_chip_chars` characters (default 1000) is shown as `[pasted #N · L lines]` and expanded before the turn.

`/theme` with no argument opens a picker on a TTY. Esc leaves it with the current theme. Enter saves the highlighted palette, erases the picker, and leaves the screen in place. `/theme glacier` is `/set theme glacier`: it writes the palette and prints `applied now`. Names: `amber`, `glacier`, `nebula`, `jade`, `rose`, `mono`.

These commands exist only in the REPL: `exit`, `clear`, `cd`, `cmd`, `remote`, `yes`, `trace`, `think`, `model`, `compact`.

`/clear` redraws the welcome. `ui.clear_header` is `full` (the welcome), `compact` (one line), or `none`. `/cmd clear`, Ctrl-L, and `clear` or `reset` in shell mode do the same. `/cmd forget` drops the shell-mode context. `ui.pinned_header` keeps the header fixed in a scroll region. Lines scrolled inside that region may not enter the terminal's scrollback.

## The terminal

On a terminal with colors, Konsolai draws a session and a one-shot run in the same way. `--plain`, `NO_COLOR`, `TERM=dumb` and a pipe get plain lines without frames; their output did not change. The look uses at most 100 columns. Below 80 columns the lines leave out the middle column, and what does not fit in a frame goes on in the next line.

**The start screen** shows the project with its branch and changes, the main model, the sandbox, what is not working (a helper model, the memory, an MCP server) and the recent sessions. Their numbers are those of `/resume`. The version and the counts are in `/status`. `ui.welcome: frame` and `minimal` still draw their own screens.

**The input box** has a rule with one word above the text: what the next request does (`auto`, `try first`, `plan first`), or the mode you are in (`shell`, `your answer`). Below it stands where you work and which model answers. It adds the effort when that is not medium, `no sandbox`, `main down`, the role when another model than the main one answers, and how full the context is. A notice that comes while you type goes above the box, and your text stays.

**During a turn** each action is one line: what it does, the command or file, the result and the time. Reads in a row are one line. A command says where it ran when that was not the sandbox: `network` or `outside the sandbox`. A failed command shows the end of its output. The last line says what happens now and that Ctrl+C stops it.

**Ctrl+C** stops the work. When a turn that works first has changes, you are asked what happens to them; a second Ctrl+C at that question keeps nothing. A second Ctrl+C before the question is there ends Konsolai. `continue`, `go on`, `vas-y` and similar short messages go on with a turn that was stopped, failed or not kept, and bring back changes that you did not keep. Leaving asks once while changes can still come back, for up to one hour.

**A question** is a frame with its keys in the lower edge. After the answer one line takes its place. The frame stays, with the answer below it, when a part of it has scrolled away or the terminal got another size.

| Question | Keys |
| --- | --- |
| Run this plan? | `y` run it, `a` run it and ask less, `n` reject, `q` stop |
| Build it like this? (`agent.flow: auto`) | `y` build it, `c` change something, `q` stop |
| Start this app on your machine? | `y` start it, `n` do not start it |
| An edit or a command in `plan_first` | `y` yes, `a` yes and ask less, `n` no, `q` stop |
| Network, or outside the sandbox | `y` allow once, `n` refuse, `q` stop the turn |
| A file that runs code later | `y` yes, `n` no, `q` stop |
| Keep these changes? | `y` keep all, `c` change something, `n` keep nothing, and `g` go on after a limit, each with Enter. A number such as `1` or `1,2` keeps all and also that build output or what tests left |
| Which of these N do you want to keep? | the numbers to keep, such as `1,3`, `y` all of them, `n` none of them. Your other changes have their own question |
| You stopped it. What about the work so far? | `g` go on, `y` keep anyway, `c` change something, `n` keep nothing, each with Enter |
| Undo | `y` undo, `n` leave it |

`a` answers the ordinary questions that follow, also for actions outside the plan. The frame names what it never answers: the network, commands outside the sandbox, files that run code later, files outside the plan or the project, running a file that was just written, a remote model, private MCP results, starting an app and what to keep at the end.

A command that ended with 0 in the sandbox and has nothing to remark is only counted in "Keep these changes?": its own line stands above. Commands that failed, have a remark or ran elsewhere are listed, at most 12 of each kind.

**Your app.** When a turn made something that you can start, the terminal prints the command after the question. Ask for it ("start it") and the model asks to run it on your machine. The app keeps running while you go on; `/apps` lists the apps with their addresses, `/apps stop` ends the one of this project, and `/apps start` starts one that ended again, after the usual question. All of them end when Konsolai ends. A one-shot run cannot start an app.

The answer has no panel any more. The keys `ui.answer_panel` and `ui.json_max_lines` are still read, so that an old config file stays valid, but they change nothing.

## One-shot

No request, and stdin is a pipe: stdin is the request, capped at 64 KiB. Past that, the tail is dropped and the text ends with `[stdin truncated]`.

```sh
konsolai <<'EOF'
where is the plan gate set?
EOF
```

A request, and stdin is a pipe: stdin is context, capped at 32 KiB, appended after a blank line inside `<stdin>` tags.

```sh
konsolai "review this diff" <<'EOF'
diff --git a/main.go b/main.go
--- a/main.go
+++ b/main.go
@@ -1 +1 @@
-old line
+new line
EOF
```

No request, stdin is a TTY, and stdout is not: the request is read from `/dev/tty`, same 64 KiB cap. Both TTYs and no request is the REPL, above.

Exit codes of a one-shot run:

| Code | Meaning |
| --- | --- |
| 0 | The turn finished |
| 1 | Error: the model was unreachable, returned no answer, or the conversation no longer fits its context |
| 2 | Usage error |
| 3 | Aborted: you quit at an approval prompt |
| 4 | Max steps: the step budget ran out before the task finished, and the turn's last check did not pass. With `agent.flow: try_first` also: the working time ran out. When you keep the changes of a turn that stopped early, the code is 7 |
| 5 | Stopped: the turn was stopped before the task was completed, because the model went round in circles (it repeated a call that was refused or a command that had already run with exit 0 while nothing changed), made steps with no new result (the stall rule), answered with tool-call markup, or with `try_first` a command kept failing the same way or the sandbox was lost; the reason names the last check when there is one. Also: the approved plan names files to change, but nothing was changed |
| 6 | Refused: a code-running write, a run of a file the turn wrote, or, with `--yes` or nobody to ask, a command that needed the network or the machine, was refused; the turn ended without it. With `agent.flow: try_first` also: you kept nothing, or left a file out |
| 7 | Done with warnings: the turn stopped (stall rule or step limit) right after its most recent check passed; the reason names that check. Also: a turn that works first stopped early and you kept the changes; the reason says why it stopped and that nobody checked the whole. A run without tests, or a command whose exit code hides the result (`go test ./... \|\| true`), is no such check |
| 130 | Interrupted (Ctrl-C), also when you then kept the work so far. Also when you stop at the plan of an `auto` turn; then nothing was started |

A session is recorded as `finished` on 0 and 7 (7 keeps its reason), `aborted` on 3 and 130, and `failed` on every other code, including the refused code 6. The separate code-running write confirmation and the "runs a file written earlier in this turn" confirmation are never auto-answered: approve-all and a plan do not cover them, and `--yes` or a non-interactive run refuses them.

## Intents

| Intent | Tools | Plan |
| --- | --- | --- |
| answer | none; the reply is streamed | no |
| lookup | read-only, including a read-only shell and MCP read-only tools | no; a mutating attempt escalates to act once |
| act | all, including the allowed MCP tools; when effort is high, read-only tools and `propose_plan` until the plan is approved | only when effort is high |
| build | read-only tools and `propose_plan` until the plan is approved, then all, including the allowed MCP tools | always; temperature 0.3 |

## Memory

Memory is off when `database.url` is empty. A store error that no retry can fix (wrong schema, refused login) disables it for the process and prints one line. Any other error, such as a database restart, prints that the history is paused; the store is tried again after 1 to 30 seconds, and what happened during the pause is not stored.

- `/history` lists sessions of the current project first, then every other project, newest first. Conversations of teams are not in the list. `/history --here` stays in the current project. The same numbers are `/resume`, `/show`, `/diff`, and the welcome RECENT panel. `/resume <n> "<request>"` continues session n. A chat from the web page shows `chat` instead of a folder, and `/resume` goes on with it as a chat. No command starts one.
- `/history delete <n>` deletes session n of that numbered list: its messages, actions, file changes and turn stats go with it, the project row stays, and facts are never deleted. It asks one typed confirmation before deleting; saying no is a cancelled action (exit 3), not a side effect.
- `/history clear --project|--all [--facts]` clears a whole history after the same typed confirmation. `--project` clears the sessions of the current project (or of the current directory when it is not inside a project); `--all` clears every session of this profile, but not while a team of it works. `--project` leaves the conversations of teams; `--all` deletes them too, with runs that are not over, and the teams stay. Facts are kept by default; `--facts` also deletes the current project's facts (`--project`) or this profile's user facts plus the facts of the cleared projects (`--all`).
- Delete and clear are human actions only: no model tool and no GET route can reach them, and they never touch another profile's sessions.
- `/undo` restores the files changed in the most recent session of this project: what the file tools wrote, what was kept from sandboxed commands and what commands outside the sandbox changed in the project, also deleted files, links and execute bits. A new folder that was kept as a whole, such as `node_modules`, is removed as a whole. A file or folder that changed since is shown and asked about first; with `--yes` it is skipped. It does not restore `.git`, commits, files whose old content was not stored (over 1 MB, or with secrets), or anything else a command outside the sandbox did. On a terminal with colors the question shows the diffs first and then what happens to each file and folder. It says "of an earlier session" when the changes are not from the session you are in. In the web page, "Undo all of it" does the same for the last turn of a session.
- `/remember "<fact>"` stores a user fact. `/remember --project "<fact>"` stores a project fact. `/facts` lists them. `/forget user|project <id>` deletes one.
- `/recall "<query>"` searches the index and does not call the model. `/index` builds that index. `/index status` and `/index clear` report or drop it.

From the shell the same commands are `konsolai /history` and so on. The bare words `history`, `undo`, `facts`, `prune`, `remember`, and `forget` dispatch the same code and print `note: use /<name>`.

## Projects

Sessions of one project share files and notes, see [projects.md](projects.md). It needs a database.

| Command | Does |
| --- | --- |
| `/project` | lists the projects with their sessions, files and folder |
| `/project show [name]` | files, notes, and what the files cost in the last 7 days |
| `/project new <name> [folder]` | makes a project; a folder that is one already gets the name |
| `/project rename <new name>` | |
| `/project note <text>` | adds a note, one of the things that every session should know |
| `/project rules [text\|none]` | shows the notes; with a text it replaces all of them with one, with `none` it removes them |
| `/project add <file> ...`, `/project remove <file name> ...` | shares a copy of a file, or deletes that copy |
| `/project folder <folder\|none>` | gives the project a folder, or takes it away |
| `/project use <name> [session]` | puts this session, or a number of `/history`, into a project |
| `/project leave [session]` | takes it out again |
| `/project delete <name>` | asks, then deletes the project with its files and notes; the sessions stay |

`rename`, `note`, `rules`, `add`, `remove` and `folder` work on the project of this session or folder. `--in <name>` names another one, `--yes` answers the question of `delete`. `/project rules <text>` and `none` need it too when they would replace two notes or more, and say how many. When something in a note looks like a password or a key, it is stored as `[REDACTED:...]` and one line says so. `/project use` before the first message counts for the session that this message starts. The web page cannot run these commands.

## Sub-agents

- `/agents` lists the sub-agents (`agents.mode`) of the current or last turn of this process: id, status (`running`, `done`, `partial`, `failed` or `stopped`), tokens, wall time and task. Without any, it lists the sub-agents of the latest turn of the most recent session. Under the table it says why the turn had them. It only reads, so the web palette runs it too. Since v0.9.0 a NAME column shows when a sub-agent has a name, also for stored runs, and a running sub-agent's tokens are its tokens so far. On a color terminal the REPL also shows the turn's agents as a compact block under the transcript while the turn runs (one line per agent: name, status, current step, tokens, time), printed once in its final state at the end; a piped run, `--plain` and `NO_COLOR` show only the main agent's sub-agent row.
- `/agents rename <id> <name>` (v0.9.0) renames one sub-agent of the current session, for example `/agents rename a2 route map`. The name is lowercased into a slug (`route-map`, at most 32 bytes), must be unique in the session and must not look like another sub-agent's id. A finished sub-agent's name is stored with its run; the id stays the key in frames, storage and the stop route.
- Stop one running sub-agent from the view of the sub-agents on the web page; the main agent and the other sub-agents go on. In the terminal, Ctrl+C stops the whole turn, sub-agents included.

## Teams

`/team <name> <job>` lets a team do a job: a lead splits it, workers do the parts in sealed copies of their own, and you are asked once at the end. The teams are those that you made in the page for the project of this folder, and the YAML cards in your config folder. When both have the same name, the file counts, and `/team` says so. `/team` lists the teams and the open runs of this folder, the same command goes on with an open run, and `/team drop <name>` throws it away. A run that reached a money limit ends with exit code 4 and can go on after you raised the limit on the card. `/set team off` switches teams off. What a team does here is not shown under Teams in the page. See [Teams](teams.md), and [how it works](design/teams.md) with the format of a card.

## Effort

v0.9.0 effort presets: how hard a turn works.

| preset | model | thinking | step limit | sub-agent token budget | sub-agents |
| --- | --- | --- | --- | --- | --- |
| `low` | main model only (no fast model) | off | the lookup limit, for every intent | half of `agents.token_budget` (50000) | not offered |
| `medium` | as before presets | as configured | as configured | `agents.token_budget` (100000) | as `agents.mode` says |
| `max` | as configured | on | doubled | double `agents.token_budget` (200000) | as `agents.mode` says |

- `/set effort low|medium|max` sets the preset for this REPL session, in memory (not written to the config). `/set effort` alone shows it.
- `/effort low|medium|max` sets the preset of the next turn only; `/effort` alone shows the session preset and the waiting one.
- A turn's own preset (`effort` on `POST /api/turns`, the web composer's Effort select) wins over `/effort`, which wins over `/set effort`; without any, a turn runs at `medium`.
- A `think` prefix on the request still turns thinking on.
- The status line of the REPL shows `effort low` or `effort max` when the next turn will not run at medium; the web status line always shows the preset.
- On the web page, selecting an agent keeps the lead session preset; a follow-up sent to a finished or reloaded agent runs at that agent's stored effort with the same read-only tools and remaining budget.

## Export

`export_doc` accepts `html` and `pdf`. The model writes Markdown, then exports it. Mermaid fences render in headless Chromium; the HTML result inlines the SVGs and contains no script. PDF uses the same Chromium. Shell PDF and HTML printers are refused. A docs plan that asks for PDF or HTML has to name `export_doc`.

## MCP servers

`/mcp` (or `/mcp list`) prints one row per configured MCP server: name, transport, enabled or disabled, trust, private marker, cached tool count and known state. It never connects a server: an unused server reads `not connected` and shows no count, while a server that connected earlier keeps its cached state and count. The command never prints a command line, an env value or a header value.

`/mcp tools <name>` connects to that server once and prints one row per tool: name, `read-only` or `mutating` under the server's trust and globs, `allowed` or `hidden` with the rule that hid it (`not in allow`, `deny <glob>`, `trust read_only`), the live `offered` column and the first line of the description capped at 80 characters. `offered` is what the next `act` or `build` turn would send the model: `yes`, or `no:` with the reason (`private (remote main)`, `server disabled`, `not in allow`, `deny <glob>`, `trust read_only`, or `find tool only (inline cap)`); the summary ends with `N offered now`. The inline-cap part counts the inspected server only, so with several servers the real turn can still switch to the find meta-tool, and the column ignores the plan phase: before a required plan is approved the turn sends only the read-only tools and `propose_plan` (plus `mcp_find_tool` above the cap), so direct MCP tools wait for approval. `/mcp test <name>` connects once, lists the tools and prints the latency and the tool count. `/mcp tools` and `/mcp test` print a redacted error that may name the server, but never an env value, a header value or a `${ENV_VAR}` resolution; an unresolved variable is shown by name.

`/set key <model>` stores the key of a model, read with hidden input. `/set key` alone lists the stored keys that no model has any more, by name, and `/set key remove <name>` deletes one. `/set model remove <name>` asks "Delete its key too?" when a key is stored; the default is no, and `--yes` does not answer it.

`/set mcp` edits the servers: `add stdio <name> <command> [args...]`, `add http <name> <url>`, `remove`, `enable`, `disable`, `trust <name> ask|read_only|auto`, `allow`/`deny <name> <glob>`, `strangers <name> yes|no` (for [teams](mcp.md#teams)), and `header`/`env <name> <KEY> <value>`. Adding a stdio server prints the exact command line and asks once. A literal secret is refused; use a `${ENV_VAR}` reference. Every rule (trust, allow, deny, enabled, private, inline cap) is re-read for each request, so a change applies to the next turn; the manager's per-server spec (whether the server was enabled at start, the command, URL and timeout) is fixed at process start, so enabling a previously disabled server or changing its command, URL or timeout needs a restart. See [mcp.md](mcp.md) for setup, trust levels, examples and the threat model, and [configuration.md](configuration.md#mcp-servers) for the field reference.

The agent's file tools refuse to write the active config, its backups and the secrets file: `write_file`, `edit_file` and `export_doc` refuse them with the `/set` pointer, `run_shell` refuses a command that mentions them (redirection, `tee`, `sed -i`, `mv`, `cp`, `truncate` and interpreter writes included), and `read_file` returns a masked view while a secrets read is refused. Only the user's `/set` changes the configuration; `/config show` is the inspection path.

In the REPL on a terminal with colors `/status` also shows the counts that the start screen leaves out: `memory` (facts and sessions) and `models` (how many answer).

`/status` adds a count line and per-server `mcp` rows after `rerank`: the count reads `N configured` until the first server connects and `U/T up` afterwards (or `mcp not configured` with no server), and the rows carry state, transport, trust, tool count, private marker, unresolved env names and one short error, plus `server: tool` lines. `/doctor` adds one `mcp <name>` line per server after the remote-model lines: `✓` connected, disabled or not yet connected, `!` down or an unresolved env variable, with the fix. The welcome shows `mcp N configured` until a server connects and then `U/T up` over the configured servers, and a `--trace` stats line adds `mcp=N` when the turn called an MCP tool.

`/status` and `/doctor` add a `sandbox` row: `active` with the method, or `no sandbox` with the reason. `/doctor` adds the fix. The footer shows `no sandbox` as long as the model's commands run without one. A `memory limit` row says how much all commands and apps may use, and whether systemd keeps it or the weaker way.

`/doctor` adds a `page look` row: the browser with which a turn looks at the page it changed and whether the main model gets the pictures, or why nobody looks (turned off, `plan_first`, no sandbox, no browser).

## Slash commands

The `name` cell is `Command.DisplayNames`. The `args` cell lists `Arg.Name`; optional args are in brackets. The `description` cell is `Command.Summary`. Order is `commands.Default()`. `TestDocsSlashTable` fails when this table drifts.

| name | args | description |
| --- | --- | --- |
| /help | | Show this list of commands |
| /copy | what [n] | Copy the last answer, pair, code block or command |
| /history | [n] [here] | List recent sessions |
| /show | n | Reprint a session's prompts and answers |
| /resume | n request | Continue session n with a new request |
| /new | | Close resumable sessions so the next request starts fresh |
| /exit, /quit | | Leave the REPL |
| /clear | | Clear the screen |
| /cd | dir | Change the working directory |
| /cmd | [clear] [forget] | Toggle shell mode |
| /remote | action | Forget a declined remote confirmation |
| /yes | mode | Auto-approve for this REPL session |
| /trace | mode | Toggle per-call traces |
| /think | mode | Override thinking for this session |
| /model | | Show model, window and endpoint |
| /compact | | Summarize earlier messages in this session |
| /undo | | Restore files changed in recent sessions |
| /diff | [n] | Show file diffs from a session |
| /run | [k] | Run a bash/sh block from the last answer |
| /output | [n] | Reprint the full output of a recent command |
| /status | | Show version, model, database and environment |
| /config | action | Show or write the YAML config |
| /set | [name] [value] | Show or change a setting |
| /mcp | [action] | List, inspect or test MCP servers |
| /models | | Show configured models |
| /theme | [name] | List palettes or apply one |
| /index | [action] | Index the project for recall |
| /recall | query | Search indexed memory without calling the model |
| /remember | fact | Store a fact |
| /facts | | List remembered facts |
| /effort | [preset] | Set the effort of the next turn |
| /agents | | List the sub-agents of the last turn |
| /apps | [action] [id] | List the apps that Konsolai started, stop one, or start one again |
| /project | [action] | Share files and rules between sessions |
| /team | [card] [job] | Let a team do a job, or list the team cards and open runs |
| /forget | scope id | Delete a fact |
| /prune | | Prune old sessions now |
| /stats | [window] | Show calls, tokens, and latency |
| /doctor | | Check config, endpoints, database, and local tools |
| /save | [file] | Write the last answer to a Markdown file |
| /pdf | [file] | Render the last answer to a PDF |
| /explain | | Explain the last failed shell command (set PROMPT_COMMAND="history -a") |

`/stats` shows a cost for each model on another machine that has a price, with today's prices. It prices the calls it lists: all calls of your turns and of their sub-agents, in every profile. A sub-agent counts in the tokens, not as a turn. Consumption on the web page covers one profile only, so the two can differ. Cached tokens are known only for calls that Konsolai stored with an answer.
