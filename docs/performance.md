# Performance

Date: 2026-12-06. Version: v0.7.4 (release `konsolai --version` prints `v0.7.4`).

This page lists only values that were measured. None of the five measurements below could be run on the machine used for the v0.7 hardening audit, so every row reads "not measured". No number from an earlier version is reused here.

## Why nothing was measured

The audit machine has no model server. These commands were run on 2026-12-06:

```sh
for p in 8000 8001 8080 11434 1234; do curl -s -m 2 -o /dev/null -w "%{http_code}\n" http://127.0.0.1:$p/v1/models; done
curl -s -m 2 http://127.0.0.1:8000/metrics
which vllm nvidia-smi
docker ps --format '{{.Names}} {{.Image}}'
```

Result: all five ports returned `000` (no connection), `/metrics` returned nothing, `vllm` and `nvidia-smi` are not installed, and the only containers running were two PostgreSQL containers.

## Results

| Measurement | Runs | Median | Status |
|---|---|---|---|
| Scaffold task (small backend), end to end | 0 | not measured | needs a model server |
| "hi" latency | 0 | not measured | needs a model server |
| Architecture PDF export | 0 | not measured | needs a model server and Chromium |
| Full-codebase overview | 0 | not measured | needs a model server |
| vLLM prefix-cache hit rate over one session | 0 | not measured | needs a vLLM server with `/metrics` |

## Method to use when a model server is available

Same hardware and the same models for every row, fixed prompts, three runs each, report the median and all three runs. Record the date, the `konsolai --version` output and the exact command next to each result. Where a value cannot be reproduced, write "not reproduced" and the measured value.

## v0.8.0: read-only scouts

Date: 2026-12-06. Build: `konsolai --version` prints `v0.7.6-0.20261206164701-7e820ee2e443` (the dev branch before the v0.8.0 docs). This section answers decision Q1 of `docs/design/agents-v0.8.md`: the scout defaults were proposals until measured here.

### Server

One self-hosted llama.cpp server on the local network (a private address, so the local `max_concurrent` default of 3 applies): 4 parallel slots, 131072 context, model Qwen3.8-27B NVFP4 (GGUF), OpenAI-compatible `/v1`. The profile's main model in daily use is a paid public API; it was not used, so the public default of 20 is **not measured**.

The runs used a throwaway config (`agents.enabled: true`, every other `agents.*` key at its default: `max_per_turn` 3, `token_budget` 20000, `depth` 1, `model` the main role, `max_concurrent` unset) with a throwaway `HOME`, `XDG_STATE_HOME` and test database. `config.yaml` was not edited.

### Endpoint concurrency

A probe sent 12 chat completions (`max_tokens` 96, temperature 0, one fixed short prompt) at each concurrency level, straight to `/v1/chat/completions`. One run per level.

| Concurrency | Wall | p50 | p95 | Completion tokens/s | Errors |
|---|---|---|---|---|---|
| 1 | 13.5 s | 1.1 s | 1.3 s | 85.2 | 0 |
| 2 | 9.4 s | 1.5 s | 1.8 s | 122.5 | 0 |
| 3 | 9.2 s | 2.3 s | 2.5 s | 125.2 | 0 |
| 4 | 8.0 s | 2.7 s | 2.9 s | 143.4 | 0 |
| 6 | 12.6 s | 5.2 s | 7.8 s | 91.5 | 0 |
| 8 | 11.0 s | 6.2 s | 7.1 s | 104.7 | 0 |

Throughput rises up to the server's 4 slots and drops past them, with p95 latency more than doubling. The local default `max_concurrent: 3` stays below the slot count and leaves one slot for the main agent; it is kept. A server with more slots should raise it with `/set`.

### Scout turn against a direct turn

The same two-part lookup on this repository, three runs each, `--intent lookup --plain new`:

- A (scouts on): "Use the scout tool once with two tasks: (1) find the file and function that define the endpoint concurrency limiter, (2) find the file that stores scout runs in the database. Then answer with both file paths."
- B (scouts off): "Find (1) the file and function that define the endpoint concurrency limiter, and (2) the file that stores scout runs in the database. Answer with both file paths."

