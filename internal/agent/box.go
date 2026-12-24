package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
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
	q := interaction.HostCommandQuestion(sandbox.VisibleName(question), sandbox.Visible(command))
	if l, ok := action.(interface{ Lending() tools.Lending }); ok {
		q.Detail, q.Diff = lendingText(command, l.Lending())
	}
	answer, err := cfg.ask(ctx, q)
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

// lendingText is the detail and the diff of the question about a command with
// network while files wait in the sandbox. It shows the real text, so it goes to
// the user only. Without waiting files it is the command alone. One with several
// lines is still marked, so that it cannot imitate such a question.
func lendingText(command string, l tools.Lending) (detail, diff string) {
	if len(l.Files)+len(l.Packages)+len(l.Unseen)+len(l.Downloads) == 0 && !strings.Contains(strings.TrimSpace(command), "\n") {
		return sandbox.Visible(command), ""
	}
	var b, scripts, diffs strings.Builder
	if len(l.Files)+len(l.Packages) > 0 {
		b.WriteString("Gets these files as they wait in the sandbox:\n")
	}
	for _, f := range l.Packages {
		b.WriteString("  packages " + sandbox.ShownName(f.Path+"/") + "  " + files(f.Files))
		if f.Deleted > 0 {
			fmt.Fprintf(&b, ", %d deleted", f.Deleted)
		}
		b.WriteString("  (not shown: commands with network that you allowed left them like this; the command can run them)\n")
	}
	for _, f := range l.Files {
		plus, minus := diffCount(f.Diff)
		fmt.Fprintf(&b, "  %-8s %s  +%d -%d", changeKind(f.Change), sandbox.ShownName(f.Path), plus, minus)
		switch {
		case f.Hidden:
			b.WriteString("  (not shown: it is long, and a command with network that you allowed wrote it)")
		default:
			diffs.WriteString(withHeader(sandbox.Held{Change: f.Change}))
		}
		b.WriteString("\n")
		if f.Scripts != "" {
			fmt.Fprintf(&scripts, "  %s: %s\n", sandbox.ShownName(f.Path), sandbox.VisibleName(f.Scripts))
		}
	}
	if len(l.Unseen) > 0 {
		b.WriteString("Does not see these waiting changes, and cannot overwrite them:\n  " + unseenList(l.Unseen) + "\n")
	}
	if len(l.Downloads) > 0 {
		b.WriteString("Does not see these files of earlier downloads, and can replace them:\n  " + unseenList(l.Downloads) + "\n")
	}
	if scripts.Len() > 0 {
		b.WriteString("Can run with network:\n" + scripts.String())
	}
	// The command comes last and marked, so that no line of it can pass for one
	// of Konsolai.
	b.WriteString("Command:\n" + quoted(strings.TrimSpace(command)))
	return strings.TrimSuffix(b.String(), "\n"), diffs.String()
}

// unseenList names the waiting files that a command does not see. Installed
// packages, and folders when the list is long, are one entry with a count, so
// that thousands of files cannot hide the one that matters.
func unseenList(paths []string) string {
	const most = 30
	count := map[string]int{}
	var names []string
	for depth := 4; depth == 4 || depth > 0 && len(names) > most; depth-- {
		clear(count)
		names = nil
		for _, p := range paths {
			if dir := safety.ToolCache(p); dir != "" {
				p = dir + "/"
			} else if dir := safety.DependencyFolder(p); dir != "" {
				p = dir + "/"
			} else if parts := strings.Split(p, "/"); depth < 4 && len(parts) > depth {
				p = strings.Join(parts[:depth], "/") + "/"
			}
			if count[p]++; count[p] == 1 {
				names = append(names, p)
			}
		}
	}
	var list []string
	for i, n := range names {
		if i == most {
			return fmt.Sprintf("%s and %d more", strings.Join(list, ", "), len(names)-most)
		}
		text := sandbox.ShownName(n)
		if count[n] == 1 && strings.HasSuffix(n, "/") {
			text += " (1 file)"
		} else if strings.HasSuffix(n, "/") {
			text += fmt.Sprintf(" (%d files)", count[n])
		}
		list = append(list, text)
	}
	return strings.Join(list, ", ")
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
		return sandbox.ShownName(filepath.ToSlash(rel) + "/")
	}
	return sandbox.ShownName(dir)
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
		q := interaction.SensitiveWriteQuestion(title, detail)
		q.Plain = true
		answer, err := cfg.ask(ctx, q)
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
	if note := cfg.Box.StayNote(); note != "" {
		_ = rec.Message(context.WithoutCancel(ctx), llm.Outcome(note))
	}
	if err == nil && end != staging.Stopped && cfg.Box.HeldBack() {
		err = ErrRefused
	}
	return err
}

// prepareAgain prepares a command for a second run after a yes to the first. A
// command with network got files that wait in the sandbox, and its first run can
// have changed them or left new ones. changed says that the yes no longer covers
// it: other versions, or another waiting file that it needs.
func prepareAgain(tool tools.Tool, action tools.Action, args string) (again tools.Action, changed bool) {
	was, ok := action.(interface {
		AccessKey() string
		Ran() tools.ShellRun
		Boxed() bool
	})
	if !ok || !was.Boxed() || was.Ran().Place != tools.WithNetwork {
		return action, false
	}
	next, err := tool.Prepare(args)
	if err != nil {
		return nil, true
	}
	now, ok := next.(interface{ AccessKey() string })
	return next, !ok || now.AccessKey() != was.AccessKey()
}
