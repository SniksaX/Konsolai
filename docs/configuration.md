# Configuration

Konsolai reads one YAML file. `/config init` writes it, `/set` changes it, and [config.example.yaml](../config.example.yaml) is the generated reference. Factory values come from the binary.

## Config file

The active file is `--config`, then `KONSOLAI_CONFIG`, then `$XDG_CONFIG_HOME/konsolai/config.yaml` or `~/.config/konsolai/config.yaml`. A checkout may point that path at `config.yaml` in the repo (mode `0600`, gitignored). `/config path` prints the configured path and the path after symlinks are resolved. Writes go to the real file.

`/config init` writes the defaults, mode `0600`, and refuses to replace an existing file without `--force`. `/config init --from-current` writes the effective config. `/config diff` lists keys that differ from the defaults. `/config show` masks a password in `database.url`. `/config validate` checks the file.

`--profile NAME` selects the profile. If that flag is empty, `KONSOLAI_PROFILE` is used, then `default_profile`, then the built-in name `default`.

Every change goes through `/set`. A new setting is one entry in `internal/config/keys.go`. The agent's file tools and shell guard refuse to write the active file, its `config.yaml.bak-*` backups, the secrets file and `remote-hosts` beside it: `write_file`, `edit_file` and `export_doc` refuse a protected path with the `/set` pointer, `run_shell` refuses a command that mentions them, and `read_file` returns a masked view (MCP `command`/`args`/`env`/`headers` hidden, MCP and database hosts masked; a read of the last two is refused). `/config show` prints the configuration for the user at the terminal; a database password and literal MCP env/header values stay masked.

```sh
konsolai /set
konsolai /set theme glacier
konsolai /set steps 20
konsolai /set steps default
```

`/set` with no arguments lists every setting, grouped by section. On a TTY inside the REPL it is a menu (↑/↓, Enter, Esc, `?`). `/set <name>` shows the value, its source, the default, the allowed values, and the doc. `/set <name> <value>` checks the value, writes the active config with comments and order kept, and prints `applied now`, `from the next turn`, or `after restart`. `/set <name> default` and `/set default <name>` remove that key. `/set default all` asks first, with a single key: y writes the factory document and n leaves the file. The prompt says how many keys differ from the factory values and that models, roles, and endpoints will be reset. `--yes` skips the prompt. Before the rewrite, the real file (symlinks resolved) is copied to `config.yaml.bak-<YYYYmmdd-HHMMSS>` beside it, mode `0600`, and only the last five of those backups are kept. `--session` keeps the change in this REPL and does not write the file. A full key path works (`/set agent.max_steps.act 20`). A unique suffix works. An ambiguous name lists the candidates. Tab completes names, then arguments, then allowed values.

Secrets are refused. A database password belongs in `~/.pgpass` or `KONSOLAI_DATABASE_URL`, not in the file. If the shell already sets the key's environment variable, the file is still written and `/set` warns that the variable overrides it.

## Environment overrides

Prefer `config.yaml`. Environment variables are for containers and CI.

| Variable | Sets |
| --- | --- |
| `KONSOLAI_DATABASE_URL` | `database.url` |
| `KONSOLAI_BUILD_THINKING` | `agent.build_thinking` |
| `KONSOLAI_ENDPOINT` | main model endpoint |
| `KONSOLAI_MODEL` | main model id |
| `KONSOLAI_FAST_ENDPOINT` | fast model endpoint |
| `KONSOLAI_FAST_MODEL` | fast model id |
| `KONSOLAI_EMBED_ENDPOINT` | `roles.embed` |
| `KONSOLAI_RERANK_ENDPOINT` | `roles.rerank` |
| `KONSOLAI_PROFILE` | profile name, when `--profile` is empty |
| `KONSOLAI_CONFIG` | config file, when `--config` is empty |

Compose-only variables are not config keys. `/set` does not write them.

| Variable | Default | Use |
| --- | --- | --- |
| `KONSOLAI_UID` | `1000` | container user id; `scripts/docker.sh` sets `id -u` |
| `KONSOLAI_GID` | `1000` | container group id; `scripts/docker.sh` sets `id -g` |
| `KONSOLAI_DB_PASSWORD` | `konsolai` | local Compose database password |
| `KONSOLAI_DB_PORT` | `55434` | published port on `127.0.0.1` |
| `KONSOLAI_TARGET` | `base` | image stage, `base` or `full` |
| `KONSOLAI_WORKDIR` | `.` | host directory mounted at `/work` |
| `KONSOLAI_CONFIG_FILE` | `./config.yaml` | config file mounted at `/config/config.yaml` |
| `KONSOLAI_EMBED_MODEL` | `BAAI/bge-m3` | embedding service model id |
| `KONSOLAI_EMBED_PORT` | `8080` | published embedding port on `127.0.0.1` |
| `KONSOLAI_IMAGE` | `konsolai:dev` | image tag `scripts/docker.sh run` uses |
| `KONSOLAI_VERSION` | `docker` | version stamped into the image |
| `KONSOLAI_DB_VOLUME` | `konsolai-compose-db` | Compose database volume |
| `KONSOLAI_EMBED_VOLUME` | `konsolai-compose-embed` | Compose embedding volume |

