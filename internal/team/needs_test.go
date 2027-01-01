package team

import (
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
			err := team.give(s, []Order{o})
			if tc.want == "" {
				if err != nil && !strings.Contains(err.Error(), "which failed") {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) || len(s.Tasks) != 2 {
				t.Fatalf("%v, and there are %d tasks", err, len(s.Tasks))
			}
			if err := team.give(s, []Order{o}); err != nil || len(s.Tasks) != 3 {
				t.Errorf("the second time: %v, and there are %d tasks", err, len(s.Tasks))
			}
		})
	}
}
