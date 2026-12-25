package scout

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/llm"
)

// Group 4: the lead's non-blocking agent tasks. agent_spawn hands one task to
// an agent and returns at once; agent_wait blocks on the listed tasks; the
// scheduler starts a task when its dependencies are done and a concurrency slot
// is free. Statuses: pending, running, done, failed, blocked, cancelled.
const (
	TaskPending   = "pending"
	TaskRunning   = "running"
	TaskDone      = "done"
	TaskFailed    = "failed"
	TaskBlocked   = "blocked"
	TaskCancelled = "cancelled"

	// DigestCap bounds the per-agent handoff digest (brief, targets,
	// acceptance and the relevant lead findings): 3000 bytes, never the whole
	// lead transcript.
	DigestCap = 3000
	// ShortResultCap bounds the short result in the note of finished tasks. A
	// longer report goes whole to agent_wait, at most SummaryTokens long.
	ShortResultCap = 500
	// finalizeWait bounds the auto-wait a finish call may spend on running
	// tasks before they are cancelled.
	finalizeWait = 2 * time.Second
)

var (
	// ErrTaskLimit is a spawn over agents.max_per_turn.
	ErrTaskLimit = errors.New("agent limit reached")
	// ErrTaskNotFound is a task/agent id this turn never spawned.
	ErrTaskNotFound = errors.New("no such task")
)

// SpawnRequest is one agent_spawn call after validation.
type SpawnRequest struct {
	Name       string
	Effort     string
	Brief      string
	Targets    []string
	DependsOn  []string
	Acceptance string
	// Continue names an existing agent id: the task continues that agent from
	// its stored transcript with the new brief.
	Continue string
}

// Task is one agent task of the turn.
type Task struct {
	Key        string
	Agent      string
	Name       string
	Brief      string
	Effort     string
	Targets    []string
	Acceptance string
	DependsOn  []string
	// ContinueAgent is the earlier agent id a continue task replays; empty for
	// a fresh agent.
	ContinueAgent string
	Status        string
	Result        string
	// Report is the fenced report when it is longer than Result.
	Report    string
	Err       string
	TokensIn  int
	TokensOut int
	// AgentRunID is the stored agent_runs row that worked the task (0 until).
	AgentRunID int64
	CreatedAt  time.Time
	StartedAt  time.Time
	EndedAt    time.Time
}

// BoardConfig wires one turn's board to the runner.
type BoardConfig struct {
	// Base is the scout base config (guard, system, sink, tools, model, budget).
	Base        Config
	NewClient   func() (*llm.Client, error)
	MaxPerTurn  int
	MaxParallel int
	// Budget is one agent's token budget (0 = unlimited).
	Budget    int
	Turn      int
	SessionID string
	// LeadDigest returns the relevant lead findings so far (already bounded by
	// the caller or capped here); never the whole transcript.
	LeadDigest func() string
	// Persist stores a new task row and returns its store id.
	Persist func(Task) int64
	// Update stores a task's status/result changes; best-effort.
	Update func(Task)
	// PersistAgent persists one finished agent run and returns its row id.
	PersistAgent func(Result) int64
	// LoadHistory replays a continued agent's stored transcript; used and
	// spent tokens are returned for the remaining budget.
	LoadHistory func(agent string) (history []llm.Message, usedIn, usedOut int, ok bool)
	// FinalizeWait overrides the finish auto-wait bound (tests use a short one).
	FinalizeWait time.Duration
	// Ctx is the parent context of every task run; nil uses Background.
	Ctx context.Context
	Now func() time.Time
}

// Board is the concurrency-safe scheduler of one turn's agent tasks.
type Board struct {
	cfg BoardConfig

	mu      sync.Mutex
	cond    *sync.Cond
	seq     int
	started int
	running int
	tasks   []*Task
	byKey   map[string]*Task
	byAgent map[string]*Task
	names   *AgentNames
	// handoff is the newest finished results not handed to the lead yet.
	handoff []string
	closed  bool
	// cancels stops the running task contexts on Close.
	cancels map[string]context.CancelFunc
}

