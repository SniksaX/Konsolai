package staging

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/sandbox"
)

// fakeLayer keeps files by rules a test sets. The real copy rules are tested
// in the sandbox package.
type fakeLayer struct {
	plan   []string
	staged map[string]sandbox.Entry
	held   map[string]string // path to reason
	// The embedded nil layer has the methods that a test does not need.
	sandbox.Layer
	runErr error
	gone   bool
	closed int
	synced []string
	git    *fakeGit
	// packages is what Leftovers says of the installed packages.
	packages sandbox.Packages
}

func (f *fakeLayer) SetPlan(p []string) { f.plan = p }

// Preview has the held files. A reason "it can run code later" is a late one.
func (f *fakeLayer) Preview(context.Context, bool) (p sandbox.Preview, err error) {
	for _, path := range slices.Sorted(maps.Keys(f.held)) {
		p.Offers = append(p.Offers, sandbox.Held{Change: sandbox.Change{Path: path, Diff: "@@ -0,0 +1 @@\n+x\n", Approval: "ok " + path}, Reason: f.held[path], Late: f.held[path] == late})
	}
	return p, nil
}

const late = "it can run code later"

func (f *fakeLayer) Run(context.Context, sandbox.Command) (sandbox.Outcome, error) {
	return sandbox.Outcome{}, f.runErr
}

func (f *fakeLayer) copy(want func(string) bool, r sandbox.KeepRequest) (rep sandbox.Report, err error) {
	if f.gone {
		return rep, sandbox.ErrLayerGone
	}
	for p := range f.staged {
		if !want(p) {
			continue
		}
		c := sandbox.Change{Path: p, Diff: "+x", Approval: "ok " + p}
		if why := f.held[p]; why != "" && r.Approved[p] != c.Approval && r.Shown[p] != c.Approval {
			rep.Held = append(rep.Held, sandbox.Held{Change: c, Reason: why})
			continue
		}
		if err := r.Record(c); err != nil {
			rep.Refused = append(rep.Refused, sandbox.Refusal{Path: p, Reason: err.Error()})
			continue
		}
		rep.Kept = append(rep.Kept, c)
		delete(f.staged, p)
	}
	return rep, nil
}

func (f *fakeLayer) planned(p string) bool {
	for _, q := range f.plan {
		if p == q {
			return true
		}
	}
	return false
}

func (f *fakeLayer) Keep(_ context.Context, r sandbox.KeepRequest) (sandbox.Report, error) {
	return f.copy(f.planned, r)
}

func (f *fakeLayer) Changed(context.Context) (c sandbox.Changes, err error) {
	if f.gone {
		return c, sandbox.ErrLayerGone
	}
	for p, e := range f.staged {
		c.List = append(c.List, sandbox.Waiting{Path: p, Kind: e.Kind})
		c.Mark += p
	}
	return c, nil
}

func (f *fakeLayer) Leftovers(context.Context) (out []sandbox.Entry, _ sandbox.Packages, err error) {
	if f.gone {
		return nil, sandbox.Packages{}, sandbox.ErrLayerGone
	}
	for p, e := range f.staged {
		if !f.planned(p) {
			e.Path = p
			out = append(out, e)
		}
	}
	return out, f.packages, nil
}

func (f *fakeLayer) KeepLeftovers(_ context.Context, names []string, r sandbox.KeepRequest) (sandbox.Report, error) {
	return f.copy(func(p string) bool {
		top, _, below := strings.Cut(p, "/")
		for _, n := range names {
			e := f.staged[p]
			if !f.planned(p) && !e.Never && (n == p || below && n == top || !below && n == "." && e.Kind != sandbox.Folder) {
				return true
			}
		}
		return false
	}, r)
}

func (f *fakeLayer) RunGit(context.Context, sandbox.GitCommand) (sandbox.Outcome, sandbox.GitResult, error) {
	return sandbox.Outcome{}, f.git, nil
}
func (f *fakeLayer) Sync(p ...string) error { f.synced = append(f.synced, p...); return nil }
func (f *fakeLayer) Close() error           { f.closed++; return nil }

