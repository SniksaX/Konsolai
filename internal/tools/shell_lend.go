package tools

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/sandbox"
)

// A command with network sees the project without what waits in the sandbox. The
// model can name the waiting files that the command needs. The user sees them in
// the question about the command, and the yes counts for those versions only.

const (
	// maxLent and maxLentBytes bound what one question can show.
	maxLent      = 50
	maxLentBytes = 256 << 10
	// maxLentLines is the longest diff of a file that a command with network
	// wrote. A longer one is only named: it came from outside with a yes.
	maxLentLines = 400
	// maxNamedDrafts bounds a list for the model.
	maxNamedDrafts = 10
)

// Lending is what the question about a command with network must say about the
// files that wait in the sandbox. It holds real text and is for the user only.
type Lending struct {
	Files []LentFile
	// Packages are the folders of installed packages that the command gets.
	Packages []LentFolder
	// Unseen are the waiting files that the command does not get. Downloads are
	// those among them that only commands with network wrote: it can replace them.
	Unseen, Downloads []string
	// NewLocks are the named lock files that do not exist yet: the command writes
	// them.
	NewLocks []string
}

// LentFile is one waiting file that the command gets.
type LentFile struct {
	sandbox.Loan
	// Scripts says how it can run code with network, or is "".
	Scripts string
	// Hidden says that its diff is long and not in the question.
	Hidden bool
}

// LentFolder is a folder of installed packages. Files that commands with network
// wrote there are counted, not shown: they came from outside with a yes. Every
// other file in it is a LentFile.
type LentFolder struct {
	Path           string
	Files, Deleted int
}

// Lending is empty for any other command.
func (a *shellAction) Lending() Lending { return a.lending }

// lend prepares the waiting files for a command with network. names is what the
// model named; nil says that it named nothing, not even an empty list.
func (t *shellTool) lend(a *shellAction, names []string) error {
	c, err := t.box.Changes(context.Background())
	if err != nil {
		return fmt.Errorf("tools: run_shell: %w", err)
	}
	chosen, err := t.chosenDrafts(a, names, c.List)
	if err != nil {
		return err
	}
	if a.noEnv {
		// A package manager does not need them, and the question lists them among
		// what the command does not see.
		chosen = slices.DeleteFunc(chosen, func(p string) bool {
			return safety.IsEnvFile(path.Base(p)) && safety.DependencyFolder(p) == ""
		})
	}
	chosen, shown := wholeFolders(chosen, c.List)
	given := make(map[string]bool, len(chosen))
	for _, p := range chosen {
		given[p] = true
	}
	var rest []safety.Draft
	for _, w := range c.List {
		if !given[w.Path] {
			rest = append(rest, safety.Draft{Path: w.Path, Fetched: w.Fetched, Cache: offlineCache(w) != ""})
			if w.Fetched {
				a.lending.Downloads = append(a.lending.Downloads, w.Path)
			} else {
				a.lending.Unseen = append(a.lending.Unseen, w.Path)
			}
		}
	}
	// A model that named the files thought about it. Without that, a program
	// that can read anything needs every one of them.
	strict := t.box.TryFirst && names == nil
	if need := safety.NeededDrafts(a.cmd, t.guard.Root(), a.cwd, rest, strict, maxNamedDrafts+1); len(need) > 0 {
		more := ""
		if i := slices.IndexFunc(need, func(p string) bool { return safety.ToolCache(p+"/x") == p }); i >= 0 {
			more = fmt.Sprintf(". %s is a cache that a command without network wrote. It does not come with the packages. Delete it without network first, or name it as well", sandbox.ShownName(need[i]))
		} else if strict {
			more = `. If it needs none of them, call it with "files": []`
		}
		return fmt.Errorf("run_shell: refused: a command with network sees the project without the changes that wait in the sandbox, and this one could need or overwrite %s. "+
			"Nothing ran and nothing was lost. Call run_shell again with \"needs\": \"network\" and put these into \"files\" exactly as they are named here, next to what you named already. Do not name the folder around them: a folder stands for all below it, and one question can show at most %d files. The user sees their diffs and is asked. Or run it without network%s",
			draftNames(need), maxLent, more)
	}
	if len(chosen) == 0 {
		return nil
	}
	if shown > maxLent {
		return fmt.Errorf("run_shell: refused: \"files\" stands for %d waiting files, and one question can show at most %d. Name only those that the command needs. "+
			"Installed packages count only when a command without network wrote them: make such a folder again with network, in one command with the install", shown, maxLent)
	}
	loans, err := t.box.Lend(context.Background(), chosen)
	if err != nil {
		return fmt.Errorf("tools: run_shell: %w", err)
	}
	size := 0
	a.lent = map[string]string{}
	for _, l := range loans {
		if dir := safety.ToolCache(l.Path); l.Refuse != "" && dir != "" {
			return fmt.Errorf("run_shell: refused: the command cannot get %s: %s. It is a cache that a command without network wrote. Delete %s without network, then run this command again", sandbox.ShownName(l.Path), sandbox.VisibleName(l.Refuse), sandbox.ShownName(dir))
		}
		if l.Refuse != "" {
			return fmt.Errorf("run_shell: refused: the command cannot get %s: %s", sandbox.ShownName(l.Path), sandbox.VisibleName(l.Refuse))
		}
		if l.Package {
			a.lent[l.Path] = l.Approval
			a.lending.addPackage(safety.DependencyFolder(l.Path), l.Deleted)
			continue
		}
		f := LentFile{Loan: l}
		if !l.Deleted {
			f.Scripts = safety.NetworkScripts(a.cmd, t.projectDir(a), l.Path, l.After, l.Runs)
			if f.Scripts == "" && l.Held != "" {
				f.Scripts = l.Held
			}
		}
		if f.Hidden = l.Online && strings.Count(l.Diff, "\n") > maxLentLines; !f.Hidden {
			size += len(l.Diff)
		}
		a.lent[l.Path] = l.Approval
		a.lending.Files = append(a.lending.Files, f)
	}
	if size > maxLentBytes {
		return fmt.Errorf("run_shell: refused: the diffs of the files in \"files\" are too long for one question (%d KiB, at most %d). Name only those that the command needs", size>>10, maxLentBytes>>10)
	}
	return nil
}