## Friendly names

The `name` column is accepted by `/set` in place of a full key path. The `values` column summarises the accepted forms, and the `keys` column lists what the name writes.

| name | values | keys |
| --- | --- | --- |
| model | main \<name\> \| fast \<name\>\|off \| add \<name\> \<endpoint\> [id] \| remove \<name\> \| discover | models, roles.main, roles.fast |
| embed | \<url\>\|off | roles.embed |
| rerank | \<url\>\|off | roles.rerank |
| database | \<url\>\|off | database.url |
| theme | amber \| glacier \| nebula \| jade \| rose \| mono | ui.theme |
| appearance | auto \| dark \| light | ui.appearance |
| welcome | split \| frame \| minimal | ui.welcome |
| banner | on \| off | ui.banner |
| clear | full \| compact \| none | ui.clear_header |
| pinned_header | on \| off | ui.pinned_header |
| emoji | on \| off | ui.strip_emoji |
| highlight | on \| off | ui.code_highlight |
| cursor | on \| off | ui.cursor_color |
| steps | \<n\> \| lookup\|act\|build \<n\> | agent.max_steps.lookup, agent.max_steps.act, agent.max_steps.build |
| budget | \<intent\> \<n\> | agent.explore_budget.* |
| think | on\|off\|auto \| \<intent\> on\|off\|plan_step\|until_plan \| plan_think always\|on_reject | agent.think_mode, agent.think_answer, agent.think_lookup, agent.think_act, agent.build_thinking, agent.plan_think |
| temperature | \<x\> [intent] | llm.temperature.answer, llm.temperature.lookup, llm.temperature.act, llm.temperature.build |
| top_p | \<x\> | llm.top_p |
| tool_choice | named \| required \| auto | llm.tool_choice_mode |
| reasoning | default \| none \| minimal \| low \| medium \| high | llm.reasoning_effort |
| sticky_slots | auto \| on \| off | llm.sticky_slots |
| sandbox | auto \| off | safety.sandbox |
| memory_limit | \<size\> \| auto | safety.memory_limit |
| approve | ask \| in_plan \| all_safe | agent.approve |
| flow | auto \| try_first \| plan_first | agent.flow |
| look | auto \| off | agent.look |
| team | on \| off | agent.team |
| team_runs | \<n\> | agent.team_runs |
| plan | act_low\|act_high\|build on\|off | agent.plan.act_low, agent.plan.act_high, agent.plan.build |
| trace | on \| off | ui.trace |
| stats | on \| off | ui.stats |
| badge | on \| off | ui.badge |
| language | auto \| en \| fr; auto keeps the first language you write in, until you ask for another one in the chat | language.mode |
| languages | \<list\> | language.languages |
| web | on\|off \| results \<n\> \| search exa\|searxng\|off \| searxng_url \<url\>\|off \| key | tools.web.enabled, tools.web.results, tools.web.search, tools.web.searxng_url |
| memory | on \| off | memory.enabled |
| rag | on \| off | rag.enabled |
| idle | \<minutes\> | memory.session_idle_minutes |
| retention | \<days\> | memory.retention_days |
| elide | \<trigger\> \<target\> | context.elide_trigger, context.elide_target |
| ctx | warn\|hot \<pct\> | ui.ctx_warn_pct, ui.ctx_hot_pct |
| timeout | shell \<sec\> \| model \<sec\> | tools.shell.default_timeout_sec, llm.idle_timeout_seconds |
| mcp | add stdio \<name\> \<command\> [args...] \| add http \<name\> \<url\> \| remove \| enable \| disable \| trust \<name\> ask\|read_only\|auto \| strangers \<name\> yes\|no \| allow \| deny \<name\> \<glob\> \| header \| env \<name\> \<KEY\> \<value\> | mcp.servers.*, mcp.max_inline_tools |
| agents | auto \| on \| off \| max_per_turn \<n\> \| token_budget \<n\> \| model \<name\> \| depth \<n\> | agents.mode, agents.max_per_turn, agents.token_budget, agents.model, agents.depth |

## Models

Named models live under `models`. `roles.main` selects the chat model. `roles.fast` is a name or empty. An empty fast role uses the main model and says nothing. `roles.embed` and `roles.rerank` are URLs or empty. `chat_template_kwargs.enable_thinking` is sent only when that model's `thinking_kwargs` is true. A role change applies on the next turn.

The built-in model is `default` at `http://localhost:8000/v1`, with an empty id and thinking off. Leave the id empty only when the endpoint serves exactly one model; otherwise set the id, or Konsolai stops with the served list. When the fast role is set and reachable, the router uses it. A greeting, or an answer at effort `none` whose full prompt is under `router.answer_main_above_tokens` (default `200`), streams on fast unless the prompt is past `fast.context_guard_ratio` of that model's window. Every other answer streams on main, and if the fast stream fails the turn retries on main.

