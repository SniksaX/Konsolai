package undo

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/store"
)

func read(base, rel string) string {
	b, err := os.ReadFile(filepath.Join(base, rel))
	if err != nil {
		return "gone"
	}
	return string(b)
}

func TestApply(t *testing.T) {
	blocked := func(r store.FileChangeRow) store.FileChangeRow {
		r.UndoBlocked, r.BeforeContent, r.BeforeHash = "too large", nil, ""
		return r
	}
	none := Result{Changed: []ChangedError{}, Restored: []string{}, Removed: []Removed{}, Already: []string{}, Skipped: []Skipped{}}
	for _, c := range []struct {
		name string
		// disk is what the project has now, rows the changes, newest first.
		disk   map[string]string
		rows   []store.FileChangeRow
		agreed []string
		want   func(r *Result)
		// after is the project afterwards, and marked how many rows are done.
		after  map[string]string
		marked int
	}{
		{"all kinds, in the order of the changes", map[string]string{"a": "2", "new": "n", "same": "s"},
			[]store.FileChangeRow{edit("same", "s", "t"), edit("new", "", "n"), {Path: "old", ExistedBefore: true, BeforeContent: []byte("o")}, edit("a", "1", "2")}, nil,
			func(r *Result) {
				r.Restored, r.Removed, r.Already = []string{"a", "old"}, []Removed{{Path: "new"}}, []string{"same"}
			}, map[string]string{"a": "1", "new": "gone", "old": "o", "same": "s"}, 4},
		{"two changes of one file are one entry", map[string]string{"a": "3"},
			[]store.FileChangeRow{edit("./a", "2", "3"), edit("a", "1", "2")}, nil,
			func(r *Result) { r.Restored = []string{"a"} }, map[string]string{"a": "1"}, 2},
		{"a new file that was edited", map[string]string{"a": "2"},
			[]store.FileChangeRow{edit("a", "1", "2"), edit("a", "", "1")}, nil,
			func(r *Result) { r.Removed = []Removed{{Path: "a"}} }, map[string]string{"a": "gone"}, 2},
		{"it asks about every changed file and writes nothing", map[string]string{"a": "mine", "b": "2", "c": "mine", "d": "before"},
			[]store.FileChangeRow{edit("d", "before", "x"), edit("c", "2", "3"), edit("c", "", "2"), edit("b", "1", "2"), edit("a", "1", "2")}, nil,
			func(r *Result) { r.Changed = []ChangedError{{Path: "c"}, {Path: "a"}} }, map[string]string{"a": "mine", "b": "2", "c": "mine"}, 0},
		{"only the agreed file is overwritten", map[string]string{"a": "mine", "b": "mine", "c": "2"},
			[]store.FileChangeRow{edit("c", "1", "2"), edit("b", "1", "2"), edit("a", "1", "2")}, []string{"./a"},
			func(r *Result) {
				r.Restored, r.Skipped = []string{"a", "c"}, []Skipped{{"b", "changed since"}}
			}, map[string]string{"a": "1", "b": "mine", "c": "1"}, 2},
		{"an empty list agrees to nothing", map[string]string{"a": "mine"},
			[]store.FileChangeRow{edit("a", "1", "2")}, []string{},
			func(r *Result) { r.Skipped = []Skipped{{"a", "changed since"}} }, map[string]string{"a": "mine"}, 0},
		{"a file that the user deleted comes back with its folder", nil,
			[]store.FileChangeRow{edit("d/a", "1", "2")}, []string{"d/a"},
			func(r *Result) { r.Restored = []string{"d/a"} }, map[string]string{"d/a": "1"}, 1},
		{"a blocked file stays, the rest goes on", map[string]string{"a": "2", "big": "2"},
			[]store.FileChangeRow{blocked(edit("big", "1", "2")), edit("a", "1", "2")}, nil,
			func(r *Result) {
				r.Restored, r.Skipped = []string{"a"}, []Skipped{{"big", "too large"}}
			}, map[string]string{"a": "1", "big": "2"}, 1},
		{"a blocked file that changed is not a question", map[string]string{"big": "mine"},
			[]store.FileChangeRow{blocked(edit("big", "1", "2"))}, nil,
			func(r *Result) { r.Skipped = []Skipped{{"big", "too large"}} }, map[string]string{"big": "mine"}, 0},
		{"a newer blocked change keeps the older one", map[string]string{"a": "3"},
			[]store.FileChangeRow{blocked(edit("a", "2", "3")), edit("a", "1", "2")}, nil,
			func(r *Result) { r.Skipped = []Skipped{{"a", "too large"}} }, map[string]string{"a": "3"}, 0},
		{"an older blocked change keeps the newer one", map[string]string{"a": "3"},
			[]store.FileChangeRow{edit("a", "2", "3"), blocked(edit("a", "1", "2"))}, nil,
			func(r *Result) { r.Skipped = []Skipped{{"a", "too large"}} }, map[string]string{"a": "3"}, 0},
		{"a folder in the place of a file", map[string]string{"a/mine": "x", "b": "2"},
			[]store.FileChangeRow{edit("b", "1", "2"), edit("a", "1", "2")}, nil,
			func(r *Result) {
				r.Restored, r.Skipped = []string{"b"}, []Skipped{{"a", "it cannot be checked: is a directory"}}
			}, map[string]string{"a/mine": "x", "b": "1"}, 1},
		{"a file in the place of a folder", map[string]string{"dep": "x"},
			[]store.FileChangeRow{{Path: "dep", AfterHash: "folder:v1:3:ab"}}, []string{"dep"},
			func(r *Result) { r.Skipped = []Skipped{{"dep", "it is not a folder anymore"}} }, map[string]string{"dep": "x"}, 0},
		{"no rows", nil, nil, nil, func(*Result) {}, nil, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			base := t.TempDir()
			for p, text := range c.disk {
				write(t, base, p, text, 0o644)
			}
			marked := 0
			got, err := Apply(base, c.rows, c.agreed, func(store.FileChangeRow) error { marked++; return nil })
			want := none
			c.want(&want)
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Errorf("%v\n got %+v\nwant %+v", err, got, want)
			}
			for p, text := range c.after {
				if now := read(base, p); now != text {
					t.Errorf("%s: %q, want %q", p, now, text)
				}
			}
			if marked != c.marked {
				t.Errorf("%d rows marked, want %d", marked, c.marked)
			}
		})
	}
}