type fakeGit struct {
	ch       sandbox.GitChanges
	approved []bool
	closed   bool
}

func (g *fakeGit) Changes() sandbox.GitChanges { return g.ch }
func (g *fakeGit) Close() error                { g.closed = true; return nil }
func (g *fakeGit) Keep(_ context.Context, ok bool, _ sandbox.KeepRequest) (rep sandbox.Report, err error) {
	g.approved = append(g.approved, ok)
	if !ok {
		rep.Refused = []sandbox.Refusal{{Path: "a.go", Reason: "not approved"}}
	}
	return rep, nil
}

func box(layers ...*fakeLayer) *Box {
	return New(Options{Open: func() (sandbox.Layer, error) {
		l := layers[0]
		layers = layers[1:]
		return l, nil
	}})
}

func files(paths ...string) map[string]sandbox.Entry {
	m := map[string]sandbox.Entry{}
	for _, p := range paths {
		m[p] = sandbox.Entry{Kind: sandbox.Added}
	}
	return m
}

type answers struct {
	Asker
	asked    []string
	question []interaction.Question
	recorded []string
}

func asker(approve bool, answer interaction.Answer) *answers {
	a := &answers{}
	a.Record = func(c sandbox.Change) error { a.recorded = append(a.recorded, c.Path); return nil }
	a.Approve = func(title, detail string) (bool, error) {
		a.asked = append(a.asked, title+"|"+detail)
		return approve, nil
	}
	a.Ask = func(q interaction.Question) (interaction.Answer, error) {
		a.question = append(a.question, q)
		return answer, nil
	}
	return a
}

func TestKeepAsksOncePerHeldVersion(t *testing.T) {
	ctx := context.Background()
	l := &fakeLayer{staged: files("a.go", "Makefile", "x/new.go"), held: map[string]string{"Makefile": "it runs code"}}
	b := box(l)
	b.SetPlan([]string{"a.go", "Makefile"})
	no := asker(false, interaction.Answer{})
	kept, note, err := b.Keep(ctx, no.Asker)
	if err != nil || len(kept) != 1 || kept[0].Path != "a.go" || !reflect.DeepEqual(no.recorded, []string{"a.go"}) {
		t.Fatalf("%v %v %v", kept, no.recorded, err)
	}
	if len(no.asked) != 1 || no.asked[0] != "keep Makefile: it runs code|+x" {
		t.Errorf("asked %q", no.asked)
	}
	for _, want := range []string{"not kept: Makefile (it runs code, and the user did not approve it)", "x/new.go", "not in the approved plan"} {
		if !strings.Contains(note, want) {
			t.Errorf("no %q in\n%s", want, note)
		}
	}
	// The same version is neither asked nor told again.
	if _, note, _ := b.Keep(ctx, no.Asker); note != "" || len(no.asked) != 1 {
		t.Errorf("again: %q %q", note, no.asked)
	}
	// Another version is.
	b.no["Makefile"] = "older"
	yes := asker(true, interaction.Answer{})
	kept, _, err = b.Keep(ctx, yes.Asker)
	if err != nil || len(kept) != 1 || kept[0].Path != "Makefile" || len(yes.asked) != 1 {
		t.Errorf("%v %v %q", kept, err, yes.asked)
	}
	if s := b.Summary(); s != "" {
		t.Errorf("summary after the yes: %q", s)
	}
}

