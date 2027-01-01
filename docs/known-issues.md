# Known issues

| What happens | The way around it |
| --- | --- |
| Postgres cannot restore the search index (`memory_chunks`) from a dump made with `pg_dump`. Sessions are fine. | Copy the database with `createdb -T`, see [Update](install.md#update), or run `/index` again after the restore. |
| `konsolai web` waits about 10 seconds for a database that is still starting. When it takes longer, nothing is saved. The page says so. | Start `konsolai web` again. |
| On Ubuntu the package `chromium-browser` is a snap, and a snap cannot run in the sandbox. Then nobody looks at a changed page. | Install Chrome, or name another browser with `KONSOLAI_CHROME`. |
| The look at a changed page finds a secret value in the text of the page, not inside a picture, a film or a drawing (canvas). A model that can read pictures could then see it. | Turn the look off with `/set look off` when you work on such a page. |
| Two model entries with the same id and address share one daily limit. | Keep one entry, or set a limit that is enough for both. |
| Consumption does not count the short calls that sort a request, summaries of long sessions, the call that makes a card for a new team, and calls that were cut off. | Look at the bill of your provider for the exact sum. |
| With six tabs of the page open, each on a chat that runs, the page stops: nothing loads, and Yes and Stop do not arrive. A browser opens at most six connections to one address. | Close one of these tabs. What you clicked then arrives. |
| After a step without thinking, DeepSeek refuses the next step with thinking (HTTP 400). Konsolai sends that step again without thinking. It costs a moment and no tokens, and the turn goes on. | Nothing to do. |
| Konsolai knows only in English and French, from the words, that a message asks to wait for your yes before any code. For other words and languages the model has to follow it by itself. | Say it as "wait for my confirmation before writing code", or use `/set flow plan_first`. |
| The ring in the message box is not there after you load the page again, until the next answer of the model. | Nothing to do. |
| The lists and the search in Teams show the newest 500 conversations. | Older ones are still in the database. Delete what you do not need. |
| "Not tested since the last edit" also comes when only a text file, such as a README, was changed after the check. | Read the diff. When only text changed, the check before it still counts. |
| Two programs of Konsolai on one database do not know of each other that a team waits for your answer. | Work on one team in one program at a time. |
| For developers: `TestPendingClarifyAfterReload` sometimes fails on a busy computer. | Run the test again alone. |
