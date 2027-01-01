package ui

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/SniksaX/Konsolai/internal/interaction"
)

// InteractorOptions configures the terminal interactor. Zero values use the
// process streams and never auto-approve.
type InteractorOptions struct {
	// AutoApprove is evaluated per question, so /yes takes effect immediately.
	AutoApprove func() bool
	// Out receives the plan-style prompts (default os.Stdout).
	Out io.Writer
	// In is the stdin fallback for the line prompts (default os.Stdin).
	In io.Reader
	// Err receives the line prompts when no editor reader is installed
	// (default os.Stderr).
	Err io.Writer
	// LineReader overrides the installed prompt line reader (tests).
	LineReader PromptLineReader
}

// Interactor is the terminal implementation of interaction.Interactor. Plan
// prompts go through the historical *ui.Prompter so their bytes, key handling
// and approve-all memory are unchanged; the remote and private questions use
// the installed editor line reader, falling back to the historical stdin text.
type Interactor struct {
	mu   sync.Mutex
	pmu  sync.Mutex
	p    *Prompter
	in   *bufio.Reader
	opts InteractorOptions
	pol  *interaction.Policy
}

// NewInteractor returns the terminal interactor.
func NewInteractor(opts InteractorOptions) *Interactor { return &Interactor{opts: opts} }

// Reset clears the remembered approve-all answer. Commands use it per
// invocation to keep the historical per-command scope.
func (i *Interactor) Reset() {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.p != nil {
		i.p.approveAll = false
	}
	i.pmu.Lock()
	if i.pol != nil {
		i.pol.ResetAll()
	}
	i.pmu.Unlock()
}

// policy returns the shared interaction policy around the terminal transport.
// Approve-all memory, the never-auto rule and cancellation mapping live there.
func (i *Interactor) policy() *interaction.Policy {
	i.pmu.Lock()
	defer i.pmu.Unlock()
	if i.pol == nil {
		i.pol = interaction.NewPolicy(i.autoApprove, terminalTransport{i: i})
	}
	return i.pol
}

// terminalTransport only renders the question and reads one raw answer.
type terminalTransport struct{ i *Interactor }

func (t terminalTransport) Ask(ctx context.Context, q interaction.Question) (interaction.Answer, error) {
	return t.i.askRaw(ctx, q)
}

func (i *Interactor) autoApprove() bool {
	return i.opts.AutoApprove != nil && i.opts.AutoApprove()
}

func (i *Interactor) prompter() *Prompter {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.p == nil {
		i.p = &Prompter{out: i.opts.Out}
	}
	return i.p
}

// planAnswer converts a Prompter decision into a neutral answer.
func planAnswer(d Decision) interaction.Answer {
	switch d {
	case Approve:
		return interaction.Answer{Choice: interaction.ChoiceApprove}
	case ApproveAll:
		return interaction.Answer{Choice: interaction.ChoiceApproveAll}
	case Reject:
		return interaction.Answer{Choice: interaction.ChoiceReject}
	default:
		return interaction.Answer{Choice: interaction.ChoiceQuit}
	}
}

// Ask implements interaction.Interactor through the shared policy.
func (i *Interactor) Ask(ctx context.Context, q interaction.Question) (interaction.Answer, error) {
	return i.policy().Ask(ctx, q)
}

