package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/sandbox"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/testsupport/vt"
	"github.com/SniksaX/Konsolai/internal/ui"
	"github.com/SniksaX/Konsolai/internal/ui/theme"
	"github.com/SniksaX/Konsolai/internal/undo"
)

// On a color terminal the files are rows of a frame, below their diffs, and the
// last lines say what the project is like now.
func TestUndoFrame(t *testing.T) {
	for _, c := range []struct {
		name, touch string
		open        bool // the session is the open one
		keys        string
		want        []string
		code        int
	}{
		{name: "this session", open: true, keys: "y", want: []string{
			"╭─ Undo the changes of this session? ──────────────────────────────────────────────────────────╮",
			"│  slug.js             goes back to the version before                                         │",
			"│  slug.test.mjs       is removed                                                              │",
			"│  node_modules        2 files are removed                                                     │",
			"╰─ y undo · n leave it ────────────────────────────────────────────────────────────────────────╯",
			" ✓ Undone. Your project is as it was before this session.",
			"     1  - old", "     1  + new", "or commands run outside the sandbox."}},
		{name: "an earlier one", keys: "y", want: []string{"─ Undo the changes of an earlier session? ─", " ✓ Undone. The files are as they were before that session."}},
		{name: "changed since", open: true, touch: "slug.js", keys: "yn", want: []string{
			"goes back to the version before, but it changed since, so it asks again",
			"Restore the file anyway?", "by hand", " ! slug.js   modified since, skipped", " ! 1 file stays as it is. The others are as they were before."}},
		{name: "no", open: true, keys: "n", code: 3, want: []string{"✗ Left as it is"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			st, ctx := undoStore(t), context.Background()
			dir := t.TempDir()
			write := func(name, text string) {
				t.Helper()
				if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			write("slug.js", "new\n")
			write("slug.test.mjs", "test\n")
			write("node_modules/a/x", "1")
			write("node_modules/b/x", "1")
			mark, err := sandbox.MarkFolder(filepath.Join(dir, "node_modules"))
			if err != nil {
				t.Fatal(err)
			}
			id, err := st.CreateSession(ctx, store.NewSession{Profile: "p", CWD: dir, Mode: "act", Model: "m", Title: "t"})
			if err != nil {
				t.Fatal(err)
			}
			for i, in := range []store.FileChangeIn{
				{Path: "node_modules", AfterHash: mark, Diff: "new folder: 2 files, contents not stored\n"},
				{Path: "slug.js", ExistedBefore: true, Before: []byte("old\n"), AfterHash: undo.Hash([]byte("new\n")), Diff: "@@ -1 +1 @@\n-old\n+new\n"},
				{Path: "slug.test.mjs", AfterHash: undo.Hash([]byte("test\n")), Diff: "@@ -0,0 +1 @@\n+test\n"},
			} {
				in.SessionID, in.Seq = id, i+1
				if err := st.RecordFileChange(ctx, in); err != nil {
					t.Fatal(err)
				}
			}
			if c.touch != "" {
				write(c.touch, "by hand\n")
			}
			t.Setenv("NO_COLOR", "")
			t.Setenv("COLUMNS", "96")
			defer theme.Force(true, true, "amber", theme.Dark)()
			defer ui.SetLook(true)()
			keys := c.keys
			ui.SetKeyReader(func() (byte, error) { k := keys[0]; keys = keys[1:]; return k, nil })
			defer ui.SetKeyReader(nil)
			current := func() string {
				if c.open {
					return id
				}
				return "another"
			}
			raw := undoOutput(t, func() {
				if code := runUndo(ctx, memory.NewGuard(st, nil), nil, dir, false, ui.NewInteractor(ui.InteractorOptions{}), current); code != c.code {
					t.Errorf("exit code %d", code)
				}
			})
			// What was on the screen at some time, and what is there at the end.
			out := theme.StripANSI(raw)
			for _, w := range c.want {
				if !strings.Contains(out, w) {
					t.Errorf("%q is missing in\n%s", w, out)
				}
			}
			scr := vt.New(96, 60)
			_, _ = scr.Write([]byte(raw))
			if end := scr.All(); strings.Contains(end, "╭") || !strings.Contains(end, "     1  + test") {
				t.Errorf("a frame stayed\n%s", end)
			}
		})
	}
}
