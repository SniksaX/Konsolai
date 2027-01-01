# Architecture

Konsolai is a core with frontends. The core decides what a turn means, calls the model and tools, enforces the plan gate and keeps the session; a frontend owns the terminal, the prompt, the colours and the loop that asks for the next request. Two frontends are shipped: the terminal and the web page (`internal/web`, `konsolai web`). The boundary is described here so a frontend can reuse the core instead of duplicating it.

> The interaction section reflects `internal/interaction` and its `internal/ui` adapter; the state-scoping section reflects `internal/corestate` (one state object per frontend, one session handle per session). The wiring points are `config/remote_gate.go`, `agent/agent.go`, `turn/turn.go`, `turn/run.go`, `ui/prompt.go` and the one-shot entry point; a call path with no runtime or interactor keeps its previous per-call or per-client behaviour. The layering rules are enforced by the tests in `internal/architecture`.

## Packages

Core packages decide and produce; they do not draw or read the terminal:

| package | role |
| --- | --- |
| `config` | YAML profiles, key table, env overrides, `Validate`, protected config files |
| `llm` | OpenAI-compatible chat client, streaming, tools, token accounting |
| `mcp` | lazy MCP session manager, transports, env/header expansion |
| `corestate` | per-frontend state object: remote-model policy, MCP private answers and per-call LLM policy hooks; one session handle per session |
| `safety` | path and command guard, plan matching |
| `sandbox` | the engine behind the shell sandbox: `Engine` and `Layer` (bubblewrap and overlayfs on Linux), the copy rules, the diffs. The interface is the seam for another backend, such as a microVM |
| `staging` | one turn's use of the sandbox: `Box` keeps the layer open between commands, asks about held files and leftovers, and builds the turn's list of what was not kept. In a try-first turn it lets everything wait, saves it before each command, and copies all or nothing |
| `intent` | four-way intent router, action floor, language detection |
| `agent` | tool loop and plan gate; `showplan.go` is the short plan of an `auto` turn, `startapp.go` starts an app; `tryfirst.go`, `review.go` and `evidence.go` are the flow that works first: rounds, the last check and the one question |
| `tools` | shell, files, search, plan, recall, web fetch, remember, outline, export, MCP bridge |
| `turn` | `Runner.RunTurn`, the answer pipeline, session resume, MCP runtime |
| `memory` | store adapter; pauses after a transient store failure, disables itself on a permanent one |
| `apps` | the apps that a turn started: one per project, their output and how they end |
| `pictures` | type, size and files of the pictures in messages |
| `rag` | chunk, index, embed, search |
| `store` | Postgres sessions, transcript, facts, `turn_stats` |
| `event` | typed, versioned event stream between the core and a frontend (data only) |
| `interaction` | typed question/answer port plus headless and fake adapters |
| `architecture` | layering tests and the shrink-only allowlists; test-only package |
| `statedir`, `repo`, `sysctx`, `redact`, `diff`, `docrender`, `embed` | leaves used by the core |

Frontends and terminal layers import the core, never the other way round:

| package | role |
| --- | --- |
| `commands` | slash-command registry and the command layer shared by the REPL and one-shot runs |
| `ui`, `ui/theme` | prompt, markdown renderer, panels, ANSI palette. The look of a color terminal is `look.go` (when it is on, notices), `transcript.go` and `live.go` (a turn), `questions.go`, `frame.go`, `diffview.go` and `ask.go` (questions); everything else keeps the plain bytes |
| `banner`, `welcome` | splash and the startup screen |
| `repl` | TTY loop, readline, slash menu, input box (`box.go`, `looklines.go`), welcome paint |
| `shellmode` | in-REPL shell |
| `web` | local web server and page: routes, live streams, masking, the built page in `dist` |
| `clip` | clipboard backends |
| `cmd/konsolai` | entrypoint: flags, config path, MCP runtime lifecycle, one-shot or REPL |

Leaves (`mcp`, `docrender`, `sysctx`, `embed`, `diff`, `redact`, `clip`, `ui/theme`) do not import other `konsolai/internal` packages. A few low-level packages import only small ones: `config` uses `corestate` and `trace`; `llm` uses `corestate`, `redact` and `trace`; `safety` and `repo` use `redact`; `intent` uses `llm`. `tools`, `agent` and `ui` never import pgx; `ui` never imports `store`.

