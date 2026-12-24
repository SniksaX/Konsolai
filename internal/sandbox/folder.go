package sandbox

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/SniksaX/Konsolai/internal/safety"
)

// MaxFolderFiles is the most files KeepLeftovers copies one by one from a top
// folder, or from a folder of installed packages. A new folder that git ignores and
// a new one of packages have no limit: they are kept as a whole.
const MaxFolderFiles = 500

// folderMark starts the AfterHash of a folder kept as a whole. The hash of a
// file has no colon.
const folderMark = "folder:v1:"

// folderItem is one file or link of a folder, for its mark.
type folderItem struct {
	path string // relative to the folder, with slashes
	size int64
	link string
}

// markOf stands for the names, the sizes and the links of a folder, not for
// the contents: node_modules holds tens of thousands of files.
func markOf(items []folderItem) string {
	slices.SortFunc(items, func(a, b folderItem) int { return cmp.Compare(a.path, b.path) })
	h := sha256.New()
	for _, it := range items {
		fmt.Fprintf(h, "%s\x00%d\x00%s\x00", it.path, it.size, it.link)
	}
	return fmt.Sprintf("%s%d:%s", folderMark, len(items), hex.EncodeToString(h.Sum(nil)))
}

// FolderFiles returns the number of files in the mark of a folder that was
// kept as a whole. ok is false for the hash of a file.
func FolderFiles(afterHash string) (files int, ok bool) {
	rest, ok := strings.CutPrefix(afterHash, folderMark)
	if !ok {
		return 0, false
	}
	_, err := fmt.Sscanf(rest, "%d:", &files)
	return files, err == nil
}

// MarkFolder computes the mark of a folder on disk. It follows no link.
func MarkFolder(dir string) (string, error) {
	var items []folderItem
	fi, err := os.Lstat(dir)
	if err != nil {
		return "", err
	}
	if !fi.IsDir() {
		return "", fmt.Errorf("%s is not a folder", dir)
	}
	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		it := folderItem{path: filepath.ToSlash(p[len(dir)+1:])}
		if fi.Mode()&os.ModeSymlink != 0 {
			if it.link, err = os.Readlink(p); err != nil {
				return err
			}
		} else {
			it.size = fi.Size()
		}
		items = append(items, it)
		return nil
	})
	if err != nil {
		return "", err
	}
	return markOf(items), nil
}

// Group is one line of the question at the end of a turn: a top folder, a folder
// of installed packages, a new folder that git ignores, or the files without a
// folder.
type Group struct {
	// Name is what KeepLeftovers takes. "." stands for the files in the
	// project root.
	Name string
	// Files counts what can be kept.
	Files int
	// Whole says the folder is new and ignored by git: it is kept as one
	// record.
	Whole bool
	// RunsCode counts the files that ask again before they are kept.
	RunsCode int
	// Links counts the links to other packages in node_modules, which are among
	// Files.
	Links int
	// TooMany says the folder has more than MaxFolderFiles and is refused.
	TooMany bool
	// Label and Lines describe a group that PackageGroups made. Without is what
	// is left out of its folders when only the other one is kept.
	Label   string
	Lines   []string
	Without []string
	// Entries are the files, without those that can never be kept.
	Entries []Entry
}

// MaxLinks is how many links to other packages that are left out a question or
// a note names one by one.
const MaxLinks = 200

// LinksTo counts links to other packages, for the user.
func LinksTo(n int) string {
	if n == 1 {
		return "1 link to another package in node_modules"
	}
	return fmt.Sprintf("%d links to other packages in node_modules", n)
}

// PackageGroups makes at most two groups from what is in folders of installed
// packages: what plain installs brought, and everything else there. rest are the
// other entries.
func PackageGroups(list []Entry, p Packages) (groups []Group, rest []Entry) {
	in, other := Group{Name: "installed"}, Group{Name: "others"}
	for _, e := range list {
		if e.Install || e.Installed > 0 {
			in.Entries = append(in.Entries, e)
			in.Files += max(1, e.Installed)
			in.Links += e.Links
		}
		if e.Other || e.Others > 0 {
			other.Entries = append(other.Entries, e)
			other.Files += max(1, e.Others)
			if e.Installed == 0 {
				other.Links += e.Links
			}
		}
		if !e.Install && !e.Other && e.Installed+e.Others == 0 {
			rest = append(rest, e)
		}
	}
	if len(in.Entries) > 0 {
		var labels []string
		for _, i := range p.Installs {
			var counts []string
			in.Lines = append(in.Lines, i.Title()+":")
			for _, l := range i.Lines() {
				in.Lines = append(in.Lines, "  "+l)
			}
			for _, f := range i.Folders {
				counts = append(counts, f.Lines()...)
			}
			for _, l := range i.Locks {
				counts = append(counts, ShownName(l.Path))
			}
			labels = append(labels, i.Title()+": "+strings.Join(counts, ", "))
			other.Without = append(other.Without, i.Paths...)
		}
		in.Label = strings.Join(labels, "; ")
		groups = append(groups, in)
	}
	if len(other.Entries) > 0 {
		var names []string
		programs := 0
		for _, o := range p.Others {
			if safety.InstalledProgram(o.Path) {
				programs++
			} else {
				names = append(names, ShownName(o.Path))
			}
		}
		if n := len(names); n > 3 {
			names = append(names[:3], fmt.Sprintf("and %d more", n-3))
		}
		if programs > 0 {
			names = append(names, Count(programs, "program"))
		}
		for _, l := range p.OtherLocks {
			names = append(names, ShownName(l.Path))
		}
		other.Label = "Other parts of the installed packages: " + strings.Join(names, ", ") + ", " + Count(other.Files, "file")
		_, detail := p.Question()
		other.Lines = append([]string{"Other parts of the installed packages, which no single plain install left like this:"}, strings.Split(detail, "\n")...)
		for _, o := range p.Others {
			in.Without = append(in.Without, o.Paths...)
		}
		if len(groups) > 0 {
			groups[0].Without = in.Without
		}
		groups = append(groups, other)
	}
	return groups, rest
}

// Groups sorts leftovers for the question. never holds what cannot be kept.
func Groups(list []Entry) (groups []Group, never []Entry) {
	at := map[string]int{}
	for _, e := range list {
		if e.Never {
			never = append(never, e)
			continue
		}
		if e.Kind == Folder {
			groups = append(groups, Group{Name: e.Path, Files: e.Files, Links: e.Links, Whole: true, Entries: []Entry{e}})
			continue
		}
		name := cmp.Or(e.Group, topFolder(e.Path))
		i, ok := at[name]
		if !ok {
			i = len(groups)
			at[name] = i
			groups = append(groups, Group{Name: name})
		}
		g := &groups[i]
		g.Files++
		g.Links += e.Links
		g.TooMany = g.Files > MaxFolderFiles
		if e.RunsCode {
			g.RunsCode++
		}
		g.Entries = append(g.Entries, e)
	}
	return groups, never
}

func topFolder(rel string) string {
	if top, _, below := strings.Cut(rel, "/"); below {
		return top
	}
	return "."
}
