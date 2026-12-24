package turn

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha512"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/undo"
)

// newRegistry serves packages to the real npm. The keys are name@version, the
// values their files besides package.json. A cli.js is the program of a package.
// Two keys are no files: #deps names other packages, and #install is a script.
func newRegistry(t *testing.T, packages map[string]map[string]string) string {
	return serveRegistry(t, packages, httptest.NewServer)
}

func serveRegistry(t *testing.T, packages map[string]map[string]string, start func(http.Handler) *httptest.Server) string {
	t.Helper()
	extra := func(id string) (out map[string]any) {
		out = map[string]any{}
		if names := strings.Fields(packages[id]["#deps"]); len(names) > 0 {
			deps := map[string]string{}
			for _, n := range names {
				deps[n] = "*"
			}
			out["dependencies"] = deps
		}
		if script := packages[id]["#install"]; script != "" {
			out["scripts"] = map[string]string{"install": script}
		}
		return out
	}
	packed := map[string][]byte{}
	for id, files := range packages {
		name, version, _ := strings.Cut(id, "@")
		var out bytes.Buffer
		z := gzip.NewWriter(&out)
		w := tar.NewWriter(z)
		add := func(name, text string) {
			if err := w.WriteHeader(&tar.Header{Name: "package/" + name, Mode: 0o644, Size: int64(len(text))}); err != nil {
				t.Fatal(err)
			}
			_, _ = w.Write([]byte(text))
		}
		doc := extra(id)
		doc["name"], doc["version"], doc["main"] = name, version, "i.js"
		if files["cli.js"] != "" {
			doc["bin"] = "cli.js"
		}
		text, _ := json.Marshal(doc)
		add("package.json", string(text))
		for name, text := range files {
			if name[0] != '#' {
				add(name, text)
			}
		}
		_, _ = w.Close(), z.Close()
		packed[id] = out.Bytes()
	}
	var server *httptest.Server
	server = start(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name, file, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
		if data, ok := packed[strings.TrimSuffix(file, ".tgz")]; ok {
			_, _ = w.Write(data)
			return
		}
		versions, last := map[string]any{}, ""
		for id, data := range packed {
			if n, version, _ := strings.Cut(id, "@"); n == name {
				sum := sha512.Sum512(data)
				about := map[string]any{"name": name, "version": version, "main": "i.js",
					"dist": map[string]string{"tarball": server.URL + "/" + name + "/" + id + ".tgz", "integrity": "sha512-" + base64.StdEncoding.EncodeToString(sum[:])}}
				if packages[id]["cli.js"] != "" {
					about["bin"] = map[string]string{name: "cli.js"}
				}
				for k, v := range extra(id) {
					about[k] = v
				}
				about["hasInstallScript"] = packages[id]["#install"] != ""
				versions[version], last = about, max(last, version)
			}
		}
		if last == "" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"name": name, "dist-tags": map[string]string{"latest": last}, "versions": versions})
	}))
	t.Cleanup(server.Close)
	return server.URL
}

// newNpmTurn has a project whose t.js prints what the package left is.
func newNpmTurn(t *testing.T) (b *boxTurn, npm string) {
	if _, err := exec.LookPath("npm"); err != nil {
		t.Skip("no npm here")
	}
	b = newTryTurn(t, boxEngine(t))
	b.git("init", "-q")
	b.write(".gitignore", "node_modules/\n", b.dir)
	b.write("package.json", "{\"name\":\"app\",\"version\":\"1.0.0\"}\n", b.dir)
	b.write("t.js", "if (require('left') !== process.argv[2]) { console.log('got', require('left')); process.exit(1) }\n", b.dir)
	// Version 2 has a folder where version 1 has a file.
	return b, "npm install --no-audit --no-fund --registry " + newRegistry(t, map[string]map[string]string{
		"left@1.0.0":  {"i.js": "module.exports = require('./util')\n", "util.js": "module.exports = 'left1'\n"},
		"left@2.0.0":  {"i.js": "module.exports = require('./util')\n", "util/index.js": "module.exports = 'left2'\n"},
		"right@1.0.0": {"i.js": "module.exports = 'right'\n"},
		"tool@1.0.0":  {"i.js": "", "cli.js": "#!/usr/bin/env node\nconsole.log('tool runs')\n"},
	}) + " "
}

var npmFiles = []string{"package.json", "package-lock.json", "node_modules"}