## Layering rules

1. A core package must not import `ui`, `ui/theme`, `repl`, `welcome`, `banner`, `clip`, `shellmode` or `golang.org/x/term`. Those are presentation or terminal concerns; the core takes an `io.Writer` or an interaction port instead.
2. A core package must not call `fmt.Print*` or touch `os.Stdout`, `os.Stderr` or `os.Stdin` in non-test files. Output goes to a writer the frontend supplied; questions go through an interaction port.
3. Raw ANSI belongs to `ui/theme`. Everything else renders through `ui`.
4. Core packages are layered one way: `tools` does not import `agent` or `turn`; `agent` does not import `memory` or `store`; `turn` orchestrates `agent`, `tools`, `memory` and `store`.
5. The config file is changed only through `/set`, which owns the YAML writer and the backups; the model has no tool that edits it.

The first two rules are enforced by `internal/architecture`:

- `TestCoreImportsFrontendsOnlyThroughAllowlist` reads `allowlists/import_allowlist.txt`. Every entry carries a one-line reason. A new core -> frontend import fails, and an allowlist entry that no longer occurs fails too, so the list shrinks as the code is cleaned up.
- `TestCoreUsesNoDirectStdioInNonTestFiles` reads `allowlists/stdio_allowlist.txt` with the same mechanism for `fmt.Print*` and `os.Std*`.
- `TestArchitectureAllowlistsAreNotStale` keeps both data files annotated and duplicate-free.

To allow one new edge, add an entry with a reason; to fix one, delete the entry. The tests print the current count (`total`, `allowlisted`, `new`, `stale`) so a change of policy is visible in the test log.

The architecture scan found 6 core -> frontend imports and 4 direct stdio pairs at the v0.6.0 starting point; the current tree has **0 core -> frontend imports** and **0 direct stdio pairs**. The frozen recordings now run through `ui.EventSink` (the recordings are the oracle), a nil sink draws nothing, and the legacy agent/turn renderers, spinners and prompt fallback were deleted. A few residual lines that are not events (narration, the intent badge, resume/compaction/attachment lines and per-step traces) use optional sink capabilities implemented by `ui.EventSink`; a sink that does not implement them omits those lines.

## Ports

A port is a typed boundary a frontend implements and the core calls. State lives next to the port, not in package globals.

| port | status | current seam |
| --- | --- | --- |
| Interaction | exists | `internal/interaction` plus the `internal/ui` terminal adapter; `agent.Confirmer` and `Env.Confirm` now use the neutral `interaction.Decision` |
| Event sink | exists | `internal/event` types + `event.Sink`; `ui.EventSink` is the terminal implementation and opts out of plan events. `PlanEventSink{WantsPlanEvents() bool}` lets a data sink receive `PlanShown` + `ConfirmRequired` once per proposed plan. `agent.Recorder` remains the legacy persistence recorder |
| Renderer | not yet a port | `ui` renderer, panels and markdown are created inside `turn`/`agent` |
| Command results | partially a port | `commands.Command.RunResult` returns `result.Result` items that `ui.NewResultRenderer` renders; `Command.Run` stays for the commands not migrated yet (classification below) |
| Session service | exists | `internal/session` defines the port (`RecorderService`/`Service`); `session.Postgres` wraps `store.Store` one-to-one and `session.Memory` is a bounded in-memory backend. Commands, rag and welcome still use the concrete store in the places listed below |
| Config service | exists | `internal/configsvc` (`Load`/`Snapshot`/`Apply`/`Protect`) wraps the existing parser, key table and atomic writer; entry, `/config`, tools protection and `/set` writers use it, with the nil-service fallback |
| Approval policy | in `agent`/`safety` | plan gate and `safety.MatchPlan` decide; the frontend only answers the question |

`Interaction` is the typed question/answer boundary:

