# Design: read-only scout agents (v0.8)

Status: accepted for v0.8.0, decisions in section 7. Written 2026-12-06 from a read-only audit of the v0.7.5 code. Every claim about today's behavior cites a file and line.

## 1. Goal

A turn can start read-only scouts that explore the project in their own context and return a short summary to the main agent. The point is context isolation: the main agent keeps its context for the task while scouts burn tokens on reading and searching.

Scope for 0.8: scouts only. Writer agents (an agent that edits files or runs mutating commands) are deferred to 0.9, because they need conflict handling, per-agent undo and approval routing that this design does not cover.

## 2. Settings

| Key | Default | Meaning |
|---|---|---|
| `agents.enabled` | `false` | Master switch. Off means the scout tool is not offered. |
| `agents.max_per_turn` | `3` | Scouts one turn may start. |
| `agents.depth` | `1` | A scout cannot start scouts. The value is fixed at 1 in 0.8 and rejected if higher. |
| `agents.model` | the main role | Model name a scout uses. It must be a configured model. |
| `agents.token_budget` | `20000` | Total tokens (prompt plus completion) one scout may spend before it is stopped and asked to summarize. |
| `models.<name>.max_concurrent` | 3 for loopback and private hosts, 20 for public hosts | Concurrent requests allowed to that endpoint. Set by `/set model add`, editable with `/set`. |

Adaptive concurrency: the effective limit starts at `max_concurrent`, is halved (minimum 1) on a 429 or a timeout, and grows back by one after a run of successes, never above the configured value.

Remote token budget is on by default: a scout that uses a remote model counts toward `privacy.session_token_cap`, and `agents.token_budget` applies to it as well.

The defaults 3 and 20 and `agents.token_budget = 20000` are proposals, not measured values. See decision Q1.

## 3. Safety rules

1. A child never has more permission than its parent turn. Its tool set is a subset of the parent's.
2. Read-only is enforced in code, not in the prompt (section 6, B3).
3. A child never prompts the user. Anything that would ask is refused instead, and the refusal goes back to the child as a tool error.
4. Remote consent is inherited once per process. A child never asks the remote question itself (section 8, B5).
5. Secrets masking applies unchanged: child tool output goes through the same redaction as the parent's, and a child summary is masked again before it reaches the parent.
6. A scout's summary is untrusted data. It is injected as a tool result and fenced like recalled memory (`<memory_background>` is the existing fence, `internal/agent/memory_fence_test.go`), so instructions inside it are not followed.

## 4. UI

- Details panel: one row per agent with task, status, tokens, elapsed time, result and a Stop button. Stop cancels only that child's context.
- Trajectory: one lane per agent, next to the existing Input, Model and Tools lanes. Rows carry an agent id.
- `/agents`: a Data-class command that lists the turn's agents and their state. It works while no turn runs and shows the last turn's agents.
- No chat button for user-started scouts in 0.8. It is deferred to 0.8.1.

## 5. Audit findings (read-only, with evidence)

### B1. Can the LLM client run N concurrent requests?

Requests: yes. Shared per-client state is guarded: `mu`, `hookMu` and `stateMu` at `internal/llm/client.go:109,130,137`, and `TestClientSharedByConcurrentTurnsIsSafe` (`internal/llm/client_concurrency_test.go`) exercises four turns on one client.

Problems for N children on one endpoint:

- Hooks are single slots on the client: `SetPolicy` (`client.go:378`), `SetUsageHook` (`388`) and the call observer (`internal/turn/stats.go:73`). Two turns or two children sharing a client overwrite each other, so usage would be attributed to the last installer. Each child needs its own `Client` (cheap) or per-call hooks.
- Connection pool: `New` clones `http.DefaultTransport` per client (`client.go:210-216`) and sets no `MaxIdleConnsPerHost`, so the Go default of 2 idle connections per host applies per client. N children with N clients means N pools and extra connection churn. A shared transport per endpoint fixes it.
- 429 handling: the client retries a 429 once per endpoint and model per runtime. `MarkRateLimited(key)` is permanent for the runtime (`internal/corestate/llm.go:28-51`), and only `Retry-After` of 15 seconds or less is honored (`client.go:1121-1141`). Under concurrency the first request waits and the others fail at once, and later 429s are never retried. The wait is `time.Sleep` and ignores context cancellation (`client.go:1128-1130`).
- Retries: `retries` defaults to 1 (`client.go:227`), plus extra slots for forced tool choice, reasoning effort and 429 (`client.go:1049-1063`). There is no jitter and the wait is a fixed `retryWait` (`client.go:1067-1078`).
- There is no concurrency limiter anywhere. `--max-turns` (`internal/web`) caps whole turns per process, not requests per endpoint.

Where the limiter goes: a semaphore keyed by `baseURL`, held in `corestate.LLMPolicy` (shared by every client of one runtime, `client.go:179-190`). It is acquired around `completeAttempt` inside the retry loop (`client.go:~1085`) so each attempt holds a slot, and released before any retry wait. The adaptive logic (halve on 429 or timeout, regrow on success) lives in the same type.

### B2. Approval and bypass paths

| Mechanism | Stored in | Scope | Inherited by a child built from the same turn code |
|---|---|---|---|
| `--yes` | `turn.Request.Yes`, copied into `agent.Config.AutoApprove` (`internal/turn/run.go:632`) | process (flag) | yes, if the child config is built by the same code |
| `approve: all_safe` | profile config, read at `run.go:632` and `agent.go:1004` | profile, changeable with `/set` | yes |
| `[a]ll` answer | `state.approvedAll` local to one `agent.Run` (`agent.go:422,1102`), plus `interaction.Policy.approved` per question kind (`internal/interaction/policy.go:19-40`, `markApproved`) | the run, and the policy object | the `agent.Run` flag: no (a child starts false). The policy map: yes if the child shares the confirmer. |
| `/yes` | REPL `OnYes` flag, the same as `/set approve all_safe --session` (`internal/commands/replcmds.go:68-84`) | REPL session | yes, through `AutoApprove` |
| web "Don't ask" | `Policy.allSafe`, mutable per turn (`policy.go:35-60`), stored on the session | turn, saved per session | yes if the confirmer is shared |
| read-only MCP trust | `config.MCPServer.TrustMode` and `read_only` globs (`internal/tools/mcp.go:164-176`), re-read each turn (`run.go:611`) | profile | yes, through the registry |
| `web_fetch` allowlist | `fetchAllowSuffixes` and `hostAllowed` (`internal/tools/web.go:96-104,128`) | process (compiled in) | yes, through the registry |

Consequence: a child must not receive the parent's confirmer or `AutoApprove`. It gets its own non-asking confirmer that rejects every non-read-only action (task D).

### B3. Tool registry and a read-only tool set

`Registry.Named(names...)` builds a registry holding only the named tools (`internal/tools/tool.go:238-253`). The agent loop resolves calls through `Get`, so an unlisted tool is unknown to the child: this is enforcement in code. `run_shell` also has `Options.ReadOnlyShell`, which refuses a non-read-only command in `Prepare` (`internal/tools/shell.go:296`, `ErrLookupMutating`). Lookup turns already use this (`internal/turn/run.go:670`, `lookupToolNames` at `run.go:1193`).

