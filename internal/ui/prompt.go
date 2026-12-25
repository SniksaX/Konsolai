package ui

import (
	"fmt"
	"io"
	"os"
	"strings"
	"time"
	"unicode"

	"github.com/SniksaX/Konsolai/internal/interaction"
)

type Decision int

const (
	Approve Decision = iota
	ApproveAll
	Reject
	Quit
)

type Prompter struct {
	read        KeyReader
	out         io.Writer
	autoApprove bool
	approveAll  bool
	// about is the question that the next prompt draws, when there is more of it
	// than a summary and a preview.
	about *interaction.Question
}

func OpenPrompter(autoApprove bool) (*Prompter, error) {
	return &Prompter{autoApprove: autoApprove, out: os.Stdout}, nil
}

// NewPrompter returns a prompter over an explicit writer, for tests and for a
// frontend that owns its output. OpenPrompter keeps writing to os.Stdout.
func NewPrompter(out io.Writer, autoApprove bool) *Prompter {
	return &Prompter{autoApprove: autoApprove, out: out}
}

func (p *Prompter) ConfirmForced(summary, preview string) (Decision, string, error) {
	return p.confirm(summary, preview, true)
}

func (p *Prompter) Confirm(summary, preview string) (Decision, string, error) {
	return p.confirm(summary, preview, false)
}

// ConfirmRunWritten asks the separate "this runs a file written earlier in this
// turn" question. Like ConfirmSensitive it NEVER auto-answers: approve-all and
// autoApprove (--yes) are both ignored.
func (p *Prompter) ConfirmRunWritten(summary, preview string) (Decision, string, error) {
	return p.promptWith(interaction.RunWrittenFile, summary, preview, true)
}

// ConfirmSensitive asks the separate "this file runs code later" question. It
// NEVER auto-answers: an earlier approve-all decision and autoApprove (--yes)
// are both ignored, so a frontend cannot skip the explicit prompt. The core
// treats this as the never-auto-approvable code-running question.
func (p *Prompter) ConfirmSensitive(summary, preview string) (Decision, string, error) {
	return p.promptWith(interaction.SensitiveWrite, summary, preview, true)
}

func (p *Prompter) writer() io.Writer {
	if p != nil && p.out != nil {
		return p.out
	}
	return os.Stdout
}

func (p *Prompter) readKey() (byte, error) {
	if p != nil && p.read != nil {
		return p.read()
	}
	if fn := currentKeyReader(); fn != nil {
		return fn()
	}
	return readStdinKey()
}

func (p *Prompter) nextKey() (byte, error) {
	for {
		b, err := p.readKey()
		if err != nil {
			return 0, err
		}
		if b == 0 || b == '\r' || b == '\n' {
			continue
		}
		if b == 0x1b && p.read == nil && skipSequence(p.readKey) {
			continue // a user who scrolls in a long diff does not want to quit
		}
		return b, nil
	}
}

func (p *Prompter) confirm(summary, preview string, force bool) (Decision, string, error) {
	if p.autoApprove || (!force && p.approveAll) {
		return Approve, "", nil
	}
	kind := interaction.ConfirmAction
	if force {
		kind = interaction.OutsidePlan
	}
	return p.promptWith(kind, summary, preview, true)
}

// ShowDiff prints the diffs that belong to the next question. In the look they
// are part of it.
func (p *Prompter) ShowDiff(text string) {
	if text == "" || Look() {
		return
	}
	BeforeOutput()
	fmt.Fprint(p.writer(), "\n"+Indent(ColorDiff(strings.TrimSuffix(text, "\n")), 4)+"\n")
}

// ConfirmHostCommand asks about one command. It offers no "all", because a yes
// counts for this command only. The preview is a diff or Konsolai's own text,
// which gets no line numbers.
func (p *Prompter) ConfirmHostCommand(summary, preview string) (Decision, string, error) {
	return p.promptWith(interaction.HostCommand, summary, preview, false)
}

// promptWith renders the question and reads one decision. It has no auto-answer
// path; Confirm/ConfirmForced/ConfirmSensitive decide that first.
func (p *Prompter) promptWith(kind interaction.Kind, summary, preview string, all bool) (Decision, string, error) {
	if Look() {
		q := interaction.Question{Kind: kind, Title: summary, Detail: preview}
		if p.about != nil {
			q = *p.about
		}
		return p.promptFrame(q, all)
	}
	options, hint := PromptOptions(), "answer y, n, a or q"
	if !all {
		options, hint = promptOptionsWithoutAll(), "answer y, n or q"
	}
	if kind == interaction.StartApp {
		c := Current()
		options, hint = "["+c.Accent("y")+"] start it ["+c.Accent("n")+"] do not start", "answer y or n"
	}
	w := p.writer()
	BeforeOutput()
	fmt.Fprintln(w)
	fmt.Fprintln(w, Current().Heading(summary))
	if preview != "" {
		body := preview
		if isDiffPreview(preview) {
			body = ColorDiff(preview)
			if !strings.HasSuffix(body, "\n") {
				body += "\n"
			}
		} else if all {
			body = Numbered(preview)
		} else {
			body = strings.TrimRight(preview, "\n") + "\n"
		}
		fmt.Fprint(w, Indent(body, 4))
	}
	// Only the options line repeats after a stray key; the summary and preview stay put.
	for {
		fmt.Fprint(w, options)
		b, err := p.nextKey()
		if err != nil {
			fmt.Fprintln(w)
			return 0, "", fmt.Errorf("ui: read prompt: %w", err)
		}
		d, ok := decisionFor(b)
		if !ok || d == ApproveAll && !all {
			fmt.Fprintln(w, "  "+Current().Warn(hint))
			continue
		}
		if d == ApproveAll {
			p.approveAll = true
		}
		fmt.Fprintln(w, "  "+decisionLabel(d))
		fmt.Fprintln(w)
		return d, "", nil
	}
}

func decisionFor(b byte) (Decision, bool) {
	switch unicode.ToLower(rune(b)) {
	case 'y':
		return Approve, true
	case 'a':
		return ApproveAll, true
	case 'n':
		return Reject, true
	case 'q', 0x03, 0x1b:
		return Quit, true
	}
	return 0, false
}

// decisionLabel echoes the answer on the options line so the scrollback shows what was chosen.
func decisionLabel(d Decision) string {
	p := Current()
	switch d {
	case Approve:
		return p.Success("✓ approved")
	case ApproveAll:
		return p.Success("✓ approved all")
	case Reject:
		return p.Warn("✗ rejected")
	}
	return p.Muted("quit")
}

func (p *Prompter) Cancel() {
	_ = os.Stdin.SetReadDeadline(time.Now())
}

func (p *Prompter) Close() error {
	if p == nil {
		return nil
	}
	_ = os.Stdin.SetReadDeadline(time.Time{})
	return nil
}