- `Interactor.Ask(ctx context.Context, q Question) (Answer, error)`.
- `Question{Kind, Title, Detail, Choices, Default}`; `Answer{Choice, Cancelled}`; the neutral `Decision` (`Approve`, `Reject`, `ApproveAll`, `Quit`, `Cancelled`) comes from `Answer.Decision()`.
- Kinds: `PlanApproval`, `OutsidePlan`, `RemoteConfirm`, `MCPPrivate`, `SetConfirm`, `IndexConfirm`, `RunConfirm`, `UndoConfirm`, `SensitiveWrite`, `RunWrittenFile`, `Clarify`, `HostCommand`, `KeepFiles`, `CheckRunning`.
- Headless: `interaction.NewNonInteractive(yes)` accepts the ordinary questions with `--yes` and refuses them without; the never-auto questions (code-running writes, runs of a written file, commands that leave the sandbox, keeping files outside the plan, the remote-model confirmation and the private-MCP consent) are always refused and never satisfied by `--yes`; a scripted double lives in `internal/interaction/fake`.
- Terminal adapter: `ui.NewInteractor(ui.InteractorOptions{AutoApprove, Out, In, Err, LineReader})` implements `Ask` and `Reset`, the `agent.Confirmer` methods `Confirm`/`ConfirmForced`, `AskRemote` for `config.SetRemotePrompt`, and `AskMCPPrivate` for `Runner.MCPPrivateConfirm`. The editor hook is `ui.SetPromptLineReader` over `ui.PromptLineFromEditor`.
- `commands.Env.Interactor` carries the typed port; `Env.Confirm` was retired and command confirmations (`/run`, `/index`, `/set`, undo, rag callback) route through it, with a fresh terminal prompt fallback when no interactor is installed.
- `agent.Confirmer` returns neutral `interaction.Decision`; the terminal adapter `turn.prompterConfirmer` keeps the same prompt bytes and cancellation ownership.
- `PlanShown` is emitted only when the sink implements `PlanEventSink` and returns true; the terminal `ui.EventSink` returns false because the terminal prompt already writes the plan block, so terminal bytes are unchanged. `ConfirmRequired` carries the same question detail as data.
- The REPL installs the terminal interactor and its prompt-line reader per run. Its prompt-line hook is process-wide for the lifetime of that terminal UI and is restored on exit; one TTY frontend owns the process editor while it runs.

The remaining rows name today's seam so an extraction has a reference point. A frontend that needs a port should consume the typed API, not the concrete `ui` type.

## Command classification

`internal/result` is the neutral data a command returns: `Text`, `Heading`, `Runs` (styled inline segments), `Table` (with a no-pad last column and per-cell styles incl. `Meta`), `KeyValues`, `List`, `Diff`, `Status`, `Notice`, `Progress`, `Error` and a `Result` with items, exit code and side effects. `commands.Command.RunResult` returns it; `Registry.Dispatch` renders it through `ui.NewResultRenderer` and returns its exit code. When both `Run` and `RunResult` are set, `Command.UseResult` picks the path by arguments. `Result.SideEffects` are data; the terminal frontend executes them (`ui.ApplyResultEffects`, e.g. `cursor_color`) before rendering, so a data path writes no terminal bytes. A command that is still on the legacy path keeps writing `Env.Out`/`Env.Err` and returns an exit code through `Run`. The migrated command list is pinned by `migratedResultCommands` in `internal/commands/result_guard_test.go`; that guard fails if a migrated command writes a byte.

The 37 registered commands split as follows:

| class | count | commands |
| --- | --- | --- |
| Data (`RunResult`) | 18 | `config`, `diff`, `doctor`, `facts`, `forget`, `help`, `history`, `models`, `new`, `output`, `pdf`, `prune`, `recall`, `remember`, `save`, `show`, `stats`, `status` |
| Interactive (asks through `Interactor`, a REPL picker, the prompt line or a turn) | 9 | `copy`, `explain`, `index`, `mcp`, `resume`, `run`, `set`, `theme`, `undo` |
| TerminalOnly (`ReplOnly`) | 10 | `cd`, `clear`, `cmd`, `compact`, `exit`, `model`, `remote`, `think`, `trace`, `yes` |
| Data-shaped but still old-path | 0 | none |

TerminalOnly reasons: `exit`, `clear` and `cd` own the REPL loop, screen and process working directory; `cmd` enters the in-REPL shell; `compact` mutates the live runner history; `model`, `think`, `trace`, `yes` and `remote` change session-scoped runner/prompt state, and `remote` also asks the per-process remote gate. They cannot become a pure data result without a frontend-owned session command channel.

The remaining interactive commands stay old-path for concrete reasons: `/copy` writes the clipboard, and `Result.SideEffect` is data only (no executor exists, so moving it would either drop the copy or make a data path perform an OS effect); `/explain` and `/resume` run a model turn through the runner rather than producing a one-shot answer. Their frozen recordings stay on the legacy path.

