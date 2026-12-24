package undo

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/SniksaX/Konsolai/internal/sandbox"
	"github.com/SniksaX/Konsolai/internal/store"
)

// TestUndoOfADeletedFile: the sandbox records deletions with an empty after
// hash. The file and its folder come back, and a new file of that name counts
// as changed since.
func TestUndoOfADeletedFile(t *testing.T) {
	base := t.TempDir()
	row := store.FileChangeRow{Path: "old/a.go", ExistedBefore: true, BeforeContent: []byte("a\n")}
	if s, err := Check(base, row); err != nil || s != Applied {
		t.Fatalf("a deleted file: %v %v", s, err)
	}
	if err := Undo(base, row); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(base, "old/a.go")
	if b, err := os.ReadFile(p); err != nil || string(b) != "a\n" {
		t.Fatalf("restored: %q %v", b, err)
	}
	if fi, err := os.Stat(p); err != nil || fi.Mode().Perm() != 0o644 {
		t.Errorf("mode: %v %v", fi.Mode(), err)
	}
	if s, err := Check(base, row); err != nil || s != Changed {
		t.Errorf("a file that exists again counts as deleted: %v %v", s, err)
	}
	if err := os.WriteFile(p, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if s, err := Check(base, row); err != nil || s != Changed {
		t.Errorf("an empty file counts as deleted: %v %v", s, err)
	}
	// A missing file is still an error for every other change.
	if _, err := Check(base, store.FileChangeRow{Path: "none", ExistedBefore: true, AfterHash: "x"}); err == nil {
		t.Error("a missing edited file read without an error")
	}
}

func write(t *testing.T, base, rel, text string, mode os.FileMode) {
	t.Helper()
	p := filepath.Join(base, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, mode); err != nil {
		t.Fatal(err)
	}
}

func check(t *testing.T, base string, r store.FileChangeRow, want State) {
	t.Helper()
	if s, err := Check(base, r); err != nil || s != want {
		t.Errorf("%s: state %v %v, want %v", r.Path, s, err, want)
	}
}

func edit(path, before, after string) store.FileChangeRow {
	r := store.FileChangeRow{Path: path, AfterHash: Hash([]byte(after))}
	if before != "" {
		r.ExistedBefore, r.BeforeContent, r.BeforeHash = true, []byte(before), Hash([]byte(before))
	}
	return r
}

// TestUndoOfALink: the record of a link is about the link and never about the
// file it leads to.
func TestUndoOfALink(t *testing.T) {
	base := t.TempDir()
	write(t, base, "real", "text", 0o644)
	for _, target := range []string{"real", "missing"} {
		link := filepath.Join(base, "l")
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
		row := edit("l", "", target)
		row.Diff = "new link\n--- /dev/null\n+++ b/l\n@@ -0,0 +1 @@\n+" + target + "\n"
		check(t, base, row, Applied)
		if err := Undo(base, row); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Lstat(link); err == nil {
			t.Error("the link is still there")
		}
		check(t, base, row, Done)
		// Another link, and a file with the target as its text, are changes.
		if err := os.Symlink("other", link); err != nil {
			t.Fatal(err)
		}
		check(t, base, row, Changed)
		if err := os.Remove(link); err != nil {
			t.Fatal(err)
		}
		write(t, base, "l", target, 0o644)
		check(t, base, row, Changed)
		if err := os.Remove(link); err != nil {
			t.Fatal(err)
		}
	}
	if b, err := os.ReadFile(filepath.Join(base, "real")); err != nil || string(b) != "text" {
		t.Errorf("the target: %q %v", b, err)
	}
}

// TestChangeThatNeverHappened: the sandbox records a change before it writes
// the file. When the write fails, the file is still as before.
func TestChangeThatNeverHappened(t *testing.T) {
	base := t.TempDir()
	write(t, base, "a.go", "old", 0o644)
	rows := []store.FileChangeRow{edit("a.go", "old", "new"), edit("new.go", "", "new"), edit("a.go", "old", "")}
	rows[2].AfterHash = ""
	for _, r := range rows {
		check(t, base, r, Done)
	}
	if todo, err := Plan(base, rows); err != nil || len(todo) != 0 {
		t.Errorf("plan: %v %v", todo, err)
	}
}

// TestUndoRestoresTheExecuteBit: with equal contents the bit is the change.
func TestUndoRestoresTheExecuteBit(t *testing.T) {
	for _, c := range []struct {
		name, before, after string
		oldMode, newMode    os.FileMode
	}{
		{"bit only", "x", "x", 0o644, 0o755},
		{"bit removed", "x", "x", 0o755, 0o644},
		{"both", "x", "y", 0o640, 0o750},
	} {
		t.Run(c.name, func(t *testing.T) {
			base := t.TempDir()
			write(t, base, "run", c.after, c.newMode)
			row := edit("run", c.before, c.after)
			row.Diff = fmt.Sprintf("old mode %#o\nnew mode %#o\n", c.oldMode, c.newMode)
			check(t, base, row, Applied)
			if err := Undo(base, row); err != nil {
				t.Fatal(err)
			}
			if fi, err := os.Stat(filepath.Join(base, "run")); err != nil || fi.Mode().Perm() != c.oldMode {
				t.Errorf("mode %v %v, want %v", fi.Mode(), err, c.oldMode)
			}
			check(t, base, row, Done)
		})
	}
}

func keepFolder(t *testing.T, base, path string) store.FileChangeRow {
	t.Helper()
	mark, err := sandbox.MarkFolder(filepath.Join(base, path))
	if err != nil {
		t.Fatal(err)
	}
	return store.FileChangeRow{Path: path, AfterHash: mark}
}

func TestUndoOfAFolder(t *testing.T) {
	for _, slash := range []string{"", "/"} {
		base, outside := t.TempDir(), t.TempDir()
		write(t, outside, "precious", "x", 0o644)
		write(t, base, "a/node_modules/p/i.js", "1", 0o644)
		write(t, base, "a/keep.js", "1", 0o644)
		if err := os.Symlink(outside, filepath.Join(base, "a/node_modules/out")); err != nil {
			t.Fatal(err)
		}
		row := keepFolder(t, base, "a/node_modules")
		row.Path += slash
		if n, ok := Folder(row); !ok || n != 2 {
			t.Errorf("folder: %d %v", n, ok)
		}
		check(t, base, row, Applied)
		write(t, base, "a/node_modules/.cache", "2", 0o644)
		check(t, base, row, Changed)
		if n, err := FolderNow(base, row); err != nil || n != 3 {
			t.Errorf("now: %d %v", n, err)
		}
		if err := Undo(base, row); err != nil {
			t.Fatal(err)
		}
		check(t, base, row, Done)
		for _, p := range []string{filepath.Join(base, "a/keep.js"), filepath.Join(outside, "precious")} {
			if _, err := os.Stat(p); err != nil {
				t.Error(err)
			}
		}
		// A file or a link in its place is not the folder.
		write(t, base, "a/node_modules", "x", 0o644)
		check(t, base, row, Changed)
		if err := Undo(base, row); err == nil {
			t.Error("a file was removed as a folder")
		}
		if err := os.Remove(filepath.Join(base, "a/node_modules")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, filepath.Join(base, "a/node_modules")); err != nil {
			t.Fatal(err)
		}
		check(t, base, row, Changed)
		if err := Undo(base, row); err == nil {
			t.Error("a link was removed as a folder")
		}
	}
}

// A folder can have two records: the second says that a link of it could not be
// written. The newest one counts, and the older one is done with it.
func TestUndoOfAFolderWithTwoRecords(t *testing.T) {
	base := t.TempDir()
	write(t, base, "node_modules/tool/cli", "x", 0o644)
	bin := filepath.Join(base, "node_modules/.bin")
	write(t, base, "node_modules/.bin/own", "x", 0o644)
	lost := filepath.Join(bin, "lost")
	for _, l := range []string{lost, filepath.Join(bin, "tool")} {
		if err := os.Symlink("../tool/cli", l); err != nil {
			t.Fatal(err)
		}
	}
	first := keepFolder(t, base, "node_modules/.bin")
	if err := os.Remove(lost); err != nil {
		t.Fatal(err)
	}
	second := keepFolder(t, base, "node_modules/.bin")
	todo, err := Plan(base, []store.FileChangeRow{second, first})
	if err != nil || len(todo) != 1 || todo[0].AfterHash != second.AfterHash {
		t.Fatalf("%+v %v", todo, err)
	}
	if err := Undo(base, second); err != nil {
		t.Fatal(err)
	}
	check(t, base, first, Done)
	if _, err := os.Stat(filepath.Join(base, "node_modules/tool/cli")); err != nil {
		t.Error("the target of the link was removed too")
	}
}

// TestFolderPathsThatAreRefused: also a wrong record may not delete the
// project, git's data or anything outside.
func TestFolderPathsThatAreRefused(t *testing.T) {
	top := t.TempDir()
	base := filepath.Join(top, "project")
	write(t, base, ".git/HEAD", "x", 0o644)
	write(t, base, "sub/.git/HEAD", "x", 0o644)
	write(t, top, "other/f", "x", 0o644)
	if err := os.Symlink(filepath.Join(top, "other"), filepath.Join(base, "l")); err != nil {
		t.Fatal(err)
	}
	write(t, top, "other/dir/f", "x", 0o644)
	mark := keepFolder(t, top, "other").AfterHash
	for _, p := range []string{"", ".", "./", "sub/..", "..", "../other", filepath.Join(top, "other"), ".git", ".GIT/", "sub/.git"} {
		row := store.FileChangeRow{Path: p, AfterHash: mark}
		if _, err := Check(base, row); err == nil {
			t.Errorf("%q was checked", p)
		}
		if err := Undo(base, row); err == nil {
			t.Errorf("%q was removed", p)
		}
	}
	if err := Undo(base, store.FileChangeRow{Path: "l/dir", AfterHash: mark}); err == nil {
		t.Error("a folder behind a link that leaves the project was removed")
	}
	for _, p := range []string{"other/f", "other/dir/f", "project/.git/HEAD", "project/sub/.git/HEAD"} {
		if _, err := os.Stat(filepath.Join(top, p)); err != nil {
			t.Error(err)
		}
	}
}

func TestPlan(t *testing.T) {
	base := t.TempDir()
	write(t, base, "a.go", "3", 0o644)
	write(t, base, "b.go", "new", 0o644)
	rows := []store.FileChangeRow{edit("a.go", "2", "3"), edit("b.go", "", "new"), edit("./a.go", "1", "2"), edit("a.go", "", "1")}
	todo, err := Plan(base, rows)
	if err != nil || len(todo) != 4 {
		t.Fatalf("plan: %d changes, %v", len(todo), err)
	}
	if b, _ := os.ReadFile(filepath.Join(base, "a.go")); string(b) != "3" {
		t.Error("the check wrote a file")
	}
	for _, r := range todo {
		if err := Undo(base, r); err != nil {
			t.Fatal(err)
		}
	}
	if list, err := os.ReadDir(base); err != nil || len(list) != 0 {
		t.Errorf("left: %v %v", list, err)
	}

	write(t, base, "a.go", "3", 0o644)
	var changed *ChangedError
	if _, err := Plan(base, []store.FileChangeRow{edit("a.go", "2", "3"), edit("a.go", "1", "other")}); !errors.As(err, &changed) {
		t.Errorf("a gap between two changes: %v", err)
	}
	blocked := edit("a.go", "", "3")
	blocked.UndoBlocked = "too large"
	if _, err := Plan(base, []store.FileChangeRow{blocked}); err == nil || errors.As(err, &changed) {
		t.Errorf("a blocked change: %v", err)
	}
	write(t, base, "node_modules/x", "1", 0o644)
	folder := keepFolder(t, base, "node_modules")
	write(t, base, "node_modules/y", "1", 0o644)
	if _, err := Plan(base, []store.FileChangeRow{folder}); !errors.As(err, &changed) || !changed.Folder {
		t.Errorf("a changed folder: %v", err)
	}
}

// TestUndoKeepsTheModeOfADeletedFile: a script comes back runnable and a private
// file stays private.
func TestUndoKeepsTheModeOfADeletedFile(t *testing.T) {
	for diff, want := range map[string]os.FileMode{
		"deleted file mode 0755\n--- a/f\n": 0o755,
		"deleted file mode 0600\n--- a/f\n": 0o600,
		"--- a/f\n":                         0o644,
	} {
		base := t.TempDir()
		row := store.FileChangeRow{Path: "f", ExistedBefore: true, BeforeContent: []byte("x\n"), Diff: diff}
		if err := Undo(base, row); err != nil {
			t.Fatal(err)
		}
		if fi, err := os.Stat(filepath.Join(base, "f")); err != nil || fi.Mode().Perm() != want {
			t.Errorf("%q: %v %v", diff, fi.Mode(), err)
		}
	}
}

// TestUndoOfAFileOutsideTheProject: its path in the record is absolute.
func TestUndoOfAFileOutsideTheProject(t *testing.T) {
	base, other := t.TempDir(), t.TempDir()
	write(t, other, "notes.txt", "new\n", 0o644)
	write(t, other, "made.txt", "made\n", 0o644)
	rows := []store.FileChangeRow{edit(filepath.Join(other, "notes.txt"), "old\n", "new\n"), edit(filepath.Join(other, "made.txt"), "", "made\n")}
	todo, err := Plan(base, rows)
	if err != nil || len(todo) != 2 {
		t.Fatalf("%v %v", todo, err)
	}
	for _, r := range todo {
		check(t, base, r, Applied)
		if err := Undo(base, r); err != nil {
			t.Fatal(err)
		}
		check(t, base, r, Done)
	}
	if b, _ := os.ReadFile(filepath.Join(other, "notes.txt")); string(b) != "old\n" {
		t.Errorf("notes.txt: %q", b)
	}
}

// TestUndoOfAFileReplacedByAFolder: a command deletes "x" and makes "x/y". Both
// changes go back, and a folder with something else in it stays.
func TestUndoOfAFileReplacedByAFolder(t *testing.T) {
	base := t.TempDir()
	write(t, base, "x/y", "y\n", 0o644)
	gone := store.FileChangeRow{Path: "x", ExistedBefore: true, BeforeContent: []byte("x\n"), BeforeHash: Hash([]byte("x\n"))}
	rows := []store.FileChangeRow{edit("x/y", "", "y\n"), gone}
	write(t, base, "x/mine", "mine\n", 0o644)
	if _, err := Plan(base, rows); err == nil {
		t.Error("a folder with the user's file counts as empty")
	}
	if err := os.Mkdir(filepath.Join(base, "x/z"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Undo(base, gone); err == nil {
		t.Error("a folder with files was replaced")
	}
	for _, f := range []string{"x/y", "x/mine", "x/z"} {
		if _, err := os.Stat(filepath.Join(base, f)); err != nil {
			t.Errorf("a refused undo removed something: %v", err)
		}
	}
	if err := os.Remove(filepath.Join(base, "x/mine")); err != nil {
		t.Fatal(err)
	}
	todo, err := Plan(base, rows)
	if err != nil || len(todo) != 2 {
		t.Fatalf("%v %v", todo, err)
	}
	for _, r := range todo {
		if err := Undo(base, r); err != nil {
			t.Fatal(err)
		}
	}
	if b, err := os.ReadFile(filepath.Join(base, "x")); err != nil || string(b) != "x\n" {
		t.Errorf("x: %q %v", b, err)
	}
}