// wholeFolders adds everything that waits in a folder of installed packages when
// the command gets a part of it: half an install is a broken one. The cache of a
// build in there is no part of it. shown counts the paths that the question must
// show.
func wholeFolders(chosen []string, list []sandbox.Waiting) (all []string, shown int) {
	given, folders := map[string]bool{}, map[string]bool{}
	for _, p := range chosen {
		given[p] = true
		if dir := safety.DependencyFolder(p); dir != "" {
			folders[dir] = true
		}
	}
	for _, w := range list {
		dir := safety.DependencyFolder(w.Path)
		if !given[w.Path] && (!folders[dir] || offlineCache(w) != "") {
			continue
		}
		all = append(all, w.Path)
		if !w.Online || dir == "" {
			shown++
		}
	}
	return all, shown
}

// offlineCache returns the ToolCache that holds w, or "" when there is none or
// when a command with network wrote w.
func offlineCache(w sandbox.Waiting) string {
	if w.Online {
		return ""
	}
	return safety.ToolCache(w.Path)
}

func (l *Lending) addPackage(dir string, deleted bool) {
	i := slices.IndexFunc(l.Packages, func(f LentFolder) bool { return f.Path == dir })
	if i < 0 {
		i, l.Packages = len(l.Packages), append(l.Packages, LentFolder{Path: dir})
	}
	if deleted {
		l.Packages[i].Deleted++
	} else {
		l.Packages[i].Files++
	}
}

// projectDir is the command's folder relative to the project root, or "" when it
// is not in the project.
func (t *shellTool) projectDir(a *shellAction) string {
	rel, err := filepath.Rel(t.guard.Root(), a.cwd)
	if err != nil || !filepath.IsLocal(rel) {
		return ""
	}
	return filepath.ToSlash(rel)
}

