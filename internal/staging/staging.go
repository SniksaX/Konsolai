// Package staging is one turn's use of the sandbox. It keeps the layer open
// between commands, asks about files that need a yes of their own, asks once at
// the end about the files outside the plan, and lists what did not reach the
// project.
package staging

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/sandbox"
)

// Options describe the box of one turn or one scout.
type Options struct {
	// Open creates an empty layer. It runs again when a layer was dropped.
	Open func() (sandbox.Layer, error)
	// Desktop is sandbox.Status.Desktop.
	Desktop bool
	// BoxOnly refuses every command that needs more than the box, without a
	// question. Scouts use it.
	BoxOnly bool
	// TryFirst says that no plan names the files, so every change waits in the
	// layer until the user has seen it.
	TryFirst bool
	// GitHost says why the user's git settings need commits to run outside the
	// box, or is "".
	GitHost string
}

// Box is safe for concurrent use, but one command runs at a time.
type Box struct {
	Options
	// Reason says why this machine has no sandbox. Every command then needs a
	// yes, and there is no layer.
	Reason string

	mu    sync.Mutex
	layer sandbox.Layer
	git   sandbox.GitResult
	// plan is set once the user approved one.
	planned bool
	plan    []string
	// refused maps a path to why it did not reach the project.
	refused map[string]string
	// links is refused for links to other packages in node_modules.
	links map[string]string
	// caches says which tool caches were left out, when no question said it.
	caches string
	// stays are folders of packages that are not copied in any case. locks says
	// of the files that the last question kept whether they are in the project.
	stays []sandbox.Stay
	locks map[string]bool
	// no maps a held file to the Approval the user said no to.
	no map[string]string
	// unasked marks those of no that nobody was asked about.
	unasked map[string]bool
	// staged is the last list the model was told.
	staged string
	// drops counts the layers that were lost with files in them.
	drops int
	// wrote are the files of this turn that are in the project already.
	wrote map[string]bool
	// saved is a copy of what waits, and lost why it was needed. old says that
	// the last copy failed. All are only used in a try-first turn.
	saved sandbox.Saved
	old   bool
	lost  string
	// stopped says that a stop took the layer with it. Recover brings back what
	// is saved.
	stopped bool
}

// New opens the first layer at once, so a project that cannot be sandboxed is
// known before the model runs anything.
func New(o Options) *Box {
	b := &Box{Options: o, refused: map[string]string{}, links: map[string]string{}, no: map[string]string{}, unasked: map[string]bool{}}
	if _, err := b.open(); err != nil {
		return None(strings.TrimPrefix(err.Error(), "sandbox: "))
	}
	return b
}

// None is the box of a machine without a sandbox.
func None(reason string) *Box {
	return &Box{Reason: reason, refused: map[string]string{}, links: map[string]string{}, no: map[string]string{}, unasked: map[string]bool{}}
}

// Off reports that no layer exists, so commands run on the host.
func (b *Box) Off() bool { return b == nil || b.Reason != "" }

func (b *Box) open() (sandbox.Layer, error) {
	if b.layer != nil {
		return b.layer, nil
	}
	l, err := b.Open()
	if err != nil {
		return nil, err
	}
	if b.planned {
		l.SetPlan(b.plan)
	}
	b.layer = l
	return l, nil
}

// drop forgets a layer that is gone. The next command gets an empty one.
func (b *Box) drop(why string) {
	if b.staged != "" && why != "" {
		b.refused["what earlier commands left in the sandbox"] = why
	}
	if b.layer != nil {
		_ = b.layer.Close()
	}
	b.layer, b.staged = nil, ""
	b.drops++
}

