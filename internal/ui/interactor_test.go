package ui

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/interaction"
)

// keys instals a byte stream as the process key reader and restores nil after.
func keys(t *testing.T, s string) {
	t.Helper()
	r := strings.NewReader(s)
	SetKeyReader(func() (byte, error) {
		b, err := r.ReadByte()
		if err != nil {
			return 0, io.EOF
		}
		return b, nil
	})
	t.Cleanup(func() { SetKeyReader(nil) })
}

func directPlan(t *testing.T, forced bool, summary, preview, seq string) (Decision, string) {
	t.Helper()
	keys(t, seq)
	var buf bytes.Buffer
	p := &Prompter{out: &buf}
	var d Decision
	var err error
	if forced {
		d, _, err = p.ConfirmForced(summary, preview)
	} else {
		d, _, err = p.Confirm(summary, preview)
	}
	if err != nil {
		t.Fatalf("direct prompt: %v", err)
	}
	t.Cleanup(func() { SetKeyReader(nil) })
	return d, buf.String()
}

func adapterAsk(t *testing.T, in *Interactor, q interaction.Question, seq string) (interaction.Answer, error) {
	t.Helper()
	keys(t, seq)
	ans, err := in.Ask(context.Background(), q)
	t.Cleanup(func() { SetKeyReader(nil) })
	return ans, err
}

// TestInteractorPlanPromptsAreByteIdentical compares the terminal adapter with
// the historical ui.Prompter for every decision key, forced and not forced.
func TestInteractorPlanPromptsAreByteIdentical(t *testing.T) {
	type kindCase struct {
		name    string
		kind    interaction.Kind
		forced  bool
		preview string
		q       func(string, string) interaction.Question
	}
	kinds := []kindCase{
		{"plan", interaction.PlanApproval, false, "one\ntwo", interaction.PlanApprovalQuestion},
		{"outside", interaction.OutsidePlan, true, "one\ntwo", interaction.OutsidePlanQuestion},
		{"run", interaction.RunConfirm, false, "one\ntwo", func(title, detail string) interaction.Question {
			return interaction.RunConfirmQuestion(title, detail)
		}},
		{"set", interaction.SetConfirm, false, "", func(title, _ string) interaction.Question {
			return interaction.SetConfirmQuestion(title)
		}},
		{"index", interaction.IndexConfirm, false, "", func(title, _ string) interaction.Question {
			return interaction.IndexConfirmQuestion(title)
		}},
		{"undo", interaction.UndoConfirm, false, "", func(title, _ string) interaction.Question {
			return interaction.UndoConfirmQuestion(title)
		}},
	}
	keysAndWant := []struct {
		keys string
		want interaction.Decision
	}{
		{"y", interaction.Approve},
		{"n", interaction.Reject},
		{"a", interaction.ApproveAll},
		{"q", interaction.Quit},
		{"\x03", interaction.Quit},
		{"\x1b", interaction.Quit},
		{"x\ny", interaction.Approve}, // stray key: warning line, asked again
	}
	for _, kc := range kinds {
		t.Run(kc.name, func(t *testing.T) {
			for _, kw := range keysAndWant {
				t.Run(strings.ReplaceAll(kw.keys, "\n", "then"), func(t *testing.T) {
					const summary = "do the thing"
					preview := kc.preview
					wantD, directOut := directPlan(t, kc.forced, summary, preview, kw.keys)
					if planAnswer(wantD).Decision() != kw.want {
						t.Fatalf("direct prompter decision %v, want %v", wantD, kw.want)
					}
					var got bytes.Buffer
					in := NewInteractor(InteractorOptions{Out: &got})
					ans, err := adapterAsk(t, in, kc.q(summary, preview), kw.keys)
					if err != nil {
						t.Fatalf("adapter: %v", err)
					}
					if got.String() != directOut {
						t.Fatalf("prompt bytes differ\nadapter: %q\ndirect:  %q", got.String(), directOut)
					}
					if ans.Decision() != kw.want {
						t.Fatalf("adapter decision %v, want %v (%q)", ans.Decision(), kw.want, ans.Choice)
					}
				})
			}
		})
	}
}

