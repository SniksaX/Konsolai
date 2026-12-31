package team

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/llm"
)

// pair is a team whose workers a and b each do one step at the same time. The lead joins
// a first. b does the steps in again when its work comes back.
func pair(t *testing.T, more map[string]string, a, b step, again ...step) (*bench, *Team) {
	t.Helper()
	files := map[string]string{"x/other.txt": "x\n"}
	for rel, text := range more {
		files[rel] = text
	}
	at := make(chan struct{})
	bench := newBench(t, files, map[string][]step{
		leadName: {agree("", nil), give(order{"id": "one", "worker": "a", "goal": "One."}, order{"id": "two", "worker": "b", "goal": "Two."}),
			do("team_wait", obj{}), then(func() { close(at) }, do("team_join", obj{"task": "one"})), joins("true")},
		"a": {a, done("One is done.")},
		"b": append([]step{b, then(func() { <-at }, done("Two is done."))}, append(again, done("Two is done now."))...),
	})
	return bench, bench.run(card("a", "b"))
}

// has compares the files below the project with want. "" says that there is none.
func (b *bench) has(want map[string]string) {
	b.t.Helper()
	for rel, text := range want {
		got, err := os.ReadFile(filepath.Join(b.project, rel))
		if text == "" && err == nil || text != "" && string(got) != text {
			b.t.Errorf("%s is %q (%v), want %q", rel, got, err, text)
		}
	}
}

// Two versions that cannot be in one place come back to the worker, side by side. Nothing
// is dropped, and the worker cannot finish before it decided.
func TestVersionsSideBySide(t *testing.T) {
	const one, two = "\x00\x01ONE", "\x00\x01TWO"
	for name, c := range map[string]struct {
		more  map[string]string
		a, b  step
		aside string
		solve string
		want  map[string]string
	}{
		"a file and a folder": {nil, write("data", "the notes\n"), write("data/x.txt", "x\n"), "data.from-b/x.txt", "mkdir set && mv data.from-b/x.txt set/ && rmdir data.from-b",
			map[string]string{"data": "the notes\n", "set/x.txt": "x\n", "data.from-b/x.txt": ""}},
		"a folder and a file": {nil, write("data/x.txt", "x\n"), write("data", "the notes\n"), "data.from-b", "mv data.from-b notes",
			map[string]string{"data/x.txt": "x\n", "notes": "the notes\n", "data.from-b": ""}},
		"no text": {map[string]string{"logo.bin": "\x00\x01old"}, shell(`printf '\000\001ONE' > logo.bin`), shell(`printf '\000\001TWO' > logo.bin`), "logo.bin.from-b", "mv logo.bin.from-b logo.bin",
			map[string]string{"logo.bin": two, "logo.bin.from-b": ""}},
		"no text, and the joined one is better": {map[string]string{"logo.bin": "\x00\x01old"}, shell(`printf '\000\001ONE' > logo.bin`), shell(`printf '\000\001TWO' > logo.bin`), "logo.bin.from-b", "rm logo.bin.from-b",
			map[string]string{"logo.bin": one, "logo.bin.from-b": ""}},
	} {
		t.Run(name, func(t *testing.T) {
			b, team := pair(t, c.more, c.a, c.b, done("I did not look."), shell(c.solve))
			b.status(team, map[string]Status{"one": Joined, "two": Joined})
			b.has(c.want)
			var said []string
			for _, a := range b.model.calls("b") {
				said = append(said, a.last().Content)
			}
			if all := strings.Join(said, "\n"); !strings.Contains(all, "the other version is "+c.aside) || !strings.Contains(all, "the other version still lies in "+c.aside) {
				t.Errorf("the worker was not told where its version lies: %s", all)
			}
			if k := team.Snapshot().task("two"); k.Tries != 2 || len(k.Aside) != 0 {
				t.Errorf("%+v", k)
			}
		})
	}
}

