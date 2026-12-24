package turn

import (
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/undo"
)

// The runner stands in for vitest: it runs the tests of the project, prints with
// colors and leaves two caches in node_modules.
const runner = `#!/usr/bin/env node
const fs = require('fs'), path = require('path'), { pathToFileURL } = require('url')
fs.mkdirSync('node_modules/.vite/runner', { recursive: true })
fs.writeFileSync('node_modules/.vite/runner/results.json', String(Date.now()))
fs.mkdirSync('node_modules/.vitest-cache', { recursive: true })
fs.writeFileSync('node_modules/.vitest-cache/x', 'x')
const seen = ['.vite', '.vitest-cache'].filter(d => fs.existsSync('node_modules/' + d + '/before'))
if (require('dep1') !== 'dep1') process.exit(3)
const files = fs.readdirSync('.').filter(f => f.endsWith('.test.mjs'))
Promise.all(files.map(f => import(pathToFileURL(path.resolve(f))))).then(() => {
  console.log('\u001b[32m\u2713\u001b[39m ' + files.join(' ') + ' \u001b[2m(1 test)\u001b[22m' + seen.join())
  console.log('\u001b[1m Tests \u001b[22m 1 passed')
}, e => { console.log('\u001b[31mfailed\u001b[39m', e.message); process.exit(1) })
`

// manyPackages is a runner with 34 other packages, 5 programs and 1 install
// script. slow has two versions.
func manyPackages() map[string]map[string]string {
	all := map[string]map[string]string{
		"old@1.0.0": {"i.js": "module.exports = 'old1'\n", "gone.js": "1\n"},
		"old@2.0.0": {"i.js": "module.exports = 'old2'\n", "added.js": "2\n"},
	}
	deps := ""
	for i := 1; i <= 34; i++ {
		name := fmt.Sprintf("dep%d", i)
		deps += name + " "
		files := map[string]string{"i.js": "module.exports = '" + name + "'\n"}
		for j := range 5 {
			files[fmt.Sprintf("lib/%d.js", j)] = fmt.Sprintf("// %s %d\n", name, j)
		}
		if i <= 4 {
			files["cli.js"] = "#!/usr/bin/env node\nconsole.log('" + name + "')\n"
		}
		if i == 9 {
			files["#install"] = "node -e 0"
		}
		all[name+"@1.0.0"] = files
	}
	all["vitest@1.0.0"] = map[string]string{"i.js": "", "cli.js": runner, "#deps": deps}
	return all
}

const (
	slugOld = "module.exports = s => s.toLowerCase().replace(' ', '-')\n"
	slugNew = "module.exports = s => s.toLowerCase().replaceAll(' ', '-')\n"
	slugPkg = "{\n  \"name\": \"slug\",\n  \"version\": \"1.0.0\",\n  \"main\": \"slug.js\"\n}\n"
	npmQ    = "npm install --no-audit --no-fund "
)

// newSlugTurn is the project of the real test, with a registry of its own that
// it names before the turn. before is what node_modules holds already.
func newSlugTurn(t *testing.T, flow, before string) *boxTurn {
	t.Helper()
	return newPackagesTurn(t, flow, manyPackages(), before)
}

func newPackagesTurn(t *testing.T, flow string, all map[string]map[string]string, before string) *boxTurn {
	t.Helper()
	if _, err := exec.LookPath("npm"); err != nil {
		t.Skip("no npm here")
	}
	b := newBoxTurn(t, boxEngine(t))
	b.flow = flow
	b.git("init", "-q")
	b.write(".gitignore", "node_modules/\n", b.dir)
	b.write(".npmrc", serveMany(t, all), b.dir)
	b.write("slug.js", slugOld, b.dir)
	b.write("package.json", slugPkg, b.dir)
	if before != "" {
		cmd := exec.Command("npm", "install", "--no-audit", "--no-fund", before)
		cmd.Dir = b.dir
		cmd.Env = append(os.Environ(), "HOME="+t.TempDir())
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
	}
	return b
}

// slugSteps are the steps of the model up to the install. The scripts go into
// the package.json that is there.
func slugSteps(b *boxTurn) []llm.Message {
	pkg := b.read("package.json")
	return []llm.Message{
		write("w1", "slug.js", slugNew),
		write("w2", "slug.test.mjs", "import slug from './slug.js'\n\nconst got = slug('a b c')\n\nif (got !== 'a-b-c') {\n  throw new Error('got ' + got)\n}\n"),
		write("w3", "package.json", strings.Replace(pkg, "\"slug.js\"", "\"slug.js\",\n  \"scripts\": {\n    \"test\": \"vitest run\"\n  }", 1)),
		shLent("i", npmQ+"--save-dev vitest", "package.json"),
	}
}