`/history` is one no-pad `Table` (the frozen working-directory column is unpadded), `/stats` is `Heading` plus `Table` blocks with `Meta` numerics, and `/models` renders the model listing extracted from `/set model` as single-row tables (the extraction keeps `/set model` bytes unchanged). Their Step-0 recordings and result-path tests assert the same bytes through `Dispatch` and the terminal renderer.

`/help` is a `Runs` item per row (plain names, `Meta` arguments, `Muted` summaries, the historical alignment); `/doctor` is a `Status` item with the historical marks, fixes and exit code; `/remember`, `/forget`, `/prune` and `/new` perform their store/session side effects in the data path and keep an `Env` hook fallback; `/save` and `/pdf` write the file in the data path and return the feedback as a `Text` item plus a `file_write` side effect. Their frozen recordings (Step-0 and Batch-2) assert the same bytes through `Dispatch` and the terminal renderer.

`/config` is fully data: `configData` covers `path`, `show`, `init`, `validate` and `diff`, and the legacy `runConfig` wrapper only renders it for extension callers. `/set` is mixed by arguments: `Command.UseResult` (`setUsesData`) sends the scalar show/write/default leaves (`setOneResult`, `commitKeyResult`), the direct aliases, the generic key forms, theme (outside the REPL picker), `rag`, `emoji`, `web`, `embed`, `rerank`, `database` and the grouped write forms through the data path. The data path reports terminal side effects as data (`cursor_color`), which `ui.ApplyResultEffects` executes before the rendered items, so no ANSI is written by a command function. The no-argument menu, the theme and model pickers, secret prompts, the MCP add prompts and the `default` reset stay on the legacy path behind the same `/set` name. The frozen Step-0 `set.*` recordings assert the same bytes through `Dispatch`; only the forms without a prompt are re-pointed, the rest stay on `runSet`.

## State scoping

Every decision that is not a function of the current request has an owner and a lifetime. The entry point builds one state object for the process/frontend and one handle per session:

```go
state := corestate.New(corestate.Options{RemotePrompt: ask, RemoteInteractive: true})
session := state.NewSession()
```

The state and its session handle are passed down to the turn, the LLM clients and the MCP runtime. A nil runtime is safe, and an LLM client that was not attached keeps its per-client fallback policy.

| state | owner |
| --- | --- |
| **Policy** (moved out of package globals) | |
| Remote-model asked/agreed/tokens decision, prompt hook and interactive check | `corestate.State.Remote()`: `SetPrompt`, `SetInteractive`, `SetHooks`, `Reset`, `Snapshot(host) (asked, agreed, tokens)`, `Remember(host, bool)`, `NoteTokens(n)`, `Interactive()`, `Ask(host)`; wired from `config/remote_gate.go` |
| LLM rate-limit memory, forced-tool-choice fallback, reasoning fallback | per `llm.Client` with the runtime hook (`SetRuntime`); an un-attached client keeps the per-client policy; wired from `turn/turn.go` and `turn/run.go` |
| MCP private-server asked/allowed | `corestate.MCPState`, handed to the MCP runtime |
| **Pure cache** (process-wide, no policy decision) | |
| Remote host classification cache | `config` |
| LLM reachability cache | `llm` |
| MCP manager sessions and tool lists | `mcp` |
| Tools `lookupIPs` / `shellQuietFor` | `tools` (test and display hooks) |
| Store query timeout | `store` (global default) |
| UI key reader and spinner hooks | `ui` (frontend) |
| **Config snapshot** (per turn) | |
| MCP trust/private labels, allow/deny globs and inline cap | re-read per turn via `UseProfile` |
| Per-turn agent `runState` and per-client notes | per turn / per client |

The **Policy** rows are the state another session in the same process must not share; the other two groups are safe at the scope shown.

## Extension hooks

The stable hooks a frontend or an adapter builds on today:

- `commands.Default()` returns the registry; `commands.RegisterExtra(cmd)` adds a command, with `Command.Tree` for completions and `Run` for behaviour.
- `commands.Env` carries the writer pair (`Out`, `Err`), the confirmer, history/load callbacks, the turn runner, the MCP manager and the config path. A frontend fills what it supports; `nil` fields fall back to the terminal defaults.
- `commands.Env.Interactor` is the typed confirmation port (`internal/interaction`); `Env.Confirm` stays as the terminal fallback. `ui.NewInteractor` is the terminal implementation, `interaction.NewNonInteractive(yes)` is the headless one, and `internal/interaction/fake` is the scripted double for tests.
- `turn.Runner` is a struct with injected fields: `Profile`, `Client`/`FastClient`, `Out`/`Err`, `Sink` (event stream), `OpenConfirm`, `MCPRuntime`, `Embed`, `Copy`, `Version`. A frontend builds it once and calls `RunTurn` per request.
- `agent.Config` carries the client, tool registry, confirmer, writer, recorder, history and policy knobs; `agent.Run` keeps its control flow.
- `tools.Registry` is the tool surface; `tools.NewRegistry` takes the guard, writer and callbacks.
- `config.Profile` is a value snapshot; a frontend resolves it once and passes it down.
- `llm.Client` is the model transport; `safety.Guard` is the path/command policy.
- `corestate.New(corestate.Options{...})` builds the per-frontend state and `State.NewSession()` returns the handle for one session; `Remote()` exposes the remote prompt/decision hooks and `MCPState` holds the MCP private answers.

These are the shapes pinned by the extension-hook test so they cannot drift silently.

## The terminal frontend

`cmd/konsolai` decides one-shot versus REPL, builds the profile, the shared MCP runtime and **one terminal event sink** (`ui.NewEventSink`) installed on `turn.Runner.Sink`; a REPL reuses the same runner, so its turns and the one-shot path share the sink wiring. It hands them to either the one-shot dispatcher or `repl`. `repl` owns readline, the slash menu, the welcome repaint and the footer; it builds the `ui.Interactor`, installs the prompt-line reader and restores the process hook on exit, and passes the typed port through `commands.Env`. A one-shot run uses the terminal interactor when it can ask on the terminal and the non-interactive adapter otherwise (`--yes` approves every question; a run that cannot ask refuses them). `commands` formats output and asks through the interactor; `ui` and `ui/theme` own every ANSI sequence and the markdown/panel rendering; `welcome` and `banner` own the startup screen. None of that is required by `turn.Runner`, which only needs writers, a confirmer and a tool registry.

## Config service

`internal/configsvc` is the neutral configuration port. It sequences the existing YAML parser/key table/writer; it does not replace them.

- `New(Options{Flag,Path,Profile})`, `Path()`, `ResolvedPath()` (symlinks resolved through `config.RealPath`).
- `Load() (config.Config,error)` parses via `config.Load`, resolves the profile, stores an immutable snapshot; `Validate()` loads then calls `config.Validate`.
- `Snapshot() config.Config` returns a deep copy of the last loaded profile; mutating it never changes the service.
- `Apply(Change{Key,Value,Remove}) (Effect, config.Config, error)` uses `config.SetFileKey` (atomic, comment-preserving), validates the result and refreshes the snapshot. A failure restores the previous file bytes (or removes a file it created) and leaves the snapshot unchanged. `Effect` is `ApplyNow`, `ApplyNextTurn` or `ApplyRestart` from the key's `Apply` column.
- `Protect(path) (kind, ok)` classifies this service's active config, its `config.yaml.bak-*` backups, the `config.yaml`/backup names in the same directory, and the secrets file, following symlinks. `MaskedView(path, content) (string, bool)` refuses secrets and masks config/backup content with the existing masker.
- `ClassifierInputs() (builtin, extra []string)` returns `safety.CodeRunningPatterns()` plus the snapshot's `safety.extra_sensitive_paths`.

Wired read paths:

- entry: `cmd/konsolai` builds one `configsvc.New(Options{Flag,Path,Profile})`, loads the profile through `Load()`, prints the service `Notice()`, and shares the instance with `turn.Runner.Config` and `commands.Env.ConfigSvc` (which the REPL receives through its `commands.Env`). `ConfigPath` is `Service.Path()`, so `--config`/`KONSOLAI_CONFIG`/XDG resolution is unchanged.
- per-turn snapshot: `turn.Runner.RunTurn` copies `Service.Snapshot()` into the runner profile once at the start of each turn; a service/file change during the turn is invisible until the next turn.
- `/config path|show|validate|diff`: `commands/config_result.go` uses the service (`Path`/`ResolvedPath`, `Snapshot().ShowYAML`, `Validate`, `DiffText`); the old `ConfigPath`/`internal/config` fallback remains for a frontend or test without a service, with the same bytes and exit codes.

