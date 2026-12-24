package sandbox

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/SniksaX/Konsolai/internal/safety"
)

// sorting is what waits in folders of installed packages, by where it came from.
// It is made from one state of the layer: the same Mark gives the same one.
type sorting struct {
	l *layer
	// waits has every staged path in such a folder, and the lock files that an
	// install left.
	waits map[string]Waiting
	units map[string]*unit
	// online are the files of tool caches that a command with network left, and
	// the folders above them. Everything else in such a cache is left out.
	online map[string]bool
	caches map[string]bool
	// part is the install of a path, or others.
	part map[string]int
	Packages
}

// others stands in sorting.part for what needs the one question.
const others = -1

// unit is an installed package, or a file in the folder that is in none.
type unit struct {
	path string
	// real says that it is a package. fresh says that the project has none.
	real, fresh bool
	// mixed says that not all of it is as an install left it, and why.
	mixed bool
	why   string
	// cut says that a later command deleted a part of it.
	cut bool
}

// installOf returns the plain install that left a staged path as it is, or 0.
func (l *layer) installOf(rel string, stamp fingerprint) int {
	if !l.isOnline(rel, stamp) {
		return 0
	}
	return l.brought[rel].install
}

// owns reports a path that belongs to an install in the folder dir of the
// project: its folder of packages or its lock file, above or below dir.
func (in *PlainInstall) owns(dir, rel string) bool {
	at, names := rel, in.Locks
	if top := safety.DependencyFolder(rel); top != "" {
		at, names = top, in.Folders
	}
	if !slices.Contains(names, path.Base(at)) {
		return false
	}
	home := path.Dir(at)
	return home == "." || home == dir || dir == "." || strings.HasPrefix(dir, home+"/") || strings.HasPrefix(home, dir+"/")
}

// sortPackages looks at every staged path once.
func (l *layer) sortPackages(c Changes) *sorting {
	s := &sorting{l: l, waits: map[string]Waiting{}, units: map[string]*unit{}, online: map[string]bool{}, caches: map[string]bool{}, part: map[string]int{}}
	for _, w := range c.List {
		inside := w.Path + "/x" // a cache or a package that is gone is one path
		if w.Kind != Deleted {
			inside = w.Path
		}
		if cache := safety.ToolCache(inside); cache != "" {
			if !w.Online {
				s.caches[cache] = true
				continue
			}
			for p := w.Path; p != cache; p = path.Dir(p) {
				s.online[p] = true
			}
			s.online[cache] = true
		}
		if safety.DependencyFolder(w.Path) == "" {
			if w.Kind != Deleted && l.installOf(w.Path, w.stamp) > 0 {
				s.waits[w.Path] = w
			}
			continue
		}
		s.waits[w.Path] = w
		u := s.unit(w.Path)
		switch _, known := l.brought[w.Path]; {
		case l.installOf(w.Path, w.stamp) > 0:
		case w.Online:
			u.mix("a command with network that is more than one plain install left it")
		case known:
			u.mix("it changed after its download")
		case l.restored:
			u.mix("it was saved when the sandbox was lost")
		default:
			u.mix("a command without network made or changed it")
		}
	}
	// What an install brought and a later command took away.
	there := c.paths()
	for rel, o := range l.brought {
		if o.install > 0 && o.stamp.exists && !there[rel] && safety.DependencyFolder(rel) != "" && safety.ToolCache(rel) == "" {
			if name, _ := safety.PackageAt(rel); s.units[name] != nil {
				s.units[name].mix("a part of it was deleted after its download")
				s.units[name].cut = true
			}
		}
	}
	// A package is left out with those that lie in it.
	for name, u := range s.units {
		for dir := path.Dir(name); dir != "."; dir = path.Dir(dir) {
			if above := s.units[dir]; above != nil && above.fresh && above.mixed {
				u.mix("it is in " + VisibleName(dir))
			}
		}
	}
	return s
}

func (u *unit) mix(why string) {
	if u.why == "" || u.why > why { // the same words for every order
		u.why = why
	}
	u.mixed = true
}

func (s *sorting) unit(rel string) *unit {
	name, real := safety.PackageAt(rel)
	u := s.units[name]
	if u == nil {
		_, err := os.Lstat(filepath.Join(s.l.turn.Project, name))
		u = &unit{path: name, real: real, fresh: err != nil}
		s.units[name] = u
	}
	return u
}