Wall time is measured around the process. Main tokens come from the turn footer (prompt in, completion out). Scout tokens and times come from `/agents` after each run.

| Run | Wall | Main tokens | Scout tokens (a1 + a2) | Scout status | Longest scout |
|---|---|---|---|---|---|
| A1 | 47.4 s | 26.2k in, 880 out | 22750 + 24098 | done, partial | 26.9 s |
| A2 | 43.8 s | 13.8k in, 920 out | 17616 + 21044 | done, partial | 26.2 s |
| A3 | 36.2 s | 9.2k in, 482 out | 18664 + 29307 | done, done | 22.1 s |
| B1 | 11.6 s | 33.4k in, 476 out | none | | |
| B2 | 20.6 s | 33.4k in, 710 out | none | | |
| B3 | 21.4 s | 33.4k in, 770 out | none | | |

Medians: A 43.8 s and about 57.7k tokens in total (main plus scouts); B 20.6 s and about 34.1k tokens. Every run answered both parts with the right files.

Findings:

- On a narrow lookup that the main agent can do in a few searches, scouts cost about twice the wall time and about 1.7 times the tokens. The main agent's own prompt tokens drop (9.2k to 26.2k against 33.4k), but the scouts' own tokens push the total above the direct turn. Broad lookups were not measured, so no speed or token gain from scouts is claimed. `agents.enabled` stays `false` by default.
- `token_budget: 20000`: 2 of 6 scouts stopped at the budget and returned a partial summary; the main agent then checked the gap itself. The budget is checked before each model call, so a scout can end one call over it (A3's a2 finished at 29307 tokens with status done). 20000 is kept as the default; raise it for broad tasks.
- `max_per_turn: 3` was not reached (each run asked for two tasks), so it is not measured beyond "two scouts ran in parallel without errors".
- The 1500-token summary cap was not measured separately.

### Commands

```sh
# Endpoint concurrency (a small scratch script, not committed):
python3 -I concurrency.py "$ENDPOINT/v1" "$MODEL" 1,2,3,4,6,8 12

# One scout run and its scouts, then one direct run:
HOME=$TMPHOME XDG_STATE_HOME=$TMPSTATE konsolai --config "$CFG_AGENTS_ON" --intent lookup --plain new "$QUESTION_A"
HOME=$TMPHOME XDG_STATE_HOME=$TMPSTATE konsolai --config "$CFG_AGENTS_ON" /agents
HOME=$TMPHOME XDG_STATE_HOME=$TMPSTATE konsolai --config "$CFG_AGENTS_OFF" --intent lookup --plain new "$QUESTION_B"
```

## v0.8.0: agents on and off, three lookup questions

Date: 2026-12-06. Build: `konsolai --version` prints `v0.7.5-157-g4ba6e17` (dev branch, built with the `scripts/build.sh` go build line). Same server as above: one self-hosted llama.cpp server on the local network, 4 slots, Qwen3.8-27B NVFP4, the server's default model (`model: ""`).

### Method

- Two throwaway configs that differ only in `agents.enabled` (`true` / `false`). Every other `agents.*` key is at its default. Throwaway `HOME`, `XDG_STATE_HOME`, `XDG_CONFIG_HOME` and a scratch database; `config.yaml` was not edited.
- Three fixed questions about this repository, asked from the repository root with `--intent lookup new`:
  - Q1: "How does `konsolai web` authenticate HTTP requests (token, cookie, Origin)? Name the files and functions." Expected file: `internal/web/server.go`.
  - Q2: "How are scouts kept read-only, and where is a mutating shell command from a scout refused? Name the files." Expected file: `internal/scout/tools.go`.
  - Q3: "How does the per-endpoint concurrency limiter work and when is it turned on? Name the files." Expected file: `internal/corestate/limiter.go`.
- Three rounds; each round asks Q1 off, Q1 on, Q2 off, Q2 on, Q3 off, Q3 on, one at a time.
- Values per run:
  - Wall: the process run time.
  - Tokens: the sum of prompt and completion tokens of the session's `llm_calls` rows plus its `agent_runs` tokens.
  - Final prompt: the prompt tokens of the session's last model call.
  - Calls: the number of model calls.
  - Right file: whether the final answer names the expected file.
- Sessions were matched to runs by their first user message.
- A separate web run with the same two configs and `--trace` checked what was offered. The `tools offered` line lists 9 tools with `scout` when on, and the same 8 without `scout` when off.

### Results

Raw values in run order (round 1, 2, 3), then the median.

| Question | Agents | Wall (s) | Median | Tokens | Median | Final prompt | Median | Calls | Scouts | Right file |
|---|---|---|---|---|---|---|---|---|---|---|
| Q1 | off | 28.7, 25.0, 53.0 | 28.7 | 101772, 93141, 192019 | 101772 | 28759, 16732, 31876 | 28759 | 6, 8, 9 | 0, 0, 0 | 3 of 3 |
| Q1 | on | 48.6, 31.0, 34.1 | 34.1 | 125104, 121827, 114507 | 121827 | 18570, 24925, 34591 | 24925 | 9, 7, 6 | 0, 0, 0 | 3 of 3 |
| Q2 | off | 29.0, 28.6, 23.3 | 28.6 | 120252, 97040, 74047 | 97040 | 24425, 22663, 17425 | 22663 | 7, 6, 6 | 0, 0, 0 | 3 of 3 |
| Q2 | on | 32.9, 32.7, 26.5 | 32.7 | 97803, 186923, 96676 | 97803 | 22278, 29730, 21974 | 22278 | 6, 8, 6 | 0, 0, 0 | 3 of 3 |
| Q3 | off | 29.7, 27.7, 29.0 | 29.0 | 68872, 55283, 78951 | 68872 | 21930, 20800, 18315 | 20800 | 5, 4, 6 | 0, 0, 0 | 3 of 3 |
| Q3 | on | 29.1, 27.1, 27.1 | 27.1 | 38164, 56289, 38666 | 38666 | 21851, 20935, 22604 | 21851 | 3, 4, 3 | 0, 0, 0 | 3 of 3 |

What these runs show:

- With agents on, the scout tool was offered in every run and the model called it in none (0 scouts in 9 runs). The on rows therefore measure a turn with one more tool schema in the request, not scout runs.
- The spread between rounds of the same question and mode is as large as the difference between modes (for example, Q1 off wall 25.0 s to 53.0 s). No speed or token difference between agents on and off is claimed from these runs.

### Commands

```sh
# One run (repeat for Q1..Q3, agents off then on, three rounds):
cd "$REPO" && HOME=$TMPHOME XDG_STATE_HOME=$TMPSTATE XDG_CONFIG_HOME=$TMPHOME/.config \
  KONSOLAI_CONFIG="$CFG_AGENTS_OFF" konsolai --intent lookup new "$QUESTION" < /dev/null
cd "$REPO" && HOME=$TMPHOME XDG_STATE_HOME=$TMPSTATE XDG_CONFIG_HOME=$TMPHOME/.config \
  KONSOLAI_CONFIG="$CFG_AGENTS_ON" konsolai --intent lookup new "$QUESTION" < /dev/null

# Per session, from the scratch database:
psql "$SCRATCH_DB" -tAc "select sum(prompt_tokens), sum(completion_tokens), count(*) from llm_calls where session_id = '$SID'"
psql "$SCRATCH_DB" -tAc "select prompt_tokens from llm_calls where session_id = '$SID' order by seq desc limit 1"
psql "$SCRATCH_DB" -tAc "select coalesce(sum(tokens_in), 0), coalesce(sum(tokens_out), 0), count(*) from agent_runs where session_id = '$SID'"

# Which tools a lookup turn offers (web trace line):
KONSOLAI_CONFIG="$CFG_AGENTS_ON" konsolai web --no-open --trace --port 0 2>&1 | grep 'tools offered'
```