Wired writers:

- `/set` scalar/data forms (`setOneResult`/`commitKeyResult`) call `ConfigSvc.Apply`; model writes (`writeModel`, including the provider presets and endpoint/context fields) call `ConfigSvc.ApplyModel`; `/config init` calls `ConfigSvc.WriteInit`/`WriteCurrent`; the factory reset replaces the body through `ConfigSvc.ReplaceFile` after the existing backup.
- The service still sequences the existing `config.SetFileKey`/`UpsertModel`/atomic writer and validation, preserving comment/order bytes, backups, rollback and the `applied now`/next-turn/restart phrases. A nil `Env.ConfigSvc` keeps the historical direct-writer fallback for tests/frontends; the production entry always passes the process service.
- The secrets file (`/set key`) is not the config YAML and stays on its 0600 writer; theme/model/MCP interactive pickers keep their editors.
- Remote-gate runtime state stays in `corestate.State.Remote()` per frontend/process; a config service holds only path/profile/snapshot, so two services share no runtime gate state.

Wired protection routes:

- `internal/tools` carries the service on `Options.Config`; the registry binds it to `read_file`, `write_file`, `edit_file`, `export_doc`, `search` and `run_shell`. Those routes ask `Protect`, `MaskedView`, `ShellProtected` and `ClassifierInputs` instead of the direct `internal/config` helpers. `Options.Config` nil keeps the historical helpers for tests and frontends that never build a service.
- `turn/run.go` passes `Runner.Config`, `commands/run.go` passes `Env.ConfigSvc`, and `turn/attach.go` threads the service into the mention-outline registry.
- `ShellProtected` delegates to the historical textual check, so the shell route is never narrower than v0.5.x; the file routes classify the resolved path.
- `ClassifierInputs` supplies `safety.extra_sensitive_paths` for the write/edit/export/shell classifiers; the built-in list stays inside `safety`.

Headless config-service proof:

- `internal/headless/headless_config_test.go` drives a real model turn with a `recordingSink` and scripted interactor, with `Runner.Config` set to a service over the turn's active config. Writes through `write_file`, `edit_file`, `export_doc` and `run_shell` (redirect, `tee`, `sed -i`, `mv`, `cp`) are each refused; the recording Sink observes a `ToolRejected` reason containing the `/set` pointer and the config file (and backup/renamed targets) are unchanged.
- A second test applies `ui.theme` through `ConfigService.Apply` between turns: the running/finished turn keeps the old snapshot, the next turn starts from the new snapshot, and a fresh service over the same file loads the new value.
- Nil-service fallback rule: every wired caller keeps the v0.5.x direct `internal/config` path when its service pointer is nil (`tools.Options.Config`, `commands.Env.ConfigSvc`, `turn.Runner.Config`), so tests and frontends that never construct a service see identical protected refusals, masks and bytes. The production entry always passes one process service; no entry point constructs a second one.

Still calling `internal/config` directly (the remaining bypass list):

- `commands/doctor.go checkConfigFile` now asks the service when one is installed (`Load` on the service path); the direct `config.Load` remains for a nil-service frontend/test.
- `/set key` writes the 0600 secrets file, not the config YAML; `config/edit.go`/`config/show.go`/`config/mcp_edit.go` remain the writer primitives the service calls. MCP add/remove prompts now write through `ConfigSvc.ApplyMCPServer`; the palette picker has no config writer call site (theme writes use the scalar `/set` service path).
- protection fallback only: `tools/config_port.go` calls `config.ProtectedKindOf`/`IsProtectedWritePath`/`MaskConfigContent`/`ShellProtected` when the registry carries no service.
- `tools/propose_plan` classifier extras now come from `ClassifierInputs` when a service is installed (`Options.ExtraSensitive` remains the nil-service fallback).
- active path/runtime gates: `cmd/konsolai` command env fallback path, `setActiveConfigFromFlag`/remote hooks, `repl` remote-gate install/restore, `config/remote_gate.go` per-runtime state.
- defaults only (no file): `commands/args.go:46,315,343,367`, `commands/set.go:243,257,922,930,952,1274`, `memory/memory.go:132`, `rag/tune.go:16,30,35`, `repl/escseq_unix.go:18`, `repl/prompt.go:160`, `repl/readline.go:463`, `repl/welcome_bridge.go:27-29`, `store/dim.go:87`, `store/migrate.go:30`, `store/store.go:28,133,137,1003`, `tools/shell.go:43`, `turn/stats.go:80`, `welcome/data.go:137,428,474`, `welcome/limits.go:8`, `welcome/paint.go:22`.

