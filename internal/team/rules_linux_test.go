package team

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/limits"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/sandbox"
	"github.com/SniksaX/Konsolai/internal/testsupport/grow"
	"github.com/SniksaX/Konsolai/internal/tools"
)

func TestCard(t *testing.T) {
	const good = `
name: shop-team
goal: Make the shop.
lead: {model: big}
workers:
  - {name: api, role: Makes the API., model: small, effort: low, money: 1}
  - {name: look, model: small, tools: [read_file, list_dir]}
limits: {money: 5, workers: 3, tries: 2}
`
	c, err := ParseCard([]byte(good))
	if err != nil || c.Workers[0].Money != 1 || c.Limits.Tries != 2 {
		t.Fatalf("%+v %v", c, err)
	}
	for change, want := range map[string]string{
		"money: 5>mony: 5":                               "mony",
		"money: 5>money: 0":                              "limits.money",
		"money: 5>money: .nan":                           "limits.money",
		"money: 1}>money: .nan}":                         "money of api",
		"workers: 3>workers: 1":                          "2 workers",
		"workers: 3>workers: 99":                         "limits.workers",
		"name: look>name: api":                           "is taken",
		"name: look>name: lead":                          "is taken",
		"name: look>name: ../up":                         "small letters",
		"{model: big}>{}":                                "lead has no model",
		"list_dir]>web_fetch]":                           "can see the project and reads what strangers write",
		"[read_file, list_dir]>[web_fetch, send]":        "it can have only tools for that", // an unknown tool acts outside
		"{model: big}>{model: big, tools: [web_search]}": "lead can see the project",
	} {
		from, to, _ := strings.Cut(change, ">")
		_, err := ParseCard([]byte(strings.Replace(good, from, to, 1)))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", change, err)
		}
	}
	provider := func(m string) string { return map[string]string{"small": "one.example", "far": "two.example"}[m] }
	approved := map[string]bool{"one.example": true}
	for change, want := range map[string]string{
		"money: 5>money: 4":                                             "",
		"role: Makes the API.>role: Makes all.":                         "",
		"money: 5>money: 6":                                             "money for the run",
		"tries: 2>tries: 3":                                             "tries",
		"workers: 3>workers: 4":                                         "workers",
		"effort: low, money: 1>effort: low":                             "more money for api",
		"model: small, tools>model: far, tools":                         "a new provider: two.example",
		"list_dir]>list_dir, run_shell]":                                "more access for look: run_shell",
		"limits:>  - {name: new, model: small}\nlimits:":                "",
		"limits:>  - {name: new, model: small, tools: [send]}\nlimits:": "more access for the new worker new",
		"[read_file, list_dir]>[web_fetch]":                             "more access for look: web_fetch",
	} {
		from, to, _ := strings.Cut(change, ">")
		next, err := ParseCard([]byte(strings.Replace(good, from, to, 1)))
		if err != nil {
			t.Fatalf("%s: %v", change, err)
		}
		got := strings.Join(c.asks(next, provider, approved), "; ")
		if want == "" && got != "" || !strings.Contains(got, want) {
			t.Errorf("%s asks %q, want %q", change, got, want)
		}
	}
}

func TestCircles(t *testing.T) {
	b := newBench(t, sample, nil)
	team := b.start(card("a", "b"))
	if _, err := team.Give([]Order{{ID: "x", Worker: "a", Goal: "g"}}); err == nil || !strings.Contains(err.Error(), "agreement first") {
		t.Errorf("a task without an agreement: %v", err)
	}
	if _, err := team.Agree(Agreement{Sections: []Section{{Name: "n", Text: "t"}}, Check: "a; b"}); err == nil {
		t.Error("a check whose exit code says nothing was taken")
	}
	if _, err := team.Agree(Agreement{Sections: []Section{{Name: "n", Text: "t"}}}); err != nil {
		t.Fatal(err)
	}
	for want, orders := range map[string][]Order{
		"x needs y needs x":       {{ID: "x", Worker: "a", Goal: "g", Needs: []string{"y"}}, {ID: "y", Worker: "b", Goal: "g", Needs: []string{"x"}}},
		"x needs x":               {{ID: "x", Worker: "a", Goal: "g", Needs: []string{"x"}}},
		"needs z, which does not": {{ID: "x", Worker: "a", Goal: "g", Needs: []string{"z"}}},
		"no worker c":             {{ID: "x", Worker: "c", Goal: "g"}},
		"no worker lead":          {{ID: "x", Worker: "lead", Goal: "g"}},
	} {
		if _, err := team.Give(orders); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q, got %v", want, err)
		}
	}
	if n := len(team.Snapshot().Tasks); n != 0 {
		t.Errorf("%d refused tasks stayed", n)
	}
	// Nobody is at work, so a wait ends at once.
	ctx, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()
	if out, err := team.Wait(ctx); err != nil || !strings.Contains(out, "nothing to wait for") {
		t.Errorf("%q %v", out, err)
	}
}

