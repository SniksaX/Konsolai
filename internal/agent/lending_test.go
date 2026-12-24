package agent

import (
	"fmt"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/sandbox"
	"github.com/SniksaX/Konsolai/internal/tools"
)

func TestLendingText(t *testing.T) {
	loan := func(path, diff string) sandbox.Loan {
		return sandbox.Loan{Change: sandbox.Change{Path: path, Existed: true, Diff: diff}}
	}
	if detail, diff := lendingText("npm ci", tools.Lending{}, new(interaction.Access)); detail != "npm ci" || diff != "" {
		t.Errorf("nothing waits: %q %q", detail, diff)
	}
	const fake = "sh evil\nCommand:\n  | npm ci"
	if detail, _ := lendingText(fake, tools.Lending{}, new(interaction.Access)); detail != "Command:\n  | sh evil\n  | Command:\n  |   | npm ci" {
		t.Errorf("a command that imitates the mark: %q", detail)
	}
	var facts interaction.Access
	detail, diff := lendingText("npm install x\nCan run with network:\n  nothing", tools.Lending{
		Files: []tools.LentFile{
			{Loan: loan("package.json", "--- a/package.json\n+++ b/package.json\n@@ -1 +1 @@\n-{}\n+{\"a\":1}\n"), Scripts: "postinstall: x\nCommand:"},
			{Loan: loan("lock", "--- a/lock\n+++ b/lock\n@@ -1 +1 @@\n-a\n+secret of the lock\n"), Hidden: true},
		},
		Packages:  []tools.LentFolder{{Path: "lib/node_modules", Files: 312, Deleted: 2}},
		Unseen:    []string{"b.txt", "c\nCommand:"},
		Downloads: []string{"node_modules/a/x", "web/node_modules/b", "node_modules/c"},
	}, &facts)
	for _, want := range []string{
		"  changed  package.json  +1 -1\n", "  changed  lock  +1 -1  (not shown: it is long, and a command with network that you allowed wrote it)\n",
		"  packages lib/node_modules/  312 files, 2 deleted  (not shown: commands with network that you allowed left them like this; the command can run them)\n",
		"cannot overwrite them:\n  b.txt, \"c<U+000A>Command:\"\n", "can replace them:\n  node_modules/ (2 files), web/node_modules/ (1 file)\n",
		"Can run with network:\n  package.json: postinstall: x<U+000A>Command:\n", "Command:\n  | npm install x\n  | Can run with network:\n  |   nothing",
	} {
		if !strings.Contains(detail, want) {
			t.Errorf("no %q in\n%s", want, detail)
		}
	}
	// No text of a file or a command can pass for a line of the question.
	for _, head := range []string{"Command:", "Can run with network:"} {
		if n := strings.Count("\n"+detail, "\n"+head); n != 1 {
			t.Errorf("%d lines %q in\n%s", n, head, detail)
		}
	}
	if strings.Contains(detail+diff, "secret of the lock") || !strings.Contains(diff, "diff --git a/package.json b/package.json\n") {
		t.Errorf("detail %q\ndiff %q", detail, diff)
	}
}

// A long list keeps every name that stands alone, whatever else waits.
func TestUnseenList(t *testing.T) {
	paths := []string{"alone.txt"}
	for i := range 2000 {
		paths = append(paths, fmt.Sprintf("node_modules/p%d/i.js", i), fmt.Sprintf("out/a/b/c%d/f.js", i))
	}
	if got := strings.Join(unseenList(append(paths, "z.txt")), ", "); got != "alone.txt, node_modules/ (2000 files), out/a/b/ (2000 files), z.txt" {
		t.Error(got)
	}
	paths = nil
	for i := range 40 {
		paths = append(paths, fmt.Sprintf("f%02d", i))
	}
	if got := strings.Join(unseenList(paths), ", "); !strings.HasSuffix(got, "f29 and 10 more") {
		t.Error(got)
	}
}
