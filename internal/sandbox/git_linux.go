package sandbox

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
)

// gitResult implements GitResult. sub is the layer git ran in.
type gitResult struct {
	GitChanges
	main, sub *layer
	meta      []gitFile
	// index is what the project's index listed before the command.
	index string
}

func (g *gitResult) Changes() GitChanges { return g.GitChanges }

type gitFile struct {
	rel     string
	deleted bool
	rank    int
}

// Order of the writes: a reader must never meet a name whose object is
// missing.
const (
	rankPack = iota
	rankObject
	rankLog
	rankOther
	rankIndex
	rankPackedRefs
	rankRef
	rankHead
	rankDelete
)

// gitNames are the files directly in .git that a command may change. Anything
// unknown blocks the result.
var gitNames = map[string]int{
	"HEAD": rankHead, "index": rankIndex, "packed-refs": rankPackedRefs,
	"ORIG_HEAD": rankOther, "FETCH_HEAD": rankOther, "MERGE_HEAD": rankOther, "MERGE_MSG": rankOther, "MERGE_MODE": rankOther,
	"SQUASH_MSG": rankOther, "CHERRY_PICK_HEAD": rankOther, "REVERT_HEAD": rankOther, "AUTO_MERGE": rankOther,
	"COMMIT_EDITMSG": rankOther, "TAG_EDITMSG": rankOther, "shallow": rankOther, "gc.log": rankOther,
}

// gitRule sorts one changed path below .git: written at a rank, dropped with a
// note, or blocking.
func gitRule(name string) (rank int, dropped, blocked bool) {
	if r, ok := gitNames[name]; ok {
		return r, false, false
	}
	top, rest, _ := strings.Cut(name, "/")
	switch {
	case strings.HasSuffix(name, ".lock"):
		return 0, false, true
	case name == "config", name == "config.worktree", name == "description", top == "hooks", top == "info":
		return 0, true, false
	case top == "refs" && rest != "":
		return rankRef, false, false
	case top == "logs" && rest != "":
		return rankLog, false, false
	case top == "objects":
		dir, file, _ := strings.Cut(rest, "/")
		switch {
		case dir == "pack" && strings.HasSuffix(file, ".idx"):
			return rankObject, false, false
		case dir == "pack" && strings.HasPrefix(file, "pack-"):
			return rankPack, false, false
		case len(dir) == 2 && isHex(dir) && isHex(file):
			return rankObject, false, false
		case rest == "info/packs", rest == "info/commit-graph":
			return rankOther, false, false
		}
	}
	// rebase and sequencer folders hold commands git runs later; alternates
	// and submodule folders lead to other repositories.
	return 0, false, true
}

func isHex(s string) bool {
	for _, c := range s {
		if !strings.ContainsRune("0123456789abcdef", c) {
			return false
		}
	}
	return s != ""
}

// RunGit implements Layer.
func (l *layer) RunGit(ctx context.Context, c GitCommand) (Outcome, GitResult, error) {
	if err := l.mu.lock(ctx); err != nil {
		return Outcome{}, nil, err
	}
	gone := l.gone
	l.mu.Unlock()
	if gone {
		return Outcome{}, nil, ErrLayerGone
	}
	if l.turn.SealGit {
		return Outcome{}, nil, errors.New("sandbox: .git cannot be changed here")
	}
	git := systemTool("git")
	if git == "" {
		return Outcome{}, nil, needsHost("git is not installed in a system folder")
	}
	line, err := gitLine(git, c.Args)
	if err != nil {
		return Outcome{}, nil, err
	}
	if err := privateWord(cmp.Or(c.Dir, l.turn.Project), c.Args); err != nil {
		return Outcome{}, nil, err
	}
	if fi, err := os.Lstat(filepath.Join(l.turn.Project, ".git")); err != nil || !fi.IsDir() {
		return Outcome{}, nil, needsHost("the project root has no .git folder")
	}
	sub, err := l.openGit(ctx)
	if err != nil {
		return Outcome{}, nil, err
	}
	g := &gitResult{main: l, sub: sub}
	clean := &addressCleaner{out: c.Out}
	c.Out = clean
	out, err := g.run(ctx, line, c)
	clean.flush()
	if err != nil {
		_ = g.Close()
		return out, nil, err
	}
	return out, g, nil
}

