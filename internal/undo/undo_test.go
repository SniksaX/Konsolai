package undo

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/SniksaX/Konsolai/internal/store"
)

// TestUndoOfADeletedFile: the sandbox records deletions with an empty after
// hash. The file and its folder come back, and a new file of that name counts
// as changed since.
func TestUndoOfADeletedFile(t *testing.T) {
	base := t.TempDir()
	row := store.FileChangeRow{Path: "old/a.go", ExistedBefore: true, BeforeContent: []byte("a\n")}
	cur, err := Current(base, row)
	if err != nil || !Matches(cur, row) {
		t.Fatalf("a deleted file: %v, matches %v", err, Matches(cur, row))
	}
	if err := Restore(base, row); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(base, "old/a.go")
	if b, err := os.ReadFile(p); err != nil || string(b) != "a\n" {
		t.Fatalf("restored: %q %v", b, err)
	}
	if fi, err := os.Stat(p); err != nil || fi.Mode().Perm() != 0o644 {
		t.Errorf("mode: %v %v", fi.Mode(), err)
	}
	cur, err = Current(base, row)
	if err != nil || Matches(cur, row) {
		t.Errorf("a file that exists again counts as deleted: %v", err)
	}
	if err := os.WriteFile(p, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if cur, err = Current(base, row); err != nil || Matches(cur, row) {
		t.Errorf("an empty file counts as deleted: %v", err)
	}
	// A missing file is still an error for every other change.
	if _, err := Current(base, store.FileChangeRow{Path: "none", ExistedBefore: true, AfterHash: "x"}); err == nil {
		t.Error("a missing edited file read without an error")
	}
}
