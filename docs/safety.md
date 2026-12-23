# Safety model

The plan gate is on for every build turn, and for an act turn only when effort is high. Until `propose_plan` is approved, a mutating tool is rejected with `call propose_plan first`. Before the plan is approved, a build turn (and a high-effort act) offers only read-only tools and `propose_plan`; a change request answered in prose is nudged once to call `propose_plan`. You confirm the plan at the `y` / `n` / `a` / `q` prompt.

After approval, a file write must be one of the plan's files. A shell line must pass `safety.MatchPlan`: a read-only command, a command declared on the plan, a file operation on a planned file, or a git command in the same family as the plan. A match runs with no second prompt.

Anything outside the plan is confirmed again. `a` (approve the rest) does not cover that second prompt, except an outside-plan shell command after `a`, which runs and is marked outside the plan. `--yes`, and `/yes on` in the REPL, approve ordinary actions without a prompt. An outside-plan action under `--yes` still prints a warning.

`--yes` and approve-all never answer a consent that sends data off the machine. The remote-model confirmation and the private MCP server question are never auto-answered: an interactive run asks the explicit y/N question, a non-interactive run refuses, and the answer is remembered for the process. The remote-model answer covers one host: a model on another host asks again. A non-interactive run that intentionally uses a remote model needs the explicit `--allow-remote` command-line flag (not a config key); `privacy.allow_remote: false` still refuses before anything is sent. The page's "Don't ask" approval mode excludes the same questions.

When the plan gate is off, each mutating action is confirmed the same way.

`read_file` may open any user-readable path except the sensitive denylist: `~/.ssh`, `~/.gnupg`, `~/.aws`, `~/.azure`, `~/.kube`, `~/.docker`, `~/.password-store`, `~/.config/gh`, `~/.config/gcloud`, `~/.mozilla`, `~/.local/share/keyrings`, browser profiles under `~/.config` (`BraveSoftware`, `google-chrome`, `chromium`), `~/.config/konsolai`, `.netrc`, `.pgpass`, `.git-credentials`, names starting with `id_`, extensions `.key`, `.pem`, `.p12`, `.pfx`, `.kdbx`, and `/proc/<pid>/environ`. `safety.extra_read_deny` adds prefixes. The web folder browser refuses the same directories.

A shell command runs without a question only when it is known to be read-only: the program is on a fixed list, named without a path or from a system directory, and every option is on that program's list. An unknown or shortened option, `env` with arguments, a program run from the project, or a construct that hides a second command makes it mutating. Paths are checked after quotes, variables and globs are expanded; a command whose path is only known when the shell runs, or a recursive search over a directory that holds sensitive ones, asks first. This is a text check, not a sandbox: an allowed command still runs as you.

Writes (`write_file`, `edit_file`, `export_doc`) stay inside the project root. An absolute or `~` path named in the request is added as an extra root, and so is an absolute or `~` path from an approved plan, including its parent directories under the home directory. Those extras are refused under `~/.ssh`, `~/.gnupg`, `~/.config`, and `~/.local/share/keyrings`.

A named root named as `~/<dir>` (or an absolute path) in the request, and a planned file's directory, join the project root as allowed write roots. The shell uses the same roots: the `cwd` argument and every path-like word of the command are first expanded once (`~`), normalised (`..`) and resolved physically (symlinks), and are accepted only when the result stays inside the project, named or plan root; otherwise the historical `denied by rule tilde` / `denied by rule escape` / `cwd outside the project` messages are unchanged. A quoted literal is one shell word, so `node -p "'a' + ' / ' + 'b'"` is not read as the absolute path `/`. A leading `cd R && ...` and `mkdir -p R && cd R && ...` run with `cwd=R` when `R` is an allowed named/plan root; a `cd` anywhere else still gets the `do not use cd; set the cwd argument instead` refusal. Outside roots, prefix-sharing paths, symlinks pointing out, `..` leaving a root, `/` or a sensitive home directory as cwd, sudo/su/doas, the sensitive denylist and the config/secrets/.git/code-running protections stay refused exactly as before.