func (g *gitResult) run(ctx context.Context, line string, c GitCommand) (out Outcome, err error) {
	if g.index, err = g.sub.preflight(ctx); err != nil {
		return out, err
	}
	// Another branch can bring other filters, so they are checked again.
	line += "; code=$?; cd " + quote(g.sub.turn.Project) + "; " + filterCheck + " > /tmp/filter || exit; exit $code"
	if out, err = g.sub.Run(ctx, Command{Line: line, Dir: c.Dir, Out: c.Out}); err != nil {
		return out, err
	}
	after, err := g.sub.readTmp("filter")
	if err != nil {
		return out, err
	}
	if f := filtered(after); f != "" {
		g.block("%s goes through a git filter there; run the command yourself", f)
	}
	return out, g.inspect(ctx)
}

// indexState lists the project's index without its time stamps: every git
// status, also one an editor runs, rewrites the file with new ones.
func (l *layer) indexState(ctx context.Context) (string, error) {
	look, err := l.openGit(ctx)
	if err != nil {
		return "", err
	}
	defer look.Close()
	return look.preflight(ctx)
}

// Close drops what was not kept.
func (g *gitResult) Close() error { return g.sub.Close() }

func (g *gitResult) block(format string, args ...any) {
	if g.Blocked == "" {
		g.Blocked = fmt.Sprintf(format, args...)
	}
}

func (g *gitResult) inspect(ctx context.Context) error {
	all, err := g.sub.scan(ctx, "")
	if err != nil {
		return err
	}
	for _, e := range all {
		name, inGit := strings.CutPrefix(e.Path, ".git/")
		switch {
		case !inGit && e.Kind == Linked:
			g.block("%s is a link", e.Path)
		case !inGit && e.Never:
			g.block("%s: %s", e.Path, e.Reason)
		case !inGit:
			g.Files = append(g.Files, e)
		default:
			rank, dropped, blocked := gitRule(name)
			switch {
			case blocked:
				g.block("it changed %s, which Konsolai does not copy; run the command yourself", e.Path)
			case dropped:
				g.Dropped = append(g.Dropped, e.Path)
			case e.Kind == Linked || e.Kind == Special:
				g.block("%s is not a regular file", e.Path)
			case e.Kind == Deleted && strings.HasPrefix(name, "objects/"):
				// Old objects are harmless and may still be needed.
			case e.Kind == Deleted:
				g.meta = append(g.meta, gitFile{e.Path, true, rankDelete})
			default:
				g.meta = append(g.meta, gitFile{e.Path, false, rank})
			}
		}
	}
	sort.SliceStable(g.meta, func(i, j int) bool { return g.meta[i].rank < g.meta[j].rank })
	return nil
}