// askRaw renders one question and reads one raw answer. It never auto-approves
// and lets the policy map cancellation.
func (i *Interactor) askRaw(ctx context.Context, q interaction.Question) (interaction.Answer, error) {
	switch q.Kind {
	case interaction.SensitiveWrite, interaction.RunWrittenFile, interaction.HostCommand, interaction.StartApp:
		i.forgetTyped() // no setting answers these, and no old key either
	}
	if p := i.prompter(); Look() {
		p.about = &q
		defer func() { p.about = nil }()
	}
	switch q.Kind {
	case interaction.SensitiveWrite:
		p := i.prompter()
		d, _, err := p.ConfirmSensitive(q.Title, q.Detail)
		if err != nil {
			return interaction.Answer{}, err
		}
		return planAnswer(d), nil
	case interaction.RunWrittenFile:
		p := i.prompter()
		d, _, err := p.ConfirmRunWritten(q.Title, q.Detail)
		if err != nil {
			return interaction.Answer{}, err
		}
		return planAnswer(d), nil
	case interaction.PlanApproval, interaction.ConfirmAction, interaction.OutsidePlan, interaction.RunConfirm,
		interaction.SetConfirm, interaction.IndexConfirm, interaction.UndoConfirm:
		p := i.prompter()
		var d Decision
		var err error
		if q.Kind == interaction.OutsidePlan {
			d, _, err = p.ConfirmForced(q.Title, q.Detail)
		} else {
			d, _, err = p.Confirm(q.Title, q.Detail)
		}
		if err != nil {
			return interaction.Answer{}, err
		}
		return planAnswer(d), nil
	case interaction.RemoteConfirm:
		return i.askRemote(ctx, q)
	case interaction.MCPPrivate:
		return i.askMCPPrivate(ctx, q)
	case interaction.Clarify:
		return i.askClarify(ctx, q)
	case interaction.HostCommand:
		p := i.prompter()
		p.ShowDiff(q.Diff) // first, so that a long diff does not push the question away
		d, _, err := p.ConfirmHostCommand(q.Title, q.Detail)
		if err != nil {
			return interaction.Answer{}, err
		}
		return planAnswer(d), nil
	case interaction.StartApp:
		d, _, err := i.prompter().promptWith(q.Kind, q.Title, q.Detail, false)
		if err != nil {
			return interaction.Answer{}, err
		}
		return planAnswer(d), nil
	case interaction.KeepFiles, interaction.ShowPlan:
		return i.askKeepFiles(ctx, q)
	default:
		return interaction.Answer{}, fmt.Errorf("ui: interactor: unknown question kind %v", q.Kind)
	}
}

// promptLine runs one line prompt through the installed editor reader, or the
// historical stdin fallback, and writes the prompt text first.
func (i *Interactor) promptLine(ctx context.Context, prompt string) (string, error) {
	return i.promptLineTo(ctx, prompt, i.opts.Err)
}

func (i *Interactor) promptLineTo(ctx context.Context, prompt string, out io.Writer) (string, error) {
	if fn := i.lineReader(); fn != nil {
		return fn(ctx, prompt)
	}
	// A line prompt without an editor reads the historical stdin fallback. When
	// stdin cannot be a terminal (pipes, /dev/null) the answer cannot be read,
	// so do not print an unanswerable question: report EOF and let the caller
	// choose the non-interactive refusal.
	if i.opts.In == nil && !CanReadPromptAnswer() {
		return "", io.EOF
	}
	i.mu.Lock()
	if i.in == nil {
		in := i.opts.In
		if in == nil {
			in = os.Stdin
		}
		i.in = bufio.NewReader(in)
	}
	in := i.in
	i.mu.Unlock()
	if out == nil {
		out = os.Stderr
	}
	return readPromptLine(ctx, prompt, in, out)
}

func (i *Interactor) lineReader() PromptLineReader {
	if i.opts.LineReader != nil {
		return i.opts.LineReader
	}
	return PromptLineFromEditor()
}

// lineCancelled reports whether a line reader error is a cancellation.
func lineCancelled(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, io.EOF)
}

// newDetail is the detail of a question whose title does not hold it already,
// as the one about a model host does.
func newDetail(q interaction.Question) string {
	if strings.Contains(q.Title, q.Detail) {
		return ""
	}
	return q.Detail
}

func remoteLinePrompt(title string) string {
	return title + " [y/N]: "
}

// askRemote asks the remote-model question twice at most, then fails exactly
// like the historical prompt when no y/n answer arrives.
func (i *Interactor) askRemote(ctx context.Context, q interaction.Question) (interaction.Answer, error) {
	if Look() {
		yes, err := i.askYesNo(ctx, q, 2)
		if err == errNoAnswer {
			err = fmt.Errorf("config: remote confirmation needs y or n")
		}
		return yes, err
	}
	editor := i.lineReader() != nil
	if editor {
		PauseLive()
		defer ResumeLive()
	}
	for attempt := 0; attempt < 2; attempt++ {
		line, err := i.promptLine(ctx, remoteLinePrompt(strings.TrimSpace(q.Title+" "+newDetail(q))))
		if err != nil {
			return interaction.Answer{}, err
		}
		switch strings.ToLower(strings.TrimSpace(line)) {
		case "y", "yes":
			return interaction.Answer{Choice: interaction.ChoiceYes}, nil
		case "n", "no":
			return interaction.Answer{Choice: interaction.ChoiceNo}, nil
		}
	}
	return interaction.Answer{}, fmt.Errorf("config: remote confirmation needs y or n")
}

