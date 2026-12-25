package sandbox

import (
	"fmt"
	"slices"
	"strings"

	"github.com/SniksaX/Konsolai/internal/safety"
)

// This file holds what the questions say about folders of installed packages.
// packages_linux.go sorts what waits there.

// PlainInstall marks a Command that is one plain install, with nothing of the
// turn's own work that could run in it.
type PlainInstall struct {
	// Text is the command as the user saw it, and Dir its folder.
	Text, Dir string
	// Folders are the names of the folders that it fills, and Locks those of its
	// lock files. Only those above or below the command's folder are its own.
	Folders, Locks []string
	// Again is safety.Install.Again.
	Again string
}

// Packages sorts what waits in folders of installed packages by where it came
// from. Changes to a package that was there before the turn and that no plain
// install made are not in here.
type Packages struct {
	// Installs are the plain installs whose files are still as they left them.
	Installs []Installed
	// Others is everything else that is new there.
	Others []Package
	// OtherLocks are npm lock files as another command with network left them. One
	// that names packages from other places is not in here: it needs a yes of its
	// own.
	OtherLocks []LockFile
	// Version changes with every write to Others and OtherLocks.
	Version string
	// Caches are the folders of tools that are left out, see safety.ToolCache.
	Caches []string
	// Built are folders of build output. Their files are in the lists too.
	Built []Built
	// Left is what cannot be copied from new folders there.
	Left []Refusal
	// Stays are the folders that a plain install changed too much to be copied.
	// Nothing of them is in here or in the list of entries.
	Stays []Stay
}

// Stay is a folder of packages that stays as it is in the project, because a copy
// of only a part of it would mix two installs.
type Stay struct {
	Path string
	// Files is how many files changed, without new folders. Why says what is too
	// much.
	Files int
	Why   string
	// More says that other commands of the turn changed the folder too.
	More bool
	// exact are the approved commands. again installs what one of the locks lists,
	// and there says which of these the project has.
	exact []string
	again string
	locks []string
	there map[string]bool
}

// Run is the command that brings the packages to the project after the rest is
// kept. locks says of a lock file of the turn whether it will be there.
func (s Stay) Run(locks map[string]bool) string {
	for _, l := range s.locks {
		there, changed := locks[l]
		if s.again != "" && (there || !changed && s.there[l]) {
			return s.again
		}
	}
	return strings.Join(s.exact, " && ")
}

// Lines say what stays and why.
func (s Stay) Lines() []string {
	out := []string{"Not copied: " + ShownName(s.Path) + ", " + s.Why + ".",
		"  A part of it would mix two installs, so the whole folder stays as it is, also without the new packages and programs."}
	if s.More {
		out = append(out, "  Other commands of this turn changed it too. An install does not bring that back.")
	}
	return out
}

// ToRun are the commands for all these folders, for one line.
func ToRun(list []Stay, locks map[string]bool) string {
	var out []string
	for _, s := range list {
		if cmd := s.Run(locks); !slices.Contains(out, cmd) {
			out = append(out, cmd)
		}
	}
	return VisibleName(strings.Join(out, " && "))
}

// StayNote tells the model what these folders hold from now on.
func StayNote(list []Stay, locks map[string]bool) string {
	return "The new packages of this turn were not copied: " + StayPaths(list) + " in the project still has the packages from before this turn, until the user runs: " + ToRun(list, locks)
}

// StayPaths names the folders.
func StayPaths(list []Stay) string {
	var out []string
	for _, s := range list {
		out = append(out, ShownName(s.Path))
	}
	return strings.Join(out, ", ")
}

// Installed is what one plain install brought.
type Installed struct {
	Command string
	Folders []InstalledFolder
	Locks   []LockFile
	// Paths are its parts of new folders. Others can be in the same folder.
	Paths []string
}

