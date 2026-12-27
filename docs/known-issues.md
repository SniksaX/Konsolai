# Known issues

| What happens | The way around it |
| --- | --- |
| Postgres cannot restore the search index (`memory_chunks`) from a dump made with `pg_dump`. Sessions are fine. | Copy the database with `createdb -T`, see [Update](install.md#update), or run `/index` again after the restore. |
| `konsolai web` saves nothing when it starts before the database is ready. The page says so. | Start `konsolai web` again. |
| Without a config, `/doctor` shows fixes that do not help, such as `chmod` for a file that does not exist. | Connect a model first, see the [README](../README.md#connect-a-model). |
| `/doctor` marks a missing Chromium with `✗`, although only PDF and Mermaid export need it. | Ignore the line if you do not export. |
| Two model entries with the same id and address share one daily limit. | Keep one entry, or set a limit that is enough for both. |
| Consumption does not count the short calls that sort a request, summaries of long sessions, and calls that were cut off. | Look at the bill of your provider for the exact sum. |
| With six tabs of the page open, each on a chat that runs, the page stops: nothing loads, and Yes and Stop do not arrive. A browser opens at most six connections to one address. | Close one of these tabs. What you clicked then arrives. |
| "Go on" is missing when the model used all its output for thinking. | Type `continue`. |
| For developers: `TestCheckHintOnPTY/hint` and `TestPendingClarifyAfterReload` sometimes fail on a busy computer. | Run the test again alone. |