// askMCPPrivate asks once; anything but an explicit yes is no, matching the
// one-shot private-server prompt.
func (i *Interactor) askMCPPrivate(ctx context.Context, q interaction.Question) (interaction.Answer, error) {
	if Look() {
		yes, err := i.askYesNo(ctx, q, 1)
		if err == errNoAnswer {
			return interaction.Answer{Choice: interaction.ChoiceNo}, nil
		}
		return yes, err
	}
	editor := i.lineReader() != nil
	if editor {
		PauseLive()
		defer ResumeLive()
	}
	line, err := i.promptLine(ctx, remoteLinePrompt(q.Title))
	if err != nil {
		return interaction.Answer{}, err
	}
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes":
		return interaction.Answer{Choice: interaction.ChoiceYes}, nil
	}
	return interaction.Answer{Choice: interaction.ChoiceNo}, nil
}

// ClarifyBlock is the terminal rendering of the clarifying question: the
// question, options 1 to 3, option 4 "something else", then skip and cancel.
func ClarifyBlock(q interaction.Question) string {
	var b strings.Builder
	if q.Detail != "" {
		b.WriteString(q.Detail + "\n\n")
	}
	b.WriteString("? " + q.Title + "\n")
	for n, opt := range q.Options {
		fmt.Fprintf(&b, "  %d) %s\n", n+1, opt)
	}
	b.WriteString("  4) something else\n")
	b.WriteString("  [s]kip  [c]ancel\n")
	return b.String()
}

// clarifyChoicePrompt and clarifyTextPrompt are the two line prompts.
const (
	clarifyChoicePrompt = "choice [1-4/s/c]: "
	clarifyTextPrompt   = "your answer: "
)

// askClarify asks the clarifying question: keys 1 to 4, s and c. Option 4 reads
// one line of free text; an empty text asks again. Three unreadable answers
// skip the question; c cancels the turn like Stop.
func (i *Interactor) askClarify(ctx context.Context, q interaction.Question) (interaction.Answer, error) {
	if Look() {
		return i.lookClarify(ctx, q)
	}
	editor := i.lineReader() != nil
	if editor {
		PauseLive()
		defer ResumeLive()
	}
	out := i.opts.Err
	if out == nil {
		out = os.Stderr
	}
	fmt.Fprint(out, ClarifyBlock(q))
	for attempt := 0; attempt < 3; attempt++ {
		line, err := i.promptLine(ctx, clarifyChoicePrompt)
		if err != nil {
			return interaction.Answer{}, err
		}
		switch strings.ToLower(strings.TrimSpace(line)) {
		case "1":
			return interaction.Answer{Choice: interaction.ChoiceOption1}, nil
		case "2":
			return interaction.Answer{Choice: interaction.ChoiceOption2}, nil
		case "3":
			return interaction.Answer{Choice: interaction.ChoiceOption3}, nil
		case "s", "skip":
			return interaction.Answer{Choice: interaction.ChoiceSkip}, nil
		case "c", "cancel":
			return interaction.Answer{Cancelled: true}, nil
		case "4":
			for tries := 0; tries < 3; tries++ {
				text, err := i.promptLine(ctx, clarifyTextPrompt)
				if err != nil {
					return interaction.Answer{}, err
				}
				if valid, verr := q.ValidateText(interaction.ChoiceOption4, text); verr == nil {
					return interaction.Answer{Choice: interaction.ChoiceOption4, Text: valid}, nil
				}
			}
			return interaction.Answer{Choice: interaction.ChoiceSkip}, nil
		}
	}
	return interaction.Answer{Choice: interaction.ChoiceSkip}, nil
}

// keepGroupLines caps the files shown of one group, so that no group can push
// another one off the screen.
const keepGroupLines = 10

