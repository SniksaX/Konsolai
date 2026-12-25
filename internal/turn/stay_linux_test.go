package turn

import (
	"fmt"
	"maps"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
)

// withManyFiles gives a package more files than are kept one by one.
func withManyFiles(files map[string]string, text string) map[string]string {
	out := maps.Clone(files)
	for i := range 520 {
		out[fmt.Sprintf("many/%d.js", i)] = text + "\n"
	}
	return out
}

// Without git, or without node_modules in .gitignore, a new node_modules of any
// size is one part of the last question too.
func TestTurnInstallWithoutIgnore(t *testing.T) {
	for name, repository := range map[string]bool{"no git": false, "no .gitignore": true} {
		t.Run(name, func(t *testing.T) {
			all := manyPackages()
			all["dep3@1.0.0"] = withManyFiles(all["dep3@1.0.0"], "// many")
			b := newPackagesTurn(t, "try_first", all, "")
			if err := os.Remove(filepath.Join(b.dir, ".gitignore")); err != nil {
				t.Fatal(err)
			}
			if !repository {
				if err := os.RemoveAll(filepath.Join(b.dir, ".git")); err != nil {
					t.Fatal(err)
				}
			}
			was := tree(t, b.dir)
			b.run(append(slugSteps(b), sh("c", "npm run test"), finishWith("f", "npm run test"))...)
			if got := b.user.kinds(); got != "host_command sensitive_write keep_files" {
				t.Fatalf("%d questions, want 3\n%s", len(b.user.asked), b.titles())
			}
			q := b.question(0)
			has(t, "the last question", q, "Keep these changes? 3 files (+", ") and 35 packages\n", "npm run test: passed in the sandbox", "  35 packages, ", " files, 5 programs in node_modules\n")
			lacks(t, "the last question", q, "Not kept", "Not copied")
			b.want("node_modules/dep3/many/519.js", "// many\n")
			b.want("node_modules/.vite/runner/results.json", "(none)")
			b.undoAll()
			sameTree(t, was, tree(t, b.dir))
		})
	}
}

const upgradePkg = "{\n  \"name\": \"app\",\n  \"version\": \"1.0.0\",\n  \"scripts\": {\n    \"test\": \"node test.js\"\n  }\n}\n"

// newUpgradeTurn is a project with big 1, whose test needs big 2. Version 2
// changes 520 files, and brings a new package with a program.
func newUpgradeTurn(t *testing.T, flow string) *boxTurn {
	t.Helper()
	b := newPackagesTurn(t, flow, map[string]map[string]string{
		"big@1.0.0":  withManyFiles(map[string]string{"i.js": "module.exports = 'big1'\n"}, "// 1"),
		"big@2.0.0":  withManyFiles(map[string]string{"i.js": "module.exports = 'big2 ' + require('tool')\n", "#deps": "tool"}, "// 2"),
		"tool@1.0.0": {"i.js": "module.exports = 'tool'\n", "cli.js": "#!/usr/bin/env node\n"},
	}, "")
	b.write("package.json", upgradePkg, b.dir)
	b.write("test.js", "if (require('big') !== 'big1') process.exit(1)\n", b.dir)
	b.npmHere("npm install --no-audit --no-fund big@1.0.0")
	b.npmHere("npm run test")
	return b
}

// npmHere runs a command as the user does, in the project.
func (b *boxTurn) npmHere(cmd string) {
	b.t.Helper()
	c := exec.Command("bash", "-c", cmd)
	c.Dir = b.dir
	c.Env = append(os.Environ(), "HOME="+b.t.TempDir())
	if out, err := c.CombinedOutput(); err != nil {
		b.t.Fatalf("%s: %v\n%s", cmd, err, out)
	}
}

func upgradeSteps(b *boxTurn) []llm.Message {
	return []llm.Message{
		write("w", "test.js", "if (require('big') !== 'big2 tool') process.exit(1)\nconsole.log('works with 2')\n"),
		shLent("i", npmQ+"big@2.0.0"),
		sh("c", "npm run test"),
	}
}

func packagesOf(all map[string]string) map[string]string {
	out := map[string]string{}
	for p, text := range all {
		if strings.HasPrefix(p, "/node_modules") {
			out[p] = text
		}
	}
	return out
}

