package scout

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/redact"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// ToolName is the main agent's tool that starts scouts.
const ToolName = "scout"

type depthKey struct{}

// withDepth marks a context as running inside a scout.
func withDepth(ctx context.Context, depth int) context.Context {
	return context.WithValue(ctx, depthKey{}, depth)
}

// depthOf is the scout depth of a context (0 for the main agent).
func depthOf(ctx context.Context) int {
	d, _ := ctx.Value(depthKey{}).(int)
	return d
}

// Turn starts and tracks the scouts of one main-agent turn: the per-turn cap,
// the scout ids, the stop function of each running scout and the finished
// results waiting to be stored.
type Turn struct {
	base      Config
	newClient func() (*llm.Client, error)
	max       int

	mu      sync.Mutex
	started int
	// ctx is the parent turn's context: a resumed conversation stops with it.
	ctx context.Context
	// inbox holds the queued follow-up messages of each running agent.
	inbox map[string][]string
	// onResume is called once a resumed conversation finishes (the turn
	// persists its transcript back to agent_runs); nil ignores persistence.
	onResume func(Result)
	// idBase is how many scout names the session already used, so a new turn
	// continues the numbering instead of reusing a1, a2.
	idBase  int
	names   *AgentNames
	cancels map[string]context.CancelFunc
	running map[string]Result
	done    []Result
	pending map[string][]Result
}

// NewTurn prepares the scouts of one turn. base holds everything but the id,
// task, call id and client; newClient builds each scout's own client; max is
// agents.max_per_turn.
func NewTurn(base Config, newClient func() (*llm.Client, error), max int) *Turn {
	if max < 1 {
		max = 1
	}
	return &Turn{base: base, newClient: newClient, max: max,
		inbox:   map[string][]string{},
		cancels: map[string]context.CancelFunc{}, running: map[string]Result{}, pending: map[string][]Result{}}
}

// SetIDBase makes this turn's first scout the one after n: with n = 2 the
// turn names its scouts a3, a4, ... The per-turn cap still counts this turn's
// scouts only. Call it before the first scout starts.
func (t *Turn) SetIDBase(n int) {
	if n < 0 {
		n = 0
	}
	t.mu.Lock()
	t.idBase = n
	t.mu.Unlock()
}

// SetNames gives the turn the session's agent names: each scout gets its
// default name from its task when it starts. Call it before the first scout.
func (t *Turn) SetNames(n *AgentNames) {
	t.mu.Lock()
	t.names = n
	t.mu.Unlock()
}

// Issued is how many scout names the session has used so far, this turn's
// included.
func (t *Turn) Issued() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.idBase + t.started
}

// Tool is the main agent's scout tool for this turn.
func (t *Turn) Tool() tools.Tool { return &scoutTool{turn: t} }

// Stop cancels one running scout; the others and the main agent go on. It
// reports false when no scout with that id is running.
func (t *Turn) Stop(id string) bool {
	t.mu.Lock()
	cancel, ok := t.cancels[id]
	t.mu.Unlock()
	if ok {
		cancel()
	}
	return ok
}

// Running lists the scouts that run now, by id order of start.
func (t *Turn) Running() []Result {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]Result, 0, len(t.running))
	for i := 1; i <= t.started; i++ {
		if r, ok := t.running[agentID(t.idBase+i)]; ok {
			r.Name = t.names.Name(r.ID)
			out = append(out, r)
		}
	}
	return out
}

// Results lists the finished scouts of this turn, in finishing order.
func (t *Turn) Results() []Result {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := append([]Result(nil), t.done...)
	for i := range out {
		out[i].Name = t.names.Name(out[i].ID)
	}
	return out
}

// TakeResults returns and forgets the finished scouts started by one tool
// call, so the caller stores each run exactly once.
func (t *Turn) TakeResults(callID string) []Result {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := t.pending[callID]
	delete(t.pending, callID)
	return out
}

func agentID(n int) string { return fmt.Sprintf("a%d", n) }

// reserve takes up to n scout slots of the turn and returns their ids.
func (t *Turn) reserve(n int) []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	free := t.max - t.started
	if n > free {
		n = free
	}
	ids := make([]string, 0, n)
	for i := 0; i < n; i++ {
		t.started++
		ids = append(ids, agentID(t.idBase+t.started))
	}
	return ids
}

func (t *Turn) begin(id string, cancel context.CancelFunc, r Result) {
	t.mu.Lock()
	t.cancels[id] = cancel
	t.running[id] = r
	t.mu.Unlock()
}

// addTokens adds one model call's usage to a running scout's row.
func (t *Turn) namesSet() *AgentNames {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.names
}

func (t *Turn) addTokens(id string, u llm.Usage) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if r, ok := t.running[id]; ok {
		r.TokensIn += u.PromptTokens
		r.TokensOut += u.CompletionTokens
		t.running[id] = r
	}
}

func (t *Turn) end(r Result) {
	t.mu.Lock()
	delete(t.cancels, r.ID)
	delete(t.running, r.ID)
	t.done = append(t.done, r)
	t.pending[r.CallID] = append(t.pending[r.CallID], r)
	t.mu.Unlock()
}

// scoutTool is the main agent's tool. It is read-only: scouts change nothing,
// so starting them needs no confirmation.
type scoutTool struct {
	turn *Turn
}