// The model edits package.json and then adds two packages with the real npm.
// Both stay, and so does the edit.
func TestTurnRealNpm(t *testing.T) {
	b, npm := newNpmTurn(t)
	b.run(write("w", "package.json", "{\"name\":\"app\",\"version\":\"1.0.0\",\"scripts\":{\"postinstall\":\"echo ran > hook.txt\"}}\n"),
		write("t", "u.js", "if (require('left') + require('right') !== 'left2right') process.exit(1)\n"),
		shLent("none", npm+"left"),
		shLent("one", npm+"left", "package.json"),
		shLent("lock", npm+"right", "package.json"),
		shLent("two", npm+"right", npmFiles...),
		shLent("all", npm, npmFiles...),
		sh("c", "node u.js"), finishWith("f", "node u.js"))
	qs := b.user.of(interaction.HostCommand)
	if len(qs) != 3 {
		t.Fatalf("%d questions about npm, want 3\n%s", len(qs), b.stored())
	}
	has(t, "the model's messages", b.model(), "could need or overwrite package.json. Nothing ran", "could need or overwrite node_modules, package-lock.json. Nothing ran")
	has(t, "the last question about npm", qs[2].Title+qs[2].Detail, "It gets the installed packages in node_modules/, which it can run.", "  packages node_modules/  6 files  (not shown:",
		"cannot overwrite them:\n  u.js\n", "postinstall: echo ran > hook.txt")
	has(t, "package.json", b.read("package.json"), `"left"`, `"right"`, "postinstall")
	has(t, "the lock file", b.read("package-lock.json"), "node_modules/left", "node_modules/right")
	has(t, "the installed package", b.read("node_modules/right/i.js"), "right")
	has(t, "the last question", b.question(0), "passed in the sandbox")
	b.want("hook.txt", "ran\n")
}

// Another version of a package replaces the old one with all its files, whether
// the old one waits in the sandbox or is in the project.
func TestTurnNpmUpgrade(t *testing.T) {
	for name, installed := range map[string]bool{"waits": false, "in the project": true} {
		t.Run(name, func(t *testing.T) {
			b, npm := newNpmTurn(t)
			first := shLent("1", npm+"left@1.0.0")
			if installed {
				b.run(first)
				first = write("w", "note.txt", "n\n") // no command ran before the upgrade
			}
			second := []string{"note.txt"}
			if !installed {
				second = npmFiles
			}
			b.run(first, shLent("2", npm+"left@2.0.0", second...), sh("c", "node t.js left2"), finishWith("f", "node t.js left2"))
			has(t, "the last question", b.question(len(b.last())-1), "passed in the sandbox")
			b.want("node_modules/left/util.js", "(none)")
			b.want("node_modules/left/util/index.js", "module.exports = 'left2'\n")
			b.run(shLent("3", npm+"left@1.0.0"), sh("c", "node t.js left1"), finishWith("f", "node t.js left1"))
			has(t, "the question after the downgrade", b.question(len(b.last())-1), "passed in the sandbox")
			b.want("node_modules/left/util/index.js", "(none)")
		})
	}
}

// A removed package is gone, and a check that needs it fails.
func TestTurnNpmUninstall(t *testing.T) {
	b, npm := newNpmTurn(t)
	remove := strings.Replace(npm, "npm install", "npm uninstall", 1) + "left"
	b.run(shLent("1", npm+"left@1.0.0"), sh("c", "node t.js left1"), shLent("2", remove, "package.json"), shLent("3", remove, npmFiles...), finishWith("f", "node t.js left1"))
	has(t, "the model's messages", b.model(), "could need or overwrite node_modules, package-lock.json. Nothing ran")
	has(t, "the last question", b.question(0), "FAILED in the sandbox", "MODULE_NOT_FOUND")
	lacks(t, "package.json", b.read("package.json"), "left")
	b.want("node_modules/left/i.js", "(none)")
}