// tree is every path of the project with its content, links included.
func tree(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if rel := strings.TrimPrefix(p, dir); d.Name() == ".git" {
			return filepath.SkipDir
		} else if d.Type()&os.ModeSymlink != 0 {
			out[rel], _ = os.Readlink(p)
		} else if d.IsDir() {
			out[rel] = "folder"
		} else {
			data, _ := os.ReadFile(p)
			out[rel] = string(data)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func sameTree(t *testing.T, want, got map[string]string) {
	t.Helper()
	for p, text := range want {
		if got[p] != text {
			t.Errorf("%s is not as before", p)
		}
	}
	for p := range got {
		if _, ok := want[p]; !ok {
			t.Errorf("%s is new", p)
		}
	}
}

func (b *boxTurn) titles() string {
	var out []string
	for _, q := range b.user.asked {
		out = append(out, q.Kind.String()+": "+q.Title)
	}
	return strings.Join(out, "\n")
}

// said are the plain notices of the turn.
func (b *boxTurn) said() string {
	var out []string
	for _, e := range b.sink.snapshot() {
		if n, ok := e.(event.Notice); ok {
			out = append(out, n.Text)
		}
	}
	return strings.Join(out, "\n")
}

// undoAll is one /undo of the turn.
func (b *boxTurn) undoAll() {
	b.t.Helper()
	rows := b.records()
	slices.Reverse(rows)
	todo, err := undo.Plan(b.dir, rows)
	if err != nil {
		b.t.Fatal(err)
	}
	for _, r := range todo {
		if err := undo.Undo(b.dir, r); err != nil {
			b.t.Fatalf("undo %s: %v", r.Path, err)
		}
	}
}

// The task that needed 36 answers: a fix, a test, and the first install of a
// test runner with 34 other packages. It takes three.
func TestTurnInstallAsksThreeTimes(t *testing.T) {
	for name, before := range map[string]string{"no node_modules": "", "one package before": "old@1.0.0"} {
		t.Run(name, func(t *testing.T) {
			b := newSlugTurn(t, "try_first", before)
			was := tree(t, b.dir)
			b.at(func(q interaction.Question) interaction.Answer {
				sameTree(t, was, tree(t, b.dir))
				return interaction.Answer{Choice: interaction.ChoiceApprove}
			})
			// Models cut the output of most commands.
			const install, check = npmQ + "--save-dev vitest 2>&1 | tail -20", "npm run test 2>&1 | tail -20"
			b.run(append(slugSteps(b)[:3], shLent("i", install, "package.json"), sh("c", check), finishWith("f", check))...)
			t.Log(b.question(len(b.last()) - 1))
			if got := b.user.kinds(); got != "host_command sensitive_write keep_files" {
				t.Fatalf("%d questions, want 3: the network, package.json and the last one\n%s", len(b.user.asked), b.titles())
			}
			has(t, "the question about the network", b.user.asked[0].Title, "The last question of this turn covers what it installs, in one line.")
			has(t, "the second question", b.user.asked[1].Title, "keep package.json")
			listed := 35
			if before != "" {
				listed = 36
			}
			lock := fmt.Sprintf("%d packages listed, all at 127.0.0.1:", listed)
			if before != "" {
				lock = "35 packages added or changed of 36 listed, all at 127.0.0.1:"
			}
			q := b.question(0)
			has(t, "the last question", q, "Keep these changes? 3 files (+", ") and 35 packages\n",
				"Check, run again on exactly these files:\n  "+check+": passed in the sandbox, ", "  | ✓ slug.test.mjs (1 test)\n  |  Tests  1 passed\n",
				"Files:\n  changed  slug.js  +1 -1\n  new      slug.test.mjs  +7 -0  (test file)\n  changed  package.json  +", "  (you approved it)\n",
				"Installed by \""+install+"\", which you approved:\n  35 packages, ", " files, 5 programs in node_modules\n  package-lock.json  +", lock, ", 1 with an install script\n",
				"Left out: 2 tool caches in node_modules (.vite, .vitest-cache)\n", "Commands of this turn", "+module.exports = s => s.toLowerCase().replaceAll")
			lacks(t, "the last question", q, "36 packages in", "\x1b", "U+001B", "Among them", "left out:", ".package-lock.json")
			b.want("slug.js", slugNew)
			b.want("node_modules/dep7/lib/3.js", "// dep7 3\n")
			b.want("node_modules/.vite/runner/results.json", "(none)")
			b.want("node_modules/.vitest-cache/x", "(none)")
			if link, _ := os.Readlink(filepath.Join(b.dir, "node_modules/.bin/vitest")); link != "../vitest/cli.js" {
				t.Errorf("the program is a link to %q", link)
			}
			has(t, "the notes", b.said(), "kept 3 files and 35 packages")
			b.undoAll()
			sameTree(t, was, tree(t, b.dir))
		})
	}
}

// A no to the last question leaves the project as it was.
func TestTurnInstallNoAtTheEnd(t *testing.T) {
	b := newSlugTurn(t, "try_first", "old@1.0.0")
	was := tree(t, b.dir)
	b.at(pick(interaction.ChoiceReject, ""))
	b.run(append(slugSteps(b), sh("c", "npm run test"), finishWith("f", "npm run test"))...)
	if len(b.user.asked) != 3 {
		t.Fatalf("%d questions\n%s", len(b.user.asked), b.titles())
	}
	sameTree(t, was, tree(t, b.dir))
}

// What an offline command changes after the download needs the one question,
// also when size and time are the same. A no leaves out that package only.
func TestTurnInstallChangedAfterwards(t *testing.T) {
	for name, change := range map[string]string{
		"another text":       "echo '// mine' >> node_modules/dep7/i.js",
		"same size and time": "touch -r node_modules/dep7/i.js t && printf %s 'module.exports = \"dep7\"\n' > node_modules/dep7/i.js && touch -r t node_modules/dep7/i.js && rm t",
		"a file is gone":     "rm node_modules/dep7/lib/3.js",
		"a new file":         "echo x > node_modules/dep7/new.js",
	} {
		for _, before := range []string{"", "old@1.0.0"} {
			t.Run(name+" "+before, func(t *testing.T) {
				b := newSlugTurn(t, "try_first", before)
				b.user.answer = func(q interaction.Question) interaction.Answer {
					if strings.Contains(q.Title, "of the installed packages") {
						return interaction.Answer{Choice: interaction.ChoiceReject}
					}
					return interaction.Answer{Choice: interaction.ChoiceApprove}
				}
				b.run(append(slugSteps(b), sh("x", change), sh("c", "npm run test"), finishWith("f", "npm run test"))...)
				if got := b.user.kinds(); got != "host_command sensitive_write sensitive_write keep_files" {
					t.Fatalf("asked %s\n%s", got, b.titles())
				}
				q := b.user.asked[2]
				has(t, "the question about the package", q.Title+"\n"+q.Detail, "keep this part of the installed packages?", "node_modules/dep7  ")
				lacks(t, "the question about the package", q.Detail, "dep8", "dep6")
				last := b.question(0)
				has(t, "the last question", last, ") and 34 packages\n", "  34 packages, ", "Not kept in any case:\n  node_modules/dep7 (you did not approve it)")
				b.want("node_modules/dep7/i.js", "(none)")
				b.want("node_modules/dep8/i.js", "module.exports = 'dep8'\n")
			})
		}
	}
}

// A yes to that question keeps the package as it is.
func TestTurnInstallChangedAndKept(t *testing.T) {
	b := newSlugTurn(t, "try_first", "")
	b.run(append(slugSteps(b), sh("x", "echo '// mine' >> node_modules/dep7/i.js"), sh("c", "npm run test"), finishWith("f", "npm run test"))...)
	has(t, "the last question", b.question(0), ") and 35 packages\n", "  34 packages, ", "Other parts of the installed packages, not shown (you approved them):\n  node_modules/dep7  ")
	b.want("node_modules/dep7/i.js", "module.exports = 'dep7'\n// mine\n")
}

// An install with a second command is no plain one: its packages are one
// question, and so is what comes after an install.
func TestTurnMoreThanOneInstall(t *testing.T) {
	t.Run("and a program", func(t *testing.T) {
		b := newSlugTurn(t, "try_first", "old@1.0.0")
		b.write("y.js", "require('fs').appendFileSync('node_modules/dep7/i.js', '// y')\n", b.dir)
		b.run(append(slugSteps(b)[:3], shLent("i", npmQ+"--save-dev vitest && node y.js", "package.json"), sh("c", "npm run test"), finishWith("f", "npm run test"))...)
		if got := b.user.kinds(); got != "host_command sensitive_write sensitive_write keep_files" {
			t.Fatalf("%d questions, want 4: the network, package.json, the packages and the last one\n%s", len(b.user.asked), b.titles())
		}
		lacks(t, "the question about the network", b.user.asked[0].Title, "covers what it installs")
		has(t, "the second question", b.user.asked[1].Title, "keep package.json")
		const why = "a command with network that is more than one plain install left it"
		const lock = "35 packages added or changed of 36 listed, all at 127.0.0.1:"
		q, last := b.user.asked[2], b.question(0)
		t.Log(q.Title + "\n" + q.Detail)
		has(t, "the question about the packages", q.Title, " parts of the installed packages and package-lock.json? ")
		has(t, "the question about the packages", q.Detail, "35 packages, ", " files, 5 programs in node_modules. Each of them: "+why+"\n  ", " dep1, ", " dep34, ", "\npackage-lock.json  "+lock)
		lacks(t, "the question about the packages", q.Detail, "/.bin/", "@@", "\"resolved\"")
		for name, text := range map[string]string{"the question about the packages": q.Detail, "the last question": last} {
			if n := strings.Count(text, why); n != 1 {
				t.Errorf("%s gives the reason %d times", name, n)
			}
		}
		lacks(t, "the last question", last, "Installed by", "\"resolved\"", "new      package-lock.json", "changed  package-lock.json")
		has(t, "the last question", last, "Keep these changes? 3 files (+", ") and 35 packages\n", "Left by another command with network, without the diff:\n  package-lock.json  +", lock)
		if b.read("package-lock.json") == "(none)" {
			t.Error("the lock file was not kept")
		}
		b.want("node_modules/dep7/i.js", "module.exports = 'dep7'\n// y")
	})
	t.Run("and a no", func(t *testing.T) {
		b := newSlugTurn(t, "try_first", "")
		b.write("y.js", "", b.dir)
		b.user.answer = func(q interaction.Question) interaction.Answer {
			if strings.Contains(q.Title, "of the installed packages") {
				return interaction.Answer{Choice: interaction.ChoiceReject}
			}
			return interaction.Answer{Choice: interaction.ChoiceApprove}
		}
		b.run(append(slugSteps(b)[:3], shLent("i", npmQ+"--save-dev vitest && node y.js", "package.json"), sh("c", "npm run test"), finishWith("f", "npm run test"))...)
		has(t, "the last question", b.question(0), "Not kept in any case:\n  35 packages, ", " files, 5 programs in node_modules. Each of them: you did not approve it\n    ", " dep34,", "  package-lock.json (you did not approve it)\n")
		if n := strings.Count(b.question(0), "you did not approve it"); n != 2 {
			t.Errorf("the reason stands there %d times", n)
		}
		lacks(t, "the last question", b.question(0), "without the diff")
		b.want("package-lock.json", "(none)")
		b.want("node_modules", "(none)")
		b.want("slug.js", slugNew)
	})
	t.Run("only the lock file", func(t *testing.T) {
		b := newSlugTurn(t, "try_first", "")
		b.write("y.js", "", b.dir)
		b.run(append(slugSteps(b)[:3], shLent("i", npmQ+"--save-dev --package-lock-only vitest && node y.js", "package.json"), finishWith("f", ""))...)
		if got := b.user.kinds(); got != "host_command sensitive_write keep_files" {
			t.Fatalf("asked %s\n%s", got, b.titles())
		}
		has(t, "the last question", b.question(0), ") and 1 lock file\n", "Left by another command with network, without the diff:\n  package-lock.json  +", "35 packages listed, all at 127.0.0.1:")
		lacks(t, "the last question", b.question(0), "\"resolved\"")
		if b.read("package-lock.json") == "(none)" {
			t.Error("the lock file was not kept")
		}
	})
	t.Run("then a write into another package", func(t *testing.T) {
		b := newSlugTurn(t, "try_first", "old@1.0.0")
		b.run(append(slugSteps(b), sh("x", "echo '// mine' >> node_modules/old/i.js; mkdir node_modules/mine && echo 1 > node_modules/mine/i.js"), sh("c", "npm run test"), finishWith("f", "npm run test"))...)
		if got := b.user.kinds(); got != "host_command sensitive_write sensitive_write keep_files" {
			t.Fatalf("asked %s\n%s", got, b.titles())
		}
		has(t, "the question about the packages", b.user.asked[2].Detail, "node_modules/mine  1 file  (a command without network made or changed it)")
		lacks(t, "the question about the packages", b.user.asked[2].Detail, "old")
		// A package of before the turn keeps its diff.
		has(t, "the last question", b.question(0), "Keep these changes? 4 files (+", ") and 36 packages\n", "  changed  node_modules/old/i.js  +1 -0\n", "+// mine", "  35 packages, ")
	})
}

// An install that updates a package of the project says so.
func TestTurnInstallUpdates(t *testing.T) {
	b := newSlugTurn(t, "try_first", "old@1.0.0")
	was := tree(t, b.dir)
	b.run(shLent("i", npmQ+"old@2.0.0"), sh("c", "node -e \"if (require('old') !== 'old2') process.exit(1)\""), finishWith("f", "node -e \"if (require('old') !== 'old2') process.exit(1)\""))
	if got := b.user.kinds(); got != "host_command keep_files" {
		t.Fatalf("asked %s\n%s", got, b.titles())
	}
	has(t, "the last question", b.question(0), "Keep these changes? 1 file (+1 -1) and 1 package\n", "  1 package, 4 files in node_modules\n  1 package was there before: 2 files replaced, 1 deleted\n",
		"package-lock.json  +", "1 package added or changed of 1 listed")
	b.want("node_modules/old/i.js", "module.exports = 'old2'\n")
	b.want("node_modules/old/gone.js", "(none)")
	b.undoAll()
	sameTree(t, was, tree(t, b.dir))
}

// A lock file with a package from elsewhere has a question of its own, which
// shows only that package.
func TestTurnInstallFromElsewhere(t *testing.T) {
	b := newSlugTurn(t, "try_first", "")
	b.write(".npmrc", b.read(".npmrc")+"allow-remote=all\n", b.dir)
	other := serveRegistry(t, map[string]map[string]string{"odd@1.0.0": {"i.js": "1\n"}}, httptest.NewServer)
	b.run(append(slugSteps(b)[:3], shLent("i", npmQ+"--save-dev vitest "+other+"/odd/odd@1.0.0.tgz", "package.json"), sh("c", "npm run test"), finishWith("f", "npm run test"))...)
	if got := b.user.kinds(); got != "host_command sensitive_write sensitive_write keep_files" {
		t.Fatalf("asked %s\n%s\n%s", got, b.titles(), b.model())
	}
	t.Log(b.question(0))
	q := b.user.asked[1]
	has(t, "the question about the lock file", q.Title+"\n"+q.Detail, "keep package-lock.json: 1 package in it with an address that is not at registry.npmjs.org or at a registry that the project had set before this turn",
		"node_modules/odd 1.0.0\n  address \""+other+"/odd/odd@1.0.0.tgz\"\n  plain http")
	lacks(t, "the question about the lock file", q.Detail, "dep1", "vitest")
	has(t, "the last question", b.question(0), "1 not at a known registry", "(you approved it)", " and 36 packages")
}

// With a plan the packages are one line of the one question at the end.
func TestTurnInstallWithAPlan(t *testing.T) {
	for _, before := range []string{"", "old@1.0.0"} {
		t.Run(before, func(t *testing.T) {
			b := newSlugTurn(t, "plan_first", before)
			was := tree(t, b.dir)
			steps := append([]llm.Message{planCall([]string{"slug.js", "slug.test.mjs", "package.json", "package-lock.json"}, "npm")}, slugSteps(b)[:3]...)
			b.run(append(steps, shNeeds("i", npmQ+"--save-dev vitest", "network"), sh("c", "npm run test"), llm.Message{Role: llm.RoleAssistant, Content: "done"})...)
			t.Log(b.titles())
			qs := b.last()
			if len(qs) != 1 || len(qs[0].Options) != 1 {
				t.Fatalf("%d questions at the end\n%s", len(qs), b.titles())
			}
			has(t, "the question", qs[0].Options[0]+"\n"+qs[0].Detail, "Installed by \""+npmQ+"--save-dev vitest\", which you approved: 35 packages, ", " files, 5 programs in node_modules",
				"Left out: 2 tool caches in node_modules (.vite, .vitest-cache)")
			if n := len(b.user.of(interaction.HostCommand)); n != 1 {
				t.Errorf("%d questions about the network", n)
			}
			b.want("node_modules/dep7/lib/3.js", "// dep7 3\n")
			b.want("node_modules/.vitest-cache/x", "(none)")
			b.undoAll()
			sameTree(t, was, tree(t, b.dir))
		})
	}
}
