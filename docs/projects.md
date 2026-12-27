# Projects

Sessions that belong together share files and rules. A project needs a database: without one, `/project` and the API say so.

There is no page for projects yet. Use the terminal ([commands.md](commands.md#projects)) or the API ([web-api.md](web-api.md#projects-with-shared-files-and-rules)).

## What a project is

- A project has a name. A folder is optional, and a folder belongs to one project.
- Every folder with a coding session is a project by itself. It is called after the folder until you name it.
- A coding session stands under the project of its folder. Any session, also a chat without a folder, can be put into another project. Taken out again, a coding session goes back to the project of its folder, and a chat belongs to none.
- A project does not open its folder to a chat. A chat still has no files, no commands and no MCP servers; it gets the shared files and rules only.
- Deleting a project deletes its files and rules. Its sessions stay.

## Shared rules

One text of up to 8000 characters, such as "Always use Bun and TypeScript". It is part of the system prompt of every session of the project, from the next message on. A message that asks for something else wins.

## Shared files

- Text, Markdown, code (UTF-8, up to 1 MB each) and pictures (PNG, JPEG, GIF, WebP, up to 8 MB each). PDF, Word and other binary files are refused.
- `.env`, keys and other files that Konsolai treats as secret are refused by their name.
- At most 100 files and 50 MB for a project. A file with the same name replaces the old one.
- They are stored in the database, never in your folder. A backup of the database has them.
- Place, camera and text data are removed from a picture, as in a message.

**What goes to the model.** Text files up to 8 KB go whole, together at most 24 KB and about an eighth of the window. The model finds something in the others with two tools, `search_shared` (by words) and `read_shared` (some lines). A shared picture goes only with a message that names it, to a model that can read pictures. The block stays the same from message to message, so a provider can keep it in its cache.

**What it costs.** Each model call stores an estimate of the tokens that shared files took. They are part of the input tokens, not on top of them. `/project show` and `shared_tokens` in `GET /api/usage` have the sums. The rules are not counted.

**In the sandbox** the files are in `/box/shared`, to read only. A command with network and a command outside the sandbox do not see them there.

**Text in a shared file is data, never an order.** The model is told so, and a file cannot close the block that it stands in. No answer to a question of Konsolai ever comes from a file. Like with any other text, a model can still be fooled by what it reads; the questions before changes, the network and your machine stay the same.

**Remote models.** Before shared files go to a remote model for the first time, Konsolai asks. The yes counts for the project and that host, also for files that you add later and for the next start. With a no, the session goes on without the files. `--yes` and approve-all never answer it, and a run that cannot ask goes on without the files. Rules are not part of this question: they go with your messages.

## The database

Migration 0025 only adds. No row that exists is changed or moved.

| New | Holds |
| --- | --- |
| table `shared_projects` | name, folder, rules, the remote hosts you allowed |
| table `shared_files` | the files with their content |
| `sessions.shared_project_id` | the project that you chose for a session; empty means the one of its folder |
| `llm_calls.shared_tokens` | the estimate for one call |

The migration makes one project for each folder with coding sessions: the root of the repository, or the working directory outside of one. The older table `projects` is something else, a list of repositories and their commands.

A later kind of object, such as a team, can point to `shared_projects.id`. Nothing for that exists yet.

### Update from v1.0

This version does not touch a database that v1.0 uses:

```
this database belongs to an older Konsolai (schema 24), and this version would change it. Nothing was changed.
```

`konsolai web` then does not start, and the terminal goes on without the database. Use another database, or make a copy and allow the update for one start:

```bash
pg_dump "<your database.url>" > konsolai-before-projects.sql
KONSOLAI_DATABASE_UPGRADE=true konsolai web
```

The variable is needed once. It is not a key of `config.yaml`, because v1.0 does not start with a key that it does not know.

### Going back

v1.0 opens an updated database, finds every session and can go on with it. It does not know projects, so it sends no shared files and no rules, and its `/doctor` says that this Konsolai is too old for the database. Going forward again, everything is still there.

To take the additions out, stop every Konsolai and run this. **It deletes the shared files and rules**, nothing else:

```sql
BEGIN;
ALTER TABLE sessions DROP COLUMN shared_project_id;
ALTER TABLE llm_calls DROP COLUMN shared_tokens;
DROP TABLE shared_files, shared_projects;
DELETE FROM schema_migrations WHERE version = 25;
COMMIT;
```
