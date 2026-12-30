package sandbox

import (
	"cmp"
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

	"github.com/SniksaX/Konsolai/internal/repo"
	"github.com/SniksaX/Konsolai/internal/safety"
)

// sorting is what waits in folders of installed packages, by where it came from.
// It is made from one state of the layer: the same Mark gives the same one.
type sorting struct {
	l *layer
	// waits has every staged path in such a folder, and the lock files that a
	// command with network left.
	waits map[string]Waiting
	units map[string]*unit
	// online are the files of tool caches that a command with network left, and
	// the folders above them. Everything else in such a cache is left out.
	online map[string]bool
	caches map[string]bool
	// part is the install of a path, or others.
	part map[string]int
	// extras are those of Preview, or nil.
	extras *extras
	Packages
}

// installRun is a plain install of the turn. dir is its folder in the project, and
// tops are the folders of packages that it changed.
type installRun struct {
	PlainInstall
	dir  string
	tops map[string]bool
}

// top is the folder of installed packages that holds rel, or "". One in which git
// tracks a file is like any other folder of the project.
func (l *layer) top(rel string) string {
	if top := safety.DependencyFolder(rel); !l.tracked[top] {
		return top
	}
	return ""
}

// toolCache is safety.ToolCache for the folders of top. Everywhere else it is
// safety.PythonCache, or a folder with a report about test coverage. One of these
// in which git tracks a file is like any other folder of the project.
func (l *layer) toolCache(rel string) string {
	if l.top(rel) != "" {
		return safety.ToolCache(rel)
	}
	for _, dir := range safety.BuildFolders(rel) {
		if l.reports[dir] && !l.tracked[dir] && !l.offered {
			return dir
		}
	}
	if cache := safety.PythonCache(rel); !l.tracked[cache] {
		return cache
	}
	return ""
}