// Drops changes when the layer was lost, so an earlier success no longer
// stands for its files.
func (b *Box) Drops() int {
	if b == nil {
		return 0
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.drops
}

// SetPlan names the files of the approved plan.
func (b *Box) SetPlan(files []string) {
	if b.Off() {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.planned, b.plan = true, append([]string(nil), files...)
	if b.layer != nil {
		b.layer.SetPlan(b.plan)
	}
}

// Run runs one command in the layer. An error other than a timeout says what
// happened to the files of earlier commands.
func (b *Box) Run(ctx context.Context, c sandbox.Command) (sandbox.Outcome, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	l, err := b.open()
	if err != nil {
		return sandbox.Outcome{}, err
	}
	b.save(ctx)
	out, err := l.Run(ctx, c)
	return out, b.after(err)
}

// Changes lists what waits in the layer. Without one it is empty.
func (b *Box) Changes(ctx context.Context) (sandbox.Changes, error) {
	if b.Off() {
		return sandbox.Changes{}, nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.layer == nil {
		return sandbox.Changes{}, nil
	}
	c, err := b.layer.Changed(ctx)
	if errors.Is(err, sandbox.ErrLayerGone) {
		return sandbox.Changes{}, nil
	}
	return c, err
}

// Read returns the version of a project file that waits in the layer. Without
// one, Staged is false.
func (b *Box) Read(ctx context.Context, rel string) (sandbox.File, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.layer == nil {
		return sandbox.File{}, nil
	}
	f, err := b.layer.Read(ctx, rel)
	if errors.Is(err, sandbox.ErrLayerGone) {
		return sandbox.File{}, nil
	}
	return f, err
}

// Lend reads waiting files for the question about a command with network.
func (b *Box) Lend(ctx context.Context, paths []string) ([]sandbox.Loan, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.layer == nil {
		return nil, sandbox.ErrLayerGone
	}
	return b.layer.Lend(ctx, paths)
}

// Stage puts a file into the layer for a file tool. seen is the version the
// tool edited.
func (b *Box) Stage(ctx context.Context, rel string, seen sandbox.File, data []byte) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	l, err := b.open()
	if err != nil {
		return err
	}
	return l.Stage(ctx, rel, seen, data)
}

// Fill puts files that another layer staged into this one.
func (b *Box) Fill(ctx context.Context, files map[string]sandbox.Put) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	l, err := b.open()
	if err != nil {
		return err
	}
	return l.Fill(ctx, files)
}

// SharePackages copies the installed packages that wait here for other sandboxes,
// see sandbox.Layer. Without a layer there are none.
func (b *Box) SharePackages(ctx context.Context, dir, last string) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.layer == nil {
		return "", nil
	}
	return b.layer.SharePackages(ctx, dir, last)
}

// RunGit runs git commands. Keep copies their result.
func (b *Box) RunGit(ctx context.Context, c sandbox.GitCommand) (sandbox.Outcome, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	l, err := b.open()
	if err != nil {
		return sandbox.Outcome{}, err
	}
	out, git, err := l.RunGit(ctx, c)
	if err != nil {
		return out, err
	}
	b.closeGit()
	b.git = git
	return out, nil
}

func (b *Box) after(err error) error {
	switch {
	case err == nil, errors.Is(err, context.DeadlineExceeded):
		return err
	case errors.Is(err, context.Canceled), errors.Is(err, sandbox.ErrKilled), errors.Is(err, sandbox.ErrLayerGone), errors.Is(err, sandbox.ErrDiskLimit):
		// The layer says itself whether it survived.
		if _, _, gone := b.layer.Leftovers(context.Background()); errors.Is(gone, sandbox.ErrLayerGone) {
			if errors.Is(err, context.Canceled) {
				b.drop(commandStopped)
				b.stopped = true
				return err
			}
			why := strings.TrimPrefix(err.Error(), "sandbox: ")
			b.drop(why)
			if b.TryFirst {
				return b.restore(why)
			}
			return fmt.Errorf("%w; the files that earlier commands left in the sandbox are gone too", err)
		}
	}
	return err
}

func (b *Box) closeGit() {
	if b.git != nil {
		_ = b.git.Close()
	}
	b.git = nil
}

