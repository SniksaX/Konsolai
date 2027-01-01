package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/SniksaX/Konsolai/internal/apps"
	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/limits"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/redact"
	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/sandbox"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// start_app runs outside the sandbox and outlives the turn. The user is asked
// every time, and only the entries that end the apps with the process offer it.

const (
	appLater  = "The app has not started yet: it needs the changes, so it starts after the user kept them. Go on with the work, and call finish when it is done. Say nothing about the start there: Konsolai shows the user whether the app runs."
	appNo     = "The user does not want the app to be started. Do not ask again in this turn."
	appNobody = "The app was not started: nobody can answer here."
)

// startAppCall handles one start_app call and returns its recorded message.
// asked says that it was more than a repetition.
func (cfg Config) startAppCall(ctx context.Context, state *runState, st *Stats, rec Recorder, call llm.ToolCall, action *tools.StartAppAction) (tm llm.Message, asked bool, err error) {
	reply := func(text string) llm.Message {
		tm := llm.Message{Role: llm.RoleTool, Content: text, ToolCallID: call.ID}
		_ = rec.Message(context.WithoutCancel(ctx), tm)
		return tm
	}
	state.clarifyClosed = true
	if state.appRefused {
		return reply(appNo), false, nil
	}
	outside := false
	if cfg.RequirePlan {
		inPlan, _ := safety.MatchPlan(safety.Plan{Files: state.planFiles, Commands: state.planCmds, Text: state.planText}, action.PlanCommand())
		outside = !inPlan
	}
	if outside {
		st.OutsidePlan++
		if cfg.Approve == "in_plan" {
			const reason = "outside the plan"
			st.Rejects++
			emit(cfg, event.ToolRejected{ID: call.ID, Tool: call.Function.Name, Reason: reason})
			_ = rec.Action(ctx, ActionRecord{Tool: call.Function.Name, Args: json.RawMessage(call.Function.Arguments), Kind: tools.Mutating, Decision: "rejected", IsError: true, Output: reason, ToolCallID: call.ID})
			return reply("error: " + reason), false, nil
		}
	}
	if cfg.TryFirst && (cfg.Box.Waiting(ctx) > 0 || cfg.Unfinished != nil && cfg.Unfinished()) {
		asked = state.appArgs != call.Function.Arguments
		state.appArgs = call.Function.Arguments
		return reply(appLater), asked, nil
	}
	text, err := cfg.startApp(ctx, state, st, rec, call, action, outside)
	if err != nil {
		return tm, true, err
	}
	cfg.closePlan(ctx, state, action)
	return reply(text), true, nil
}