```sh
konsolai /set model
konsolai /set model main default
konsolai /set model fast off
konsolai /set model add local http://localhost:8000/v1
konsolai /set model id local deepseek-flash
konsolai /set model discover
konsolai /set embed off
konsolai /set rerank off
```

`vision: true` or `false` says whether a model can read pictures. While it is not set, only `deepseek-flash` can. `/set model vision <name> on|off|default` changes it. A message with pictures to a model that cannot read them is refused before anything is sent. Configured models that read pictures are also in the model menu of the page, without a role.

`/set model id <name> <id>` changes one model's server id; like the endpoint command it writes through the YAML node writer, so comments survive. `/set model` prints name, roles, host, id, context, and status. The current main and fast rows are marked. `/set model discover` lists ids on each endpoint that are not configured yet, each with the `/set model add` line. Embed and rerank URLs are optional. The client appends `/embed` and `/rerank`. With `rag.enabled` false there is no ingestion, no recall tool, and no warning. `/status` prints `not configured` for a role that is off.

## When the connection drops

A model call that fails on its way is made again: up to `llm.retries` times (default `3`), with waits that grow from `llm.retry_wait_ms` (default `2000`), so about 2, 5 and 15 seconds. This counts for a connection that drops before or in the middle of an answer, and for a server that answers 500, 502, 503, 504 or 529. Only the fast model gets no extra try after 500 or 529: the main model takes over at once. Half an answer is thrown away, and half a tool call never runs. Text that a pipe or a plain terminal already printed cannot be taken back; a line on stderr says that it does not count. A server that stays silent for `llm.idle_timeout_seconds` gets one extra try, and one that refuses the connection gets one at once. `0` means no extra try.

When there is no connection at all, a call to a server that answered before waits for up to a minute and looks every two seconds. It goes on by itself when the connection is back. A connection that is silent for 30 seconds is checked, so a change of the network is noticed after about 40 seconds.

When all tries fail, the work so far stays. In an act or build turn with changes, the last question says in one sentence what happened (the connection dropped, or the model server is not available right now) and offers to go on. Otherwise the message says it, and "Go on" on the page or `continue` in the terminal goes on from there.

## Cloud models

A model is remote when its endpoint host resolves outside loopback and the private address ranges. Remote models are supported: `/set model` and `/status` mark a remote endpoint, the welcome models box marks a remote row, and the footer marks the model that served the last call when that model is remote. `/doctor` prints one line per remote model with its host, whether a key is present (never the value), and a warning for plain HTTP. The privacy keys below gate all of it.

The presets `openai`, `openrouter`, `groq`, `together`, `mistral`, `deepseek`, `gemini`, and `anthropic` fill the endpoint, context and request quirks for an API-key provider. The DeepSeek and OpenAI presets were exercised against live accounts; the others come from each provider's OpenAI-compatible documentation and were not exercised here. The `anthropic` preset is experimental: its OpenAI-compatible endpoint accepts an auth header that has not been verified.

### Probes

Every model endpoint check sends the key the turn would send: the welcome, `/status`, `/doctor`, `/set model` and `/set model discover` all resolve `api_key_env` or the secrets file for their model, and a local model with no key sends no `Authorization` header. A probe reports only what the endpoint answered:

| probe result | shown as |
| --- | --- |
| 2xx | `ok` with the latency; the welcome and `/set model` show `slow` past `ui.model_slow_ms` |
| 401 or 403, or a key that could not be loaded | `auth failed` |
| the probe deadline | `slow` |
| any other non-2xx | `http N` |
| a dial, DNS or refused connection | `unreachable` (`down` in `/set model`; the welcome shows the port as unreachable) |

A failed probe never means the host is down: only a failed chat call can say the server cannot be reached, and a probe failure says the turn made no chat call. `llm.remote_probe_timeout_ms` (default `3000`) is the budget for one remote probe in `/status`, `/doctor`, the startup probe, the welcome and the turn clients; local endpoints keep their short built-in budgets. The welcome waits only its gather budget (`ui.probe_deadline_ms`) for the first paint: an unfinished row reads `checking` and the late result repaints it through `OnUpdate`, so a slow probe never blocks the prompt.

### Privacy

Remote use is allowed by default and gated by three keys:

| key | default | meaning |
| --- | --- | --- |
| `privacy.allow_remote` | `true` | allow prompts to be sent to a remote model |
| `privacy.remote_roles` | `main`, `fast` | roles that may point at a remote model; empty means no restriction |
| `privacy.session_token_cap` | `0` | stop remote calls after this many tokens; `0` = off |

Konsolai asks before the first call to a remote host: the web page once in each chat, the terminal once after each start. In the terminal:

```
this sends your prompts and file contents to api.openai.com [y/N]:
```