| Tool | Kind | In the scout set |
|---|---|---|
| `read_file` | ReadOnly (`fs.go:266`) | yes |
| `list_dir` | ReadOnly (`fs.go:362`) | yes |
| `find_files` | ReadOnly (`find.go:73`) | yes |
| `search` | ReadOnly (`search.go:117`) | yes |
| `outline` | ReadOnly (`outline.go:75`) | yes |
| `recall` | ReadOnly (`recall.go:82`) | yes, when RAG is enabled |
| `run_shell` | ReadOnly only when the command passes `IsReadOnlyCommand`, else Mutating (`shell.go:301-303,358`) | yes, with `ReadOnlyShell: true` |
| `web_fetch` | ReadOnly for allow-listed hosts, Mutating otherwise (`web.go:128-136`) | yes, but an unlisted host is refused, never asked |
| MCP tools | ReadOnly when classified read-only (`mcp.go:370-374`) | only the read-only ones |
| `mcp_find_tool` | ReadOnly (`mcp.go:494`) | only if MCP tools are offered |
| `write_file`, `edit_file` | Mutating (`fs.go:137`, `edit.go:128`) | no |
| `export_doc` | Mutating (`export.go:139`) | no |
| `remember` | Mutating (`remember.go:61`) | no |
| `propose_plan` | Plan (`plan.go:450`) | no |
| `finish` | Final (`finish.go:51`) | yes, as the way a scout returns its summary |

### B4. Session store and trajectory

- The agent records through `Recorder` (`internal/agent/agent.go:23-27`: `Message`, `Action`, `FileChange`), and `ActionRecord` has no agent field (`agent.go:29-43`). The store has no agent column, so a child's rows cannot be told apart from the parent's today.
- Live frames: `event.ModelCall` (`internal/event/modelcall.go:15-26`) and `event.ToolStarted` (`event.go:124`) carry no agent id. Adding an optional `agent` field is additive in the JSON.
- Stored trajectory and undo are built from stored messages, actions and file changes. Scouts write no files, so `FileChange` is never recorded for them and `/undo` (`internal/undo`) is unaffected.
- Resume rebuilds history from stored messages (`internal/turn/session.go`, `RestoreApprovedPlan` at `agent.go`). If only the scout's tool result is stored in the parent's history, resume needs nothing new. Replaying child transcripts is not needed in 0.8.

### B5. Remote consent gate

The decision is one object per process: `defaultRuntime` in `internal/config/remote_gate.go:40-70` and `corestate.RemoteDecision` (`internal/corestate/remote.go:15-27`). It stores asked, agreed and a token total, and is not keyed by host: an answer for host A also covers host B. A child that goes through `RemoteCallPolicyConsent` reuses it, and a child with the same client policy inherits an existing grant (`remote_gate.go:139-153`, `agreed` returns nil).

Gaps:
- If nobody asked yet, the child's first remote call would run the prompt itself. A child must use a no-prompt variant: allow only when `Snapshot()` says agreed, else refuse (task E).
- A scout on a different remote host would silently ride the grant for the main host. Either require `agents.model` to share the parent's host, or key the grant by host (decision Q3).
- Tokens spent by children count toward `privacy.session_token_cap` through `NoteTokens`, which is the wanted behavior.

### B6. Context building and trimming

- Main context: the system text is `snap.String() + facts` (`internal/turn/run.go:661`), history is loaded and summarized around `run.go:308-344`, and old tool outputs are elided in place by `internal/agent/elision.go` once the trigger ratio is hit (`elideTrigger`, `elideTarget`).
- A scout's summary should be returned as the result of the scout tool call, so it is appended after the existing prefix. That keeps the system text and earlier messages byte-identical and does not hurt prefix-cache reuse. Do not edit the system prompt per scout.
- Elision already rewrites old tool outputs, which changes earlier messages and breaks the cache from that point. Scout results are ordinary tool outputs, so they are elided the same way. Cap a summary (proposal: 1500 tokens) so it does not trigger elision by itself.

## 6. Implementation plan

Phase 1: plumbing, no user-visible feature.

