package ui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/testsupport/vt"
)

func accessQ(command string) interaction.Question {
	q := interaction.HostCommandQuestion("This command gets the whole network", command)
	q.Access = &interaction.Access{Command: command, Network: true}
	return q
}

// Every key does what it does without the look. A wrong one is named once and the
// question waits.
func TestLookKeys(t *testing.T) {
	generic := interaction.OutsidePlanQuestion("run: make", "make")
	for _, c := range []struct {
		q    interaction.Question
		keys string
		want interaction.Choice
		line string
	}{
		{accessQ("npm i"), "y", interaction.ChoiceApprove, " ✓ Network allowed once   npm i"},
		{accessQ("npm i"), "n", interaction.ChoiceReject, " ✗ Network refused   npm i"},
		{accessQ("npm i"), "axq", interaction.ChoiceQuit, " ✗ Stopped   npm i"}, // no "all" here
		{accessQ("npm i"), "\r\n\x03", interaction.ChoiceQuit, " ✗ Stopped   npm i"},
		{generic, "a", interaction.ChoiceApproveAll, " ✓ Approved   run: make"},
		{generic, "?Y", interaction.ChoiceApprove, " ✓ Approved   run: make"},
		{interaction.SensitiveWriteQuestion("keep .envrc: direnv runs it", "--- a/.envrc\n+++ b/.envrc\n@@ -0,0 +1 @@\n+x\n"), "ay", interaction.ChoiceApprove, " ✓ Approved   keep .envrc: direnv runs it"},
	} {
		t.Run(string(c.want)+c.keys, func(t *testing.T) {
			scr := lookAt(t, 96, 40)
			var seen []string
			i := answers(t, scr, func() { seen = append(seen, scr.All()) }, c.keys)
			a, err := i.AskQuestion(context.Background(), c.q)
			if err != nil || a.Choice != c.want {
				t.Fatalf("%+v %v", a, err)
			}
			if got := strings.Trim(scr.All(), "\n"); got != c.line {
				t.Errorf("got %q, want %q", got, c.line)
			}
			if n := strings.Count(seen[len(seen)-1], "answer y"); n > 1 {
				t.Errorf("the hint stands there %d times\n%s", n, seen[len(seen)-1])
			}
		})
	}
}

// A frame that is still completely on the screen gives its place to one line.
// After a resize, or when a part has scrolled away, it stays and the line comes
// below it.
func TestLookFrameThatScrolledAway(t *testing.T) {
	for name, c := range map[string]struct {
		w, h  int
		do    func(*vt.Screen)
		stays bool
	}{
		"fits":        {96, 13, nil, false},
		"too high":    {96, 8, nil, true},
		"narrower":    {96, 40, func(s *vt.Screen) { s.Resize(60, 40); liveCols.Store(60) }, true},
		"and back":    {96, 40, func(*vt.Screen) { resizes.Add(1) }, true},
		"at the last": {96, 9, nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			scr := lookAt(t, c.w, c.h)
			for range c.h {
				fmt.Fprintln(scr, "before")
			}
			i := answers(t, scr, func() {
				if c.do != nil {
					c.do(scr)
				}
			}, "y")
			q := accessQ("npm i")
			q.Access.InstallScripts = true
			if _, err := i.AskQuestion(context.Background(), q); err != nil {
				t.Fatal(err)
			}
			all := scr.All()
			if strings.Contains(all, "╭") != c.stays || strings.Count(all, "✓ Network allowed once") != 1 || strings.Count(all, "before") != c.h {
				t.Errorf("stays %v\n%s", c.stays, all)
			}
		})
	}
}

// The last question reads lines. A change of mind goes back to it.
func TestLookReviewAnswers(t *testing.T) {
	for _, c := range []struct {
		lines []string
		want  interaction.Answer
		end   string
	}{
		{[]string{"y"}, interaction.Answer{Choice: interaction.ChoiceApprove}, ""},
		{[]string{"what", " N "}, interaction.Answer{Choice: interaction.ChoiceReject}, ""},
		{[]string{"c", "", "c", "use a loop"}, interaction.Answer{Choice: interaction.ChoiceChange, Text: "use a loop"}, "› use a loop"},
		{[]string{"g", "y"}, interaction.Answer{Choice: interaction.ChoiceApprove}, ""}, // not offered here
	} {
		t.Run(strings.Join(c.lines, ","), func(t *testing.T) {
			scr := lookAt(t, 96, 80)
			i := answers(t, scr, func() {}, "", c.lines...)
			a, err := i.AskQuestion(context.Background(), vitestQuestion())
			if err != nil || a != c.want {
				t.Fatalf("%+v %v", a, err)
			}
			end := scr.All()
			if strings.Contains(end, "╭") || strings.Contains(end, "What should change") || !strings.Contains(end, "    14  + })") {
				t.Errorf("the frame must go and the diffs stay\n%s", end)
			}
			if c.end != "" && !strings.HasSuffix(strings.TrimRight(end, "\n"), c.end) {
				t.Errorf("no %q at the end of\n%s", c.end, end)
			}
		})
	}
}