func TestSettle(t *testing.T) {
	entries := func() map[string]sandbox.Entry {
		m := files("dist/a", "dist/b", "root.txt", "hook/run.sh", ".git")
		m["node_modules"] = sandbox.Entry{Kind: sandbox.Folder, Files: 4312}
		m[".git"] = sandbox.Entry{Never: true, Reason: "git metadata"}
		m["hook/run.sh"] = sandbox.Entry{Kind: sandbox.Added, RunsCode: true}
		for i := range sandbox.MaxFolderFiles + 1 {
			m[fmt.Sprintf("big/%d", i)] = sandbox.Entry{Kind: sandbox.Added}
		}
		return m
	}
	held := map[string]string{"hook/run.sh": "it runs code"}
	all := interaction.Answer{Choice: interaction.ChoiceApprove}
	for name, c := range map[string]struct {
		plan    bool
		auto    bool
		approve bool
		nobody  bool
		stopped bool
		answer  interaction.Answer
		kept    int
		summary []string
		not     []string
	}{
		"yes to all":            {plan: true, approve: true, answer: all, kept: 5, summary: []string{".git (git metadata)", "big/ (501 changed files"}, not: []string{"dist", "hook"}},
		"yes, no to the hook":   {plan: true, answer: all, kept: 4, summary: []string{"hook/run.sh (it runs code, and"}, not: []string{"dist"}},
		"some":                  {plan: true, answer: interaction.Answer{Choice: interaction.ChoiceKeepSome, Text: "1"}, kept: 2, summary: []string{"node_modules/ (4312 files, you did not keep it)", "(project root) (1 file, you did not keep it)"}, not: []string{"dist"}},
		"no":                    {answer: interaction.Answer{Choice: interaction.ChoiceReject}, summary: []string{"dist/ (2 files, you did not keep it)"}},
		"cancelled":             {answer: interaction.Answer{Cancelled: true}, summary: []string{"dist/"}},
		"nobody":                {plan: true, nobody: true, summary: []string{"dist/ (2 files, outside the plan, and nobody could be asked)"}},
		"stopped":               {plan: true, stopped: true, summary: []string{"dist/ (2 files, the turn was stopped)"}},
		"--yes with a plan":     {plan: true, auto: true, approve: true, answer: all, summary: []string{"dist/ (2 files, outside the plan)", "hook/"}},
		"--yes without a plan":  {auto: true, approve: true, answer: all, kept: 4, summary: []string{"hook/run.sh"}, not: []string{"dist"}},
		"nobody without a plan": {nobody: true, summary: []string{"dist/"}},
	} {
		t.Run(name, func(t *testing.T) {
			b := box(&fakeLayer{staged: entries(), held: held})
			b.layer.(*fakeLayer).staged = entries()
			if c.plan {
				b.SetPlan([]string{"planned.go"})
			}
			a := asker(c.approve, c.answer)
			if c.nobody {
				a.Ask, a.Approve = nil, nil
			}
			// "1" must be dist, so the order is fixed as in the real engine.
			b.layer = ordered{b.layer.(*fakeLayer)}
			end := Normal
			if c.auto {
				end = Auto
			}
			if c.stopped {
				end = Stopped
			}
			kept, err := b.Settle(context.Background(), a.Asker, end)
			if err != nil || len(kept) != c.kept || len(a.recorded) != c.kept {
				t.Errorf("kept %d, recorded %d, want %d (%v)", len(kept), len(a.recorded), c.kept, err)
			}
			if want := !c.auto && !c.nobody && !c.stopped; (len(a.question) == 1) != want {
				t.Errorf("%d questions", len(a.question))
			}
			if c.auto && len(a.asked) > 0 {
				t.Errorf("--yes asked %q", a.asked)
			}
			s := b.Summary()
			for _, want := range c.summary {
				if !strings.Contains(s, want) {
					t.Errorf("no %q in\n%s", want, s)
				}
			}
			for _, bad := range c.not {
				if strings.Contains(s, bad) {
					t.Errorf("%q in\n%s", bad, s)
				}
			}
			for _, q := range a.question {
				text := q.Title + q.Detail + strings.Join(q.Options, "\n")
				if strings.Contains(text, ".git\n") || strings.Contains(text, "big/") {
					t.Errorf("the question offers what cannot be kept:\n%s", text)
				}
				if !strings.Contains(text, "node_modules/ · 4312 files, new and ignored by git") || !strings.Contains(text, "hook/ · 1 file, 1 runs code and asks again") {
					t.Errorf("question:\n%s", text)
				}
			}
		})
	}
}