// keepFilesBlock is the terminal rendering of the question at the end of a
// turn: the groups with their numbers, then the files of each. cut reports that
// some files are only counted.
func keepFilesBlock(q interaction.Question, most int) (text string, cut bool) {
	var b strings.Builder
	b.WriteString("? " + q.Title + "\n")
	for _, f := range q.Matters {
		fmt.Fprintf(&b, "  %-8s %s  +%d -%d  (%s)\n", f.Kind, f.Path, f.Added, f.Removed, f.Matters)
	}
	for n, group := range q.Options {
		fmt.Fprintf(&b, "  %d) %s\n", n+1, group)
	}
	if q.Detail != "" {
		shown := 0
		more := func() {
			if shown > most {
				fmt.Fprintf(&b, "        and %d more\n", shown-most)
				cut = true
			}
			shown = 0
		}
		for _, line := range strings.Split(q.Detail, "\n") {
			if !strings.HasPrefix(line, " ") {
				more() // the next group starts
			} else if shown++; shown > most {
				continue
			}
			b.WriteString("     " + line + "\n")
		}
		more()
	}
	return b.String(), cut
}

const (
	keepFilesPrompt     = "keep [y] all, [n] none, or numbers like 1,3: "
	keepFilesPromptMore = "keep [y] all, [n] none, numbers like 1,3, or [l] to list every file: "
)

// askKeepFiles reads y, n or group numbers. Three unreadable answers keep
// nothing. A question without groups goes to askReview.
func (i *Interactor) askKeepFiles(ctx context.Context, q interaction.Question) (interaction.Answer, error) {
	out := i.opts.Err
	if Look() {
		out = lookOut(i.opts.Out)
	} else if out == nil {
		out = os.Stderr
	}
	read := func(prompt string) (string, error) { return i.promptLineTo(ctx, prompt, out) }
	// from is the terminal, when lines are read from it without an editor.
	var from *os.File
	if i.lineReader() != nil {
		PauseLive()
		defer ResumeLive()
	} else if i.opts.In == nil && CanReadPromptAnswer() {
		from = os.Stdin
	} else if i.opts.In == nil && !CanReadPromptAnswer() {
		// Piped stdin is context for the model; the user can still answer on the
		// terminal, as for the other questions.
		tty, err := os.OpenFile(ttyPath, os.O_RDONLY, 0)
		if err != nil {
			return interaction.Answer{}, io.EOF
		}
		defer tty.Close()
		from = tty
		in := bufio.NewReader(tty)
		read = func(prompt string) (string, error) { return readPromptLine(ctx, prompt, in, out) }
	}
	if len(q.Options) == 0 {
		i.forgetTyped()
		if from == nil {
			return i.askReview(ctx, q, out, read, nil)
		}
		if from == os.Stdin && i.in != nil {
			_, _ = i.in.Discard(i.in.Buffered())
		}
		return i.askReview(ctx, q, out, read, func() string { return drain(from, 50*time.Millisecond) })
	}
	if Look() {
		return i.lookGroups(ctx, q, out, read)
	}
	short, cut := keepFilesBlock(q, keepGroupLines)
	prompt := keepFilesPrompt
	if cut {
		prompt = keepFilesPromptMore
	}
	if q.Diff != "" {
		fmt.Fprint(out, ColorDiff(strings.TrimSuffix(q.Diff, "\n"))+"\n\n")
	}
	fmt.Fprint(out, short)
	for attempt := 0; attempt < 3; attempt++ {
		line, err := read(prompt)
		if err != nil {
			return interaction.Answer{}, err
		}
		switch line = strings.ToLower(strings.TrimSpace(line)); line {
		case "y", "yes", "a", "all":
			return interaction.Answer{Choice: interaction.ChoiceApprove}, nil
		case "n", "no", "none", "q":
			return interaction.Answer{Choice: interaction.ChoiceReject}, nil
		case "l", "list":
			if cut {
				full, _ := keepFilesBlock(q, len(q.Detail))
				fmt.Fprint(out, full)
				cut, attempt = false, attempt-1
				continue
			}
		}
		if groups, err := q.ValidateText(interaction.ChoiceKeepSome, line); err == nil {
			return interaction.Answer{Choice: interaction.ChoiceKeepSome, Text: groups}, nil
		}
	}
	return interaction.Answer{Choice: interaction.ChoiceReject}, nil
}

// AskQuestion implements agent.QuestionAsker. A yes to one file does not count
// for the next question, so no "all" is offered here.
func (i *Interactor) AskQuestion(ctx context.Context, q interaction.Question) (interaction.Answer, error) {
	if q.Kind == interaction.SensitiveWrite {
		i.forgetTyped()
		p := i.prompter()
		if Look() {
			p.about = &q
			defer func() { p.about = nil }()
		}
		start := time.Now()
		d, _, err := p.ConfirmHostCommand(q.Title, q.Detail)
		if err != nil {
			i.Note(q, start, interaction.Answer{}, err)
			return interaction.Answer{}, err
		}
		i.Note(q, start, planAnswer(d), nil)
		return planAnswer(d), nil
	}
	return i.Ask(ctx, q)
}