// InstalledFolder counts for one folder of packages.
type InstalledFolder struct {
	Path string
	// Packages are new or changed. Files are new or changed, without Programs.
	Packages, Files, Programs int
	// Replaced and Deleted are files of Old packages, which were there before.
	Old, Replaced, Deleted int
}

// LockFile is a lock file as the install left it. Text says what is in it.
type LockFile struct {
	Path, Text string
	// Asks says that it names packages from other places, so that it needs a yes
	// of its own.
	Asks bool
}

// Package is something in a folder of packages that no plain install left like
// this.
type Package struct {
	Path  string
	Files int
	Why   string
	// Paths are what a no leaves out.
	Paths []string
}

// Lines describes the folders for the user, one or two lines for each.
func (f InstalledFolder) Lines() (out []string) {
	var parts []string
	if f.Packages > 0 {
		parts = append(parts, Count(f.Packages, "package"))
	}
	if f.Files > 0 {
		parts = append(parts, Count(f.Files, "file"))
	}
	if f.Programs > 0 {
		parts = append(parts, Count(f.Programs, "program"))
	}
	if len(parts) > 0 {
		out = append(out, strings.Join(parts, ", ")+" in "+ShownName(f.Path))
	}
	if f.Old > 0 {
		out = append(out, fmt.Sprintf("%s there before: %s replaced, %d deleted", oldPackages(f.Old), Count(f.Replaced, "file"), f.Deleted))
	}
	return out
}

func topPackages(rel string) string { return safety.DependencyFolder(rel + "/x") }

func oldPackages(n int) string {
	if n == 1 {
		return "1 package was"
	}
	return fmt.Sprintf("%d packages were", n)
}

// CountPackages is how many packages the installs brought.
func (p Packages) CountPackages() (n int) {
	for _, in := range p.Installs {
		for _, f := range in.Folders {
			n += f.Packages
		}
	}
	return n
}

// Title names the command, for a heading.
func (in Installed) Title() string {
	return `Installed by "` + cutLine(VisibleName(in.Command), 200) + `", which you approved`
}

// Lines are the folders and lock files of the install.
func (in Installed) Lines() (out []string) {
	for _, f := range in.Folders {
		out = append(out, f.Lines()...)
	}
	for _, l := range in.Locks {
		text := ShownName(l.Path)
		if l.Text != "" {
			text += "  " + l.Text
		}
		if l.Asks {
			text += "  (asks again)"
		}
		out = append(out, text)
	}
	return out
}

// LeftOut is the one line about tool caches, or "".
func (p Packages) LeftOut() string {
	if len(p.Caches) == 0 {
		return ""
	}
	const most = 6
	top := topPackages(p.Caches[0])
	one := top != ""
	for _, c := range p.Caches {
		one = one && topPackages(c) == top
	}
	var names []string
	for i, c := range p.Caches {
		if i == most {
			names = append(names, fmt.Sprintf("and %d more", len(p.Caches)-most))
			break
		}
		if one {
			c = strings.TrimPrefix(c, top+"/")
		}
		names = append(names, ShownName(c))
	}
	in := ""
	if one {
		in = " in " + ShownName(top)
	}
	return "Left out: " + Count(len(p.Caches), "tool cache") + in + " (" + strings.Join(names, ", ") + ")"
}

// Question is the one question about Others and OtherLocks.
func (p Packages) Question() (title, detail string) {
	lines := p.OtherLines(MaxLinks)
	things := "these " + fmt.Sprint(len(p.Others)) + " parts"
	if len(p.Others) == 1 {
		things = "this part"
	}
	things += " of the installed packages"
	for _, l := range p.OtherLocks {
		things += " and " + ShownName(l.Path)
		lines = append(lines, ShownName(l.Path)+"  "+l.Text)
	}
	if len(p.Left) > 0 {
		lines = append(lines, "Not copied with it:")
	}
	for i, r := range p.Left {
		if i == MaxLinks {
			lines = append(lines, fmt.Sprintf("  and %d more", len(p.Left)-i))
			break
		}
		lines = append(lines, "  "+VisibleName(r.Path)+" ("+VisibleName(r.Reason)+")")
	}
	return "keep " + things + "? No single plain install that you approved left them like this. No diff shows what is in them, and they can run when you use the project",
		strings.Join(lines, "\n")
}

