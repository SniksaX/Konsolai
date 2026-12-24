package agent

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/sandbox"
	"github.com/SniksaX/Konsolai/internal/staging"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// QuestionAsker is the optional port for the questions of the sandbox. A
// frontend without it, and a run where nobody can answer, gets no question and
// the answer is no.
type QuestionAsker interface {
	AskQuestion(ctx context.Context, q interaction.Question) (interaction.Answer, error)
}

// ErrNobodyToAsk is what AskQuestion returns when no answer can come, such as
// in a one-shot run without a terminal.
var ErrNobodyToAsk = staging.ErrNobody

const nobodyToAsk = "It needs the user's yes, and nobody can answer here."

// ask puts a question that is never answered automatically. --yes does not
// answer it either: it stands for the plan, not for what leaves the sandbox.
func (cfg Config) ask(ctx context.Context, q interaction.Question) (interaction.Answer, error) {
	a, err := cfg.askPlain(ctx, q)
	if a.Cancelled {
		a = interaction.Answer{Choice: interaction.ChoiceReject}
	}
	return a, err
}

// askPlain is ask for a caller that tells a dismissed question from a no.
func (cfg Config) askPlain(ctx context.Context, q interaction.Question) (interaction.Answer, error) {
	asker, ok := cfg.Confirmer.(QuestionAsker)
	if !ok || cfg.Yes {
		return interaction.Answer{Choice: interaction.ChoiceReject}, nil
	}
	from := time.Now()
	a, err := asker.AskQuestion(ctx, q)
	cfg.asked.since(from)
	if ctx.Err() != nil {
		return a, ctx.Err()
	}
	return a, err
}

func (cfg Config) canAsk() bool {
	_, ok := cfg.Confirmer.(QuestionAsker)
	return ok && !cfg.Yes
}

// CanAsk reports whether somebody can answer a question of the sandbox. A
// frontend that can be without a user has a CanAnswer method.
func CanAsk(c Confirmer) bool {
	if _, ok := c.(QuestionAsker); !ok {
		return false
	}
	if a, ok := c.(interface{ CanAnswer() bool }); ok {
		return a.CanAnswer()
	}
	return true
}

// accessQuestion is what the user must agree to before the command runs.
func accessQuestion(action tools.Action) string {
	if a, ok := action.(interface{ AccessQuestion() string }); ok {
		return a.AccessQuestion()
	}
	return ""
}

// askAccess asks whether one command may have more than the sandbox gives.
// Without anyone to answer, the turn counts as refused and the reason names what
// the command needed.
func (cfg Config) askAccess(ctx context.Context, state *runState, action tools.Action, title string) (interaction.Decision, string, error) {
	refuse := func() (interaction.Decision, string, error) {
		state.refused = true
		return interaction.Reject, title + " " + nobodyToAsk, nil
	}
	if !cfg.canAsk() {
		return refuse()
	}
	command, _ := commandOf(action)
	question := title
	if dir := cfg.shownDir(action); dir != "" {
		question += " It runs in " + dir + "."
	}
	if note := safety.InstallNote(command); note != "" {
		question += " Also, " + note + "."
	}
	answer, err := cfg.ask(ctx, interaction.HostCommandQuestion(sandbox.VisibleName(question), sandbox.Visible(command)))
	if errors.Is(err, ErrNobodyToAsk) {
		return refuse()
	}
	if err != nil {
		return interaction.Cancelled, "", err
	}
	switch d := answer.Decision(); d {
	case interaction.Approve, interaction.Quit:
		return d, "", nil
	}
	return interaction.Reject, "", nil
}

// shownDir is the folder of a command when it is not the one the user started
// in.
func (cfg Config) shownDir(action tools.Action) string {
	dir := actionCwd(action, cfg.Guard)
	if cfg.Guard == nil || dir == "" || dir == cfg.Guard.Base() {
		return ""
	}
	if rel, err := filepath.Rel(cfg.Guard.Root(), dir); err == nil && filepath.IsLocal(rel) {
		if rel == "." {
			return "the project root"
		}
		return filepath.ToSlash(rel) + "/"
	}
	return dir
}

// boxAsker connects the box to this turn's questions and records.
func (cfg Config) boxAsker(ctx context.Context, rec Recorder) staging.Asker {
	a := staging.Asker{Record: func(c sandbox.Change) error { return rec.FileChange(ctx, changeOf(c)) }}
	if cfg.Yes {
		a.Silent = "--yes does not answer for it"
	}
	if !cfg.canAsk() {
		return a
	}
	a.Approve = func(title, detail string) (bool, error) {
		answer, err := cfg.ask(ctx, interaction.SensitiveWriteQuestion(title, detail))
		if err != nil {
			return false, err
		}
		switch answer.Decision() {
		case interaction.Quit:
			return false, ErrAborted
		case interaction.Approve, interaction.ApproveAll:
			// "all" counts for this file only: every held file is asked.
			return true, nil
		}
		return false, nil
	}
	a.Ask = func(q interaction.Question) (interaction.Answer, error) { return cfg.ask(ctx, q) }
	return a
}

func changeOf(c sandbox.Change) tools.FileChange {
	path := c.Path
	if c.Files > 0 {
		path += "/"
	}
	return tools.FileChange{Path: path, ExistedBefore: c.Existed, Before: c.Before, AfterHash: c.AfterHash, Diff: c.Diff}
}

