# Teams

Teams are new. A team is a lead and up to eight workers that share one job: the lead splits it, the workers do the parts at the same time, the lead joins and checks them, and you get one question at the end.

**A team costs more than one agent**, because every member reads and writes on its own, and the lead pays for splitting and joining. Whether the result is better depends on the job. For a small job, or one that cannot be split, use a normal session in Code.

## What you need

- The sandbox, so Linux with bubblewrap. Without it nothing starts, and the tab says what is missing.
- A database, like for projects.
- A price in the config for every remote model that a team uses, because the money limit counts with it.

`agent.team` is on by default. `/set team off` hides the tab and the command.

## Make a team

Open Teams, the third tab next to Chat and Code. A team belongs to one project, or to "No project".

1. Say in your own words what the team should do. One call to your main model makes a card from it. A remote model gets only these words and the names of your models and tools, and you are asked first. This call belongs to no session, so it is not in Consumption.
2. Check the card. Nothing is saved and nothing starts before you say so. "Fill in the card myself" skips the call.

The card has:

| Field | Meaning |
| --- | --- |
| Name, goal | what the team is for; the lead reads the goal |
| Lead | its model and effort. It gets all tools below, except those of servers that strangers can write to |
| Workers | the name, the job, the model, the effort, what each may do, and its MCP servers |
| Money for one run | $5 when you do not change it, for the lead and all workers together |
| Workers at most | 4 when you do not change it, 8 is the most |
| Failed tries before it stops | 3 when you do not change it, for each task |
| The lead may change the team | only inside your limits. A new provider, more access or more money asks you |

What a worker may do is one of three:

- **Reads only**: it sees the project and writes notes.
- **Changes files**: in a sealed copy of its own. Nothing reaches your project before your yes.
- **Reads the web**: it never sees the project. Its notes count as text of strangers, and whoever reads them has no way out any more.

A team without a folder has only workers that write notes. Its result is the report.

Changes of a card are saved at once. While the team works, they count from the next run on; only a higher money limit counts right away. "Copy to another project" copies the card, not the conversations.

## MCP servers

A worker can have MCP servers. What it may get depends on one question in the settings about each server: **"Can people you don't know write what this shows you?"**

- **Yes** (the default), such as mail or public issues: only for a worker that does not see the project.
- **No, only me or my team**, such as your own test database: only for a worker that sees the project.

Reading runs without a question when the trust that you gave the server says so. Everything else, such as sending a message, asks you each time and shows the whole call. No "yes for all" answers it. See [mcp.md](mcp.md).

## Work with it

Each message is one run of the team. The card in the conversation shows who does what and what it costs, "Watch the work" shows the board with who waits for whom, and you can stop one worker or all of them. A message while the team works goes to the lead, which reads it before its next step.

At the end you get a report of at most 150 words and one question about the files: keep all, some, or nothing. When somebody changed the same files in the meantime, for example another team, you are told, and "bring in the new files" lets the team join both versions. Nothing is overwritten without a question. With "Keep nothing" the run is over, and its report says so.

**Limits.** At the limit of the run, or at the daily limit of a model, the run pauses and says which limit it was. That is no failed try. Give more money, or wait for the next day, and press "Go on". The same after Stop, or after Konsolai was closed. What waits for you, in all projects, stands on the start screen of Teams under "Waiting for you", and a small square on the switch says that there is something. A run that you stopped yourself is not in that list. At most two teams work at the same time (`agent.team_runs`, 1 to 4), one more waits in a line. A team keeps its place while its question is open. When memory is short, a worker waits for another one to finish.

**In the terminal** `/team` lists the teams of this folder and your YAML cards, `/team <name> <job>` starts one. When a file and a team of the page have the same name, the file counts. What a team does in the terminal is not shown under Teams in the page. See [commands.md](commands.md#teams).

## The general lead

Each project can have one general lead. It reads the reports of the teams that report to it, compares them and advises. It has no folder, no files, no shell, no network and no MCP server, and it never starts anything. It can offer up to three choices, each with a message for one team. A choice opens the conversation of that team with the message in the box, and you send it, or not.

## What a team knows

The notes and shared files of the project go to the lead and to every worker that sees the project, with the same question for remote models as in a session. Pictures in your message go to the lead only. Stored facts and project memory are not used, and what a team writes does not get into them.

## What it cannot do

- No worker installs packages. The lead does, after the usual question.
- You cannot write to one worker, only to the lead.
- The general lead gives no work to teams, and there are no schedules.
- An answer of a team cannot be written again. Send a new message.

## Going back

v1.1.1 opens a database with teams. It does not know them, so their conversations stand between the normal sessions there. A message in one starts one agent, not the team. Going forward again, the teams are still there.

To take only the teams out, stop every Konsolai, make a copy of the database as in [projects.md](projects.md#update-from-v10), and run this. It deletes the teams and what their runs show. Their conversations stay as normal sessions:

```sql
BEGIN;
ALTER TABLE sessions DROP COLUMN team_id;
DROP TABLE team_runs, teams;
DELETE FROM schema_migrations WHERE version = 27;
COMMIT;
```