// OtherParts are things in folders of packages with the same reason.
type OtherParts struct {
	Why string
	// What counts them. One alone that is no program is its only name, and What
	// then counts its files.
	What  string
	Names []string
	// Several says that Why holds for each of several things.
	Several bool
}

// OtherParts sorts Others by reason.
func (p Packages) OtherParts() (out []OtherParts) {
	at := map[string]int{}
	var parts [][]Package
	for _, o := range p.Others {
		i, ok := at[o.Why]
		if !ok {
			i = len(parts)
			at[o.Why], parts = i, append(parts, nil)
		}
		parts[i] = append(parts[i], o)
	}
	for _, list := range parts {
		o := OtherParts{Why: list[0].Why, Several: len(list) > 1}
		if o.What, o.Names = otherTotals(list); !o.Several && len(o.Names) == 1 {
			o.What, o.Names = Count(list[0].Files, "file"), []string{ShownName(list[0].Path)}
		}
		out = append(out, o)
	}
	return out
}

// OtherLines describes Others: each reason once, with the totals and then at most
// so many names in all. Programs are only counted.
func (p Packages) OtherLines(most int) (out []string) {
	parts := p.OtherParts()
	for i, o := range parts {
		if i == most {
			return append(out, fmt.Sprintf("and %d more reasons", len(parts)-i))
		}
		names := o.Names
		switch {
		case o.Several:
			out = append(out, o.What+". Each of them: "+o.Why)
		case len(names) == 1:
			out = append(out, fmt.Sprintf("%s  %s  (%s)", names[0], o.What, o.Why))
			continue
		default:
			out = append(out, o.What+"  ("+o.Why+")")
		}
		if n := len(names); n > most {
			names = append(names[:most:most], fmt.Sprintf("and %d more", n-most))
		}
		out = append(out, wrapNames(names)...)
	}
	return out
}

// otherTotals counts the parts of a list, and names those that are no programs.
func otherTotals(list []Package) (what string, names []string) {
	top := topPackages(list[0].Path)
	for _, o := range list {
		if topPackages(o.Path) != top {
			top = ""
		}
	}
	packages, files, programs := 0, 0, 0
	for _, o := range list {
		if safety.InstalledProgram(o.Path) {
			programs++
			continue
		}
		if _, real := safety.PackageAt(o.Path + "/x"); real {
			packages++
		}
		files += o.Files
		name := o.Path
		if top != "" {
			name = strings.TrimPrefix(name, top+"/")
		}
		names = append(names, ShownName(name))
	}
	var parts []string
	for _, c := range []struct {
		n    int
		what string
	}{{packages, "package"}, {files, "file"}, {programs, "program"}} {
		if c.n > 0 {
			parts = append(parts, Count(c.n, c.what))
		}
	}
	what = strings.Join(parts, ", ")
	if top != "" {
		what += " in " + ShownName(top)
	}
	return what, names
}

// wrapNames writes a list of names in lines of a readable length.
func wrapNames(names []string) (out []string) {
	const width = 96
	line := ""
	for i, name := range names {
		if i < len(names)-1 {
			name += ","
		}
		if line != "" && len(line)+1+len(name) > width {
			out = append(out, "  "+line)
			line = ""
		}
		if line != "" {
			line += " "
		}
		line += name
	}
	if line != "" {
		out = append(out, "  "+line)
	}
	return out
}

// Count is "1 file" or "3 files".
func Count(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}

func cutLine(s string, most int) string {
	if r := []rune(s); len(r) > most {
		return string(r[:most]) + " ..."
	}
	return s
}