// A build leaves a binary cache in node_modules. The next install works without
// it, the question says so, and the cache is not offered.
func TestTurnNpmAfterABuild(t *testing.T) {
	b, npm := newNpmTurn(t)
	b.write("build.js", "require('left'); const fs = require('fs'); fs.mkdirSync('node_modules/.cache/p', {recursive: true}); fs.writeFileSync('node_modules/.cache/p/0.pack', Buffer.from([1, 0, 2]))\n", b.dir)
	b.run(shLent("one", npm+"left"), sh("b", "node build.js"),
		shLent("cache", npm+"right", append([]string{"node_modules/.cache"}, npmFiles...)...),
		shLent("two", npm+"right", npmFiles...),
		sh("c", "node build.js && node -e \"require('right')\""), finishWith("f", "node build.js"))
	q := b.access(2)
	has(t, "the model's messages", b.model(), "cannot get node_modules/.cache/p/0.pack", "It is a cache that a command without network wrote. Delete node_modules/.cache without network")
	has(t, "the second question", q.Detail, "  packages node_modules/  ", "cannot overwrite them:\n  node_modules/.cache/ (1 file)\n")
	has(t, "package.json", b.read("package.json"), `"left"`, `"right"`)
	b.want("node_modules/.cache/p/0.pack", "(none)")
	has(t, "the last question", b.question(0), "passed in the sandbox", "Left out: 1 tool cache in node_modules (.cache)\n")
}

const (
	program   = "node_modules/.bin/tool"
	runs      = "#!/usr/bin/env node\nconsole.log('tool runs')\n"
	noProgram = "node_modules/.bin/tool (its target is not kept: node_modules/tool/cli.js)"
)

// withPackages has an installed package, but no program and so no .bin.
func withPackages(t *testing.T, flow string) (b *boxTurn, npm string) {
	b, npm = newNpmTurn(t)
	b.run(shLent("0", npm+"left"), finishWith("f", ""))
	b.want("node_modules/left/util/index.js", "module.exports = 'left2'\n")
	if _, err := os.Lstat(filepath.Join(b.dir, "node_modules/.bin")); err == nil {
		t.Fatal(".bin is there before the first program")
	}
	b.flow = flow
	b.user.asked = nil
	return b, npm
}

// target returns where the link of the program points, or "".
func (b *boxTurn) target() string {
	link, _ := os.Readlink(filepath.Join(b.dir, program))
	return link
}

func (b *boxTurn) records() []store.FileChangeRow {
	b.t.Helper()
	rows, err := b.mem.ListFileChanges(context.Background(), b.res.SessionID)
	if err != nil {
		b.t.Fatal(err)
	}
	return rows
}

// undone takes the changes after the first ones back, as /undo does.
func (b *boxTurn) undone(first int) {
	b.t.Helper()
	rows := b.records()[first:]
	slices.Reverse(rows)
	todo, err := undo.Plan(b.dir, rows)
	if err != nil || len(todo) == 0 {
		b.t.Fatalf("%d of %d changes can be undone: %v", len(todo), len(rows), err)
	}
	for _, r := range todo {
		if err := undo.Undo(b.dir, r); err != nil {
			b.t.Fatalf("undo %s: %v", r.Path, err)
		}
	}
	for _, p := range []string{"node_modules/.bin", "node_modules/tool"} {
		if _, err := os.Lstat(filepath.Join(b.dir, p)); err == nil {
			b.t.Errorf("%s is still there after undo", p)
		}
	}
	b.want("node_modules/left/util/index.js", "module.exports = 'left2'\n")
	lacks(b.t, "package.json after undo", b.read("package.json"), "tool")
}

// The first package with a program brings node_modules/.bin, whose link points
// to the package next to it.
func TestTurnNpmFirstProgram(t *testing.T) {
	b, npm := withPackages(t, "try_first")
	before := len(b.records())
	b.run(shLent("1", npm+"tool"), sh("c", program), finishWith("f", program))
	// The registry of these tests is plain http, so its lock file asks.
	if qs := b.user.of(interaction.SensitiveWrite); len(qs) != 1 || !strings.HasPrefix(qs[0].Title, "keep package-lock.json: 1 package in it") {
		t.Errorf("asked %s", b.titles())
	}
	has(t, "the last question", b.question(0), "passed in the sandbox", "tool runs", "  1 package, 4 files, 1 program in node_modules\n")
	lacks(t, "the last question", b.question(0), "left out", "Among them")
	b.want(program, runs)
	if b.target() != "../tool/cli.js" {
		t.Errorf("the link points to %q", b.target())
	}
	b.undone(before)
}

// changeTool is an offline change, so the package needs a yes of its own.
var changeTool = sh("x", "echo '// x' >> node_modules/tool/i.js")

