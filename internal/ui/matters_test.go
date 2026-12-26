package ui

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/ui/theme"
)

const makeDiff = "diff --git a/Makefile b/Makefile\n--- /dev/null\n+++ b/Makefile\n@@ -0,0 +1,2 @@\n+all:\n+\techo hi\n"

func matterRows() []interaction.ReviewFile {
	return []interaction.ReviewFile{
		{Path: "Makefile", Kind: "new", Added: 2, RunsLater: true, Matters: "can run code later"},
		{Path: "server/store.ts", Kind: "changed", Added: 800, Removed: 8, Matters: "808 lines"},
	}
}

// The rows that matter have their reason next to the name, in the warn color.
func TestLookShowsWhatMatters(t *testing.T) {
	q := vitestQuestion()
	q.Diff += makeDiff
	q.Review.Files = append(matterRows(), q.Review.Files...)
	for _, width := range []int{96, 60} {
		scr := lookAt(t, width, 90)
		open, _, _ := asks(t, scr, q, "y")
		_, frame, _ := strings.Cut(open, "╭─")
		file, reason, long := strings.Index(frame, "Makefile"), strings.Index(frame, "can run code later, new"), strings.Index(frame, "808 lines, changed")
		if file < 0 || reason < file || long < reason || strings.Index(frame, "slug.js") < long {
			t.Errorf("width %d:\n%s", width, open)
		}
		if strings.Contains(frame, "runs or steers something later, ") || !strings.Contains(open, "Makefile  can run code later  new") {
			t.Errorf("width %d:\n%s", width, open)
		}
	}
	row := strings.Join(fileRow(matterRows()[0]).lines(20, 90), "\n")
	if !strings.Contains(row, asWarn("can run code later")) || theme.VisibleWidth(row) > 90 {
		t.Errorf("%q", row)
	}
	narrow := fileRow(matterRows()[0]).lines(20, 24)
	if !strings.Contains(strings.Join(narrow, "\n"), asWarn("can run code later")) {
		t.Errorf("%q", narrow)
	}
}

// The question about groups shows the same rows, and the diffs before it.
func TestKeepFilesShowsWhatMatters(t *testing.T) {
	q := interaction.KeepFilesQuestion("Commands changed files outside the plan. Keep them?",
		"1. (project root)\n   new      Makefile  (can run code later)", []string{"(project root) · 1 file, 1 can run code later"})
	q.Matters, q.Diff = matterRows()[:1], makeDiff
	check := func(name, text string) {
		t.Helper()
		at := 0
		for _, want := range []string{"echo hi", "outside the plan. Keep them?", "Makefile", "can run code later", "(project root) · 1 file"} {
			n := strings.Index(text[at:], want)
			if n < 0 {
				t.Fatalf("%s: %q is missing or too early in\n%s", name, want, text)
			}
			at += n
		}
	}
	scr := lookAt(t, 90, 40)
	seen := ""
	i := answers(t, scr, func() { seen = scr.All() }, "", "y")
	if a, err := i.Ask(context.Background(), q); err != nil || a.Choice != interaction.ChoiceApprove {
		t.Fatalf("%+v %v", a, err)
	}
	check("frame", seen)

	defer SetLook(false)()
	read, _ := scriptedLines("y")
	var out bytes.Buffer
	i = NewInteractor(InteractorOptions{LineReader: read, Err: &out})
	if a, err := i.Ask(context.Background(), q); err != nil || a.Choice != interaction.ChoiceApprove {
		t.Fatalf("%+v %v", a, err)
	}
	check("plain", out.String())
}