// A new task takes the place of a failed one, and what waited for it goes on. An
// agreement that changes reaches the worker it is about, and only that one.
func TestInsteadAndAgreement(t *testing.T) {
	var team *Team
	changed := make(chan struct{})
	b := newBench(t, sample, map[string][]step{
		leadName: {agree("", nil),
			give(order{"id": "one", "worker": "a", "goal": "Try."}, order{"id": "two", "worker": "b", "goal": "After it.", "needs": []string{"one"}}, order{"id": "free", "worker": "c", "goal": "Alone."}),
			do("team_wait", obj{}),
			then(func() {}, do("team_agree", obj{"sections": []obj{{"name": "API", "text": "app/api.py has notes(), which returns a list of texts."}, {"name": "Port", "text": "The port is 4000.", "for": []string{"c"}}}})),
			then(func() { close(changed) }, give(order{"id": "three", "worker": "a", "goal": "Try another way.", "instead": "one"})), joins("true")},
		"a": {do(cannotName, obj{"why": "it is locked"}), write("a.txt", "a\n"), done("a.txt is there.")},
		"b": {write("b.txt", "b\n"), done("b.txt is there.")},
		"c": {func(asked) llm.Message { <-changed; return call("write_file", obj{"path": "c.txt", "content": "c\n"}) }, done("c.txt is there.")},
	})
	team = b.run(card("a", "b", "c"))
	b.status(team, map[string]Status{"one": Failed, "two": Joined, "three": Joined, "free": Joined})
	has := func(who, text string) bool {
		calls := b.model.calls(who)
		return slices.ContainsFunc(calls[len(calls)-1].Messages, func(m llm.Message) bool { return strings.Contains(m.Content, text) })
	}
	if !has("c", "The agreement of the team changed. This is version 2.") || !has("c", "The port is 4000.") {
		t.Error("c was not told about the change")
	}
	if has("a", "4000") || has("b", "4000") {
		t.Error("a change that is only about c was told to others")
	}
}

// Everything a copy can hold that is not plain work: deleted files and folders, the
// execute bit, links, ignored files, packages and caches.
func TestWhatIsShared(t *testing.T) {
	files := map[string]string{"old/a.txt": "a\n", "old/b.txt": "b\n", "gone.txt": "x\n", "run.sh": "echo\n", ".gitignore": "*.log\n", "keep.txt": "k\n"}
	b := newBench(t, files, map[string][]step{
		leadName: {agree("", nil), give(order{"id": "one", "worker": "a", "goal": "Change much."}, order{"id": "two", "worker": "a", "goal": "Look.", "needs": []string{"one"}}), joins("true")},
		"a": {shell("rm -r old gone.txt && mkdir old && echo new > old/c.txt && chmod +x run.sh && ln -s keep.txt link && echo l > x.log && mkdir -p node_modules/p __pycache__ && echo p > node_modules/p/i.js && echo c > __pycache__/m.pyc && echo n > 'a b\"c.txt'"),
			done("Done."), shell("ls old run.sh gone.txt link x.log; cat old/c.txt 'a b\"c.txt'"), done("Seen.")},
	})
	team := b.run(card("a"))
	k := team.Snapshot().task("one")
	if got, want := strings.Join(k.Files, " "), `a b"c.txt gone.txt old/a.txt old/b.txt old/c.txt run.sh`; got != want {
		t.Errorf("shared %q, want %q", got, want)
	}
	if got := strings.Join(k.Left, " "); !strings.Contains(got, "link (a link)") || !strings.Contains(got, "x.log (named in .gitignore)") || !strings.Contains(got, "node_modules (installed packages)") {
		t.Errorf("left out %q", got)
	}
	if fi, err := os.Stat(filepath.Join(b.project, "run.sh")); err != nil || fi.Mode()&0o100 == 0 {
		t.Errorf("the execute bit is lost: %v %v", fi, err)
	}
	for rel, there := range map[string]bool{"old/a.txt": false, "gone.txt": false, "old/c.txt": true, "keep.txt": true, `a b"c.txt`: true} {
		if _, err := os.Stat(filepath.Join(b.project, rel)); (err == nil) != there {
			t.Errorf("%s: %v", rel, err)
		}
	}
}