// An upgrade that changes more files than are kept from one folder: the code is
// offered as usual, all of node_modules stays, and the user gets the command.
func TestTurnUpgradeOverTheLimit(t *testing.T) {
	for _, yes := range []bool{true, false} {
		t.Run(fmt.Sprint(yes), func(t *testing.T) {
			b := newUpgradeTurn(t, "try_first")
			was := tree(t, b.dir)
			choice := interaction.ChoiceApprove
			if !yes {
				choice = interaction.ChoiceReject
			}
			b.at(pick(choice, ""))
			b.run(append(upgradeSteps(b), finishWith("f", "npm run test"))...)
			if got := b.user.kinds(); got != "host_command keep_files" {
				t.Fatalf("asked %s\n%s", got, b.titles())
			}
			q := b.question(0)
			t.Log(q)
			has(t, "the last question", q, "Keep these changes? 2 files (+", ") and 1 lock file\n",
				"Check, run again on exactly these files, and with the new packages in node_modules, which are not copied:\n  npm run test: passed in the sandbox, ", "  | works with 2\n",
				"  changed  package.json", "  changed  test.js", "  package-lock.json  +",
				"Not copied: node_modules, 523 changed files without those of new packages, more than the 500 that are kept from one folder.\n",
				"the whole folder stays as it is, also without the new packages and programs.\n",
				"run this in the project after you keep the changes:\n    npm install\n")
			lacks(t, "the last question", q, "tool  ", "Other commands", "Not kept", "node_modules/", "Left out")
			if !yes {
				sameTree(t, was, tree(t, b.dir))
				lacks(t, "the notes", b.said(), "npm install")
				has(t, "the history", b.stored(), "Changes of this turn: dropped.")
				return
			}
			now := tree(t, b.dir)
			sameTree(t, packagesOf(was), packagesOf(now))
			has(t, "package.json", now["/package.json"], "2.0.0")
			has(t, "the lock file", now["/package-lock.json"], "node_modules/tool")
			const last = "node_modules still has the old packages. To get the new ones, run this in the project:\n  "
			has(t, "the notes", b.said(), "kept 2 files and 1 lock file", last+"npm install")
			has(t, "the history", b.stored(), "The new packages of this turn were not copied: node_modules in the project still has the packages from before this turn, until the user runs: npm install")

			_, cmd, _ := strings.Cut(b.said(), last)
			cmd, _, _ = strings.Cut(cmd, "\n")
			b.npmHere(cmd)
			b.npmHere("npm run test")
			b.want("node_modules/big/many/519.js", "// 2\n")

			// /undo brings back what the turn kept, and nothing else.
			b.undoAll()
			for _, name := range []string{"package.json", "package-lock.json", "test.js"} {
				b.want(name, was["/"+name])
			}
		})
	}
}

// The same with a plan: the folder is no part of the question, and the end of the
// turn names the command.
func TestTurnUpgradeOverTheLimitWithAPlan(t *testing.T) {
	for _, yes := range []bool{true, false} {
		t.Run(fmt.Sprint(yes), func(t *testing.T) {
			b := newUpgradeTurn(t, "plan_first")
			was := tree(t, b.dir)
			b.user.answer = func(q interaction.Question) interaction.Answer {
				if q.Kind == interaction.KeepFiles && !yes {
					return interaction.Answer{Choice: interaction.ChoiceReject}
				}
				return interaction.Answer{Choice: interaction.ChoiceApprove}
			}
			steps := append([]llm.Message{planCall([]string{"test.js", "package.json"}, "npm")}, upgradeSteps(b)...)
			steps[2] = shNeeds("i", npmQ+"big@2.0.0", "network")
			b.run(append(steps, llm.Message{Role: llm.RoleAssistant, Content: "done"})...)
			qs := b.last()
			if len(qs) != 1 || len(qs[0].Options) != 1 {
				t.Fatalf("%d questions at the end\n%s", len(qs), b.titles())
			}
			t.Log(qs[0].Detail, "\n", b.warnings())
			has(t, "the question", qs[0].Options[0]+"\n"+qs[0].Detail, "which you approved: package-lock.json", "Not copied: node_modules, 523 changed files", "after you keep the changes:\n    npm install")
			has(t, "the end", b.warnings(), "Not copied: node_modules, 523 changed files", "  To get the new packages, run this in the project:\n    npm install")
			has(t, "the history", b.stored(), "node_modules in the project still has the packages from before this turn, until the user runs: npm install")
			now := tree(t, b.dir)
			sameTree(t, packagesOf(was), packagesOf(now))
			if kept := now["/package-lock.json"] != was["/package-lock.json"]; kept != yes {
				t.Errorf("the lock file is kept: %v", kept)
			}
			if yes {
				b.npmHere("npm install")
				b.npmHere("npm run test")
			}
			b.undoAll()
			b.want("package.json", was["/package.json"])
			b.want("package-lock.json", was["/package-lock.json"])
		})
	}
}

