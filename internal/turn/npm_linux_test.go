package turn

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha512"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/interaction"
)

// newRegistry serves packages to the real npm. The keys are name@version, the
// values their files besides package.json.
func newRegistry(t *testing.T, packages map[string]map[string]string) string {
	t.Helper()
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
		add("package.json", fmt.Sprintf(`{"name":%q,"version":%q,"main":"i.js"}`, name, version))
		for name, text := range files {
			add(name, text)
		}
		_, _ = w.Close(), z.Close()
		packed[id] = out.Bytes()
	}
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name, file, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
		if data, ok := packed[strings.TrimSuffix(file, ".tgz")]; ok {
			_, _ = w.Write(data)
			return
		}
		versions, last := map[string]any{}, ""
		for id, data := range packed {
			if n, version, _ := strings.Cut(id, "@"); n == name {
				sum := sha512.Sum512(data)
				versions[version], last = map[string]any{"name": name, "version": version, "main": "i.js",
					"dist": map[string]string{"tarball": server.URL + "/" + name + "/" + id + ".tgz", "integrity": "sha512-" + base64.StdEncoding.EncodeToString(sum[:])}}, max(last, version)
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
// it, the question says so, and the cache stays.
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
	b.want("node_modules/.cache/p/0.pack", "\x01\x00\x02")
	has(t, "the last question", b.question(0), "passed in the sandbox")
}