In the REPL the question opens in the normal editor, so history, arrows and paste work; Ctrl+C and Ctrl+D count as no. In a one-shot run the answer is read from stdin, so the question is only asked when stdin is actually a terminal (a terminal on stdout or stderr is not enough: the answer could never be read there). The remote-model confirmation is never skipped by `--yes` or `/yes`: when the run cannot read an answer it refuses the remote model before sending anything and before printing a question (the configured privacy setting and the explicit `--allow-remote` entry flag are the only non-interactive exemptions), and when stdin is a terminal it asks the explicit y/N question. Only `y` or `yes` agrees, and the answer is remembered for that host for the rest of the process: an agreed host is not asked again, a decline refuses every model on that host until the process exits, and another host asks its own question. On the web page, where chats run side by side, the question stands in the chat that needs it, and a yes or a no counts for that chat and that host only. Esc or Stop there ends the turn, sends nothing and is no answer: the next message asks again. The third answer there, **Always for this host**, counts for every chat of the page until you take it back under Settings, Models and keys. It is stored in `~/.config/konsolai/remote-hosts`, for each profile, and is no key of this file. The cap adds the token usage each remote call reports; once the total passes it, the next remote call stops with a `privacy.session_token_cap` error.

A non-interactive run (cron, CI, a script) cannot answer that question, so it refuses the remote model before sending anything. To opt in explicitly for that process, pass the root flag `--allow-remote`; it is a command-line flag, not a config key:

```sh
konsolai --allow-remote "review this diff"
```

A session that ran on a model on this machine has a question of its own before something of it goes to a remote model, also when the host was agreed to for another session. The same holds for a remote `roles.fast` and a remote `agents.model` while the main model runs on this machine. It is asked once for a session and host. With a no to the fast model the main one does its work, and with a no to the sub-agents the session works without them. A run that cannot ask keeps the rules above.

The flag is the user's explicit consent for that process only, remembered like a yes. It answers no other question (plans and the never-auto write questions keep their own rules), a run that can read an answer (a terminal on stdin) still asks the explicit question even with the flag, `privacy.allow_remote: false` still refuses before anything is sent, and an explicit decline already given in the same process is not overridden. `konsolai web` always asks in the page, so the flag is not needed there.

A refused remote model stops the run before any provider request with the documented refusal exit code **6** (the same code a refused code-running write uses). In a pipeline the shell reports the exit code of the last command; ask for Konsolai's own code with `${PIPESTATUS[0]}` in bash:

```sh
konsolai "review this diff" </dev/null | cat
echo "${PIPESTATUS[0]}"   # 6 when the remote consent refused the run
konsolai --allow-remote "review this diff" </dev/null | cat
```


What leaves the machine is the prompts and the file contents a turn attaches, plus the model's replies. `config.yaml` stays local, and the key goes only into the `Authorization` header for that host. A key over plain HTTP to a non-local host is refused; use HTTPS.

### Keys and request quirks

A model entry can name the environment variable that holds its bearer key: `api_key_env`. The key is read at call time; when the variable is unset the client falls back to `~/.config/konsolai/secrets` (mode `0600`, directory `0700`, never in the repository or in `config.yaml`). `/set key <model>` reads a key with hidden input and writes that file. `/set` refuses keys as plain arguments.

A stored key stays when its model goes, unless you say so: `/set model remove <name>` asks "Delete its key too?" when a key is stored. No is the default, `--yes` never answers it, and nobody is asked when a profile has its own model of the same name, because all profiles share the keys. `/set key` without a name lists the stored keys that no model of any profile has, by name only, and `/set key remove <name>` deletes one of them. A key in an environment variable is never touched.

A model that you add without a price gets the one that Konsolai knows of its provider: today that is only `deepseek-flash`, with its price at the busiest hours. `/set model price_in` and the page change it. A model also accepts `max_tokens_field` (`max_tokens` or `max_completion_tokens`), `send_temperature` (default true; some providers reject the field), `context` (the size of the context window in tokens, at least 4096; see below), and optional `price_in` / `price_out` in USD per million tokens.

`context` is how much text a model can work with. While it is not set, or `0`, Konsolai takes the number that the server reports, then the one of the provider's preset, found by the address of the endpoint. If nobody says it, Konsolai works with 32,768 tokens and says so once in the session, in `/doctor` and in the model settings, because long work can stop there. `/set model context <name> <tokens>` stores the number, and `default` in place of it unsets it. `/set model` shows the number and where it comes from. The preset of DeepSeek says 400,000. Its models take more, but each step sends everything again, so a very full window costs more.

When a long turn fills the window, Konsolai makes room, and the turn goes on:

- Above `context.elide_trigger` (0.6 of the window) the long texts of the older steps get shorter, the oldest first, down to `context.elide_target` (0.4): what tools gave back, and what the model sent, which is the content of `write_file`, the two texts of `edit_file`, and a long command. The call keeps the name of its file and says how much was left out. The files in your project do not change.
- When that is not enough, the older steps go and a summary takes their place: the goal, what is done, what was tried with its result, and what is open. Konsolai writes it from what really ran. No model is asked for it, so it costs nothing.

`price_cached` is the price of the input tokens that the provider served from its cache, also in USD per million. While it is not set (absent or `null`), these tokens cost `price_in`; `0` means they are free. `/set model price_in|price_out|price_cached <name> <usd>` stores a price, and `/set model price_cached <name> off` unsets it.