// keep takes the tool caches out of a scan.
func (s *sorting) keep(all []Entry) []Entry {
	return slices.DeleteFunc(all, func(e Entry) bool {
		inside := e.Path
		if e.Kind == Deleted {
			inside += "/x"
		}
		return safety.ToolCache(inside) != "" && !s.online[e.Path]
	})
}

// waiting finds the staged path that stands for e: the files of a deleted folder
// are one.
func (s *sorting) waiting(e Entry) (Waiting, bool) {
	for p := e.Path; p != "."; p = path.Dir(p) {
		if w, ok := s.waits[p]; ok && (p == e.Path || w.Kind == Deleted && e.Kind == Deleted) {
			return w, true
		}
	}
	return Waiting{}, false
}

// place decides for every file of a scan. whole is the scan after wholeFolders,
// where this is noted in the entries. count says how many single files wait in a
// top folder: one with too many is refused, so they are nobody's part. Neither
// is what cannot be copied, such as a link that leaves its folder.
func (s *sorting) place(ctx context.Context, all, whole []Entry, count map[string]int) error {
	folders := map[string]int{}
	refused := map[string]bool{}
	for i, e := range whole {
		if e.Kind != Folder {
			continue
		}
		folders[e.Path] = i
		if err := s.l.lookIn(ctx, &whole[i], s.without(nil)); err != nil {
			return err
		}
		if whole[i].Packages = safety.DependencyFolder(e.Path+"/x") != ""; whole[i].Packages {
			for _, r := range whole[i].Left {
				refused[r.Path] = true
			}
			s.Left = append(s.Left, whole[i].Left...)
		}
	}
	in := func(rel string) (int, bool) {
		for p := rel; p != "."; p = path.Dir(p) {
			if i, ok := folders[p]; ok {
				return i, true
			}
		}
		return 0, false
	}
	installs := map[int]*Installed{}
	counts := map[int]map[string]*InstalledFolder{}
	seen := map[string]bool{} // units that are counted
	install := func(id int) *Installed {
		if installs[id] == nil {
			installs[id], counts[id] = &Installed{Command: s.l.installs[id-1]}, map[string]*InstalledFolder{}
		}
		return installs[id]
	}
	rest := map[string]*Package{}
	sum := sha256.New()
	for _, e := range all {
		w, ok := s.waiting(e)
		if !ok || e.Never {
			continue
		}
		top := safety.DependencyFolder(e.Path)
		id := s.l.installOf(w.Path, w.stamp)
		if top == "" {
			if _, hidden := in(e.Path); !hidden {
				s.part[e.Path] = id
				install(id).Locks = append(install(id).Locks, s.lock(e.Path))
			}
			continue
		}
		at, inFolder := in(e.Path)
		if inFolder && !whole[at].Packages || !inFolder && count[topFolder(e.Path)] > MaxFolderFiles {
			continue
		}
		if inFolder && covers(refused, e.Path) {
			if e.Kind == Added || e.Kind == Linked {
				whole[at].Files--
			}
			continue
		}
		u := s.unit(e.Path)
		loose := !u.real && u.path == e.Path // it belongs to no package
		switch {
		case id > 0 && !u.cut && !(u.fresh && u.mixed):
			s.part[e.Path] = id
			dir := install(id)
			f := counts[id][top]
			if f == nil {
				f = &InstalledFolder{Path: top}
				counts[id][top] = f
			}
			switch {
			case e.Kind == Deleted:
			case safety.InstalledProgram(e.Path):
				f.Programs++
			default:
				f.Files++
			}
			key := fmt.Sprint(id, "\x00", u.path)
			if u.real && e.Kind != Deleted && !(e.Kind == Linked && e.Path == u.path) && !seen[key] {
				seen[key] = true
				f.Packages++
			}
			if !u.fresh && !loose {
				if !seen["old"+key] {
					seen["old"+key] = true
					f.Old++
				}
				if e.Kind == Deleted {
					f.Deleted++
				} else if e.Kind == Changed {
					f.Replaced++
				}
			}
			if inFolder && e.Kind != Deleted {
				dir.Paths = append(dir.Paths, e.Path)
				whole[at].Installed++
			}
		case inFolder || u.fresh || loose && w.Online:
			s.part[e.Path] = others
			p := rest[u.path]
			if p == nil {
				p = &Package{Path: u.path, Why: u.why}
				if u.fresh {
					p.Paths = []string{u.path}
				}
				rest[u.path] = p
			}
			p.Files++
			if e.Kind == Deleted {
				p.Why = u.why + ", and deleted it"
			}
			if !u.fresh {
				p.Paths = append(p.Paths, e.Path)
			}
			if inFolder {
				whole[at].Others++
			}
			fmt.Fprintf(sum, "%q %v\n", e.Path, w.stamp)
		}
	}
	for i := range whole {
		if e := &whole[i]; e.Kind == Folder && e.Packages && e.Files == 0 && len(e.Left) > 0 {
			e.Never, e.Reason = true, e.Left[0].Reason // nothing in it can be copied
		}
		if whole[i].Kind != Folder {
			whole[i].Install, whole[i].Other = s.part[whole[i].Path] > 0, s.part[whole[i].Path] == others
		}
	}
	ids := make([]int, 0, len(installs))
	for id := range installs {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		for _, f := range counts[id] {
			installs[id].Folders = append(installs[id].Folders, *f)
		}
		slices.SortFunc(installs[id].Folders, func(a, b InstalledFolder) int { return strings.Compare(a.Path, b.Path) })
		s.Installs = append(s.Installs, *installs[id])
	}
	for _, p := range rest {
		s.Others = append(s.Others, *p)
	}
	slices.SortFunc(s.Others, func(a, b Package) int { return strings.Compare(a.Path, b.Path) })
	for _, o := range s.Others {
		fmt.Fprintf(sum, "%q %d %s\n", o.Path, o.Files, o.Why)
	}
	s.Version = hex.EncodeToString(sum.Sum(nil))
	for c := range s.caches {
		s.Caches = append(s.Caches, c)
	}
	slices.Sort(s.Caches)
	return nil
}

