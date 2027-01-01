package agent

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/look"
	"github.com/SniksaX/Konsolai/internal/sandbox"
	"github.com/SniksaX/Konsolai/internal/testsupport/facts"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// fullProposal has every part that the last question can show.
func fullProposal() (*carry, proposal) {
	held := func(path, diff string) sandbox.Held {
		return sandbox.Held{Change: sandbox.Change{Path: path, Existed: true, Diff: diff}}
	}
	const diff = "@@ -1,2 +1,3 @@\n-old\n+new\n+more\n"
	seen, open := held("package.json", diff), held(".envrc", diff)
	seen.Reason, open.Reason = "npm runs scripts from it", "direnv runs it"
	made := held("run.sh", "new file mode 100755\n"+diff)
	made.Existed = false
	link := held("latest", "")
	link.Link = "release"
	gone := held("old.txt", "@@ -1 +0,0 @@\n-x\n")
	gone.Deleted = true
	lock, other := held("package-lock.json", "@@ -1 +1,4 @@\n-a\n+b\n+c\n+d\n+e\n"), held("web/package-lock.json", "@@ -1 +1 @@\n-a\n+b\n")
	lock.Install, other.Other = true, true
	runs := held("Makefile", diff)
	runs.Reason, runs.Late = "this file runs code later: makefile", true
	pr := proposal{
		p: sandbox.Preview{
			Refused: []sandbox.Refusal{{Path: "sock", Reason: "it is a socket"}},
			Packages: sandbox.Packages{
				Caches:     []string{"node_modules/.vite", "node_modules/.vitest-cache"},
				OtherLocks: []sandbox.LockFile{{Path: "web/package-lock.json", Text: "lists 12 packages, all at registry.npmjs.org"}},
				Stays:      []sandbox.Stay{{Path: "api/node_modules", Files: 9, Why: "9 files of packages that were there before changed", More: true}},
			},
			Mark: "now",
			Extras: []sandbox.Extra{
				{Folder: "client/dist", Command: "npm run build", Files: 2, Names: []string{"client/dist/index.html", "client/dist/app.js"}, Diff: "diff --git a/client/dist/app.js b/client/dist/app.js\n+script\n"},
				{Folder: "web/bad", Command: "make bad", Files: 900, Why: "more than 500 files changed"},
				{Folder: "web/out", Command: "make web\necho done", Network: true, Ignored: true, Files: 40, NoDiff: 31, Left: 6, Names: []string{"web/out/b.js"}, Diff: "diff --git a/web/out/b.js b/web/out/b.js\n+ignored\n"},
				{Command: "sh smoke.sh", Files: 2, Names: []string{"cookies.txt", "server.log"}},
			},
		},
		offers:  []sandbox.Held{held("slug.js", diff), held("slug.test.mjs", diff), held("long.txt", diff), seen, open, made, link, gone, lock, other, runs},
		folders: []sandbox.Entry{{Path: "deps", Files: 77}},
		out:     []sandbox.Refusal{{Path: ".npmrc", Reason: "you did not approve it"}},
		noOthers: []sandbox.Package{
			{Path: "node_modules/leftpad", Files: 4, Why: "you did not approve it too"}, {Path: "node_modules/rightpad", Files: 5, Why: "you did not approve it too"},
		},
		links:   []string{"tool"},
		noLinks: []sandbox.Refusal{{Path: "node_modules/.bin/x", Reason: "its target is not kept"}},
		installs: []sandbox.Installed{{Command: "npm install --save-dev vitest",
			Folders: []sandbox.InstalledFolder{{Path: "node_modules", Packages: 35, Files: 601, Programs: 5, Old: 2, Replaced: 8, Deleted: 3}},
			Locks:   []sandbox.LockFile{{Path: "package-lock.json", Text: "lists 62 packages, all at registry.npmjs.org, 1 with an install script", Asks: true}}}},
		others: []sandbox.Package{{Path: "node_modules/a", Files: 11, Why: "another command wrote it"}, {Path: "node_modules/b", Files: 13, Why: "another command wrote it"},
			{Path: "node_modules/c", Files: 17, Why: "a script changed it"}},
	}
	for _, h := range pr.offers {
		if h.Path == "slug.js" || h.Path == "slug.test.mjs" || h.Late {
			pr.shown = append(pr.shown, h)
		}
	}
	cmds := []commandRun{
		{cmd: "npm run test", run: tools.ShellRun{Place: tools.InSandbox}, check: true, mark: "now"},
		{cmd: "npm run lint", run: tools.ShellRun{Place: tools.InSandbox}, exit: 2, folder: "web/", mark: "now"},
		{cmd: "npm install --save-dev vitest", run: tools.ShellRun{Place: tools.WithNetwork, Unseen: 2, Saw: []string{"package.json"}}, mark: "old"},
		{cmd: "git fetch", run: tools.ShellRun{Place: tools.OnHost}, noExit: true, dropped: true, overtaken: true, mark: "old"},
		{cmd: "npm test || true", run: tools.ShellRun{Place: tools.InSandbox}, unclear: true, mark: "now"},
		{cmd: "node none.js", run: tools.ShellRun{Place: tools.InSandbox}, noTests: true, mark: "now"},
	}
	for i := range 14 {
		cmds = append(cmds, commandRun{cmd: fmt.Sprintf("echo %d", 100+i), run: tools.ShellRun{Place: tools.InSandbox}, mark: "now"})
	}
	seenPage := &looked{ran: true, mark: "old", page: "/cart?a=1", took: 3100 * time.Millisecond, notes: []string{"The model got no picture: it cannot read pictures."}, report: look.Report{Views: []look.View{
		{Name: "phone", Width: 390, Findings: []look.Finding{{Kind: "error", Said: "missing is not defined"}, {Kind: "wide", Note: "by 40 pixels"}}, Outside: []string{"https://fonts.example"}},
		{Name: "desktop", Width: 1280},
	}}}
	return &carry{look: seenPage, state: &runState{runs: cmds}, yes: map[string]string{"package.json": seenAs(seen)}}, pr
}