// Sync shows the project's current version of files another tool wrote. The
// paths are relative to the project.
func (b *Box) Sync(paths ...string) error {
	if b.Off() {
		return nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, p := range paths {
		delete(b.refused, sandbox.VisibleName(p))
		b.inProject(p)
	}
	if b.layer == nil {
		return nil
	}
	return b.layer.Sync(paths...)
}

func (b *Box) inProject(rel string) {
	if b.wrote == nil {
		b.wrote = map[string]bool{}
	}
	b.wrote[rel] = true
}

// Wrote lists the files of this turn that are in the project already, so that a
// command with network sees them.
func (b *Box) Wrote() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Sorted(maps.Keys(b.wrote))
}

// Close drops everything that was not kept.
func (b *Box) Close() {
	if b.Off() {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.closeGit()
	b.drop("")
}

// Asker connects the box to the turn.
type Asker struct {
	// Record stores the snapshot and the diff of a change before it is
	// written. An error refuses the file.
	Record func(sandbox.Change) error
	// Approve asks about one thing the user must see, such as a held file with
	// its diff. nil means nobody can answer.
	Approve func(title, detail string) (bool, error)
	// Ask asks the question at the end of the turn. nil means nobody can
	// answer.
	Ask func(interaction.Question) (interaction.Answer, error)
	// Silent says why there is no question, when Approve or Ask is nil.
	Silent string
}

// ErrNobody is what Approve and Ask return when it turns out that no answer can
// come.
var ErrNobody = errors.New("staging: nobody can answer")

const nobody = "nobody could be asked"

const stopped = "the turn was stopped"

const commandStopped = "the command was stopped"

// silent is why a held file was not asked about, after keeping ended with err.
func (a Asker) silent(err error) string {
	switch {
	case err != nil:
		return stopped
	case a.Silent != "":
		return a.Silent
	}
	return nobody
}

// Keep copies what the last command changed, as far as the plan allows. note
// tells the model what did not reach the project, or is "".
func (b *Box) Keep(ctx context.Context, a Asker) (kept []sandbox.Change, note string, err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.git != nil {
		defer b.closeGit()
		return b.keepGit(ctx, a)
	}
	if b.layer == nil || b.TryFirst {
		return nil, "", nil
	}
	rep, err := b.withHeld(a, func(yes map[string]string) (sandbox.Report, error) {
		return b.layer.Keep(ctx, sandbox.KeepRequest{Record: a.Record, Approved: yes})
	})
	kept = rep.Kept
	var lines []string
	for _, r := range b.note(rep, a.silent(err)) {
		lines = append(lines, "not kept: "+r)
	}
	if err != nil {
		return kept, strings.Join(lines, "\n"), err
	}
	left, packages, err := b.layer.Leftovers(ctx)
	if err != nil {
		return kept, strings.Join(lines, "\n"), err
	}
	if s := b.describe(left, packages.Stays); s != b.staged {
		b.staged = s
		if s != "" {
			lines = append(lines, s)
		}
	}
	return kept, strings.Join(lines, "\n"), nil
}

// withHeld runs keep, asks about each held file, and runs it again with the
// files the user approved.
func (b *Box) withHeld(a Asker, keep func(map[string]string) (sandbox.Report, error)) (sandbox.Report, error) {
	rep, err := keep(nil)
	if err != nil || len(rep.Held) == 0 {
		return rep, err
	}
	yes := map[string]string{}
	for _, h := range rep.Held {
		ok, asked := false, a.Approve != nil && b.no[h.Path] != h.Approval
		if asked {
			// The diff is not masked: what a mask hides could be the code the
			// user is asked about.
			ok, err = a.Approve("keep "+sandbox.VisibleName(h.Path)+": "+h.Reason, cmp.Or(h.Show, h.Diff))
			if errors.Is(err, ErrNobody) {
				ok, asked, err = false, false, nil
			}
			if err != nil {
				for _, p := range rep.Waiting {
					rep.Refused = append(rep.Refused, sandbox.Refusal{Path: p, Reason: stopped})
				}
				return rep, err
			}
		}
		if ok {
			yes[h.Path] = h.Approval
			delete(b.no, h.Path)
			continue
		}
		if !asked && b.no[h.Path] != h.Approval {
			b.unasked[h.Path] = true
		}
		b.no[h.Path] = h.Approval
	}
	if len(yes) == 0 && len(rep.Waiting) == 0 {
		return rep, nil
	}
	again, err := keep(yes)
	again.Kept = append(rep.Kept, again.Kept...)
	again.Refused = append(rep.Refused, again.Refused...)
	again.Links = append(rep.Links, again.Links...)
	return again, err
}

// note remembers what was not kept and returns the lines that are new. silent
// is why a held file was not asked about.
func (b *Box) note(rep sandbox.Report, silent string) []string {
	var out []string
	add := func(p, why string) {
		p = sandbox.VisibleName(p)
		why = sandbox.VisibleName(why)
		if b.refused[p] != why {
			b.refused[p] = why
			out = append(out, p+" ("+why+")")
		}
	}
	for _, r := range rep.Refused {
		add(r.Path, r.Reason)
	}
	for _, l := range rep.Links {
		b.links[sandbox.VisibleName(l.Path)] = sandbox.VisibleName(l.Reason)
	}
	for _, h := range rep.Held {
		why := "the user did not approve it"
		if b.no[h.Path] != h.Approval || b.unasked[h.Path] {
			why = silent
		}
		add(h.Path, h.Reason+", and "+why)
	}
	for _, c := range rep.Kept {
		delete(b.refused, sandbox.VisibleName(c.Path))
		b.inProject(c.Path)
	}
	return out
}

// describe tells the model which files wait in the box. The other tools read
// the project and do not see them.
func (b *Box) describe(left []sandbox.Entry, stays []sandbox.Stay) string {
	var names []string
	git := false
	for _, e := range left {
		switch {
		case !e.Never, e.Files > 0:
			names = append(names, entryName(e))
		case strings.EqualFold(e.Path, ".git") || strings.HasSuffix(strings.ToLower(e.Path), "/.git"):
			git = true
		}
	}
	for _, s := range stays {
		names = append(names, fmt.Sprintf("%s/ (%d files; the user installs them in the project after this turn)", sandbox.VisibleName(s.Path), s.Files))
	}
	var lines []string
	if len(names) > 0 {
		why := "they are not in the approved plan"
		if !b.planned {
			why = "there is no approved plan"
		}
		lines = append(lines, "changed in the sandbox only, because "+why+": "+shortList(names, 10)+
			". Only offline run_shell calls see them. The user decides about them at the end of the turn.")
	}
	if git {
		lines = append(lines, ".git was not changed. To change it, run git as a command of its own, with plain words and no pipe, variable or $(...).")
	}
	return strings.Join(lines, "\n")
}

func entryName(e sandbox.Entry) string {
	name := sandbox.VisibleName(e.Path)
	switch e.Kind {
	case sandbox.Folder:
		return fmt.Sprintf("%s/ (%d files)", name, e.Files)
	case sandbox.Deleted:
		return name + " (deleted)"
	}
	return name
}

func shortList(names []string, most int) string {
	if len(names) <= most {
		return strings.Join(names, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(names[:most], ", "), len(names)-most)
}

func (b *Box) keepGit(ctx context.Context, a Asker) ([]sandbox.Change, string, error) {
	ch := b.git.Changes()
	approved := true
	if len(ch.Files) > 0 && ch.Blocked == "" && !b.allPlanned(ch.Files) {
		var names []string
		for _, e := range ch.Files {
			names = append(names, fmt.Sprintf("%-8s %s", e.Kind, sandbox.VisibleName(e.Path)))
		}
		approved = false
		switch {
		case a.Approve != nil:
			var err error
			title := fmt.Sprintf("this git command also changes %d project files; no keeps the files and .git as they were", len(names))
			approved, err = a.Approve(title, strings.Join(names, "\n"))
			if errors.Is(err, ErrNobody) {
				approved, err = !b.planned, nil
			}
			if err != nil {
				return nil, "", err
			}
		case !b.planned:
			// Nobody can be asked and there is no plan to hold the files to.
			approved = true
		}
	}
	rep, err := b.withHeld(a, func(yes map[string]string) (sandbox.Report, error) {
		return b.git.Keep(ctx, approved, sandbox.KeepRequest{Record: a.Record, Approved: yes})
	})
	var lines []string
	if len(rep.Refused)+len(rep.Held) > 0 {
		lines = append(lines, "nothing of this git command was kept:")
	}
	lines = append(lines, b.note(rep, a.silent(err))...)
	if len(ch.Dropped) > 0 {
		lines = append(lines, "never kept from a git command: "+strings.Join(ch.Dropped, ", "))
		for _, d := range ch.Dropped {
			b.refused[sandbox.VisibleName(d)] = "a git setting"
		}
	}
	return rep.Kept, strings.Join(lines, "\n"), err
}

func (b *Box) allPlanned(files []sandbox.Entry) bool {
	in := map[string]bool{}
	for _, p := range b.plan {
		in[p] = true
	}
	for _, e := range files {
		if !in[e.Path] {
			return false
		}
	}
	return b.planned
}

// End says how the turn ended.
type End int

const (
	// Normal: the user is asked, when there is someone.
	Normal End = iota
	// Auto is a run with --yes: without a plan it keeps every file except those
	// that run code later, with a plan none outside it.
	Auto
	// Stopped keeps nothing more.
	Stopped
)

// Settle ends the turn's use of the box: it keeps the planned files that still
// wait, and asks once which of the others to keep.
func (b *Box) Settle(ctx context.Context, a Asker, end End) ([]sandbox.Change, error) {
	if b.Off() {
		return nil, nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.layer == nil {
		return nil, nil
	}
	var kept []sandbox.Change
	if end != Stopped {
		// Planned files can still be here: the history was paused, or no
		// command ran after the approval.
		rep, err := b.withHeld(a, func(yes map[string]string) (sandbox.Report, error) {
			return b.layer.Keep(ctx, sandbox.KeepRequest{Record: a.Record, Approved: yes})
		})
		kept = rep.Kept
		b.note(rep, a.silent(err))
		if errors.Is(err, sandbox.ErrLayerGone) {
			return kept, nil
		}
		if err != nil {
			return kept, err
		}
	} else {
		b.layer.SetPlan(nil) // so that waiting planned files are listed too
	}
	left, packages, err := b.layer.Leftovers(ctx)
	if err != nil {
		if errors.Is(err, sandbox.ErrLayerGone) {
			return kept, nil
		}
		return kept, err
	}
	if end == Stopped {
		// These are listed one by one, with their own reason.
		left = slices.DeleteFunc(left, func(e sandbox.Entry) bool { return b.refused[sandbox.VisibleName(e.Path)] != "" })
	}
	if end != Stopped {
		b.caches = packages.LeftOut()
	}
	b.stays = packages.Stays
	offered, left := sandbox.PackageGroups(left, packages)
	groups, never := sandbox.Groups(left)
	for _, e := range never {
		b.refused[sandbox.VisibleName(e.Path)] = sandbox.VisibleName(e.Reason)
	}
	for _, g := range groups {
		if g.TooMany {
			b.refused[groupPath(g)] = fmt.Sprintf("%d changed files, and git does not ignore the folder; at most %d are kept", g.Files, sandbox.MaxFolderFiles)
			continue
		}
		offered = append(offered, g)
	}
	if len(offered) == 0 {
		return kept, nil
	}
	var chosen []int
	var asked error
	var late []sandbox.Held
	why := "outside the plan"
	switch {
	case end == Stopped:
		why = stopped
	case end == Auto && !b.planned:
		for i := range offered {
			chosen = append(chosen, i)
		}
		a.Approve = nil
	case end == Auto:
	case a.Ask == nil:
		why += ", and " + a.silent(nil)
	default:
		late = b.late(ctx, offered)
		q := question(offered, b.planned, b.caches, b.stays, packages.Built, late)
		b.caches = ""
		var answer interaction.Answer
		answer, asked = a.Ask(q)
		switch {
		case errors.Is(asked, ErrNobody):
			why, asked = why+", and "+nobody, nil
		case asked != nil:
			why = stopped
		default:
			chosen = q.KeptGroups(answer)
			why = "you did not keep it"
		}
	}
	keep := map[int]bool{}
	answered := end == Normal
	// The files are named one by one: a folder's name would also stand for the
	// groups below it, such as web/ for web/node_modules/.
	var names, without []string
	shown := map[string]string{}
	for _, i := range chosen {
		keep[i] = true
		for _, e := range offered[i].Entries {
			names = append(names, e.Path)
		}
		for _, h := range late {
			if inGroup(offered[i], h.Path) {
				shown[h.Path] = h.Approval
			}
		}
	}
	if len(offered) > 1 && offered[0].Label != "" && offered[1].Label != "" && keep[0] != keep[1] {
		// The two groups of packages can share a folder.
		kept := 0
		if keep[1] {
			kept = 1
		}
		without = offered[kept].Without
	}
	for i, g := range offered {
		if !keep[i] {
			b.refused[groupPath(g)] = fmt.Sprintf("%s, %s", count(g.Files), why)
		}
	}
	if len(names) == 0 {
		return kept, asked
	}
	rep, err := b.withHeld(a, func(yes map[string]string) (sandbox.Report, error) {
		return b.layer.KeepLeftovers(ctx, names, sandbox.KeepRequest{Record: a.Record, Approved: yes, Shown: shown, Without: without, Packages: answered})
	})
	b.note(rep, a.silent(err))
	b.locks = map[string]bool{}
	for _, c := range rep.Kept {
		b.locks[c.Path] = !c.Deleted
	}
	return append(kept, rep.Kept...), err
}

// question builds the one question of the turn. The files of a folder of build
// output are one line, and no changed files.
func question(groups []sandbox.Group, planned bool, caches string, stays []sandbox.Stay, built []sandbox.Built, late []sandbox.Held) interaction.Question {
	title := "Commands changed files outside the plan. Keep them?"
	if !planned {
		title = "Commands changed these files. Keep them?"
	}
	var labels []string
	var detail strings.Builder
	links := 0
	builtBy := map[string]sandbox.Built{}
	for _, f := range built {
		for _, rel := range f.Files {
			builtBy[rel] = f
		}
	}
	for i, g := range groups {
		if g.Label != "" {
			labels = append(labels, g.Label)
			links += g.Links
			fmt.Fprintf(&detail, "%d. %s\n", i+1, strings.Join(g.Lines, "\n   "))
			continue
		}
		// A changed file can hurt more than a new one, so it comes first.
		entries := append([]sandbox.Entry(nil), g.Entries...)
		sort.SliceStable(entries, func(i, j int) bool { return entries[i].Kind != sandbox.Added && entries[j].Kind == sandbox.Added })
		files, asks := g.Files, 0
		var lines, made, first []string
		// line is one file of the group. Those that matter come first.
		line := func(kind sandbox.Kind, rel string) {
			text := fmt.Sprintf("%-8s %s", kind, sandbox.VisibleName(rel))
			if i := slices.IndexFunc(late, func(h sandbox.Held) bool { return h.Path == rel }); i >= 0 {
				first = append(first, text+"  ("+late[i].Matters()+")")
				return
			}
			lines = append(lines, text)
		}
		if len(entries) == 1 && entries[0].Built != nil {
			// git ignores the folder, so it is an entry of its own.
			f := entries[0].Built
			files, entries = len(f.Odd), nil
			for _, h := range f.Odd {
				kind := sandbox.Added
				if h.Link != "" {
					kind = sandbox.Linked
				}
				line(kind, h.Path)
				if h.Reason != "" {
					asks++
				}
			}
			if len(f.Files) > 0 {
				made = append(made, f.Line())
			}
		}
		for _, e := range entries {
			f, ok := builtBy[e.Path]
			if !ok {
				line(e.Kind, e.Path)
				continue
			}
			files--
			if e.Path == f.Files[0] {
				made = append(made, f.Line())
			}
		}
		label := groupPath(g)
		if files > 0 {
			label += " · " + count(files)
		}
		runs := g.RunsCode - len(first)
		if g.Whole {
			asks -= len(first)
		}
		if n := len(first); n > 0 {
			label += fmt.Sprintf(", %d can run code later", n)
		}
		switch {
		case asks == 1:
			label += ", 1 asks again"
		case asks > 1:
			label += fmt.Sprintf(", %d ask again", asks)
		case len(made) > 0 && g.Whole:
		case g.Whole:
			label += ", new and ignored by git"
		case runs == 1:
			label += ", 1 runs code and asks again"
		case runs > 1:
			label += fmt.Sprintf(", %d run code and ask again", runs)
		}
		if g.Links > 0 {
			label += ", " + sandbox.LinksTo(g.Links)
			links += g.Links
		}
		labels = append(labels, strings.Join(append([]string{label}, made...), " · "))
		if g.Whole && len(first)+len(lines)+len(made) == 0 {
			continue
		}
		fmt.Fprintf(&detail, "%d. %s\n", i+1, groupPath(g))
		for _, line := range slices.Concat(first, lines, made) {
			detail.WriteString("   " + line + "\n")
		}
	}
	if links > 0 {
		fmt.Fprintf(&detail, "Among them: %s. A link is kept only when that package is in the project or you keep it too.\n", sandbox.LinksTo(links))
	}
	staged := map[string]bool{}
	for _, g := range groups {
		for _, e := range g.Entries {
			staged[e.Path] = e.Kind != sandbox.Deleted
		}
	}
	for _, s := range stays {
		detail.WriteString(strings.Join(s.Lines(), "\n") + "\n")
	}
	if len(stays) > 0 {
		detail.WriteString("  To get the new packages, run this in the project after you keep the changes:\n    " + sandbox.ToRun(stays, staged) + "\n")
	}
	if caches != "" {
		detail.WriteString(caches + "\n")
	}
	q := interaction.KeepFilesQuestion(title, strings.TrimSuffix(detail.String(), "\n"), labels)
	q.Matters, q.Diff = matters(late)
	return q
}

func groupPath(g sandbox.Group) string {
	if g.Label != "" {
		return g.Label
	}
	if g.Name == "." {
		return "(project root)"
	}
	return sandbox.VisibleName(g.Name) + "/"
}

func count(n int) string {
	if n == 1 {
		return "1 file"
	}
	return fmt.Sprintf("%d files", n)
}

// HeldBack reports a file that needed a yes of its own and did not get it.
func (b *Box) HeldBack() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.no) > 0
}

// Summary is the turn's one short list of what did not reach the project, or
// "".
func (b *Box) Summary() string {
	if b.Off() {
		return ""
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []string
	list := func(title string, why map[string]string, most int) {
		if len(why) == 0 {
			return
		}
		out = append(out, title)
		for i, p := range slices.Sorted(maps.Keys(why)) {
			if i == most {
				out = append(out, fmt.Sprintf("  and %d more", len(why)-most))
				break
			}
			out = append(out, fmt.Sprintf("  %s (%s)", p, why[p]))
		}
	}
	list("not kept from the sandbox:", b.refused, 12)
	list("links to other packages that were left out:", b.links, sandbox.MaxLinks)
	if b.caches != "" {
		out = append(out, b.caches)
	}
	for _, s := range b.stays {
		out = append(out, s.Lines()...)
	}
	if len(b.stays) > 0 && len(b.wrote) > 0 {
		out = append(out, "  To get the new packages, run this in the project:", "    "+sandbox.ToRun(b.stays, b.locks))
	}
	return strings.Join(out, "\n")
}

// StayNote tells the model about folders of packages that were not copied, or is
// "".
func (b *Box) StayNote() string {
	if b.Off() {
		return ""
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.stays) == 0 {
		return ""
	}
	return sandbox.StayNote(b.stays, b.locks)
}
