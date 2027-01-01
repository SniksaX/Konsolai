package sandbox

import (
	"fmt"
	"strings"
)

// Extra is something that commands of the turn left and that is kept only when
// the user asks for it: a folder of build output, because a build makes it again,
// or the files that test commands left. One answer stands for all of it.
type Extra struct {
	// Folder is the folder of build output, or a single file of it. It is "" for
	// what test commands left.
	Folder string
	// Command made most of it, or is "" when nobody knows. Network says that it
	// had network.
	Command string
	Network bool
	// Ignored says that git ignores it.
	Ignored bool
	// Files counts all that a yes keeps, and NoDiff those of them that no diff can
	// show. Left counts what cannot be copied in any case.
	Files, NoDiff, Left int
	// Names are the files, for a folder only the first ones.
	Names []string
	// Diff has the diffs of the others as far as there is room.
	Diff string
	// Why says why none of it can be kept, or is "".
	Why string
	// Offers and Entry are what a yes keeps: files, or a new folder as a whole.
	Offers []Held
	Entry  *Entry
	// Refused is what Left counts.
	Refused []Refusal
}

// Name stands for it in a list.
func (x Extra) Name() string {
	if x.Folder == "" {
		return "what test commands left"
	}
	return ShownName(x.Folder)
}

// Made is the command for the user, on one line.
func (x Extra) Made() string { return Built{Command: x.Command}.Made() }

// About says all of it but the name.
func (x Extra) About() string {
	text := Count(x.Files, "file") + ", made by " + x.Made()
	if x.Network {
		text += " with network"
	}
	if x.Ignored {
		text += ", git ignores it"
	}
	switch {
	case x.NoDiff == x.Files && x.Files == 1:
		text += ", no diff can show it"
	case x.NoDiff > 0:
		text += fmt.Sprintf(", no diff can show %d of them", x.NoDiff)
	}
	if x.Left > 0 {
		text += fmt.Sprintf(", %d more cannot be copied", x.Left)
	}
	return text
}

// Line says all of it, for a question. What test commands left is named file by
// file.
func (x Extra) Line() string {
	if x.Folder != "" {
		return x.Name() + ", " + x.About()
	}
	return strings.Join(x.Shown(), ", ") + ": " + x.About()
}

// Shown are the names for the user.
func (x Extra) Shown() (out []string) {
	for _, rel := range x.Names {
		out = append(out, ShownName(rel))
	}
	return out
}