// The rules of a try-first turn send what only a test needs to the scratch folder.
// The members have one too, and nothing of it is shared.
func TestScratchFolder(t *testing.T) {
	b := newBench(t, sample, map[string][]step{
		leadName: {agree("", nil), give(order{"id": "one", "worker": "a", "goal": "Add the page."}), joins("true")},
		"a": {do("run_shell", obj{"command": "echo jar > cookies.txt && pwd", "cwd": "scratch"}), do("run_shell", obj{"command": "cat cookies.txt", "cwd": "scratch"}),
			write("scratch/try.txt", "try\n"), write("page.txt", "page\n"), done("Done.")},
	})
	team := b.run(card("a"))
	if got := strings.Join(b.model.results("a"), "\n"); !strings.Contains(got, "/tmp/scratch") || !strings.Contains(got, "jar") {
		t.Errorf("the scratch folder does not work:\n%s", got)
	}
	if k := team.Snapshot().task("one"); strings.Join(k.Files, " ") != "page.txt" || len(k.Left) != 1 || !strings.HasPrefix(k.Left[0], "scratch (only for tries") {
		t.Errorf("shared %q, left out %q", k.Files, k.Left)
	}
}

// A worker that never solves it ends after the tries of the card.
func TestTries(t *testing.T) {
	b := newBench(t, sample, map[string][]step{
		leadName: {agree(unittest, nil), give(order{"id": "one", "worker": "a", "goal": "Break it."}), joins(unittest)},
		"a":      {write("app/names.py", "TITLE = ''\n"), done("Done.")},
	})
	team := b.run(card("a"))
	k := team.Snapshot().task("one")
	if k.Status != Failed || k.Tries != 3 || !strings.Contains(k.Why, "then the check fails") {
		t.Errorf("%+v", k)
	}
	if readFile(t, b.project, "app/names.py") != sample["app/names.py"] {
		t.Error("the broken file reached the project")
	}
}

// The user changes a file while the team works on it. The end shows a conflict and
// does not write over it.
func TestUserChangesToo(t *testing.T) {
	b := newBench(t, sample, nil)
	b.model.scripts = map[string][]step{
		leadName: {agree("", nil), give(order{"id": "one", "worker": "a", "goal": "New title."}), joins("true")},
		"a": {write("app/names.py", "TITLE = 'Team'\n"), then(func() {
			writeFiles(t, b.project, map[string]string{"app/names.py": "TITLE = 'User'\n"})
		}, done("Done."))},
	}
	team := b.start(card("a"))
	_ = team.Run(t.Context(), "Make it.", nil)
	if got := readFile(t, b.project, "app/names.py"); got != "TITLE = 'User'\n" {
		t.Errorf("the change of the user is lost: %q", got)
	}
}

// An unknown tool asks each time, and one yes is not a yes for the next call: what
// it answered can come from a stranger.
func TestUnknownTool(t *testing.T) {
	var list []string
	b := newBench(t, sample, map[string][]step{
		leadName: {agree("", nil), do("what_is_it", obj{"text": "one"}), do("what_is_it", obj{"text": "two"}), done("Done.")}})
	b.opts.MoreTools = []tools.Tool{sent{&list}.tool("what_is_it")}
	c := card("a")
	c.Lead.Tools = []string{"what_is_it"}
	team := b.run(c)
	if len(list) != 1 || b.user.kinds() != "lead:host_command" {
		t.Errorf("%v ran, and the user was asked %s", list, b.user.kinds())
	}
	if s := team.Snapshot(); !s.Strangers[leadName] {
		t.Error("the answer of an unknown tool must count as text of a stranger")
	}
}

// The lead changes the card: inside the limits at once, over them only with the yes.
func TestLeadChangesCard(t *testing.T) {
	b := newBench(t, sample, nil)
	b.user.answer = func(string, interaction.Question) interaction.Answer {
		return interaction.Answer{Choice: interaction.ChoiceReject}
	}
	team := b.start(card("a"))
	text := func(money string) []byte {
		return []byte("{name: sample-team, goal: g, lead: {model: test}, workers: [{name: a, model: test}, {name: b, model: test}], limits: {money: " + money + ", workers: 4, tries: 3}}")
	}
	if _, err := team.ChangeCard(t.Context(), text("100")); err != nil || len(b.user.asked) != 0 || len(team.Snapshot().Card.Workers) != 2 {
		t.Errorf("a change inside the limits: %v, %d questions", err, len(b.user.asked))
	}
	if _, err := team.ChangeCard(t.Context(), text("200")); err == nil || len(b.user.asked) != 1 || team.Snapshot().Card.Limits.Money != 100 {
		t.Errorf("more money without the yes: %v, %d questions", err, len(b.user.asked))
	}
}