// keepFromBox copies the planned files after a command. note goes to the
// model.
func (cfg Config) keepFromBox(ctx context.Context, rec Recorder, state *runState, action tools.Action) (kept []sandbox.Change, note string, err error) {
	boxed, ok := action.(interface{ Boxed() bool })
	if !ok || !boxed.Boxed() || action.Kind() == tools.ReadOnly {
		return nil, "", nil
	}
	return cfg.keepNow(ctx, rec, state)
}

// keepNow copies the planned files that wait in the sandbox.
func (cfg Config) keepNow(ctx context.Context, rec Recorder, state *runState) (kept []sandbox.Change, note string, err error) {
	kept, note, err = cfg.Box.Keep(ctx, cfg.boxAsker(ctx, rec))
	if len(kept) > 0 {
		clear(state.shellOK)
	}
	for _, c := range kept {
		if cfg.Guard != nil {
			state.kept[safety.ResolvePhysical(filepath.Join(cfg.Guard.Root(), c.Path))] = c.Path
		}
	}
	switch {
	case ctx.Err() != nil:
		return kept, note, ctx.Err()
	case errors.Is(err, ErrAborted):
		return kept, note, err
	case errors.Is(err, sandbox.ErrLayerGone):
		// The command's own result says so.
		err = nil
	case err != nil:
		note += "\nnot everything could be copied from the sandbox: " + err.Error()
		err = nil
	}
	return kept, note, err
}

// recordStopped reports a command whose turn ends at a question about its
// files.
func (cfg Config) recordStopped(ctx context.Context, rec Recorder, call llm.ToolCall, args json.RawMessage, kind tools.ActionKind, decision string, r tools.Result, start time.Time, kept []sandbox.Change) {
	ctx = context.WithoutCancel(ctx)
	took := time.Since(start)
	_ = rec.Action(ctx, ActionRecord{Tool: call.Function.Name, Args: args, Kind: kind, Decision: decision, IsError: r.IsError, Meta: r.Meta,
		Duration: took, StartedAt: start, ToolCallID: call.ID, ExitCode: r.ExitCode, Output: r.Output})
	emit(cfg, event.ToolFinished{ID: call.ID, Name: call.Function.Name, OK: !r.IsError, Meta: r.Meta, ExitCode: r.ExitCode, Duration: took})
	for _, c := range kept {
		cfg.emitFileChanged(changeOf(c))
	}
}

// approveBoxPlan names the planned files and copies those that earlier commands
// already changed. note goes to the model with the answer to the plan.
func (cfg Config) approveBoxPlan(ctx context.Context, rec Recorder, state *runState) (note string, err error) {
	if cfg.Box.Off() {
		return "", nil
	}
	cfg.Box.SetPlan(state.planFiles)
	kept, note, err := cfg.keepNow(ctx, rec, state)
	for _, c := range kept {
		cfg.emitFileChanged(changeOf(c))
	}
	return note, err
}

func offline(action tools.Action) bool {
	a, ok := action.(interface{ Offline() bool })
	return ok && a.Offline()
}

// syncBox shows the sandbox a file that another tool wrote.
func (cfg Config) syncBox(rel string) {
	if !cfg.Box.Off() && filepath.IsLocal(rel) {
		_ = cfg.Box.Sync(rel)
	}
}

// projectPath turns the path a tool was given into one below the project root,
// as undo and the changes of the sandbox have it. A path outside the project
// becomes absolute.
func projectPath(guard *safety.Guard, path string) string {
	if guard == nil {
		return path
	}
	abs, err := guard.ResolvePath(path)
	if err != nil {
		return path
	}
	rel, err := filepath.Rel(guard.Root(), abs)
	if err != nil || !filepath.IsLocal(rel) {
		return abs
	}
	return filepath.ToSlash(rel)
}

// SettleBox ends the turn's use of the sandbox after Run: one question about
// the files outside the plan, then one short list of what was not kept. A
// stopped turn asks nothing and keeps nothing more.
func SettleBox(ctx context.Context, cfg Config, stopped bool) error {
	if cfg.TryFirst {
		// Run asked already. What is left are git settings of a git command.
		if list := cfg.Box.Summary(); list != "" {
			sinkWarnLine(cfg, list)
		}
		return nil
	}
	if cfg.Box.Off() {
		return nil
	}
	rec := cfg.Recorder
	if rec == nil {
		rec = NopRecorder{}
	}
	settle, end := ctx, staging.Normal
	a := cfg.boxAsker(ctx, rec)
	switch {
	case stopped || ctx.Err() != nil:
		settle, end = context.WithoutCancel(ctx), staging.Stopped
		a.Ask, a.Approve = nil, nil
	case cfg.Yes:
		end = staging.Auto
	}
	kept, err := cfg.Box.Settle(settle, a, end)
	for _, c := range kept {
		cfg.emitFileChanged(changeOf(c))
	}
	if ctx.Err() == nil && err != nil && !errors.Is(err, ErrAborted) {
		sinkWarnLine(cfg, "not everything could be copied from the sandbox: "+err.Error())
		err = nil
	}
	if list := cfg.Box.Summary(); list != "" {
		sinkWarnLine(cfg, list)
	}
	if err == nil && end != staging.Stopped && cfg.Box.HeldBack() {
		err = ErrRefused
	}
	return err
}
