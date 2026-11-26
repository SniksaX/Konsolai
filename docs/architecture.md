# Architecture

Konsolai is a core with frontends. The core decides what a turn means, calls the model and tools, enforces the plan gate and keeps the session; a frontend owns the terminal, the prompt, the colours and the loop that asks for the next request. The terminal frontend is the one shipped today; the boundary is described here so another frontend can reuse the core instead of duplicating it.

> The ports and state-scoping sections below are drafted from the v0.6.0 batch 1 plan. Verify them against the merged code before relying on the exact names; the layering rules are already enforced by the tests in `internal/architecture`.

## Packages

Core packages decide and produce; they do not draw or read the terminal:

| package | role |
| --- | --- |
| `config` | YAML profiles, key table, env overrides, `Validate`, protected config files |
| `llm` | OpenAI-compatible chat client, streaming, tools, token accounting |
| `mcp` | lazy MCP session manager, transports, env/header expansion |
| `safety` | path and command guard, plan matching |
| `intent` | four-way intent router, action floor, language detection |
| `agent` | tool loop and plan gate |
| `tools` | shell, files, search, plan, recall, web fetch, remember, outline, export, MCP bridge |
| `turn` | `Runner.RunTurn`, the answer pipeline, session resume, MCP runtime |
| `memory` | store adapter; disables itself on the first store failure |
| `rag` | chunk, index, embed, search |
| `store` | Postgres sessions, transcript, facts, `turn_stats` |
| `repo`, `sysctx`, `redact`, `diff`, `docrender`, `embed` | leaves used by the core |

Frontends and terminal layers import the core, never the other way round:

| package | role |
| --- | --- |
| `commands` | slash-command registry and the command layer shared by the REPL and one-shot runs |
| `ui`, `ui/theme` | prompt, markdown renderer, panels, ANSI palette |
| `banner`, `welcome` | splash and the startup screen |
| `repl` | TTY loop, readline, slash menu, welcome paint |
| `shellmode` | in-REPL shell |
| `clip` | clipboard backends |
| `cmd/konsolai` | entrypoint: flags, config path, MCP runtime lifecycle, one-shot or REPL |

Leaves (`config`, `llm`, `safety`, `mcp`, `intent`, `docrender`, `sysctx`, `embed`, `diff`, `repo`, `redact`, `clip`, `ui/theme`) do not import other `konsolai/internal` packages. `tools`, `agent` and `ui` never import pgx; `ui` never imports `store`.

## Layering rules

1. A core package must not import `ui`, `ui/theme`, `repl`, `welcome`, `banner`, `clip`, `shellmode` or `golang.org/x/term`. Those are presentation or terminal concerns; the core takes an `io.Writer` or an interaction port instead.
2. A core package must not call `fmt.Print*` or touch `os.Stdout`, `os.Stderr` or `os.Stdin` in non-test files. Output goes to a writer the frontend supplied; questions go through an interaction port.
3. Raw ANSI belongs to `ui/theme`. Everything else renders through `ui`.
4. Core packages are layered one way: `tools` does not import `agent` or `turn`; `agent` does not import `memory` or `store`; `turn` orchestrates `agent`, `tools`, `memory` and `store`.
5. The config file is changed only through `/set`, which owns the YAML writer and the backups; the model has no tool that edits it.

The first two rules are enforced by `internal/architecture`:

- `TestCoreImportsFrontendsOnlyThroughAllowlist` reads `testdata/import_allowlist.txt`. Every entry carries a one-line reason. A new core -> frontend import fails, and an allowlist entry that no longer occurs fails too, so the list shrinks as the code is cleaned up.
- `TestCoreUsesNoDirectStdioInNonTestFiles` reads `testdata/stdio_allowlist.txt` with the same mechanism for `fmt.Print*` and `os.Std*`.
- `TestArchitectureAllowlistsAreNotStale` keeps both data files annotated and duplicate-free.

To allow one new edge, add an entry with a reason; to fix one, delete the entry. The tests print the current count (`total`, `allowlisted`, `new`, `stale`) so a change of policy is visible in the test log.

At the `v0.6.0` batch 1 base the scans found 6 core -> frontend imports (5 expected to remain) and 4 direct stdio pairs (2 expected to remain). The remaining edges are the presentation the core still owns today; they are listed, not endorsed.

## Ports

A port is a typed boundary a frontend implements and the core calls. State lives next to the port, not in package globals.

