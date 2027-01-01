# Teams

A team is a lead and workers. The lead agrees the direction with the user, splits
the job, gives the tasks out, joins the results and reports. Code is only one use: a
team can do any work that its tools allow. [Teams](../teams.md) is the text for users.
This one says how it works.

`agent.team` is on by default and does nothing by itself: a team starts only when the
user writes to one, in the page or with `/team`. Linux with the sandbox only. Whether a
team does better than one agent was not measured.

## Two ways to one engine

| | The page | `/team` in the terminal |
| --- | --- | --- |
| the card | a row in `teams` | a YAML file in `~/.config/konsolai/teams/` (or below `XDG_CONFIG_HOME`), or a row in `teams` |
| a run belongs to | the conversation, so two conversations of a team can work at once | the card and the folder, one at a time |
| folder of the run, below Konsolai's state folder | `teams/sessions/<session id>` | one for each project and card |
| what shows it later | `team_runs` | the session, as text |

`/team` lists the cards and the open runs of this project. A run that did not come to
its end (Stop, a limit, Konsolai closed, in the terminal also nothing kept) stays on disk:
`/team <name> <job>`, or "Go on" in the page, goes on with it, and `/team drop <name>`
throws it away. It takes the card of now (`internal/team/follow.go`): what the user
changed since the run last took it counts, and what the lead changed and the user did not
touch stays. What does not fit any more, such as a worker that is gone, is told to the
lead; files that such a worker made can still be joined. When a run is over, its files are removed. In the
page "Keep nothing" at the end is the end of the run too, and its report begins with "The
changes of this run were not kept." "Stop the team" in a question of a worker stops all of
them, like Stop.

The engine is `internal/team`. `internal/turn/team.go` gives a team the settings of a
turn, `team_tools.go` the MCP servers and shared files, `team_log.go` the rows in the
database, `general.go` is the general lead and `team_suggest.go` the card from words.
`internal/web/teams.go` and `team_runs.go` are the routes, `internal/commands/team.go` is
the command.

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

**A builder.** A lead whose workers all read only has the tool `team_builder`. It takes
no words of the lead: the name, the job and the rights of the new worker are always the
same, because the lead can have read text of strangers and the card keeps what stands in
it. Only a yes of the user adds the worker, also when the team runs unattended.

**The pages of a worker.** A worker with `may: changes` or `may: reads` also has `see_page`. That opens a page of its copy in the box of a look (`agent.Config.SeePage`),
without network and on a layer that is thrown away. A tool can only answer with text, so the
pictures come as a message before the next step of the model, and those of the look before go
(`Config.PendingPictures`). The newest look stands in the state as text; the pictures of the
last three are in memory (`Team.PagePicture`). The lead gets the last ones with the report.
`look.Acts` are what the call can do on the page first: up to 12 steps (click, hover, type,
press), one JavaScript expression whose value comes back as JSON, and one width in place of the
two. They run in the same box. What a measure gives is text of the page: data, cut to 4000
characters, and not shown at all when the page holds a secret value, because a script can write
it in another way. A worker that only reads cannot name a command that starts the app.

**A need that nobody said.** When a goal names a file that the agreement gives to another
worker, and a task of that worker is still open, `team_give` gives nothing and asks the lead
once for each pair of tasks (`Team.unsaid`). The same call goes through the second time: the
goal can also say to leave the file alone.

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
   the lead's copy gets the files first, then `joined` moves.

A file that cannot hold both versions keeps the joined one. The other lies beside it as
`<name>.from-<worker>` until somebody decides (`.from-team` for new project files). A path
that was once in a line stays in it: if its new version cannot be shared, the old one
stays. A file cannot take the place of a folder. More lines: `back/<task>`, `base/<task>`
and `project`.

The check also runs once before the first join. If it was red before the team began, a
red check does not hold a join back until it was green once; the lead is told each
time.

**The end.** The lead's turn is a try-first turn. The user gets its one question with
all diffs and the last check, as today. Workers never ask about files.

**A message to one worker.** While it works, the worker reads it before its next step and
the lead gets it as something to know (`Team.TellWorker`). Otherwise it is a message to the
lead that begins with "To Name:", so a normal run follows, and the lead gives the task. It
is the user's word, so it can change the task; rights, tools and limits stay those of the
card. A web worker gets it too and still never sees the project.