func (s *scoutTool) Spec() llm.ToolSpec {
	params := fmt.Sprintf(`{"type":"object","properties":{"tasks":{"type":"array","items":{"type":"string"},"minItems":1,"maxItems":%d,"description":"one focused exploration task per scout"}},"required":["tasks"]}`, s.turn.max)
	return llm.ToolSpec{Type: "function", Function: llm.FunctionSpec{
		Name: ToolName,
		Description: fmt.Sprintf("Start read-only scouts that explore the project in parallel, each in its own context, and return short reports. "+
			UseRule+" Scouts cannot change anything or ask the user. At most %d scouts per turn.", s.turn.max),
		Parameters: tools.WithDescription(params),
	}}
}

func (s *scoutTool) Prepare(raw string) (tools.Action, error) {
	var args struct {
		tools.Described
		Tasks []string `json:"tasks"`
	}
	if err := json.Unmarshal([]byte(raw), &args); err != nil {
		return nil, fmt.Errorf("sub-agents: decode arguments: %w", err)
	}
	var tasks []string
	for _, task := range args.Tasks {
		if task = strings.TrimSpace(task); task != "" {
			tasks = append(tasks, task)
		}
	}
	if len(tasks) == 0 {
		return nil, fmt.Errorf("sub-agents: give at least one task")
	}
	return &scoutAction{turn: s.turn, tasks: tasks}, nil
}

type scoutAction struct {
	turn  *Turn
	tasks []string
}

func (a *scoutAction) Summary() string {
	if len(a.tasks) == 1 {
		return "sub-agent: " + a.tasks[0]
	}
	return fmt.Sprintf("sub-agents: %d tasks", len(a.tasks))
}

func (a *scoutAction) Preview() string        { return strings.Join(a.tasks, "\n") }
func (a *scoutAction) Kind() tools.ActionKind { return tools.ReadOnly }

// Run starts one scout per task, all at once, and waits for every one. The
// output is the fenced reports, in task order.
func (a *scoutAction) Run(ctx context.Context) (tools.Result, error) {
	depth := depthOf(ctx)
	if depth >= MaxDepth {
		return tools.Result{Output: "error: " + ErrDepth.Error(), IsError: true}, nil
	}
	ids := a.turn.reserve(len(a.tasks))
	if len(ids) == 0 {
		return tools.Result{Output: fmt.Sprintf("error: sub-agent limit reached (%d sub-agents per turn); continue without them", a.turn.max), IsError: true}, nil
	}
	callID := tools.CallIDFrom(ctx)
	results := make([]Result, len(ids))
	var wg sync.WaitGroup
	for i, id := range ids {
		cfg := a.turn.base
		cfg.ID, cfg.CallID, cfg.Task, cfg.Depth = id, callID, a.tasks[i], depth
		cfg.Names = a.turn.namesSet()
		cfg.Names.Assign(id, cfg.Task)
		cfg.Inbox = a.turn.inboxPoller(id)
		// Running() shows the tokens spent so far, call by call.
		prev, sid := cfg.OnUsage, id
		cfg.OnUsage = func(u llm.Usage) {
			a.turn.addTokens(sid, u)
			if prev != nil {
				prev(u)
			}
		}
		childCtx, cancel := context.WithCancel(withDepth(ctx, depth+1))
		a.turn.begin(id, cancel, Result{ID: id, CallID: callID, Task: redact.String(cfg.Task), Model: cfg.Model})
		wg.Add(1)
		go func(i int, cfg Config) {
			defer wg.Done()
			defer cancel()
			r := a.runOne(childCtx, cfg)
			results[i] = r
			a.turn.end(r)
		}(i, cfg)
	}
	wg.Wait()
	var b strings.Builder
	failed := 0
	for _, r := range results {
		if r.Status == event.AgentFailed {
			failed++
		}
		b.WriteString(Fence(r))
		b.WriteString("\n")
	}
	if skipped := len(a.tasks) - len(ids); skipped > 0 {
		fmt.Fprintf(&b, "not started: %d task(s) over the limit of %d sub-agents per turn\n", skipped, a.turn.max)
	}
	b.WriteString(FenceRule)
	b.WriteString(a.turn.base.waitingNote(ctx))
	return tools.Result{Output: b.String(), IsError: failed == len(results), Meta: resultLine(results, len(a.tasks)-len(ids), a.turn.base.Why)}, nil
}

// resultLine is the display line of one scout call (the terminal row, the
// stored action meta): each scout and its status. The model reads Output,
// with the fence, and never this line.
func resultLine(results []Result, skipped int, why string) string {
	parts := make([]string, 0, len(results))
	for _, r := range results {
		parts = append(parts, r.ID+" "+r.Status)
	}
	noun := "sub-agents"
	if len(results) == 1 {
		noun = "sub-agent"
	}
	line := fmt.Sprintf("%d %s: %s", len(results), noun, strings.Join(parts, ", "))
	if skipped > 0 {
		line += fmt.Sprintf("; %d not started", skipped)
	}
	if why != "" {
		line += " (" + why + ")"
	}
	return line
}

// runOne builds the scout's own client and runs it.
func (a *scoutAction) runOne(ctx context.Context, cfg Config) Result {
	client, err := a.turn.newClient()
	if err != nil || client == nil {
		msg := "sub-agent: no model client"
		if err != nil {
			msg = "sub-agent: " + redact.String(err.Error())
		}
		r := Run(ctx, Config{ID: cfg.ID, Names: cfg.Names, Effort: cfg.Effort, CallID: cfg.CallID, Task: cfg.Task, Model: cfg.Model, Sink: cfg.Sink, Depth: cfg.Depth, Now: cfg.Now})
		r.Err = msg
		return r
	}
	cfg.Client = client
	return Run(ctx, cfg)
}