// TestSettleShowsWhatRunsLater: files that can run code later are the first rows
// of the one question, and a yes to their group keeps them. A hook in the same
// group still asks alone.
func TestSettleShowsWhatRunsLater(t *testing.T) {
	for name, c := range map[string]struct {
		answer interaction.Answer
		kept   int
		asked  []string
	}{
		"yes to all":         {interaction.Answer{Choice: interaction.ChoiceApprove}, 3, []string{"keep ci/hook: a git hook|+x"}},
		"only another group": {interaction.Answer{Choice: interaction.ChoiceKeepSome, Text: "2"}, 1, nil},
		"no":                 {interaction.Answer{Choice: interaction.ChoiceReject}, 0, nil},
	} {
		t.Run(name, func(t *testing.T) {
			l := &fakeLayer{staged: files("ci/a", "ci/hook", "ci/run.sh", "root.txt"), held: map[string]string{"ci/run.sh": late, "ci/hook": "a git hook"}}
			for _, p := range []string{"ci/hook", "ci/run.sh"} {
				l.staged[p] = sandbox.Entry{Kind: sandbox.Added, RunsCode: true}
			}
			b := box(l)
			b.layer = ordered{l}
			b.SetPlan([]string{"planned.go"})
			a := asker(false, c.answer)
			kept, err := b.Settle(context.Background(), a.Asker, Normal)
			if err != nil || len(kept) != c.kept || !reflect.DeepEqual(a.asked, c.asked) {
				t.Errorf("kept %v, asked %q, %v", kept, a.asked, err)
			}
			q := a.question[0]
			if len(q.Matters) != 1 || q.Matters[0].Path != "ci/run.sh" || q.Matters[0].Matters != "can run code later" || q.Matters[0].Added != 1 || !strings.Contains(q.Diff, "b/ci/run.sh\n@@") || strings.Contains(q.Diff, "hook") {
				t.Errorf("rows %+v\n%s", q.Matters, q.Diff)
			}
			if q.Options[0] != "ci/ · 3 files, 1 can run code later, 1 runs code and asks again" || !strings.HasPrefix(q.Detail, "1. ci/\n   new      ci/run.sh  (can run code later)\n   new      ci/a\n") {
				t.Errorf("%q\n%s", q.Options, q.Detail)
			}
		})
	}
}

// TestSettleKeepsWaitingPlannedFiles: the history was away when their command
// ended. A stopped turn lists them instead.
func TestSettleKeepsWaitingPlannedFiles(t *testing.T) {
	ctx := context.Background()
	for end, want := range map[End]int{Normal: 1, Auto: 1, Stopped: 0} {
		b := box(&fakeLayer{staged: files("a.go")})
		b.SetPlan([]string{"a.go"})
		a := asker(true, interaction.Answer{})
		record := a.Record
		a.Record = func(sandbox.Change) error { return errors.New("away") }
		if kept, _, err := b.Keep(ctx, a.Asker); err != nil || len(kept) != 0 {
			t.Fatal(kept, err)
		}
		delete(b.refused, "a.go") // so that only Settle can list it
		a.Record = record
		kept, err := b.Settle(ctx, a.Asker, end)
		if err != nil || len(kept) != want || len(a.question) != 0 {
			t.Errorf("end %d: kept %v, asked %d, %v", end, kept, len(a.question), err)
		}
		if listed := strings.Contains(b.Summary(), "(project root) (1 file, the turn was stopped)"); listed != (end == Stopped) {
			t.Errorf("end %d: %q", end, b.Summary())
		}
	}
}

// ordered lists the leftovers as the real engine does, sorted by path.
type ordered struct{ *fakeLayer }

func (o ordered) Leftovers(ctx context.Context) ([]sandbox.Entry, sandbox.Packages, error) {
	var out []sandbox.Entry
	left, p, err := o.fakeLayer.Leftovers(ctx)
	for _, want := range []string{"ci/a", "ci/hook", "ci/run.sh", "dist/a", "dist/b", "hook/run.sh", "node_modules", "root.txt"} {
		for _, e := range left {
			if e.Path == want {
				out = append(out, e)
			}
		}
	}
	for _, e := range left {
		if e.Never || strings.HasPrefix(e.Path, "big/") {
			out = append(out, e)
		}
	}
	return out, p, err
}