`day_limit` is the most USD that a remote model may cost in a day, from midnight in the time zone of this machine. `/set model day_limit <name> <usd>` stores it, and `off` or `0` takes it away; the model settings of the page have the same field. It needs `price_in` or `price_out`. Before each call Konsolai adds up what is stored for Consumption today, the calls that are running, and the most that this call can cost: the whole prompt at `price_in` and the whole output cap at `price_out`. If that is over the limit, the call is not sent, the turn stops, the work stays and the reason is shown. So a turn can stop a little under the limit, but one call does not pass it. What it does not know:

- The stored calls have the model id and the address, not the name of the entry. Two entries with the same id at the same address, such as two keys of one provider, count together.
- Consumption has the calls whose reply was kept. Reading the request, compacting a conversation, and tries that were cut off are not in it, so the provider can count a little more.
- When the history cannot be read, a model with a limit is not called. Without a database only the calls of the running process count.

An empty model id resolves only when the endpoint advertises exactly one model. A configured id must appear in the served list. Otherwise Konsolai stops before the chat call with an error that lists the served ids, and `/status` shows `(server serves: ...)` or `(not served; server serves: ...)` instead of making up an id. When the server offers exactly one model, the error names the command that saves its full id, `/set model id <name> <id>`, and the web page has the button "Use this model".

The `deepseek` preset sends no temperature (`send_temperature` false) because the reasoner may reject it, and prints that note. DeepSeek's `reasoning_content` (or `reasoning`) is trace-only: it never enters the answer, and its length counts in the `think` tokens of the trace and stats lines when the server does not report `reasoning_tokens`.

### Thinking

Many remote models think before they answer, and that text counts as output. DeepSeek thinks unless a request says not to. Where thinking is not wanted, Konsolai says so for that request only: reading a request, compacting, a plain answer without high effort, sub-agents, and every step at low effort. The steps of other work leave it to the model.

| Provider | The word not to think |
| --- | --- |
| DeepSeek | `thinking: {"type": "disabled"}` |
| OpenRouter, Together | `reasoning: {"enabled": false}` |
| OpenAI, Groq, Mistral, Gemini | `reasoning_effort: "none"` |
| Anthropic | none documented |

It is sent only to a model that is known to think: at DeepSeek always, otherwise when `reasoning_effort` is set or after the first reply with reasoning. An unknown server gets the DeepSeek field when `thinking_mode` is set. A model that refuses the word, or thinks all the same, is remembered until Konsolai ends and is not told again.

A model that thinks gets `llm.thinking_max_tokens` (4096) of room on top of its answer. When the reasoning still leaves no room, Konsolai tries once with much more (at least 32,768 tokens, inside the context window), then once without thinking. A worker of a team gets no more room, but the word to take one small step: with more room it would plan all its work again. A model that cannot be told not to think is asked to answer now. The next call thinks again: when a provider asks for the reasoning of every earlier answer, as DeepSeek does, an answer without reasoning goes back with an empty `reasoning_content`. Each try is shown, and what the cut reply had written does not count. If all of it fails the turn says so, the work stays, and `continue` goes on.

```sh
konsolai /set model add gpt --provider openai
konsolai /set key gpt
konsolai /set model main gpt
```

With `price_in` or `price_out` set on a remote model, the end-of-turn stats line (`ui.stats`, on by default) ends with the turn cost, such as `$0.015`, and the `--trace` stats line adds the model tag and `cost=$0.015 in=2.0k out=1.0k`. A local model, or a remote model without a price above `0`, shows no cost.

One formula gives the cost everywhere, in the terminal, in `/stats` and on the Consumption page: (input - cached) × `price_in` + cached × `price_cached` + output × `price_out`. A call whose provider does not report its cached tokens counts as not cached.

### Facts, identity and attribution

Every system context carries the model facts: the configured main and fast model names, their ids, endpoint hosts, local or remote, and the role answering the call. A question that asks which model answers (`what model are you`, `which model is this`, `quel modèle es-tu`, `who are you`) is answered by Konsolai itself from those facts, without a model call, a probe or a remote confirmation; `--trace` prints `identity: answered from the configured model facts (no model call)`. Every other identity or setup question goes to the model, which is told to answer from the facts and to say "I don't know" when a fact is missing.

The trace line, the end-of-turn stats line (`ui.stats`) and the footer name the model that served the call: the id the endpoint reports (or the configured name), the role `main` or `fast`, and `remote` for a remote endpoint, for example `model main-model (main) remote`. The footer shows that id on the left and the serving role on the right; after an answer built from the facts it says `facts` and `local`.

### Fast answers

The fast role answers only short greetings (such as `hi`, `hello`, `bonjour`, `merci`) and answer turns at effort `none` whose estimated full answer prompt is under `router.answer_main_above_tokens` (default `200`; `0` disables the token gate). The estimate counts the system context, the history and the question, not only the question, so a long history sends even a short question to main. Every other answer streams on main. The fast client is still the first router when it is reachable, and `fast.context_guard_ratio` still skips it when the answer prompt fills its window. On the web page every answer comes from the model in the message box, also a short greeting; the fast role only helps to read the request.

