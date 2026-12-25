package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/sandbox"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/undo"
)

func TestShouldForceRestore(t *testing.T) {
	askRestore = func(interaction.Interactor, string, string) (bool, error) { return true, nil }
	t.Cleanup(func() { askRestore = confirmRestoreAnyway })
	ok, err := shouldForceRestore(false, nil, "", "")
	if err != nil || !ok {
		t.Fatalf("restore %v %v", ok, err)
	}
	ok, err = shouldForceRestore(true, nil, "", "")
	if err != nil || ok {
		t.Fatalf("--yes skips %v %v", ok, err)
	}
	askRestore = func(interaction.Interactor, string, string) (bool, error) { return false, nil }
	ok, err = shouldForceRestore(false, nil, "", "")
	if err != nil || ok {
		t.Fatalf("skip %v %v", ok, err)
	}
}

func undoStore(t *testing.T) *store.Store {
	t.Helper()
	raw := os.Getenv("KONSOLAI_TEST_DATABASE_URL")
	if raw == "" {
		t.Skip("KONSOLAI_TEST_DATABASE_URL not set")
	}
	var tok [6]byte
	_, _ = rand.Read(tok[:])
	schema := "ktu_" + hex.EncodeToString(tok[:])
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, raw)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = admin.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE") })
	st, err := store.OpenWith(ctx, raw, store.OpenOptions{SearchPath: schema})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	return st
}

// TestUndoCommand runs /undo over what a sandboxed command can leave: a new
// folder, a link, a change that was never written, and a file changed since.
func TestUndoCommand(t *testing.T) {
	for _, c := range []struct {
		name         string
		yes, restore bool
		left         string
		pending      int
		asked        int
	}{
		{"asked and yes", false, true, "a.go", 0, 2},
		{"asked and no", false, false, "a.go node_modules", 2, 2},
		{"--yes skips what changed", true, true, "a.go node_modules", 2, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			st, ctx, dir := undoStore(t), context.Background(), t.TempDir()
			write := func(rel, text string) {
				p := filepath.Join(dir, rel)
				if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			write("a.go", "by hand")
			write("dist/x", "1")
			write("node_modules/x", "1")
			if err := os.Symlink("a.go", filepath.Join(dir, "l")); err != nil {
				t.Fatal(err)
			}
			mark, err := sandbox.MarkFolder(filepath.Join(dir, "dist"))
			if err != nil {
				t.Fatal(err)
			}
			write("node_modules/later", "2")
			id, err := st.CreateSession(ctx, store.NewSession{Profile: "p", CWD: dir, Mode: "act", Model: "m", Title: "t"})
			if err != nil {
				t.Fatal(err)
			}
			for i, in := range []store.FileChangeIn{
				{Path: "a.go", ExistedBefore: true, Before: []byte("old"), AfterHash: undo.Hash([]byte("new")), Diff: "d"},
				{Path: "dist", AfterHash: mark, Diff: "new folder: 1 files, contents not stored\n"},
				{Path: "node_modules", AfterHash: mark, Diff: "new folder: 1 files, contents not stored\n"},
				{Path: "l", AfterHash: undo.Hash([]byte("a.go")), Diff: "new link\n+a.go\n"},
				{Path: "never", AfterHash: "x", Diff: "d"},
			} {
				in.SessionID, in.Seq = id, i+1
				if err := st.RecordFileChange(ctx, in); err != nil {
					t.Fatal(err)
				}
			}
			var titles []string
			askRestore = func(_ interaction.Interactor, title, _ string) (bool, error) {
				titles = append(titles, title)
				return c.restore, nil
			}
			t.Cleanup(func() { askRestore = confirmRestoreAnyway })
			out := undoOutput(t, func() {
				if code := runUndo(ctx, memory.NewGuard(st, nil), nil, dir, c.yes, interaction.NewNonInteractive(true), nil); code != 0 {
					t.Errorf("exit code %d", code)
				}
			})
			for _, want := range []string{"node_modules: changed since: 2 files now, 1 recorded", "never: already as it was before", "undo covers files changed by tools and files kept from sandboxed commands"} {
				if !strings.Contains(out, want) {
					t.Errorf("%q is missing in\n%s", want, out)
				}
			}
			if len(titles) != c.asked || c.asked > 0 && !strings.Contains(titles[0], "delete the folder") {
				t.Errorf("questions: %q", titles)
			}
			list, err := os.ReadDir(dir)
			if err != nil {
				t.Fatal(err)
			}
			var left []string
			for _, d := range list {
				left = append(left, d.Name())
			}
			if got := strings.Join(left, " "); got != c.left {
				t.Errorf("left %q, want %q", got, c.left)
			}
			if rows, err := st.UndoCandidates(ctx, nil, dir); err != nil || len(rows) != c.pending {
				t.Errorf("%d changes are still open, %v", len(rows), err)
			}
		})
	}
}

func undoOutput(t *testing.T, fn func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = w
	done := make(chan string)
	go func() { b, _ := io.ReadAll(r); done <- string(b) }()
	fn()
	os.Stdout = old
	_ = w.Close()
	return <-done
}
