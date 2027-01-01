# Teams

**Teams is in beta: it works, and it is still being worked on.** A team is a lead and up to eight workers that share one job: the lead splits it, the workers do the parts at the same time, the lead joins and checks them, and you get one question at the end.

**A team costs more than one agent**, because every member reads and writes on its own, and the lead pays for splitting and joining. Whether the result is better depends on the job. For a small job, or one that cannot be split, use a normal session in Code.

## What you need

- The sandbox, so Linux with bubblewrap. Without it no team starts, only a general lead does, and the tab says what is missing.
- A database for the teams of the page, like for projects. A YAML card in the terminal works without one.
- A price in the config for every remote model that a team uses, because the money limit counts with it.

`agent.team` is on by default. `/set team off` hides the tab; `/team` then starts nothing, but still lists the teams and drops open runs.

## Make a team

Open Teams, the third tab next to Chat and Code. A team belongs to one project, or to "No project".

1. Say in your own words what the team should do. One call to your main model makes a card from it. A remote model gets these words, the names and prices of your models and the names of your MCP servers. You are asked first, unless you chose "Always for this host". This call belongs to no session, so it is not in Consumption.
2. Check the card. Nothing is saved and nothing starts before you say so. "Fill in the card myself" skips the call. A card that is not saved, and your words, stay in this browser tab. After "Save the team" the words stand in the message box, so you can send them as the first job. When your words ask for files and there is no project yet, the workers still get "Builds and designs", and the card asks you to choose a project first.

![The card of a team: the lead, three workers, what each may do, and the limits](assets/screens/team-card.png)

The card has:

| Field | Meaning |
| --- | --- |
| Name, goal | what the team is for; the lead reads the goal |
| Your words | what you wrote when you made the team, up to 8,000 characters. The lead gets them with every message, before what it reads in the project. A worker never gets them, only its own task |
| Project | one of your projects, "New project" with a folder on this machine, or "No project". The path of the folder stands next to it. It can change until the first conversation; after that, use "Copy to another project" |
| Lead | its model and effort. It gets all tools below, except those of servers that strangers can write to |
| Workers | the name, the job, the model, the effort, what each may do, and its MCP servers |
| Money for one run | $5 when you do not change it, for the lead and all workers together |
| Workers at most | 4 when you do not change it, 8 is the most. "Add a worker" raises it |
| Failed tries before it stops | 3 when you do not change it, for each task |
| The lead may change the team | only inside your limits. A new provider, more access or more money asks you. It can take out a worker that the job does not need, for this run: the board says why, and what the worker did stays there. Your card keeps the worker |

What a worker may do is one of four:

- **Reads only**: it sees the project and writes notes.
- **Builds and designs**: it changes files in a sealed copy of its own. Nothing reaches your project before your yes. It decides how the pages it makes look, and opens them in a browser while it works, and so do you. See [the pages of a worker](#the-pages-of-a-worker).
- **Reads the web**: it never sees the project. Its notes count as text of strangers, and whoever reads them has no way out any more.

A team without a folder has only workers that write notes. Its result is the report.

**No builder?** When a job needs files and no worker of the team may change them, the lead asks "Add a builder?" before it begins. The builder works with the model of the lead, in a sealed copy like the others. After a yes it stays in the team card, where you can change it. In the terminal it is there for that run only. After a no the lead writes the files itself and does not ask again in this conversation, until Konsolai starts again. The lead never asks when "The lead may change the team" is off.

Changes of a card are saved at once. While the team works, they count from the next run on; only a higher money limit counts right away. A run that is paused, was stopped or failed goes on with the card of now, and says so: "Goes on with the new card". The lead is told what changed, and what a worker made that is not there any more can still be joined. A new provider asks you first. "Copy to another project" copies the card, not the conversations.

## MCP servers

A worker can have MCP servers. What it may get depends on one question in the settings about each server: **"Can people you don't know write what this shows you?"**

- **Yes** (the default), such as mail or public issues: only for a worker that does not see the project.
- **No, only me or my team**, such as your own test database: only for a worker that sees the project.

Reading runs without a question when the trust that you gave the server says so. Everything else, such as sending a message, asks you each time and shows the whole call. No "yes for all" answers it. See [mcp.md](mcp.md).

## Work with it

Each message is one run of the team. The card in the conversation shows who does what and what it costs, "Watch the work" shows the board with who waits for whom, and you can stop one worker or all of them. A message while the team works goes to the lead, which reads it before its next step. Workers start together. One waits for another only when it must read or run the real files of that one, or when you say so. The time of a run does not count the time that it waits for you.

**The work.** "Work" shows who does what now. While no worker has a task, the lead shows its own newest step, and its steps stand below. "Last message" shows the work of your newest message, "All" that of every message of the conversation, the newest first.

**One worker.** On "Work", a double click on a worker, or "Open conversation" below, shows all that it did in this conversation. While it works, you see what it thinks as it comes, or that it writes its next step. In the box there you write to this worker. While it works, it reads the message before its next step, and the lead gets the message too. When it has nothing to do while the team works, only the lead gets the message. While the question at the end is open, the message counts as a change to the work. When the team is done, it starts a new run: the lead gives the task to this worker, joins and checks it, and you get one question at the end. Your message can change the task, but not the rights, the tools or the limits of the worker.

### The pages of a worker

A worker that "Builds and designs" chooses one style for the pages of its task and makes them with it, unless you, the project or the agreement said how they look. When more than one worker builds, the lead gives all pages to one of them, so that they look like one app. After each page it opens it in a browser in the sandbox, on a phone and on a desktop, repairs what is wrong and looks again. A model that cannot read pictures gets what is wrong as text. Chromium or Chrome must be on this machine, and [the look](safety.md#looking-at-the-page) must be on.

You see the same page while it works, beside the chat: the newest picture for the desktop or the phone, what it did last and what it thinks. It opens by itself with the first picture; on a small screen press "Show the page". Click what should change and write how. While something is chosen the picture stays, and a line says when there is a newer one. The worker gets your words with the element before its next step. Without a click your words are about the whole page. A click on the worker opens its conversation: the page stands beside it there too, and its older steps are one line each below what it said. To stop it, press "Stop" there.

- The tools over the page: desktop or phone, an arrow to point (V), a hand to move the page (H, or hold Space), and the zoom (+, -, 0 fits it).
- A new page comes to you first. The team writes no tests of its looks until you say that it is good. What computes, saves or sends something is tested as always.
- A page that you closed stands in the list behind the button at the right of the bar.
- A picture is how the page looked at the last look, not the running app. Nobody can click through it.
- The pictures are in memory only. A pause and the end of the run keep the newest. They go when Konsolai stops; what was found stays. The one that you look at stays until you leave the page.
- A page behind a sign-in is opened with the test account that the app makes itself.
- The worker can click, type and press keys on its page, and measure it. This is the only browser that a team has: nobody installs another one. A worker that only reads can open the page too.
- While the question at the end is open, write the change there.

The lead gets the last pictures of the page with the work of this worker, or what was found as text.

**A page that is ready** comes to you while the others go on: its pictures, and "Keep it now?". Keep it, change something, or decide later; then the question at the end covers it.

At the end the lead looks at a changed page in a browser, like a normal session. The pictures stand next to the question, and when it could not look, the reason stands in the card. Then you get a report of at most 150 words and one question about the files: keep all, some, or nothing. When somebody changed the same files in the meantime, you are told, and "Put both together" lets the team join both versions. Nothing is overwritten without a question. After your yes, the line says where the files are, such as "Kept in ~/shop". With "Keep nothing" the run is over, and its report says so.

![The question at the end: the check, the pictures of the page, and the files of each worker](assets/screens/team-question.png)

**Run the app.** After you kept the files, ask the team to run the app. It starts as in Code: a question, the app on your machine, its link and the stop button. See [safety.md](safety.md#starting-an-app). When the files are not kept, nothing starts, and the lead says so. A lead that read text of strangers cannot start it; "Start it" on the page still can.

**A model that does not answer.** When a model cannot be reached, its key is wrong, its provider has no money left or does not know it, the run pauses and says so in one sentence. "Edit team" opens the card, where you can choose another model, and "Go on" goes on. What the program said is behind "Details".

**A small plan first.** When your request leaves much open, the lead shows in two or three lines what it will make and asks at most three questions. Click an answer, write your own, or skip. A clear request starts at once.

**Good pages.** A worker that makes pages starts from a good example: yours, when you give a picture or a link, else one that comes with Konsolai. Before it finishes, somebody else looks at the page like a strict customer and names the three worst defects, at most twice. A page about a product shows real pictures of it, never an imitation.

**Stop.** All workers stand still at once and nothing is lost, also not their own tries. The lead says where each one is and what it would do next. Nobody goes on before you answer. A second Stop ends that answer too.

**Limits.** At a limit the run pauses, and a button leads to that limit: the money of the team, or the daily limit of a model in the settings. Then press "Go on". When less than 15 percent of a daily limit is left, a line over the message box says it before you start. At most two teams work at the same time (`agent.team_runs`, 1 to 4); one more waits in a line.

**One file, one team.** The first team that writes a file holds it. Other teams in the project can read it and are refused when they write it, with the name of the team that has it. The file is free again when you kept or refused the work, or one hour after a pause. Files that every team needs, such as `package.json`, are never held.

**Waiting for you.** The start screen of Teams lists what waits for you in all projects. A run that you stopped yourself is not in it.

**A command that hangs.** After one minute the card shows it with its time, and you can stop that worker. A command that only tries a page ends after two minutes.

**In the terminal** `/team` lists the teams of this folder and your YAML cards, `/team <name> <job>` starts one. When a file and a team of the page have the same name, the file counts. What a team does in the terminal is not shown under Teams in the page. See [commands.md](commands.md#teams).

## The general lead

Each project can have one general lead, also before its first team: New team, "Create the general lead". It reads the reports of the teams that report to it, compares them and advises. It has no folder, no files, no shell, no network and no MCP server, and it starts no team by itself. It can offer up to three choices, each with a message for one team. A choice shows the message first: change it, send it from there, or open the conversation of that team with it. When no team fits the work, it can offer a new one: "Make this team" opens New team with its words, and you check the card before anything is saved.

**Ask it where the work is.** It sees each team that reports to it at that moment: who works on what and since when, the last step, what is done, what waits, why a team paused, and what it costs.

**It follows all teams that report to it**, also those that you started elsewhere. What you began from one of its conversations comes back there, the rest in its newest one.

- One line for each team says how it stands and what it costs.
- A question of the team stands there too. You answer it in place, and only you do.
- When the team is over, the general lead reads the report and writes what came out. That is one more short answer of its model, with its cost.
- After your Stop or a pause it writes nothing. Ask it, and it says why the team stands still.

**In the sidebar** its teams stand inside it. An arrow folds a team, and its title then says what works or waits for you in it. A right click or the three dots on a team give New conversation, Edit and Delete. "General lead" at the top of every team page leads back to its conversation.

**Work** shows all its teams with who does what. A click opens the work of a team or of one worker.

**It can start teams.** The switch "May start teams" on its card is off by default. With it on, you write a goal, and the general lead answers with a plan and one question: which team gets which message, which team waits for the files of another, and the most that all of it can cost. You start it, change it with your own words, or say no. Nothing starts before your yes.

- Each team then does a normal run in a conversation of its own, with the limits of its card, and asks you about its files. The question also stands in the conversation of the general lead, which never answers for you.
- A team that needs the files of another waits until you kept them. When you keep nothing, it does not start.
- "Money for all teams" on the card ($10 when you do not change it) is the most that the teams of one plan use together. What the general lead itself may use is "Money for one answer".
- The conversation shows one line for each team: how it stands, what it costs, and "Open". "Stop all" stops the general lead and its teams.
- It can send a team back with a new message, at most twice, inside the same plan and money. When it read text that people you don't know can write, or when that is not known, it asks you first and shows the message.
- It never sees your files and never changes a card. A team cannot start another team.
- When Konsolai was closed in the middle, the plan does not go on by itself. A team that did not finish has "Go on" in its own conversation, and a team that still waited did not start.

The general lead costs money too, on top of the teams. For one job for one team, write to that team.

## What a team knows

The notes and shared files of the project go to the lead and to every worker that sees the project, with the same question for remote models as in a session. Pictures in your message go to the lead only. Stored facts and project memory are not used, and what a team writes does not get into them.

## What it cannot do

- No worker installs packages. The lead does, after the usual question. After a pause a lead without network gets them back for its checks; its report says what you install in the project.
- You cannot write to one worker in the terminal.
- There are no schedules: a team works only after a message of yours or a plan that you agreed to.
- A file cannot take the place of a folder with the same name. The folder stays, and the lead is told.
- An answer of a team cannot be written again. Send a new message.

## Going back

A run that is open must be over before you go back to v1.2.1.

v1.2.0 does not know "May start teams". Switch it off before you go back. Otherwise the general lead does not start there and says "invalid team card", until you change something on its card once.

v1.1.1 opens a database with teams. It does not know them, so their conversations stand between the normal sessions there. A message in one starts one agent, not the team. A project with teams cannot be deleted there. Going forward again, the teams are still there. When you let v1.1.1 write the last answer of such a conversation again, the card and the report of the team stay as they were.

To take only the teams out, stop every Konsolai, make a copy of the database as in [projects.md](projects.md#update-from-v10), and run this. It deletes the teams and what their runs show. Their conversations stay as normal sessions:

```sql
BEGIN;
ALTER TABLE sessions DROP COLUMN team_id;
DROP TABLE team_runs, teams;
DELETE FROM schema_migrations WHERE version = 27;
COMMIT;
```