| port | status | current seam |
| --- | --- | --- |
| Interaction | exists (`internal/interaction`, terminal adapter in `internal/ui`) | one question/answer boundary: plan approval, outside-plan confirmation, remote-model confirmation, MCP private-server confirmation, `/set` confirmations |
| Event sink | not yet a port | `agent.Recorder` records messages, actions and file changes; rendering stays in `agent` and `turn` |
| Renderer | not yet a port | `ui` renderer, panels and markdown are created inside `turn`/`agent` |
| Command results | not yet a port | `commands.Command.Run` writes to `env.Out`/`env.Err` and returns an exit code |
| Session service | not yet a port | `store.Store` plus the `memory.Guard` adapter; there is no in-memory transcript backend |
| Config service | not yet a port | `config.File`/`Resolve` per process; `/set` writes the file |
| Approval policy | in `agent`/`safety` | plan gate and `safety.MatchPlan` decide; the frontend only answers the question |

Port status above is part of the batch 1 integration: the first row is the new typed interaction boundary, the others name today's seam so the next extraction has a reference point. A frontend that needs a port should consume the typed API, not the concrete `ui` type.

## State scoping

Every decision that is not a function of the current request has an owner and a lifetime. Per-process globals are the main obstacle to running two sessions or two frontends in one process.

| state | today (base `342c0fd`) | after batch 1 | owner |
| --- | --- | --- | --- |
| Remote-model allow decision and per-process prompt answer | package-level in `config` | per core runtime instance | `corestate` |
| Remote-model prompt hook and terminal check | package-level in `config.remote_gate.go` (`os.Stdin`, `x/term`) | supplied by the frontend through the interaction port; the core holds no process stream | `interaction` + `corestate` |
| Remote host classification cache | package-level cache in `config` | unchanged: a pure cache, no decision | `config` |
| MCP private-server asked/allowed | per `turn.MCPRuntime` | per core runtime instance | `corestate` |
| MCP trust, allow/deny and private rules | re-read from the profile for every request; the private answer map is per `MCPRuntime` | re-read per request from the profile; private answer per runtime; the manager's per-server spec (command, URL, timeout, enabled at construction) is fixed and a change needs a restart | `turn`, `corestate` |
| LLM forced-tool-choice fallback | package-level in `llm` | per core runtime instance | `corestate` |
| LLM reasoning fallback | package-level in `llm` | per core runtime instance | `corestate` |
| LLM rate-limit memory | package-level in `llm` | per core runtime instance | `corestate` |
| LLM reachability cache | package-level in `llm` | tied to the client instance | `llm` |
| Store query timeout | package variable set at startup from the profile | unchanged | `store` |
| Tools read/lookup policy variables | package variables | unchanged | `tools` |
| Theme, readline key reader, `Prompter` approve-all | frontend globals | frontend-only, one per UI | `ui`, `repl` |
| `KONSOLAI_CONFIG` override | process environment | unchanged | `cmd/konsolai` |

The rows above are the state that a second frontend or a second concurrent session must not share. Verify the "after" column against the merged batch 1 code; the table is the contract the layering work is aiming at, not a description of `dev` today.

## Extension hooks

The stable hooks a frontend or an adapter builds on today:

- `commands.Default()` returns the registry; `commands.RegisterExtra(cmd)` adds a command, with `Command.Tree` for completions and `Run` for behaviour.
- `commands.Env` carries the writer pair (`Out`, `Err`), the confirmer, history/load callbacks, the turn runner, the MCP manager and the config path. A frontend fills what it supports; `nil` fields fall back to the terminal defaults.
- `turn.Runner` is a struct with injected fields: `Profile`, `Client`/`FastClient`, `Out`/`Err`, `OpenConfirm`, `MCPRuntime`, `Embed`, `Copy`, `Version`. A frontend builds it once and calls `RunTurn` per request.
- `agent.Config` carries the client, tool registry, confirmer, writer, recorder, history and policy knobs; `agent.Run` keeps its control flow.
- `tools.Registry` is the tool surface; `tools.NewRegistry` takes the guard, writer and callbacks.
- `config.Profile` is a value snapshot; a frontend resolves it once and passes it down.
- `llm.Client` is the model transport; `safety.Guard` is the path/command policy.

These are the shapes pinned by the extension-hook test in the batch so they cannot drift silently.

## The terminal frontend

`cmd/konsolai` decides one-shot versus REPL, builds the profile and the shared MCP runtime, and hands them to either the one-shot dispatcher or `repl`. `repl` owns readline, the slash menu, the welcome repaint and the footer; `commands` formats command output and asks its confirmations through `Env`; `ui` and `ui/theme` own every ANSI sequence and the markdown/panel rendering; `welcome` and `banner` own the startup screen. None of that is required by `turn.Runner`, which only needs writers, a confirmer and a tool registry.