// TestADroppedLayerIsReplaced: the next command works, with the plan, and both
// the model and the user learn that the earlier files are gone.
func TestADroppedLayerIsReplaced(t *testing.T) {
	ctx := context.Background()
	first, second := &fakeLayer{staged: files("x")}, &fakeLayer{}
	b := box(first, second)
	b.SetPlan([]string{"a.go"})
	if _, note, err := b.Keep(ctx, asker(true, interaction.Answer{}).Asker); err != nil || !strings.Contains(note, "x") {
		t.Fatal(note, err)
	}
	first.runErr, first.gone = fmt.Errorf("%w: big", sandbox.ErrDiskLimit), true
	_, err := b.Run(ctx, sandbox.Command{})
	if !errors.Is(err, sandbox.ErrDiskLimit) || !strings.Contains(err.Error(), "are gone too") || first.closed != 1 {
		t.Fatalf("%v, closed %d", err, first.closed)
	}
	if _, err := b.Run(ctx, sandbox.Command{}); err != nil || !reflect.DeepEqual(second.plan, []string{"a.go"}) {
		t.Fatalf("%v, plan %q", err, second.plan)
	}
	if s := b.Summary(); !strings.Contains(s, "what earlier commands left in the sandbox") {
		t.Errorf("summary %q", s)
	}
	// A network command that wrote too much leaves the turn's layer alone.
	second.runErr = sandbox.ErrDiskLimit
	if _, err := b.Run(ctx, sandbox.Command{Network: true}); err == nil || strings.Contains(err.Error(), "gone") || second.closed != 0 {
		t.Errorf("%v, closed %d", err, second.closed)
	}
}

func TestGitFilesNeedAYes(t *testing.T) {
	ctx := context.Background()
	for name, c := range map[string]struct {
		files   []string
		plan    []string
		nobody  bool
		approve bool
		asked   int
		kept    bool
	}{
		"only .git":            {kept: true},
		"planned files":        {files: []string{"a.go"}, plan: []string{"a.go"}, kept: true},
		"yes":                  {files: []string{"a.go"}, plan: []string{"b.go"}, approve: true, asked: 1, kept: true},
		"no":                   {files: []string{"a.go"}, asked: 1},
		"--yes with a plan":    {files: []string{"a.go"}, plan: []string{"b.go"}, nobody: true},
		"--yes without a plan": {files: []string{"a.go"}, nobody: true, kept: true},
	} {
		g := &fakeGit{ch: sandbox.GitChanges{Dropped: []string{".git/config"}}}
		for _, f := range c.files {
			g.ch.Files = append(g.ch.Files, sandbox.Entry{Path: f, Kind: sandbox.Changed})
		}
		b := box(&fakeLayer{git: g})
		if c.plan != nil {
			b.SetPlan(c.plan)
		}
		a := asker(c.approve, interaction.Answer{})
		if c.nobody {
			a.Approve = nil
		}
		if _, err := b.RunGit(ctx, sandbox.GitCommand{}); err != nil {
			t.Fatal(err)
		}
		_, note, err := b.Keep(ctx, a.Asker)
		if err != nil || len(a.asked) != c.asked || !reflect.DeepEqual(g.approved, []bool{c.kept}) || !g.closed {
			t.Errorf("%s: %v, asked %q, approved %v, closed %v", name, err, a.asked, g.approved, g.closed)
		}
		if strings.Contains(note, "nothing of this git command") == c.kept || !strings.Contains(note, ".git/config") {
			t.Errorf("%s: note %q", name, note)
		}
	}
}

func TestWithoutALayer(t *testing.T) {
	ctx := context.Background()
	b := New(Options{Open: func() (sandbox.Layer, error) { return nil, sandbox.ErrUnsafeProject }})
	if !b.Off() || b.Reason != "this project folder cannot be sandboxed" {
		t.Errorf("reason %q", b.Reason)
	}
	for _, b := range []*Box{b, nil} {
		b.SetPlan([]string{"a"})
		b.Close()
		if err := b.Sync("a"); err != nil || b.Summary() != "" {
			t.Error(err, b.Summary())
		}
		if kept, err := b.Settle(ctx, Asker{}, Auto); kept != nil || err != nil {
			t.Error(kept, err)
		}
	}
}