// The other questions have their texts of today in a frame, and their answers.
func TestLookOtherQuestions(t *testing.T) {
	clarify := interaction.ClarifyQuestion("Which format?", []string{"YAML", "TOML", "JSON"})
	groups := interaction.KeepFilesQuestion("keep what the commands changed?", "Group one\n  a\n  b\n  c\n  d\n  e\n  f\n  g\n  h\n  i\n  j\n  k-last\nGroup two\n  z", []string{"build output", "other"})
	for _, c := range []struct {
		q     interaction.Question
		lines []string
		want  interaction.Answer
		shown []string
	}{
		{clarify, []string{"x", "2"}, interaction.Answer{Choice: interaction.ChoiceOption2}, []string{"─ Which format? ─", "2  TOML", "4  something else", "1-4 choose · s skip · c cancel", "answer 1 to 4, s or c"}},
		{clarify, []string{"4", "", "INI"}, interaction.Answer{Choice: interaction.ChoiceOption4, Text: "INI"}, []string{"Type your answer."}},
		{clarify, []string{"", "", ""}, interaction.Answer{Choice: interaction.ChoiceSkip}, nil},
		{clarify, []string{"c"}, interaction.Answer{Cancelled: true}, nil},
		{groups, []string{"l", "2"}, interaction.Answer{Choice: interaction.ChoiceKeepSome, Text: "2"}, []string{"1  build output", "k-last", "Group two", "z"}},
		{groups, []string{"9", "1,2"}, interaction.Answer{Choice: interaction.ChoiceKeepSome, Text: "1,2"}, []string{"and 1 more", "l list every file"}},
		{groups, []string{"", "", ""}, interaction.Answer{Choice: interaction.ChoiceReject}, nil},
		{interaction.MCPPrivateQuestion("srv"), []string{""}, interaction.Answer{Choice: interaction.ChoiceNo}, []string{"srv", "y yes · n no"}},
		{interaction.MCPPrivateQuestion("srv"), []string{"yes"}, interaction.Answer{Choice: interaction.ChoiceYes}, nil},
		{interaction.RemoteConfirmQuestion("api.example.test"), []string{"", "y"}, interaction.Answer{Choice: interaction.ChoiceYes}, []string{"api.example.test"}},
		{interaction.SearchQuestion("Exa", "exa.ai", "green tea prices"), []string{"y"}, interaction.Answer{Choice: interaction.ChoiceYes}, []string{"Search the web with Exa?", "go to exa.ai. Your files do not.", "green tea prices"}},
	} {
		t.Run(c.q.Kind.String()+strings.Join(c.lines, "/"), func(t *testing.T) {
			scr := lookAt(t, 80, 40)
			seen := ""
			i := answers(t, scr, func() { seen = scr.All() }, "", c.lines...)
			a, err := i.Ask(context.Background(), c.q)
			if err != nil || a != c.want {
				t.Fatalf("%+v %v", a, err)
			}
			for _, w := range c.shown {
				if !strings.Contains(seen, w) {
					t.Errorf("no %q in\n%s", w, seen)
				}
			}
			if strings.Contains(scr.All(), "╭") {
				t.Errorf("the frame stayed\n%s", scr.All())
			}
		})
	}
	scr := lookAt(t, 80, 40)
	i := answers(t, scr, func() {}, "", "", "")
	if _, err := i.Ask(context.Background(), interaction.RemoteConfirmQuestion("api.example.test")); err == nil || !strings.Contains(err.Error(), "needs y or n") {
		t.Errorf("two empty lines: %v", err)
	}
	i.opts.LineReader = func(context.Context, string) (string, error) { return "", io.EOF }
	if _, err := i.askRaw(context.Background(), interaction.MCPPrivateQuestion("srv")); !errors.Is(err, io.EOF) {
		t.Errorf("the end of the input: %v", err)
	}
}

