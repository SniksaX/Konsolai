package team

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// The first team that writes a file holds it. Another one cannot write it, with a file tool
// or with a command, until the work of the first is kept.
func TestAFileBelongsToOneTeam(t *testing.T) {
	b := newBench(t, map[string]string{"old.txt": "old\n"}, nil)
	dir := filepath.Join(tempDir(t), "other")
	hold(dir, b.project, "Shop", nil)
	t.Cleanup(func() { letGo(dir, true) })
	for _, rel := range []string{"index.html", "old.txt", "package.json"} {
		if other := take(dir, rel); other != "" {
			t.Fatal(other)
		}
	}
	lead := []step{agree("test -d .", nil), give(order{"id": "one", "worker": "a", "goal": "Make it."}), joins("test -d ."), joins("test -d ."), joins("test -d ."), joins("test -d ."), joins("test -d .")}
	b.model.scripts = map[string][]step{leadName: lead,
		"a": {write("index.html", "mine\n"), shell("echo mine > index.html; echo mine > old.txt"), write("about.html", "about\n"), write("package.json", "{}\n"), done("Done.")}}
	b.run(card("a")).Close()
	if got := strings.Join(b.model.results("a"), "\n"); !strings.Contains(got, `the team "Shop" works on index.html`) {
		t.Errorf("the worker was not told: %s", got)
	}
	if got := b.model.calls(leadName)[0]; !strings.Contains(got.said(), `"Shop" has "index.html", "old.txt"`) {
		t.Errorf("the lead does not know: %s", got.said())
	}
	if got := readFile(t, b.project, "old.txt"); got != "old\n" {
		t.Errorf("a command wrote the file of another team: %q", got)
	}
	if got := readFile(t, b.project, "about.html") + readFile(t, b.project, "package.json"); got != "about\n{}\n" {
		t.Errorf("its own files are missing: %q", got)
	}
	if got := Held(b.opts.Dir); got != nil {
		t.Errorf("a run that is over still has %q", got)
	}
}

func TestHolds(t *testing.T) {
	one, two, far := filepath.Join(t.TempDir(), "1"), filepath.Join(t.TempDir(), "2"), filepath.Join(t.TempDir(), "3")
	t.Cleanup(func() { letGo(one, true); letGo(two, true); letGo(far, true) })
	hold(one, "/p/", "One", []string{"a", "scratch/x", "web/package-lock.json"})
	hold(two, "/p", "Two", nil)
	hold(far, "/q", "Far", nil)
	if got := Held(one); !slices.Equal(got, []string{"a"}) {
		t.Errorf("%q", got)
	}
	if take(two, "./a") != "One" || take(far, "a") != "" || take(one, "a") != "" {
		t.Error("a file has the wrong holder")
	}
	letGo(one, false)
	if take(two, "a") != "One" {
		t.Error("a pause gives the files away at once")
	}
	holds.runs[one].paused = time.Now().Add(-2 * pauseHolds)
	if take(two, "a") != "" || Held(one) != nil {
		t.Error("a long pause keeps the files")
	}
	hold(one, "/p", "One", []string{"a", "b"})
	if take(one, "a") != "Two" || take(two, "b") != "One" {
		t.Error("the run that came back took a file away")
	}
}
