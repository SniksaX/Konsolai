package sandbox

import (
	"os"
	"slices"
	"testing"
)

func TestDatabases(t *testing.T) {
	db, wal, shm := "SQLite format 3\x00x", "7\x7f\x06\x83\x00", "\x18\xe2\x2d\x00\x00"
	var list []Held
	add := func(path, before, after string, mode os.FileMode, reason string) {
		h := Held{Change: Change{Path: path, Existed: before != "", Before: []byte(before), After: []byte(after)}}
		if h.Reason = h.describe(0o644, mode); reason != "" {
			h.Reason = reason + "; " + h.Reason
		}
		list = append(list, h)
	}
	add("d/a.db", "", db, 0o644, "")
	add("d/a.db-wal", "", wal, 0o644, "")
	add("d/a.db-shm", "", shm, 0o644, "")
	want := []string{"d/a.db", "d/a.db-shm", "d/a.db-wal"}
	add("d/program.db", "", "\x7fELF\x00", 0o644, "")      // not the content
	add("d/Makefile", "", db, 0o644, "")                   // not the name
	add("d/run.db", "", db, 0o755, "")                     // can be executed
	add("d/old.db", "x\x00", db, 0o644, "")                // was there before
	add("d/later.db", "", db, 0o644, "it runs code later") // has another reason
	add("d/a.db-journal", "", wal, 0o644, "")
	add("e/a.db-wal", "", wal, 0o644, "")       // no database next to it
	add("d/program.db-wal", "", wal, 0o644, "") // that one is no database
	add("d/b.db", "", db, 0o644, "")
	add("d/b.db-wal", "", "\x7fELF\x00", 0o644, "")
	want = append(want, "d/b.db")
	var got []string
	for path, of := range Databases(list) {
		got = append(got, path)
		if of != path[:len("d/a.db")] {
			t.Errorf("%s belongs to %s", path, of)
		}
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}
