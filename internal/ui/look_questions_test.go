package ui

import (
	"context"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/testsupport/vt"
	"github.com/SniksaX/Konsolai/internal/ui/theme"
)

const slugDiff = `diff --git a/slug.js b/slug.js
--- a/slug.js
+++ b/slug.js
@@ -1 +1 @@
-module.exports = s => s.toLowerCase().replace(' ', '-')
+module.exports = s => s.toLowerCase().trim().replace(/\s+/g, '-')
`

const testDiff = `diff --git a/slug.test.mjs b/slug.test.mjs
--- /dev/null
+++ b/slug.test.mjs
@@ -0,0 +1,14 @@
+import { test, expect } from 'vitest'
+import slug from './slug.js'
+
+test('converts a sentence to a slug', () => {
+  expect(slug('Hello Big World')).toBe('hello-big-world')
+})
+
+test('converts a single word to lowercase', () => {
+  expect(slug('Hello')).toBe('hello')
+})
+
+test('collapses repeated spaces', () => {
+  expect(slug('Hello   Big  World')).toBe('hello-big-world')
+})
`

func vitestQuestion() interaction.Question {
	q := interaction.ReviewQuestion("Keep these changes?", "", slugDiff+testDiff,
		[]interaction.Choice{interaction.ChoiceApprove, interaction.ChoiceChange, interaction.ChoiceReject})
	q.Review = &interaction.Review{
		Check: &interaction.ReviewCheck{Command: "npm run test", Again: true, Result: interaction.CheckOK, Text: "passed in the sandbox, 0.7 s", Millis: 700},
		Files: []interaction.ReviewFile{
			{Path: "slug.js", Kind: "changed", Added: 1, Removed: 1},
			{Path: "slug.test.mjs", Kind: "new", Added: 14, Test: true},
			{Path: "package.json", Kind: "changed", Added: 4, Removed: 1, Approved: true, RunsLater: true, Why: "npm runs scripts from it"},
		},
		Installs: []interaction.ReviewInstall{{Command: "npm install --save-dev vitest", Packages: 35, Files: 601, Programs: 5,
			Folders: []interaction.ReviewFolder{{Path: "node_modules", Packages: 35, Files: 601, Programs: 5}},
			Lock:    []interaction.ReviewItem{{Path: "package-lock.json", Text: "lists 62 packages, all at registry.npmjs.org, 1 with an install script", Added: 612, Removed: 1}}}},
		LeftOut: []interaction.ReviewItem{{Path: "node_modules/.vite", Text: "tool cache"}, {Path: "node_modules/.vitest-cache", Text: "tool cache"}},
		Commands: []interaction.ReviewCommand{
			{Command: "npm run test", Place: interaction.PlaceSealed}, {Command: "node slug.js", Place: interaction.PlaceSealed},
			{Command: "npm install --save-dev vitest", Place: interaction.PlaceNetwork},
		},
		Size: []string{"3 files", "35 packages"}, Added: 19, Removed: 2, Packages: 35,
	}
	return q
}

// answers gives an Interactor that draws on scr. Each key or line is given when
// it is read, after see looked at the screen.
func answers(t *testing.T, scr *vt.Screen, see func(), keys string, lines ...string) *Interactor {
	t.Helper()
	prev := termRows
	termRows = func() int { _, h := scr.Size(); return h }
	t.Cleanup(func() { termRows = prev })
	SetKeyReader(func() (byte, error) {
		see()
		k := keys[0]
		keys = keys[1:]
		return k, nil
	})
	t.Cleanup(func() { SetKeyReader(nil) })
	return NewInteractor(InteractorOptions{Out: scr, Err: scr, LineReader: func(_ context.Context, prompt string) (string, error) {
		_, _ = scr.Write([]byte(prompt))
		see()
		l := lines[0]
		lines = lines[1:]
		_, _ = scr.Write([]byte("\r\x1b[J")) // what the hook of the input box does
		return l, nil
	}})
}

