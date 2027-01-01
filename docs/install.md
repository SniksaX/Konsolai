# Install and update

The short way for Linux is in the [README](../README.md#install). This page has the rest.

## What you need

| Part | For | Notes |
| --- | --- | --- |
| A model server | Everything | Any server with `/v1/chat/completions` and `/v1/models`: Ollama, llama.cpp, vLLM, or a provider with an API key. |
| bubblewrap | The sandbox on Linux | The package `bubblewrap`. Without it every command of the model asks first, also one that only looks. See [Without a sandbox](#without-a-sandbox). |
| git | Commits, and leaving out what git ignores | The package `git`. |
| Postgres with pgvector | Sessions that stay | Optional, see [Keep your sessions](#keep-your-sessions). |
| Chromium | PDF and Mermaid export, and the look at a changed page | Optional. `KONSOLAI_CHROME` names another one. |
| `pdftotext` | PDF files that a project shares | Optional, and only with the sandbox. The package `poppler-utils`, on Arch Linux `poppler`. |
| `wl-copy`, `xclip` or `xsel` | `/copy` in the terminal | Optional. |

`konsolai /doctor` checks all of this. A line with `!` or `✗` for a part that you do not use is no problem.

## Ubuntu blocks the sandbox

Ubuntu 23.10 and later can stop bubblewrap with AppArmor. Konsolai then shows `no sandbox: AppArmor on this system blocks bubblewrap`, and every command asks, also one that only looks. `konsolai /doctor` and the line above the message box show one command that fixes it. It writes the file `/etc/apparmor.d/konsolai`, a rule that lets only Konsolai, and what it starts, make a sandbox. It stays after a reboot and after an update of Konsolai. When you move the program, run the new command from `/doctor`. Start Konsolai again afterwards.

To take the rule away: `sudo apparmor_parser -R /etc/apparmor.d/konsolai && sudo rm /etc/apparmor.d/konsolai`.

## Without a sandbox

Commands run on your machine. Unless you skip the questions, nothing changes without your yes, to the plan or to the command. Commands that only look may run without asking.

| Where | A command that changes something | A command that only looks, such as `ls` | With `--yes` |
| --- | --- | --- | --- |
| macOS, in a container, or with `safety.sandbox: off` | Asks, unless it is in the plan that you approved | Does not ask | Runs without a question, also with network |
| Linux, when the sandbox cannot start | Asks every time, also after a plan | Asks | Is refused |

**`--yes`** says yes to the plan and to every ordinary question, so nobody asks you before a change. It never says yes to a file that can run code later, such as a `Makefile`, or to running a file that was written in the same turn. `/yes on`, `approve: all_safe` and "Skip the ordinary questions" on the page answer the same questions, and none of them says yes to those files.

## macOS

Use `konsolai-darwin-arm64` for Apple silicon and `konsolai-darwin-amd64` for Intel. What macOS lacks is in the [README](../README.md#macos).

```sh
curl -fsSLO https://github.com/SniksaX/Konsolai/releases/latest/download/konsolai-darwin-arm64
curl -fsSLO https://github.com/SniksaX/Konsolai/releases/latest/download/SHA256SUMS
grep konsolai-darwin-arm64 SHA256SUMS | shasum -a 256 -c
mkdir -p ~/.local/bin
install -m 0755 konsolai-darwin-arm64 ~/.local/bin/konsolai
export PATH="$HOME/.local/bin:$PATH"
```

The program is not signed. If macOS blocks it: `xattr -d com.apple.quarantine ~/.local/bin/konsolai`.

## Other ways

| Way | Command | Notes |
| --- | --- | --- |
| Go | `go install github.com/SniksaX/Konsolai/cmd/konsolai@latest` | Goes to `$(go env GOPATH)/bin`. |
| Source | `git clone https://github.com/SniksaX/Konsolai.git && cd Konsolai && scripts/build.sh` | Needs the Go version in `go.mod`; writes `~/.local/bin/konsolai`. |
| Docker | `docker run --rm -it --user "$(id -u):$(id -g)" -v "$PWD":/work -v "$PWD/config.yaml":/config/config.yaml ghcr.io/sniksax/konsolai:latest` | The terminal only. Write `config.yaml` first. Commands run in the container without a sandbox inside it. `latest-full` adds Chromium. A model server on your machine is `host.docker.internal`, not `localhost`. |

## Keep your sessions

Without a database, sessions, Changes and Consumption are kept in memory and are gone when Konsolai ends. With Postgres they stay. This starts one that only your machine can reach:

```sh
docker run -d --name konsolai-db --restart unless-stopped -p 127.0.0.1:55434:5432 \
  -e POSTGRES_PASSWORD=konsolai -e POSTGRES_DB=konsolai \
  -v konsolai-db:/var/lib/postgresql/data pgvector/pgvector:pg17
echo "127.0.0.1:55434:*:postgres:konsolai" >> ~/.pgpass
chmod 600 ~/.pgpass
konsolai /set database "postgres://postgres@127.0.0.1:55434/konsolai?sslmode=disable"
```

Now run `konsolai /doctor` until it says `database  reachable`; a new database needs a few seconds. Then start Konsolai: it makes the tables. `konsolai web` waits about 10 seconds for a database that is still starting; Ctrl+C stops it. When the database takes longer, nothing is saved until you start Konsolai again, and the page says so. A Postgres of your own works too: it needs the extension `vector`, and the user must be allowed to create it. The password belongs in `~/.pgpass` or `KONSOLAI_DATABASE_URL`, not in the config file.

## Update

A new version can change the database at its first start, and settings that you save with it can be unknown to an older version, which then does not start. So before you update, stop every Konsolai and copy both:

```sh
cp -p ~/.config/konsolai/config.yaml ~/.config/konsolai/config.before.yaml
docker exec konsolai-db createdb -U postgres -T konsolai konsolai_before
```

Then download the new file as in the README, install it over the old one and start Konsolai. Your config, keys and sessions stay. `konsolai /config path` says where the config is when it is not there. Without a database, leave out the second line.

If you started the database with `docker compose` from the source folder, write `docker compose exec db` in place of `docker exec konsolai-db`. With a Postgres of your own, run `createdb -T <database> <copy>`.

To go back, stop every Konsolai, install the old version, put the config back and let the two databases change names:

```sh
cp -p ~/.config/konsolai/config.before.yaml ~/.config/konsolai/config.yaml
docker exec konsolai-db psql -U postgres -c 'ALTER DATABASE konsolai RENAME TO konsolai_after' \
  -c 'ALTER DATABASE konsolai_before RENAME TO konsolai'
```

Without a copy of the config, delete the line that the old version names as `unknown key`, and start again until it names none. What you did after the update is not in the copy; it stays in `konsolai_after`. The copy is in the same Postgres, so it does not help when that is lost. A dump with `pg_dump` has all sessions, but Postgres cannot restore the search index from it (`memory_chunks`): the text for the search has to be collected again.

What each release changes is in its notes, in [docs/releases](releases).

## When something is wrong

| What you see | What to do |
| --- | --- |
| `konsolai: command not found` | `export PATH="$HOME/.local/bin:$PATH"`, or open a new terminal. |
| The model server cannot be reached | The address must end in `/v1` and answer `/v1/models`. |
| `has no model id` | `konsolai /set model id <name> <model-id>`. |
| `no sandbox` | `konsolai /doctor` says why. In your home folder itself there is none: start Konsolai in a project folder. |
| Exit code 6 | A command or a file needed a yes that `--yes` never gives, see [commands.md](commands.md#one-shot). |
| Which config file is used? | `konsolai /config path`. |
| A turn failed and you want to know why | `konsolai web --trace` writes one line for each request, model call and tool, with secrets masked, and prints where. `--trace-full` also keeps every model call whole, see [safety.md](safety.md#the-full-trace). |