`sudo`, `doas`, `su`, and `pkexec` are refused. The model is told to list them for you under `finish`, as `Run these yourself:`. The command denylist also refuses recursive `rm` / `chmod` / `chown` of `/` or the home directory, `mkfs`, `wipefs`, `dd` onto a device, redirection onto a disk device, a curl or wget pipe into a shell, a fork bomb, and `shutdown` / `reboot` / `poweroff` / `halt`. `safety.extra_command_deny` adds substrings.

## Shell process groups

A `run_shell` call runs in its own process group. When the call returns (a normal exit, a nonzero exit or `timeout_sec`) and when the turn ends, is cancelled or is stopped, the whole group is terminated: SIGTERM first, then SIGKILL for anything still alive after a short bounded grace. A child started with `&` (a dev server, a watcher, a background job that redirected its output) therefore does not survive the call that started it. A child that detaches itself into a new session or process group with `setsid`/`daemon()` is outside the group and is not covered. The tool runs `bash`, so this is the Unix behaviour; on a platform without Unix process groups the fallback terminates only the direct process and background children may survive.

`redact.String` and `redact.JSON` run before a message or action is stored. They mask private keys, AWS and GitHub tokens, Slack tokens, `sk-` keys, JWTs, bearer tokens, URL passwords, and assignment lines that look like secrets. Reads of sensitive paths (`.env`, key and certificate files) mask values and keep the first four characters. The trajectory's model-call rows (`llm_calls`: tool-call arguments and reasoning text) go through the same redaction before they are stored, and so do the live web frames that carry tool arguments, command output, model calls and reasoning. File diffs are not masked: they show your own file. A secret in a form the patterns do not know is not masked anywhere.

`read_file` and `search` treat the active configuration (including a `--config` path), its `config.yaml.bak-*` backups and `~/.config/konsolai/secrets` as protected: reads and matches return the masked view, with MCP `command`/`args`/`env`/`headers` and MCP/database hostnames hidden; the secrets file is refused or skipped with a marker. Writes and shell commands that name any of these paths are refused, because the configuration is changed only through `/set` and viewed with `/config show`.

## What can run without a question

By default, nothing that changes your files runs until you answer y. Build and high-effort turns also need plan approval. --yes, approve: all_safe and answering all remove the question.

These run without asking:

- `--yes` on the command line, `approve: all_safe` in the configuration, answering `all` to a question, `/yes` in the REPL, and "Don't ask" in the web composer.
- Read-only shell commands (the read-only check in `internal/safety/readonly.go`).
- Read-only MCP tools.
- `web_fetch` to hosts on the allow-list. Fetched text reaches the model inside a fence that marks it as data. A redirect may not leave the allow-list, a page you approved may not redirect to a private address, and the address is checked again when the connection opens (not through an HTTP proxy, which resolves the name itself).
- The automatic history and RAG stores, when a database is configured. Recall finds only what was stored in the same project. Deleting or clearing sessions, and the retention, also delete the recall copies of their turns and summaries; indexed web pages belong to no session and go with the retention.
- Slash commands you type yourself that write (`/config init`, `/save`, `/set`, `/undo`), because typing them is the request.

These are never approved automatically, not even with `--yes`, `approve: all_safe` or `all`:

- A write that can run code later (see Code-running paths).
- Running a file the agent wrote earlier in the same turn.
- The confirmation before a request goes to a remote model.
- The consent for a private MCP server.

## Code-running paths

Some writes can run code later: build and task files (`Makefile`, `justfile`, `pyproject.toml`, `build.rs`, CI workflows, hooks, `.envrc`), anything under a root `scripts/` directory, `package.json` changes to `scripts`, `bin`, `type` or `main`, and project-relative globs in `safety.extra_sensitive_paths` (case-insensitive). A new file under those paths counts too. The same rule applies to file tools, exports, plans listing such files, and the statically visible write targets of a shell line (redirections, `tee`, `sed -i`, `mv`/`cp`/`ln`/`install`/`truncate`, `dd of=`, and interpreter writes).