// linked has a new .bin whose links wait until the held file has its answer.
type linked struct {
	*fakeLayer
	calls []map[string]string
}

func (l *linked) KeepLeftovers(ctx context.Context, names []string, r sandbox.KeepRequest) (sandbox.Report, error) {
	l.calls = append(l.calls, r.Approved)
	if r.Approved == nil {
		return sandbox.Report{Held: []sandbox.Held{{Change: sandbox.Change{Path: "node_modules/a/run.sh", Approval: "v1"}, Reason: "it runs code"}}, Waiting: []string{"node_modules/.bin"}}, nil
	}
	return sandbox.Report{Links: []sandbox.Refusal{{Path: "node_modules/.bin/a", Reason: "its target is not kept: node_modules/a/run.sh"}}}, nil
}

// Links to other packages are kept after the last answer, also after a no. The
// question counts them, and the list at the end names those that were left out.
func TestLinksWaitForTheLastAnswer(t *testing.T) {
	for name, stop := range map[string]bool{"no": false, "the turn stops": true} {
		t.Run(name, func(t *testing.T) {
			l := &linked{fakeLayer: &fakeLayer{staged: map[string]sandbox.Entry{"node_modules/.bin": {Path: "node_modules/.bin", Kind: sandbox.Folder, Files: 3, Links: 2}}}}
			b := New(Options{Open: func() (sandbox.Layer, error) { return l, nil }})
			a := asker(false, interaction.Answer{Choice: interaction.ChoiceApprove})
			ask := a.Asker
			if stop {
				ask.Approve = func(string, string) (bool, error) { return false, context.Canceled }
			}
			_, err := b.Settle(context.Background(), ask, Normal)
			if stop {
				if !errors.Is(err, context.Canceled) || !strings.Contains(b.Summary(), "node_modules/.bin (the turn was stopped)") {
					t.Errorf("%v\n%s", err, b.Summary())
				}
				return
			}
			if err != nil || len(l.calls) != 2 || l.calls[1] == nil {
				t.Errorf("%v %v", err, l.calls)
			}
			if s := b.Summary(); !strings.Contains(s, "links to other packages that were left out:\n  node_modules/.bin/a (its target is not kept: node_modules/a/run.sh)") {
				t.Error(s)
			}
			if q := question([]sandbox.Group{{Name: "node_modules/.bin", Files: 3, Links: 2, Whole: true}}, true, "", nil, nil, nil); q.Options[0] != "node_modules/.bin/ · 3 files, new and ignored by git, 2 links to other packages in node_modules" ||
				!strings.Contains(q.Detail, "Among them: 2 links to other packages in node_modules.") {
				t.Errorf("%+v", q)
			}
		})
	}
}

// TestQuestionBuildOutput: a folder of build output is one line beside the other
// files of its group, and its files are not counted with them.
func TestQuestionBuildOutput(t *testing.T) {
	built := []sandbox.Built{{Folder: "client/dist", Files: []string{"client/dist/a.js", "client/dist/b.js"}, Command: "npm run build"}}
	group := func(paths ...string) sandbox.Group {
		g := sandbox.Group{Name: "client", Files: len(paths)}
		for _, p := range paths {
			g.Entries = append(g.Entries, sandbox.Entry{Path: p, Kind: sandbox.Added})
		}
		return g
	}
	const line = "client/dist, 2 files, made by npm run build"
	q := question([]sandbox.Group{group("client/dist/a.js", "client/dist/b.js", "client/x.js")}, true, "", nil, built, nil)
	if q.Options[0] != "client/ · 1 file · "+line || !strings.Contains(q.Detail, line) || !strings.Contains(q.Detail, "client/x.js") || strings.Contains(q.Detail, "a.js") {
		t.Errorf("%q\n%s", q.Options, q.Detail)
	}
	if q = question([]sandbox.Group{group("client/dist/a.js", "client/dist/b.js")}, true, "", nil, built, nil); q.Options[0] != "client/ · "+line {
		t.Errorf("%q", q.Options)
	}
}