// asks answers one question and returns what the terminal showed while it was
// open, and what it shows then.
func asks(t *testing.T, scr *vt.Screen, q interaction.Question, answer string) (open, then string, a interaction.Answer) {
	t.Helper()
	i := answers(t, scr, func() { open = scr.All() }, answer, answer)
	a, err := i.AskQuestion(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	return open, scr.All(), a
}

func text(lines []string) string { return strings.Join(lines, "\n") }

func TestLookNetworkQuestion(t *testing.T) {
	scr := lookAt(t, 96, 40)
	s, _ := lookSink(scr)
	s.Emit(event.TurnStarted{})
	s.TryFirst(true)
	reads(s, 3)
	q := interaction.HostCommandQuestion("", "npm install --save-dev vitest")
	q.Access = &interaction.Access{Command: "npm install --save-dev vitest", Network: true, InstallScripts: true, Notes: []string{interaction.InstallWaits}}
	open, then, a := asks(t, scr, q, "y")
	sameLines(t, open, design(t, "03-network", 4, 99), nil)
	if a.Choice != interaction.ChoiceApprove {
		t.Errorf("%+v", a)
	}
	// The frame gives its place to one line.
	want := append(design(t, "03-network", 4, 7), " ✓ Network allowed once   npm install --save-dev vitest", "", " Working in the sealed copy   0s"+strings.Repeat(" ", 51)+" ctrl+c stops")
	s.mu.Lock()
	s.trAfter()
	s.mu.Unlock()
	then = scr.All()
	sameLines(t, then, want, nil)
}

func TestLookKeepQuestion(t *testing.T) {
	scr := lookAt(t, 96, 60)
	open, _, _ := asks(t, scr, vitestQuestion(), "y")
	open, _, _ = strings.Cut(open, "\n›")
	sameLines(t, strings.TrimPrefix(open, "\n"), design(t, "04-keep", 7, 40), map[int][]string{
		// Point 8: the install command and the lines of the lock file.
		28: {"│  node_modules        35 packages, 5 programs                                      601 files  │",
			"│    npm install --save-dev vitest, which you approved; package-lock.json +612 -1              │"},
		// Point 7: a command with network has its own line.
		31: {"│  Commands    2 in the sealed copy, 1 with network that you allowed                           │",
			"│              exit 0   network  npm install --save-dev vitest                                 │"},
	})
	if scr.Backgrnd {
		t.Error("a background was painted")
	}
}

func TestLookKeepAt60(t *testing.T) {
	scr := lookAt(t, 60, 80)
	open, _, _ := asks(t, scr, vitestQuestion(), "y")
	_, frame, _ := strings.Cut(open, "╭─")
	frame, _, _ = strings.Cut("╭─"+frame, "\n›")
	sameLines(t, frame, design(t, "09-keep-60-columns", 7, 18), map[int][]string{
		1: {"╭─ Keep these changes? ───── 3 files +19 -2 · 35 packages ─╮"},
		3: {"│  ✓ npm run test passed on exactly these files      0.7s  │"},
		// Point 9: what is said about a file stays, below it when it does not fit.
		5: {"│  slug.js             changed                    +1   -1  │"},
		6: {"│  slug.test.mjs       new, test file            +14       │"},
		7: {"│  package.json        changed, you approved it   +4   -1  │"},
		8: {"│  node_modules        35 packages, 5 programs  601 files  │",
			// Point 8.
			"│    npm install --save-dev vitest, which you approved;    │",
			"│    package-lock.json +612 -1                             │",
			"│  package-lock.json                                       │",
			"│    lists 62 packages, all at registry.npmjs.org, 1 with  │",
			"│    an install script                                     │"},
		// Point 7.
		10: {"│  Commands    2 in the sealed copy, 1 with network that   │",
			"│              you allowed                                 │",
			"│              exit 0   network  npm install --save-dev    │",
			"│                       vitest                             │",
			"│  Left out    2 tool caches in node_modules (.vite,       │",
			"│              .vitest-cache)                              │"},
		12: {"╰─ y keep all · c change something · n keep nothing ───────╯"},
	})
}

// The proof stands on the line of the check, and only when it is one.
func TestLookProofLine(t *testing.T) {
	for _, before := range []bool{true, false} {
		scr := lookAt(t, 96, 60)
		q := vitestQuestion()
		q.Review.Check.FailedBefore = before
		open, _, _ := asks(t, scr, q, "y")
		want := "✓ npm run test passed on exactly these files"
		if before {
			want += "; it failed earlier in this turn"
		}
		if !strings.Contains(open, want+"  ") || strings.Contains(open, "failed earlier") != before {
			t.Errorf("no %q in\n%s", want, open)
		}
	}
}

func TestLookStoppedQuestion(t *testing.T) {
	scr := lookAt(t, 96, 60)
	q := vitestQuestion()
	q.Choices = []interaction.Choice{interaction.ChoiceApprove, interaction.ChoiceChange, interaction.ChoiceContinue, interaction.ChoiceReject}
	q.Diff = strings.Replace(slugDiff, `.trim().replace(/\s+/g, '-')`, `.replaceAll(' ', '-')`, 1)
	r := q.Review
	r.Stopped = "the same test kept failing"
	r.Check = &interaction.ReviewCheck{Command: "npm run test", Again: true, Result: interaction.CheckFailed, Text: "FAILED in the sandbox, 0.7 s, exit 1", Exit: 1, Millis: 700,
		Output: `slug.test.mjs:13  expected "hello-big-world", got "hello---big--world"`}
	r.LeftOut, r.Commands = nil, nil
	open, _, _ := asks(t, scr, q, "g")
	open, _, _ = strings.Cut(open, "\n›")
	sameLines(t, strings.TrimPrefix(open, "\n"), design(t, "06-check-failed", 9, 23), map[int][]string{
		// The counts do not fit next to the title, and nothing of the question is left out.
		6: {bar(""), bar("3 files +19 -2 · 35 packages"), bar("")},
		// Point 4: output stands behind a bar, as it does above.
		8: {bar(`  │ slug.test.mjs:13  expected "hello-big-world", got "hello---big--world"`)},
		// Point 8.
		13: {bar("node_modules        35 packages, 5 programs                                      601 files"),
			bar("  npm install --save-dev vitest, which you approved; package-lock.json +612 -1"),
			bar("package-lock.json   lists 62 packages, all at registry.npmjs.org, 1 with an install script")},
	})
}

// After a turn that went on and stopped the same way, "change something" leads.
func TestLookStoppedTheSameWay(t *testing.T) {
	scr := lookAt(t, 96, 60)
	q := vitestQuestion()
	q.Choices = []interaction.Choice{interaction.ChoiceApprove, interaction.ChoiceChange, interaction.ChoiceContinue, interaction.ChoiceReject}
	q.Review.Stopped, q.Review.SameAgain = "it goes round in circles", true
	q.Review.NotWhole = "The turn stopped early, so nobody checked the whole."
	open, _, _ := asks(t, scr, q, "n")
	for _, want := range []string{"nobody checked the whole", "c change something", "n keep nothing"} {
		if !strings.Contains(open, want) {
			t.Errorf("no %q in\n%s", want, open)
		}
	}
	if c, g := strings.Index(open, "c change something"), strings.Index(open, "g go on"); g >= 0 && g < c {
		t.Errorf("going on leads:\n%s", open)
	}
}

// flat is a screen without its frame and its line breaks.
func flat(screen string) string {
	return strings.Join(strings.Fields(strings.NewReplacer("│", " ").Replace(screen)), " ")
}

// Build output and what tests left stand apart, each with the number that keeps
// it. A command of several lines keeps its line breaks.
func TestLookExtras(t *testing.T) {
	scr := lookAt(t, 96, 60)
	q := vitestQuestion()
	q.Choices = []interaction.Choice{interaction.ChoiceApprove, interaction.ChoiceChange, interaction.ChoiceKeepSome, interaction.ChoiceReject}
	q.Review.Check = &interaction.ReviewCheck{Command: "npm test &&\n> npm run build", Again: true, Result: interaction.CheckOK, Text: "passed in the sandbox, 0.7 s"}
	q.Review.Extras = []interaction.ReviewExtra{
		{Folder: ".next", Files: 11791, NoDiff: 23, Left: 2, Command: "npm run build", Ignored: true},
		{Folder: "what test commands left", Tests: true, Files: 2, Command: "sh smoke.sh", Names: []string{"cookies.txt", "server.log"}},
	}
	open, _, answer := asks(t, scr, q, "1,2")
	for _, want := range []string{"Not kept, because a build makes it again.", "1 .next", "made by npm run build, git ignores it, no diff can show 23 of them", "2 more cannot be copied",
		"Left by test commands, not kept.", "2 what test commands left", "cookies.txt, server.log", "1-2 keep all and that too", "npm test && > npm run build slug.js"} {
		if !strings.Contains(flat(open), want) {
			t.Errorf("no %q in\n%s", want, open)
		}
	}
	if answer.Choice != interaction.ChoiceKeepSome || answer.Text != "1,2" {
		t.Errorf("%+v", answer)
	}
}

// The question after a stop by the user: going on comes first, and a check that
// ran on earlier work is no proof.
func TestLookStoppedByUser(t *testing.T) {
	scr := lookAt(t, 96, 60)
	q := vitestQuestion()
	q.Choices = []interaction.Choice{interaction.ChoiceContinue, interaction.ChoiceApprove, interaction.ChoiceChange, interaction.ChoiceReject}
	q.Review.ByUser = true
	q.Review.Check = &interaction.ReviewCheck{Command: "npm run test", Why: "you stopped the turn", Result: interaction.CheckOK, Text: "passed in the sandbox, 0.7 s"}
	open, answer, _ := asks(t, scr, q, "g")
	for _, want := range []string{
		"You stopped it. What about the work so far?",
		"! npm run test did not run on this work yet",
		"Its last result, on earlier work: passed in the sandbox, 0.7 s",
		"g go on · y keep anyway · c change something · n keep nothing",
	} {
		if !strings.Contains(open, want) {
			t.Errorf("no %q in\n%s", want, open)
		}
	}
	if strings.Contains(open, "✓") {
		t.Errorf("a check that did not run looks passed:\n%s\n%v", open, answer)
	}
}

func TestLookPlanQuestion(t *testing.T) {
	scr := lookAt(t, 96, 60)
	s, _ := lookSink(scr)
	s.Emit(event.TurnStarted{})
	reads(s, 6)
	p := event.Plan{
		Summary:  "The retry timer can start before the first send is recorded, so a fast failure arms two timers.",
		Steps:    []string{"arm the timer after the outcome", "fail when two timers are armed", "run the upload tests 20 times"},
		Files:    []string{"internal/upload/worker.go", "internal/upload/upload_test.go"},
		Commands: []string{"go test ./internal/upload -count=20"},
		Preview:  "1. arm the timer", Sealed: true,
	}
	s.Emit(event.PlanShown{Plan: p})
	var open string
	i := answers(t, scr, func() { open = scr.All() }, "y")
	if d, _, err := i.Confirm(p.Summary, p.Preview); d != interaction.Approve || err != nil {
		t.Fatal(d, err)
	}
	sameLines(t, open, design(t, "07-plan-first", 3, 17), map[int][]string{
		// The step lines are not of this question.
		2: nil,
		// Point 1: files and commands, not edits, and the steps as the model wrote them.
		6: {"╭─ Run this plan? ──────────────────────────────────────────────────────── 2 files, 1 command ─╮"},
		8: {bar("1  arm the timer after the outcome")}, 9: {bar("2  fail when two timers are armed")}, 10: {bar("3  run the upload tests 20 times"),
			bar(""),
			bar("Files       internal/upload/worker.go"),
			bar("            internal/upload/upload_test.go"),
			bar("Commands    go test ./internal/upload -count=20")},
		// Point 1: what a still asks about.
		14: {bar(""),
			bar("With a, Konsolai still asks about the network, commands outside the sandbox, files that"),
			bar("run code later, files outside the plan or the project, running a file that was just"),
			bar("written, a remote model, private MCP results, starting an app and what to keep at the end."), bar("")},
		15: {"╰─ y run it · a run it and ask less · n reject · q stop ───────────────────────────────────────╯"},
	})
	sameLines(t, scr.All(), []string{" ✓ Read 6 files", "", " " + p.Summary, "", " ✓ Plan approved"}, nil)
}

func TestLookUndoQuestion(t *testing.T) {
	scr := lookAt(t, 96, 60)
	q := interaction.UndoConfirmQuestion("Undo the changes of this session?")
	const back = "goes back to the version before"
	q.Undo = []interaction.UndoItem{{Path: "slug.js", Text: back}, {Path: "package.json", Text: back}, {Path: "package-lock.json", Text: back},
		{Path: "slug.test.mjs", Text: "is removed"}, {Path: "node_modules", Text: "35 packages are removed"}}
	open, _, _ := asks(t, scr, q, "y")
	sameLines(t, strings.TrimPrefix(open, "\n"), design(t, "05-kept-and-undo", 8, 16), nil)
}

// bar is a row of a frame of 96 columns.
func bar(text string) string {
	return "│  " + text + strings.Repeat(" ", 90-theme.DisplayWidth(text)) + "  │"
}

// The numbers are those of the file, also when a hunk begins with lines that
// did not change, and when something cut the blank at the end of an empty one.
func TestDiffNumbers(t *testing.T) {
	text := "--- a/calc.go\n+++ b/calc.go\n@@ -2,5 +2,6 @@\n\n // Add returns the sum.\n func Add(a, b int) int {\n-\treturn a - b\n+\ts := a + b\n+\treturn s\n }\n@@ -20,2 +21,1 @@\n x\n-y\n"
	files, rest := readDiff(text)
	if len(files) != 1 || len(rest) != 0 || len(files[0].notes) != 0 {
		t.Fatalf("%d files, %q", len(files), rest)
	}
	got := strings.Join(files[0].body(3)(60), "\n")
	want := "  2\n  3    // Add returns the sum.\n  4    func Add(a, b int) int {\n  5  -     return a - b\n  5  +     s := a + b\n  6  +     return s\n  7    }\n  ⋮\n 21    x\n 21  - y"
	if theme.StripANSI(got) != want {
		t.Errorf("got\n%s\nwant\n%s", theme.StripANSI(got), want)
	}
}
