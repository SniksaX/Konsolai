package team

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/llm"
)

const (
	apiPy  = "def notes():\n    return ['first', 'second']\n"
	pagePy = "from app import api, names\n\ndef page():\n    return '<h1>' + names.TITLE + '</h1>' + ''.join('<p>' + n + '</p>' for n in api.notes())\n"
	testPy = "import unittest\nfrom app import api\n\nclass Api(unittest.TestCase):\n    def test_notes(self):\n        self.assertEqual(api.notes()[0], 'first')\n"
	seePy  = "import unittest\nfrom app import page\n\nclass Page(unittest.TestCase):\n    def test_page(self):\n        self.assertIn('<p>first</p>', page.page())\n"
)

// meet lets n members be in their call at the same time, or fails.
func meet(t *testing.T, n int) func() {
	var all sync.WaitGroup
	all.Add(n)
	return func() {
		all.Done()
		met := make(chan struct{})
		go func() { all.Wait(); close(met) }()
		select {
		case <-met:
		case <-time.After(30 * time.Second):
			t.Error("the workers did not work at the same time")
		}
	}
}

// Point a: two workers write at the same time. The third sleeps without a model
// call until the API is joined, and then finishes.
func TestTwoWorkAndOneSleeps(t *testing.T) {
	for _, git := range []bool{true, false} {
		name := map[bool]string{true: "git", false: "no git"}[git]
		t.Run(name, func(t *testing.T) {
			together := meet(t, 2)
			b := newBench(t, sample, map[string][]step{
				leadName: {agree(unittest, map[string]string{"app/api.py": "api", "app/page.py": "page", "tests": "tests"}),
					give(order{"id": "page-1", "worker": "page", "goal": "Make app/page.py.", "needs": []string{"api-1"}},
						order{"id": "api-1", "worker": "api", "goal": "Make app/api.py."},
						order{"id": "tests-1", "worker": "tests", "goal": "Test the API.", "needs": []string{}}),
					joins(unittest)},
				"api":   {then(together, write("app/api.py", apiPy)), done("notes() is there.")},
				"tests": {then(together, write("tests/test_api.py", testPy)), done("The test needs app/api.py.")},
				"page":  {do("read_file", obj{"path": "app/api.py"}), write("app/page.py", pagePy), write("tests/test_page.py", seePy), shell(unittest), done("The page shows the notes.")},
			})
			if git {
				gitInit(t, b.project)
			}
			before := treeHash(t, b.project)
			team := b.start(card("api", "page", "tests"))
			seen := false
			team.o.Ask = func(ctx context.Context, who string, q question) (answer, error) {
				if treeHash(t, b.project) != before {
					t.Error("the project changed before the user said yes")
				}
				seen = true
				return b.user.ask(ctx, who, q)
			}
			b.goOn(team)
			b.status(team, map[string]Status{"api-1": Joined, "tests-1": Joined, "page-1": Joined})
			if !seen || b.user.kinds() != "lead:keep_files" {
				t.Errorf("the user must get one question, and got %q", b.user.kinds())
			}
			if readFile(t, b.project, "app/api.py") != apiPy || readFile(t, b.project, "app/page.py") != pagePy || readFile(t, b.project, "tests/test_page.py") != seePy {
				t.Error("the kept files are not what the workers wrote")
			}
			if !afterDone(b.model) {
				t.Error("page called the model before the API was done and given to join")
			}
			if got := b.model.results("page"); !strings.Contains(got[0], "def notes") {
				t.Errorf("page must see the joined API, and saw %s", got[0])
			}
		})
	}
}

// afterDone reports that page made its first request only after the lead had read
// that the API is done, which is when it calls team_join.
func afterDone(m *model) bool {
	join, page := -1, -1
	for i, a := range m.calls("") {
		if a.Who == leadName && join < 0 && a.lastCall() != "" && strings.Contains(a.last().Content, "api-1 (api): done") {
			join = i
		}
		if a.Who == "page" && page < 0 {
			page = i
		}
	}
	return join >= 0 && page > join
}

// Point b: two workers change the same line. The second join finds it, and that
// worker solves it with both versions before it.
func TestConflict(t *testing.T) {
	together := meet(t, 2)
	b := newBench(t, sample, map[string][]step{
		leadName: {agree(unittest, nil), give(order{"id": "one", "worker": "a", "goal": "Say whose notes."}, order{"id": "two", "worker": "b", "goal": "Say which notes."}), joins(unittest)},
		"a":      nil, "b": nil,
	})
	solve := func(own string) []step {
		return []step{then(together, write("app/names.py", own)), done("The title is new."), func(a asked) llm.Message {
			switch a.lastCall() {
			case "finish":
				return call("read_file", obj{"path": "app/names.py"})
			case "read_file":
				if last := a.last().Content; !strings.Contains(last, "My Notes") || !strings.Contains(last, "All Notes") || !strings.Contains(last, "<<<<<<<") {
					t.Errorf("the worker must see both versions, and saw %s", last)
				}
				return call("write_file", obj{"path": "app/names.py", "content": "TITLE = 'All My Notes'\n"})
			}
			return call("finish", obj{"summary": "Both are in."})
		}}
	}
	b.model.scripts["a"], b.model.scripts["b"] = solve("TITLE = 'My Notes'\n"), solve("TITLE = 'All Notes'\n")
	team := b.run(card("a", "b"))
	b.status(team, map[string]Status{"one": Joined, "two": Joined})
	s := team.Snapshot()
	if s.Tasks[0].Tries+s.Tasks[1].Tries != 1 {
		t.Errorf("one task must come back once: %+v %+v", s.Tasks[0], s.Tasks[1])
	}
	if got := readFile(t, b.project, "app/names.py"); got != "TITLE = 'All My Notes'\n" {
		t.Errorf("the project has %q", got)
	}
	if text := strings.Join(b.model.results(leadName), "\n"); !strings.Contains(text, "somebody else changed the same lines, and that is joined already: app/names.py") {
		t.Error("the lead was not told about the conflict")
	}
}

