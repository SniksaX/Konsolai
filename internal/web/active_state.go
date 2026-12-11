package web

import (
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/SniksaX/Konsolai/internal/event"
)

// activeModelStateJSON is the live model progress of one active turn, as the
// concurrency contract exposes it on GET /api/turns/active. The phases are the
// documented ones: waiting_first_token before the model produces its first
// delta, thinking while reasoning tokens stream, streaming once answer text
// flows.
type activeModelStateJSON struct {
	Phase     string `json:"phase"`
	ElapsedMS int64  `json:"elapsed_ms"`
	Tokens    int    `json:"tokens"`
}

// runningToolJSON is one tool a turn is running right now. Output is the live
// output so far, capped; Truncated says the cap was reached.
type runningToolJSON struct {
	ID      string `json:"id"`
	Tool    string `json:"tool"`
	Summary string `json:"summary"`
	// Description is the call's short description (v0.8.3); absent when the
	// model gave none.
	Description      string `json:"description,omitempty"`
	StartedAt        string `json:"started_at"`
	ElapsedMS        int64  `json:"elapsed_ms"`
	WaitingForAnswer bool   `json:"waiting_for_answer"`
	Output           string `json:"output"`
	Truncated        bool   `json:"truncated"`
	// Agent names the scout that runs the tool (v0.8); empty for the main
	// agent.
	Agent string `json:"agent,omitempty"`
}

// runningOutputCap bounds the live tool output a discovery snapshot carries.
// The full streamed output stays on the turn's own SSE stream.
const runningOutputCap = 4 << 10

// activeProgress is the live progress one turn publishes for the discovery
// endpoints. It is updated by the live-visibility layer (model_status and
// tool_output events); a turn without a producer keeps the zero value, which
// fillActiveState below renders as the safe defaults.
type activeProgress struct {
	phase  string
	tokens int
	tools  map[string]runningToolJSON
	order  []string
	// plan is the last plan the turn showed and steps the progress of its
	// steps (v0.8.3); both are published only once a step was reported.
	plan  *activePlanJSON
	steps []planStepJSON
}

// activePlanJSON is the approved plan of an active turn, for the to-do panel
// of a reloaded page or a second tab (v0.8.3).
type activePlanJSON struct {
	Summary string   `json:"summary"`
	Steps   []string `json:"steps"`
}

// planStepJSON is one reported plan step: its id (the 1-based index in the
// plan's steps), its status, the call's note and when it started and ended.
type planStepJSON struct {
	Step      int    `json:"step"`
	Status    string `json:"status"`
	Note      string `json:"note,omitempty"`
	StartedAt string `json:"started_at,omitempty"`
	EndedAt   string `json:"ended_at,omitempty"`
	// Agent and TaskID are additive (group 4): which agent task did the step.
	Agent  string `json:"agent,omitempty"`
	TaskID string `json:"task_id,omitempty"`
}

// showPlan records the plan the turn showed; a new plan clears the progress.
func (p *activeProgress) showPlan(plan event.Plan) {
	if p == nil {
		return
	}
	p.plan = &activePlanJSON{Summary: plan.Summary, Steps: append([]string(nil), plan.Steps...)}
	p.steps = nil
}

// reportStep records one plan_progress frame at the given time.
func (p *activeProgress) reportStep(e event.PlanProgress, at string) {
	if p == nil || e.Step < 1 {
		return
	}
	for i := range p.steps {
		if p.steps[i].Step != e.Step {
			continue
		}
		step := &p.steps[i]
		step.Status = e.Status
		if e.Note != "" {
			step.Note = e.Note
		}
		if e.Agent != "" {
			step.Agent = e.Agent
		}
		if e.TaskID != "" {
			step.TaskID = e.TaskID
		}
		if e.Status == event.StepInProgress {
			if step.StartedAt == "" {
				step.StartedAt = at
			}
			step.EndedAt = ""
		} else {
			step.EndedAt = at
		}
		return
	}
	step := planStepJSON{Step: e.Step, Status: e.Status, Note: e.Note, Agent: e.Agent, TaskID: e.TaskID}
	if e.Status == event.StepInProgress {
		step.StartedAt = at
	} else {
		step.EndedAt = at
	}
	p.steps = append(p.steps, step)
}

// planSnapshot returns the plan and its step progress for one discovery view,
// both nil until a step was reported.
func (p *activeProgress) planSnapshot() (*activePlanJSON, []planStepJSON) {
	if p == nil || p.plan == nil || len(p.steps) == 0 {
		return nil, nil
	}
	plan := *p.plan
	plan.Steps = append([]string(nil), p.plan.Steps...)
	return &plan, append([]planStepJSON(nil), p.steps...)
}

