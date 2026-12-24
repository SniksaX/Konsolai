package main

import (
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/ui"
	"github.com/SniksaX/Konsolai/internal/undo"
)

// whoseChanges names the session whose changes an undo takes back. It is the last
// one of the project with changes, which need not be the open one.
func whoseChanges(id string, current func() string) string {
	switch {
	case current == nil:
		return "the last session"
	case current() == id:
		return "this session"
	}
	return "an earlier session"
}

// undoQuestion is the question about all files for a color terminal. rows are in
// the order of the undo, the newest change first.
func undoQuestion(base string, rows []store.FileChangeRow, whose string) interaction.Question {
	q := interaction.UndoConfirmQuestion("Undo the changes of " + whose + "?")
	var back, gone, folders, other []interaction.UndoItem
	seen := map[string]bool{}
	for i, r := range slices.Backward(rows) {
		if r.Diff != "" {
			q.Diff += "diff --git a/" + r.Path + " b/" + r.Path + "\n" + strings.TrimRight(r.Diff, "\n") + "\n"
		}
		if seen[r.Path] { // the oldest change says what comes back
			continue
		}
		seen[r.Path] = true
		newest := rows[slices.IndexFunc(rows, func(o store.FileChangeRow) bool { return o.Path == r.Path })]
		item := interaction.UndoItem{Path: r.Path}
		state, err := undo.Check(base, newest)
		n, folder := undo.Folder(r)
		switch {
		case err == nil && state == undo.Done && newest.ID == rows[i].ID:
			item.Text = "is already as it was before"
			other = append(other, item)
		case r.UndoBlocked != "" || newest.UndoBlocked != "":
			item.Text = "stays as it is: " + r.UndoBlocked
			if r.UndoBlocked == "" {
				item.Text = "stays as it is: " + newest.UndoBlocked
			}
			other = append(other, item)
		case errors.Is(err, fs.ErrNotExist):
			item.Text = "stays as it is: it is not there anymore"
			other = append(other, item)
		case err != nil:
			item.Text = "stays as it is: " + err.Error()
			other = append(other, item)
		default:
			asks := ""
			if state == undo.Changed {
				asks = ", but it changed since, so it asks again"
			}
			switch {
			case folder:
				item.Text = fmt.Sprintf("%s removed%s", countFiles(n), asks)
				folders = append(folders, item)
			case r.ExistedBefore:
				item.Text = "goes back to the version before" + asks
				back = append(back, item)
			default:
				item.Text = "is removed" + asks
				gone = append(gone, item)
			}
		}
	}
	q.Undo = slices.Concat(back, gone, folders, other)
	return q
}

func countFiles(n int) string {
	if n == 1 {
		return "1 file is"
	}
	return fmt.Sprintf("%d files are", n)
}

// lookOnly is text that a frame shows. Without the look it was printed before.
func lookOnly(text string) string {
	if ui.Look() {
		return text
	}
	return ""
}

// undoLines prints what happened to each file.
type undoLines struct {
	look    bool
	whose   string
	done    int
	skipped int
}

const undoCovers = "undo covers files changed by tools and files kept from sandboxed commands; not .git, commits or commands run outside the sandbox"

func (o *undoLines) file(path, text string, ok bool) {
	if ok {
		o.done++
	} else {
		o.skipped++
	}
	if !o.look {
		fmt.Printf("%s: %s\n", path, text)
		return
	}
	fmt.Println(ui.ResultLine(ok, path, text))
}

func (o *undoLines) end() {
	if !o.look {
		fmt.Println(undoCovers)
		return
	}
	switch {
	case o.skipped == 0 && o.whose == "this session":
		fmt.Println(ui.ResultLine(true, "Undone. Your project is as it was before this session.", ""))
	case o.skipped == 0:
		fmt.Println(ui.ResultLine(true, "Undone. The files are as they were before "+strings.Replace(o.whose, "an earlier", "that", 1)+".", ""))
	default:
		text := "1 file stays as it is."
		if o.skipped > 1 {
			text = fmt.Sprintf("%d files stay as they are.", o.skipped)
		}
		if o.done > 0 {
			text += " The others are as they were before."
		}
		fmt.Println(ui.ResultLine(false, text, ""))
	}
	fmt.Println(ui.MutedText(strings.ToUpper(undoCovers[:1]) + undoCovers[1:] + "."))
}
