package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/redact"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// PlanProgressToolName is the model's report on one step of the approved plan
// (v0.8.3). It is offered only once a plan is approved in this turn.
const PlanProgressToolName = "plan_progress"

const planProgressDescription = "Report the status of one step of the approved plan, by its number (1 is the first step). " +
	"Call it with in_progress when you start a step and with done, failed or skipped when it ends. " +
	"Konsolai marks step 1 in progress when the plan is approved."

var planProgressParameters = tools.WithDescription(`{"type":"object","properties":{` +
	`"step":{"type":"integer","minimum":1,"description":"the step number in the approved plan"},` +
	`"status":{"type":"string","enum":["in_progress","done","failed","skipped"]}},` +
	`"required":["step","status"]}`)

func planProgressSpec() llm.ToolSpec {
	return llm.ToolSpec{Type: "function", Function: llm.FunctionSpec{Name: PlanProgressToolName, Description: planProgressDescription, Parameters: planProgressParameters}}
}

type planProgressArgs struct {
	tools.Described
	Step   int    `json:"step"`
	Status string `json:"status"`
	// Agent and TaskID optionally name the agent task that did this step
	// (group 4 additive; old calls parse unchanged).
	Agent  string `json:"agent,omitempty"`
	TaskID string `json:"task_id,omitempty"`
}

func validStepStatus(status string) bool {
	switch status {
	case event.StepInProgress, event.StepDone, event.StepFailed, event.StepSkipped:
		return true
	}
	return false
}

// planProgressOffered reports whether this step may offer plan_progress: only
// after a plan with steps was approved in this turn.
func planProgressOffered(state *runState) bool {
	return state.planApprovedHere && len(state.planSteps) > 0
}

// startPlanProgress records the approved plan's steps and marks step 1 in
// progress for the pages that show the to-do panel.
func startPlanProgress(cfg Config, state *runState, action tools.Action) {
	state.planSteps = planStepsOf(action)
	state.planStatus = map[int]string{1: event.StepInProgress}
	if len(state.planSteps) > 0 && event.WantsLiveEvents(cfg.Sink) {
		cfg.Sink.Emit(event.PlanProgress{Step: 1, Status: event.StepInProgress})
	}
}

// runPlanProgress handles one plan_progress call: it checks the step and the
// status, records the call as a normal tool call and tells the live pages. It
// emits no tool row: the to-do panel is the call's only display. changed
// reports a new status for the step (a repeat or a rejected call is not
// progress, so a loop of reports still stalls).
func runPlanProgress(ctx context.Context, cfg Config, state *runState, rec Recorder, call llm.ToolCall) (msg llm.Message, changed bool) {
	args := json.RawMessage(call.Function.Arguments)
	started := time.Now()
	reply := func(content, decision string, isErr bool) llm.Message {
		tm := llm.Message{Role: llm.RoleTool, Content: content, ToolCallID: call.ID}
		_ = rec.Message(ctx, tm)
		_ = rec.Action(ctx, ActionRecord{Tool: PlanProgressToolName, Args: args, Kind: tools.ReadOnly, Decision: decision,
			IsError: isErr, Output: content, ToolCallID: call.ID, StartedAt: started, Duration: time.Since(started)})
		return tm
	}
	reject := func(reason string) llm.Message {
		emit(cfg, event.ToolRejected{ID: call.ID, Tool: PlanProgressToolName, Reason: reason, Args: shortArgSummary(call.Function.Arguments)})
		return reply("error: "+reason, "invalid", true)
	}
	if !planProgressOffered(state) {
		return reject("plan_progress is only available after a plan is approved"), false
	}
	var a planProgressArgs
	dec := json.NewDecoder(bytes.NewReader(args))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&a); err != nil {
		return reject("plan_progress needs a step number and a status"), false
	}
	status := strings.TrimSpace(a.Status)
	if !validStepStatus(status) {
		return reject("status must be in_progress, done, failed or skipped"), false
	}
	if a.Step < 1 || a.Step > len(state.planSteps) {
		return reject(fmt.Sprintf("unknown step %d; the plan has steps 1 to %d", a.Step, len(state.planSteps))), false
	}
	changed = state.planStatus[a.Step] != status
	if state.planStatus == nil {
		state.planStatus = map[int]string{}
	}
	state.planStatus[a.Step] = status
	note := redact.String(tools.CleanDescription(a.Description))
	if event.WantsLiveEvents(cfg.Sink) {
		cfg.Sink.Emit(event.PlanProgress{Step: a.Step, Status: status, Note: note,
			Agent: redact.String(strings.TrimSpace(a.Agent)), TaskID: redact.String(strings.TrimSpace(a.TaskID))})
	}
	done := fmt.Sprintf("step %d %s", a.Step, status)
	if a.TaskID != "" {
		done += " (task " + strings.TrimSpace(a.TaskID) + ")"
	}
	if a.Agent != "" {
		done += " (agent " + strings.TrimSpace(a.Agent) + ")"
	}
	return reply(done, "auto", false), changed
}