// Without the package there is no link to it, and the last check does not find
// the program either.
func TestTurnNpmNoToTheProgram(t *testing.T) {
	for _, users := range []bool{false, true} {
		t.Run(fmt.Sprintf("the user has the file: %v", users), func(t *testing.T) {
			b, npm := withPackages(t, "try_first")
			b.user.answer = func(q interaction.Question) interaction.Answer {
				if !strings.Contains(q.Title, "of the installed packages") {
					return interaction.Answer{Choice: interaction.ChoiceApprove}
				}
				if users {
					b.write("node_modules/tool/cli.js", "#!/usr/bin/env node\nconsole.log('of the user')\n", b.dir)
				}
				return interaction.Answer{Choice: interaction.ChoiceReject}
			}
			b.run(shLent("1", npm+"tool"), changeTool, sh("c", "sh "+program+" || node "+program), finishWith("f", "node "+program))
			q := b.question(0)
			if users {
				has(t, "the last question", q, "  1 file, 1 program in node_modules\n", "node_modules/tool (you did not approve it)")
				has(t, "what the link leads to", b.read(program), "of the user")
				return
			}
			has(t, "the last question", q, "Links to other packages in node_modules that are left out:\n  "+noProgram)
			lacks(t, "the last question", q, "Among them", "1 program", "passed in the sandbox")
			has(t, "the history", b.stored(), "These links were left out, because what they point to is not in the project: "+program)
			if _, err := os.Lstat(filepath.Join(b.dir, "node_modules/.bin")); err == nil {
				t.Error(".bin was made for nothing")
			}
			b.want("node_modules/tool/cli.js", "(none)")
		})
	}
}

// The user makes .bin while the question is open. Nothing is copied, the next
// question has the link as a change of its own, and it is kept.
func TestTurnNpmUserMakesBin(t *testing.T) {
	b, npm := withPackages(t, "try_first")
	yes := pick(interaction.ChoiceApprove, "")
	b.at(func(q interaction.Question) interaction.Answer {
		b.write("node_modules/.bin/mine", "mine\n", b.dir)
		return yes(q)
	}, yes)
	b.run(shLent("1", npm+"tool"), sh("c", program), finishWith("f", program))
	has(t, "the second question", b.question(1), "Nothing was copied: node_modules/.bin (you changed it in the project meanwhile)",
		"passed in the sandbox", "  1 package, 4 files, 1 program in node_modules\n")
	b.want(program, runs)
	b.want("node_modules/.bin/mine", "mine\n")
}

// The same with a plan, where one question decides at the end.
func TestTurnNpmProgramWithAPlan(t *testing.T) {
	for name, answer := range map[string]interaction.Answer{
		"all":              {Choice: interaction.ChoiceApprove},
		"only the program": {Choice: interaction.ChoiceKeepSome},
	} {
		t.Run(name, func(t *testing.T) {
			b, npm := withPackages(t, "plan_first")
			b.user.answer = func(q interaction.Question) interaction.Answer {
				if q.Kind != interaction.KeepFiles {
					return interaction.Answer{Choice: interaction.ChoiceApprove}
				}
				for i, o := range q.Options {
					if strings.HasPrefix(o, "Installed by ") {
						answer.Text = fmt.Sprint(i + 1)
					}
				}
				return answer
			}
			before := len(b.records())
			steps := []llm.Message{planCall([]string{"package.json", "package-lock.json"}, "npm"), shNeeds("1", npm+"tool", "network")}
			if name != "all" {
				steps = append(steps, changeTool)
			}
			b.run(steps...)
			qs := b.last()
			if len(qs) != 1 {
				t.Fatalf("%d questions at the end\n%s", len(qs), b.stored())
			}
			has(t, "the question", strings.Join(qs[0].Options, "\n")+"\n"+qs[0].Detail, "Installed by \""+npm+"tool\", which you approved: ", "1 program in node_modules")
			if name == "all" {
				has(t, "the question", qs[0].Detail, "  1 package, 4 files, 1 program in node_modules\n")
				b.want(program, runs)
				b.undone(before)
				return
			}
			has(t, "the question", strings.Join(qs[0].Options, "\n"), "Other parts of the installed packages: node_modules/tool, 3 files")
			has(t, "the note at the end", b.warnings(), "links to other packages that were left out:\n  "+noProgram)
			b.want(program, "(none)")
			if b.target() != "" {
				t.Error("a link to nothing was kept")
			}
		})
	}
}