// A path never leaves a line because it cannot be shared any more. The version that was
// joined stays, and the lead reads why the new one is not there.
func TestJoinedFileStays(t *testing.T) {
	for name, c := range map[string]struct{ cmd, left string }{
		"too large":           {"head -c 17000000 /dev/zero >> data.csv", "data.csv (the file is too large"},
		"a link":              {"mv data.csv other.csv && ln -s other.csv data.csv", "data.csv (a link)"},
		"a link above it":     {"mv sub real && ln -s real sub", "sub (a link)"},
		"a file for a folder": {"rm -r sub && echo one > sub", "sub (a folder before"},
		"a pipe":              {"rm data.csv && mkfifo data.csv", "data.csv (no ordinary file)"},
	} {
		t.Run(name, func(t *testing.T) {
			b := newBench(t, sample, map[string][]step{
				leadName: {agree("", nil), give(order{"id": "one", "worker": "a", "goal": "One."}, order{"id": "two", "worker": "b", "goal": "Two.", "needs": []string{"one"}}), joins("true")},
				"a":      {write("data.csv", "a,b\n"), write("sub/in.txt", "in\n"), done("Done.")},
				"b":      {shell(c.cmd), write("two.txt", "two\n"), done("Done.")},
			})
			team := b.run(card("a", "b"))
			b.has(map[string]string{"data.csv": "a,b\n", "sub/in.txt": "in\n", "two.txt": "two\n"})
			if k := team.Snapshot().task("two"); slices.Contains(k.Files, "data.csv") || slices.Contains(k.Files, "sub/in.txt") || !strings.Contains(strings.Join(k.Left, "\n"), c.left) {
				t.Errorf("files %v, not shared %v", k.Files, k.Left)
			}
		})
	}
}

// What a worker takes away on purpose goes, also a file that only another worker made,
// and one that it puts back as it was in the project is as before.
func TestJoinedFileGoes(t *testing.T) {
	b := newBench(t, map[string]string{"app/old.txt": "old\n", "app/same.txt": "same\n", "x/y.txt": "y\n"}, map[string][]step{
		leadName: {agree("", nil), give(order{"id": "one", "worker": "a", "goal": "One."}, order{"id": "two", "worker": "b", "goal": "Two.", "needs": []string{"one"}}), joins("true")},
		"a":      {write("app/new.txt", "new\n"), write("app/same.txt", "other\n"), write("x/z.txt", "z\n"), done("Done.")},
		"b":      {shell("rm app/new.txt app/old.txt && echo same > app/same.txt && rm -r x"), done("Done.")},
	})
	team := b.run(card("a", "b"))
	b.status(team, map[string]Status{"two": Joined})
	b.has(map[string]string{"app/new.txt": "", "app/old.txt": "", "app/same.txt": "same\n", "x/y.txt": "", "x/z.txt": ""})
}

// When the copy of the lead cannot take the files, the task is not joined.
func TestFailedJoinCanBeDoneAgain(t *testing.T) {
	b := newBench(t, sample, nil)
	b.model.scripts = map[string][]step{
		leadName: {agree("", nil), give(order{"id": "one", "worker": "a", "goal": "One."}), do("team_wait", obj{}),
			shell("ln -s app link"), do("team_join", obj{"task": "one"}), shell("rm link"), do("team_join", obj{"task": "one"}), done("Done.")},
		"a": {write("link/x.txt", "x\n"), done("Done.")},
	}
	team := b.run(card("a"))
	b.status(team, map[string]Status{"one": Joined})
	b.has(map[string]string{"link/x.txt": "x\n"})
	first := ""
	for _, m := range b.model.calls(leadName)[5].Messages {
		if m.Role == llm.RoleTool {
			first = m.Content
		}
	}
	if !strings.Contains(first, "team_join: ") || strings.Contains(first, "is joined") {
		t.Errorf("the first join said %q", first)
	}
}

// Changes that need nobody: the rights of a file that the other side deletes, and an empty
// file that the other side fills.
func TestMergeWithoutAConflict(t *testing.T) {
	r, err := openRepo(t.Context(), filepath.Join(t.TempDir(), "work.git"))
	if err != nil {
		t.Fatal(err)
	}
	text, none := []byte("echo hi\n"), []byte{}
	h, empty := blobHash(text), blobHash(none)
	start := files{"run.sh": {Hash: h}, "new.sh": {}}
	if _, err := r.commit(t.Context(), startLine, "s", nil, files{"a": {Hash: h}, "b": {Hash: empty}}, map[string][]byte{h: text, empty: none}); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		rel              string
		ours, theirs, is file
	}{
		"deleted here":  {"run.sh", file{}, file{Hash: h, Exec: true}, file{}},
		"deleted there": {"run.sh", file{Hash: h, Exec: true}, file{}, file{}},
		"empty here":    {"new.sh", file{Hash: empty}, file{Hash: h}, file{Hash: h}},
		"empty there":   {"new.sh", file{Hash: h}, file{Hash: empty}, file{Hash: h}},
	} {
		m, err := r.merge(t.Context(), files{}, files{c.rel: c.ours}, files{c.rel: c.theirs}, start, "b")
		if err != nil {
			t.Fatal(err)
		}
		if m.both() || m.files[c.rel] != c.is {
			t.Errorf("%s: %+v", name, m)
		}
	}
}
