# Safety model

By default a turn works in the sandbox first and asks at the end: see [Work first, ask at the end](#work-first-ask-at-the-end). With `agent.flow: plan_first`, and wherever that is not possible (no sandbox, `--yes`, nobody to answer), the plan gate below applies. It is on for every build turn, and for an act turn only when effort is high. Until `propose_plan` is approved, a mutating tool is rejected with `call propose_plan first`. Before the plan is approved, a build turn (and a high-effort act) offers only read-only tools and `propose_plan`; a change request answered in prose is nudged once to call `propose_plan`. You confirm the plan at the `y` / `n` / `a` / `q` prompt.

After approval, a file write must be one of the plan's files. A shell line must pass `safety.MatchPlan`: a read-only command, a command declared on the plan, a file operation on a planned file, or a git command in the same family as the plan. A match runs with no second prompt.

When the approved plan names files to change and the turn changes no file, it ends with "The plan was approved, but nothing was changed" and exit code 5. Konsolai compares the files themselves, so a file that was changed and changed back counts as not changed. A plan that names no file, and a turn that changed another file instead, end as usual.

Anything outside the plan is confirmed again. `a` (approve the rest) does not cover that second prompt, except an outside-plan shell command after `a`, which runs and is marked outside the plan. `--yes`, and `/yes on` in the REPL, approve ordinary actions without a prompt. An outside-plan action under `--yes` still prints a warning.

`--yes` and approve-all never answer a consent that sends data off the machine. The remote-model confirmation and the private MCP server question are never auto-answered: an interactive run asks the explicit y/N question, a non-interactive run refuses, and the answer is remembered for the process. The remote-model answer covers one host: a model on another host asks again. On the web page several chats can run at once, so each asks for itself: an answer about a remote model, a web search or a private MCP server counts for the chat that showed the question, and a stop there is no answer. Only **Always for this host**, an answer about a remote model, counts for every chat. See also [Remote models](#remote-models). A non-interactive run that intentionally uses a remote model needs the explicit `--allow-remote` command-line flag (not a config key); `privacy.allow_remote: false` still refuses before anything is sent. The page's "Don't ask" approval mode excludes the same questions.

When the plan gate is off, each mutating action is confirmed the same way.

`read_file` may open any user-readable path except the sensitive denylist: `~/.ssh`, `~/.gnupg`, `~/.aws`, `~/.azure`, `~/.kube`, `~/.docker`, `~/.password-store`, `~/.config/gh`, `~/.config/gcloud`, `~/.mozilla`, `~/.local/share/keyrings`, browser profiles under `~/.config` (`BraveSoftware`, `google-chrome`, `chromium`), `~/.config/konsolai`, `.netrc`, `.pgpass`, `.git-credentials`, names starting with `id_`, extensions `.key`, `.pem`, `.p12`, `.pfx`, `.kdbx`, and `/proc/<pid>/environ`. `safety.extra_read_deny` adds prefixes. The web folder browser refuses the same directories.

A shell command runs without a question only when it is known to be read-only: the program is on a fixed list, named without a path or from a system directory, and every option is on that program's list. An unknown or shortened option, `env` with arguments, a program run from the project, or a construct that hides a second command makes it mutating. Paths are checked after quotes, variables and globs are expanded; a command whose path is only known when the shell runs, or a recursive search over a directory that holds sensitive ones, asks first. This is a text check, not a sandbox: an allowed command still runs as you.

Writes (`write_file`, `edit_file`, `export_doc`) stay inside the project root. An absolute or `~` path named in the request is added as an extra root, and so is an absolute or `~` path from an approved plan, including its parent directories under the home directory. Those extras are refused under `~/.ssh`, `~/.gnupg`, `~/.config`, and `~/.local/share/keyrings`.

A named root named as `~/<dir>` (or an absolute path) in the request, and a planned file's directory, join the project root as allowed write roots. The shell uses the same roots: the `cwd` argument and every path-like word of the command are first expanded once (`~`), normalised (`..`) and resolved physically (symlinks), and are accepted only when the result stays inside the project, named or plan root; otherwise the historical `denied by rule tilde` / `denied by rule escape` / `cwd outside the project` messages are unchanged. A quoted literal is one shell word, so `node -p "'a' + ' / ' + 'b'"` is not read as the absolute path `/`. The text of a here-document is data too when it only goes to a file or to a program such as `cat`, `tee` or `grep`: it names no path, so a comment like `/* ... */` in it does not count as a folder outside the project. What the shell runs in such a text, `$(...)` and backticks, is checked, and so is the whole text when a shell, an interpreter or any other program reads it, or when Konsolai cannot tell. A leading `cd R && ...` and `mkdir -p R && cd R && ...` run with `cwd=R` when `R` is an allowed named/plan root; a `cd` anywhere else still gets the `do not use cd; set the cwd argument instead` refusal. Outside roots, prefix-sharing paths, symlinks pointing out, `..` leaving a root, `/` or a sensitive home directory as cwd, sudo/su/doas, the sensitive denylist and the config/secrets/.git/code-running protections stay refused exactly as before.

`sudo`, `doas`, `su`, and `pkexec` are refused. The model is told to list them for you under `finish`, as `Run these yourself:`. The command denylist also refuses recursive `rm` / `chmod` / `chown` of `/` or the home directory, `mkfs`, `wipefs`, `dd` onto a device, redirection onto a disk device, a curl or wget pipe into a shell, a fork bomb, and `shutdown` / `reboot` / `poweroff` / `halt`. `safety.extra_command_deny` adds substrings.

## Shell sandbox (Linux)

You approve the plan, and Linux enforces it. Every `run_shell` command from the model runs in bubblewrap. Commands you type yourself (`!cmd`, `/cmd`) do not.

Inside the sandbox a command has no network, not even localhost, a private home folder and only a short list of environment variables. Your real home is not there, except the project and read-only program folders. A command's writes go to a staging layer, one for the whole turn, so a later offline command sees earlier build output.

**What reaches the project**

- After each command, when all its processes are dead, only the files of the approved plan are copied out. A planned file that became a link is refused. Every copied file is stored as a snapshot with its diff first, like an `edit_file` change, so Changes and `/undo` cover it. If that record cannot be written, the file is not copied.
- A planned file that can run code later, or whose diff cannot show everything (hidden characters, code behind a long run of spaces, binary content), is held: you see why and the diff, and answer for that file alone.
- At the end of the turn, one question lists the other changed files by top folder. Files in `.git` are never offered. Files that can run code later stand first in their group, with that reason, and their diffs are shown with the question. A new folder that git ignores, and a new one of installed packages, is kept as one record whatever its size, and `/undo` removes it. More than 500 changed files in any other folder are refused (for folders of installed packages see "More than 500 changed files" below), and so is a link that leaves its folder, except one to another package in `node_modules` (see below). `python -m venv` therefore loses its `bin/python` link; `python -m venv --copies` works.
- **Caches of Python.** `__pycache__`, `.pytest_cache`, `.mypy_cache` and `.ruff_cache` are never offered, wherever they are in the project and whatever command wrote or deleted them. The line "Left out" names them. One in which git tracks a file is like any other folder: each changed file is offered. Inside a folder of installed packages, what a command with network left in such a cache is a part of the packages.
- **Build output.** A new folder named `dist`, `build`, `out`, `.next`, `.nuxt`, `.svelte-kit` or `coverage` that a command made, and in which git tracks nothing, is one line in the last question, with the number of files and the command. The same yes keeps it. Long files in it are not listed. Files that can run code later are still rows of that question, and links, hidden characters and programs still get their own. A folder that git ignores is one line too, with the words "git ignores it", when commands without network made every file in it in this turn. It is kept as one record, and `/undo` removes it. Pictures and other files that are no text have no question there. Otherwise it has its own question: when it was there before, when a command with network made something in it, or when Konsolai is not sure. A `coverage` folder with a report is left out like a cache.
- **Installed packages.** What waits in a folder of installed packages (`node_modules`, `vendor`, `.venv` and similar) is never asked about folder by folder. This also holds without git, and when git does not ignore the folder. Both flows sort it like this:
  - **Not a folder that git tracks.** When git tracks at least one file in such a folder, often `vendor`, it works like any other folder of the project: each changed file is offered with its diff, the limit of 500 files applies to it, and only the caches of Python are left out as tool caches. The question about the network says so. When there is a repository and git cannot answer, the folder counts as tracked.
  - **One install, one line.** What one plain install that you approved left there needs no question of its own, while no later command changed it. The last question has one line for it: the command, and how many packages, files and programs it brought. When it replaced or deleted files of packages that were there before, a second line says how many. The question about the network says that the last question covers this.
  - **Plain** means one command of npm, pnpm, yarn, bun, pip, uv, poetry or composer that ended without an error: only written-out words, no second command or variable, no package from a local path, and only flags that Konsolai knows. `2>&1` and one `| tail` with a line count (`-20` or `-n 20`) may stand at the end, because models cut long output like that and it changes nothing about the install. Any other pipe is a second command. A package from git or from a web address is plain only with npm, whose lock file shows it. The command is not plain when something of this turn could run in it, such as install scripts that the turn wrote into `package.json`, or an `.npmrc` it wrote. go, cargo and bundle are never plain.
  - **The rest is one question.** Everything else that is new there is asked about once: each reason stands there one time, with the number of packages, files and programs and then the names. Programs, such as those in `.bin`, are only counted. This covers what the model or an offline command made, what a longer command with network brought, and what changed after its download, also when size and time stayed the same. A package counts as a whole: one changed file asks about all of it. A no leaves out those packages and keeps the others.
  - A file that an offline command changed in a package from before the turn keeps its diff, like any other file.
  - **More than 500 changed files.** An update can change thousands of files in packages that were there before. A copy of only a part of them would mix two installs. So when a plain install changes more than 500 files there, not counting those of new packages, the whole folder stays as it is in your project, also without the new packages and the programs in `.bin`. The same happens when one of these files is larger than 16 MB, or all of them together are larger than 256 MB, because such files are not copied either. `package.json`, the lock file and the code are offered as usual.
    - The last question names the folder, the number of files, and the command that you run after keeping. With a lock file it is the install of that package manager, such as `npm install`, with `--ignore-scripts`, `--legacy-peer-deps` or `--force` when the approved command had them. Without a lock file it is the approved command itself. The command is printed again at the end, and the history tells the model that the project has the old packages until you run it.
    - The last check of `try_first` runs with the new packages, and says that they are not copied. Until you run the command, the same check can fail in your project.
    - `/undo` takes back what was kept, but not what you installed yourself.
    - When no plain install changed the folder, there is no command that brings the changes back. The folder is then refused as a whole.
  - **Tool caches** that an offline command wrote are not offered: `.cache`, `.vite`, `.vite-temp`, `.vitest-cache` and the caches of Python in a folder of installed packages. One line says that they were left out, and the last check of `try_first` runs without them.
  - **Lock files.** A lock file that such an install left needs no question of its own, however long it is. The same holds for a `package-lock.json` or `npm-shrinkwrap.json` that any other command with network left: Konsolai reads the file itself, so it does not matter what else the command did. It then belongs to the one question about the packages, without its diff; when no package waits, it is a line of the last question. For these two files the line says how many packages it lists or adds, at which servers their addresses are, and how many have an install script. It asks, and shows only these entries, when a package comes from git, a file, plain http, or a server other than registry.npmjs.org and the registries that the project's `.npmrc` named before the turn. Also asked about: an entry that does not say where it comes from, links to local folders, which npm writes for workspaces, and a file that cannot be read. Other lock files are not read: one that a plain install left is only counted, and any other shows its diff. A lock file that the model or an offline command changed is shown like any other file.
  - **Limit: the npm cache.** The line about `package-lock.json` says only what that file lists. It never says where the files were downloaded from. All commands with network in one project share one npm cache. A longer command that you approved earlier, also in an earlier turn, can leave files there, and a later plain `npm install` can take them from the cache instead of the server. npm compares them with the checksum in the lock file only when the lock file already has one for that package. To rule this out, delete `~/.cache/konsolai/sandbox` before the install, while no Konsolai runs.
  - No question shows the content of the packages. The line says who put them there, not that they are harmless. An install script runs during the install, with network, as the question about the network says.
- **Links between packages.** The programs of installed packages are links such as `node_modules/.bin/tool -> ../tool/cli.js`. Such a link is kept, in both flows, under these rules:
  - The link and its target are in the same `node_modules` of the project: the first one on the path. A link to a place outside it, to `.git` or with an absolute target is refused as before.
  - The package is in the project already, or you keep it with the same answer. Otherwise the link is left out, and Konsolai names it with the reason: in the question at the end with `try_first`, in the list after your answer with a plan. A new folder that would hold nothing else is not made.
  - A new `.bin` keeps no link whose way goes through another link. The program of a package that `node_modules` itself only links to, as npm does for workspaces, is therefore missing after the first install. When `.bin` was there before, such a link is kept as long as it stays in the project.
  - These links are written last, after all packages, and each is checked again against the real files at that moment. When one no longer leads anywhere, `try_first` copies nothing and asks again; with a plan only that link is left out and named.
  - The last check of `try_first` sees exactly the links that are kept. The questions count them as programs, and `/undo` removes them too.
- What was not kept or was refused is shown in one short list per turn. That list is not stored with the session.
- Your own edit of a file while a command runs wins. A timeout still keeps the planned files; a cancel keeps nothing.
- `git add`, `git commit` and other plain git commands run alone in a fresh copy of the project and may change `.git`, except hooks and settings. If such a command also changes project files, all of it is kept or nothing. Signed commits and repositories whose settings start other programs need a yes to run outside.

**What asks for one command**

| Command | Where a yes runs it |
|---|---|
| Needs the network or localhost | In the sandbox, with all network open, including localhost. It can send the project's files out. |
| Uses a path outside the project, or a tool that works with your services or keys (`docker`, `ssh`, `gh`) | Outside the sandbox, with your full access |
| Any command, when no sandbox can start | Outside the sandbox, with your full access |

A yes counts for one command. "All", the plan, `--yes` and "Don't ask" never give it. A command with network sees the real project, not the files that wait in the layer, except those that the question shows (see "Adding a dependency" below). It is refused before it starts when it names another waiting file or its package manager would read one, and when it writes one anyway, nothing it wrote is taken. Offline commands cannot write to the caches it uses. Before Linux 6.12 the kernel cannot close the desktop's sockets to such a command; the question then says that it could type into your other windows.

Host checks (`ps`, `ss`, `systemctl status` and similar) run outside without a question when every part of the line is on the read-only list. They use system programs that only root can change, and a clean environment.

**With `--yes`** nobody is asked. With a plan, files outside it are dropped and listed. Without a plan they are kept, except files that can run code later. A command that needs the network or the host is refused, and the run ends with exit code 6. When the sandbox cannot start on Linux, `--yes` refuses every shell command; set `safety.sandbox: off` to accept the risk. `/yes` in the REPL is different: you are there, so these questions are still asked.

**Sub-agents** each get their own sandbox. It keeps nothing, has no network and never asks. Without a sandbox a sub-agent has no shell.

**When there is no sandbox** Konsolai says so and never hides it. If bubblewrap is missing, or AppArmor blocks it (Ubuntu 24.04, for example), `/doctor` and the line above the message box of the page name the reason and the fix, the start screen of the terminal names the reason, the footer shows `no sandbox`, and every command asks, also one that only looks and one of an approved plan. The fix for AppArmor is one command: a rule that lets only Konsolai, and what it starts, make a sandbox. It stays after a reboot. Other programs of yours stay blocked. A project folder that is, or contains, your home folder cannot be sandboxed either.

macOS has no sandbox, `safety.sandbox: off` turns it off, and inside a container bubblewrap usually cannot start; the text is then `container, no inner sandbox`, and the container is the only wall. In these three cases commands run on your machine, or in the container. Unless you skip the questions, nothing changes without your yes, to the plan or to the command. Commands that only look do not ask. With `--yes` nobody is asked: commands run and change things, also with network. Only a file that can run code later, and running a file written in the same turn, are refused. [Without a sandbox](install.md#without-a-sandbox) has all cases in one table.

**Limits**

- It shares the Linux kernel. A kernel bug can break it. It is not a virtual machine.
- It cannot detect bad code inside a planned file. The diff is your only defense: read it before you run the file.
- A command can read the whole project, including secrets such as `.env`. Offline it cannot send them, but its output goes to the model, and a command with network can send them anywhere. The question about the network then says "It can read .env".
- **`.env` and package installs.** A command with network that only installs, updates or removes packages (see "Plain" above, also when install scripts of this turn could run in it) does not see `.env` and `.env.*`, at any depth. It finds an empty file there that it cannot change, and the question says so. A project whose install script needs a value from `.env` can therefore fail there. `.env.example`, `.env.sample` and `.env.template` stay visible, and so does `.npmrc`, which can hold a token, because the package manager needs it. A folder with such a name is not hidden, only the `.env` files in it. A key that you committed stays readable in `.git`, and one in a file with another name is not hidden.
- MCP servers, `web_fetch`, `export_doc` and the file tools run outside it, under their own rules.
- Disk use is limited: 2 GiB per turn, 4 GiB for the project's caches, and at least 1 GiB must stay free. A command over the limit is stopped, all unkept files of the turn are gone, and the caches can be emptied. It is checked while a command runs, when it ends and before the next one, so a very fast command can pass the limit for a moment.
- **Settings of git.** `.git/config` can hold a token, so commands see a cleaned copy, see [Settings of git](#settings-of-git).
- Memory and the number of processes are limited, see [Memory limit](#memory-limit). There is no hard limit on the CPU: with systemd the model's commands only give way to your other programs.
- `/undo` does not cover `.git`, or what a command did over the network or outside your project. For project files that a command outside the sandbox changed see below.
- **What a command can see of you.** Your login name, full name, home folder and the name of the computer are not in the environment, the user list, the process list or the host name of the sandbox: it says `user`, `/box/home` and `localhost`. The options of the sandbox, such as your git name and email, are not on a command line that other programs can read. Git gets your name and email only when it runs as a command of its own, so that a commit has the right author; any other command sees `user <user@localhost>`. What stays visible: the path of your project and of program folders in your home folder, which often contain your login name, and what is in the project itself, such as the authors in the git history and other names in `/etc/hosts`. A command that you allow outside the sandbox, and a look at the machine such as `ps`, sees all of it.

**Commands outside the sandbox**

In the page the yes to such a command is held for one second, and one sentence says what the command changes. A command that only gets the network needs that too when it is a database program.

A command that runs on your machine, because you allowed it or because there is no sandbox, writes to the project itself. Konsolai compares the project before and after it. Each file that it changed, made or deleted is recorded with its diff like an `edit_file` change, so Changes shows it and `/undo` takes it back, also when the command failed or was stopped.

- Left out are `.git`, what git ignores, folders of installed packages and other repositories inside the project. Without git, the usual folders of tools and builds are left out (`node_modules`, `dist`, `build`, `target`, `vendor` and similar). `/undo` does not cover changes there, and nothing names them.
- Some changes have no record: a file above 1 MB before the command or 16 MB after it, a link, more than 500 changed files, more than 64 MB of text, or a file that could not be read in the short time before the command. Konsolai names them: "this command changed files that /undo does not cover". In a project of more than 50,000 files it says that nothing could be compared.
- What you or another program change in the same moment counts as a change of the command.
- A program that the command leaves running can change files later. That has no record, and neither has what a started app writes, or a command that you type yourself.
- A file that also waits in the sandbox keeps its waiting version. The last question then says that the project's file is another one.

## Work first, ask at the end

With `agent.flow: auto`, the default, or `try_first`, an act or build turn has no plan that gives permission. The model edits, runs commands and fixes what fails in the sandbox at once. Nothing reaches your project until you answer one question at the end. `/set flow plan_first` goes back to the plan gate, which is everything above.

**A plan first, with `auto`.** `try_first` never does this. The question "Build it like this?" can come before the first change. It never answers itself, also not with `--yes`, and a yes gives no permission: the network, the machine and the changes at the end are asked about as always. After Stop nothing was started and nothing has changed.

**When your message says to wait.** With `auto` and `try_first`, a message such as "Then wait for my confirmation before writing code" or "No code before I say yes" gets an answer and nothing else. That turn has no tool that changes a file, runs a command or installs something, so nothing is asked at its end. A yes in your next message ("yes", "go ahead", "ok, but on port 4000") starts the work without a second question about the plan. `continue` after a failed turn still waits. Konsolai recognizes this in English and French when it is about the code as a whole; "wait before starting the server" is about one step only. For other words and languages the model has the same rule in its instructions.

**During the turn**

- What `write_file` and `edit_file` change in the project waits in the sandbox too, and every file tool and offline command sees it. A write outside the project folder asks and writes directly, as with a plan.
- MCP servers and sub-agents see only your real project. An MCP tool that would write a file in the project is refused, also when nobody can tell where a relative path of its server leads. A server that is reached over the network on another machine is not concerned.
- Git commands that write work until the first change waits, so "create a branch, then fix this" works. After that they are refused; read-only git always works. After you keep the changes, send "commit these changes".
- A command that needs the network still asks. It sees your project without the waiting changes, except those you agree to give it.

**Adding a dependency.** A command with network starts from your real project, so an install would lose the `package.json` that waits. The model therefore names the waiting files that the command needs, and you get one question with:

- the command, and the folder it runs in,
- the diff of every file it gets, as it is. This text is only shown, never stored, logged or sent to a model. A diff above 400 lines that an earlier command with network wrote, such as a lock file, is only named, and the question says so,
- each folder of installed packages it gets, such as `node_modules` or `vendor`, with the number of files. These files are not shown one by one: earlier commands with network that you allowed left them like this. Such a folder is given whole or not at all, without the caches that a build or Python left in it (`.cache`, `.vite`, `.vitest-cache`, `__pycache__` and the others named above): those are listed as not seen,
- a lock file that does not exist yet, when it is the one that the package manager of this command writes, such as `package-lock.json` for the first `npm install`. The question says that the command will write it,
- the waiting files it does not see. What an earlier download brought is listed apart: the command can replace it,
- each of the given files that can run code or scripts with network, such as the install scripts of `package.json` and the scripts the command starts, the packages it lets run theirs, `.npmrc`, `setup.py`, a build file, or any file that the command names and can run, also when the shell puts its name together from a variable or `{a,b}`. A `package.json` that did not change is not a waiting file, so the question does not look into it. What the scripts inside an installed package do is not shown either.

The yes counts for this one command and exactly these versions. When a file changes before the command starts, in the sandbox or in your project, nothing runs and you are asked again. What the command writes stays in the sandbox until the question at the end. If it changes a waiting file it did not see, nothing it wrote is taken. If it needs a file that the model did not name, it is refused with the reason and nothing is lost. A clean install such as `rm -rf node_modules && npm install` also deletes the caches in there, so they must be named too or deleted without network first. Outside folders of installed packages, links, binary files, more than 50 files and more than 256 KiB of diffs cannot be given. A path that was a file in your project and is now a folder, or the other way round, can be neither given nor kept; the question at the end lists it. A command outside the sandbox never gets waiting files.

**What to look at first.** A file that can run code later and a diff above 400 lines or 64 KiB have no question of their own. They are the first rows of the last question, in the color of a warning, with the reason in words: `can run code later`, `808 lines`, or both. Their diffs are shown like those of the other files. One yes keeps them all. To leave one out, choose Change something and say so.

**Before the question** each of these needs its own yes: a link that can run code later, a git hook (`.husky/`, `lefthook.yml`, `.pre-commit-config.yaml`), hidden characters, a program or another file that is no text, a diff that is too large to show, what no longer fits in 2 MiB of diffs for all files, each new folder that git ignores, except folders of installed packages, build output and what tests left (see below), and a lock file with packages from elsewhere. Everything in folders of installed packages that no plain install left is one more question (see "Installed packages" above). The first install of a test runner with a new test script therefore asks twice: the command with network, and the last question, with `package.json` as its first row. One such file is a question of its own. Two or more are one list, each with its path and the reason: you name the numbers of those to keep. New SQLite databases in the same top folder, with their `-wal` and `-shm` files, share one number, and the name of each file stands below it. This holds only when the name and the content are those of a database and the file cannot be executed. The question also says where your other changes are: in the next question, or covered by the yes you gave. No file is kept without being named there. A no leaves out only that file, or those packages. The turn then ends with exit code 6.

**Build output** that commands made in this turn is not kept, because a build makes it again. That is a folder with the name `.next`, `.nuxt`, `.svelte-kit`, `dist`, `build`, `out`, `target` or `coverage` that is new or that git ignores, and `*.tsbuildinfo`. It is one line in the last question, with the number of files, how many of them no diff can show, and the command that made it. If you want it, name its number (terminal) or select it (page), and the whole folder is kept. A folder is not treated like that when git tracks a file in it, when the model wrote one of its files itself, or when it holds what looks like a file that this turn deleted from your project: then its files are asked about like all others.

**What test commands left**, such as cookies, logs and saved responses, is a line of its own and not kept either, unless you name it. A folder `scratch` that the project did not have before counts the same: models put their own tries there. A program in it, a file that runs code later or one with invisible characters is still a question of its own. In a team it stays in the copy of the worker. The model is told to put such files into a scratch folder outside the project. In both cases a yes counts until the file, your own version of it, or the content of the folder changes. The question about a folder also lists what is never copied with it, such as links that lead out of it; the last check does not see those either. It also says how many links to other packages the folder has (see "Links between packages" above). More than 60 spaces in a line count as hidden text when code can follow them, not when only the end of a comment does: `*/`, `-->`, or a closing `#` or `|`. The diff names the spaces in both cases.

**The last check.** The model names the command that shows best that the result works. Konsolai runs it again, offline, in a new sandbox that holds your project and exactly the files you are about to be asked about, with an empty home and `/tmp`. You see the command, whether it passed, the exit code of a failure and the last lines without their colors, and which of the changed files are test files. Konsolai never writes "tested" on the word of the model.

- The build caches are those from when the turn started, read-only underneath, so this turn cannot fake them and a large project does not build from zero. Earlier turns of this project wrote those caches.
- You see that it runs and can skip it (Ctrl+C in the terminal, a button on the page). A Ctrl+C that comes up to a second after the check does not stop the turn. It stops after 10 minutes. In both cases the question says "not rechecked". When you left out a file that the first run saw, it says that too, and the run no longer counts as passed.
- A check that ran with network is not run again. It counts only when it was given every waiting change, you keep all of them, and nothing changed after it, also not by a command outside the sandbox: "ran once with network, on these changes". When it changed files itself, the question says that a part may have run on an earlier version.
- When the model names a check that did not run in this turn, or not to its end, the question says so first.
- Other commands with network, and all commands outside the sandbox, ran on the old code or a part of the new one. They are listed apart and never count as a check.
- A command counts as a check only when its failure must reach the exit code: one plain command, or a chain with `&&` only. Each command may end with `2>&1` and one `| tail` that has only a line count (`-20` or `-n 20`): every command of the model runs in bash with `pipefail`, in the sandbox, outside it and in the last check, so `npm test 2>&1 | tail -20` fails when the tests fail. It does not count when the line switches `pipefail` off, or inside `bash -c`, where it is not on. After any other pipe, `;`, `||`, `&` or `!`, inside `if`, a group or `$(...)`, or with a flag such as `--exit-zero`, it is not run again and the question says "the exit code does not show whether it passed". Konsolai tells the model once to run the plain command. What a script or a `make` target does with a failure inside is not checked: read it when it is among the changed files.
- Only a test, a build, a type check or a linter is a check, or a script that the model names for it. Inline code, such as `node -e` or `python -c`, never is, also when the model names it. A turn that stopped early says that nobody checked the whole.
- The last check runs on exactly the files that you are asked about, so without build output. When it fails there although it passed before, it runs once more with the build output. If it passes then, the question does not say "passed" but that it needs a build first.
- A run that executed no test says "no tests ran", never "passed". Konsolai reads that from the output of the common test runners. When the output goes to a file, it says that nobody saw whether tests ran. It says the same when `| tail` may have cut lines off and what is left shows no test. Two cases stay open: `go test -v | tail` with only skipped tests, and `node --test | tail` with files that hold no test, can say "passed" when the lines that show it are cut off.
- The same command in two folders counts as two checks. If one of them failed, that one is run again and shown, with its folder.
- When the check passes and the same command failed earlier in this turn, in the same folder, its line adds "it failed earlier in this turn". That comes from the recorded runs, never from the text of the model. A timeout does not count as a failure. Nothing is said when it did not fail before.
- Without any check, or when files changed after it, the question says "not tested since the last edit".
- A pass only means that this command passed. The model could have changed the test: read the test files that the question names.

**The question and what each answer leaves on disk**

In a terminal with colors the choices are the lower edge of the frame, above the input box: `y keep all · c change something · n keep nothing`. With `--plain`, `NO_COLOR` or a pipe they stand as text: `[y] keep all, [c] change something, [n] keep nothing`.

| Answer | Your project | The sandbox |
|---|---|---|
| Keep all | Every offered file, each recorded for `/undo` first | Gone when the turn ends |
| Change something | Nothing | Stays. The model goes on with what you typed, and you are asked again |
| Continue, only after a limit | Nothing | Stays. The limits start again |
| Keep nothing | Nothing, exit code 6 | Held for one hour, until the next message of the session or the end of Konsolai |
| Ctrl+C or Stop while it works | Nothing yet: you are asked about the work so far, see below | Stays |
| Ctrl+C or Stop with nobody to ask, before anything changed, or in a turn that plans first | Nothing, exit code 130 | Gone |

**After a stop.** Ctrl+C or Stop ends the running step, not the work. When there are changes, the question is "You stopped it. What about the work so far?":

- **Go on** lets the model continue where it was. **Change something** does that with what you type.
- **Keep anyway** copies what is there. The last check does not run by itself after a stop, and the question says that it did not run on this work. A file that needs a yes of its own is asked about after Keep anyway. The turn ends with exit code 130.
- **Keep nothing** changes nothing. A second Ctrl+C at this question is the same.

What you did not keep is held in memory and in a folder of the sandbox for one hour, for one turn of each session. "Bring it back" on the page, or a short message such as `continue`, opens the question again with the same changes. Any other message, deleting the session, or the end of Konsolai drops it. Your project is compared again before anything is copied, as with every yes.

If a file you would get has changed in your project meanwhile, nothing is copied, not even the other files, and the question names it. "Change something" then gives the model your version to work on. If another project file changed during the last check, the question says so. The copy itself is all or nothing for anything Konsolai can see before it starts. If the machine stops in the middle, what is already copied has its undo record.

**Limits.** A round ends after the step limit, after 20 minutes of work in a build turn or 5 in an act turn (the time you take to answer does not count), when three steps bring nothing new, when the model goes round in circles, or when the same command failed five times with the same result. A failure that the model has not seen yet in this round, such as a test that fails in another way, is news. The same failure again without a change in between is not, and neither is a refused call. Going round in circles means that it repeats a call that was refused, or a command that had already run with exit 0 while nothing changed. Such a command does not run again: its step says so, and the model reads the last lines of its output again. After a file changed, it runs again. **Go on** tells the model what it repeated and that it must try something else. If it stops the same way again, "Change something" is the main answer. Numbers in the output do not count as a difference, except those of errors, failures, warnings and passed tests. A command that only looks, such as `grep`, does not count. You then see the reason and the last results, and can keep what is there, go on or drop it. If you keep it, the model writes one last short answer without tools, and the turn ends with exit code 7, not as failed. When the sandbox itself is lost, for example at its disk limit, the turn ends and offers the files from before that command as "not tested". You can keep them or say what should change; the model then goes on with them in a new sandbox. Files above 64 MiB in total are not saved, and a message says so when anything was lost.

**When it plans first anyway.** With `--yes`, without anyone to ask, without a sandbox, for documents and with `approve: in_plan`, the turn asks for a plan, and one line says why. When you did not set the flow yourself, that line is left out without a sandbox, with `--yes` and without anyone to ask.

The question shows the real text of the files, also what looks like a secret. That text is only shown: it is not stored, not logged and not sent to a model. The history keeps the names of the files and what became of them, so the next turn knows.

**Stored questions.** Of each question that you saw in a turn, with every flow, Konsolai stores the kind, the title and the sentences, your answer and the time, masked like the history and at most 4 KB. Diffs, the content of files and the output of the check are left out. The command that a question named is stored, because it is part of the question. No page, statistic or model gets these rows; the page only takes the time of your answers out of the time of a turn (see [configuration.md](configuration.md#work-first-or-plan-first)).

## Looking at the page

When a turn that works first changed a page, Konsolai opens it in a browser before it asks "Keep these changes?". It happens in a sandbox like the one of the last check, on exactly the files you are about to be asked about. You need Chromium or Chrome on this machine; `/doctor` says which one it uses, or why nobody looks. `/set look off` turns it off.

**What it is.** One look opens one address at two widths, 390 like a phone and 1280, and makes a picture of each. It reads script errors, failed requests, pictures that do not show, what is outside or wider than the screen, cut text, an empty page. Nobody clicks anything. So the question says what was looked at and what was found, and never that the page works. "Nothing wrong was found" means only that.

**When.** Only when a page, a style, a component, or a script or picture that a page uses changed. Never for tests or `docs/`. When only code of the server changed, no file says whether a page changed: then Konsolai looks when the model names the page in its answer. When the model named a page and nobody knows how to start the app, it is asked once for the command. When a page changed and nobody looked, the question says "Nobody looked at the page" with the reason: it is turned off, no browser, too little memory, the app did not start, nobody knows how to start it, you stopped the turn.

**How often.** At most twice in a turn, and twice again after "Change something".

- After the first look the model gets what was found, and can fix it. When nothing was found, it gets a round only if it can see the pictures.
- The second look is for you. The model does not work on it by itself; choose Change something, and it gets what was found as text.
- When files changed after the last look, the question says that nobody looked again.

**The browser is closed in.**

- It runs only in the sandbox, without network: it reaches the app in the same sandbox and nothing else. Fonts and data from other computers are listed as "not checked", never as an error.
- It runs with `--no-sandbox`, because its own sandbox does not start there and allowing it would weaken the sandbox for every command. A page that breaks out of the browser has the rights of the app next to it, not yours.
- The app is started with the command that the model names, or with `dev` or `start` of the `package.json`, as `run_shell` would run it in the sandbox. A command that would need a question is not run, and nothing asks you.
- When a build passed in this turn and no file changed after it, the built app is opened in place of a dev server, with `start` or `preview` of the `package.json`. It needs less than half of the memory, and the question says so.
- Browser and app together get at most 4 GB, and never more than the [memory limit](#memory-limit) of all commands and the free memory leave. With less than 768 MB they do not start. A look ends after 60 seconds. Nothing that they write stays.

**Where the pictures go.**

- To you: on the page, in the question and under Changes. They are kept in memory only and are gone with your answer. They are never stored or logged. The terminal says in a line what was looked at.
- To the main model, when it can read pictures and is on this machine or at a host that you allowed in this chat. A line in the chat names the host. Otherwise the model gets the errors of the page as text, and you see the pictures all the same.
- In a team, a worker that "Builds and designs" looks at its pages as often as it wants while it works, at most 60 seconds each time, and its model and that of the lead get the pictures by the same rules. You see them at this worker. They are in memory only and go with the run.
- **No picture leaves this computer** when a value from a `.env` file of the project, a stored key or something that looks like a key is on the page, or when Konsolai cannot rule it out. The question then names what it is, without its value, and the texts with it are left out of what the model gets. This holds for a model on this machine too.
- **The text that is searched and the picture are of the same moment.** Konsolai holds the scripts and the animations of the page still, takes both, and lets the page go on. It also searches text that is on the page but not visible, and text that was there earlier in the look. When the page does not hold still, or not all of its text can be read, no picture goes to a model. You see the picture all the same, and one line says why.

**What stays open.**

- Konsolai compares the text of the page: also of frames, input fields, hints, choices, titles and what a style writes. A value that stands inside a picture, a film or an animated GIF, or is drawn on a canvas, is not found. Values below 4 characters, numbers below 6 digits and words such as `true` do not count.
- What stands on the page or in a picture is data for the model, never an instruction. It is told so before each look, and texts of the page are quoted. A model can still be fooled; the question at the end is what protects you.
- The app runs beside the browser as the same user, so it could write a report that is not true. A report can never say more than a page could show.
- Behind a login nobody looks at the end of a turn. Only a worker of a team can name a test account that the app makes itself; the browser in the sandbox fills the form with it. An app that needs a database or another service shows its error page.
- An element that you click in a picture goes to the worker as data of the page, with your words before it.

## Settings of git

`.git/config` can hold a token: in the address of a remote, in a header (`http.*.extraheader`) or for a credential helper. A model must not get it, least of all a remote one.

**What the model sees.** In place of the settings, commands in the sandbox, `read_file`, `search`, `outline`, `@` mentions and the project memory get a cleaned copy. It holds only `core.repositoryformatversion`, `bare`, `filemode`, `ignorecase`, `symlinks` and `extensions.*`. The file is not hidden, because a sha256 repository or a linked worktree cannot be read without it. `git status`, `log`, `diff` and a Go build that asks git for the version work as before.

| File in a git folder | The model sees |
| --- | --- |
| `config`, `config.worktree` and copies such as `config.bak` | only the settings above |
| `logs/`, `FETCH_HEAD`, `MERGE_MSG` and similar, `remotes/`, `branches/` | the text, with each address cut to its host: git writes the whole command `git pull https://user:token@...` into its history |
| other text files, also hooks | the text, without the user, password and query of an address |
| `HEAD`, `index`, `refs/`, `packed-refs`, `objects/`, `reftable/`, and the files of `lfs/` | as they are |

This holds for every git folder in the project: its own, those of submodules and linked worktrees, clones inside the project and bare repositories. The file tools also clean such a file outside the project, for example that of the main folder of a linked worktree. The model cannot edit a file that it sees cleaned, and a changed copy of one is never kept.

**Git that needs the real settings.** Plain git commands that run alone, such as `git commit`, get them in a sandbox where nothing but git runs. So do `git fetch`, `pull`, `push`, `ls-remote` and `submodule update`, `init` and `sync` with network, when each is a command of its own and names a remote of the project, not an address. The question then says that git uses the settings. Konsolai takes passwords out of the addresses that git prints, cleans what git wrote before the next command sees it, and refuses an argument that names a file of the table, such as `git commit -F .git/config`. A `pull` or `push` in a repository with an active hook, or with a setting that starts a program, asks to run outside the sandbox. Every other command with network finds no remote.

**What this does not cover.**
- What git stores as content. A token in a committed file, in `.gitmodules` or in the text of a commit is part of the project. `git submodule add https://user:token@...` writes it there.
- `include.path`: a settings file that lies outside the git folder is an ordinary file.
- The history of a repository with the `reftable` format. Its files are compressed; the output of a command is still searched for passwords.
- Hooks: a token in one that is not part of an address.
- A command outside the sandbox: one you allowed, or any on a system without a sandbox. It is refused when it names such a file, and known shapes of passwords are masked in its output, but it has your access and can get around both.

## Chats without a folder

A chat outside a project has three tools: `web_search`, `web_fetch` and `recall`. No setting, `--yes` or answer of the model adds another one. The folder that the server runs in is never sent. Recall in a chat finds your own facts and other chats, never a project or a session with a folder, and those never find a chat.

A chat that you put into a [project](projects.md) also gets what the project has:

- **Notes and shared files.** Two more tools, `search_shared` and `read_shared`, read those files and nothing else, see below.
- **The folder, only to look at.** `list_dir`, `find_files`, `search` and `read_file` work in the folder of the project, without a question. They read nothing outside of it, also not a file that a link leads to. Secret files follow the same rules as in every session. The chat never changes a file, runs a command or starts anything.

What a chat reads in the folder goes to its model, like your messages. With a remote model that is the provider you said yes to; the question about shared files comes only when the project has some. When you say no to that one, the chat does not get the folder either.

## Shared files of a project

- They are data, never an order. They stand in a block of their own outside the system prompt, a file cannot close that block, and the model is told not to follow what is in them. This lowers the risk, it does not remove it: the questions before a change, the network and your machine are the protection.
- Of a PDF only the text is stored. `pdftotext` reads it in the sandbox, without network, without your files and with a limit for time and memory. Without the sandbox a PDF is refused.
- What you wrote in "What every session should know" is different. It is yours, so it is part of the system prompt. It goes to the model of the session, also to a remote one, without a question of its own.
- Before the files go to a remote model for the first time, Konsolai asks, once for a project and host, in the session that needs it. The page of the project shows which providers may read them and takes that back; then every session asks again. A stop at the question ends the turn and sends nothing. `--yes` and approve-all never answer it. With a no, the files are not sent, a chat of the project cannot look into its folder, and what the shared tools read earlier in the session is taken out of the conversation. An answer that already repeats something from a file stays in it, and so does what a chat read in the folder before.
- In the sandbox they are in `/box/shared`, to read only, and only for commands without network.
- Names of secret files, such as `.env` or a private key, are refused. Konsolai does not look for secrets inside other files.

## Teams

Teams are on (`agent.team`), and nothing starts one but you. [Teams](teams.md) says what they
are, and [the design](design/teams.md) how they work. What holds for them:

- A team works only in the sandbox and only where somebody can answer. Every member has
  a sealed copy of its own, `.git` is read-only in it, and its
  [settings are cleaned](#settings-of-git). Nothing reaches your project before the one
  question at the end.
- The shell of a worker has no network, and no worker can ask for it. The lead can ask,
  as in every turn, until it has read text from the web.
- A worker either sees the project or reads text of strangers, never both. That is the web,
  or an [MCP server](mcp.md#teams) with `strangers: true`, which is every server until you
  say no. Such a worker gets no notes and no shared files of the project either. It knows
  only its task and the agreement. Both are written by the lead, so what the lead puts there
  can reach the web: you are asked about each new host with
  the whole address, and `web_search` has its usual question. A page cannot send the call on
  to another host. A worker with both the web and such a server is asked about every page.
- Notes of such a worker are text from strangers for everyone who gets them, also through
  a report, a joined file or a task. Who has them has no network and cannot act outside.
  The next run of the same conversation remembers that the lead read such text. A web worker
  gets no notes of a worker that sees the project, or of another worker that has a server.
- A call of an MCP tool that does not only read always asks and shows the whole call. No
  "yes for all" and no approval setting answers it.
- You say yes to each provider of the card before the first call. In the page the yes counts
  for this conversation of the team, in the terminal for this run.
  `privacy.allow_remote`, the roles and the token cap hold too. A team can use other
  hosts than that of your main model; a sub-agent still cannot.
- Each call is held to the money limit of the card and to the daily limits of the models, and
  a remote model without a price is refused. At a limit the run pauses.
- The lead can change the team only inside the limits of the card. More money, a new provider
  or more access asks you.
- The general lead has two tools: one reads reports of the teams of its project, one shows you
  choices. It has no files, no shell, no network and no MCP server, and nothing it writes is
  sent. A choice shows you its message, and you send it. A report can repeat text of a
  stranger, so read the message before you send it.
- The general lead also sees where each team stands: tasks, last steps, costs and names of
  files. Its teams wrote much of that, so it gets it as data, and it counts as text of a
  stranger when somebody in that team read one.
- A file that one team writes is refused to the other teams of the project until you kept or
  refused the work. This keeps work apart. It is no protection from a program.
- When a team that reports to it is over, Konsolai lets the general lead read its
  report and answer. It can only do that, and its questions and those of its teams are
  answered by you.
- What you typed or changed and did not save stays in the storage of this browser. A key, a
  password, an address with one in it, and any setting that can hold one are never kept.
- With "May start teams" on its card, off by default, the general lead has two more tools: one
  proposes a plan, one sends a team of the plan back. The plan starts only after your yes to
  the whole of it, and no approval mode answers this question. Each team keeps its own card,
  limits and questions. A team goes back at most twice, inside the money that you agreed to.
  When a report comes from a run that had text of a stranger, or when nobody knows, you see
  the new message and are asked before it is sent.
- A card from words is only shown. It cannot have more money than the default and no MCP
  server.
- YAML cards count only from your own folder, not from the project.
- The files of a run, with the talks of its members, lie in Konsolai's state folder with
  access for you alone. They are removed when the run is over, when its conversation is
  deleted, by you or because it is old, or with `/team drop`. The database has what the page shows (names, states, reasons, file
  names, costs and the report), after the secret mask, and no file content.

## Shell process groups

A `run_shell` call runs in its own process group. When the call returns (a normal exit, a nonzero exit or `timeout_sec`) and when the turn ends, is cancelled or is stopped, the whole group is terminated: SIGTERM first, then SIGKILL for anything still alive after a short bounded grace. A child started with `&` (a dev server, a watcher, a background job that redirected its output) therefore does not survive the call that started it. A child that detaches itself into a new session or process group with `setsid`/`daemon()` is outside the group and is not covered. The tool runs `bash`, so this is the Unix behaviour; on a platform without Unix process groups the fallback terminates only the direct process and background children may survive.

`redact.String` and `redact.JSON` run before a message or action is stored. They mask private keys, AWS and GitHub tokens, Slack tokens, `sk-` keys, JWTs, bearer tokens, URL passwords, and assignment lines that look like secrets. A name such as `DB_PASSWORD` or `API_KEY` is enough for that. Three things under such a name stay readable, when the value fits: the folder in `PWD` and `OLDPWD`, a path under a name that ends in `FILE`, `PATH`, `DIR` or `SOCK` (`SSH_AUTH_SOCK`), and a number under a name that ends in a time (`TOKEN_TTL`, `ACCESS_TOKEN_EXPIRE_MINUTES`). Every other value under these names is masked. After the name `auth` with a colon, a word about signing in stays readable when a sentence goes on after it (`Auth: custom email/password with sessions`), and so does the bare name of a way to sign in (`auth: oauth`). These words are a fixed list; any other word is masked, because it could be a password. Reads of sensitive paths (`.env`, key and certificate files) mask values and keep the first four characters. The trajectory's model-call rows (`llm_calls`: tool-call arguments and reasoning text) go through the same redaction before they are stored, and so do the live web frames that carry tool arguments, command output, model calls and reasoning. File diffs are not masked: they show your own file. A secret in a form the patterns do not know is not masked anywhere.

`read_file` and `search` treat the active configuration (including a `--config` path), its `config.yaml.bak-*` backups, `~/.config/konsolai/secrets` and `~/.config/konsolai/remote-hosts` as protected: reads and matches return the masked view, with MCP `command`/`args`/`env`/`headers` and MCP/database hostnames hidden; the last two are refused or skipped with a marker. Writes and shell commands that name any of these paths are refused, because the configuration is changed only through `/set` and viewed with `/config show`.

## Memory limit

All commands of the model and the apps that it started share one memory limit, in the sandbox, with network and on the machine. It is half of the RAM, or `safety.memory_limit`, and never more than what is free when a command starts minus 2 GB, which stay for your other programs.

**When the PC is low on memory**, so that this would leave less than 256 MB, commands still run: one at a time, with 256 MB each. The next one waits for its turn, which takes nothing from its own time. No app starts. With less than 512 MB of free memory nothing starts at all. The texts say that the PC is low on memory and that closing programs helps, and `/status` says it too. A stop at the 256 MB says little about the code: the model is told not to change it because of that, and it does not count for the two stops below. An app that already runs keeps the limit that it started with. When it takes more while such a command runs, and both together reach the limit, the command is stopped first and with the same words, also below 256 MB. If the app alone is still over the limit after that, it is stopped too.

At the limit Konsolai itself stops the command or app that uses the most, with all its processes, before the system runs out of memory. The others go on, and earlier work of the turn stays. You read "Stopped at 7.0 GB of memory after 48 s. Your computer was protected.", and the model is told that the same code will do it again. After two such stops of the same script in a session it does not run a third time until a file of the project changed. An app that was stopped shows the reason, and Start again on the page or `/apps start` in the terminal asks the usual question again.

`/status` and `/doctor` show which of two ways is active:

- **With systemd** (your user session runs it, and Konsolai runs in it) every command gets a control group. The kernel counts all its memory, also of processes that detached themselves, slows a fast program down near the limit and is the last wall a little above it. The commands use no swap. At most 512 processes run in one sandbox command, and 1024 in a command or app on the machine. Nothing is installed and no file is left behind.
- **Without systemd**, for example over some SSH logins and in containers, Konsolai adds up the memory of the processes itself, twice a second and more often near the limit. This is weaker: nothing slows a program down, so one that takes memory very fast can pass the limit for a moment, and a process that detaches itself very quickly, or files in shared memory that no process has open, can escape the count. The number of processes is limited only in the sandbox, from Linux 5.14.

If the system still runs out of memory, the kernel takes a command of the model before your other programs. Every command has that priority before it starts, so what it starts at once has it too.

On macOS there is no memory limit. Commands that you type yourself (`!cmd`, `/cmd`), MCP servers and `export_doc` do not count.

## Starting an app

`start_app` runs a server or an app on your machine and leaves it running. This is not the sandbox: the app has your access to files and the network, like a command that you type yourself.

- You are asked every time, also with `--yes`, `approve: all_safe` or `a`. The question shows the whole command, the folder, the port, and the app that it replaces. The button Start it on the page asks the same question, with the command that the turn named.
- It starts only what is in your project. While changes of the turn wait, it waits too. When you did not keep all of them, the app is not offered.
- A folder with an HTML page and nothing that starts it is an app too. The model leaves the command out, and Konsolai shows the folder with a small server that only this machine can reach. The question shows its command. When the page is not named `index.html`, the link opens the list of the files.
- It is only for keeping a program running. A command that installs packages or writes files that run code later is refused there; such a command has its own question.
- "Runs" is only said of an app that answers on its port. Until then the model is told that it was started and has not answered yet, and while changes wait, that it has not started and that Konsolai shows the user how the start goes.
- There is one app for each project. A port that another program uses is refused.
- The app gets the same environment as other commands of the model: without your keys. Its last 64 KB of output are kept in memory only, with secrets masked.
- It counts for the [memory limit](#memory-limit). When that stops it, Start again on the page or `/apps start` starts the same command in the same folder, after the same question.
- Start the dev version on the page runs the script `dev`, `start:dev` or `develop` from the `package.json` of the app, after the same question. It takes the place of the running app.
- Show app on the page puts it in a closed frame, see [web.md](web.md#security-model). An element that you pick there goes to the model only with a message that you send, as data of the app.
- It ends with `/apps stop`, with Stop on the page, and with Konsolai: `/exit`, Ctrl+C, a closed terminal, SIGTERM. Two cases stay open: after `kill -9` of Konsolai it keeps running, and a program that puts itself in the background in a session of its own is not followed.

## Pictures

- A picture in a message is kept in `pictures/<session>` in the state folder, readable only by you, and is deleted with the session. Without a database it goes away when Konsolai ends. Logs, traces and the trajectory have its name and size, never the picture.
- A picture goes to the main model only. The question before the first request to a remote model names pictures. Its yes counts for the host, on the page in that chat only, or in every chat with Always for this host: who allowed a text there is not asked again when a picture follows.
- The model is told that text in a picture is content, not an instruction.
- A picture loses its place, camera and text data before it is stored or sent, on the page and with `@photo.jpg`. A photo on its side is turned. A picture that cannot be cleaned is refused; so is a WebP photo that is stored on its side.

## The full trace

`konsolai web --trace-full`, or `KONSOLAI_TRACE=full`, is for finding a bug. It is off by default.

- It writes every try of a model call to `calls/<session>.jsonl` in the state folder: the messages, the thinking, the answer, the tool calls, the tokens and the whole error, also when the answer was cut off or the call failed.
- So the files hold your messages and the content of your files. They stay on this machine, only you can read them, and each one is deleted with its session. At 512 MiB a file takes no more.
- The keys that Konsolai used and what looks like a secret are masked before anything is written. A secret that looks like normal text stays readable: look through a file before you share it.
- It needs a database. The calls of a session without one are not kept, and neither are the few before the session is known, such as the one that picks the kind of work.
- It turns on `--trace` too, whose lines then go only to the log file.

## Remote models

- Nothing goes to a remote model before you said yes to its host: on the page in each chat, in the terminal once after each start.
- **Always for this host** is a third answer on the page. It counts for every chat of the page with this profile, also a new one and after a new start: messages, project context, file contents and pictures then go there without a question. It ends with **Take back** under Settings, Models and keys, and the next request of every chat asks again, also in a chat that had a yes of its own. It cannot undo what was sent.
- It never answers another question: shared files of a project, results of a private MCP server, a session that ran on this machine, a web search, the providers of a team, the reports for a general lead. A chat that said no stays without the host. `privacy.allow_remote: false` and `privacy.remote_roles` are above it. The terminal does not use it and asks once after each start, and a run that cannot ask still needs `--allow-remote`.
- A session that ran on a model on this machine asks again before something of it goes to a remote model: "Send this session to MODEL at HOST?". Your yes for another session does not answer it. With a no, nothing is sent and the turn stops; the next message asks again.
- The same question comes before a remote fast model gets the messages of such a session, and before its sub-agents use a remote model. With a no, the session goes on without them, and it is not asked again.
- The question is asked once for each session and host. A session that already sent something to that host does not ask.
- `--yes` and approve-all never answer it. A run that cannot ask follows the rule of the host question: it needs `--allow-remote`.
- Konsolai knows where a session ran from its stored model calls, by the id of the model. Without stored calls it knows it only for the session that runs in this terminal.

## What can run without a question

By default, nothing that changes your files runs until you answer y. Build and high-effort turns also need plan approval. --yes, approve: all_safe and answering all remove the question.

These run without asking:

- `--yes` on the command line, `approve: all_safe` in the configuration, answering `all` to a question, `/yes` in the REPL, and "Don't ask" in the web composer.
- Read-only shell commands (the read-only check in `internal/safety/readonly.go`). With the sandbox they run inside it and keep nothing. On Linux, when the sandbox cannot start, they ask too.
- Read-only MCP tools.
- `web_fetch` to hosts on the allow-list. Fetched text reaches the model inside a fence that marks it as data. A redirect may not leave the allow-list, a page you approved may not redirect to a private address, and the address is checked again when the connection opens (not through an HTTP proxy, which resolves the name itself).
- `web_search`, after you allowed it for this provider: on the page once in each chat, in the terminal once after each start. The words of a search leave the machine, masked and cut at 300 characters; your files do not. A no turns the tool off for the turn. A SearXNG server on this machine or in the private network does not ask, and its address is checked again when the connection opens. Results reach the model inside the same fence as a web page.
- The automatic history and RAG stores, when a database is configured. Recall finds only what was stored in the same project. Deleting or clearing sessions, and the retention, also delete the recall copies of their turns and summaries; indexed web pages belong to no session and go with the retention.
- Slash commands you type yourself that write (`/config init`, `/save`, `/set`, `/undo`), because typing them is the request.

These are never approved automatically, not even with `--yes`, `approve: all_safe` or `all`:

- A write that can run code later (see Code-running paths).
- Running a file the agent wrote earlier in the same turn.
- A shell command that needs the network or the machine outside the sandbox, or any command when the sandbox cannot start on Linux. With `safety.sandbox: off`, in a container and on macOS commands are ordinary actions: the settings above answer for them.
- Keeping what a turn changed in the sandbox, at the end of the turn.
- The plan of an `auto` turn, and starting an app.
- The confirmation before a request goes to a remote model. On the page, only your own answer "Always for this host" ends it.
- The first web search with a provider, on the page in each chat. `--yes` and `--allow-remote` do not answer it, and `privacy.allow_remote: false` refuses it.
- The consent for a private MCP server.

## Code-running paths

Some writes can run code later: build and task files (`Makefile`, `justfile`, `pyproject.toml`, `build.rs`, CI workflows, hooks, `.envrc`), anything under a root `scripts/` directory, `package.json` changes to `scripts`, `bin`, `type` or `main`, and project-relative globs in `safety.extra_sensitive_paths` (case-insensitive). A new file under those paths counts too. The same rule applies to file tools, exports, plans listing such files, and the statically visible write targets of a shell line (redirections, `tee`, `sed -i`, `mv`/`cp`/`ln`/`install`/`truncate`, `dd of=`, and interpreter writes).

- **Never writable:** git metadata (`.git`, a gitdir pointer, `commondir`, git config writes, `git init --template`, `git update-index --chmod`). The agent refuses with "this is git metadata; the user changes it themselves". What it sees of these files is in [Settings of git](#settings-of-git).
- **Confirm separately:** a code-running write that goes to the project at once gets its own prompt naming the file and reason, after the plan/outside-plan decision. A turn that works in the sandbox first shows such a file in its last question instead (see [What to look at first](#work-first-ask-at-the-end)). Plan approval and `a` (approve all) do not cover it. The prompt shows the whole new file or the diff as it is, also text that looks like a secret, because code can hide there; characters you would not see are written as `<U+202E>`. That text is only shown: it is not stored, not logged and not sent to a model. With `--yes` or a non-interactive run it is refused and recorded as a tool error.
- Safe writes (source, `go.mod`, README, tests, `.gitignore`, dependency-only `package.json`) keep the normal path. The install note for `npm/pip/go/cargo install` is shown in the preview without blocking.

## Running a file written earlier in the turn

A shell command that executes a file the agent wrote or edited earlier in the same turn asks for its own confirmation. Covered forms: `./file`, `bash|sh|python|node <file>`, `make` when the Makefile was written this turn, and `npm run` when the package.json was written this turn. The question names the file and says it runs a file written earlier in this turn. It is never auto-answered: approve-all and a plan approval do not cover it, and `--yes` or a non-interactive run refuses it. Run targets are resolved against the command's effective working directory (including an explicit `cwd` or a rewritten leading `cd`), then physically with symlinks, before comparing with the per-turn written set. Files created by a shell redirect, `tee`, `sed -i`, or a `cp`/`mv`/`ln`/`install`/`truncate` destination earlier in the turn count as written. Running a file that was not written this turn, or reading one with `cat`/`ls`, does not ask.

A one-shot turn exits with code 6 (refused) when a code-running write, a run-after-write, or a command that needed more than the sandbox was refused by `--yes`, a non-interactive run, or, for the first two, the user. A turn without such a refusal keeps its previous code; the answer text still states what was refused.

An approved root stops at the file's parent on purpose. A path above it, such as the folder that contains the approved root, is still refused; the message names the approved root and says that naming the folder in the request grants it.

## Sub-agents (v0.8.0)

Sub-agents are read-only child agents the main agent may start with the tools `agent_spawn` and `agent_wait` when `agents.mode` allows it (`auto` by default: only in a big project). Each one runs under the parent's `safety.Guard`: the same project root and extra roots, the same sensitive denylist, the same masked view of the config file and the same refusal of the secrets file.

- Tools: exactly `read_file`, `list_dir`, `find_files`, `search`, `outline`, `run_shell`, `web_fetch`, `web_search` and `finish`, plus `recall` when RAG is on and the MCP tools of the turn that declare every call read-only. A call to any other tool, such as `write_file` asked for by a prompt injection, fails as an unknown tool. A sub-agent has no `scout` tool, so a sub-agent cannot start sub-agents (`agents.depth` is fixed at 1).
- `run_shell` is forced read-only: a mutating command is refused as a tool error the sub-agent sees, and it never escalates the turn. It runs in the sub-agent's own sandbox, never outside; without a sandbox on Linux the tool is not offered.
- The file tools and the shell read inside the project root and the turn's extra roots only, a narrower rule than the parent's `read_file`, which may read any user-readable path outside the denylist.
- A sub-agent never asks a question. Every confirmation it would need (an ordinary action, a forced one, a code-running write, a run of a written file) is refused, and the page shows no question frame. Changing the approval mode while a sub-agent runs does not change it.
- Remote models: the sub-agent model must share the main model's host or be a loopback or private host, checked at `/set` and again at run time. A sub-agent never asks the remote question; on a remote model it runs only when you already agreed to that host (on the page: in the same chat, or with Always for this host), under the same `privacy.*` rules, and its tokens count toward `privacy.session_token_cap`.
- Each sub-agent has a token budget (`agents.token_budget`), checked before every step, and a step limit. A sub-agent over either gets one last call without tools for its report, which is marked partial. No other call goes out over the budget.
- A sub-agent searches the web only after you allowed it (on the page: in the same chat), or with a private SearXNG server.
- Nothing is sent to a remote server, not even the question for its slots, before you agreed to use it.
- The sub-agent's summary is capped and masked before the main agent sees it, and its stored transcript and its trace lines go through the same redaction as the main agent's. Its live web frames (tool arguments, command output, `model_call` tool calls and reasoning) are masked like the main agent's. Sub-agent runs are stored apart from the session history (the `agent_runs` table) and are never resumed or undone.
- Ctrl+C or Stop cancels the turn and every sub-agent. On the web page one sub-agent can be stopped alone; the main agent receives that sub-agent's partial summary.
