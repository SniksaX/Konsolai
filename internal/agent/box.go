package agent

import (
	"context"
	"errors"
	"path/filepath"

	"github.com/SniksaX/Konsolai/internal/interaction"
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
var ErrNobodyToAsk = errors.New("agent: nobody can answer")

const nobodyToAsk = "it needs the user's yes, and nobody can answer here"

// ask puts a question that is never answered automatically. --yes does not
// answer it either: it stands for the plan, not for what leaves the sandbox.
func (cfg Config) ask(ctx context.Context, q interaction.Question) (interaction.Answer, error) {
	asker, ok := cfg.Confirmer.(QuestionAsker)
	if !ok || cfg.Yes {
		return interaction.Answer{Choice: interaction.ChoiceReject}, nil
	}
	a, err := asker.AskQuestion(ctx, q)
	if ctx.Err() != nil {
		return a, ctx.Err()
	}
	if a.Cancelled {
		a = interaction.Answer{Choice: interaction.ChoiceReject}
	}
	return a, err
}

func (cfg Config) canAsk() bool {
	_, ok := cfg.Confirmer.(QuestionAsker)
	return ok && !cfg.Yes
}

// accessQuestion is what the user must agree to before the command runs.
func accessQuestion(action tools.Action) string {
	if a, ok := action.(interface{ AccessQuestion() string }); ok {
		return a.AccessQuestion()
	}
	return ""
}

// askAccess asks whether one command may have more than the sandbox gives.
func (cfg Config) askAccess(ctx context.Context, action tools.Action, title string) (interaction.Decision, string, error) {
	if !cfg.canAsk() {
		return interaction.Reject, nobodyToAsk, nil
	}
	command, _ := commandOf(action)
	if note := safety.InstallNote(command); note != "" {
		title += " Also, " + note + "."
	}
	answer, err := cfg.ask(ctx, interaction.HostCommandQuestion(title, command))
	if errors.Is(err, ErrNobodyToAsk) {
		return interaction.Reject, nobodyToAsk, nil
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

// boxAsker connects the box to this turn's questions and records.
func (cfg Config) boxAsker(ctx context.Context, rec Recorder) staging.Asker {
	a := staging.Asker{Record: func(c sandbox.Change) error { return rec.FileChange(ctx, changeOf(c)) }}
	if !cfg.canAsk() {
		return a
	}
	a.Approve = func(title, detail string) (bool, error) {
		answer, err := cfg.ask(ctx, interaction.SensitiveWriteQuestion(title, detail))
		if errors.Is(err, ErrNobodyToAsk) {
			return false, nil
		}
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
	a.Ask = func(q interaction.Question) (interaction.Answer, error) {
		answer, err := cfg.ask(ctx, q)
		if errors.Is(err, ErrNobodyToAsk) {
			return interaction.Answer{Choice: interaction.ChoiceReject}, nil
		}
		return answer, err
	}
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
	if cfg.Yes && cfg.Box.HeldBack() {
		state.refused = true
	}
	return kept, note, err
}

func (cfg Config) setBoxPlan(files []string) { cfg.Box.SetPlan(files) }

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
// stays as it is.
func projectPath(guard *safety.Guard, path string) string {
	if guard == nil {
		return path
	}
	abs := filepath.FromSlash(path)
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(guard.Base(), abs)
	}
	rel, err := filepath.Rel(guard.Root(), safety.ResolvePhysical(abs))
	if err != nil || !filepath.IsLocal(rel) {
		return path
	}
	return filepath.ToSlash(rel)
}

// SettleBox ends the turn's use of the sandbox after Run: one question about
// the files outside the plan, then one short list of what was not kept. A
// stopped turn asks nothing and keeps nothing more.
func SettleBox(ctx context.Context, cfg Config, stopped bool) error {
	if cfg.Box.Off() {
		return nil
	}
	rec := cfg.Recorder
	if rec == nil {
		rec = NopRecorder{}
	}
	settle := ctx
	a := cfg.boxAsker(ctx, rec)
	if stopped || ctx.Err() != nil {
		settle = context.WithoutCancel(ctx)
		a.Ask, a.Approve = nil, nil
	}
	kept, err := cfg.Box.Settle(settle, a, cfg.Yes && !stopped)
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
	if err == nil && !stopped && cfg.Yes && cfg.Box.HeldBack() {
		err = ErrRefused
	}
	return err
}
