package turn

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/repo"
	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/scout"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/trace"
)

// Read-only scouts (v0.8) in the turn runner. Everything here is inert while
// a turn offers no scouts (offerScouts): no scout tool, no endpoint limiter, no
// shared transport (decision Q5), so such a turn runs the v0.7.5 path.

// ScoutStopAttacher is implemented by a sink that can stop one running scout
// (the web page's per-agent Stop). The runner hands it the stop function of
// the turn's scouts when the scout tool is offered.
type ScoutStopAttacher interface {
	AttachScoutStop(stop func(agent string) bool)
}

// ScoutRenameAttacher is implemented by a sink that can rename one agent of
// the session (the web page's rename route). The runner hands it the rename
// function when the scout tool is offered.
type ScoutRenameAttacher interface {
	AttachScoutRename(rename func(agent, name string) (string, error))
}

// ScoutMessageAttacher is implemented by a sink that can send one follow-up
// message to an agent of the running turn (the page's agent-chat route). The
// runner hands it the sender when the scout tool is offered.
type ScoutMessageAttacher interface {
	AttachScoutMessage(send func(agent, text string) error)
}

// agentRunTranscriptUpdater is the optional session capability that writes a
// resumed conversation's transcript back to its agent_runs row. It stays
// optional so the session.Service interface and its fakes keep their contract.
type agentRunTranscriptUpdater interface {
	UpdateAgentRunTranscript(ctx context.Context, sessionID string, turn int, agent string, run store.AgentRun) error
}

// minScoutWindow is the smallest context window, in tokens, of a model that is
// offered scouts: in a smaller one their tools leave no room for the work.
const minScoutWindow = 16384

// agentsConcurrency is the host default of the main endpoint's request limit
// while the turn has agents, else 0 (no limiter). The configured limit
// (endpointParallel) and the server's slot count take precedence inside the
// client.
func (r *Runner) agentsConcurrency() int {
	if !r.agentsActive {
		return 0
	}
	return config.ParallelDefaultFor(r.Profile.MainEndpoint())
}

// endpointParallel is the main endpoint's configured limit while the turn has
// agents (agents.max_parallel, else the smallest max_concurrent there); 0
// with agents off, so the deprecation note is only logged when it applies.
func (r *Runner) endpointParallel() int {
	if !r.agentsActive {
		return 0
	}
	return r.Profile.EndpointParallel(r.Profile.MainEndpoint())
}

// scoutClientFactory builds each scout's own client. The main model reuses the
// main client's settings through Child; another model gets a fresh client on
// the same runtime, so the endpoint limiter and transport are shared. The Q3
// host rule is checked again at run time, so a config changed since /set
// cannot send a scout to another public host.
func (r *Runner) scoutClientFactory(main *llm.Client) func() (*llm.Client, error) {
	prof := r.Profile
	name := prof.AgentsModel()
	return func() (*llm.Client, error) {
		if err := prof.ScoutModelError(name); err != nil {
			return nil, err
		}
		if name == strings.TrimSpace(prof.Roles.Main) {
			// Another turn of the process can share main and have no agents.
			c := main.Child()
			r.limitRequests(c, prof.MainEndpoint())
			return c, nil
		}
		m := prof.Models[name]
		c := llm.New(m.Endpoint, m.Model)
		applyModelOptions(c, prof, name)
		r.limitSpending(c, name)
		c.SetIdleTimeout(time.Duration(prof.LLM.IdleTimeoutSeconds) * time.Second)
		c.SetThinkKwargs(m.ThinkingKwargs)
		if m.Context > 0 {
			c.PinContext(m.Context)
		}
		c.SetRetry(prof.LLM.Retries, time.Duration(prof.LLM.RetryWaitMS)*time.Millisecond)
		c.SetRuntime(r.Runtime)
		r.limitRequests(c, m.Endpoint)
		c.AsAgent()
		return c, nil
	}
}

// scoutBase completes the parent-derived scout config: the model, the
// no-prompt remote gate and the remote token accounting. A scout's tokens
// count toward privacy.session_token_cap like the parent's, and never reach
// the parent's turn stats.
func (r *Runner) scoutBase(base scout.Config, mainServing agent.Model) scout.Config {
	prof := r.Profile
	name := prof.AgentsModel()
	base.Model = name
	base.Budget = prof.AgentsTokenBudget()
	base.SummaryTokens = scout.SummaryTokens
	base.ToolChoiceMode = prof.ChatToolChoiceFor(name)
	base.Serving = mainServing
	base.OpenBox = r.openScoutBox
	if name != strings.TrimSpace(prof.Roles.Main) {
		m := prof.Models[name]
		base.Serving = agent.Model{Name: name, ID: m.Model, Role: "main", Remote: m.Remote()}
	}
	if prof.ModelRemote(name) {
		base.Remote = prof.RemoteCallPolicyNoPrompt(r.remoteScope(), "main", name)
		rt := r.Runtime
		base.OnUsage = func(u llm.Usage) {
			n := u.PromptTokens + u.CompletionTokens
			if rt != nil {
				rt.Remote().NoteTokens(n)
				return
			}
			config.NoteRemoteUsage(n)
		}
	}
	return base
}

