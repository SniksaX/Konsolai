package ui

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/ui/theme"
)

func todoPlan() interaction.Question {
	return interaction.ShowPlanQuestion(interaction.PlanCard{
		Title: "A to-do app",
		Steps: []interaction.PlanStep{
			{What: "Server with login", How: "Express and SQLite, passwords hashed"},
			{What: "Tasks with a status and tags", How: "one table each, tested"},
		},
		Why: "One process is enough for one user.", NeedsNetwork: true, Because: interaction.BecauseNewProject,
	})
}

func TestLookShowPlan(t *testing.T) {
	scr := lookAt(t, 96, 40)
	open, then, a := asks(t, scr, todoPlan(), "y")
	open, _, _ = strings.Cut(strings.TrimPrefix(open, "\n"), "\n›")
	sameLines(t, open, []string{
		"╭─ Build it like this? ────────────────────────────── Auto asks because this is a new project ─╮",
		"│                                                                                              │",
		"│  A to-do app                                                                                 │",
		"│                                                                                              │",
		"│  1  Server with login  Express and SQLite, passwords hashed                                  │",
		"│  2  Tasks with a status and tags  one table each, tested                                     │",
		"│                                                                                              │",
		"│  One process is enough for one user.                                                         │",
		"│                                                                                              │",
		"│  It needs the network. Konsolai still asks before a command gets it.                         │",
		"│                                                                                              │",
		"╰─ y build it · c change something · q stop ───────────────────────────────────────────────────╯",
	}, nil)
	if a.Choice != interaction.ChoiceApprove || strings.TrimSpace(then) != "✓ Build it   A to-do app" {
		t.Errorf("%+v, then:\n%s", a, then)
	}
}

func TestLookShowPlanAnswers(t *testing.T) {
	for name, c := range map[string]struct {
		lines []string
		want  interaction.Answer
		then  string
	}{
		"stop":              {[]string{"n", "q"}, interaction.Answer{Choice: interaction.ChoiceReject}, `✗ Stopped   "continue" shows the plan again`},
		"change":            {[]string{"c", "use Go"}, interaction.Answer{Choice: interaction.ChoiceChange, Text: "use Go"}, "› use Go"},
		"nothing to change": {[]string{"c", " ", "y"}, interaction.Answer{Choice: interaction.ChoiceApprove}, "✓ Build it   A to-do app"},
	} {
		t.Run(name, func(t *testing.T) {
			scr := lookAt(t, 96, 40)
			i := answers(t, scr, func() {}, "", c.lines...)
			got, err := i.AskQuestion(context.Background(), todoPlan())
			if err != nil || got != c.want || strings.TrimSpace(scr.All()) != c.then {
				t.Errorf("%+v, %v:\n%s", got, err, scr.All())
			}
		})
	}
}

// Nothing is cut in a narrow terminal.
func TestLookShowPlanNarrow(t *testing.T) {
	for _, cols := range []int{30, 48, 60} {
		scr := lookAt(t, cols, 60)
		open, _, _ := asks(t, scr, todoPlan(), "y")
		flat := strings.Join(strings.Fields(strings.NewReplacer("│", " ", "╭", " ", "╰", " ", "─", " ").Replace(open)), " ")
		for _, want := range []string{"Build it like this?", "this is a new project", "passwords hashed", "one table each, tested", "still asks before a command gets it.", "q stop"} {
			if !strings.Contains(flat, want) {
				t.Errorf("%d columns lack %q:\n%s", cols, want, open)
			}
		}
		for _, l := range strings.Split(open, "\n") {
			if theme.DisplayWidth(l) > cols {
				t.Errorf("%d columns: %q", cols, l)
			}
		}
	}
}

// As plain text, with /yes on: the question comes all the same.
func TestPlainShowPlan(t *testing.T) {
	var out bytes.Buffer
	read, prompts := scriptedLines("n", "c", "use Go")
	i := NewInteractor(InteractorOptions{AutoApprove: func() bool { return true }, LineReader: read, Err: &out})
	got, err := i.AskQuestion(context.Background(), todoPlan())
	if err != nil || got != (interaction.Answer{Choice: interaction.ChoiceChange, Text: "use Go"}) {
		t.Fatalf("%+v, %v", got, err)
	}
	const keys = "[y] build it, [c] change something, [q] stop\n"
	if want := todoPlan().Detail + "\n\n? Build it like this?\n" + keys + keys; out.String() != want {
		t.Errorf("text:\n%s\nwant:\n%s", out.String(), want)
	}
	if (*prompts)[0] != "choice [y/c/q]: " {
		t.Errorf("prompt %q", (*prompts)[0])
	}
}