// askTracked asks git about the folders of packages, the caches of Python and the
// folders of build output that hold one of paths and are not known yet. One of
// the last kind counts as tracked when a file tool wrote in it.
func (l *layer) askTracked(ctx context.Context, paths []string) {
	var ask []string
	seen := map[string]bool{"": true}
	for _, p := range paths {
		p += "/x" // the folder itself can be gone
		for _, dir := range append(safety.BuildFolders(p), safety.DependencyFolder(p), safety.PythonCache(p)) {
			if _, known := l.tracked[dir]; !known && !seen[dir] {
				seen[dir] = true
				ask = append(ask, dir)
			}
		}
	}
	if l.tracked == nil {
		l.tracked, l.reports = map[string]bool{}, map[string]bool{}
	}
	tracked := repo.Tracked(ctx, l.turn.Project, ask)
	for _, dir := range ask {
		l.tracked[dir] = tracked[dir] // without a repository there is no answer
	}
	for rel := range l.named {
		for _, dir := range safety.BuildFolders(rel) {
			l.tracked[dir] = true
		}
	}
	for _, p := range paths {
		for _, dir := range safety.BuildFolders(p) {
			if path.Base(dir) == "coverage" && safety.CoverageReport(p) {
				l.reports[dir] = true
			}
		}
	}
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
func (l *layer) sortPackages(ctx context.Context, c Changes) *sorting {
	paths := make([]string, len(c.List))
	for i, w := range c.List {
		paths[i] = w.Path
	}
	l.askTracked(ctx, paths)
	s := &sorting{l: l, waits: map[string]Waiting{}, units: map[string]*unit{}, online: map[string]bool{}, caches: map[string]bool{}, part: map[string]int{}}
	for _, w := range c.List {
		inside := w.Path + "/x" // a cache or a package that is gone is one path
		if w.Kind != Deleted {
			inside = w.Path
		}
		if cache := l.toolCache(inside); cache != "" {
			// What a download put into the packages is a part of them.
			if !w.Online || l.top(inside) == "" {
				s.caches[cache] = true
				continue
			}
			for p := w.Path; p != cache; p = path.Dir(p) {
				s.online[p] = true
			}
			s.online[cache] = true
		}
		if l.top(w.Path) == "" {
			if safety.DependencyFolder(w.Path) == "" && w.Kind != Deleted && (l.installOf(w.Path, w.stamp) > 0 || safety.IsPackageLock(path.Base(w.Path)) && l.isOnline(w.Path, w.stamp)) {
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
		if o.install > 0 && o.stamp.exists && !there[rel] && l.top(rel) != "" && l.toolCache(rel) == "" {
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

// keep takes the tool caches out of a scan. It lists each file of a deleted
// folder, so there can be caches in it that no staged path names.
func (s *sorting) keep(ctx context.Context, all []Entry) []Entry {
	paths := make([]string, len(all))
	for i, e := range all {
		paths[i] = e.Path
	}
	s.l.askTracked(ctx, paths)
	return slices.DeleteFunc(all, func(e Entry) bool {
		inside := e.Path
		if e.Kind == Deleted {
			inside += "/x"
		}
		cache := s.l.toolCache(inside)
		if cache == "" || s.online[e.Path] {
			return false
		}
		s.caches[cache] = true
		return true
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

// group names the folder whose files count together with rel.
func (s *sorting) group(rel string) string {
	return cmp.Or(s.extra(rel), s.l.top(rel), topFolder(rel))
}

// extra is the key of the Extra that holds rel, or "".
func (s *sorting) extra(rel string) string {
	if s.extras == nil {
		return ""
	}
	return s.extras.of[rel]
}

// stay finds the folders of packages in which too much changed: more files than
// are kept from one folder, or more bytes than are kept at once. Only a part of
// such a folder could be copied, and that would be a mix of two installs. So all
// of it is taken out of both lists. files is a scan, whole the same after
// wholeFolders, and named are files that do not count. count is what place needs.
func (s *sorting) stay(files, whole []Entry, named map[string]bool) (_, _ []Entry, count map[string]int) {
	count = map[string]int{}
	type total struct{ size, largest int64 }
	bytes := map[string]*total{}
	for i := range whole {
		e := &whole[i]
		if e.Kind == Folder {
			continue
		}
		e.Group = s.group(e.Path)
		if e.Never || named[e.Path] {
			continue
		}
		if s.extra(e.Path) != "" {
			continue // the Extra counts them
		}
		count[e.Group]++
		if s.l.top(e.Path) == "" {
			continue
		}
		w, _ := s.waiting(*e)
		installed := s.l.installOf(w.Path, w.stamp) > 0
		t := bytes[e.Group]
		if t == nil {
			t = &total{}
			bytes[e.Group] = t
		}
		for _, root := range []string{filepath.Join(s.l.dir, "up"), s.l.turn.Project} {
			fi, err := os.Lstat(filepath.Join(root, e.Path))
			if err != nil || !fi.Mode().IsRegular() || !installed {
				continue
			}
			t.size += fi.Size()
			t.largest = max(t.largest, fi.Size())
		}
	}
	gone := map[string]bool{}
	for top, t := range bytes {
		n := count[top]
		st := Stay{Path: top, Files: n, there: map[string]bool{}}
		s.commands(&st)
		what := Count(n, "changed file") + " without those of new packages"
		switch {
		case n > MaxFolderFiles:
			st.Why = what + fmt.Sprintf(", more than the %d that are kept from one folder", MaxFolderFiles)
		case len(st.exact) == 0:
			continue // each file has its own reason
		case t.largest > maxFileBytes:
			st.Why = what + ", one of them larger than " + size(maxFileBytes)
		case t.size > maxKeepBytes:
			st.Why = what + ", together larger than " + size(maxKeepBytes)
		default:
			continue
		}
		gone[top] = true
		if len(st.exact) > 0 {
			s.Stays = append(s.Stays, st)
		} else {
			// No approved command brings it back, so there is none to name.
			whole = append(whole, Entry{Path: top, Kind: Changed, Never: true, Files: n, Reason: tooManyFiles(n)})
		}
	}
	slices.SortFunc(s.Stays, func(a, b Stay) int { return strings.Compare(a.Path, b.Path) })
	for c := range s.caches {
		if gone[s.l.top(c+"/x")] {
			delete(s.caches, c)
		}
	}
	out := func(e Entry) bool { return gone[s.l.top(e.Path+"/x")] && !gone[e.Path] || gone[e.Path] && !e.Never }
	return slices.DeleteFunc(files, out), slices.DeleteFunc(whole, out), count
}

// commands finds the plain installs that changed the folder, in their order, and
// how to repeat them.
func (s *sorting) commands(st *Stay) {
	home := path.Dir(st.Path)
	in := func(dir, cmd string) string {
		if dir == "." {
			return cmd
		}
		return "(cd " + shellWord(dir) + " && " + cmd + ")"
	}
	var again []string
	for _, r := range s.l.installs {
		if !r.tops[st.Path] {
			continue
		}
		st.exact = append(st.exact, in(r.dir, r.Text))
		words := strings.Fields(r.Again)
		if len(words) == 0 || len(again) == 0 || again[0] != words[0] {
			again = words
		}
		for _, w := range words {
			if !slices.Contains(again, w) {
				again = append(again, w)
			}
		}
		st.locks = st.locks[:0]
		for _, name := range r.Locks {
			st.locks = append(st.locks, path.Join(home, name))
		}
	}
	if len(again) > 0 {
		st.again = in(home, strings.Join(again, " "))
	}
	for _, l := range st.locks {
		_, err := os.Lstat(filepath.Join(s.l.turn.Project, l))
		st.there[l] = err == nil
	}
	for rel, w := range s.waits {
		if s.l.top(rel) == st.Path && s.l.installOf(rel, w.stamp) == 0 {
			st.More = true
		}
	}
	for name, u := range s.units {
		st.More = st.More || u.cut && s.l.top(name+"/x") == st.Path
	}
}

// shellWord quotes a word that the shell would not take as it is.
func shellWord(s string) string {
	if strings.Trim(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789._/@+") == "" && !strings.HasPrefix(s, "-") {
		return s
	}
	return quote(s)
}

// place decides for every file of a scan. whole is the scan after wholeFolders,
// where this is noted in the entries. count says how many single files wait in a
// group: one with too many is refused, so they are nobody's part. Neither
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
		if whole[i].Packages = s.l.top(e.Path+"/x") != ""; whole[i].Packages {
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
			installs[id], counts[id] = &Installed{Command: s.l.installs[id-1].Text}, map[string]*InstalledFolder{}
		}
		return installs[id]
	}
	rest := map[string]*Package{}
	sum := sha256.New()
	for _, e := range all {
		w, ok := s.waiting(e)
		if !ok || e.Never || s.extra(e.Path) != "" {
			continue
		}
		top := s.l.top(e.Path)
		id := s.l.installOf(w.Path, w.stamp)
		if top == "" {
			if _, hidden := in(e.Path); hidden {
				continue
			}
			lock := s.lock(e.Path)
			switch {
			case id > 0:
				s.part[e.Path] = id
				install(id).Locks = append(install(id).Locks, lock)
			case !lock.Asks:
				s.part[e.Path] = others
				s.OtherLocks = append(s.OtherLocks, lock)
				fmt.Fprintf(sum, "%q %v\n", e.Path, w.stamp)
			}
			continue
		}
		at, inFolder := in(e.Path)
		if inFolder && !whole[at].Packages || !inFolder && count[s.group(e.Path)] > MaxFolderFiles {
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

// lock describes the lock file that a command with network left.
func (s *sorting) lock(rel string) LockFile {
	before, _ := readSmall(filepath.Join(s.l.turn.Project, rel))
	after, _ := readSmall(filepath.Join(s.l.dir, "up", rel))
	text, why, _ := s.l.readLock(rel, before, after)
	return LockFile{Path: rel, Text: text, Asks: why != ""}
}

// readLock says what a lock file of a command with network holds, and why it needs a yes of
// its own. show is then what the user must see.
func (l *layer) readLock(rel string, before, after []byte) (text, why, show string) {
	if !safety.IsPackageLock(path.Base(rel)) {
		return "", "", ""
	}
	got, err := safety.ReadPackageLock(before, after, l.registries(path.Dir(rel)))
	if err != nil {
		return "it cannot be read", "it cannot be read as a lock file, so nobody knows what it lists", ""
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
			b.WriteString("\n  address " + cutLine(ShownName(p.From), 300))
		}
		b.WriteString("\n  " + p.Why)
		if p.Script {
			b.WriteString(", and it has an install script")
		}
		b.WriteString("\n")
	}
	n := Count(len(got.Odd), "package")
	return text, n + " in it with an address that is not at registry.npmjs.org or at a registry that the project had set before this turn", strings.TrimSuffix(b.String(), "\n")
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
	return x.s.l.toolCache(inside) != "" && !x.s.online[rel]
}