**A model in trouble.** An error that another model or the user can repair (`llm.TroubleOf`:
not reached, wrong key, no money, unknown model) pauses the run. It is nobody's failed try.

**Stop, restart, "Go on".** After every step that can change a file, a member's files
go to its line and its messages to a file. A stop or a crash loses at most the step
that ran. The state is one JSON file, replaced in one step, with a lock against a
second Konsolai. The files that a worker puts into `scratch` have a line of their own
(`tries/<worker>`), which is never joined.

After Stop the lead gets one call without tools: the state of each task and the last
words of each worker, but none of a worker that read strangers. It answers with a
proposal. Until the first step of the next turn is over, or until it calls `team_wait`,
no worker runs.

**The plan.** `team_plan` asks one to three `clarify` questions, with the plan as `detail` of
the first. It works once for a message. A first agreement after fewer than 40 words of
the user reminds the lead of it. Before v1.3 the question of a lead never reached the user.

**The strict customer.** `finish` of a worker that makes pages first sends its last pictures
to its model in a new talk, with only the request and the goal. What comes back holds the
finish, at most twice for a task. Without pictures (a model that reads none, a secret on
the page) nobody judges. `see_page` with `save` stores the first screen as a JPEG, never
of a page with a secret.

**What the lead reads again.** A call with a key that stands twice is refused, because Go
joins the two values and the model sees only the last. When nothing is open any more, the
lead gets all that the user wrote in this run and compares it with the result.

## Tools

Every tool is one of three kinds.

| Kind | Rule |
| --- | --- |
| reads | runs |
| changes files in the sealed copy | runs |
| acts outside and cannot be taken back | always asks, with the whole call; no "yes for all" answers it |

An unknown tool acts outside, and its answer counts as text of a stranger.

**MCP.** A worker has the servers that its card names. The key `strangers` of a server
says whether people that the user does not know can write what it shows. It is true when it
is not set.

- `strangers: false`: only for a worker that sees the project, and the lead gets it too.
- `strangers: true`: only for a worker that does not see the project. The lead gets its
  notes. This worker is asked about every page that it opens, not only about new hosts.
- A tool that counts as read-only under the trust of the server runs. Every other one acts
  outside. `allow`, `deny`, `private` and the timeout hold as in a turn.
- A server that does not answer ends the task with that reason. It is no failed try.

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

In the database a card is the same content as JSON, with a `title` for people for the team
and each worker, and `may` (`reads`, `changes` or `web`) in place of `tools`. The short
name comes from the title. `Card.Check` is the one place for the rules, for both.

**From words.** One call to the main model gets the words of the user and the models, tools
and servers that exist. Its answer goes through the same check. A card with more money,
workers or tries than the defaults is a wrong one too. A wrong one is tried once more;
then an empty card opens with the words as the goal and one line that says why. A server
is only named in the job of the worker.
Nothing is saved.

**Money.** The client asks before each call. A member's last call says what the next
one costs about, and the running calls of the others count too. A call that costs more
than the one before can pass the limit by the difference. A remote model without a
price is refused, because no limit could hold.

**Providers.** The user says yes to each provider before the first call: in the page for this
conversation of the team, in the terminal for this run. The client checks it again before every call. `privacy.allow_remote`,
`privacy.remote_roles` (role `main`) and `privacy.session_token_cap` hold as for the main
model, and a host that you declined in this process stays refused. The rule that a
sub-agent stays on the host of the main model does not hold for a team: its question
names each host and who uses it.

## What a team knows

The notes and shared files of the project go to the lead and to every worker that sees the
project, after the question of a normal session for each other computer. Pictures in the
message go to the lead only. At the end the lead looks at the page like a try-first turn.
Stored facts and project memory stay out, in both directions: what a team wrote is not
learned either.

## Limits for all teams together

- **Two teams at once** (`agent.team_runs`, 1 to 4), over all Konsolai programs of the user.
  One more waits in a line and can be stopped. The place is held while the question at the
  end is open.
- **Money.** The limit of the run, the money of the lead and the daily limit of a model pause
  the run: no failed try, no new call, exit code 4. A money limit of one worker on a YAML
  card still ends only its task.
