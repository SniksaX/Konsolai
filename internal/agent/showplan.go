package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/redact"
	"github.com/SniksaX/Konsolai/internal/sandbox"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// ShowPlanToolName is the one question about the direction that an Auto turn
// may ask before its first change.
const ShowPlanToolName = "show_plan"

const (
	// maxPlans is how many plans one turn may show, the first one included.
	maxPlans = 3
	// maxPlanCalls is how many requests may offer nothing but show_plan.
	maxPlanCalls = 2
	minPlanSteps = 2
	maxPlanSteps = 6
)

// showPlanRule tells the model when a plan is worth a question.
const showPlanRule = "Call show_plan once, before your first change, when the user has to choose something (framework, database, design), when the job deletes or moves many files or changes stored data, when you expect more than about 10 changed files, or when the user asks for a plan. Otherwise start at once."

const showPlanDescription = "Show the user in a few lines what you will build and with what, and ask whether to build it like this. " +
	"It is about the direction only: a yes allows no file, no command and no network, and nothing is changed yet. It is only offered before your first change."

var showPlanParameters = tools.WithDescription(`{"type":"object","properties":{` +
	`"title":{"type":"string","description":"what will be built, a few words"},` +
	`"steps":{"type":"array","minItems":2,"maxItems":6,"items":{"type":"object","properties":{` +
	`"what":{"type":"string","description":"what the user gets, a few words"},` +
	`"how":{"type":"string","description":"with what, a few words"}},"required":["what","how"]}},` +
	`"why":{"type":"string","description":"why it is done like this, one sentence"},` +
	`"needs_network":{"type":"boolean","description":"whether the work needs the network, for example to install packages"}},` +
	`"required":["title","steps","why","needs_network"]}`)

func showPlanSpec() llm.ToolSpec {
	return llm.ToolSpec{Type: "function", Function: llm.FunctionSpec{Name: ShowPlanToolName, Description: showPlanDescription, Parameters: showPlanParameters}}
}

// Replies of the tool, and the notes around it.
const (
	planAgreed = "The user agrees with this direction, and with nothing else: it allows no file, no command and no network. " +
		"Go on now in the sandbox copy of the project. A command with network still asks, and the user decides about all changes at the end."
	planStopped  = "The user stopped the turn at this plan. Nothing was started, and nothing has changed."
	planNoAnswer = "Nobody can answer now. Go on without a plan."
	planTooLate  = "show_plan is only for the time before the first change, and only until the user agreed with a plan; go on with the work"
	planUsedUp   = "the user has seen enough plans in this turn; go on with what he said"
	planNotNow   = "not executed: the user wants the plan changed first"
	planFirstOne = "not executed: show_plan must be called first"
	planNudge    = "This is a new project, so the user decides about the direction first. Call show_plan now, and nothing else."
	planGoOn     = "Go on without a plan: start the work now."
)

// errPlanStopped ends a turn that the user stopped at a plan. Nothing waits, so
// there is no question about it.
var errPlanStopped = fmt.Errorf("agent: stopped at the plan: %w", context.Canceled)

// AutoPrompt adds to the prompt of a try-first turn when to show a plan.
func AutoPrompt(tryFirst string) string {
	return strings.Replace(tryFirst, "  2. Start. There is no plan to approve.", "  2. Start, or call show_plan first when the rule below says so.", 1) +
		"\n" + showPlanRule
}

// showPlanOffered reports whether the model may show a plan now.
func (cfg Config) showPlanOffered(state *runState) bool {
	return cfg.Auto && cfg.TryFirst && cfg.canAsk() && !state.planClosed && state.plans < maxPlans
}

// showPlanForced reports whether the next request offers nothing but show_plan.
func (cfg Config) showPlanForced(state *runState) bool {
	return cfg.NewProject && state.plans == 0 && state.planCalls < maxPlanCalls && cfg.showPlanOffered(state)
}

// closePlan ends show_plan once a call may have changed something. A command
// that only read or tested in the sandbox left nothing there.
func (cfg Config) closePlan(ctx context.Context, state *runState, action tools.Action) {
	if cfg.Auto && !state.planClosed && (!cfg.waits(action) || cfg.Box.Waiting(ctx) > 0) {
		state.planClosed = true
	}
}

type showPlanArgs struct {
	tools.Described
	Title        string                 `json:"title"`
	Steps        []interaction.PlanStep `json:"steps"`
	Why          string                 `json:"why"`
	NeedsNetwork bool                   `json:"needs_network"`
}

// planCard reads the arguments of a call.
func planCard(args json.RawMessage) (card interaction.PlanCard, err error) {
	var a showPlanArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return card, errors.New(argumentError(showPlanSpec(), string(args), err))
	}
	clean := func(s string) string { return sandbox.VisibleName(strings.Join(strings.Fields(s), " ")) }
	card = interaction.PlanCard{Title: clean(a.Title), Why: clean(a.Why), NeedsNetwork: a.NeedsNetwork}
	for _, s := range a.Steps {
		if s.What = clean(s.What); s.What != "" {
			card.Steps = append(card.Steps, interaction.PlanStep{What: s.What, How: clean(s.How)})
		}
	}
	if card.Title == "" || len(card.Steps) < minPlanSteps || len(card.Steps) > maxPlanSteps {
		return card, fmt.Errorf("show_plan needs a title and %d to %d steps, each with what and how", minPlanSteps, maxPlanSteps)
	}
	return card, nil
}