// setPhase records the current model phase and streamed token count.
func (p *activeProgress) setPhase(phase string, tokens int) {
	if p == nil {
		return
	}
	p.phase = phase
	p.tokens = tokens
}

// startTool adds one running tool to the snapshot.
func (p *activeProgress) startTool(tool runningToolJSON) {
	if p == nil || tool.ID == "" {
		return
	}
	if p.tools == nil {
		p.tools = map[string]runningToolJSON{}
	}
	if _, ok := p.tools[tool.ID]; !ok {
		p.order = append(p.order, tool.ID)
	}
	p.tools[tool.ID] = tool
}

// updateTool replaces the live fields of one running tool.
func (p *activeProgress) updateTool(id string, mutate func(*runningToolJSON)) {
	if p == nil || id == "" {
		return
	}
	tool, ok := p.tools[id]
	if !ok {
		return
	}
	mutate(&tool)
	p.tools[id] = tool
}

// finishTool removes a tool that is no longer running.
func (p *activeProgress) finishTool(id string) {
	if p == nil || id == "" {
		return
	}
	if _, ok := p.tools[id]; !ok {
		return
	}
	delete(p.tools, id)
	for i, existing := range p.order {
		if existing == id {
			p.order = append(p.order[:i], p.order[i+1:]...)
			break
		}
	}
}

// snapshot copies the running tools for one discovery response, oldest first.
func (p *activeProgress) snapshot() []runningToolJSON {
	if p == nil || len(p.order) == 0 {
		return []runningToolJSON{}
	}
	out := make([]runningToolJSON, 0, len(p.order))
	for _, id := range p.order {
		if tool, ok := p.tools[id]; ok {
			out = append(out, tool)
		}
	}
	return out
}

// activeProgressPointer is the atomic slot a liveTurn exposes to the
// live-visibility producer.
type activeProgressPointer = atomic.Pointer[activeProgress]

// activeStateSnapshot returns the model_state and running_tools fields of one
// discovery view. Until the live-visibility layer installs a producer the state
// is the safe zero value: the turn is waiting for its first token, it has no
// streamed tokens and no running tools. This is the single seam the
// live-visibility track fills; it never changes the wire shape.
func activeStateSnapshot(progress *activeProgress, startedAt time.Time, now time.Time) (activeModelStateJSON, []runningToolJSON) {
	state := activeModelStateJSON{Phase: "waiting_first_token"}
	if !startedAt.IsZero() {
		state.ElapsedMS = now.Sub(startedAt).Milliseconds()
		if state.ElapsedMS < 0 {
			state.ElapsedMS = 0
		}
	}
	tools := []runningToolJSON{}
	if progress != nil {
		if progress.phase != "" {
			state.Phase = progress.phase
		}
		if progress.tokens > 0 {
			state.Tokens = progress.tokens
		}
		tools = progress.snapshot()
		if tools == nil {
			tools = []runningToolJSON{}
		}
	}
	return state, tools
}

// clone returns a deep copy of the progress snapshot, so a writer can mutate a
// private copy and publish it atomically: readers never see a partially
// updated map.
func (p *activeProgress) clone() *activeProgress {
	if p == nil {
		return &activeProgress{}
	}
	next := &activeProgress{phase: p.phase, tokens: p.tokens, plan: p.plan, steps: append([]planStepJSON(nil), p.steps...)}
	if len(p.tools) > 0 {
		next.tools = make(map[string]runningToolJSON, len(p.tools))
		for id, tool := range p.tools {
			next.tools[id] = tool
		}
		next.order = append([]string(nil), p.order...)
	}
	return next
}

// updateProgress publishes one immutable progress snapshot: the writer mutates
// a private copy and swaps it in with compare-and-swap, so a concurrent
// discovery read always sees a consistent snapshot.
func (lt *liveTurn) updateProgress(mutate func(*activeProgress)) {
	for {
		current := lt.progress.Load()
		next := current.clone()
		mutate(next)
		if lt.progress.CompareAndSwap(current, next) {
			return
		}
	}
}

// appendLiveOutput appends one live tool-output delta to the capped snapshot
// output and reports whether the visible text was truncated. The full stream
// stays on the tool's own SSE frames; this is only the discovery view.
func appendLiveOutput(current, delta string, truncated bool) (string, bool) {
	out := current + delta
	visible := false
	if len(out) > runningOutputCap {
		cut := runningOutputCap
		for cut > 0 && !utf8.ValidString(out[:cut]) {
			cut--
		}
		out = out[:cut] + "\n[output truncated]"
		visible = true
	}
	return out, truncated || visible
}