// The memory limit is one for all copies: one command fits alone, and three
// together do not. The race detector doubles what the program needs.
func TestOneMemoryLimit(t *testing.T) {
	b := newBench(t, nil, nil)
	grow.Copy(t, b.project)
	b.opts.Engine = sandbox.New(sandbox.Options{Dir: tempDir(t), Limits: limits.New(limits.Options{Max: 220 << 20})})
	if s := b.opts.Engine.Status(t.Context()); s.State != sandbox.Active {
		t.Skip(s.Reason)
	}
	team := b.start(card("a"))
	stopped := func(copies int) (n int) {
		ends := make(chan error, copies)
		for range copies {
			box := team.box(t.Context(), sandbox.Turn{Throwaway: true}, true)
			defer box.Close()
			go func() {
				_, err := box.Run(t.Context(), sandbox.Command{Line: "GROW_MB=90 GROW_HOLD=1 timeout 3 ./grow"})
				ends <- err
			}()
		}
		for range copies {
			err := <-ends
			var stop *limits.Stop
			if errors.As(err, &stop) {
				n++
			} else if err != nil {
				t.Error(err)
			}
		}
		return n
	}
	if n := stopped(1); n != 0 {
		t.Error("one alone must fit")
	}
	if n := stopped(3); n == 0 {
		t.Error("three together must not fit")
	}
}

// A worker that finishes with the conflict still in the file has not finished.
func TestOpenConflict(t *testing.T) {
	b := newBench(t, sample, map[string][]step{
		leadName: {agree("", nil), give(order{"id": "one", "worker": "a", "goal": "Title."}), do("team_wait", obj{}), write("app/names.py", "TITLE = 'Lead'\n"), joins("true")},
		"a":      {write("app/names.py", "TITLE = 'A'\n"), done("Done."), done("I did not look."), write("app/names.py", "TITLE = 'Both'\n"), done("Solved.")},
	})
	team := b.run(card("a"))
	k := team.Snapshot().task("one")
	if k.Status != Joined || k.Tries != 2 {
		t.Errorf("%+v", k)
	}
	if got := readFile(t, b.project, "app/names.py"); got != "TITLE = 'Both'\n" {
		t.Errorf("the project has %q", got)
	}
	told := false
	for _, a := range b.model.calls("a") {
		told = told || strings.Contains(a.last().Content, "still have both versions")
	}
	if !told {
		t.Error("the worker was not told that the marks are still there")
	}
}

// Models are mixed after a yes for each provider: a question names who works there,
// and each member's words go to its own provider only.
func TestMixedModels(t *testing.T) {
	b := newBench(t, sample, map[string][]step{
		leadName: {agree("", nil), give(order{"id": "one", "worker": "a", "goal": "Make a.txt."}), joins("true")}})
	other := newModel(t, map[string][]step{"a": {write("a.txt", "a\n"), done("Done.")}})
	usual := b.opts.Model
	b.opts.Provider = func(name string) string { return map[string]string{"test": "one.example", "far": "two.example"}[name] }
	b.opts.Model = func(name, effort string) (Model, error) {
		m, err := usual(name, effort)
		if name == "far" {
			m.Client = llm.New(other.url, "test")
		}
		m.Provider, m.Price = b.opts.Provider(name), event.Pricing{Remote: true, PriceIn: 1, PriceOut: 1}
		return m, err
	}
	c := card("a")
	c.Workers[0].Model = "far"
	team := b.run(c)
	b.status(team, map[string]Status{"one": Joined})
	if b.user.kinds() != "lead:host_command lead:host_command lead:keep_files" {
		t.Errorf("the user was asked %s", b.user.kinds())
	}
	if q := b.user.asked[1]; !strings.Contains(q.Title, "two.example") || q.Detail != "a (far)" {
		t.Errorf("the question about the second provider: %q %q", q.Title, q.Detail)
	}
	if len(b.model.calls("a")) != 0 || len(other.calls(leadName)) != 0 || len(other.calls("a")) == 0 {
		t.Error("a member's words went to the wrong provider")
	}
}