// runShowPlan handles one show_plan call and returns the tool message, which is
// recorded already. changed says that the user wants another plan. A stop is
// errPlanStopped, also with its message.
func (cfg Config) runShowPlan(ctx context.Context, state *runState, st *Stats, rec Recorder, call llm.ToolCall, because string) (tm llm.Message, changed bool, err error) {
	args := json.RawMessage(call.Function.Arguments)
	started := time.Now()
	keepOn := context.WithoutCancel(ctx) // a stop is recorded too
	reply := func(content, decision string, isErr bool) llm.Message {
		tm := llm.Message{Role: llm.RoleTool, Content: content, ToolCallID: call.ID}
		_ = rec.Message(keepOn, tm)
		_ = rec.Action(keepOn, ActionRecord{Tool: ShowPlanToolName, Args: args, Kind: tools.ReadOnly, Decision: decision,
			IsError: isErr, Output: content, ToolCallID: call.ID, StartedAt: started, Duration: time.Since(started)})
		return tm
	}
	reject := func(reason string) (llm.Message, bool, error) {
		emit(cfg, event.ToolRejected{ID: call.ID, Tool: ShowPlanToolName, Reason: reason, Args: shortArgSummary(call.Function.Arguments)})
		st.Rejects++
		return reply("error: "+reason, "invalid", true), false, nil
	}
	if !cfg.showPlanOffered(state) {
		if state.plans >= maxPlans && !state.planClosed {
			return reject(planUsedUp)
		}
		return reject(planTooLate)
	}
	card, err := planCard(args)
	if err != nil {
		return reject(err.Error())
	}
	card.Because = because
	state.plans++
	state.clarifyClosed = true
	st.Plans = state.plans
	emit(cfg, event.ToolStarted{ID: call.ID, Tool: ShowPlanToolName, Summary: card.Title, Mode: toolModeName(tools.ReadOnly),
		Args: toolTraceArgs(call), Description: tools.DescriptionOf(call.Function.Arguments)})
	finish := func(ok bool, meta string) {
		emit(cfg, event.ToolFinished{ID: call.ID, Name: ShowPlanToolName, OK: ok, Meta: meta, Duration: time.Since(started)})
	}
	q := interaction.ShowPlanQuestion(card)
	ans, err := cfg.askPlain(ctx, q)
	if err != nil && ctx.Err() == nil && !errors.Is(err, context.Canceled) {
		state.planClosed = true
		tm = reply(planNoAnswer, "auto", false)
		finish(true, "nobody can answer")
		return tm, false, nil
	}
	text, bad := q.ValidateText(ans.Choice, ans.Text)
	switch {
	case err != nil || ans.Cancelled:
	case ans.Choice == interaction.ChoiceApprove:
		state.planClosed, st.Plan = true, "approved"
		tm = reply(planAgreed, "approved", false)
		finish(true, "approved")
		return tm, false, nil
	case ans.Choice == interaction.ChoiceChange && bad == nil:
		st.Plan = "changed"
		next := "You can show one new plan with show_plan, or start when it is clear what he wants."
		if state.plans >= maxPlans {
			next = "Do not show another plan: start the work with this."
		}
		tm = reply("The user wants something changed, and nothing has been started yet. "+next+" He says: "+text, "rejected", false)
		finish(true, "changed: "+redact.String(text))
		return tm, true, nil
	}
	st.Plan, st.Outcome = "stopped", "stopped"
	tm = reply(planStopped, "rejected", false)
	finish(false, "stopped")
	return tm, false, errPlanStopped
}

// planAgain shows the plan of the turn before, without a request to the model.
func (cfg Config) planAgain(ctx context.Context, state *runState, st *Stats, rec Recorder, msgs []llm.Message) ([]llm.Message, error) {
	call := llm.ToolCall{ID: fmt.Sprintf("plan_%d", time.Now().UnixNano()), Type: "function",
		Function: llm.FunctionCall{Name: ShowPlanToolName, Arguments: cfg.PlanAgain}}
	m := llm.Message{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{call}}
	_ = rec.Message(ctx, m)
	tm, _, err := cfg.runShowPlan(ctx, state, st, rec, call, interaction.BecausePlanBefore)
	return append(msgs, m, tm), err
}

// StoppedPlan returns the arguments of the plan at which the user stopped the
// last turn of msgs, for Config.PlanAgain.
func StoppedPlan(msgs []llm.Message) (args string, ok bool) {
	id := ""
	for i := len(msgs) - 1; i >= 0; i-- {
		switch m := msgs[i]; m.Role {
		case llm.RoleUser:
			return "", false
		case llm.RoleTool:
			if m.Content == planStopped {
				id = m.ToolCallID
			}
		case llm.RoleAssistant:
			for _, c := range m.ToolCalls {
				if id != "" && c.ID == id && c.Function.Name == ShowPlanToolName {
					return c.Function.Arguments, true
				}
			}
			return "", false
		}
	}
	return "", false
}

// StoppedAtPlan is a short history of a turn that ended like that, for a
// frontend that keeps none.
func StoppedAtPlan(request, args string) []llm.Message {
	return []llm.Message{
		{Role: llm.RoleUser, Content: request},
		{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{{ID: "plan_before", Type: "function",
			Function: llm.FunctionCall{Name: ShowPlanToolName, Arguments: args}}}},
		{Role: llm.RoleTool, Content: planStopped, ToolCallID: "plan_before"},
	}
}

// AgreedPlan reports a yes to a plan in the last turn of msgs.
func AgreedPlan(msgs []llm.Message) bool {
	for i := len(msgs) - 1; i >= 0 && msgs[i].Role != llm.RoleUser; i-- {
		if msgs[i].Role == llm.RoleTool && msgs[i].Content == planAgreed {
			return true
		}
	}
	return false
}