// TestInteractorRemembersApproveAll checks the historical approve-all memory and
// the per-command Reset used by /set.
func TestInteractorRemembersApproveAll(t *testing.T) {
	var out bytes.Buffer
	in := NewInteractor(InteractorOptions{Out: &out})
	q := interaction.PlanApprovalQuestion("plan", "")
	ans, err := adapterAsk(t, in, q, "a")
	if err != nil || ans.Decision() != interaction.ApproveAll {
		t.Fatalf("first: %v %v", ans.Decision(), err)
	}
	first := out.String()
	if first == "" {
		t.Fatal("the first prompt printed nothing")
	}
	out.Reset()
	ans, err = adapterAsk(t, in, q, "")
	if err != nil || ans.Decision() != interaction.Approve {
		t.Fatalf("remembered: %v %v", ans.Decision(), err)
	}
	if out.Len() != 0 {
		t.Fatalf("the remembered approve-all printed %q", out.String())
	}
	in.Reset()
	out.Reset()
	ans, err = adapterAsk(t, in, q, "n")
	if err != nil || ans.Decision() != interaction.Reject {
		t.Fatalf("after reset: %v %v", ans.Decision(), err)
	}
	if out.Len() == 0 {
		t.Fatal("Reset did not clear the remembered approve-all")
	}
}

// TestInteractorAutoApprove checks --yes/: the prompt is skipped and approving
// is the answer.
func TestInteractorAutoApprove(t *testing.T) {
	var out bytes.Buffer
	in := NewInteractor(InteractorOptions{Out: &out, AutoApprove: func() bool { return true }})
	for _, q := range []interaction.Question{
		interaction.PlanApprovalQuestion("plan", "preview"),
		interaction.OutsidePlanQuestion("outside", "preview"),
	} {
		ans, err := in.Ask(context.Background(), q)
		if err != nil || ans.Decision() != interaction.Approve {
			t.Fatalf("%v: %v %v", q.Kind, ans.Decision(), err)
		}
	}
	if out.Len() != 0 {
		t.Fatalf("auto approve printed %q", out.String())
	}
}

// TestInteractorApproveAllStillAsksMCPPrivate is the G2(b) rule at the real
// terminal interactor: under approve-all state (/yes or a configured all_safe
// mode) the private-server consent still asks the line reader, and only the
// typed answer decides.
func TestInteractorApproveAllStillAsksMCPPrivate(t *testing.T) {
	for _, tc := range []struct {
		name   string
		answer string
		want   bool
	}{
		{name: "explicit yes", answer: "y\n", want: true},
		{name: "explicit no", answer: "n\n", want: false},
		{name: "empty", answer: "\n", want: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			script := &lineScript{lines: []string{tc.answer}}
			in := NewInteractor(InteractorOptions{
				AutoApprove: func() bool { return true },
				LineReader:  script.read,
			})
			ok, err := in.AskMCPPrivate(context.Background(), "srv")
			if err != nil {
				t.Fatal(err)
			}
			if ok != tc.want {
				t.Fatalf("approve-all private-server answer %v, want %v", ok, tc.want)
			}
			wantPrompt := "this sends MCP results from srv to the remote model [y/N]: "
			if len(script.prompts) != 1 || script.prompts[0] != wantPrompt {
				t.Fatalf("prompts %v, want %q", script.prompts, wantPrompt)
			}
		})
	}
}

type lineScript struct {
	prompts []string
	lines   []string
	errs    []error
}

func (s *lineScript) read(_ context.Context, prompt string) (string, error) {
	s.prompts = append(s.prompts, prompt)
	if len(s.errs) > 0 {
		err := s.errs[0]
		s.errs = s.errs[1:]
		return "", err
	}
	if len(s.lines) == 0 {
		return "", io.EOF
	}
	line := s.lines[0]
	s.lines = s.lines[1:]
	return line, nil
}