// beginScouts starts the scout bookkeeping of one turn and returns the turn.
func (r *Runner) beginScouts(ctx context.Context, main *llm.Client, base scout.Config, mem *memory.Guard, sessionID string) *scout.Turn {
	t := scout.NewTurn(base, r.scoutClientFactory(main), r.Profile.AgentsMaxPerTurn())
	r.scoutMu.Lock()
	t.SetIDBase(r.scoutNamesUsed(ctx, mem, sessionID))
	names := r.agentNamesLocked(sessionID)
	t.SetNames(names)
	t.SetContext(ctx)
	t.SetResumeCallback(func(res scout.Result) {
		r.persistScoutResume(mem, sessionID, res)
	})
	r.scoutSession = sessionID
	r.scoutTurn = t
	r.scoutMu.Unlock()
	if a, ok := r.Sink.(ScoutStopAttacher); ok {
		a.AttachScoutStop(t.Stop)
	}
	if a, ok := r.Sink.(ScoutRenameAttacher); ok {
		a.AttachScoutRename(names.Rename)
	}
	if a, ok := r.Sink.(ScoutMessageAttacher); ok {
		a.AttachScoutMessage(r.SendAgentMessage)
	}
	return t
}

// SendAgentMessage sends one follow-up message to an agent of the current
// turn: a running agent queues it and gets it at the next step boundary; a
// finished agent resumes from its stored transcript with the same read-only
// tools, model, effort and budget. nil means accepted (queued, resumed or
// streaming); the typed scout errors are returned for the route's 4xx.
func (r *Runner) SendAgentMessage(agent, text string) error {
	if r == nil {
		return scout.ErrNoAgent
	}
	r.scoutMu.Lock()
	t := r.scoutTurn
	r.scoutMu.Unlock()
	if t == nil {
		return scout.ErrNoAgent
	}
	return t.Send(agent, text)
}

// persistScoutResume writes a resumed conversation's merged transcript back to
// the agent_runs row the finished scout already owns. Best-effort, like the
// initial store: a failure never changes the turn.
func (r *Runner) persistScoutResume(mem *memory.Guard, sessionID string, res scout.Result) {
	if r == nil || mem == nil || sessionID == "" || res.ID == "" {
		return
	}
	svc := mem.Service()
	updater, ok := svc.(agentRunTranscriptUpdater)
	if !ok {
		return
	}
	ctx, cancel := mem.Isolated(context.Background())
	defer cancel()
	turnNo := r.trace.Load().turnNumber(ctx)
	_ = updater.UpdateAgentRunTranscript(ctx, sessionID, turnNo, res.ID, agentRunRow(turnNo, res))
}

// agentNamesLocked is the session's agent name set, made on first use. The
// caller holds scoutMu.
func (r *Runner) agentNamesLocked(sessionID string) *scout.AgentNames {
	if r.scoutNames == nil {
		r.scoutNames = map[string]*scout.AgentNames{}
	}
	n := r.scoutNames[sessionID]
	if n == nil {
		n = scout.NewAgentNames()
		r.scoutNames[sessionID] = n
	}
	return n
}

// RenameScout renames one agent of the current (or last) session: /agents
// rename. The name is slugged and must be unique in the session; the id
// stays the key. Names live in memory only.
func (r *Runner) RenameScout(id, name string) (string, error) {
	if r == nil {
		return "", scout.ErrNoAgent
	}
	r.scoutMu.Lock()
	n := r.scoutNames[r.scoutSession]
	r.scoutMu.Unlock()
	return n.Rename(id, name)
}

// endScouts keeps the finished turn's results for /agents and drops the turn.
func (r *Runner) endScouts() {
	r.scoutMu.Lock()
	defer r.scoutMu.Unlock()
	if r.scoutTurn == nil {
		return
	}
	r.scoutTurn.Close()
	r.scoutLast = r.scoutTurn.Results()
	if r.scoutIssued == nil {
		r.scoutIssued = map[string]int{}
	}
	r.scoutIssued[r.scoutSession] = r.scoutTurn.Issued()
	r.scoutTurn = nil
}