// lock describes the lock file that an install left.
func (s *sorting) lock(rel string) LockFile {
	before, _ := readSmall(filepath.Join(s.l.turn.Project, rel))
	after, _ := readSmall(filepath.Join(s.l.dir, "up", rel))
	text, why, _ := s.l.readLock(rel, before, after)
	return LockFile{Path: rel, Text: text, Asks: why != ""}
}

// readLock says what a lock file of an install holds, and why it needs a yes of
// its own. show is then what the user must see.
func (l *layer) readLock(rel string, before, after []byte) (text, why, show string) {
	if !safety.IsPackageLock(path.Base(rel)) {
		return "", "", ""
	}
	got, err := safety.ReadPackageLock(before, after, l.registries(path.Dir(rel)))
	if err != nil {
		return "it cannot be read", "it cannot be read as a lock file, so nobody knows where its packages come from", ""
	}
	if text = VisibleName(got.String()); len(got.Odd) == 0 {
		return text, "", ""
	}
	var b strings.Builder
	for i, p := range got.Odd {
		if i == MaxLinks {
			fmt.Fprintf(&b, "and %d more\n", len(got.Odd)-i)
			break
		}
		b.WriteString(cutLine(ShownName(p.Path), 200))
		if p.Version != "" {
			b.WriteString(" " + cutLine(ShownName(p.Version), 80))
		}
		if p.From != "" {
			b.WriteString("\n  from " + cutLine(ShownName(p.From), 300))
		}
		b.WriteString("\n  " + p.Why)
		if p.Script {
			b.WriteString(", and it has an install script")
		}
		b.WriteString("\n")
	}
	n := Count(len(got.Odd), "package")
	return text, n + " in it not from registry.npmjs.org or a registry that the project had set before this turn", strings.TrimSuffix(b.String(), "\n")
}

// registries are the servers that the .npmrc in dir named before the turn. One
// that changed since does not count.
func (l *layer) registries(dir string) []string {
	p := filepath.Join(l.turn.Project, dir, ".npmrc")
	fi, err := os.Lstat(p)
	if err != nil {
		return nil
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok || !fi.Mode().IsRegular() || syscall.TimespecToNsec(st.Ctim) > l.turn.Since.UnixNano() {
		return nil
	}
	text, err := readSmall(p)
	if err != nil {
		return nil
	}
	return safety.Registries(text)
}

// leaving says which parts of a new folder are left out: tool caches, and what
// the user did not agree to. nil leaves out nothing.
type leaving struct {
	s       *sorting
	without map[string]bool
}

func (s *sorting) without(paths []string) *leaving {
	out := &leaving{s: s, without: map[string]bool{}}
	for _, p := range paths {
		out.without[path.Clean(p)] = true
	}
	return out
}

func (x *leaving) out(rel string, dir bool) bool {
	if x == nil {
		return false
	}
	if len(x.without) > 0 && covers(x.without, rel) {
		return true
	}
	inside := rel
	if dir {
		inside += "/x"
	}
	return safety.ToolCache(inside) != "" && !x.s.online[rel]
}
