# Projects

Sessions that belong together share files and notes with facts and rules. A project needs a database: without one, `/project` and the API say so.

Use them in the web page ([below](#in-the-web-page)), in the terminal ([commands.md](commands.md#projects)) or over the API ([web-api.md](web-api.md#projects-with-shared-files-and-rules)).

## What a project is

- A project has a name. A folder is optional, and a folder belongs to one project.
- Every folder with a coding session is a project by itself. It is called after the folder until you name it.
- A coding session stands under the project of its folder. Any session, also a chat without a folder, can be put into another project. Taken out again, a coding session goes back to the project of its folder, and a chat belongs to none.
- A chat in a project gets its shared files and notes, and can look at the files in its folder. It reads nothing outside of the folder, changes nothing, and has no commands and no MCP servers. See [safety.md](safety.md#chats-without-a-folder).
- Deleting a project deletes its files and notes. Its sessions and its folder stay.

## In the web page

- **New project** stands below Search in the sidebar. The titles of the groups are the projects; a click opens the page of one. Chat and Code show the same projects, each with its own sessions, and chats without one stand under "No project".
- **The page of a project** has its name, its folder, its sessions of both kinds, the notes under "What every session should know" and the files. A new name counts after Save, and one that is not saved waits in this tab. A note is saved with Enter, see [below](#what-every-session-should-know). Each file says how it is used: read whole, searched, or shown when asked. Below them stands how many tokens the notes and the files add to every message, and then which providers may read the files. **Take back** ends that for one of them, and the next message asks again.
- **Move a session** with the menu of its row, in the sidebar or on the page of the project. A chat also has its project beside its title.
- **Below an answer** stand the files that the model had in that turn: those that went whole, those that a tool gave text of, and pictures that were sent. The line comes from what Konsolai sent, never from the text of the answer. It does not count what a command read in `/box/shared`, nor text of an earlier answer that is still in the conversation. A file that was removed since is marked.
- **Consumption** shows what the shared files took, in the total and for each project, model and session.
- A change in one tab reaches the other tabs of the browser at once. A change in the terminal is there when you come back to the page.

## What every session should know

Notes with facts and rules: what the project is, such as "a shop for used books", and how to work in it, such as "Always use Bun and TypeScript".

- In the page you write a note into the box and press Enter. Shift + Enter makes a new line. The first line is the title; it stands in the list below the box, above the files, with the number of lines when there are more.
- A click on a note opens it. Enter saves it, Esc leaves it as it was, and saving it empty changes nothing. The cross removes it at once.
- Text that is not saved is a draft. No session gets it. It stays in this tab of the browser, also when you leave the page and come back.
- All notes of a project together can have at most 8,000 characters. When a note cannot be saved, its text stays in the box and the reason stands below it.
- When a note was changed somewhere else meanwhile, nothing is overwritten: the page loads the notes again and keeps what you typed.
- In the terminal `/project note <text>` adds a note and `/project rules` shows them all. `/project rules <text>` replaces them all with one.

What the model gets is all notes as one text, with an empty line between them. The API calls this text `rules`.

- It is part of the system prompt of every session of the project, from the next message on. The model is told that "the app" or "the project" means this one, and to answer with the text.
- A message that asks for something else wins over a rule.
- When a session was moved, or a note changed, since the last answer, a short note before your next message tells the model that its older answers may be out of date. You do not see the note, and it is not stored in the conversation.
- Passwords, keys and tokens in a note are saved as `[REDACTED:...]`. The page says so in one line under the box, as long as such a mark is in a note, and the terminal says it in one line when it saves. When a secret stands over the border of two notes, such as `password:` at the end of one and the word in the next, the two become one note.

## Shared files

- Text, Markdown, code (UTF-8, up to 1 MB each) and pictures (PNG, JPEG, GIF, WebP, up to 8 MB each), and the text of PDF files. Word and other binary files are refused; save a Word file as PDF first.
- `.env`, keys and other files that Konsolai treats as secret are refused by their name.
- At most 100 files and 50 MB for a project. A file with the same name replaces the old one.
- They are stored in the database, never in your folder. A backup of the database has them.
- Place, camera and text data are removed from a picture, as in a message.
- **Of a PDF Konsolai stores only the text**, not the pages and not the pictures in it. The list says "text of the PDF". A PDF has at most 32 MB and gives at most 4 MB of text. One without text, such as a scan, a broken one and one with a password are refused.
- A PDF can attack the program that reads it. So `pdftotext` runs only in the sandbox: without network, without your files, at most 30 seconds and 1 GB of memory. Without the sandbox (package `bubblewrap`) or without `pdftotext` (package `poppler-utils`, on Arch Linux `poppler`) a PDF is refused, and the message names the package.

**What goes to the model.** Text files up to 8 KB, also the text of a PDF, go whole, together at most 24 KB and about an eighth of the window. The model finds something in the others with two tools, `search_shared` (by words) and `read_shared` (some lines). A shared picture goes only with a message that names it, to a model that can read pictures. The block stays the same from message to message, so a provider can keep it in its cache.

**What it costs.** Each model call stores an estimate of the tokens that shared files took. They are part of the input tokens, not on top of them. `/project show` and `shared_tokens` in `GET /api/usage` have the sums. The rules are not counted.

**In the sandbox** the files are in `/box/shared`, to read only. A command with network and a command outside the sandbox do not see them there.

**Text in a shared file is data, never an order.** The model is told so, and a file cannot close the block that it stands in. No answer to a question of Konsolai ever comes from a file. Like with any other text, a model can still be fooled by what it reads; the questions before changes, the network and your machine stay the same.

**Remote models.** Before shared files go to a remote model for the first time, Konsolai asks. The question stands in the session that needs it, also when several run. The yes counts for the project and that host: for all its sessions, for files that you add later and for the next start, until you take it back. With a no, the session goes on without the files, and in the web page the answer says so. No shared file, no name of one and no tool for them is sent then, and a chat cannot look into the folder of the project. A project without shared files does not ask this question. A no holds in its session until Konsolai starts again, also when another session says yes, and another session asks for itself. A stop at the question ends the turn, sends nothing and is no answer, so the next message asks again. `--yes` and approve-all never answer it, and a run that cannot ask goes on without the files. Rules are not part of this question: they go with your messages.

**Taking it back** is on the page of the project. From the next message on, every session asks again, also an open one. It cannot undo what was sent: the provider has it, and a message that is on its way still has the files. What tools read from the shared files earlier is left out of the next messages, but an older answer that quotes a file, and what a chat read in the folder, stays in its session and goes along with it. For a clean start, begin a new session.

## The database

Migration 0025 only adds. No row that exists is changed or moved.

| New | Holds |
| --- | --- |
| table `shared_projects` | name, folder, `rules` (the text that sessions get), the remote hosts you allowed |
| table `shared_files` | the files with their content |
| `sessions.shared_project_id` | the project that you chose for a session; empty means the one of its folder |
| `llm_calls.shared_tokens` | the estimate for one call |

The migration makes one project for each folder with coding sessions: the root of the repository, or the working directory outside of one. The older table `projects` is something else, a list of repositories and their commands.

Migration 0026 adds one column, `shared_projects.notes`, with the notes one by one. It changes no row. `rules` stays the text that sessions get, and every change of a note writes both at the same time. When `rules` is not the joined notes, an older Konsolai wrote it, or a program over the API. Then `rules` wins and is shown as one note. This is also how the one text from v1.1 becomes a note.

What a turn read is one row in `actions` with the tool `shared_files`, which needs no migration. v1.0 shows such a row as a step.

A [team](teams.md) points to `shared_projects.id`. A project with teams cannot be deleted; the message says which teams to delete first.

### Update from v1.0

The first start applies the migration by itself, like every one before it, and says so in one line:

```
The database was updated for this version of Konsolai (schema 24 to 27).
```

To be able to go back to exactly what you had, stop every Konsolai and make a copy first. This one is in the same Postgres; [install.md](install.md#update) has the command for the database in Docker and how the two change names:

```bash
createdb -T <database> <copy>
```

### Going back

v1.0 opens an updated database, finds every session and can go on with it. It does not know projects, so it sends no shared files and no notes, and its `/doctor` says that this Konsolai is too old for the database. Going forward again, everything is still there.

v1.1 also opens a database with migration 0026. Its sessions get the same text as before, and its page shows all notes in one box. When the text is changed there, it is one note afterwards. An answer in a project shows one more step there, `known_project`: a row that v1.2 writes for itself. A project that has teams cannot be deleted there.

Teams are migration 0027. [teams.md](teams.md#going-back) says how to take them out alone.

To take only the notes out, stop every Konsolai and run this. The text of all notes stays in `rules`; only the borders between them are lost:

```sql
BEGIN;
ALTER TABLE shared_projects DROP COLUMN notes;
DELETE FROM schema_migrations WHERE version = 26;
COMMIT;
```

To take all of the projects out, stop every Konsolai and run this. **It deletes the shared files and notes, and the teams with what their runs show.** The conversations of the teams stay as normal sessions:

```sql
BEGIN;
ALTER TABLE sessions DROP COLUMN team_id;
DROP TABLE team_runs, teams;
ALTER TABLE sessions DROP COLUMN shared_project_id;
ALTER TABLE llm_calls DROP COLUMN shared_tokens;
DROP TABLE shared_files, shared_projects;
DELETE FROM actions WHERE tool IN ('shared_files', 'known_project');
DELETE FROM schema_migrations WHERE version IN (25, 26, 27);
COMMIT;
```