// TestInteractorRemoteConfirm checks the remote prompt text, answers, retry and
// cancellation mapping.
func TestInteractorRemoteConfirm(t *testing.T) {
	host := "example.test"
	wantPrompt := "this sends your prompts and file contents to example.test [y/N]: "
	cases := []struct {
		name   string
		lines  []string
		errs   []error
		want   interaction.Decision
		errSub string
	}{
		{"yes", []string{"y\n"}, nil, interaction.Approve, ""},
		{"yes-long", []string{" yes \n"}, nil, interaction.Approve, ""},
		{"no", []string{"n\n"}, nil, interaction.Reject, ""},
		{"no-long", []string{"NO\n"}, nil, interaction.Reject, ""},
		{"retry", []string{"x\n", "y\n"}, nil, interaction.Approve, ""},
		{"cancel", nil, []error{context.Canceled}, interaction.Cancelled, ""},
		{"eof", nil, []error{io.EOF}, interaction.Cancelled, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			script := &lineScript{lines: tc.lines, errs: tc.errs}
			in := NewInteractor(InteractorOptions{LineReader: script.read})
			ans, err := in.Ask(context.Background(), interaction.RemoteConfirmQuestion(host))
			if ans.Decision() != tc.want {
				t.Fatalf("decision %v, want %v", ans.Decision(), tc.want)
			}
			if tc.errSub != "" {
				if err == nil || !strings.Contains(err.Error(), tc.errSub) {
					t.Fatalf("error %v, want %q", err, tc.errSub)
				}
			} else if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(script.prompts) == 0 || script.prompts[0] != wantPrompt {
				t.Fatalf("prompt %q, want %q", script.prompts, wantPrompt)
			}
		})
	}

	t.Run("invalid-twice", func(t *testing.T) {
		script := &lineScript{lines: []string{"x\n", "z\n"}}
		in := NewInteractor(InteractorOptions{LineReader: script.read})
		_, err := in.Ask(context.Background(), interaction.RemoteConfirmQuestion(host))
		if err == nil || err.Error() != "config: remote confirmation needs y or n" {
			t.Fatalf("error %v", err)
		}
		if len(script.prompts) != 2 {
			t.Fatalf("asked %d times: %v", len(script.prompts), script.prompts)
		}
	})
}

// TestInteractorMCPPrivate checks the private-server prompt text and that only
// an explicit yes approves.
func TestInteractorMCPPrivate(t *testing.T) {
	wantPrompt := "this sends MCP results from srv to the remote model [y/N]: "
	cases := []struct {
		name  string
		lines []string
		errs  []error
		want  interaction.Decision
	}{
		{"yes", []string{"y\n"}, nil, interaction.Approve},
		{"no", []string{"n\n"}, nil, interaction.Reject},
		{"empty", []string{"\n"}, nil, interaction.Reject},
		{"cancel", nil, []error{context.Canceled}, interaction.Cancelled},
		{"eof", nil, []error{io.EOF}, interaction.Cancelled},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			script := &lineScript{lines: tc.lines, errs: tc.errs}
			in := NewInteractor(InteractorOptions{LineReader: script.read})
			ans, err := in.Ask(context.Background(), interaction.MCPPrivateQuestion("srv"))
			if err != nil {
				t.Fatal(err)
			}
			if ans.Decision() != tc.want {
				t.Fatalf("decision %v, want %v", ans.Decision(), tc.want)
			}
			if len(script.prompts) != 1 || script.prompts[0] != wantPrompt {
				t.Fatalf("prompt %v, want %q", script.prompts, wantPrompt)
			}
		})
	}
}

