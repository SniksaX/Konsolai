package team

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
)

// After a stop the lead says where everybody is and proposes what comes next. Nobody works
// until the user answers, and then the lead can change the tasks before anybody goes on.
func TestStopProposes(t *testing.T) {
	at, still := make(chan struct{}), 0
	var team *Team
	b := newBench(t, sample, map[string][]step{
		leadName: {
			agree("", nil),
			give(order{"id": "api-1", "worker": "api", "goal": "Make app/api.py."}, order{"id": "page-1", "worker": "page", "goal": "Make the page.", "needs": []string{"api-1"}}),
			do("team_wait", obj{}),
			func(a asked) llm.Message {
				still = len(team.live)
				return call("team_stop", obj{"task": "api-1", "why": "The user wants the page only."})
			},
			give(order{"id": "page-2", "worker": "page", "goal": "Make the page alone.", "instead": "page-1"}),
			joins("true"),
		},
		"api":  {write("app/api.py", apiPy), hang(at), done("It must not go on.")},
		"page": {write("app/page.py", pagePy), done("The page is there.")},
	})
	var paused Status
	b.model.proposal = func(a asked) llm.Message {
		paused = team.Snapshot().task("api-1").Status
		return llm.Message{Role: llm.RoleAssistant, Content: "api-1 stopped after app/api.py. I propose to go on. Shall I?"}
	}
	team = b.start(card("api", "page"))
	ctx, stop := context.WithCancel(t.Context())
	go func() { <-at; stop() }()
	if err := team.Run(ctx, "Make it.", func(bool) (context.Context, bool) { return t.Context(), true }); !errors.Is(err, context.Canceled) {
		t.Fatalf("the turn ended with %v", err)
	}
	if paused != Paused || len(b.model.stops) != 1 || len(b.model.stops[0].Tools) != 0 {
		t.Fatalf("api-1 was %s while the lead answered %d times", paused, len(b.model.stops))
	}
	saw := b.model.stops[0].Messages[1].Content
	for _, want := range []string{"Make it.", "api-1 (api): paused", "page-1 (page): waiting, needs api-1"} {
		if !strings.Contains(saw, want) {
			t.Errorf("the lead does not see %q in %s", want, saw)
		}
	}
	if got := team.Snapshot(); !strings.Contains(got.Report, "I propose to go on") || !got.UserStop || got.Closed {
		t.Errorf("after the stop the run is %+v", got)
	}
	before := len(b.model.calls("api"))
	runCtx, end := context.WithCancel(t.Context())
	defer end()
	if err := team.Run(runCtx, "Only the page.", nil); err != nil {
		t.Fatal(err)
	}
	if still != 0 || len(b.model.calls("api")) != before {
		t.Errorf("%d tasks ran before the lead had read the answer, and api was asked %d times more", still, len(b.model.calls("api"))-before)
	}
	said := b.model.calls(leadName)[3].Messages
	all := ""
	for _, m := range said {
		all += m.Content + "\n"
	}
	if !strings.Contains(all, "I propose to go on") || !strings.Contains(all, "The user had stopped the team") {
		t.Errorf("the lead does not know what it proposed: %s", all)
	}
	b.status(team, map[string]Status{"api-1": Stopped, "page-2": Joined})
}

// Another stop ends the answer, and everything stays as it is.
func TestStopTwice(t *testing.T) {
	for _, waits := range []bool{false, true} {
		at, asks := make(chan struct{}), make(chan struct{})
		b := newBench(t, sample, map[string][]step{
			leadName: {agree("", nil), give(order{"id": "api-1", "worker": "api", "goal": "Make app/api.py."}), joins("true")},
			"api":    {write("app/api.py", apiPy), hang(at), done("notes() is there.")},
		})
		if waits {
			b.model.scripts[leadName] = append([]step{write("README.md", "Notes\n")}, b.model.scripts[leadName]...)
		}
		b.model.proposal = hang(asks)
		b.user.answer = func(string, interaction.Question) interaction.Answer {
			return interaction.Answer{Choice: interaction.ChoiceApprove}
		}
		team := b.start(card("api"))
		ctx, stop := context.WithCancel(t.Context())
		again, stopAgain := context.WithCancel(t.Context())
		go func() { <-at; stop(); <-asks; stopAgain() }()
		err := team.Run(ctx, "Make it.", func(bool) (context.Context, bool) { return again, true })
		if !errors.Is(err, context.Canceled) || len(b.user.asked) != 0 {
			t.Fatalf("the turn ended with %v after %q", err, b.user.kinds())
		}
		b.status(team, map[string]Status{"api-1": Paused})
		b.goOn(team)
		b.status(team, map[string]Status{"api-1": Joined})
		b.has(map[string]string{"app/api.py": apiPy})
	}
}

// A worker finds the files of its own tries again after a stop. They are never joined.
func TestTriesStayAfterAStop(t *testing.T) {
	at := make(chan struct{})
	b := newBench(t, sample, map[string][]step{
		leadName: {agree("", nil), give(order{"id": "api-1", "worker": "api", "goal": "Make app/api.py."}), joins("true")},
		"api": {write("scratch/old.txt", "old"), shell("rm scratch/old.txt && echo 'my try' > scratch/try.txt && echo k > scratch/.env"), hang(at),
			shell("ls -A scratch; cat scratch/try.txt"), write("app/api.py", apiPy), done("notes() is there.")},
	})
	team := b.start(card("api"))
	ctx, stop := context.WithCancel(t.Context())
	go func() { <-at; stop() }()
	_ = team.Run(ctx, "Make it.", nil)
	b.goOn(team)
	if saw := strings.Join(b.model.results("api"), "\n"); !strings.Contains(saw, "try.txt\nmy try") || strings.Contains(saw, "old.txt\n") || strings.Contains(saw, ".env\n") {
		t.Errorf("the worker saw %s", saw)
	}
	b.status(team, map[string]Status{"api-1": Joined})
	if k := team.Snapshot().task("api-1"); strings.Join(k.Files, " ") != "app/api.py" {
		t.Errorf("joined were %v", k.Files)
	}
}