// OnAsked implements interaction.Watched.
func (i *Interactor) OnAsked(fn func(interaction.Asked)) { i.policy().OnAsked(fn) }

// Note reports a question of the terminal that did not go through Ask.
func (i *Interactor) Note(q interaction.Question, start time.Time, a interaction.Answer, err error) {
	i.policy().Note(q, start, a, err)
}

// ConfirmRunWritten implements agent's question before running a file that was
// written earlier in the turn.
func (i *Interactor) ConfirmRunWritten(summary, preview string) (interaction.Decision, string, error) {
	ans, err := i.Ask(context.Background(), interaction.RunWrittenFileSummaryQuestion(summary, preview))
	if err != nil {
		return interaction.Cancelled, "", err
	}
	return ans.Decision(), "", nil
}

// Confirm implements agent.Confirmer so the same interactor can be handed to
// agent.Run; the prompt bytes are the historical Prompter ones and the answer
// is the neutral decision the core branches on.
func (i *Interactor) Confirm(summary, preview string) (interaction.Decision, string, error) {
	return i.askPlan(interaction.ConfirmActionQuestion(summary, preview))
}

// ConfirmPlan asks the same as Confirm. It is a question of another kind.
func (i *Interactor) ConfirmPlan(summary, preview string) (interaction.Decision, string, error) {
	return i.askPlan(interaction.PlanApprovalQuestion(summary, preview))
}

// ConfirmForced implements agent.Confirmer's forced variant.
func (i *Interactor) ConfirmForced(summary, preview string) (interaction.Decision, string, error) {
	return i.askPlan(interaction.OutsidePlanQuestion(summary, preview))
}

// ConfirmSensitive implements agent's never-auto-approvable code-running
// question through the same typed question seam.
func (i *Interactor) ConfirmSensitive(summary, preview string) (interaction.Decision, string, error) {
	ans, err := i.Ask(context.Background(), interaction.SensitiveWriteQuestion(summary, preview))
	if err != nil {
		return interaction.Cancelled, "", err
	}
	return ans.Decision(), "", nil
}

// neutralDecision maps the terminal decision onto the neutral interaction one.
func neutralDecision(d Decision) interaction.Decision {
	switch d {
	case Approve:
		return interaction.Approve
	case ApproveAll:
		return interaction.ApproveAll
	case Reject:
		return interaction.Reject
	default:
		return interaction.Quit
	}
}

func (i *Interactor) askPlan(q interaction.Question) (interaction.Decision, string, error) {
	if i.autoApprove() {
		return interaction.Approve, "", nil
	}
	p := i.prompter()
	ask := p.Confirm
	if q.Kind == interaction.OutsidePlan {
		ask = p.ConfirmForced
	}
	silent := p.autoApprove || p.approveAll && q.Kind != interaction.OutsidePlan
	start := time.Now()
	d, reason, err := ask(q.Title, q.Detail)
	if !silent {
		i.Note(q, start, planAnswer(d), err)
	}
	return neutralDecision(d), reason, err
}

// AskRemote answers the remote-model question as a bool for the config hook.
// A cancelled prompt reports context.Canceled so the gate keeps its "got no
// answer" behaviour; a plain no is (false, nil). pictures says that the turn may
// send some.
func (i *Interactor) AskRemote(ctx context.Context, host string, pictures bool) (bool, error) {
	ans, err := i.Ask(ctx, interaction.RemoteQuestion(host, pictures))
	if err != nil {
		return false, err
	}
	if ans.Cancelled {
		return false, context.Canceled
	}
	return ans.Decision() == interaction.Approve, nil
}

// AskMCPPrivate answers the private-server question as a bool for the turn
// hook. Ctrl+C, EOF and no both read as false, nil exactly like today.
func (i *Interactor) AskMCPPrivate(ctx context.Context, server string) (bool, error) {
	ans, err := i.Ask(ctx, interaction.MCPPrivateQuestion(server))
	if err != nil {
		return false, err
	}
	return ans.Decision() == interaction.Approve, nil
}