- **Never writable:** git metadata (`.git`, a gitdir pointer, `commondir`, git config writes, `git init --template`, `git update-index --chmod`). The agent refuses with "this is git metadata; the user changes it themselves"; reads stay as today.
- **Confirm separately:** a code-running write gets its own prompt naming the file and reason, after the plan/outside-plan decision. Plan approval and `a` (approve all) do not cover it. With `--yes` or a non-interactive run it is refused and recorded as a tool error.
- Safe writes (source, `go.mod`, README, tests, `.gitignore`, dependency-only `package.json`) keep the normal path. The install note for `npm/pip/go/cargo install` is shown in the preview without blocking.

## Running a file written earlier in the turn

A shell command that executes a file the agent wrote or edited earlier in the same turn asks for its own confirmation. Covered forms: `./file`, `bash|sh|python|node <file>`, `make` when the Makefile was written this turn, and `npm run` when the package.json was written this turn. The question names the file and says it runs a file written earlier in this turn. It is never auto-answered: approve-all and a plan approval do not cover it, and `--yes` or a non-interactive run refuses it. Run targets are resolved against the command's effective working directory (including an explicit `cwd` or a rewritten leading `cd`), then physically with symlinks, before comparing with the per-turn written set. Files created by a shell redirect, `tee`, `sed -i`, or a `cp`/`mv`/`ln`/`install`/`truncate` destination earlier in the turn count as written. Running a file that was not written this turn, or reading one with `cat`/`ls`, does not ask.

A one-shot turn that ends with a code-running write or a run-after-write refused by `--yes`, a non-interactive run, or the user exits with code 6 (refused). A turn without such a refusal keeps its previous code; the answer text still states what was refused.

An approved root stops at the file's parent on purpose. A path above it, such as the folder that contains the approved root, is still refused; the message names the approved root and says that naming the folder in the request grants it.

## Scouts (v0.8.0)

Scouts are read-only child agents the main agent may start with the `scout` tool when `agents.enabled` is true (off by default). Each one runs under the parent's `safety.Guard`: the same project root and extra roots, the same sensitive denylist, the same masked view of the config file and the same refusal of the secrets file.

- Tools: exactly `read_file`, `list_dir`, `find_files`, `search`, `outline`, `run_shell`, `web_fetch` and `finish`, plus `recall` when RAG is on and the MCP tools of the turn that declare every call read-only. A call to any other tool, such as `write_file` asked for by a prompt injection, fails as an unknown tool. A scout has no `scout` tool, so a scout cannot start scouts (`agents.depth` is fixed at 1).
- `run_shell` is forced read-only: a mutating command is refused as a tool error the scout sees, and it never escalates the turn.
- The file tools and the shell read inside the project root and the turn's extra roots only, a narrower rule than the parent's `read_file`, which may read any user-readable path outside the denylist.
- A scout never asks a question. Every confirmation it would need (an ordinary action, a forced one, a code-running write, a run of a written file) is refused, and the page shows no question frame. Changing the approval mode while a scout runs does not change it.
- Remote models: the scout model must share the main model's host or be a loopback or private host, checked at `/set` and again at run time. A scout never asks the remote question; on a remote model it runs only when this process already agreed to that host, under the same `privacy.*` rules, and its tokens count toward `privacy.session_token_cap`.
- Each scout has a token budget (`agents.token_budget`) checked before every model call, and a step limit. A scout over either stops and returns a summary marked partial.
- The scout's summary is capped and masked before the main agent sees it, and its stored transcript and its trace lines go through the same redaction as the main agent's. Its live web frames (tool arguments, command output, `model_call` tool calls and reasoning) are masked like the main agent's. Scout runs are stored apart from the session history (the `agent_runs` table) and are never resumed or undone.
- Ctrl+C or Stop cancels the turn and every scout. On the web page one scout can be stopped alone; the main agent receives that scout's partial summary.