// Keep implements GitResult.
func (g *gitResult) Keep(ctx context.Context, filesApproved bool, r KeepRequest) (Report, error) {
	l := g.sub
	var rep Report
	if err := l.mu.lock(ctx); err != nil {
		return rep, err
	}
	defer l.mu.Unlock()
	if l.gone {
		return rep, ErrLayerGone
	}
	if r.Record == nil {
		return rep, errNoRecord
	}
	refuse := func(p, why string) { rep.Refused = append(rep.Refused, Refusal{p, why}) }
	if g.Blocked != "" {
		refuse(".git", g.Blocked)
		return rep, nil
	}
	if len(g.Files) > 0 && !filesApproved {
		for _, e := range g.Files {
			refuse(e.Path, "the git command changes project files and was not approved for that")
		}
		return rep, nil
	}
	root, err := os.OpenRoot(l.turn.Project)
	if err != nil {
		return rep, err
	}
	defer root.Close()

	// Holding git's own lock keeps the user's git out while files move.
	const lockName = ".git/index.lock"
	lock, err := root.OpenFile(lockName, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		refuse(".git", "another git command is running (.git/index.lock exists)")
		return rep, nil
	}
	lock.Close()
	defer func() { _ = root.Remove(lockName) }()

	// Every check comes before the first write.
	var writes []*pending
	used := 0
	for _, e := range g.Files {
		v := l.prepare(root, e.Path, r)
		switch {
		case v.refuse != "":
			refuse(e.Path, v.refuse)
		case v.held != "":
			rep.Held = append(rep.Held, Held{Change: v.write.Change, Reason: v.held})
		case v.write != nil:
			if used += len(v.write.Before) + len(v.write.After); used > maxKeepBytes {
				refuse(e.Path, reasonBudget)
				return rep, nil
			}
			writes = append(writes, v.write)
		}
	}
	var meta []gitFile
	for _, f := range g.meta {
		if err := checkParents(root, f.rel); err != nil {
			refuse(f.rel, err.Error())
			continue
		}
		if fi, err := root.Lstat(f.rel); err == nil && fi.IsDir() {
			// git leaves the empty folder of a deleted branch behind.
			if root.Remove(f.rel) != nil {
				refuse(f.rel, "a folder with that name is in the way")
				continue
			}
		}
		now := l.fingerprintOf(f.rel)
		if now.exists && strings.HasPrefix(f.rel, ".git/objects/") {
			continue // the same object: its name is its hash
		}
		moved := l.conflict(f.rel, now)
		if moved && f.rel == ".git/index" && now.exists {
			state, err := g.main.indexState(ctx)
			moved = err != nil || state != g.index
		}
		if moved {
			refuse(f.rel, reasonConflict)
			continue
		}
		meta = append(meta, f)
	}
	if len(rep.Refused) > 0 || len(rep.Held) > 0 {
		return rep, nil
	}
	for _, p := range writes {
		if err := r.Record(p.Change); err != nil {
			return rep, fmt.Errorf("sandbox: nothing was kept, a change could not be recorded: %w", err)
		}
	}
	files := func() error {
		for _, p := range writes {
			if err := write(root, p); err != nil {
				return fmt.Errorf("sandbox: %s: %w", p.Path, err)
			}
			rep.Kept = append(rep.Kept, p.Change)
		}
		writes = nil
		return nil
	}
	for _, f := range meta {
		if f.rank >= rankIndex {
			if err := files(); err != nil {
				return rep, err
			}
		}
		if err := l.copyMeta(root, f); err != nil {
			return rep, fmt.Errorf("sandbox: %s: %w", f.rel, err)
		}
	}
	if err := files(); err != nil {
		return rep, err
	}
	changed := make([]string, 0, len(rep.Kept))
	for _, c := range rep.Kept {
		changed = append(changed, c.Path)
	}
	err = g.main.gitMoved(changed)
	return rep, err
}

// copyMeta streams one file of .git: a pack can be large.
func (l *layer) copyMeta(root *os.Root, f gitFile) error {
	if f.deleted {
		err := root.Remove(f.rel)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	from := filepath.Join(l.dir, "up", f.rel)
	fi, err := os.Lstat(from)
	if err != nil {
		return err
	}
	src, err := os.OpenFile(from, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return err
	}
	defer src.Close()
	if got, err := src.Stat(); err != nil || !got.Mode().IsRegular() || !os.SameFile(got, fi) {
		return errNotRegular
	}
	dir := path.Dir(f.rel)
	if err := root.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	var id [8]byte
	_, _ = rand.Read(id[:])
	tmp := path.Join(dir, ".konsolai-keep-"+hex.EncodeToString(id[:]))
	dst, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(dst, src)
	if err == nil {
		err = dst.Chmod(fi.Mode().Perm() &^ 0o111)
	}
	if closeErr := dst.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = root.Rename(tmp, f.rel)
	}
	if err != nil {
		_ = root.Remove(tmp)
	}
	return err
}

// gitMoved brings the turn's layer up to date after a git result was kept.
func (l *layer) gitMoved(files []string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.gone {
		return nil
	}
	if _, err := l.refresh(".git"); err != nil {
		return err
	}
	return l.sync(files)
}
