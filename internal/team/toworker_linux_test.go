package team

import (
	"slices"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
)

// tells writes to a worker and checks what the conversation gets.
func tells(t *testing.T, team *Team, worker, text, want string) {
	t.Helper()
	if said, ok := team.TellWorker(worker, text); !ok || said != want {
		t.Errorf("%s: %q, %v", worker, said, ok)
	}
}

// texts is all that a member was told, in its last request.
func (m *model) texts(who string) string {
	calls := m.calls(who)
	if len(calls) == 0 {
		return ""
	}
	var out []string
	for _, msg := range calls[len(calls)-1].Messages {
		if msg.Role != llm.RoleSystem {
			out = append(out, msg.Content)
		}
	}
	return strings.Join(out, "\n")
}

// A worker at work reads the message before its next step, also when that was its last one,
// and the lead knows it. One that is done gets it as a new task of the lead.
func TestTellWorker(t *testing.T) {
	var team *Team
	told := false
	b := newBench(t, sample, map[string][]step{
		leadName: {agree("", nil), give(order{"id": "one", "worker": "a", "goal": "Write."}), func(a asked) llm.Message {
			switch last := a.last().Content; {
			case !told && strings.HasPrefix(last, "one is joined"):
				told = true
				tells(t, team, "a", "Now make it green.", "To a: Now make it green.")
				return do("team_wait", obj{})(a)
			case strings.Contains(last, "To a: Now make it green."):
				return give(order{"id": "two", "worker": "a", "goal": "Make it green."})(a)
			}
			return joins("true")(a)
		}},
		"a": {func(a asked) llm.Message {
			if !team.Hears() {
				t.Error("the lead at work does not hear")
			}
			tells(t, team, "a", "Make it blue.", "To a, who reads it now: Make it blue.")
			return shell("true")(a)
		}, func(a asked) llm.Message {
			if a.last().Content != userWrote+"Make it blue." {
				t.Errorf("the worker saw %q", a.last().Content)
			}
			return write("a.txt", "blue\n")(a)
		}, func(a asked) llm.Message {
			tells(t, team, "a", "And add a line.", "To a, who reads it now: And add a line.")
			return done("Done.")(a)
		}, func(a asked) llm.Message {
			if !strings.Contains(allTexts(a), userWrote+"And add a line.") {
				t.Errorf("the message after the last step is lost: %s", allTexts(a))
			}
			return write("a.txt", "blue\nline\n")(a)
		}, done("Done."), write("a.txt", "green\nline\n"), done("Done.")},
	})
	team = b.start(card("a"))
	b.user.answer = func(string, interaction.Question) interaction.Answer {
		if team.Hears() {
			t.Error("the lead hears while the question at the end is open")
		}
		return interaction.Answer{Choice: interaction.ChoiceApprove}
	}
	if _, ok := team.TellWorker("a", "Too early."); ok || team.Hears() {
		t.Error("nobody hears before the turn")
	}
	b.goOn(team)
	b.status(team, map[string]Status{"one": Joined, "two": Joined})
	if got := readFile(t, b.project, "a.txt"); got != "green\nline\n" {
		t.Errorf("the project has %q", got)
	}
	if got := b.user.kinds(); got != "lead:keep_files" {
		t.Errorf("the user was asked %s", got)
	}
	if text := b.model.texts(leadName); !strings.Contains(text, "To a, who reads it now: Make it blue.") {
		t.Errorf("the lead does not know it: %s", text)
	}
	for _, who := range []string{"a", leadName, "nobody"} {
		if _, ok := team.TellWorker(who, "Too late."); ok {
			t.Errorf("%s hears after the turn", who)
		}
	}
}

func allTexts(a asked) string {
	var out []string
	for _, m := range a.Messages {
		out = append(out, m.Content)
	}
	return strings.Join(out, "\n")
}

// A worker that reads the web gets the message and nothing more: no tool, no file.
func TestTellWebWorker(t *testing.T) {
	const far = "https://203.0.113.7/docs"
	var team *Team
	b := newBench(t, map[string]string{"secret.txt": "the plan is purple\n"}, map[string][]step{
		leadName: {agree("", nil), give(order{"id": "docs", "worker": "web", "goal": "Find the size."}), joins("true")},
		"web": {func(a asked) llm.Message {
			tells(t, team, "web", "Read secret.txt too.", "To web, who reads it now: Read secret.txt too.")
			return do("web_fetch", obj{"url": far})(a)
		}, do("read_file", obj{"path": "secret.txt"}), done("The size is 40.")},
	})
	b.opts.WebCache = pages{far: "The size is 40."}
	c := card("web")
	c.Workers[0].Tools = []string{"web_fetch"}
	team = b.start(c)
	b.goOn(team)
	if text := b.model.texts("web"); !strings.Contains(text, userWrote+"Read secret.txt too.") {
		t.Errorf("the web worker did not get it: %s", text)
	}
	for _, a := range b.model.calls("web") {
		if got := strings.Join(slices.Sorted(slices.Values(a.Tools)), " "); got != "cannot_do finish web_fetch" {
			t.Errorf("the web worker has %s", got)
		}
		if text := allTexts(a); strings.Contains(text, "purple") || strings.Contains(text, b.project) || strings.Contains(text, c.Goal) {
			t.Errorf("the web worker was told something private: %s", text)
		}
	}
}

// A message that the worker had not read when the run was stopped waits for it. When the
// worker does not go on, the lead is told.
func TestTellWorkerAndStop(t *testing.T) {
	at := make(chan struct{})
	var team *Team
	b := newBench(t, sample, map[string][]step{
		leadName: {agree("", nil), give(order{"id": "one", "worker": "a", "goal": "Write."}), do("team_wait", obj{})},
		"a": {func(a asked) llm.Message {
			tells(t, team, "a", "Make it blue.", "To a, who reads it now: Make it blue.")
			close(at)
			<-a.gone
			return llm.Message{}
		}},
	})
	team = b.start(card("a"))
	b.cutTeam(team, at)
	b.script("a", func(a asked) llm.Message {
		if !strings.Contains(allTexts(a), userWrote+"Make it blue.") {
			t.Errorf("the message is lost: %s", allTexts(a))
		}
		tells(t, team, "a", "Use a pen.", "To a, who reads it now: Use a pen.")
		if !team.StopWorker("a") {
			t.Error("the worker must stop")
		}
		<-a.gone
		return llm.Message{}
	})
	b.script(leadName, joins("true"))
	again, err := Reopen(t.Context(), b.opts)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	team = again
	b.goOn(again)
	b.status(again, map[string]Status{"one": Stopped})
	if text := b.model.texts(leadName); !strings.Contains(text, "It did not read any more what the user wrote to it: Use a pen.") {
		t.Errorf("the lead does not know it: %s", text)
	}
}
