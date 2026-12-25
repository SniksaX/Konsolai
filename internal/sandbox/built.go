package sandbox

// Built is a folder of build output, such as client/dist, that is new in the
// project and in which commands of this turn made every file.
type Built struct {
	Folder string
	// Command made most of Files, or is "" when nobody knows.
	Command string
	// Files are the plain ones. One that a check found something in is named
	// like any other file instead.
	Files []string
	// Ignored says that git ignores the folder. It is kept as a whole, so the
	// files that are named by themselves are in Odd, and Diff has the diffs of
	// Files as far as there is room.
	Ignored bool
	Odd     []Held
	Diff    string
}

// Made is the command for the user, on one line.
func (b Built) Made() string {
	if b.Command == "" {
		return "a command"
	}
	return cutLine(VisibleName(b.Command), 120)
}

// Line says all of it, for a question.
func (b Built) Line() string {
	return ShownName(b.Folder) + ", " + Count(len(b.Files), "file") + ", made by " + b.Made() + b.ignored()
}

func (b Built) ignored() string {
	if b.Ignored {
		return ", git ignores it"
	}
	return ""
}