// Without an editor, as in a one-shot run, the question draws its own prompt.
func TestLookWithoutAnEditor(t *testing.T) {
	scr := lookAt(t, 96, 70)
	i := NewInteractor(InteractorOptions{Out: scr, Err: io.Discard, In: strings.NewReader("c\nuse a loop\n")})
	a, err := i.AskQuestion(context.Background(), vitestQuestion())
	if err != nil || a.Text != "use a loop" {
		t.Fatalf("%+v %v", a, err)
	}
	if !strings.Contains(scr.ANSI(), "14") {
		t.Error("nothing was drawn")
	}
}

// A notice from the background never breaks a question that waits for a key. It
// comes after it.
func TestLookNoticeDuringAQuestion(t *testing.T) {
	scr := lookAt(t, 96, 40)
	s, _ := lookSink(scr)
	s.Emit(event.TurnStarted{})
	open := ""
	i := answers(t, scr, func() {
		fmt.Fprintln(BackgroundWriter(scr), RAGNotice("paused"))
		s.mu.Lock()
		s.trAfter() // a tick of the live line
		s.mu.Unlock()
		open = scr.All()
	}, "y")
	if _, err := i.AskQuestion(context.Background(), accessQ("npm i")); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(open, "Memory paused") || strings.Contains(open, "Working") {
		t.Errorf("something broke into the question\n%s", open)
	}
	sameLines(t, scr.All(), []string{" ✓ Network allowed once   npm i", "", " Memory paused: the embed endpoint does not answer.", "",
		" Working   0s" + strings.Repeat(" ", 71) + "ctrl+c stops"}, nil)
}

func TestLookRouterNoticeOnce(t *testing.T) {
	scr := lookAt(t, 96, 40)
	s, _ := lookSink(scr)
	for range 3 {
		s.Emit(event.TurnStarted{})
		s.Emit(event.Notice{Level: event.LevelWarn, Text: "the router model could not classify", Once: "router"})
		s.Emit(event.TurnEnded{})
	}
	if n := strings.Count(scr.All(), "router"); n != 1 {
		t.Errorf("%d times\n%s", n, scr.All())
	}
}

// The plan names each question that a yes for all never answers.
func TestPlanNamesWhatStillAsks(t *testing.T) {
	for k := interaction.PlanApproval; !strings.HasPrefix(k.String(), "kind("); k++ {
		named := slices.ContainsFunc(stillAsks, func(a struct {
			kind interaction.Kind
			text string
		}) bool {
			return a.kind == k
		})
		// The card of the running check is no question, and a turn with a plan to
		// approve never shows the plan of an Auto turn. A general lead has no plan to
		// approve here, and it works only on the page.
		if want := (interaction.Question{Kind: k}).NeverAutoAnswered() && k != interaction.CheckRunning && k != interaction.ShowPlan && k != interaction.StartTeams; named != want {
			t.Errorf("%s: named %v, want %v", k, named, want)
		}
	}
}

// What another part prints during a turn has no empty lines of its own, a plan
// that the user just answered has no line of a step, and a question after an
// answer keeps an empty line above it.
func TestLookBlocksAreOneLineApart(t *testing.T) {
	scr := lookAt(t, 96, 40)
	s, _ := lookSink(scr)
	w := s.GuardWriter(scr)
	s.Emit(event.TurnStarted{})
	read := call{tool: "read_file", summary: "read a.go", meta: "79 B"}
	start(s, "a", read)
	finish(s, "a", read)
	fmt.Fprintln(w)
	s.Emit(event.AnswerEnded{Text: "It works."})
	s.Emit(event.ToolStarted{ID: "p", Tool: "propose_plan", Summary: "plan: Fix Add"})
	s.Emit(event.ToolFinished{ID: "p", Name: "propose_plan", OK: true, Meta: "plan"})
	var seen string
	i := answers(t, scr, func() { seen = scr.All() }, "yn")
	for range 2 {
		if _, err := i.AskQuestion(context.Background(), accessQ("npm i")); err != nil {
			t.Fatal(err)
		}
	}
	s.Emit(event.ToolFinished{ID: "q", Name: "propose_plan", OK: true, Summary: "plan: Fix Add", Meta: "plan"})
	s.Emit(event.TurnEnded{})
	want := " ✓ Read                  a.go                                                        79 B\n\n It works.\n\n ✓ Plan                  Fix Add\n\n ✓ Network allowed once   npm i\n\n"
	if !strings.HasPrefix(strings.TrimLeft(seen, "\n"), want+"╭") {
		t.Errorf("before the second answer\n%s", seen)
	}
	if got := strings.TrimLeft(scr.All(), "\n"); got != want+" ✗ Network refused   npm i" {
		t.Errorf("at the end\n%s", got)
	}
}