// startApp asks the user, starts the app and records it. text says what
// happened. err is only a stop of the turn.
func (cfg Config) startApp(ctx context.Context, state *runState, st *Stats, rec Recorder, call llm.ToolCall, action *tools.StartAppAction, outside bool) (text string, err error) {
	keepOn := context.WithoutCancel(ctx)
	row := ActionRecord{Tool: tools.StartAppName, Args: json.RawMessage(call.Function.Arguments), Kind: tools.Mutating, Decision: "approved", StartedAt: time.Now(), ToolCallID: call.ID}
	refused := func(text string) (string, error) {
		state.appRefused = true
		st.Rejects++
		row.Decision, row.IsError, row.Output = "rejected", true, text
		_ = rec.Action(keepOn, row)
		emit(cfg, event.ToolRejected{ID: call.ID, Tool: tools.StartAppName, Reason: approvalRefusedReason(""), Args: action.PlanCommand(), Refused: true})
		return text, nil
	}
	if cfg.Apps == nil || !cfg.canAsk() {
		return refused(appNobody)
	}
	// The question about all changes, or one about a single file, showed what a
	// try-first turn kept. Other work of this turn has not been asked about yet.
	if !cfg.TryFirst {
		for _, files := range []map[string]string{state.written, state.kept} {
			target, ok := writtenRunTarget(cfg.Guard, files, action.PlanCommand(), action.EffectiveCwd())
			if !ok {
				continue
			}
			from := time.Now()
			d, err := confirmRunWritten(cfg.Confirmer, "this runs a file written earlier in this turn: "+target, action.PlanCommand())
			cfg.asked.since(from)
			switch {
			case err != nil:
				return "", err
			case d == interaction.Quit:
				return "", ErrAborted
			case d != interaction.Approve && d != interaction.ApproveAll:
				return refused(appNo)
			}
			break
		}
	}
	root := cfg.Guard.Root()
	card := interaction.AppCard{Command: sandbox.Visible(strings.TrimSpace(action.PlanCommand())), Folder: action.Folder(), Port: action.Port()}
	if card.Folder != "." {
		card.Folder = sandbox.VisibleName(card.Folder)
	}
	replaces := ""
	if old, ok := cfg.Apps.Of(root); ok && old.State != apps.Ended {
		replaces, card.Replaces = old.ID, old.Command
	}
	q := interaction.StartAppQuestion(card)
	if outside {
		q.Title = "⚠ outside plan. " + q.Title
	}
	answer, err := cfg.ask(ctx, q)
	switch {
	case errors.Is(err, ErrNobodyToAsk):
		return refused(appNobody)
	case err != nil:
		return "", err
	case answer.Decision() == interaction.Quit:
		return "", ErrAborted
	case answer.Decision() != interaction.Approve:
		return refused(appNo)
	}

	emit(cfg, event.ToolStarted{ID: call.ID, Tool: tools.StartAppName, Summary: action.Summary(), OutsidePlan: outside, Notes: true,
		Mode: toolModeName(tools.Mutating), Args: toolTraceArgs(call), Description: tools.DescriptionOf(call.Function.Arguments)})
	state.printedBlock = true
	row.StartedAt, row.Place = time.Now(), interaction.PlaceHost
	app, err := cfg.Apps.Start(ctx, apps.Spec{SessionID: cfg.SessionID, Project: root, Folder: action.Folder(),
		Command: action.PlanCommand(), Port: action.Port(), Env: action.Env(), Replaces: replaces})
	row.Duration = time.Since(row.StartedAt)
	st.ToolTime += row.Duration
	state.work += row.Duration
	said := ""
	switch {
	case ctx.Err() != nil:
		row.IsError, row.Meta, row.Output = true, store.StoppedMeta, "the turn was stopped while the app started, so it was stopped too"
	case err != nil:
		row.IsError, row.Meta, row.Place = true, "not started", ""
		row.Output = "The app was not started: " + err.Error() + "."
		said = "the app was not started: " + err.Error()
		var room *limits.NoRoom
		if errors.As(err, &room) {
			row.Meta = limits.NotStartedMeta + "too little free memory"
			row.Output, said = "The app was not started. "+room.Model(), room.Error()
		}
	default:
		row.ExitCode, row.IsError = app.ExitCode, app.ExitCode != nil && *app.ExitCode != 0
		row.Meta, row.Output, said = appResult(app)
		if app.URL == "" {
			output, _, _ := cfg.Apps.Output(app.ID)
			if last := apps.LastLines(output); last != "" {
				row.Output += " Its last lines:\n" + last
				said += "\n" + strings.TrimSuffix(quoted(last), "\n")
			}
		}
	}
	_ = rec.Action(keepOn, row)
	reason := ""
	if row.IsError {
		reason = row.Meta
	}
	emit(cfg, event.ToolFinished{ID: call.ID, Name: tools.StartAppName, OK: !row.IsError, Meta: row.Meta, ExitCode: row.ExitCode, Error: reason, Duration: row.Duration, Place: row.Place})
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	cfg.say(said)
	state.acted = state.acted || !row.IsError
	return row.Output, nil
}

// appResult says how a start went: short, for the model and for the user.
func appResult(a apps.App) (meta, text, said string) {
	switch {
	case a.Stop != nil:
		meta = limits.StoppedMeta + limits.Size(a.Stop.At())
		return meta, a.Stop.Model() + " The app does not run.", a.StoppedText()
	case a.State == apps.Ended:
		meta = fmt.Sprintf("exit %d", *a.ExitCode)
		text = fmt.Sprintf("The app ended with exit code %d, so it does not run.", *a.ExitCode)
		return meta, text, fmt.Sprintf("the app ended with exit code %d", *a.ExitCode)
	case a.URL != "":
		return "running", "The app runs at " + a.URL + " until the user stops it or Konsolai ends.", "your app runs at " + a.URL + `; "/apps stop" ends it`
	}
	return "no answer yet", "The app was started, but no port has answered yet. Say exactly that, not that it runs. It goes on until the user stops it or Konsolai ends.", `your app was started, but no port has answered yet; "/apps stop" ends it`
}