var fullCheck = checked{
	text: "Check, not rechecked: you skipped it.\n  npm run test\n  (in web/)\n  result: in the sandbox, during the work, exit 1\n  | one line\n  It also saw files that are not kept.",
	facts: &interaction.ReviewCheck{Command: "npm run test", Folder: "web/", Why: "you skipped it", Result: interaction.CheckFailed,
		Text: "in the sandbox, during the work, exit 1", Exit: 1, Output: "one line", Notes: []string{"It also saw files that are not kept."}},
}

var provenCheck = checked{
	text: "Check, run again on exactly these files:\n  npm run test: passed in the sandbox, 0.7 s; it failed earlier in this turn",
	facts: &interaction.ReviewCheck{Command: "npm run test", Again: true, Result: interaction.CheckOK, FailedBefore: true, Millis: 700,
		Text: "passed in the sandbox, 0.7 s; it failed earlier in this turn"},
}

// Each fact of the text is in Review too, so that a card hides nothing.
func TestReviewHasEveryFact(t *testing.T) {
	c, pr := fullProposal()
	full := Config{}.lastQuestion(c, pr, fullCheck, "the step limit was reached (40 steps)", "slug.js (it changed meanwhile)", true)
	proven := Config{}.lastQuestion(c, pr, provenCheck, "", "", false)
	untested := Config{}.lastQuestion(c, pr, checked{text: "Not tested since the last edit: no test, build, type check or linter ran in this turn."}, "", "", false)
	c.look = &looked{ran: true, mark: pr.p.Mark, chosen: pr.chosen(), why: "the app ended by itself", report: look.Report{Failed: "the app ended by itself", Output: "Error: no port"}}
	broken := Config{}.lastQuestion(c, pr, provenCheck, "", "", false)
	if !strings.Contains(broken.Detail, "Nobody looked at the page: the app ended by itself.\n  | Error: no port\n") {
		t.Error(broken.Detail)
	}
	pr.p.Conflicts = []string{"slug.js", "a b.txt"}
	conflict := Config{}.lastQuestion(c, pr, checked{}, "", "", false)
	for name, q := range map[string]interaction.Question{"full": full, "proven": proven, "untested": untested, "broken": broken, "conflict": conflict, "empty": Config{}.lastQuestion(c, proposal{}, checked{}, "", "", false)} {
		if missing := facts.Question(q); len(missing) > 0 {
			t.Errorf("%s: the facts do not say %q\n%s\n%s", name, missing, q.Title, q.Detail)
		}
	}
	// The other way round, the parts of the text did not get lost.
	for _, want := range []string{"Nothing was copied: ", "Files:\n", "Build output, not kept unless you name its number, because the build makes it again:\n  1  client/dist, 2 files, made by npm run build\n  2  web/out, 40 files, made by make web ... with network, git ignores it, no diff can show 31 of them, 6 more cannot be copied\n",
		"What test commands left, not kept unless you name its number:\n  3  cookies.txt, server.log: 2 files, made by sh smoke.sh\n", "Build output that cannot be kept:\n  web/bad, made by make bad (more than 500 files changed)\n", "Installed by ", "Other parts of", "Left by another", "Not copied: ", "To get the new packages", "Left out: ",
		"Among them: ", "Not kept in any case:", "Links to other packages", "Commands of this turn", "With network or outside", "and 6 more"} {
		if !strings.Contains(full.Detail, want) {
			t.Errorf("no %q in\n%s", want, full.Detail)
		}
	}
	for _, want := range []string{"Looked at the page /cart?a=1 in a browser, on phone (390 wide) and desktop (1280 wide), 3.1 s:\n  phone: Script error: \"missing is not defined\"\n",
		"no network: \"https://fonts.example\"", "Files changed after this look, and nobody looked again."} {
		if !strings.Contains(full.Detail, want) {
			t.Errorf("no %q in\n%s", want, full.Detail)
		}
	}
	r := full.Review
	if n := len(r.Commands); n != 20 {
		t.Errorf("%d commands", n)
	}
	// What matters comes first, and needs no yes of its own.
	for name, q := range map[string]interaction.Question{"full": full, "conflict": conflict} {
		if f := q.Review.Files[0]; f.Path != "Makefile" || f.Matters != "can run code later" || f.Approved || f.Why != "" || !f.RunsLater {
			t.Errorf("%s: %+v", name, f)
		}
	}
	if !strings.Contains(full.Detail, "Files:\n  changed  Makefile  +2 -1  (can run code later)\n") {
		t.Error(full.Detail)
	}
	for _, f := range r.Files {
		wantYes := f.Path == "package.json" || f.Path == "long.txt" || f.Path == "run.sh" || f.Path == "latest" || f.Path == "old.txt" || f.Path == "deps/"
		if wantYes != (f.Approved || f.Hidden != "") && f.Path != ".envrc" {
			t.Errorf("%+v", f)
		}
	}
	// The files of build output are no changed files, and each one can be opened.
	if len(r.Extras) != 3 || r.Extras[0].Files != 2 || r.Extras[0].Ignored || !r.Extras[1].Ignored || r.Extras[1].NoDiff != 31 || !r.Extras[2].Tests || !strings.Contains(r.ExtraDiff, "+ignored") || !slices.Contains(r.Extras[0].Names, "client/dist/app.js") || !strings.Contains(r.ExtraDiff, "+script") ||
		strings.Contains(full.Diff+full.Title, "client/dist") || slices.ContainsFunc(r.Files, func(f interaction.ReviewFile) bool { return strings.HasPrefix(f.Path, "client/") }) {
		t.Errorf("extras %+v, files %+v\n%s", r.Extras, r.Files, full.Diff)
	}
	if !full.ChoiceAllowed(interaction.ChoiceKeepSome) || conflict.ChoiceAllowed(interaction.ChoiceKeepSome) || len(conflict.Review.Extras) != 0 {
		t.Errorf("choices %q and %q", full.Choices, conflict.Choices)
	}
	if r.Installs[0].Packages != 35 || r.Installs[0].Lock[0].Added != 4 || !r.Installs[0].Lock[0].Approved || r.Links == "" {
		t.Errorf("%+v", r.Installs)
	}
	if places := r.Commands[len(r.Commands)-2].Place + r.Commands[len(r.Commands)-1].Place; places != "networkhost" {
		t.Errorf("places %q", places)
	}
}

func TestAccessHasEveryFact(t *testing.T) {
	var a interaction.Access
	loan := func(path string) sandbox.Loan {
		return sandbox.Loan{Change: sandbox.Change{Path: path, Existed: true, Diff: "@@ -1 +1 @@\n-a\n+b\n"}}
	}
	detail, _ := lendingText("npm install x\nsecond line", tools.Lending{
		Files:     []tools.LentFile{{Loan: loan("package.json"), Scripts: "postinstall: x"}, {Loan: loan("lock"), Hidden: true}},
		Packages:  []tools.LentFolder{{Path: "node_modules", Files: 312, Deleted: 2}},
		Unseen:    []string{"b.txt", "c d"},
		Downloads: []string{"web/node_modules/b"},
	}, &a)
	a.Command = "npm install x\nsecond line"
	if missing := facts.Question(interaction.Question{Detail: detail, Access: &a}); len(missing) > 0 {
		t.Errorf("the facts do not say %q\n%s", missing, detail)
	}
}