func TestApplyOfAFolder(t *testing.T) {
	base := t.TempDir()
	write(t, base, "dep/a", "1", 0o644)
	write(t, base, "dep/b", "1", 0o644)
	rows := []store.FileChangeRow{keepFolder(t, base, "dep")}
	mark := func(store.FileChangeRow) error { return nil }
	write(t, base, "dep/mine", "1", 0o644)
	res, err := Apply(base, rows, nil, mark)
	if err != nil || !reflect.DeepEqual(res.Changed, []ChangedError{{Path: "dep", Folder: true}}) || read(base, "dep/a") != "1" {
		t.Fatalf("%+v %v", res, err)
	}
	res, err = Apply(base, rows, []string{"dep"}, mark)
	if err != nil || !reflect.DeepEqual(res.Removed, []Removed{{Path: "dep", Files: 2}}) || read(base, "dep/a") != "gone" {
		t.Fatalf("%+v %v", res, err)
	}
}

// TestApplyLooksAgainBeforeItWrites: the user can save a file while the others
// are undone.
func TestApplyLooksAgainBeforeItWrites(t *testing.T) {
	base := t.TempDir()
	write(t, base, "a", "2", 0o644)
	write(t, base, "b", "2", 0o644)
	res, err := Apply(base, []store.FileChangeRow{edit("b", "1", "2"), edit("a", "1", "2")}, nil, func(store.FileChangeRow) error {
		write(t, base, "a", "mine", 0o644)
		return nil
	})
	if err != nil || !reflect.DeepEqual(res.Skipped, []Skipped{{"a", "changed since"}}) || len(res.Restored) != 1 || read(base, "a") != "mine" {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestApplyStopsAtAnError(t *testing.T) {
	base := t.TempDir()
	write(t, base, "a", "2", 0o644)
	write(t, base, "b", "2", 0o644)
	rows := []store.FileChangeRow{edit("b", "1", "2"), edit("a", "1", "2")}
	res, err := Apply(base, rows, nil, func(store.FileChangeRow) error { return errors.New("no store") })
	if err == nil || !reflect.DeepEqual(res.Restored, []string{"b"}) || len(res.Already)+len(res.Skipped) != 0 || read(base, "a") != "2" {
		t.Fatalf("%+v %v", res, err)
	}
	// Without the project folder nothing says that a new file is gone.
	res, err = Apply(filepath.Join(base, "none"), []store.FileChangeRow{edit("new", "", "x")}, nil, func(store.FileChangeRow) error { return nil })
	if err == nil || len(res.Already) != 0 {
		t.Fatalf("%+v %v", res, err)
	}
	if strings.Contains(why(err), base) {
		t.Errorf("the reason has the path: %s", why(err))
	}
}