// startNow starts an app without a call of the model. A system message tells the
// next turn, because the answer of this one may be there already.
func (cfg Config) startNow(ctx context.Context, state *runState, st *Stats, args string) error {
	rec := cfg.Recorder
	if rec == nil {
		rec = NopRecorder{}
	}
	note := func(text string) { _ = rec.Message(context.WithoutCancel(ctx), llm.AppNote(text)) }
	tool, ok := cfg.Tools.Get(tools.StartAppName)
	if !ok {
		return errors.New("agent: apps cannot be started here")
	}
	// The command is checked again: what it was checked against can have changed.
	prepared, err := tool.Prepare(args)
	if err != nil {
		why := strings.TrimPrefix(err.Error(), "tools: ")
		cfg.say("the app was not started: " + why)
		note("It was not started: " + why)
		return nil
	}
	call := llm.ToolCall{ID: fmt.Sprintf("app_%d", time.Now().UnixNano()), Type: "function", Function: llm.FunctionCall{Name: tools.StartAppName, Arguments: args}}
	text, err := cfg.startApp(ctx, state, st, rec, call, prepared.(*tools.StartAppAction), false)
	if errors.Is(err, ErrAborted) && ctx.Err() == nil {
		state.appRefused, text, err = true, appNo, nil // the work is over, so a stop at the question is a no
	}
	if err != nil {
		note("The user stopped the start, so it does not run.")
		return err
	}
	if state.appRefused && text == appNo {
		text = "The user did not want to start it."
	}
	note(text)
	return nil
}

// startKept starts the app that waited for the user's yes to the changes. It
// needs all of them; else one line says why nothing starts. stop is how the turn
// ended.
func (cfg Config) startKept(ctx context.Context, c *carry, stop error) error {
	args := c.state.appArgs
	if args == "" {
		return stop
	}
	why := ""
	switch {
	case c.byUser || ctx.Err() != nil || c.st.Outcome == "stopped":
		why = "the turn was stopped"
	case c.st.Outcome == "dropped":
		why = "the changes were not kept"
	case !c.whole:
		why = "not all of the changes were kept"
	}
	if why != "" {
		// Work that comes back can still be kept, and the app then starts.
		cfg.say("the app was not started, because " + why)
		if cfg.Recorder != nil {
			_ = cfg.Recorder.Message(context.WithoutCancel(ctx), llm.AppNote("It was not started, because "+why+"."))
		}
		return stop
	}
	c.state.appArgs = ""
	if c.unbuilt != "" {
		cfg.say("the build output in " + c.unbuilt + " was not kept; an app that serves it needs a build first")
	}
	if err := cfg.startNow(ctx, c.state, &c.st, args); err != nil {
		return err
	}
	return stop
}

// StartApp asks about the app of an earlier turn and starts it, without the
// model.
func StartApp(ctx context.Context, cfg Config, start tools.StartCommand) error {
	cfg.asked = &asked{}
	return cfg.startNow(ctx, newRunState(cfg), &Stats{}, tools.StartAppCall(start))
}

// offeredStart is the start command of finish when the button can use it.
func (cfg Config) offeredStart(start *tools.StartCommand) *tools.StartCommand {
	if start == nil || cfg.Tools == nil || redact.String(start.Command) != start.Command {
		return nil
	}
	tool, ok := cfg.Tools.Get(tools.StartAppName)
	if !ok {
		return nil
	}
	if own, ok := tool.(interface{ ForUser() tools.Tool }); ok {
		tool = own.ForUser()
	}
	if _, err := tool.Prepare(tools.StartAppCall(*start)); err != nil {
		return nil
	}
	return start
}