// TestInteractorFallbackStdinPrompt keeps the one-shot prompt: text on stderr,
// line on stdin, retry sharing the buffered reader.
func TestInteractorFallbackStdinPrompt(t *testing.T) {
	SetPromptLineReader(nil)
	t.Cleanup(func() { SetPromptLineReader(nil) })
	var errOut bytes.Buffer
	in := NewInteractor(InteractorOptions{
		In:  strings.NewReader("x\ny\n"),
		Err: &errOut,
	})
	ans, err := in.Ask(context.Background(), interaction.RemoteConfirmQuestion("example.test"))
	if err != nil || ans.Decision() != interaction.Approve {
		t.Fatalf("%v %v", ans.Decision(), err)
	}
	want := "this sends your prompts and file contents to example.test [y/N]: "
	if got := errOut.String(); got != want+want {
		t.Fatalf("prompt %q", got)
	}
	if PromptLineFromEditor() != nil {
		t.Fatal("editor reader leaked")
	}
}

// TestInteractorConfirmerMethods pins the agent.Confirmer-compatible methods.
func TestInteractorConfirmerMethods(t *testing.T) {
	var out bytes.Buffer
	in := NewInteractor(InteractorOptions{Out: &out})
	keys(t, "n")
	d, reason, err := in.Confirm("summary", "preview")
	if err != nil || d != neutralDecision(Reject) || reason != "" {
		t.Fatalf("Confirm: %v %q %v", d, reason, err)
	}
	wantD, wantOut := directPlan(t, false, "summary", "preview", "n")
	if d != neutralDecision(wantD) || out.String() != wantOut {
		t.Fatalf("Confirm differs: %v %q want %v %q", d, out.String(), wantD, wantOut)
	}
	out.Reset()
	keys(t, "y")
	d, _, err = in.ConfirmForced("summary", "preview")
	if err != nil || d != neutralDecision(Approve) {
		t.Fatalf("ConfirmForced: %v %v", d, err)
	}
}

// TestInteractorPromptFailure covers a line reader that fails for another
// reason: such an error is a prompt failure, not a decline.
func TestInteractorPromptFailure(t *testing.T) {
	boom := errors.New("boom")
	script := &lineScript{errs: []error{boom}}
	in := NewInteractor(InteractorOptions{LineReader: script.read})
	if _, err := in.Ask(context.Background(), interaction.RemoteConfirmQuestion("h")); !errors.Is(err, boom) {
		t.Fatalf("error %v", err)
	}
}

// TestInteractorPromptText pins the historical prompt text the terminal
// adapter must keep: heading, indented numbered preview, options line and the
// echoed decision labels.
func TestInteractorPromptText(t *testing.T) {
	var out bytes.Buffer
	i := NewInteractor(InteractorOptions{Out: &out})
	ans, err := adapterAsk(t, i, interaction.PlanApprovalQuestion("plan: add a file", "go vet ./..."), "y")
	if err != nil || ans.Decision() != interaction.Approve {
		t.Fatalf("%v %v", ans.Decision(), err)
	}
	s := out.String()
	for _, want := range []string{
		"plan: add a file",
		"    1 go vet ./...",
		"[y]es [n]o [a]ll [q]uit",
		"✓ approved",
	} {
		if !strings.Contains(s, want) {
			t.Fatalf("prompt text misses %q:\n%q", want, s)
		}
	}

	out.Reset()
	if _, err := adapterAsk(t, i, interaction.PlanApprovalQuestion("p", ""), "n"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "✗ rejected") {
		t.Fatalf("reject label missing: %q", out.String())
	}
	out.Reset()
	if _, err := adapterAsk(t, i, interaction.PlanApprovalQuestion("p", ""), "a"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "✓ approved all") {
		t.Fatalf("approve-all label missing: %q", out.String())
	}
	out.Reset()
	i = NewInteractor(InteractorOptions{Out: &out})
	if _, err := adapterAsk(t, i, interaction.PlanApprovalQuestion("p", ""), "x\ny"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "answer y, n, a or q") {
		t.Fatalf("stray key warning missing: %q", out.String())
	}
}
