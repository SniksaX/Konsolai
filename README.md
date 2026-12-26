<h1 align="center">
  <img src="docs/assets/konsolai-header.svg" alt="Konsolai" width="720">
</h1>

<p align="center">
  Local coding agent for your terminal.<br>
  Plan-first builds, explicit approvals, any OpenAI-compatible model server.
</p>

<p align="center">
  <a href="https://github.com/SniksaX/Konsolai/releases"><img alt="version" src="https://img.shields.io/github/v/release/SniksaX/Konsolai?label=version&color=blue"></a>
  <a href="https://github.com/SniksaX/Konsolai/actions/workflows/test.yml"><img alt="CI" src="https://github.com/SniksaX/Konsolai/actions/workflows/test.yml/badge.svg?branch=prod"></a>
  <a href="LICENSE"><img alt="license" src="https://img.shields.io/github/license/SniksaX/Konsolai?color=green"></a>
  <img alt="go" src="https://img.shields.io/github/go-mod/go-version/SniksaX/Konsolai?color=00ADD8">
  <img alt="models" src="https://img.shields.io/badge/models-OpenAI--compatible-orange">
</p>

**[Latest release and downloads](https://github.com/SniksaX/Konsolai/releases/latest)** · [Changelog](CHANGELOG.md)

## Quick start

### 1. Install

The release binary is the shortest path. Download it with the published SHA256SUMS, verify it, then install it on your PATH. On ARM Linux, use `konsolai-linux-arm64` in place of `konsolai-linux-amd64`.

```sh
curl -fsSLO https://github.com/SniksaX/Konsolai/releases/latest/download/konsolai-linux-amd64
curl -fsSLO https://github.com/SniksaX/Konsolai/releases/latest/download/SHA256SUMS
sha256sum -c SHA256SUMS --ignore-missing
install -m 0755 konsolai-linux-amd64 ~/.local/bin/konsolai
export PATH="$HOME/.local/bin:$PATH"
```

On macOS, use `konsolai-darwin-arm64` (Apple silicon) or `konsolai-darwin-amd64` (Intel):

```sh
curl -fsSLO https://github.com/SniksaX/Konsolai/releases/latest/download/konsolai-darwin-arm64
curl -fsSLO https://github.com/SniksaX/Konsolai/releases/latest/download/SHA256SUMS
grep konsolai-darwin-arm64 SHA256SUMS | shasum -a 256 -c
install -m 0755 konsolai-darwin-arm64 ~/.local/bin/konsolai
export PATH="$HOME/.local/bin:$PATH"
```

The macOS binary is unsigned. If macOS blocks it, run `xattr -d com.apple.quarantine ~/.local/bin/konsolai`. Windows is not supported yet; use WSL.

Other install paths:

| Path | Command | Notes |
| --- | --- | --- |
| Docker image | `docker run --rm -it --user "$(id -u):$(id -g)" -v "$PWD":/work -v "$PWD/config.yaml":/config/config.yaml ghcr.io/sniksax/konsolai:latest` | Mount a config file before the first run. Use `ghcr.io/sniksax/konsolai:latest-full` to add Chromium for PDF export. Shell commands run in the container without a second sandbox inside it. |
| Go install | `go install github.com/SniksaX/Konsolai/cmd/konsolai@latest` | Installs into `$(go env GOPATH)/bin`. |
| Source build | `git clone https://github.com/SniksaX/Konsolai.git && cd Konsolai && scripts/build.sh` | Needs the Go version in `go.mod`; writes `~/.local/bin/konsolai`. |

### 2. Point it at a model server

Konsolai talks to any OpenAI-compatible chat endpoint. Add the server you run, then make it the main role:

```sh
# vLLM, default port 8000
konsolai /set model add vllm http://localhost:8000/v1

# llama.cpp server, default port 8080
konsolai /set model add llamacpp http://localhost:8080/v1

# Ollama, default port 11434
konsolai /set model add ollama http://localhost:11434/v1

konsolai /set model main vllm
```

The optional third argument is the model id; leave it empty to use the first id returned by `<endpoint>/models`. `konsolai /set model discover` lists the ids each endpoint offers.

For an API-key provider, the preset fills the endpoint and request quirks, and the key is stored outside the repo:

```sh
konsolai /set model add gpt --provider openai   # or openrouter, groq, together, mistral, deepseek, gemini, anthropic
konsolai /set key gpt                            # hidden input, saved to ~/.config/konsolai/secrets (0600)
konsolai /set model main gpt
```

`api_key_env` names an environment variable read at call time; when it is unset the secrets file is used. A model whose host resolves to a public address is marked `remote`, and embeddings must stay loopback or private.

Provide a remote key with `konsolai /set key <model>` or by exporting the variable named in `api_key_env`; it is sent only over HTTPS, or over plain HTTP to a loopback or private host.

### 3. Run it

```sh
konsolai
```

With no request, and stdin and stdout on a TTY, it starts the REPL. One request runs one turn:

```sh
konsolai "add a health check handler"
```

## First run

With no config file, Konsolai starts on the built-in defaults: one model named `default` at `http://localhost:8000/v1`, memory off, and no embeddings. `/config init` writes that default file when you want to edit it as YAML.

If no model server is listening, the REPL still starts. The first request stops with one line:

```
konsolai: a model probe could not reach localhost:8000; this turn made no chat call. Run /doctor to check the endpoint.
```

`/doctor` checks the config file and its mode, the main and fast endpoints, the embedding and rerank endpoints, the database, Chromium, the clipboard backend, git, the terminal, and the shell sandbox. Every failed check prints its own fix.

```sh
konsolai /doctor
```

## Requirements

Konsolai requires one OpenAI-compatible chat endpoint. Everything else is optional.

| Component | Needed for | Notes |
| --- | --- | --- |
| OpenAI-compatible chat server | Every request | vLLM, llama.cpp, Ollama, or any server that serves `/v1/chat/completions` and `/v1/models`. |
| Go 1.27.1 | Build from source only | The version in `go.mod`. Release binaries and the Docker image already include the toolchain. |
| Postgres with pgvector | Memory, session history and RAG | Off when `database.url` is empty. `docker compose up -d` starts a local one. |
| Embedding and rerank servers | RAG recall | Both are optional. The client posts `/embed` and `/rerank`. |
| bubblewrap | Shell sandbox on Linux | Your distribution's `bubblewrap` package. Without it, or on macOS, Konsolai shows `no sandbox`. |
| Headless Chromium | PDF and Mermaid export | `/pdf`, `/pdf` from a plan, and `export_doc`. `KONSOLAI_CHROME` overrides the search. |
| Clipboard tool | `/copy` | `wl-copy`, `xclip`, `xsel`, or OSC 52 on the TTY. |

## Features

- A welcome screen with the current model, memory state, and recent sessions for the project.
- On Linux, work in a sandbox first: the model edits and tests in a sealed copy, and you decide once at the end with the diffs. With `/set flow plan_first`, or without a sandbox, a plan before every build turn, one approval, then visible steps.
- A short plan first when the work is new, big or has a real choice: build it, change something, or stop. `/set flow try_first` leaves it out.
- Pictures in a message, on the page or as `@shot.png`, for models that can read them.
- Start the app that was built: one question, then it runs on your machine until you stop it or Konsolai ends (`/apps`).
- On the page, see the running app beside the chat and click the element you mean: its file and line go with your message.
- Local models by default; cloud models with API keys behind one confirmation per host and process.
- An MCP client for stdio and HTTP servers, with trust levels and plans that name the tools they call.
- Separate confirmations for files that run code later and for running a file written earlier in the turn.
- Sub-agents (`/set agents auto|on|off`; `auto`, the default, uses them only in a big project): the main agent sends parallel child agents to search the project and gets their summaries back. Each has a readable name you can rename, an effort preset (`low`, `medium`, `max`) and a per-agent token budget. On the page the sub-agents of one call are one step; a click opens their own view with their tasks, steps and reports, and a finished one can be sent a follow-up.
- Web search with Exa (no key needed) or your own SearXNG server. Konsolai asks once before the words of a search leave the machine.
- Chats without a folder on the web page: they can search and read the web, but they have no files and no commands. When a job needs files, the model says that it needs a Code session. Chat and Code are a switch at the top of the sidebar.
- Folders you name in a request become writable roots, for file tools and shell commands alike.
- One command registry for the REPL and one-shot use, with `/` completion and an inline help screen.
- Six palettes and three welcome layouts, applied without restarting.

![Welcome screen with model, memory, and recent sessions](docs/assets/screens/welcome.png)

![A build turn: plan, approval, steps, recovery](docs/assets/screens/build.png)

![Slash command palette](docs/assets/screens/commands.png)

![Theme picker](docs/assets/screens/themes.png)

## Cloud models

Konsolai also talks to remote OpenAI-compatible providers. A model whose host resolves to a public address is `remote`; loopback and private addresses stay local. A remote model is marked `remote` in `/set model`, `/status`, and the welcome; the footer marks the model that served the last call when it is remote, and `/doctor` reports each one. The presets fill the endpoint and request quirks:

```sh
konsolai /set model add gpt --provider openai   # also openrouter, groq, together, mistral, deepseek, gemini, anthropic
konsolai /set key gpt                            # hidden input, saved to ~/.config/konsolai/secrets (0600)
konsolai /set model main gpt
```

The key never goes into `config.yaml`. `api_key_env` names an environment variable that is read at call time; when it is unset, the secrets file is used. Remote use is allowed by default and gated by `privacy.allow_remote` (`true`), `privacy.remote_roles` (`main`, `fast`), and `privacy.session_token_cap` (`0` = off). The first call to each remote host in a process asks once:

```
this sends your prompts and file contents to api.openai.com [y/N]:
```

In the REPL the question uses the normal editor, so Ctrl+C or Ctrl+D means no; a one-shot run reads the answer from stdin. Only y/yes agrees, and the answer covers that host for the rest of the process: a no refuses every model on it, and another host asks its own question. `--yes` never answers it; a non-interactive run refuses the remote model before sending anything unless it was started with `--allow-remote`. What leaves the machine is the prompts and attached file contents, not your config or the key; a key over plain HTTP to a non-local host is refused.

Set `price_in` or `price_out` (USD per million tokens) on a remote model to add the turn cost (for example `$0.015`) to the end-of-turn stats line and the `--trace` stats line; a local or unpriced model shows none. `price_cached` is the optional price of cached input tokens; while it is not set, they cost `price_in`. The `anthropic` preset is experimental: its OpenAI-compatible auth header has not been verified.

Full details: [docs/configuration.md](docs/configuration.md#cloud-models).

## MCP servers

Konsolai is a Model Context Protocol client. A server is a local stdio command or a streamable HTTP endpoint, and its tools join `lookup`, `act`, and `build` turns (never `answer`):

```sh
konsolai /set mcp add stdio files npx -y @modelcontextprotocol/server-filesystem /data/projects
konsolai /set mcp trust files read_only
konsolai /mcp
konsolai /mcp tools files
konsolai /mcp test files
```

Servers can be scoped by trust (`ask`, `read_only`, `auto`), tool globs and a per-server timeout; env and header values take `${ENV_VAR}` references instead of literals, and `/set mcp` refuses a value that looks like a stored secret. `/mcp tools <name>` shows each tool with its read-only or mutating classification and why a tool is hidden, and `/mcp test <name>` connects once and reports the latency and tool count. In a planned turn the plan lists the MCP tools it will call; anything else is outside the plan. Above `mcp.max_inline_tools` the model searches with `mcp_find_tool` and can call a tool it found in the same turn. `private` servers stay away from a remote main model unless you confirm them; `--yes` does not answer that question. The welcome shows `mcp N configured` until a server connects and then `U/T up` over the configured servers, `/status` and `/doctor` add per-server rows, and `--trace` counts MCP calls on the stats line.

Only you add or trust a server: the model has no tool that changes the MCP configuration. Setup, trust levels, filesystem and database examples, and the threat model are in [docs/mcp.md](docs/mcp.md).

## Configuration

Configuration lives in `config.yaml`: `/config init` writes it, `/set` changes it, and `/config path` prints the file in use. Profiles, the environment variables for containers and CI, the full friendly-name table, and the model roles are in [docs/configuration.md](docs/configuration.md).

A new setting is one entry in `internal/config/keys.go`. Secrets are refused: a database password belongs in `~/.pgpass` or `KONSOLAI_DATABASE_URL`.

## Commands

The REPL and one-shot forms share one registry. Requests fall into four intents (`answer`, `lookup`, `act`, `build`), and every command appears in the slash table. The full slash table, REPL details, one-shot stdin rules, exit codes (including the refused code 6), memory commands, and export are in [docs/commands.md](docs/commands.md).

## Web UI

`konsolai web [--port N] [--no-open]` serves a local web UI over the same core. It binds only to 127.0.0.1 (a free port unless `--port` is given), prints a link that works once, tries to open it in the browser, and serves the build embedded in the binary, so no Node is needed to run it. The page keeps a key and sends it with each request; it uses no cookie. The page has a sidebar with the sessions of each project, a Chat view with the steps of a turn, plan and question cards for the same approvals as the terminal, the Changes and Trajectory tabs, a message box with menus for the folder, the flow and the model, and a Consumption page with tokens and cost. The terminal and the web UI run the same Go core and security rules; see [docs/web.md](docs/web.md) for the UI and its security model and [docs/web-api.md](docs/web-api.md) for the API contract.

Agents (v0.9.0): sub-agents get readable names you can rename, and an effort preset. On the page a call of sub-agents is one step, "2 sub-agents read the code"; a click opens their view, where you stop, rename or open one. The Trajectory shows one Spawn row per agent. A finished or reloaded agent can be sent a follow-up from that page; it resumes on its stored transcript with the same model, effort, read-only tools and budget, and the lead conversation is untouched. `agents.mode` is `auto` by default: only a big project gets them; effort presets are set with `/set effort`, `/effort`, or the web composer's Effort select.

Readable answers (v0.7.1): a finished turn collapses its tool work into one Work card and ends with the model's summary as a Markdown report (Changes, Verification, Notes), with code blocks that wrap and copy, and with file names in the answer opening a read-only file preview panel next to the chat (line numbers, highlighted line range, rendered Markdown, image preview, and a Changes shortcut for files edited in the session). Failed turns show their persisted reason and exit code above the answer. Live turns and reloaded stored turns render the same way.

Troubleshooting with `--trace`: start the page with `konsolai web --trace` (or set `KONSOLAI_TRACE=1`) to write one redacted line per HTTP request, SSE frame, turn, provider call, tool and store migration/write to stderr and to a log under the state directory; the path is printed once at start. Use it to see why a turn failed, then remove it for normal use.

## Evaluation

Konsolai measures the retrieval quality of its RAG path on a pinned public Go corpus (`eval/corpus.lock`) with 50 labelled queries and a frozen 80/20 train/test split. The queries were drafted by an LLM from the pinned source and reviewed by the maintainer; labels were assigned by reading the source, never by running the retriever.

- `make eval` runs the available modes.
- `go run ./cmd/eval --mode lexical` runs the eval-only lexical baseline. It needs no database.
- `go run ./cmd/eval --mode ci` runs the real product pipeline with a deterministic hash embedder for CI.
- `go run ./cmd/eval --mode default` uses the configured embedding and reranking services.
- `go run ./cmd/eval -check eval/baseline.json` is the quality gate, `-compare a.json b.json` reports paired deltas, and `-render results.json` prints Markdown tables.

The CI eval job runs a reproducible mode with `-check`: it fails when the overall MRR@10, hit@5 or recall@5 drops by more than 0.02 absolute versus `eval/baseline.json`, or when the corpus SHA or the queries file hash changes. Latency is measured but never gated. The test split is for the final reported number only, never for tuning. See [eval/README.md](eval/README.md) for modes, baseline updates and the dataset freeze.

## Safety

By default, nothing changes your files until you answer y. With a sandbox, the model works in a sealed copy and you are asked once at the end. Without one, or with `agent.flow: plan_first`, build and high-effort turns need plan approval. --yes, approve: all_safe and answering all remove the question. After plan approval, writes and shell commands are checked against the plan; anything outside it is confirmed again. A write that can run code later, and a command that runs a file written earlier in the same turn, always asks separately (approve-all does not cover them; `--yes` refuses them), and a refused turn exits 6. The agent never writes inside `.git`, to the active config file or its backups, or to the secrets file; the configuration changes only through `/set`. Sensitive paths, dangerous commands, and stored secrets are filtered. Sub-agents only read inside the project and never ask a question; each has a name you can rename, an effort preset and a token budget. The full model, with the denylists and the redaction rules, is in [docs/safety.md](docs/safety.md).

## Troubleshooting

| Symptom | What to do |
| --- | --- |
| `konsolai: command not found` | The install directory is not on `PATH`. Add it (`export PATH="$HOME/.local/bin:$PATH"`) and check with `konsolai --version`. |
| Cannot reach the model server | Run `konsolai /doctor`. Check that the endpoint answers `<endpoint>/models`, that it ends in `/v1`, and that the model id exists. In a container, the host is `host.docker.internal`, not `localhost`. |
| Memory offline | Memory is off when `database.url` is empty, or it disables itself after the first store error and prints one line. Start the local database with `docker compose up -d`, then check `konsolai /doctor`. |
| Where is the config file? | `konsolai /config path` prints the active path and the resolved path. Order: `--config`, then `KONSOLAI_CONFIG`, then `$XDG_CONFIG_HOME/konsolai/config.yaml` or `~/.config/konsolai/config.yaml`. |
| Exit code 6 | A write that runs code later, or a run of a file written earlier in the turn, was refused: by `--yes`, by a non-interactive run, or by answering no. The same code means that `--yes` refused a shell command because it needs the network, or because there is no sandbox here (`/doctor` says why). Approve it in the REPL, write the file yourself, install `bubblewrap`, or set `safety.sandbox: off`. |
| `the configuration is changed only through /set` | The agent cannot edit the config file. Use `/set` or `/config`. |
| Something else is wrong | Run `konsolai /doctor` first. Each `✗` line carries the fix it expects. |

## Development

Leaves do not import `konsolai/internal`. The TTY side is `ui`, `banner`, `repl`, `shellmode`, `commands`, and `cmd/konsolai`; a turn is `intent`, `turn`, `agent`, and `tools`; persistence is `store`, `memory`, `rag`, and `welcome`. Tests that need Postgres read `KONSOLAI_TEST_DATABASE_URL`; `scripts/test-db.sh up` starts a throwaway database.

The core packages import no terminal code; they emit typed events and ask questions through one interaction port, and the terminal renders both. [docs/architecture.md](docs/architecture.md) lists the ports and the rules.

A fine-tuned version of the Konsolai intent router, measured against keyword rules and the base model before shipping, is documented in [docs/router-eval.md](docs/router-eval.md).

The contributor workflow is: branch from `dev`; make one commit per file with a `[TYPE|SIZE] Title` line, where TYPE is one of ADD, UPDATE, FIX, REMOVE, DELETE, MOVE, REFACTOR or DOC and SIZE is MINOR, MEDIUM or MAJOR; then open a pull request into `dev`. The required checks are `go`, `web`, `hygiene`, `eval` and `docker`; the `race` check is informational. Validate before pushing with `scripts/check-commit-msg.sh --range dev..HEAD` and `scripts/check-v051-freeze.py`. Release by pull request from `dev` to `prod`, then a `v*` tag. Dependabot is enabled for Go modules, the web npm package and GitHub Actions.

## License

MIT. See [LICENSE](LICENSE).
