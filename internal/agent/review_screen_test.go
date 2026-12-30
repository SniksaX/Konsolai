package agent

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/look"
	"github.com/SniksaX/Konsolai/internal/sandbox"
	"github.com/SniksaX/Konsolai/internal/testsupport/facts"
	"github.com/SniksaX/Konsolai/internal/testsupport/vt"
	"github.com/SniksaX/Konsolai/internal/tools"
	"github.com/SniksaX/Konsolai/internal/ui"
	"github.com/SniksaX/Konsolai/internal/ui/theme"
)

// onScreen is all that a color terminal of so many columns shows of a question,
// without the edges of its frame.
func onScreen(t *testing.T, columns int, q interaction.Question) string {
	t.Helper()
	t.Setenv("NO_COLOR", "")
	t.Setenv("COLUMNS", fmt.Sprint(columns))
	defer theme.Force(true, true, "amber", theme.Dark)()
	defer ui.SetLook(true)()
	scr := vt.New(columns, 60)
	seen := ""
	ui.SetKeyReader(func() (byte, error) { seen = scr.All(); return 'n', nil })
	defer ui.SetKeyReader(nil)
	i := ui.NewInteractor(ui.InteractorOptions{Out: scr, Err: scr, LineReader: func(context.Context, string) (string, error) {
		seen = scr.All()
		return "n", nil
	}})
	if _, err := i.AskQuestion(context.Background(), q); err != nil {
		t.Fatal(err)
	}
	for _, l := range strings.Split(seen, "\n") {
		if n := theme.DisplayWidth(l); n > columns {
			t.Errorf("%d columns: a line of %d: %s", columns, n, l)
		}
	}
	return seen
}

var (
	onlyCounted = regexp.MustCompile(`^  exit 0   \S`)
	moreNames   = regexp.MustCompile(`and \d+ more( reasons)?`)
	spaces      = regexp.MustCompile(`[\s│]+`)
)

// Each fact of the text is on the screen too. The one exception is a command
// that ended with 0 in the sandbox and has no remark: it is only counted.
func TestEachFactIsOnTheScreen(t *testing.T) {
	c, pr := fullProposal()
	questions := map[string]interaction.Question{
		"full":     Config{}.lastQuestion(c, pr, fullCheck, "the step limit was reached (40 steps)", "slug.js (it changed meanwhile)", true),
		"proven":   Config{}.lastQuestion(c, pr, provenCheck, "", "", false),
		"untested": Config{}.lastQuestion(c, pr, checked{text: "Not tested since the last edit: no test, build, type check or linter ran in this turn."}, "", "", false),
		"empty":    Config{}.lastQuestion(c, proposal{}, checked{}, "the same test kept failing", "", false),
	}
	c.look = &looked{ran: true, mark: pr.p.Mark, chosen: pr.chosen(), why: "the app ended by itself", report: look.Report{Failed: "the app ended by itself", Output: "Error: no port"}}
	questions["broken"] = Config{}.lastQuestion(c, pr, provenCheck, "", "", false)
	pr.p.Conflicts = []string{"slug.js", "a b.txt"}
	questions["conflict"] = Config{}.lastQuestion(c, pr, checked{}, "", "", false)

	loan := func(path string) sandbox.Loan {
		return sandbox.Loan{Change: sandbox.Change{Path: path, Existed: true, Diff: "@@ -1 +1 @@\n-a\n+b\n"}}
	}
	a := interaction.Access{Network: true, InstallScripts: true, Folder: "web/", Notes: []string{"This command is outside the plan."}}
	q := interaction.HostCommandQuestion("This command gets the whole network, including localhost. It can send the project's files out. It runs in web/. Also, this can run package lifecycle scripts.", "")
	q.Detail, q.Diff = lendingText("npm install x\nsecond line", tools.Lending{
		Files:     []tools.LentFile{{Loan: loan("package.json"), Scripts: "postinstall: x"}, {Loan: loan("lock"), Hidden: true}},
		Packages:  []tools.LentFolder{{Path: "node_modules", Files: 312, Deleted: 2}},
		Unseen:    []string{"b.txt", "c d"},
		Downloads: []string{"web/node_modules/b"},
	}, &a)
	a.Command = "npm install x\nsecond line"
	q.Access = &a
	questions["access"] = q

	for name, q := range questions {
		text := q.Title + "\n" + q.Detail
		// Only lines without a remark below them.
		lines := strings.Split(text, "\n")
		for i, l := range lines {
			if onlyCounted.MatchString(l) && (i+1 == len(lines) || !strings.HasPrefix(lines[i+1], "           ")) && !strings.Contains(l, "npm install") {
				lines[i] = ""
			}
		}
		text = moreNames.ReplaceAllString(strings.Join(lines, "\n"), "")
		text = strings.NewReplacer(" +0 -0", "", " +0 ", " ", " -0", "").Replace(text)
		for _, columns := range []int{120, 96, 80, 60, 40} {
			seen := onScreen(t, columns, q)
			if missing := facts.Missing(text, spaces.ReplaceAllString(seen, " "), spaces.ReplaceAllString(seen, "")); len(missing) > 0 {
				t.Errorf("%s at %d columns: the screen does not show %q\n%s\n---\n%s", name, columns, missing, text, seen)
			}
			if strings.Contains(seen, "…") {
				t.Errorf("%s at %d columns: a line was cut\n%s", name, columns, seen)
			}
		}
	}
}
