package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/redact"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// ClarifyToolName is the model's one clarifying question of an act or build
// turn, offered before the plan is proposed.
const ClarifyToolName = "ask_clarification"

// clarifyDescription tells the model when the question is worth the user's time.
const clarifyDescription = "Ask the user ONE clarifying question with exactly 3 options before proposing the plan. " +
	"Ask only when the request has several plausible readings and a wrong guess would cost real work. " +
	"Never ask in answer or lookup turns, never to confirm something that is already clear, and at most once per turn. " +
	"The user can also type another answer, skip (then proceed with your best guess and state the assumption on the first line of your answer) or cancel the turn."

var clarifyParameters = tools.WithDescription(`{"type":"object","properties":{` +
	`"question":{"type":"string","description":"the question, one sentence"},` +
	`"options":{"type":"array","items":{"type":"string"},"minItems":3,"maxItems":3,"description":"exactly 3 short, distinct readings"}},` +
	`"required":["question","options"]}`)

// clarifySpec is the tool schema sent to the model.
func clarifySpec() llm.ToolSpec {
	return llm.ToolSpec{Type: "function", Function: llm.FunctionSpec{Name: ClarifyToolName, Description: clarifyDescription, Parameters: clarifyParameters}}
}

// Replies of the tool.
const (
	clarifyAlreadyAsked = "already asked this turn, proceed"
	clarifyAfterPlan    = "ask_clarification is only available before the plan is proposed; proceed"
	clarifySkipped      = "The user skipped the question. Proceed with your best guess and state the assumption you made on the first line of your answer."
	// ClarifySkippedLine is the muted line shown when nobody can answer.
	ClarifySkippedLine = "question skipped (non-interactive): "
)

// ClarifyAnswer is the user's answer to the clarifying question: Option 1 to 3,
// Option 4 with Text (something else), or Skipped. NonInteractive reports that
// nobody could answer, which the agent handles as a skip.
type ClarifyAnswer struct {
	Option         int
	Text           string
	Skipped        bool
	NonInteractive bool
}

// Clarifier is the optional Confirmer add-on that asks the clarifying
// question. A frontend that cannot ask (one-shot CLI, piped stdin) either does
// not implement it or answers NonInteractive. Cancel returns context.Canceled
// and ends the turn like Stop.
type Clarifier interface {
	AskClarification(question string, options []string) (ClarifyAnswer, error)
}

// AskClarificationVia asks the Clarify question through a neutral interactor
// and maps the answer. Every frontend uses it, so the mapping is one place.
func AskClarificationVia(ctx context.Context, ask interaction.Interactor, question string, options []string) (ClarifyAnswer, error) {
	if ask == nil {
		return ClarifyAnswer{NonInteractive: true}, nil
	}
	ans, err := ask.Ask(ctx, interaction.ClarifyQuestion(question, options))
	if err != nil {
		return ClarifyAnswer{}, err
	}
	return ClarifyFromAnswer(ans)
}

// ClarifyFromAnswer maps a neutral answer onto the clarifying answer. A
// cancelled prompt is context.Canceled, which ends the turn like Stop.
func ClarifyFromAnswer(ans interaction.Answer) (ClarifyAnswer, error) {
	if ans.Cancelled {
		return ClarifyAnswer{}, context.Canceled
	}
	switch ans.Choice {
	case interaction.ChoiceOption1:
		return ClarifyAnswer{Option: 1}, nil
	case interaction.ChoiceOption2:
		return ClarifyAnswer{Option: 2}, nil
	case interaction.ChoiceOption3:
		return ClarifyAnswer{Option: 3}, nil
	case interaction.ChoiceOption4:
		text := strings.TrimSpace(ans.Text)
		if text == "" {
			return ClarifyAnswer{Skipped: true}, nil
		}
		return ClarifyAnswer{Option: 4, Text: text}, nil
	default:
		return ClarifyAnswer{Skipped: true}, nil
	}
}

// clarifyArgs are the tool's arguments.
type clarifyArgs struct {
	tools.Described
	Question string   `json:"question"`
	Options  []string `json:"options"`
}