- **Memory.** Before a worker starts and before a check, the free memory is read as for the
  low memory guard. Without room it waits for somebody to finish. The first one always
  starts.

## Two teams, one project

The first team that writes a file holds it (`holds.go`). The file tools refuse it to the
others at once, and what a command wrote is left out when the work of the worker is
collected. The lead is told which files are taken. The hold ends with the run, after the
user's answer, or one hour after a pause. It is in memory, for one Konsolai. Two programs, or
a command of the lead, can still meet in one file:

Both work on copies. When the second one is kept and a file changed since it began, the
question says so and keeps nothing by itself. "Put both together" merges file by file
and line by line into the copy of the lead. Where both changed the same lines, or the old
version is not known, the file gets marks that the lead has to solve, then the question
comes again.

## The general lead

A turn with two tools and nothing else. `team_reports` reads the newest report of each team
of the project that reports to it, or the last five of one team by name, and says where each
team stands now (`standing.go`: the board in words, as data like a report). `offer_choices` shows
at most three choices with the message for a team of this project. Which reports it read
comes from the calls, not from its text. A report stands between marks that it cannot
write, and the prompt says that it is data. A remote model is asked about once in each
conversation, before the first report goes there.

With `starts` on its card it gets two more tools. `propose_plan` shows the plan and waits for
the user, then for the teams. `send_back` gives a team of the plan a new message. Each team
runs as a normal turn of the page, so its questions, locks, limits and records are the same
as after a message of the user.

It follows the conversations that the user began from its own (`sent` in its board, so there
is no migration). Its newest conversation follows all others of the teams that report to it. `general_follow.go` shows their questions there and begins a turn of the
general lead when a run is over. The message of that turn is a quote, so it never counts as
words of the user. A user stop, a pause and a team of a running plan begin none.

Money is set aside when a team starts: a second team starts
only when the rest is enough for both. A team never starts a team, so there are two levels.

## What is stored

Migration 0027. The files of a run stay on disk; the tables never hold the content of a
file, and every text goes through the secret mask.

| Table | Holds |
| --- | --- |
| `teams` | the card, its project or none, whether it is the general lead or reports to it |
| `sessions.team_id` | the team of a conversation |
| `team_runs` | one row for each message: the board (members, tasks, states, reasons, file names, cost), the report, begin and end |

The talks of the members are rows of `agent_runs` when the run is over. While it works they
are read from its folder. A row that says "works" while nobody holds the lock of the run is
shown as paused.

Pruning old sessions removes the rows and the folders of their runs.

## What was tested

All with scripted models and the real sandbox, with both ways to mount the copies. No
real model has worked in a team yet. The tests are in `internal/team/*_linux_test.go`,
`internal/turn/*_linux_test.go`, `internal/commands/team_linux_test.go`, which types `/team`
as a user does, and `cmd/konsolai/teams_built_linux_test.go`, which drives the built program
over the API. The page was looked at by hand in a browser, 1440 and 390 wide, dark and
light, with up to 12 projects and 21 teams.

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
| two teams of two projects at once, a third waits in line | works |
| two teams of one project change the same file | the second one is told, brings in the new file, and its question comes again |
| stop, Konsolai closed and started again, then `continue` | the team goes on with the same run |
| the daily limit of a model in the middle of a run | the run pauses with the reason, nobody tries again; it goes on after more money |
| a worker wants to send something with an MCP server, answered with no | nothing is sent |
| the same, answered with "Stop the team" | nothing is sent, the run pauses without a failed try and can go on |
| a general lead with two reports that contradict each other | it names both, and its choice opens the other team |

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
- The lead cannot install anything after it read notes from the web.
- `/team` drops the quotation marks of a request, as every command does.
- Each check starts with empty build caches.
- A renamed file is a deleted one and a new one. Links are not joined, and the lead is
  told.
- The disk limit counts per copy, not per team.
- A new `.gitignore` counts only when it is in the project.
- A question of one worker holds the questions of the others back until it is answered.
- When the user stops the lead before anything waits in its copy, there is a proposal and
  no question. `/team <name> <job>` goes on.
- A regenerated answer of a team is not possible.
- A run in the terminal is not in `team_runs`.

## Not here yet

Schedules. A schedule needs a process that runs
without a window, a place where questions wait for hours, and rules for nobody being there:
no kept file, no act outside and no new provider without the user.