Pure caches that stay process-wide (no cross-service state): config host classification (`config/remote.go`) and llm reachability (`llm`); the service itself holds only its path/profile/snapshot under a mutex, so two services on two files share nothing.

## Session service

`internal/session` is the neutral session port. It is small on purpose: only the calls the migrated call sites make are in the interface.

- `session.RecorderService`: `NextSeq`, `AppendMessage`, `TouchSession`, `RecordAction` (including the v0.5.1 `code_running_*` decisions), `RecordFileChange`, `GetWebCache`/`PutWebCache`, `AddUserFact`/`AddProjectFact`, `Close`.
- `session.Service` adds `UpsertProject`, `CreateSession`, `RecentSessions`, `EndSession`, `SessionByID`, `LoadMessages`, `SetCompact`, `ListFacts`, `NumberedSessions`, `ListFileChanges`, `DeleteFact`.
- Backends: `session.Postgres` wraps the existing `store.Store` one-to-one (zero behaviour change), and `session.Memory` is a bounded, mutex-guarded in-memory backend.
- `memory.Guard` keeps its public API (`NewGuard`, `Store`, `Disabled`, `Fail`, `Do`, `NewRecorder`, `NewWebCache`, `NewFactStore`) and adds `NewGuardService`/`Service`. `Backend` is now the `RecorderService` contract, so `*store.Store`, the Postgres service and the in-memory service all satisfy it. A guard over a closed or disabled service disables itself, and recorder/web/fact calls stay harmless no-ops; memory failures never change an exit code or lose an answer.
- `turn` (`session.go`, `compact.go`, `run.go`) asks `mem.Service()` for project/session/message/fact/compact/end calls. When the service is nil it keeps the local-last-session fallback exactly as recorded without a database URL.
- The port also covers `ListActions`, `RecentShellOutputs`, `CloseSessions`, `UsageReport`, `SchemaVersion`, `WelcomeMemory`, `WelcomeRecent`, `ModelRate` and `PruneIfDue`; both backends implement them and the shared contract suite covers them. `commands` history/show/resume/diff, facts/remember/forget/prune, stats, recent output and close-session calls go through `mem.Service()`; `welcome.Gather` takes the session `MemorySource` interface instead of a concrete store. The remaining concrete-store users are `rag` (chunk index/search + `RAGAvailable`; the in-memory service reports RAG unavailable and cannot serve those calls) and the commands that still touch `rag`/schema/status internals (`index`, `recall`, `status`, `doctor`, `embeddim`); they keep the v0.5.1 disabled/closed-store fallbacks.

A chat without a folder is a session with `kind` `chat` (migration 0024 adds `sessions.kind`). Its turn skips the router and runs with the registry of `tools.ChatRegistry` (`internal/turn/chat.go`). In a project with a folder it also gets `tools.ChatFolder`, four tools that only look at the files in that folder.