// NewBoard builds one turn's task board.
func NewBoard(cfg BoardConfig) *Board {
	if cfg.MaxPerTurn < 1 {
		cfg.MaxPerTurn = 1
	}
	if cfg.MaxParallel < 1 {
		cfg.MaxParallel = cfg.MaxPerTurn
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	b := &Board{cfg: cfg, byKey: map[string]*Task{}, byAgent: map[string]*Task{}, names: NewAgentNames(),
		cancels: map[string]context.CancelFunc{}}
	b.cond = sync.NewCond(&b.mu)
	return b
}

// Spawn validates and queues one task, starting it as soon as its dependencies
// are done and a slot is free. It returns at once (never waits for the run).
func (b *Board) Spawn(ctx context.Context, req SpawnRequest) (Task, error) {
	if b == nil {
		return Task{}, errors.New("no task board")
	}
	if err := b.validate(req); err != nil {
		return Task{}, err
	}
	if err := ctx.Err(); err != nil {
		return Task{}, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	key := fmt.Sprintf("t%d", b.seq+1)
	b.seq++
	if b.started >= b.cfg.MaxPerTurn {
		return Task{}, fmt.Errorf("%w (%d agents per turn)", ErrTaskLimit, b.cfg.MaxPerTurn)
	}
	b.started++
	task := &Task{Key: key, Name: req.Name, Brief: req.Brief, Effort: req.Effort,
		Targets: append([]string(nil), req.Targets...), DependsOn: append([]string(nil), req.DependsOn...),
		Acceptance: req.Acceptance, ContinueAgent: req.Continue, Status: TaskPending, CreatedAt: b.cfg.Now()}
	agent := ""
	if req.Continue != "" {
		if prev, ok := b.byAgent[req.Continue]; ok && prev.Status == TaskDone {
			agent = req.Continue
		} else if _, ok := b.byAgent[req.Continue]; ok {
			return Task{}, fmt.Errorf("%s is not a finished agent of this turn", req.Continue)
		} else {
			agent = req.Continue
		}
	}
	if agent == "" {
		agent = fmt.Sprintf("a%d", b.seq)
	}
	task.Agent = agent
	b.tasks = append(b.tasks, task)
	b.byKey[key] = task
	b.names.Assign(agent, req.Name)
	if continueTask := b.byAgent[agent]; continueTask == nil {
		b.byAgent[agent] = task
	}
	if b.cfg.Persist != nil {
		_ = b.cfg.Persist(*task)
	}
	b.scheduleLocked()
	return *task, nil
}

// validate mirrors the scout refusals: depth one, a brief, a name, targets.
func (b *Board) validate(req SpawnRequest) error {
	if strings.TrimSpace(req.Brief) == "" {
		return errors.New("agent_spawn needs a brief")
	}
	if strings.TrimSpace(req.Name) == "" {
		return errors.New("agent_spawn needs a name")
	}
	switch strings.ToLower(strings.TrimSpace(req.Effort)) {
	case "", "low", "medium", "max":
	default:
		return errors.New("effort must be low, medium or max")
	}
	for _, dep := range req.DependsOn {
		if b.byKey != nil {
			b.mu.Lock()
			_, ok := b.byKey[dep]
			b.mu.Unlock()
			if !ok {
				return fmt.Errorf("unknown dependency %s", dep)
			}
		}
	}
	if b.cfg.Budget > 0 {
		b.mu.Lock()
		spent := 0
		for _, task := range b.tasks {
			spent += task.TokensIn + task.TokensOut
		}
		b.mu.Unlock()
		if spent >= b.cfg.Budget {
			return ErrBudget
		}
	}
	return nil
}

// scheduleLocked starts every ready pending task while a slot is free. The
// caller holds b.mu.
func (b *Board) scheduleLocked() {
	if b.closed {
		return
	}
	started := false
	for _, task := range b.tasks {
		if b.running >= b.cfg.MaxParallel {
			break
		}
		if task.Status != TaskPending {
			continue
		}
		ready, blocked := b.readyLocked(task)
		if blocked != "" {
			task.Status, task.Err = TaskBlocked, blocked
			task.EndedAt = b.cfg.Now()
			b.recordHandoffLocked(task)
			if b.cfg.Update != nil {
				b.cfg.Update(*task)
			}
			started = true
			continue
		}
		if !ready {
			continue
		}
		b.running++
		task.Status = TaskRunning
		task.StartedAt = b.cfg.Now()
		b.scheduleLockedTask(task)
		started = true
	}
	if started {
		b.cond.Broadcast()
	}
}

// readyLocked reports whether a task's dependencies are done, or the reason a
// dependency blocked it.
func (b *Board) readyLocked(task *Task) (ready bool, blocked string) {
	for _, dep := range task.DependsOn {
		d := b.byKey[dep]
		if d == nil {
			return false, "dependency " + dep + " does not exist"
		}
		switch d.Status {
		case TaskDone:
		case TaskFailed, TaskBlocked, TaskCancelled:
			return false, "dependency " + dep + " " + d.Status
		default:
			return false, ""
		}
	}
	return true, ""
}

// scheduleLockedTask runs one task in its own goroutine.
func (b *Board) scheduleLockedTask(task *Task) {
	cfg := b.cfg
	parent := cfg.Ctx
	if parent == nil {
		parent = context.Background()
	}
	runCtx, cancel := context.WithCancel(parent)
	b.cancels[task.Agent] = cancel
	go func(task *Task) {
		defer func() {
			b.mu.Lock()
			delete(b.cancels, task.Agent)
			b.mu.Unlock()
		}()
		res, history, usedIn, usedOut := b.runTask(runCtx, cfg, *task)
		b.mu.Lock()
		b.running--
		task.EndedAt = cfg.Now()
		task.TokensIn, task.TokensOut = res.TokensIn+usedIn, res.TokensOut+usedOut
		if task.Result = capResult(res.Summary); task.Result != strings.TrimSpace(res.Summary) {
			task.Report = Fence(res)
		}
		switch res.Status {
		case event.AgentDone:
			task.Status = TaskDone
		case event.AgentStopped:
			task.Status = TaskCancelled
			task.Err = "stopped"
		case event.AgentPartial:
			task.Status = TaskFailed
			task.Err = capResult(res.Err)
			if task.Err == "" {
				task.Err = "partial result"
			}
		default:
			task.Status = TaskFailed
			task.Err = capResult(res.Err)
		}
		_ = history
		if task.Status == TaskDone && b.cfg.PersistAgent != nil {
			task.AgentRunID = b.cfg.PersistAgent(res)
		}
		b.recordHandoffLocked(task)
		if cfg.Update != nil {
			cfg.Update(*task)
		}
		b.scheduleLocked()
		b.cond.Broadcast()
		b.mu.Unlock()
	}(task)
}

// runTask builds the digest prompt and runs the agent once.
func (b *Board) runTask(ctx context.Context, cfg BoardConfig, task Task) (Result, []llm.Message, int, int) {
	base := cfg.Base
	base.ID = task.Agent
	base.Names = b.names
	base.Task = buildDigest(cfg, task)
	if strings.TrimSpace(task.Effort) != "" {
		base.Effort = task.Effort
	}
	base.Budget = cfg.Budget
	usedIn, usedOut := 0, 0
	if task.Continue() && cfg.LoadHistory != nil {
		if history, in, out, ok := cfg.LoadHistory(task.Agent); ok {
			base.History = history
			usedIn, usedOut = in, out
		}
	}
	if client, err := cfg.NewClient(); err == nil {
		base.Client = client
	}
	res := Run(withDepth(ctx, MaxDepth), base)
	return res, nil, usedIn, usedOut
}

// Continue reports whether the task continues an earlier agent.
func (t Task) Continue() bool { return t.ContinueAgent != "" }

// buildDigest is the bounded handoff: brief, targets, acceptance and the
// relevant lead findings, never the whole transcript.
func buildDigest(cfg BoardConfig, task Task) string {
	var b strings.Builder
	b.WriteString("Task: ")
	b.WriteString(task.Brief)
	if len(task.Targets) > 0 {
		b.WriteString("\nTargets: ")
		b.WriteString(strings.Join(task.Targets, ", "))
	}
	if strings.TrimSpace(task.Acceptance) != "" {
		b.WriteString("\nAcceptance: ")
		b.WriteString(task.Acceptance)
	}
	if cfg.LeadDigest != nil {
		if lead := strings.TrimSpace(cfg.LeadDigest()); lead != "" {
			b.WriteString("\nLead findings so far: ")
			b.WriteString(lead)
		}
	}
	return capDigest(b.String())
}

func capDigest(s string) string {
	if len(s) <= DigestCap {
		return s
	}
	return strings.TrimSpace(strings.ToValidUTF8(s[:DigestCap], "")) + "…"
}

func capResult(s string) string {
	s = strings.TrimSpace(s)
	if len(s) <= ShortResultCap {
		return s
	}
	return strings.TrimSpace(strings.ToValidUTF8(s[:ShortResultCap], "")) + "…"
}

// recordHandoffLocked keeps one bounded line per finished task for the next
// step boundary; the caller holds b.mu.
func (b *Board) recordHandoffLocked(task *Task) {
	if task.Status != TaskDone && task.Status != TaskFailed && task.Status != TaskBlocked && task.Status != TaskCancelled {
		return
	}
	line := task.Key + " (" + task.Agent + ") " + task.Status
	if task.Result != "" {
		line += ": " + task.Result
	} else if task.Err != "" {
		line += ": " + task.Err
	}
	b.handoff = append(b.handoff, line)
	if len(b.handoff) > 8 {
		b.handoff = b.handoff[len(b.handoff)-8:]
	}
}

// Handoff returns the bounded system note of finished tasks not yet handed to
// the lead (call at a step boundary). It never includes the full transcript.
func (b *Board) Handoff() string {
	if b == nil {
		return ""
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.handoff) == 0 {
		return ""
	}
	lines := b.handoff
	b.handoff = nil
	note := "Agent tasks finished: " + strings.Join(lines, "; ")
	if len(note) > DigestCap {
		note = strings.TrimSpace(strings.ToValidUTF8(note[:DigestCap], "")) + "…"
	}
	return note
}

// Wait blocks until the listed tasks (all tasks when empty) reach a terminal
// status, the timeout expires or the user stops the turn. It always returns a readable result, partial
// on timeout, and never an error.
func (b *Board) Wait(ctx context.Context, keys []string, timeout time.Duration) string {
	if b == nil {
		return "no agent tasks"
	}
	deadline := time.Now().Add(timeout)
	for {
		b.mu.Lock()
		done, total := b.waitDoneLocked(keys)
		b.mu.Unlock()
		if total == 0 {
			return "no matching agent tasks"
		}
		if done >= total {
			b.mu.Lock()
			report := b.waitReportLocked(keys, false)
			b.mu.Unlock()
			return report
		}
		if timeout <= 0 || time.Now().After(deadline) || ctx.Err() != nil {
			b.mu.Lock()
			report := b.waitReportLocked(keys, true)
			b.mu.Unlock()
			return report
		}
		wait := time.Until(deadline)
		if wait > 25*time.Millisecond {
			wait = 25 * time.Millisecond
		}
		time.Sleep(wait)
	}
}

// waitDoneLocked counts the terminal tasks among the selected set.
func (b *Board) waitDoneLocked(keys []string) (done, total int) {
	for _, task := range b.selectedLocked(keys) {
		total++
		if terminalStatus(task.Status) {
			done++
		}
	}
	return done, total
}

func terminalStatus(status string) bool {
	switch status {
	case TaskDone, TaskFailed, TaskBlocked, TaskCancelled:
		return true
	}
	return false
}

func (b *Board) selectedLocked(keys []string) []*Task {
	if len(keys) == 0 {
		return append([]*Task(nil), b.tasks...)
	}
	var out []*Task
	for _, key := range keys {
		if task := b.byKey[key]; task != nil {
			out = append(out, task)
		}
	}
	return out
}

// waitReportLocked renders one line per selected task, and a long report below it.
func (b *Board) waitReportLocked(keys []string, partial bool) string {
	tasks := b.selectedLocked(keys)
	var lines []string
	fenced := false
	for _, task := range tasks {
		used := fmt.Sprintf(" [%d tokens]", task.TokensIn+task.TokensOut)
		if task.Report != "" {
			fenced = true
			lines = append(lines, task.Key+" "+task.Agent+used+"\n"+task.Report)
			continue
		}
		line := task.Key + " " + task.Agent + " " + task.Status
		if task.Result != "" {
			line += ": " + task.Result
		} else if task.Err != "" {
			line += ": " + task.Err
		}
		lines = append(lines, line+used)
	}
	if fenced {
		lines = append(lines, FenceRule)
	}
	head := ""
	if partial {
		head = "partial (still running): "
	}
	return head + strings.Join(lines, "\n")
}

// Finalize runs on a finish call: it waits briefly for running tasks, then
// cancels whatever is left so the lead never hides unfinished work. It returns
// the bounded note the finish output carries.
func (b *Board) Finalize(ctx context.Context) string {
	if b == nil {
		return ""
	}
	wait := b.cfg.FinalizeWait
	if wait <= 0 {
		wait = finalizeWait
	}
	deadline := time.Now().Add(wait)
	b.mu.Lock()
	for b.running > 0 && time.Now().Before(deadline) {
		wait := time.Until(deadline)
		b.mu.Unlock()
		_ = ctx
		time.Sleep(minDuration(wait, 25*time.Millisecond))
		b.mu.Lock()
	}
	var notes []string
	for _, task := range b.tasks {
		if task.Status == TaskPending {
			task.Status, task.Err = TaskCancelled, "cancelled by finish"
			task.EndedAt = b.cfg.Now()
			if b.cfg.Update != nil {
				b.cfg.Update(*task)
			}
			notes = append(notes, task.Key+" cancelled")
		}
		if task.Status == TaskRunning {
			notes = append(notes, task.Key+" still running (left to finish)")
		}
	}
	b.mu.Unlock()
	if len(notes) == 0 {
		return ""
	}
	return "unfinished agent tasks: " + strings.Join(notes, "; ")
}

// Close stops the running tasks of the board (the turn ended or a test is
// done); a closed board starts nothing new.
func (b *Board) Close() {
	if b == nil {
		return
	}
	b.mu.Lock()
	b.closed = true
	b.mu.Unlock()
	b.Stop()
}

// Stop ends the tasks of the board, also those that did not start yet. The lead
// may go on and start new ones.
func (b *Board) Stop() {
	if b == nil {
		return
	}
	b.mu.Lock()
	for _, task := range b.tasks {
		if task.Status != TaskPending {
			continue
		}
		task.Status, task.Err, task.EndedAt = TaskCancelled, "stopped", b.cfg.Now()
		if b.cfg.Update != nil {
			b.cfg.Update(*task)
		}
	}
	cancels := make([]context.CancelFunc, 0, len(b.cancels))
	for _, cancel := range b.cancels {
		cancels = append(cancels, cancel)
	}
	b.mu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
}

func minDuration(a, b time.Duration) time.Duration {
	if a < b {
		return a
	}
	return b
}
