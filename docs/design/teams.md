# Teams

Teams are an experiment behind a setting that is off: `/set team on` (`agent.team`)
offers the command `/team` in the terminal, on Linux with the sandbox. Without the
setting nothing changes, and one agent does every turn. The page has no team. Whether
teams stay is decided after they were compared with one agent, see [Steps](#steps).

A team is a lead and workers. The lead agrees the direction with the user, splits
the job, gives the tasks out, joins the results and reports. Code is only one use: a
team can do any work that its tools allow.

## Using it

1. Write a [team card](#the-team-card) to `~/.config/konsolai/teams/<name>.yaml`
   (or below `XDG_CONFIG_HOME`). The models are names of `models` in the config.
2. `/set team on`.
3. `/team <name> <job>`. You say yes to each provider once, the workers show like
   sub-agents, and there is one question about the files at the end.

`/team` lists the cards and the open runs of this project. A run that did not come to
its end (Stop, the money limit, nothing kept, Konsolai closed) stays on disk:
`/team <name> <job>` goes on with it, and `/team drop <name>` throws it away. It
keeps the members it has, but the limits are those of your card now, so you can raise
the money and go on. There is one run of a card in a project at a time. When a run is
over, its files are removed.

The code is in `internal/team`; `internal/turn/team.go` gives a team the settings of a
turn, and `internal/commands/team.go` is the command.

## How it works

**Copies.** Each worker runs the agent loop of today in a sealed copy of its own, on
top of the same project. The copy is a sandbox layer, so it holds only what differs
from the project. The shell of a worker has no network. The lead has a copy too, with
everything that is joined so far. All of them see the
[cleaned git settings](../safety.md#settings-of-git), and `.git` is read-only.

**Packages.** The lead installs packages in its copy, after the usual question. The
workers and the checks get them read-only, as a real copy: a later change of the lead
cannot reach a command that runs. A worker gets new packages with its next round. What
was installed is lost when Konsolai ends, and the lead is told to install it again.

**Web workers.** A worker either sees the project, or it has `web_fetch` and
`web_search`, never both. A web worker has no copy, no shell and no file tool. It is
told only its task and the agreement, not the goal of the card and nothing about the
project. It asks before it opens a host that is not known yet, and each time for one in
your own network. Its report is its notes. They count as text of strangers for everyone
who reads them, so the lead and the workers with these notes have no network any more
and cannot act outside. A task gets the notes of the tasks in its `needs`.

**The private repository.** The members share files through a bare git repository in
the folder of the run, below Konsolai's state folder. Konsolai writes commits from
memory, with no template, no hook and none of the user's settings. The repository
holds only files that somebody changed. Its lines are `worker/<name>`, `joined`, and
`start`, which has the project's version of every file that somebody changed. The
user's `.git` is mounted read-only and no path to it can be shared, so a folder
without git works the same way.

**The agreement.** The lead writes it before the first task: sections such as names,
API and data, who owns which files, and the check. Every worker gets it with its first
task. A section can be about some workers only. When the agreement changes, the
workers it touches are told: at once when they work, otherwise with their next round.
The lead is told which finished tasks were made with the old one.

**Tasks.**

| State | Meaning |
| --- | --- |
| waiting | a task it needs is not joined yet; its worker sleeps without a model call |
| working | its worker is at work |
| paused | stopped by the user, closed, or given back; it goes on where it was |
| done | finished, the lead has not joined it yet |
| joined | its files are in the lead's copy |
| failed, stopped | it ended without being joined |
| blocked | a task it needs ended without being joined |

One function (`settle`) starts tasks and blocks tasks, after every change. A circle is
refused when the tasks are given. `team_wait` returns when there is news or when
nobody works, so nothing waits for something that cannot come. A new task can take the
place of a failed one (`instead`), and what was blocked then waits for the new one.

**A join.** One task at a time:

1. The lead's own changes are saved to `joined`.
2. The files of the worker are merged with what is joined, file by file and then line
   by line. The base is what was joined when the worker's copy was made.
3. A conflict goes back to the worker, whose new copy has both versions between marks.
   A worker that finishes with marks in the file has not finished.
4. The check runs in a third, fresh copy, without network.
5. If it is red, the task goes back with the end of the output. If it is green,
   `joined` moves and the lead's copy gets the files.

The check also runs once before the first join. If it was red before the team began, a
red check does not hold a join back until it was green once; the lead is told each
time.

**The end.** The lead's turn is a try-first turn. The user gets its one question with
all diffs and the last check, as today. Workers never ask about files.

**Stop, restart, "Go on".** After every step that can change a file, a member's files
go to its line and its messages to a file. A stop or a crash loses at most the step
that ran. The state is one JSON file, replaced in one step, with a lock against a
second Konsolai.

## Tools

Every tool is one of three kinds.

| Kind | Rule |
| --- | --- |
| reads | runs |
| changes files in the sealed copy | runs |
| acts outside and cannot be taken back | always asks, with the whole call; no "yes for all" answers it |

An unknown tool acts outside, and its answer counts as text of a stranger. MCP tools
are unknown until the user's settings say what they are.

A member that has read text of a stranger cannot act outside, and is not even asked;
its shell stays without network too. This is checked twice: a card that gives one member
the project and the web is refused, and at work a mark goes along with reports, notes,
joined files, tasks and the agreement. So a stranger's text cannot reach a way out
through a second member.

Before such a call runs, it is written down. After a crash the worker is told that it
may have happened, and doing it again asks again.

## The team card

```yaml
name: notes-team
goal: Make the notes app.
lead: {model: big}
workers:
  - {name: api, role: Makes the API., model: small, effort: low, money: 1}
  - {name: page, role: Makes the page., model: small}
limits: {money: 5, workers: 3, tries: 3}
```

The lead may change roles, models and efforts of approved providers, and workers up to
the limit. More money, more tries, more workers than the limit, a new provider, or a
tool that a member did not have asks the user.

`effort` is low (no thinking), medium or max (thinking, and twice the steps). `tools`
names the tools of a worker; without it a worker has those for files and the shell.

Cards lie in your own folder and never in the project: a project from somebody else
could bring its own access. A link there that leads into the project is refused.

**Money.** The client asks before each call. A member's last call says what the next
one costs about, and the running calls of the others count too. A call that costs more
than the one before can pass the limit by the difference. A remote model without a
price is refused, because no limit could hold.

**Providers.** The user says yes to each provider for this team, before the first call.
The client checks it again before every call. `privacy.allow_remote`,
`privacy.remote_roles` (role `main`) and `privacy.session_token_cap` hold as for the main
model, and a host that you declined in this process stays refused. The rule that a
sub-agent stays on the host of the main model does not hold for a team: its question
names each host and who uses it.

## What was tested

All with scripted models and the real sandbox, with both ways to mount the copies. No
real model has worked in a team yet. The tests are in `internal/team/*_linux_test.go` and
`internal/commands/team_linux_test.go`; the second file types `/team` as a user does.

| Point | Result |
| --- | --- |
| two write at the same time, the third sleeps until the API is joined | works, with git and without |
| two change the same line | found, solved by the second worker |
| a join without a conflict that breaks the app | the check finds it, the task goes back, then it is green |
| one fails, one is stopped, one passes its money limit | each ends with its reason, what needs them is blocked, the rest is joined |
| Konsolai is killed (SIGKILL) at work and during a check, and started again | goes on, nothing is lost but the running step |
| two providers and a model on this computer in one team | works after a yes for each provider; without it no request is made |
| the lead reaches its money limit | the run waits; with more money on the card it goes on, and no finished worker is called again |
| Ctrl+C, then `/team` again | the question about the work so far, then the run goes on without a new question about the providers |
| tries to leave a copy, to reach another copy, the private repository, `.git` or a token in the settings of git | all fail |
| a web worker with a page that gives orders | it has no project to tell about; who reads its notes has no way out |
| packages of the lead | the workers and the check see them and cannot change them |
| notes instead of code, and a made-up tool that acts outside | works; the tool waits for the yes and shows the whole call |

## What a copy costs

A project of 6,000 files and 97 MB, 50 files joined already, 20 changed by each worker,
on an SSD. Five rounds each, the middle value; copies were opened at the same time.

| | 1 copy | 2 copies | 4 copies |
| --- | --- | --- | --- |
| open and fill | 27 ms | 40 ms | 58 ms |
| first command | 36 ms | 35 ms | 36 ms |
| save 20 files | 75 ms | 70 ms | 86 ms |
| disk, copies | 1.1 MB | 2.1 MB | 4.2 MB |
| disk, private repository | 0.7 MB | 1.2 MB | 2.2 MB |
| memory of the idle sandboxes | 1.4 MB | 2.3 MB | 3.9 MB |

A fresh copy for a check takes about 55 ms on top of the check. What a worker's build or
test needs comes on top; that is the real limit for the number of workers. All copies
share the one memory limit of Konsolai: with a low limit one command fits and three
together do not, and only a command is stopped, not the team.

## Limits

- A worker cannot install packages. It says what is missing, and the lead installs it.
- MCP tools are not offered to a team yet, and neither are facts and project memory.
- The lead cannot install anything after it read notes from the web.
- `/team` drops the quotation marks of a request, as every command does.
- Each check starts with empty build caches.
- A renamed file is a deleted one and a new one. Links are not joined, and the lead is
  told.
- The disk limit counts per copy, not per team.
- A new `.gitignore` counts only when it is in the project.
- A question of one worker holds the questions of the others back until it is answered.
- When the user stops the lead before anything waits in its copy, the turn ends without
  a question. `/team <name> <job>` goes on.
- `continue` as a message starts one agent, not the team.

## What must be stored for good

Today the state is a file in the folder of the run, below Konsolai's state folder. This
comes only if teams stay. One migration, for four tables. The files of a run stay on disk.

| Table | Holds |
| --- | --- |
| `team_cards` | the cards of the user, with their versions |
| `team_runs` | session, card as it was, agreement, approved providers, state, money per member |
| `team_tasks` | worker, goal, needs, state, tries, reason, report, files, commits |
| `team_actions` | each call that acts outside: who, what, the answer, when it began, how it ended |

The messages of the members can go to `agent_runs`, which needs `team_run_id` and
`member`; today it stores a transcript once, at the end, and a team needs it while it
runs. The private repository and the state file go when the run is over and its hour for
"Bring it back" has passed, or with the session.

## Later: a second team, and a schedule

A second team at the same time needs one queue for the questions, a money limit over all
runs, a limit for the number of workers on the computer, and an answer to two teams that
keep changes of the same file: the second one gets a conflict with the project today.
The runs themselves are separate already.

A schedule needs a process that runs without a window, a place where questions wait for
hours, and rules for nobody being there: no kept file, no act outside and no new provider
without the user. Its card must have been approved before, with its limits.

## Steps

Done, behind the setting:

1. The sandbox parts: `Fill`, `SealGit`, and the packages of the lead.
2. Workers and joins in the terminal, first with one worker.
3. More workers, the money limit, mixed providers.

Next: real models on a few jobs that can be split, compared with one agent on the same
models.

Only if teams are better there:

4. The migration, and the state in the database instead of the file.
5. The tool kinds for MCP servers in the settings, and the question that shows the call.
6. The team card: reading, editing, the lead's changes.
7. The web page, then stop, reload and "Go on" there.

The page needs six things: the card with its editor; a board of the tasks with who waits
for what; the talk of one worker, with Stop; the agreement and its changes; the joins
with conflicts and checks; and the question at the end, with the calls that acted
outside.