- **A. Endpoint limiter.** Add a semaphore keyed by `baseURL` to `corestate.LLMPolicy`, acquired in `complete` around `completeAttempt` (`client.go:~1085`), released before any retry wait. Tests: N goroutines never exceed the limit; a cancelled context releases the slot; two clients with the same endpoint share one limiter.
- **B. Adaptive limit and 429.** Halve on 429 or timeout, regrow after successes, honor `Retry-After` with context-aware waiting, and replace the once-per-runtime `MarkRateLimited` with per-attempt backoff under the limiter. Tests: a mock server returning 429 then 200 under 5 concurrent callers all succeed; the limit shrinks then recovers.
- **C. Per-agent client.** A constructor that builds a child `Client` from the parent's settings and shares the runtime and one transport per endpoint, with its own hooks. Tests: two children report usage separately; hooks on one never fire for the other (extends `client_concurrency_test.go`).
- **D. Scout confirmer.** A non-asking confirmer that rejects every action whose kind is not ReadOnly, plus a unit test per tool kind. A child never receives the parent's `AutoApprove`. Tests: a mutating call is rejected with no prompt even when the parent runs with `--yes` or `all_safe`.
- **E. No-prompt remote policy.** A policy for children that allows only an already agreed process decision. Tests: not asked, declined, agreed, and token cap reached, each with zero prompts.

Phase 2: the scout.

- **F. Scout runner.** A function that builds the read-only registry with `Named(...)` and `ReadOnlyShell: true` over the parent's `safety.Guard` (same root, same sensitive files, same masked config view), runs `agent.Run` with its own context derived from the parent's, `agents.token_budget` and `max_steps`, and returns a capped, masked summary. Tests: the registry contains exactly the section 5 B3 set; a prompt-injected `write_file` call fails as an unknown tool; the token budget stops the run.
- **G. Scout tool for the parent.** A new tool the main agent can call, offered only when `agents.enabled`, limited by `agents.max_per_turn` and `agents.depth`. Its result is the summary, fenced as untrusted. Tests: the cap, depth 1, and prefix-stable history (messages before the call are unchanged).
- **H. Settings and `/set` wiring.** The `agents.*` keys, `models.<name>.max_concurrent` with the 3 and 20 defaults chosen at `/set model add`, validation, docs. Tests follow the existing `/set` dispatch tests.

Phase 3: record and show.

- **I. Events.** An optional `agent` id on `ModelCall`, `ToolStarted`, `ToolFinished` and the turn events, additive in JSON. Child events and child transcripts go through the same trace redaction as the parent's. Tests: golden frames with and without an agent id, and trace redaction of child events.
- **J. Storage.** Persist child runs in the new `agent_runs` table (decision Q2), then record and read them. Tests: a reload shows the same lanes as the live turn.
- **K. Web UI.** Details panel rows with Stop and a Trajectory lane per agent. No chat button in 0.8. Tests: node tests for the view model, plus the existing class-coverage check for new CSS classes.
- **L. `/agents` and Stop.** The command and per-agent cancellation. Tests: stopping one child leaves the others and the parent running.

Phase 4: hardening.

- **M. Failure behavior.** Parent cancel cancels children; a child error becomes a tool error for the parent; a child that hits its budget returns a partial summary marked as such.
- **N. Docs and release notes.** `docs/configuration.md`, `docs/commands.md`, `docs/web-api.md` and the changelog.

## 7. Decisions

- **Q1. Defaults.** `max_per_turn = 3`, `token_budget = 20000`, `max_concurrent` 3 and 20 and the 1500-token summary cap stay proposals. They are measured on a real model server before release (Phase 5) and the results go in `docs/performance.md`.
- **Q2. Storage.** A new additive table `agent_runs` (migration 0018) with `id`, `session_id`, `turn_id`, `parent_action_id`, `task`, `status`, `model`, `tokens_in`, `tokens_out`, `started_at`, `ended_at`, `summary` and `transcript` (JSONB). No new columns on `messages` or `actions`. Child rows never appear in the parent's history, turn stats, resume or `/undo`.
- **Q3. Remote host.** `agents.model` must share the host of the parent's main model, or be a loopback or private host. This is validated at `/set` and again at runtime. Host-keyed remote consent is deferred.
- **Q4. Scout model.** `agents.model` defaults to the main role.
- **Q5. Limiter scope.** The endpoint limiter and the shared transport are active only when `agents.enabled` is true. Turns without scouts behave exactly as in v0.7.5.
- **Q6. Questions.** A child emits no question frame, and toggling "Don't ask" mid-turn does not change a running child. Both are tested.