// TestSettlePackages: what an install brought is one group, and all the rest of
// the folder a second one. A yes to one of them leaves the other out.
func TestSettlePackages(t *testing.T) {
	packages := sandbox.Packages{
		Installs: []sandbox.Installed{{Command: "npm install a", Folders: []sandbox.InstalledFolder{{Path: "node_modules", Packages: 2, Files: 9, Programs: 1}},
			Locks: []sandbox.LockFile{{Path: "package-lock.json", Text: "2 packages listed"}}, Paths: []string{"node_modules/a/i.js"}}},
		Others: []sandbox.Package{{Path: "node_modules/b", Files: 3, Why: "it changed after its download", Paths: []string{"node_modules/b"}}},
		Caches: []string{"node_modules/.vite", "node_modules/.vitest-cache"},
	}
	for name, tc := range map[string]struct {
		answer  interaction.Answer
		without string
		kept    string
	}{
		"both":             {interaction.Answer{Choice: interaction.ChoiceApprove}, "", "node_modules package-lock.json src.js"},
		"only the install": {interaction.Answer{Choice: interaction.ChoiceKeepSome, Text: "1"}, "node_modules/b", "node_modules package-lock.json"},
		"only the rest":    {interaction.Answer{Choice: interaction.ChoiceKeepSome, Text: "2"}, "node_modules/a/i.js", "node_modules"},
		"none":             {interaction.Answer{Choice: interaction.ChoiceReject}, "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			staged := map[string]sandbox.Entry{
				"node_modules":      {Kind: sandbox.Folder, Files: 13, Packages: true, Installed: 10, Others: 3},
				"package-lock.json": {Kind: sandbox.Added, Install: true}, "src.js": {Kind: sandbox.Added},
			}
			layer := &requests{fakeLayer: &fakeLayer{staged: staged, packages: packages}}
			b := box(layer.fakeLayer)
			b.layer = layer
			b.SetPlan([]string{"planned.go"})
			a := asker(true, tc.answer)
			kept, err := b.Settle(context.Background(), a.Asker, Normal)
			if err != nil || len(a.question) != 1 || len(a.asked) != 0 {
				t.Fatalf("%v, %d questions at the end, %q", err, len(a.question), a.asked)
			}
			q := a.question[0]
			if len(q.Options) != 3 || !strings.HasPrefix(q.Options[0], `Installed by "npm install a", which you approved: 2 packages, 9 files, 1 program in node_modules, package-lock.json`) ||
				!strings.HasPrefix(q.Options[1], "Other parts of the installed packages: node_modules/b, 3 files") {
				t.Errorf("options %q", q.Options)
			}
			for _, want := range []string{"2 packages listed", "node_modules/b  3 files  (it changed after its download)", "Left out: 2 tool caches in node_modules (.vite, .vitest-cache)"} {
				if !strings.Contains(q.Detail, want) {
					t.Errorf("no %q in\n%s", want, q.Detail)
				}
			}
			var names []string
			for _, c := range kept {
				names = append(names, c.Path)
			}
			slices.Sort(names)
			if got := strings.Join(names, " "); got != tc.kept {
				t.Errorf("kept %q, want %q", got, tc.kept)
			}
			if tc.kept != "" && strings.Join(layer.last.Without, " ") != tc.without {
				t.Errorf("without %q, want %q", layer.last.Without, tc.without)
			}
		})
	}
}

// requests remembers the last KeepLeftovers.
type requests struct {
	*fakeLayer
	last sandbox.KeepRequest
}

func (r *requests) KeepLeftovers(ctx context.Context, names []string, k sandbox.KeepRequest) (sandbox.Report, error) {
	r.last = k
	return r.fakeLayer.KeepLeftovers(ctx, names, k)
}