// chosenDrafts turns the names into waiting paths. A name can be relative to the
// current directory or to the command's own, and a folder stands for everything
// that waits below it.
func (t *shellTool) chosenDrafts(a *shellAction, names []string, list []sandbox.Waiting) ([]string, error) {
	picked := map[string]bool{}
	for _, name := range names {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		found, inside, known, lock := false, false, false, ""
		for _, dir := range []string{t.guard.Base(), a.cwd} {
			abs := name
			if !filepath.IsAbs(abs) {
				abs = filepath.Join(dir, name)
			}
			rel, err := filepath.Rel(t.guard.Root(), filepath.Clean(abs))
			if err != nil || !filepath.IsLocal(rel) {
				continue
			}
			rel, inside = filepath.ToSlash(rel), true
			for _, w := range list {
				if w.Path == rel || rel == "." || strings.HasPrefix(w.Path, rel+"/") || w.Kind == sandbox.Deleted && strings.HasPrefix(rel, w.Path+"/") {
					found = true
					// Whoever names all packages does not mean the cache in there.
					if dir := offlineCache(w); dir == "" || rel == dir || strings.HasPrefix(rel, dir+"/") {
						picked[w.Path] = true
					}
				}
			}
			if found {
				break
			}
			if _, err := os.Lstat(filepath.Join(t.guard.Root(), rel)); err == nil {
				known = true
			} else if t.newLock(a, rel) {
				lock = rel
			}
		}
		switch {
		case !inside:
			return nil, fmt.Errorf("run_shell: \"files\" can only name files of the project, not %s", sandbox.VisibleName(name))
		case !found && !known && lock != "":
			if !slices.Contains(a.lending.NewLocks, lock) {
				a.lending.NewLocks = append(a.lending.NewLocks, lock)
			}
		case !found && !known:
			return nil, fmt.Errorf("run_shell: \"files\": %s does not exist, neither in the sandbox nor in the project", sandbox.VisibleName(name))
		}
		// A file without a waiting change needs nothing: the command sees it.
	}
	return slices.Sorted(maps.Keys(picked)), nil
}

// newLock reports the lock file of the command's own package manager, in the
// command's folder or above it, where the first install writes it.
func (t *shellTool) newLock(a *shellAction, rel string) bool {
	dir, folder := t.projectDir(a), path.Dir(rel)
	return safety.WritesLock(a.cmd, path.Base(rel)) && dir != "" && (folder == "." || folder == dir || strings.HasPrefix(dir, folder+"/"))
}

// newLocks tells the user about NewLocks, or is "".
func (l Lending) newLocks() string {
	switch len(l.NewLocks) {
	case 0:
		return ""
	case 1:
		return "It will write " + draftNames(l.NewLocks) + ", which does not exist yet."
	}
	return "It will write " + draftNames(l.NewLocks) + ", which do not exist yet."
}

func draftNames(paths []string) string {
	var out []string
	for i, p := range paths {
		if i == maxNamedDrafts {
			return strings.Join(out, ", ") + " and more"
		}
		out = append(out, sandbox.ShownName(p))
	}
	return strings.Join(out, ", ")
}

// lentNames is the short text about the lent files for the title. The model may
// see it, so it holds names only.
func (l Lending) title() string {
	if len(l.Files)+len(l.Packages) == 0 {
		return ""
	}
	var names, packages, scripts []string
	for _, f := range l.Packages {
		packages = append(packages, f.Path+"/")
	}
	for _, f := range l.Files {
		names = append(names, f.Path)
		if f.Scripts != "" {
			scripts = append(scripts, f.Path)
		}
	}
	what := "It also gets this file as it waits in the sandbox: "
	if len(names) > 1 {
		what = fmt.Sprintf("It also gets these %d files as they wait in the sandbox: ", len(names))
	}
	out := ""
	if len(names) > 0 {
		out = " " + what + draftNames(names) + "."
	}
	if len(packages) > 0 {
		out += " It gets the installed packages in " + draftNames(packages) + ", which it can run."
	}
	if len(scripts) > 0 {
		out += " Code or scripts can run with network from " + draftNames(scripts) + "."
	}
	return out
}

// errLent says that a lent file is not the one the user saw.
func errLent(err error) string {
	return strings.TrimPrefix(err.Error(), sandbox.ErrMoved.Error()+": ") + " changed after the user was asked. Nothing ran. Call run_shell again; the user is asked about the new version"
}

// noFiles refuses "files" for a command on the host.
func noFiles(names []string) error {
	if len(names) == 0 {
		return nil
	}
	return errors.New("run_shell: refused: a command outside the sandbox never gets files that wait in it. Leave \"files\" out, or run it with \"needs\": \"network\"")
}
