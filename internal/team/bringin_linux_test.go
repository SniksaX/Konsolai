package team

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/interaction"
)

// The user changes a file, stops the team while a worker still works, and lets the team
// bring the new version in. The worker began before that, and its work must not take the
// change of the user back.
func TestBringInWhileATaskIsOpen(t *testing.T) {
	const before = "one\n2\n3\n4\nfive\n6\n7\n8\nnine\n"
	for name, other := range map[string]string{"in the same file": "list.txt", "in another file": "more.txt"} {
		t.Run(name, func(t *testing.T) {
			at, joined := make(chan struct{}), make(chan struct{})
			var once sync.Once
			b := newBench(t, map[string]string{"list.txt": before, "more.txt": before, "x/other.txt": "x\n"}, map[string][]step{
				leadName: {agree("", nil), give(order{"id": "one", "worker": "a", "goal": "One."}, order{"id": "two", "worker": "b", "goal": "Two."}),
					do("team_wait", obj{}), do("team_join", obj{"task": "one"}), then(func() { once.Do(func() { close(joined) }) }, joins("true"))},
				"a": {then(func() { <-at }, write("list.txt", strings.Replace(before, "one", "ONE", 1))), done("Done.")},
				"b": {write(other, strings.Replace(before, "nine", "NINE", 1)), hang(at), done("Done.")},
			})
			b.user.answer = func(_ string, q interaction.Question) interaction.Answer {
				if len(b.user.asked) == 1 {
					return interaction.Answer{Choice: interaction.ChoiceChange, Text: "Bring in the new version, then go on."}
				}
				return interaction.Answer{Choice: interaction.ChoiceApprove}
			}
			team := b.start(card("a", "b"))
			ctx, stop := context.WithTimeout(t.Context(), time.Minute)
			defer stop()
			go func() {
				<-joined
				if err := os.WriteFile(filepath.Join(b.project, "list.txt"), []byte(strings.Replace(before, "five", "USER", 1)), 0o644); err != nil {
					t.Error(err)
				}
				stop()
			}()
			_ = team.Run(ctx, "Make it.", func(bool) (context.Context, bool) { return t.Context(), true })
			if got := readFile(t, b.project, "list.txt"); !strings.Contains(got, "USER") || !strings.Contains(got, "ONE") {
				t.Fatalf("after the question: %q", got)
			}
			if !team.Snapshot().Closed {
				b.script(leadName, joins("true"))
				b.goOn(team)
			}
			b.status(team, map[string]Status{"one": Joined, "two": Joined})
			got := readFile(t, b.project, "list.txt")
			for _, part := range []string{"ONE", "USER"} {
				if !strings.Contains(got, part) {
					t.Errorf("%s is gone: %q", part, got)
				}
			}
			if !strings.Contains(readFile(t, b.project, other), "NINE") {
				t.Error("the work of b is not there")
			}
		})
	}
}

// What the user kept at a stop is the version of the project from then on. It is no
// change of somebody else, and no later task takes it back.
func TestKeptAtAStop(t *testing.T) {
	for name, change := range map[string]bool{"the lead changes it again": true, "a worker goes on": false} {
		t.Run(name, func(t *testing.T) {
			at := make(chan struct{})
			b := newBench(t, sample, map[string][]step{
				leadName: {write("app/names.py", "TITLE = 'One'\n"), agree("", nil), give(order{"id": "api-1", "worker": "api", "goal": "Make app/api.py."}), joins("true")},
				"api":    {write("app/api.py", apiPy), hang(at)},
			})
			team := b.start(card("api"))
			ctx, stop := context.WithCancel(t.Context())
			defer stop()
			go func() { <-at; stop() }()
			_ = team.Run(ctx, "Make it.", func(bool) (context.Context, bool) { return t.Context(), true })
			b.has(map[string]string{"app/names.py": "TITLE = 'One'\n"})
			team.Close()

			want := "TITLE = 'One'\n"
			b.script(leadName, joins("true"))
			if change {
				want = "TITLE = 'Two'\n"
				b.script(leadName, write("app/names.py", want), joins("true"))
			}
			b.script("api", done("notes() is there."))
			b.user.answer = func(_ string, q interaction.Question) interaction.Answer {
				if q.Review != nil && len(q.Review.Conflicts) > 0 {
					t.Errorf("the question says that somebody else changed %v", q.Review.Conflicts)
				}
				return interaction.Answer{Choice: interaction.ChoiceApprove}
			}
			again, err := Reopen(t.Context(), b.opts)
			if err != nil {
				t.Fatal(err)
			}
			defer again.Close()
			b.goOn(again)
			b.has(map[string]string{"app/names.py": want, "app/api.py": apiPy})
			if k := again.Snapshot().task("api-1"); !slices.Equal(k.Files, []string{"app/api.py"}) {
				t.Errorf("api changed only app/api.py, and its task says %v", k.Files)
			}
		})
	}
}

// A task that came back while the program was killed goes on with both versions, also when
// its line had not moved yet.
func TestComesBackAfterAKill(t *testing.T) {
	at := make(chan struct{})
	b := newBench(t, sample, map[string][]step{
		leadName: {agree("", nil), give(order{"id": "one", "worker": "api", "goal": "One."}), joins("true")},
		"api":    {write("one.txt", "one\n"), hang(at)},
	})
	team := b.start(card("api"))
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	go func() { <-at; stop() }()
	_ = team.Run(ctx, "Make it.", nil)
	both := []byte("both\n")
	from, err := team.repo.commit(t.Context(), "back/one", "one comes back", nil, files{"one.txt": {Hash: blobHash(both)}}, map[string][]byte{blobHash(both): both})
	if err != nil {
		t.Fatal(err)
	}
	if err := team.change(func(s *State) { s.task("one").From = from }); err != nil {
		t.Fatal(err)
	}
	team.Close()
	b.script(leadName, joins("true"))
	b.script("api", done("Done."))
	again, err := Reopen(t.Context(), b.opts)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	b.goOn(again)
	b.has(map[string]string{"one.txt": "both\n"})
	if k := again.Snapshot().task("one"); k.Status != Joined || k.From != "" {
		t.Errorf("%+v", k)
	}
}