In-memory caps (`session.MemoryOptions`): rows, bytes per session and bytes in total, listed in [web.md](web.md#sessions-and-history); the oldest data is dropped on overflow, so the backend never grows without bound. Both backends mask rows with the same `store.Mask*` functions. Only `konsolai web` selects `session.NewMemory` (pinned by `TestMemoryBackendIsNotUsedByEntryPoints`), when no database is available, and gives the same service to its turns; `Guard.InMemory` then keeps the local last-session file unwritten. One-shot and REPL still degrade to that file when `database.url` is empty.

The one shared contract suite runs against both backends (Postgres skips without the test database), including the `code_running_approved`/`code_running_rejected`/`code_running_refused` decision values, plus memory caps and parallel append/read tests.

The code-running write question is the only interaction question that is never auto-answered: `interaction.SensitiveWriteQuestion`/`NeverAutoAnswered`, the terminal `ui.Interactor.ConfirmSensitive`, the `NonInteractive` adapter (refuses even with `--yes`) and the hotfix agent branch all enforce it; `docs/safety.md` describes the rules.

## Event stream

The core emits a typed, versioned stream; a frontend renders it. `internal/event` holds the closed set:

- lifecycle: `TurnStarted`, `TurnEnded` (status/exit code), `Busy{ID,Label,On}`;
- answer: `TextDelta{Text}` per streamed chunk and `AnswerEnded{Text, Kind}` with `AnswerStream` or `AnswerFinal`;
- tools: `ToolStarted`, `ToolFinished`, `ToolRejected`;
- plan/data: `PlanShown`, `DiffStat`, `FileChanged`, `StatsReady`, `Notice{Level,Text}`;
- payload types: `Model`, `Pricing`, `Stats`, `Plan`.

`event.Sink` is `Emit(Event)`; implementations must tolerate one emitting goroutine. `event.Recorder` (tests), `event.Fanout` and `event.JSONLines` (version `event.Version = 1`) are provided. `Type(e)` names the JSON type.

`ui.EventSink` is the terminal frontend:

- it owns ANSI, markdown, indentation, the answer panel and its rewind, the diff/stat lines, notices and the spinner;
- `Busy{On}` is the only spinner contract: `EventSink` starts/stops `ui.StartLive`; a nil sink draws nothing;
- `TextDelta` renders progressively; `AnswerEnded(AnswerStream)` flushes the renderer and performs the panel/rewind (replace when it fits, append after the stream otherwise); `AnswerEnded(AnswerFinal)` renders a non-streamed final answer;
- `PlanShown`, `DiffStat`, `StatsReady`, `Notice`, `ToolStarted/Finished/Rejected` render the same bytes as the legacy writers.

The core never formats: `turn/run.go` and `agent` emit data only, and the terminal sink plus its optional capabilities render every byte. The frozen Step 0 recordings (`internal/turn/recordings_data_test.go`) now run through `ui.EventSink` and are the oracle; `TestBatch2SinkParity` byte-compares the wired path with those recordings (Out/Err/exit code/provider requests/prompts). A nil sink is silent. The optional capabilities keep the few non-event historical lines (narration, badge, resume/compaction/attachment lines, plain trace lines, live tool output, plan/skip notes) without importing the frontend in the core. There are no allowlisted core -> frontend imports (section "Layering rules").

Spinner cancellation ownership: the core decides when work starts/stops and emits `Busy`; the frontend owns the spinner goroutine and its clear/stop, so an interrupted turn emits `Busy{On:false}` on every exit path and the frontend's context/renderer teardown does the terminal cleanup. `ui.EventSink` is the only code that calls `ui.StartLive`/`Stop` on the wired path.

`PlanShown` is emitted as data when the sink implements `PlanEventSink` and returns true; the terminal sink opts out because the terminal prompt already writes the plan block, so a prompt-writing frontend does not double-render it. `ConfirmRequired` carries the same question detail for a frontend that consumes the event stream.

## `agent.Confirmer` and the neutral question seam

`agent.Confirmer` returns `interaction.Decision`; the terminal adapter keeps the historical prompt bytes. The behaviour-frozen confirmation characterization tests stay unmodified, and commands and rag reach the user through the neutral `interaction.Interactor`. The run-after-write and code-running questions are new `interaction.Kind` values answered through the same neutral seam. The renderer and the command-result interface are the remaining presentation seams; the terminal `ui` package renders them.

## Current implementation status

The run-after-write question (`RunWrittenFile`) is a core-level question alongside `SensitiveWrite` and is never auto-answered. Written files are tracked per turn in the core, resolved against the command's effective working directory and physically, so an explicit `cwd` and a rewritten leading `cd` are covered. The one-shot refused exit code is 6. The config service is wired for the remaining doctor, MCP-prompt and plan-classifier accessors. The PTY tests build an explicit child environment.

Remaining old-path work: `rag` (chunk index/search and `RAGAvailable`) and the `index`/`recall`/`status`/`doctor`/`embeddim` commands still use the concrete store, so the session port does not expose them and the in-memory backend reports RAG unavailable; the headless proof still reaches terminal packages transitively through the command registry, and a successful tool turn still writes one layout newline to `Runner.Out` while failed turns write `konsolai:` diagnostics to `Runner.Err`. `copy`, `explain` and `resume` remain old-path commands. These are the current old-path list.