// Without a lock file the command is the approved one, also when nothing else is
// left to keep.
func TestTurnUpgradeWithoutALockFile(t *testing.T) {
	b := newUpgradeTurn(t, "try_first")
	if err := os.Remove(filepath.Join(b.dir, "package-lock.json")); err != nil {
		t.Fatal(err)
	}
	b.write(".npmrc", b.read(".npmrc")+"package-lock=false\nsave=false\n", b.dir)
	was := tree(t, b.dir)
	b.run(shLent("i", npmQ+"big@2.0.0"), sh("c", "cat node_modules/big/i.js"), finishWith("f", "cat node_modules/big/i.js"))
	if got := b.user.kinds(); got != "host_command" {
		t.Fatalf("asked %s\n%s", got, b.titles())
	}
	sameTree(t, was, tree(t, b.dir))
	has(t, "the notes", b.said(), "Not copied: node_modules, ", "run this in the project:\n  "+npmQ+"big@2.0.0")
	has(t, "the history", b.stored(), "until the user runs: "+npmQ+"big@2.0.0")
}

// A folder of packages in which git tracks a file works like any other folder:
// a new file and a changed one show their diff, with a plan and without. Only the
// cache in there, of which git tracks nothing, is left out.
func TestTurnTrackedVendor(t *testing.T) {
	newVendor := func(t *testing.T, flow string) *boxTurn {
		b := newBoxTurn(t, boxEngine(t))
		b.flow = flow
		b.git("init", "-q")
		b.write("vendor/lib/a/a.go", "package a\n", b.dir)
		b.git("add", "vendor")
		return b
	}
	steps := []llm.Message{sh("v", "echo 'const X = 1' >> vendor/lib/a/a.go; mkdir -p vendor/lib/b vendor/lib/a/__pycache__; echo 'package b // new' > vendor/lib/b/b.go; echo c > vendor/lib/a/__pycache__/c"), sh("c", "cat vendor/lib/b/b.go")}
	t.Run("try_first", func(t *testing.T) {
		b := newVendor(t, "try_first")
		was := tree(t, b.dir)
		b.run(append(steps, finishWith("f", "cat vendor/lib/b/b.go"))...)
		if got := b.user.kinds(); got != "keep_files" {
			t.Fatalf("asked %s\n%s", got, b.titles())
		}
		has(t, "the last question", b.question(0), "Keep these changes? 2 files (+2 -0)\n", "  changed  vendor/lib/a/a.go  +1 -0\n", "  new      vendor/lib/b/b.go  +1 -0\n", "\n+const X = 1\n", "\n+package b // new\n", "Left out: 1 tool cache in vendor (lib/a/__pycache__)")
		lacks(t, "the last question", b.question(0), "installed packages")
		b.want("vendor/lib/b/b.go", "package b // new\n")
		b.undoAll()
		for p, text := range tree(t, b.dir) {
			if text != "folder" && was[p] != text {
				t.Errorf("%s is not as before", p)
			}
		}
	})
	t.Run("plan_first", func(t *testing.T) {
		b := newVendor(t, "plan_first")
		b.run(append([]llm.Message{planCall([]string{"a.txt"}, "")}, append(steps, llm.Message{Role: llm.RoleAssistant, Content: "done"})...)...)
		qs := b.last()
		if len(qs) != 1 || len(qs[0].Options) != 1 {
			t.Fatalf("%d questions at the end\n%s", len(qs), b.titles())
		}
		has(t, "the question", qs[0].Options[0]+"\n"+qs[0].Detail, "vendor/ · 2 files", "changed  vendor/lib/a/a.go", "new      vendor/lib/b/b.go")
		b.want("vendor/lib/b/b.go", "package b // new\n")
	})
}

// serveMany is the registry of newPackagesTurn.
func serveMany(t *testing.T, all map[string]map[string]string) string {
	return "strict-ssl=false\nregistry=" + serveRegistry(t, all, httptest.NewTLSServer) + "/\n"
}
