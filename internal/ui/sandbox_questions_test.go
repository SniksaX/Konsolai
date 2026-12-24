package ui

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/interaction"
)

const hostCommandRecording = "\n" +
	"This command gets the whole network\n" +
	"    npm ci\n" +
	"[y]es [n]o [q]uit  answer y, n or q\n" +
	"[y]es [n]o [q]uit  ✓ approved\n\n"

// TestSensitiveQuestionHasNoLineNumbers: Konsolai's own text in a question of
// the sandbox is no file. The content of a file keeps its numbers.
func TestSensitiveQuestionHasNoLineNumbers(t *testing.T) {
	defer ForceTheme(Palette{})()
	SetKeyReader(func() (byte, error) { return 'y', nil })
	defer SetKeyReader(nil)
	const detail = "node_modules/a  1 file\nnode_modules/b  2 files"
	var out bytes.Buffer
	i := NewInteractor(InteractorOptions{Out: &out, Err: &out})
	if _, err := i.AskQuestion(context.Background(), interaction.SensitiveWriteQuestion("keep these 2 parts?", detail)); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "\n    node_modules/a  1 file\n    node_modules/b  2 files\n") {
		t.Errorf("%q", out.String())
	}
	out.Reset()
	if _, _, err := i.ConfirmSensitive("write run.sh", detail); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "    1 node_modules/a") {
		t.Errorf("%q", out.String())
	}
}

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

// TestHostCommandDiff: the diffs of the files that the command gets come before
// the question, so that the question stays on the screen.
func TestHostCommandDiff(t *testing.T) {
	defer ForceTheme(Palette{})()
	keys := strings.NewReader("n")
	SetKeyReader(func() (byte, error) { return keys.ReadByte() })
	defer SetKeyReader(nil)
	var out bytes.Buffer
	i := NewInteractor(InteractorOptions{Out: &out, Err: &out})
	q := interaction.HostCommandQuestion("This command gets the whole network", "Command:\n  | npm ci")
	q.Diff = "diff --git a/package.json b/package.json\n--- a/package.json\n+++ b/package.json\n@@ -1 +1 @@\n-{}\n+{\"a\":1}\n"
	got, err := i.AskQuestion(context.Background(), q)
	if err != nil || got.Choice != interaction.ChoiceReject {
		t.Fatalf("answer %+v err=%v", got, err)
	}
	at := 0
	for _, want := range []string{"    diff --git a/package.json b/package.json\n", "    -{}\n", "    +{\"a\":1}\n", "\nThis command gets the whole network\n", "npm ci\n", "[y]es [n]o [q]uit"} {
		n := strings.Index(out.String()[at:], want)
		if n < 0 {
			t.Fatalf("%q is missing or too early in:\n%s", want, out.String())
		}
		at += n + len(want)
	}
}

func keepQuestion() interaction.Question {
	detail := "1. docs/\n" + strings.Repeat("   new      docs/x.md\n", 45) + "2. out/\n   changed  out/last.txt"
	return interaction.KeepFilesQuestion("Commands changed files outside the plan. Keep them?", detail, []string{"docs/ · 45 files", "out/ · 1 file"})
}

// TestKeepFilesPrompt: a large group is cut, so that it cannot push another one
// off the screen, and every file can be listed before the answer.
func TestKeepFilesPrompt(t *testing.T) {
	q := keepQuestion()
	some := func(s string) interaction.Answer {
		return interaction.Answer{Choice: interaction.ChoiceKeepSome, Text: s}
	}
	yes, no := interaction.Answer{Choice: interaction.ChoiceApprove}, interaction.Answer{Choice: interaction.ChoiceReject}
	for _, tc := range []struct {
		lines []string
		want  interaction.Answer
		files int
	}{
		{[]string{"y"}, yes, 10}, {[]string{" ALL "}, yes, 10}, {[]string{"n"}, no, 10},
		{[]string{"2"}, some("2"), 10}, {[]string{"1,2"}, some("1,2"), 10},
		{[]string{"", "3", "1"}, some("1"), 10},
		{[]string{"", "9", "what"}, no, 10},
		// The list does not count as an answer.
		{[]string{"", "9", "l", "2"}, some("2"), 55},
	} {
		read, prompts := scriptedLines(tc.lines...)
		var out bytes.Buffer
		i := NewInteractor(InteractorOptions{AutoApprove: func() bool { return true }, LineReader: read, Err: &out})
		got, err := i.AskQuestion(context.Background(), q)
		if err != nil || got != tc.want || len(*prompts) != len(tc.lines) {
			t.Errorf("lines %q: answer %+v err=%v after %d prompts, want %+v", tc.lines, got, err, len(*prompts), tc.want)
		}
		for _, want := range []string{"outside the plan. Keep them?", "1) docs/ · 45 files", "2) out/ · 1 file", "and 35 more", "changed  out/last.txt"} {
			if !strings.Contains(out.String(), want) {
				t.Fatalf("the question misses %q:\n%s", want, out.String())
			}
		}
		if n := strings.Count(out.String(), "docs/x.md"); n != tc.files {
			t.Errorf("lines %q: %d files shown, want %d", tc.lines, n, tc.files)
		}
		if !strings.Contains((*prompts)[0], "[l] to list every file") {
			t.Errorf("prompt %q", (*prompts)[0])
		}
	}
	read, _ := scriptedLines()
	i := NewInteractor(InteractorOptions{LineReader: read, Err: io.Discard})
	if got, err := i.AskQuestion(context.Background(), q); err == nil && got.Choice != interaction.ChoiceReject && !got.Cancelled {
		t.Errorf("Ctrl-C kept files: %+v", got)
	}
}

// TestKeepFilesPromptWithPipedInput: "git diff | konsolai" leaves the terminal
// to answer on, as for the other questions.
func TestKeepFilesPromptWithPipedInput(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	w.Close()
	defer func(f *os.File, p string) { os.Stdin, ttyPath = f, p }(os.Stdin, ttyPath)
	os.Stdin, ttyPath = r, filepath.Join(t.TempDir(), "tty")
	i := NewInteractor(InteractorOptions{Err: io.Discard})
	if got, err := i.AskQuestion(context.Background(), keepQuestion()); err != nil || !got.Cancelled || HasTerminal() {
		t.Errorf("without a terminal: %+v %v", got, err)
	}
	if err := os.WriteFile(ttyPath, []byte("l\n2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := i.AskQuestion(context.Background(), keepQuestion()); err != nil || got.Text != "2" || !HasTerminal() {
		t.Errorf("with a terminal: %+v %v", got, err)
	}
}

// TestHeldFilePrompt: a yes counts for one file, so "all" is not offered.
func TestHeldFilePrompt(t *testing.T) {
	keys := strings.NewReader("an")
	SetKeyReader(func() (byte, error) { return keys.ReadByte() })
	defer SetKeyReader(nil)
	var out bytes.Buffer
	i := NewInteractor(InteractorOptions{AutoApprove: func() bool { return true }, Out: &out, Err: &out})
	got, err := i.AskQuestion(context.Background(), interaction.SensitiveWriteQuestion("keep Makefile: it runs code", "+all:"))
	if err != nil || got.Choice != interaction.ChoiceReject || strings.Contains(out.String(), "[a]") {
		t.Errorf("answer %+v %v\n%s", got, err, out.String())
	}
	if !strings.Contains(out.String(), "keep Makefile") || !strings.Contains(out.String(), "+all:") {
		t.Errorf("shown:\n%s", out.String())
	}
}
