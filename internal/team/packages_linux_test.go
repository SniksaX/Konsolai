package team

import (
	"context"
	"strings"
	"testing"
)

// After a pause a lead that has no network any more gets the packages that it installed, as
// its workers have them. One that can install again is told to.
func TestPackagesAfterAPause(t *testing.T) {
	for name, strange := range map[string]bool{"without network": true, "with network": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			at := make(chan struct{})
			b := newBench(t, map[string]string{"package.json": "{}\n", ".gitignore": "node_modules\n"}, map[string][]step{
				leadName: {shell("mkdir -p node_modules/p && echo one > node_modules/p/i.js"), agree("", nil), give(order{"id": "a-1", "worker": "a", "goal": "Write a."}), hang(at)},
				"a":      {write("a.txt", "a\n"), done("Done."), shell("cat node_modules/p/i.js"), done("Seen.")},
			})
			team := b.start(card("a"))
			ctx, stop := context.WithCancel(t.Context())
			go func() { <-at; stop() }()
			if err := team.Run(ctx, "Make it.", nil); err == nil || team.Snapshot().Closed || team.Snapshot().Packages == "" {
				t.Fatalf("the first run: %v, packages %q", err, team.Snapshot().Packages)
			}
			before := team.Snapshot().Packages
			if strange {
				team.sawStranger(leadName)
			}
			b.script(leadName, shell("cat node_modules/p/i.js; mkdir -p node_modules/p; echo mine > node_modules/p/other.js"), do("team_wait", obj{}), joins("true"))
			b.goOn(team)
			said := b.model.calls(leadName)
			var all strings.Builder
			for _, m := range said[len(said)-1].Messages {
				all.WriteString(m.Content + "\n")
			}
			if got := strings.Contains(all.String(), "in your copy again, for your checks"); got != strange {
				t.Errorf("it is told of the packages: %v", got)
			}
			if got := !strings.Contains(strings.Join(b.model.results(leadName), "\n"), "No such file"); got != strange {
				t.Errorf("it sees the package: %v", got)
			}
			if after := team.Snapshot().Packages; strange && after != before {
				t.Errorf("the workers would get %q in place of %q", after, before)
			}
			if strange && exists(b.project, "node_modules/p/i.js") {
				t.Error("packages that were lent went into the project")
			}
			if !exists(b.project, "a.txt") {
				t.Error("the work is not in the project")
			}
		})
	}
}
