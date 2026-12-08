package ui

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/interaction"
)

func scriptedLines(lines ...string) (PromptLineReader, *[]string) {
	var prompts []string
	i := 0
	return func(_ context.Context, prompt string) (string, error) {
		prompts = append(prompts, prompt)
		if i >= len(lines) {
			return "", context.Canceled
		}
		line := lines[i]
		i++
		return line, nil
	}, &prompts
}

// TestTerminalClarifyKeys: the question shows the three options, option 4,
// skip and cancel; keys 1 to 4, s and c give the matching answer, even with
// /yes on.
func TestTerminalClarifyKeys(t *testing.T) {
	q := interaction.ClarifyQuestion("Which config format?", []string{"YAML", "TOML", "JSON"})
	cases := []struct {
		lines []string
		want  interaction.Answer
	}{
		{[]string{"1"}, interaction.Answer{Choice: interaction.ChoiceOption1}},
		{[]string{"2"}, interaction.Answer{Choice: interaction.ChoiceOption2}},
		{[]string{" 3 "}, interaction.Answer{Choice: interaction.ChoiceOption3}},
		{[]string{"4", "  INI files "}, interaction.Answer{Choice: interaction.ChoiceOption4, Text: "INI files"}},
		{[]string{"4", "", "plain env vars"}, interaction.Answer{Choice: interaction.ChoiceOption4, Text: "plain env vars"}},
		{[]string{"s"}, interaction.Answer{Choice: interaction.ChoiceSkip}},
		{[]string{"x", "S"}, interaction.Answer{Choice: interaction.ChoiceSkip}},
		{[]string{"c"}, interaction.Answer{Cancelled: true}},
	}
	for _, tc := range cases {
		read, _ := scriptedLines(tc.lines...)
		var out bytes.Buffer
		i := NewInteractor(InteractorOptions{AutoApprove: func() bool { return true }, LineReader: read, Err: &out})
		got, err := i.Ask(context.Background(), q)
		if err != nil || got != tc.want {
			t.Fatalf("lines %q: answer %+v err=%v, want %+v", tc.lines, got, err, tc.want)
		}
		shown := out.String()
		for _, want := range []string{"Which config format?", "1) YAML", "2) TOML", "3) JSON", "4) something else", "[s]kip", "[c]ancel"} {
			if !strings.Contains(shown, want) {
				t.Fatalf("the question block misses %q:\n%s", want, shown)
			}
		}
	}
}

// TestTerminalClarifyCtrlCCancels: an interrupted prompt cancels like Stop.
func TestTerminalClarifyCtrlCCancels(t *testing.T) {
	read, _ := scriptedLines()
	i := NewInteractor(InteractorOptions{LineReader: read, Err: &bytes.Buffer{}})
	got, err := i.Ask(context.Background(), interaction.ClarifyQuestion("q?", []string{"a", "b", "c"}))
	if err != nil || !got.Cancelled {
		t.Fatalf("answer %+v err=%v, want cancelled", got, err)
	}
}