// StopScout cancels one running scout of the current turn; the other scouts
// and the main agent go on. It reports false when no such scout is running.
func (r *Runner) StopScout(id string) bool {
	if r == nil {
		return false
	}
	r.scoutMu.Lock()
	t := r.scoutTurn
	r.scoutMu.Unlock()
	return t != nil && t.Stop(id)
}

// Scouts reports the running scouts of the current turn and the finished
// scouts of the current or last turn, for /agents.
func (r *Runner) Scouts() (running, finished []scout.Result) {
	if r == nil {
		return nil, nil
	}
	r.scoutMu.Lock()
	defer r.scoutMu.Unlock()
	if r.scoutTurn != nil {
		return r.scoutTurn.Running(), r.scoutTurn.Results()
	}
	last := append([]scout.Result(nil), r.scoutLast...)
	names := r.scoutNames[r.scoutSession]
	for i := range last {
		last[i].Name = names.Name(last[i].ID)
	}
	return nil, last
}

// storeScoutRuns persists the scouts behind one stored parent "scout" action.
// It runs after the action row exists, so the run's parent action resolves
// from the tool call id. Best-effort: a store failure never changes the turn.
func (r *Runner) storeScoutRuns(mem *memory.Guard, sessionID string) func(context.Context, agent.ActionRecord) {
	return func(ctx context.Context, a agent.ActionRecord) {
		if a.Tool != scout.ToolName {
			return
		}
		r.scoutMu.Lock()
		t := r.scoutTurn
		r.scoutMu.Unlock()
		if t == nil {
			return
		}
		results := t.TakeResults(a.ToolCallID)
		svc := mem.Service()
		if svc == nil || sessionID == "" || len(results) == 0 {
			return
		}
		turnNo := r.trace.Load().turnNumber(ctx)
		ictx, cancel := mem.Isolated(ctx)
		defer cancel()
		for _, res := range results {
			_, _ = svc.RecordAgentRun(ictx, sessionID, agentRunRow(turnNo, res))
		}
	}
}

// agentRunRow is the stored row of one scout result.
func agentRunRow(turnNo int, res scout.Result) store.AgentRun {
	row := store.AgentRun{
		Turn: turnNo, ToolCallID: res.CallID, Agent: res.ID, Name: res.Name, Effort: res.Effort, Task: res.Task,
		Status: res.Status, Model: res.Model, TokensIn: res.TokensIn, TokensOut: res.TokensOut,
		StartedAt: res.StartedAt, Summary: res.Summary, Error: res.Err,
	}
	if !res.EndedAt.IsZero() {
		ended := res.EndedAt
		row.EndedAt = &ended
	}
	if len(res.Transcript) > 0 {
		if raw, err := json.Marshal(res.Transcript); err == nil {
			row.Transcript = raw
		}
	}
	return row
}