Embedding endpoints must be loopback or private; a remote embed service is rejected, so RAG stays local.

## Shell sandbox

`safety.sandbox` decides where the model's shell commands run. `/set sandbox off` is the short form.

| Value | Meaning |
|---|---|
| `auto` (default) | Run them in a bubblewrap sandbox on Linux. When none can start, Konsolai says why and shows `no sandbox`. |
| `off` | Run them on the machine, as before the sandbox existed. `no sandbox` stays visible. |

A value other than these two is refused, also in the file, so a typo cannot change the protection. The key applies from the next turn. `--session` does not reach the turn for this key: write it to the file. Commands you type yourself (`!cmd`, `/cmd`) never run in the sandbox.

`/doctor` and `/status` show the state, and `/doctor` prints the fix. A project folder that is, or contains, your home folder cannot be sandboxed: start Konsolai in a folder of its own. While there is no sandbox, the welcome, the footer and a line on stderr before a one-shot run say so. In a container the text is `container, no inner sandbox`: the container is then the only wall. What the sandbox does and does not protect is in [safety.md](safety.md).

`safety.memory_limit` is the most memory that all commands of the model and the started apps may use together, such as `4GB` or `1500MB`, at least `512MB`. Empty or `auto`, the default, is half of the RAM. In both cases 2 GB of what is free when a command starts stay for your other programs, so the limit can be lower at that moment. When the PC is low on memory, commands run one at a time with 256 MB each, and no app starts. It cannot be turned off. `/set memory_limit 4GB` is the short form, and it applies from the next turn. `/doctor` and `/status` show the limit and how it is kept, see [safety.md](safety.md#memory-limit).

## Work first or plan first

`agent.flow` decides when you are asked. The default is `auto`; `/set flow try_first` never stops for a plan, and `/set flow plan_first` goes back to a plan before every change.

| Value | Meaning |
|---|---|
| `try_first` | The model works in the sandbox at once and you decide at the end, with the diffs and a fresh run of its check. |
| `auto` (default) | Like `try_first`, but for a new project, bigger work or a real choice the model first shows a short plan: build it, change something, or stop. |
| `plan_first` | The model proposes a plan where one is required, and you approve it before anything changes. |

`try_first` needs the shell sandbox and somebody to answer. With `--yes`, for documents, with `approve: in_plan` or without a sandbox the turn plans first. One line says why; with the default flow it is left out without a sandbox, with `--yes` and when nobody can answer. In an act turn the step limit is doubled, because trying, reading the error and trying again takes more steps. The key applies from the next turn. What each answer does is in [safety.md](safety.md#work-first-ask-at-the-end).

The plan of `auto` is about the direction only. A yes allows no file, no command and no network. There are at most 3 plans in a turn, and none after the first change. In a folder without source files an act or build turn starts with a plan. After Stop nothing has changed, and `continue` shows the same plan again; a terminal without a database forgets that plan when it is closed. `auto` needs the same things as `try_first`; without them the turn plans first.

Your message counts more than the flow. When it says to wait for your yes before any code is written, a turn with `auto` or `try_first` only answers and changes nothing; see [safety.md](safety.md#work-first-ask-at-the-end).

`agent.look` (default `auto`) opens the page that such a turn changed in a browser in the sandbox before the question at the end; see [safety.md](safety.md#looking-at-the-page). `/set look off` turns it off, from the next turn. It needs Chromium or Chrome, or `KONSOLAI_CHROME` with the path of one. The first look can cost one more round of the model, with two pictures when the model reads pictures.

Every act and build turn, and a lookup that asked you something, stores one row named `turn_flow` in the `actions` table with the flow, the steps, the questions, the working time, your answering time, the last check and what became of the changes. `args` holds them as JSON, so the two flows can be compared. The row of an `auto` turn also has `plans`, how many were shown, and `plan`, the last answer: `approved`, `changed` or `stopped`. `looks` and `look_ms` say how often Konsolai looked at the page of the changes and how long that took. The row of a lookup has no flow, and neither has that of a turn that only answered because its message wants a yes first; that one has `waits`:

```sql
SELECT args->>'flow' AS flow, count(*), avg((args->>'questions')::int) AS questions, avg((args->>'work_ms')::bigint) AS work_ms
FROM actions WHERE tool = 'turn_flow' AND args ? 'flow' GROUP BY 1;
```

Each question that you saw in a turn is a row named `question`. `args` has its `kind`, its `text` (title and sentences, masked, at most 4 KB, without diffs and file contents), your `answer` and, when you typed something, `answer_text`. `started_at` and `duration_ms` are the time of the question and how long you took. In the terminal, the question about a local service that does not answer is not stored.

```sql
SELECT started_at, args->>'kind' AS kind, args->>'answer' AS answer, args->>'text' AS text
FROM actions WHERE tool = 'question' ORDER BY started_at DESC LIMIT 20;
```

## Sub-agents

Sub-agents are read-only child agents the main agent may start with the tools `agent_spawn` and `agent_wait` during a turn. When a plan has to come first (`agent.flow: plan_first`, or no sandbox), it can start them only after you approved the plan. By default only a turn in a big project gets them; `/set agents auto|on|off` changes that. A turn with low effort, or a model with a context window below 16384 tokens, gets none. In a turn without sub-agents the tools are not offered, the endpoint limiter is off and a turn runs exactly as in v0.7.5.

| Key | Default | Meaning |
|---|---|---|
| `agents.mode` | `auto` | `auto`: sub-agents only in a project with more code than half of the main model's window, or more than 100,000 tokens. `on`: always. `off`: never. The size is measured once per session, from the source files that git tracks. The old `agents.enabled` still works: true is on, false is off. `agents.mode` wins when both are set. |
| `agents.max_per_turn` | `4` | Sub-agents one turn may start. |
| `agents.depth` | `1` | Fixed at 1: a sub-agent cannot start sub-agents. Any other value is refused. |
| `agents.model` | empty (the main model) | Configured model name the sub-agents use. |
| `agents.token_budget` | `100000` | Tokens (prompt plus completion, added up over all its calls) one sub-agent may spend. It is checked before each step. A sub-agent over it writes its report in one last call without tools, marked partial, so it can end two calls over the budget. |
| `agents.max_parallel` | `0` | Concurrent model requests per endpoint while sub-agents are enabled. When 0, the limit is the smallest `models.<name>.max_concurrent` among the models on that endpoint, then the server's slot count when `/slots` answers, then 3 for a loopback or private host and 15 for a public one. Two models on one endpoint share one limit. |
| `llm.sticky_slots` | `auto` | Give each agent its own llama.cpp slot (`id_slot`), the main agent slot 0. `auto` reads `/slots` once per endpoint and sends nothing when it does not answer; `on` always sends a slot within the endpoint limit; `off` never does. |

Since v0.9.0 a sub-agent has a readable, session-unique name from its task (rename it with `/agents rename <id> <name>` or on the web page; the id stays the key), and an effort preset that changes its model usage and available budget: `low` sets thinking off and a smaller step/sub-agent token budget, `medium` keeps the behaviour above, and `max` turns thinking on and doubles the step and sub-agent token budgets. The web page shows the agents in a Lead / N agents switcher with one popover row each (status, current step, tokens, elapsed, Stop, inline rename) and one Spawn row per agent in the Trajectory; selecting an agent opens the same chat page as the lead, with that agent's conversation, trajectory, changes and composer. A finished or reloaded agent can be sent a follow-up: it resumes from its stored transcript with the same model, effort, read-only tools and remaining budget, and the lead conversation is not changed. Nothing of this is there in a turn without sub-agents.

Every key applies from the next turn. Since v0.9.0 the limit is per endpoint. `models.<name>.max_concurrent` is deprecated: it still counts when `agents.max_parallel` is unset (the smallest value among the endpoint's models), and the trace log (`KONSOLAI_TRACE`) notes it once per process. `/set model add` still stores it. The limit is adaptive: it is halved (minimum 1) on a 429 or a timeout and grows back by one after a run of successes, never above the configured value. A budget of 20000 tokens, the old default, was gone after about three steps in a larger project; the public host default is not measured. The results are in [performance.md](performance.md).

The sub-agent model must be a configured model on the main model's host, or on a loopback or private host. `/set` refuses another public host, and the check runs again when a turn starts sub-agents, so a hand-edited file cannot route sub-agents to a host the remote consent did not cover. A sub-agent never asks the remote question: on a remote model it runs only when you already agreed to that host (on the page: in the same chat, or with Always for this host), under the same `privacy.*` rules and the same `privacy.session_token_cap` as the main agent.

```sh
konsolai /set agents on
konsolai /set agents.max_per_turn 2
konsolai /set agents.model local
konsolai /set model concurrency local 4
```

Sub-agents read the project as it is on disk. In a turn that works in the sandbox first they do not see the changes that wait; the tool result says so.

## Teams

`agent.team` (`/set team on|off`, default on) offers teams: a lead and workers share one job, in the third tab of the page and with `/team` in the terminal. Off hides the tab, and `/team` then only lists the teams and drops open runs. Without the sandbox no team starts, and the tab says what is missing. `agent.team_runs` (`/set team_runs <n>`, default 2, 1 to 4) is how many teams work at the same time, over all Konsolai programs of your user on this computer; one more waits. A team keeps its place while it asks you whether to keep its work. The cards of the page lie in the database, those of the terminal are YAML files in `~/.config/konsolai/teams/`, or below `XDG_CONFIG_HOME`. See [Teams](teams.md).

## Web search

`tools.web.search` says who searches the web: `exa` (the default), `searxng` or `off`. Exa works without a key up to a free limit, and then only over IPv4. `/set web key` stores a key of your own in the secrets file under the name `exa_search`. For your own server use `/set web searxng_url http://localhost:8888` and `/set web search searxng`; the server must allow json (`search.formats` in its `settings.yml`). `tools.web.results` caps the number of results. `tools.web.enabled: false` turns off searching and opening pages.

What a search sends, and when Konsolai asks, is in [safety.md](safety.md#what-can-run-without-a-question).

## MCP servers

Konsolai is a [Model Context Protocol](https://modelcontextprotocol.io) client: a stdio child process or a streamable HTTP endpoint. MCP tools are offered in `lookup`, `act`, and `build` turns, never in `answer`; the model cannot add, edit, enable, trust or remove a server. Setup, trust levels, examples and the threat model are in [mcp.md](mcp.md); this section is the configuration reference.

`mcp.max_inline_tools` (default `15`) caps how many tools are offered at once. Above it a turn offers one `mcp_find_tool` meta-tool instead; the tools it finds are registered and callable in the same turn. Each entry of `mcp.servers` is one server:

```yaml
mcp:
  max_inline_tools: 15
  servers:
    files:
      transport: stdio
      command: npx
      args: ["-y", "@modelcontextprotocol/server-filesystem", "/data/projects"]
      env:
        FS_KEY: "${FILES_KEY}"
      enabled: true
      trust: ask
      timeout_ms: 30000
      private: false
      tools:
        allow: ["read_*"]
        deny: ["write_*"]
        read_only: ["read_*"]
    docs:
      transport: http
      url: https://example.com/mcp
      headers:
        Authorization: "Bearer ${DOCS_TOKEN}"
      trust: read_only
```

| field | values |
| --- | --- |
| `transport` | `stdio` runs `command` with `args`; `http` connects to `url` |
| `command`, `args`, `env` | stdio only; `env` values may be a `${ENV_VAR}` reference |
| `url`, `headers` | http only; `https`, or plain `http` on a loopback or private host; `headers` values may be a `${ENV_VAR}` reference |
| `enabled` | default `true` |
| `trust` | `ask` (default), `read_only` or `auto` |
| `strangers` | default `true`; can people you don't know write what this server shows? Only for [teams](mcp.md#teams) |
| `timeout_ms` | default `30000`; must be positive |
| `private` | a remote main model must not see this server unless it is confirmed |
| `tools.allow`, `tools.deny` | shell-style globs over `tool` or `server:tool`; deny wins |
| `tools.read_only` | globs the user declares read-only; trusted at every trust level |

A server marked `private` sends its results to a remote main model only after an explicit confirmation: the terminal asks `this sends MCP results from <name> to the remote model [y/N]`, a non-interactive run refuses, and a page turn asks on the page. `--yes`/`/yes on`, the `all_safe` approval mode, approve-all and the page's "Don't ask" mode never answer it. The answer is remembered for the rest of the process, on the page for that chat only.

An env or header value that looks like a stored credential (`sk-`, `ghp_`, `AKIA`, a long token, a `Bearer` literal, `password=`) is refused; use a `${ENV_VAR}` reference instead. A reference is resolved when the session starts, and a missing variable names itself in `/mcp`, `/status` and `/doctor`; the value never appears in output. `mcp` entries are not keys: `/set` edits them through `/set mcp`, and `/config show` / `/config diff` mask every env and header value.

```sh
konsolai /set mcp add stdio files npx -y @modelcontextprotocol/server-filesystem /data/projects
konsolai /set mcp add http docs https://example.com/mcp
konsolai /set mcp trust files read_only
konsolai /set mcp allow files "read_*"
konsolai /set mcp header docs Authorization "Bearer ${DOCS_TOKEN}"
konsolai /set mcp disable files
konsolai /set mcp remove files
konsolai /mcp
```

Adding a stdio server prints the exact command line and asks once; `n` leaves the file unchanged. `/mcp` lists one row per server with its transport, enabled state, trust, private marker, cached tool count and known state; it never connects a server, so an unused server reads `not connected` with no count. `/mcp tools <name>` connects to that server once and classifies each tool under the server's trust and globs, with a live `offered` column for the next `act`/`build` turn after a required plan is approved (`N offered now` in the summary; the inline cap is checked per inspected server). `/mcp test <name>` connects once and reports the latency and tool count.

`/status` adds a count line and per-server rows after `rerank`: the count reads `N configured` until the first server connects and `U/T up` afterwards; the rows carry state, transport, trust, tool count, private marker, unresolved env names and `server: tool` lines. `/doctor` adds one `mcp <name>` line per server, and the welcome shows `mcp N configured` until a server connects and then `U/T up`. A `--trace` stats line adds `mcp=N` when the turn called an MCP tool.

Every MCP rule (trust, allow, deny, enabled, private, inline cap) is re-read for each request, so a `/set mcp` change applies to the next turn while the manager keeps its session and cached tool list. The manager's per-server spec (whether the server was enabled at start, the command, URL and timeout) is fixed when the process starts, so enabling a server that started disabled, or changing its command, URL or timeout, needs a restart.
