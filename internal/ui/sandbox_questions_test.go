package ui

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/interaction"
)

const hostCommandRecording = "\n" +
	"This command gets the whole network\n" +
	"    1 npm ci\n" +
	"[y]es [n]o [q]uit  answer y, n or q\n" +
	"[y]es [n]o [q]uit  ✓ approved\n\n"

// TestHostCommandPrompt: no "all" is offered or accepted, and /yes does not
// answer.
func TestHostCommandPrompt(t *testing.T) {
	defer ForceTheme(Palette{})()
	keys := strings.NewReader("ay")
	SetKeyReader(func() (byte, error) { return keys.ReadByte() })
	defer SetKeyReader(nil)
	var out bytes.Buffer
	i := NewInteractor(InteractorOptions{AutoApprove: func() bool { return true }, Out: &out, Err: &out})
	got, err := i.AskQuestion(context.Background(), interaction.HostCommandQuestion("This command gets the whole network", "npm ci"))
	if err != nil || got.Choice != interaction.ChoiceApprove {
		t.Fatalf("answer %+v err=%v", got, err)
	}
	if out.String() != hostCommandRecording {
		t.Fatalf("got:  %q\nwant: %q", out.String(), hostCommandRecording)
	}
	if keys.Len() != 0 {
		t.Fatal("the question was answered without the user")
	}
}

func TestKeepFilesPrompt(t *testing.T) {
	detail := strings.TrimSuffix(strings.Repeat("   new docs/x.md\n", 45), "\n")
	q := interaction.KeepFilesQuestion("Commands changed files outside the plan. Keep them?", detail, []string{"docs/ · 45 files", "out/ · 1 file"})
	some := func(s string) interaction.Answer {
		return interaction.Answer{Choice: interaction.ChoiceKeepSome, Text: s}
	}
	yes, no := interaction.Answer{Choice: interaction.ChoiceApprove}, interaction.Answer{Choice: interaction.ChoiceReject}
	for _, tc := range []struct {
		lines []string
		want  interaction.Answer
	}{
		{[]string{"y"}, yes}, {[]string{" ALL "}, yes}, {[]string{"n"}, no},
		{[]string{"2"}, some("2")}, {[]string{"1,2"}, some("1,2")},
		{[]string{"", "3", "1"}, some("1")},
		{[]string{"", "9", "what"}, no},
	} {
		read, prompts := scriptedLines(tc.lines...)
		var out bytes.Buffer
		i := NewInteractor(InteractorOptions{AutoApprove: func() bool { return true }, LineReader: read, Err: &out})
		got, err := i.AskQuestion(context.Background(), q)
		if err != nil || got != tc.want || len(*prompts) != len(tc.lines) {
			t.Errorf("lines %q: answer %+v err=%v after %d prompts, want %+v", tc.lines, got, err, len(*prompts), tc.want)
		}
		for _, want := range []string{"outside the plan. Keep them?", "1) docs/ · 45 files", "2) out/ · 1 file", "new docs/x.md", "and 5 more lines"} {
			if !strings.Contains(out.String(), want) {
				t.Fatalf("the question misses %q:\n%s", want, out.String())
			}
		}
	}
	read, _ := scriptedLines()
	i := NewInteractor(InteractorOptions{LineReader: read, Err: io.Discard})
	if got, err := i.AskQuestion(context.Background(), q); err == nil && got.Choice != interaction.ChoiceReject && !got.Cancelled {
		t.Errorf("Ctrl-C kept files: %+v", got)
	}
}