func (a clarifyArgs) valid() bool {
	if strings.TrimSpace(a.Question) == "" || len(a.Options) != 3 {
		return false
	}
	for _, o := range a.Options {
		if strings.TrimSpace(o) == "" {
			return false
		}
	}
	return true
}

// clarifyOffered reports whether this step may offer ask_clarification: only
// when the turn allows it and no plan was proposed yet.
func clarifyOffered(cfg Config, state *runState) bool {
	return cfg.Clarify && !state.clarifyClosed && !state.planApproved
}

// runClarify handles one ask_clarification call: it asks the user (or skips
// when nobody can answer), records the question and the answer as a normal
// tool call and returns the tool message. A cancel returns context.Canceled.
func runClarify(ctx context.Context, cfg Config, state *runState, rec Recorder, call llm.ToolCall) (llm.Message, error) {
	args := json.RawMessage(call.Function.Arguments)
	reply := func(content, decision string, isErr bool, started time.Time) llm.Message {
		tm := llm.Message{Role: llm.RoleTool, Content: content, ToolCallID: call.ID}
		_ = rec.Message(ctx, tm)
		_ = rec.Action(ctx, ActionRecord{Tool: ClarifyToolName, Args: args, Kind: tools.ReadOnly, Decision: decision,
			IsError: isErr, Output: content, ToolCallID: call.ID, StartedAt: started, Duration: time.Since(started)})
		return tm
	}
	reject := func(reason string) llm.Message {
		emit(cfg, event.ToolRejected{ID: call.ID, Tool: ClarifyToolName, Reason: reason, Args: shortArgSummary(call.Function.Arguments)})
		return reply("error: "+reason, "invalid", true, time.Now())
	}
	if !clarifyOffered(cfg, state) {
		return reject(clarifyAfterPlan), nil
	}
	if state.clarified {
		return reject(clarifyAlreadyAsked), nil
	}
	var a clarifyArgs
	if err := json.Unmarshal(args, &a); err != nil || !a.valid() {
		return reject("ask_clarification needs a question and exactly 3 non-empty options"), nil
	}
	state.clarified = true
	a.Description = tools.CleanDescription(a.Description)
	question := strings.TrimSpace(a.Question)
	options := make([]string, 3)
	for i, o := range a.Options {
		options[i] = strings.TrimSpace(o)
	}
	started := time.Now()
	emit(cfg, event.ToolStarted{ID: call.ID, Tool: ClarifyToolName, Summary: question, Mode: toolModeName(tools.ReadOnly), Args: toolTraceArgs(call),
		Description: a.Description})
	var ans ClarifyAnswer
	if c, ok := cfg.Confirmer.(Clarifier); ok {
		var err error
		ans, err = c.AskClarification(question, options)
		if err != nil {
			reply("cancelled by the user", "rejected", true, started)
			emit(cfg, event.ToolFinished{ID: call.ID, Name: ClarifyToolName, OK: false, Meta: "cancelled", Duration: time.Since(started)})
			return llm.Message{}, context.Canceled
		}
	} else {
		ans = ClarifyAnswer{NonInteractive: true}
	}
	var content, meta string
	switch {
	case ans.NonInteractive:
		if cfg.Sink != nil {
			cfg.Sink.Emit(event.Notice{Level: event.LevelMuted, Text: ClarifySkippedLine + question})
		}
		content, meta = clarifySkipped, "skipped (non-interactive)"
	case ans.Skipped:
		content, meta = clarifySkipped, "skipped"
	case ans.Option >= 1 && ans.Option <= 3:
		content = fmt.Sprintf("The user chose option %d: %s", ans.Option, options[ans.Option-1])
		meta = fmt.Sprintf("option %d: %s", ans.Option, options[ans.Option-1])
	case ans.Option == 4:
		content = "The user answered: " + ans.Text
		meta = "something else: " + redact.String(ans.Text)
	default:
		content, meta = clarifySkipped, "skipped"
	}
	decision := "approved"
	if ans.NonInteractive || ans.Skipped {
		decision = "auto"
	}
	tm := reply(content, decision, false, started)
	emit(cfg, event.ToolFinished{ID: call.ID, Name: ClarifyToolName, OK: true, Meta: meta, Duration: time.Since(started)})
	return tm, nil
}