// turnNumber is the stored turn the current calls belong to (the trajectory
// rule: the count of stored user messages); 1 without a recorder.
func (t *trajectoryTrace) turnNumber(ctx context.Context) int {
	if t == nil {
		return 1
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.turn == 0 {
		t.turn = t.countTurnLocked(ctx)
	}
	return t.turn
}

// scoutNamesUsed is how many scout names (a1, a2, ...) the session has used:
// the highest number among its stored runs, or what this runner issued when
// nothing is stored. The caller holds scoutMu.
func (r *Runner) scoutNamesUsed(ctx context.Context, mem *memory.Guard, sessionID string) int {
	used := r.scoutIssued[sessionID]
	if svc := mem.Service(); svc != nil && sessionID != "" {
		if runs, err := svc.ListAgentRuns(ctx, sessionID); err == nil {
			for _, run := range runs {
				if n, err := strconv.Atoi(strings.TrimPrefix(run.Agent, "a")); err == nil && n > used {
					used = n
				}
			}
		}
	}
	return used
}

// ResumeStoredAgent runs one stored agent's follow-up on a fresh turn of its
// session (group 3f). It replays the stored masked transcript, appends the new
// user message, keeps the read-only scout tools, the stored model/effort and
// the remaining token budget, and writes the merged transcript back to the
// agent_runs row. The lead conversation is not touched: the caller runs it on
// its own turn sink and the only store write is the agent-run update.
func (r *Runner) ResumeStoredAgent(ctx context.Context, sessionID, cwd string, run store.AgentRun, text string, sink event.Sink) (scout.Result, error) {
	if r == nil {
		return scout.Result{}, errors.New("no runner")
	}
	prof := r.Profile
	if prof.AgentsMode() == config.AgentsOff {
		return scout.Result{}, errors.New("sub-agents are off (/set agents auto)")
	}
	budget := prof.AgentsTokenBudget()
	used := run.TokensIn + run.TokensOut
	if budget > 0 && used >= budget {
		return scout.Result{}, scout.ErrBudgetExhausted
	}
	modelName := strings.TrimSpace(run.Model)
	if modelName == "" {
		modelName = prof.AgentsModel()
	}
	r.beginRemoteSession(ctx, sessionID)
	client, err := r.storedAgentClient(modelName)
	if err != nil {
		return scout.Result{}, err
	}
	root, base := repo.Root(cwd), cwd
	guard, err := safety.NewAt(root, base)
	if err != nil {
		return scout.Result{}, err
	}
	history, _ := unmarshalTranscript(run.Transcript)
	cfg := r.scoutBase(scout.Config{
		Guard:       guard,
		Files:       func(ctx context.Context) ([]string, error) { return repo.Files(ctx, root) },
		Sink:        sink,
		MaxSteps:    prof.MaxStepsFor("lookup"),
		Temperature: prof.TemperatureFor("lookup"),
		History:     history,
		ID:          run.Agent,
		Task:        text,
		Model:       modelName,
		Effort:      run.Effort,
	}, agent.Model{Name: modelName, ID: modelName, Role: "main", Remote: prof.ModelRemote(modelName)})
	cfg.Budget = budget - used
	if budget <= 0 {
		cfg.Budget = 0
	}
	cfg.Client = client
	res := scout.Run(trace.ByCaller(ctx, sessionID, ""), cfg)

	// The follow-up adds to the stored run: merge transcript and tokens, keep
	// the row's original start, then update the existing row (best-effort).
	res.Transcript = append(append([]llm.Message(nil), history...), res.Transcript...)
	res.TokensIn += run.TokensIn
	res.TokensOut += run.TokensOut
	res.StartedAt = run.StartedAt
	if res.ID == "" {
		res.ID = run.Agent
	}
	if res.CallID == "" {
		res.CallID = run.ToolCallID
	}
	r.updateStoredAgentRun(ctx, sessionID, run.Turn, res)
	return res, nil
}

// storedAgentClient builds the client of the model one stored agent ran on.
func (r *Runner) storedAgentClient(name string) (*llm.Client, error) {
	prof := r.Profile
	if name == "" {
		name = prof.AgentsModel()
	}
	if name == strings.TrimSpace(prof.Roles.Main) && r.Client != nil {
		return r.Client.Child(), nil
	}
	return r.freshClient(name)
}

// freshClient is a client of its own for a configured model.
func (r *Runner) freshClient(name string) (*llm.Client, error) {
	prof := r.Profile
	m, ok := prof.Models[name]
	if !ok {
		return nil, fmt.Errorf("unknown model %s", name)
	}
	c := llm.New(m.Endpoint, m.Model)
	applyModelOptions(c, prof, name)
	r.limitSpending(c, name)
	c.SetIdleTimeout(time.Duration(prof.LLM.IdleTimeoutSeconds) * time.Second)
	c.SetThinkKwargs(m.ThinkingKwargs)
	if m.Context > 0 {
		c.PinContext(m.Context)
	}
	c.SetRetry(prof.LLM.Retries, time.Duration(prof.LLM.RetryWaitMS)*time.Millisecond)
	c.SetRuntime(r.Runtime)
	r.limitRequests(c, m.Endpoint)
	c.AsAgent()
	return c, nil
}

// updateStoredAgentRun writes the merged transcript back to agent_runs through
// the optional session capability; a failure never changes the live run.
func (r *Runner) updateStoredAgentRun(ctx context.Context, sessionID string, turnNo int, res scout.Result) {
	if r.Mem == nil || sessionID == "" {
		return
	}
	svc := r.Mem.Service()
	updater, ok := svc.(agentRunTranscriptUpdater)
	if !ok {
		return
	}
	ictx, cancel := r.Mem.Isolated(ctx)
	defer cancel()
	row := agentRunRow(turnNo, res)
	if len(res.Transcript) > 0 {
		if raw, err := json.Marshal(res.Transcript); err == nil {
			row.Transcript = raw
		}
	}
	_ = updater.UpdateAgentRunTranscript(ictx, sessionID, turnNo, res.ID, row)
}

// unmarshalTranscript decodes one stored masked transcript.
func unmarshalTranscript(raw []byte) ([]llm.Message, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var out []llm.Message
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// Group 4: the non-blocking agent task board. The lead keeps working while its
// agents run; agent_spawn/agent_wait replace the old blocking scout tool in the
// offered list, and a finish call cannot hide unfinished spawned tasks.

// agentTaskStore is the optional session capability for the agent_tasks table
// (migration 0021 already exists; only inserts/updates are added here).
type agentTaskStore interface {
	RecordAgentTask(ctx context.Context, sessionID string, task store.AgentTask) (int64, error)
	UpdateAgentTask(ctx context.Context, sessionID string, task store.AgentTask) error
}

// beginTaskBoard builds the per-turn scheduler from the same scout base config
// the old scout turn used.
func (r *Runner) beginTaskBoard(ctx context.Context, base scout.Config, mem *memory.Guard, sessionID string) *scout.Board {
	prof := r.Profile
	maxPerTurn := prof.AgentsMaxPerTurn()
	parallel := r.endpointParallel()
	if parallel < 1 {
		parallel = maxPerTurn
	}
	turnNo := r.trace.Load().turnNumber(ctx)
	// The rest only stores what the agents did, also after a stop.
	ctx = context.WithoutCancel(ctx)
	var tasks agentTaskStore
	if svc := mem.Service(); svc != nil {
		tasks, _ = svc.(agentTaskStore)
	}
	var svc session.Service
	if mem != nil {
		svc = mem.Service()
	}
	leadDigest := func() string { return base.System }
	board := scout.NewBoard(scout.BoardConfig{
		Base: base, NewClient: r.scoutClientFactory(r.Client),
		MaxPerTurn: maxPerTurn, MaxParallel: parallel,
		Budget: base.Budget, Turn: turnNo, SessionID: sessionID,
		LeadDigest: leadDigest, Ctx: trace.ByCaller(context.Background(), sessionID, ""),
		Persist: func(task scout.Task) int64 {
			if tasks == nil {
				return 0
			}
			targets, _ := json.Marshal(task.Targets)
			deps, _ := json.Marshal(task.DependsOn)
			id, err := tasks.RecordAgentTask(ctx, sessionID, store.AgentTask{
				Turn: turnNo, Key: task.Key, Title: task.Name, Brief: task.Brief, Owner: task.Agent,
				Effort: task.Effort, Targets: targets, DependsOn: deps, Acceptance: task.Acceptance, Status: task.Status,
			})
			if err != nil {
				return 0
			}
			return id
		},
		PersistAgent: func(res scout.Result) int64 {
			if svc == nil || sessionID == "" {
				return 0
			}
			ictx, cancel := mem.Isolated(ctx)
			defer cancel()
			id, _ := svc.RecordAgentRun(ictx, sessionID, agentRunRow(turnNo, res))
			return id
		},
		Update: func(task scout.Task) {
			if tasks == nil {
				return
			}
			row := store.AgentTask{Turn: turnNo, Key: task.Key, Status: task.Status}
			if task.AgentRunID > 0 {
				id := task.AgentRunID
				row.AgentRunID = &id
			}
			_ = tasks.UpdateAgentTask(ctx, sessionID, row)
		},
		LoadHistory: func(agent string) ([]llm.Message, int, int, bool) {
			if svc == nil || sessionID == "" {
				return nil, 0, 0, false
			}
			runs, err := svc.ListAgentRuns(ctx, sessionID)
			if err != nil {
				return nil, 0, 0, false
			}
			for i := len(runs) - 1; i >= 0; i-- {
				if runs[i].Agent != agent {
					continue
				}
				var history []llm.Message
				if len(runs[i].Transcript) > 0 {
					_ = json.Unmarshal(runs[i].Transcript, &history)
				}
				return history, runs[i].TokensIn, runs[i].TokensOut, true
			}
			return nil, 0, 0, false
		},
	})
	r.scoutMu.Lock()
	r.scoutBoard = board
	r.scoutMu.Unlock()
	return board
}

// TaskBoard returns the current turn's agent task board (nil when agents are
// disabled or the board has not started).
func (r *Runner) TaskBoard() *scout.Board {
	if r == nil {
		return nil
	}
	r.scoutMu.Lock()
	defer r.scoutMu.Unlock()
	return r.scoutBoard
}

// stepHandoff returns the bounded task-board handoff hook for the lead loop
// (nil when agents are disabled).
func stepHandoff(board *scout.Board) func() string {
	if board == nil {
		return nil
	}
	return board.Handoff
}
