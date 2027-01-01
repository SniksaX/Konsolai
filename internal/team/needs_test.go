package team

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A task that names a file which another worker has yet to make is asked about once.
func TestUnsaidNeeds(t *testing.T) {
	c := card("design", "front", "api")
	for name, tc := range map[string]struct {
		goal, needs string
		before      Status // of the task of the designer
		want        string
	}{
		"names a file":        {"Build index.html with design/tokens.css.", "", Waiting, "front names design/tokens.css, which design makes in look"},
		"end of a sentence":   {"Read ./design/system.md.", "", Working, "design/system.md, which design makes in look"},
		"says the need":       {"Build it with design/tokens.css.", "look", Waiting, ""},
		"needs it over api":   {"Build it with design/tokens.css.", "api", Waiting, ""},
		"is there already":    {"Build it with design/tokens.css.", "", Joined, ""},
		"will never be there": {"Build it with design/tokens.css.", "", Failed, ""},
		"its own file":        {"Build web/index.html.", "", Waiting, ""},
		"nobody's file":       {"Read README.md and e.g. the docs.", "", Waiting, ""},
	} {
		t.Run(name, func(t *testing.T) {
			s := &State{Card: c, Agreement: Agreement{Version: 1, Owners: map[string]string{"design/": "design", "web": "front", "api": "api"}}, Tasks: []*Task{
				{ID: "look", Worker: "design", Goal: "The design.", Status: tc.before},
				{ID: "api", Worker: "api", Goal: "The data.", Status: Waiting, Needs: []string{"look"}},
			}}
			team := &Team{st: s}
			o := Order{ID: "front", Worker: "front", Goal: tc.goal}
			if tc.needs != "" {
				o.Needs = []string{tc.needs}
			}
			_, err := team.give(s, []Order{o})
			if tc.want == "" {
				if err != nil && !strings.Contains(err.Error(), "which failed") {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) || len(s.Tasks) != 2 {
				t.Fatalf("%v, and there are %d tasks", err, len(s.Tasks))
			}
			if _, err := team.give(s, []Order{o}); err != nil || len(s.Tasks) != 3 {
				t.Errorf("the second time: %v, and there are %d tasks", err, len(s.Tasks))
			}
		})
	}
}

// Only a worker that changes files can own one, and a goal that asks another one for a file is
// asked about once.
func TestWhoMakesFiles(t *testing.T) {
	c := card("site", "plan")
	c.Workers[0].May, c.Workers[1].May = MayChange, MayRead
	project := t.TempDir()
	if err := os.WriteFile(filepath.Join(project, "there.md"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	s := &State{Card: c, Agreement: Agreement{Version: 1, Owners: map[string]string{"index.html": "site"}}, Tasks: []*Task{{ID: "old", Worker: "site", Status: Joined, Files: []string{"made.css"}}}}
	team := &Team{st: s, o: Options{Project: project}}
	if err := team.canOwn(s, map[string]string{"index.html": "site", "notes.md": "lead"}); err != nil {
		t.Error(err)
	}
	if err := team.canOwn(s, map[string]string{"plan.html": "plan"}); err == nil || !strings.Contains(err.Error(), "plan cannot own plan.html") || !strings.Contains(err.Error(), "Give the file to site") {
		t.Errorf("it may own a file: %v", err)
	}
	for goal, asks := range map[string]bool{
		"Write the plan as plan.html.":                                     true,
		"Put it in docs/PLAN.md":                                           true,
		"Read there.md, index.html and made.css.":                          false,
		"Say what konsolai.com needs, with Node.js, in v1.4.0, e.g. text.": false,
		"Look at ../out.md and say what is wrong.":                         false,
	} {
		team.asked = nil
		if _, err := team.give(s, []Order{{ID: "p", Worker: "plan", Goal: goal}}); (err != nil) != asks {
			t.Errorf("%q: %v", goal, err)
		}
		if asks {
			if _, err := team.give(s, []Order{{ID: "p", Worker: "plan", Goal: goal}}); err != nil {
				t.Errorf("%q the second time: %v", goal, err)
			}
		}
		s.Tasks = s.Tasks[:1]
	}
	team.asked = nil
	if _, err := team.give(s, []Order{{ID: "w", Worker: "site", Goal: "Write new.html."}}); err != nil {
		t.Errorf("a worker that changes files: %v", err)
	}
}

// A task that is given again gets the new words, and nobody begins anew.
func TestGiveAgain(t *testing.T) {
	c := card("ada", "bob")
	s := &State{Card: c, Agreement: Agreement{Version: 1}}
	for id, status := range map[string]Status{"waits": Waiting, "works": Working, "pauses": Paused, "done": Done, "joined": Joined, "failed": Failed} {
		s.Tasks = append(s.Tasks, &Task{ID: id, Worker: "ada", Goal: "The page.", Status: status})
	}
	r := &round{}
	team := &Team{st: s, live: map[string]*round{"works": r}}
	again := func(id, who, goal string) (string, error) {
		return team.give(s, []Order{{ID: id, Worker: who, Goal: goal}})
	}
	for _, id := range []string{"waits", "works", "pauses"} {
		if said, err := again(id, "ada", "The page."); err != nil || !strings.Contains(said, "the same words") || s.task(id).Next != "" {
			t.Errorf("%s with the same words: %q %v", id, said, err)
		}
		if said, err := again(id, "ada", "The page, it costs 9 euros."); err != nil || !strings.Contains(said, id+" has the new words") || s.task(id).Goal != "The page, it costs 9 euros." || len(s.Tasks) != 6 {
			t.Errorf("%s with new words: %q %v", id, said, err)
		}
	}
	if len(r.inbox) != 1 || !strings.Contains(r.inbox[0], "9 euros") {
		t.Errorf("the worker reads %q", r.inbox)
	}
	if !strings.Contains(s.task("pauses").Next, "wrote your task new") {
		t.Error("the paused one is not told")
	}
	for id, want := range map[string]string{"done": "team_send_back", "joined": "another id", "failed": "instead"} {
		if _, err := again(id, "ada", "More."); err == nil || !strings.Contains(err.Error(), want) || s.task(id).Goal != "The page." {
			t.Errorf("%s: %v", id, err)
		}
	}
	if _, err := again("works", "bob", "More."); err == nil {
		t.Error("somebody else took the task")
	}
	// One bad order changes nothing.
	if _, err := team.give(s, []Order{{ID: "works", Worker: "ada", Goal: "Other."}, {ID: "x", Worker: "nobody", Goal: "x"}}); err == nil || len(r.inbox) != 1 || s.task("works").Goal == "Other." {
		t.Errorf("a refusal changed something: %v", err)
	}
}