// Point c: one renames a function, the other uses the old name in another file.
// Git sees no conflict; the check does.
func TestCheckAfterJoin(t *testing.T) {
	files := map[string]string{"app/api.py": apiPy, "tests/test_api.py": testPy}
	for rel, text := range sample {
		files[rel] = text
	}
	together := meet(t, 2)
	rename := strings.ReplaceAll(testPy, "notes()", "all_notes()")
	b := newBench(t, files, map[string][]step{
		leadName: {agree(unittest, nil), give(order{"id": "rename", "worker": "api", "goal": "Call it all_notes."}, order{"id": "page-1", "worker": "page", "goal": "Make the page."}), joinFirst("rename", unittest)},
		"api":    {then(together, write("app/api.py", strings.ReplaceAll(apiPy, "notes()", "all_notes()"))), write("tests/test_api.py", rename), done("Renamed.")},
		"page": {then(together, write("app/page.py", pagePy)), write("tests/test_page.py", seePy), shell(unittest), done("The page is there."),
			func(a asked) llm.Message {
				if text := a.last().Content; a.lastCall() == "finish" && (!strings.Contains(text, "then the check fails") || !strings.Contains(text, "has no attribute 'notes'")) {
					t.Errorf("the worker must get the reason, and got %s", text)
				}
				return call("write_file", obj{"path": "app/page.py", "content": strings.ReplaceAll(pagePy, "notes()", "all_notes()")})
			}, shell(unittest), done("It uses the new name.")},
	})
	team := b.run(card("api", "page"))
	b.status(team, map[string]Status{"rename": Joined, "page-1": Joined})
	if k := team.Snapshot().task("page-1"); k.Tries != 1 {
		t.Errorf("page-1 must come back once, and has %d tries", k.Tries)
	}
	if !strings.Contains(readFile(t, b.project, "app/page.py"), "all_notes()") {
		t.Error("the broken page is in the project")
	}
}

// joinFirst is joins, but that task is joined before any other.
func joinFirst(id, check string) step {
	rest, ok := joins(check), false
	return func(a asked) llm.Message {
		if !ok {
			if strings.Contains(a.last().Content, "- "+id+" (") && strings.Contains(a.last().Content, "): done") {
				for _, d := range doneTask.FindAllStringSubmatch(a.last().Content, -1) {
					if d[1] == id {
						ok = true
						return call("team_join", obj{"task": id})
					}
				}
			}
			return call("team_wait", obj{})
		}
		return rest(a)
	}
}

// Point d: one worker gives up, one is stopped by the user, and one passes its
// money limit. What needs them is told, and the rest is joined.
func TestFailStopMoney(t *testing.T) {
	hang := make(chan struct{})
	b := newBench(t, sample, map[string][]step{
		leadName: {agree(unittest, nil), give(
			order{"id": "bad", "worker": "fails", "goal": "Do what cannot be done."},
			order{"id": "long", "worker": "stopped", "goal": "Take long."},
			order{"id": "dear", "worker": "rich", "goal": "Use much."},
			order{"id": "good", "worker": "good", "goal": "Make app/api.py."},
			order{"id": "after", "worker": "good", "goal": "Needs a failed one.", "needs": []string{"bad"}},
			order{"id": "last", "worker": "good", "goal": "Needs that one.", "needs": []string{"after"}}), joins(unittest)},
		"fails": {do(cannotName, obj{"why": "there is no such thing"})},
		"stopped": {write("app/half.py", "x = 1\n"), func(a asked) llm.Message {
			close(hang)
			time.Sleep(3 * time.Second)
			return call("finish", obj{"summary": "late"})
		}},
		"rich": {write("app/dear.py", "x = 1\n"), write("app/dear.py", "x = 2\n"), write("app/dear.py", "x = 3\n"), done("never")},
		"good": {write("app/api.py", apiPy), done("It is there.")},
	})
	priced(&b.opts, "models.example", 1000) // 100 tokens are 0.1 dollars
	c := card("fails", "stopped", "rich", "good")
	c.Workers[2].Money = 0.25
	team := b.start(c)
	go func() {
		<-hang
		if !team.Stop("long") {
			t.Error("the task could not be stopped")
		}
	}()
	b.goOn(team)
	b.status(team, map[string]Status{"bad": Failed, "long": Stopped, "dear": Failed, "good": Joined, "after": Blocked, "last": Blocked})
	s := team.Snapshot()
	for id, want := range map[string]string{"bad": "no such thing", "long": "the user stopped it", "dear": "money limit", "after": "it needs bad, which failed", "last": "it needs after, which blocked"} {
		if k := s.task(id); !strings.Contains(k.Why, want) {
			t.Errorf("%s says %q, want %q", id, k.Why, want)
		}
	}
	if got := s.Spent["rich"]; got > 0.25 || got < 0.1 {
		t.Errorf("rich used %v dollars of 0.25", got)
	}
	if text := strings.Join(b.model.results(leadName), "\n"); !strings.Contains(text, "after: cannot start") || !strings.Contains(text, "last: cannot start") {
		t.Error("the lead was not told about the tasks that wait")
	}
	if b.user.kinds() != "lead:host_command lead:keep_files" {
		t.Errorf("the user was asked %s", b.user.kinds())
	}
	if readFile(t, b.project, "app/api.py") != apiPy {
		t.Error("the good work is not in the project")
	}
}
