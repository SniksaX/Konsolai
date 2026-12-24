package sandbox

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"

	"github.com/SniksaX/Konsolai/internal/safety"
)

// A command with network runs over the real project and sees nothing that waits
// here. Lending is the exception: the user saw these files in the question about
// the command, and the command gets exactly those versions.

// Lend implements Layer.
func (l *layer) Lend(ctx context.Context, paths []string) ([]Loan, error) {
	if err := l.mu.lock(ctx); err != nil {
		return nil, err
	}
	defer l.mu.Unlock()
	if l.gone {
		return nil, ErrLayerGone
	}
	root, err := os.OpenRoot(l.turn.Project)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	var out []Loan
	for _, rel := range paths {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		out = append(out, l.loan(root, path.Clean(rel)))
	}
	return out, nil
}

func (l *layer) loan(root *os.Root, rel string) Loan {
	no := func(why string) Loan { return Loan{Change: Change{Path: rel}, Refuse: why} }
	if !filepath.IsLocal(rel) || rel == "." || hasGitPart(rel) {
		return no(reasonGit)
	}
	kind, _, err := l.look(rel)
	switch {
	case err != nil:
		return no(err.Error())
	case kind == upNone:
		return no("it does not wait in the sandbox")
	}
	online, stamp := l.origin(rel, kind)
	pkg := online && safety.DependencyFolder(rel) != ""
	if kind == upGone && l.isProjectFolder(rel) {
		return Loan{Package: pkg, Online: online, Kind: Deleted, Change: Change{Path: rel, Existed: true, Deleted: true, Diff: "deleted folder, with everything in it\n", Approval: "folder gone"}}
	}
	if pkg {
		now := l.fingerprintOf(rel)
		if l.conflict(rel, now) {
			return no(reasonConflict)
		}
		out := Loan{Change: Change{Path: rel, Existed: now.exists, Deleted: kind == upGone, Approval: fmt.Sprint("online ", stamp)}, Online: true, Package: true, Kind: Added}
		if kind == upGone {
			out.Kind = Deleted
		} else if now.exists {
			out.Kind = Changed
		}
		return out
	}
	if kind == upLink {
		return no("a link cannot be given")
	}
	v := l.prepare(root, rel, KeepRequest{})
	switch {
	case v.refuse != "":
		return no(v.refuse)
	case v.write == nil:
		return no("it does not differ from the project")
	}
	p := v.write
	out := Loan{Change: p.Change, Online: online, Held: v.held, Runs: kind == upFile && p.mode&0o100 != 0}
	if hidden := p.describe(p.oldMode, p.mode); hidden != "" && !out.Online {
		return no("the question cannot show all of it: " + hidden)
	}
	return out
}

// origin reports what isOnline says of a staged path now, and its stamp.
func (l *layer) origin(rel string, kind upKind) (bool, fingerprint) {
	var stamp fingerprint
	if kind != upGone {
		fi, err := os.Lstat(filepath.Join(l.dir, "up", rel))
		if err != nil {
			return false, stamp
		}
		stamp = fingerprintFrom(fi)
	}
	return l.isOnline(rel, stamp), stamp
}

// give puts the lent files into sub, the fresh layer of one command. A version
// that the user did not see stops the command before it starts.
func (l *layer) give(sub *layer, lend map[string]string) error {
	if len(lend) == 0 {
		return nil
	}
	root, err := os.OpenRoot(l.turn.Project)
	if err != nil {
		return err
	}
	defer root.Close()
	paths := make([]string, 0, len(lend))
	for rel := range lend {
		paths = append(paths, rel)
	}
	sort.Strings(paths)
	sub.lent, sub.work, sub.workNodes = map[string]bool{}, map[string]bool{}, map[uint64]bool{}
	for _, rel := range paths {
		got := l.loan(root, rel)
		if got.Refuse != "" || got.Approval != lend[rel] || lend[rel] == "" {
			return fmt.Errorf("%w: %s", ErrMoved, VisibleName(rel))
		}
		if err := sub.take(l, rel); err != nil {
			return fmt.Errorf("sandbox: %s: %w", VisibleName(rel), err)
		}
		sub.lent[rel] = true
		if got.Online {
			continue
		}
		sub.work[rel] = true
		if fi, err := os.Lstat(filepath.Join(sub.dir, "up", rel)); err == nil && !isDeletedMark(fi) {
			sub.workNodes[fingerprintFrom(fi).ino] = true
		}
	}
	return nil
}

// wasLent reports a path that the command got from the turn's layer, also below
// a deleted folder.
func (l *layer) wasLent(rel string) bool {
	for p := rel; len(l.lent) > 0 && p != "."; p = path.Dir(p) {
		if l.lent[p] {
			return true
		}
	}
	return false
}

// dropRemoved takes lent files out of this layer that the command deleted. The
// project has no such file, so overlayfs left no mark for absorb.
func (l *layer) dropRemoved(sub *layer) error {
	for rel := range sub.lent {
		kind, _, err := sub.look(rel)
		if err != nil {
			return err
		}
		if kind != upNone && kind != upGone {
			continue
		}
		if _, err := os.Lstat(filepath.Join(l.turn.Project, rel)); !errors.Is(err, os.ErrNotExist) {
			continue
		}
		if _, err := l.refresh(rel); err != nil {
			return err
		}
	}
	return nil
}
