package safety

import (
	"path"
	"slices"
	"strings"
	"testing"
)

func TestNeededDraft(t *testing.T) {
	pkg := []Draft{{Path: "web/package.json"}}
	src := []Draft{{Path: "src/a.go"}}
	got := []Draft{{Path: "data.json", Fetched: true}}
	for _, c := range []struct {
		cmd, dir string
		drafts   []Draft
		// plain and strict are the answers.
		plain, strict string
	}{
		{"npm install left-pad", "", pkg, "web/package.json", "web/package.json"},
		{"npm --prefix web ci", "", pkg, "web/package.json", "web/package.json"},
		{"yarn", "web", pkg, "web/package.json", "web/package.json"},
		{"npm install", "", src, "", ""},
		// Every command of a package manager needs its manifests and what is
		// installed, or it leaves a mix.
		{"npm uninstall x", "", pkg, "web/package.json", "web/package.json"},
		{"npm prune", "", pkg, "web/package.json", "web/package.json"},
		{"npm --loglevel view install", "", pkg, "web/package.json", "web/package.json"},
		{"npm run e2e", "", pkg, "web/package.json", "web/package.json"},
		{"npm view x", "", pkg, "", ""},
		{"npm --version", "", pkg, "", ""},
		{"go version", "", []Draft{{Path: "go.mod"}}, "", ""},
		{"go list -m all", "", []Draft{{Path: "go.mod"}}, "go.mod", "go.mod"},
		{"bun remove x", "", []Draft{{Path: "node_modules"}}, "node_modules", "node_modules"},
		{".venv/bin/pip install x", "", []Draft{{Path: ".venv/lib/python3/site-packages/x.py"}}, ".venv/lib/python3/site-packages/x.py", ".venv/lib/python3/site-packages/x.py"},
		{"go get x", "", []Draft{{Path: "vendor/modules.txt"}}, "vendor/modules.txt", "vendor/modules.txt"},
		{"npm install", "", []Draft{{Path: "vendor/x/package.json"}}, "", ""},
		{"npm view react version", "", src, "", ""},
		{"npm run e2e", "", src, "", "src/a.go"},
		{"go get example.com/x", "", src, "", ""},
		{"go mod tidy", "", src, "src/a.go", "src/a.go"},
		{"go mod download", "", src, "", ""},
		{"go get example.com/x", "", []Draft{{Path: "go.sum"}}, "go.sum", "go.sum"},
		{"go test ./...", "", src, "src/a.go", "src/a.go"},
		{"go test ./src", "", src, "src/a.go", "src/a.go"},
		{"go test ./cmd/...", "", src, "", "src/a.go"},
		{"python3 -m pip install -r reqs.txt", "", []Draft{{Path: "reqs.txt"}}, "reqs.txt", "reqs.txt"},
		{"pip install -rreqs.txt", "", []Draft{{Path: "reqs.txt"}}, "reqs.txt", "reqs.txt"},
		{"pip install -e .", "", src, "src/a.go", "src/a.go"},
		{"pip install requests", "", src, "", ""},
		{"curl -s https://example.test/src/a.go", "", src, "", ""},
		{"curl -d @src/a.go https://example.test", "", src, "src/a.go", "src/a.go"},
		{"curl https://example.test > src/a.go", "", src, "src/a.go", "src/a.go"},
		{"curl https://example.test >src/a.go", "", src, "src/a.go", "src/a.go"},
		{"curl -o src/a.go https://example.test", "", src, "src/a.go", "src/a.go"},
		{"curl -o a.go https://example.test", "src", src, "src/a.go", "src/a.go"},
		{"curl https://example.test | jq .", "", src, "", ""},
		{"curl https://example.test | jq . src/a.go", "", src, "src/a.go", "src/a.go"},
		{"curl https://example.test | jq .name", "", src, "", ""},
		// A second download replaces the first, but cannot read it.
		{"curl -o data.json https://example.test", "", got, "", ""},
		{"wget --output-document=data.json https://example.test", "", got, "", ""},
		{"curl https://example.test > data.json", "", got, "", ""},
		{"curl https://example.test > data.json 2>&1", "", got, "", ""},
		{"curl https://example.test >> data.json", "", got, "data.json", "data.json"},
		{"curl -d @data.json https://example.test", "", got, "data.json", "data.json"},
		{"curl -T data.json https://example.test", "", got, "data.json", "data.json"},
		{"./src/a.go", "", src, "src/a.go", "src/a.go"},
		{"bash setup.sh", "", src, "", "src/a.go"},
		{"cat src/*.go | curl -T - https://example.test", "", src, "src/a.go", "src/a.go"},
		{"cat s* | curl -T - https://example.test", "", src, "src/a.go", "src/a.go"},
		{"cat t* | curl -T - https://example.test", "", src, "", ""},
		{"FOO=1 curl $URL", "", src, "", "src/a.go"},
		{"curl https://example.test/$(cat id)", "", src, "", "src/a.go"},
		{"mkdir -p out && curl -o out/x https://example.test", "", src, "", ""},
		{"curl -T /work/app/src/a.go https://example.test", "", src, "src/a.go", "src/a.go"},
		{"curl -T /work/app/src/*.go https://example.test", "", src, "src/a.go", "src/a.go"},
		{"curl -T /work/other/a.go https://example.test", "", src, "", ""},
		{"curl -o src/a.go https://example.test", "../../tmp/scratch", src, "", ""},
		{"curl -T ../web/package.json https://example.test", "src", pkg, "web/package.json", "web/package.json"},
		{"make deploy", "", nil, "", ""},
	} {
		if d := NeededDraft(c.cmd, "/work/app", path.Join("/work/app", c.dir), c.drafts, false); d != c.plain {
			t.Errorf("%q: %q, want %q", c.cmd, d, c.plain)
		}
		if d := NeededDraft(c.cmd, "/work/app", path.Join("/work/app", c.dir), c.drafts, true); d != c.strict {
			t.Errorf("strict %q: %q, want %q", c.cmd, d, c.strict)
		}
	}
}

func TestToolCache(t *testing.T) {
	for rel, want := range map[string]string{
		"node_modules/.cache/pack/0.pack": "node_modules/.cache", "web/node_modules/.vite/deps/a.js": "web/node_modules/.vite",
		".venv/lib/site-packages/a/__pycache__/b.pyc": ".venv/lib/site-packages/a/__pycache__",
		"node_modules/.vitest-cache/x":                "node_modules/.vitest-cache",
		"node_modules/.cache":                         "", "node_modules/a/i.js": "", ".cache/x": "", "node_modules/.bin/tsc": "",
		// The caches of Python count anywhere, those of the other tools do not.
		"src/__pycache__/a.pyc": "src/__pycache__", "__pycache__/a.pyc": "__pycache__", ".pytest_cache/v/x": ".pytest_cache",
		"a/.mypy_cache/3.12/x.json": "a/.mypy_cache", ".ruff_cache/0/x": ".ruff_cache", ".venv/.ruff_cache/x": ".venv/.ruff_cache",
		"__pycache__": "", "src/pycache/a.pyc": "", "my__pycache__/a": "", "src/.vite/x": "", ".pytest_cache_old/x": "",
	} {
		if got := ToolCache(rel); got != want {
			t.Errorf("%s: %q, want %q", rel, got, want)
		}
	}
	drafts := []Draft{{Path: "node_modules/.cache/x", Cache: true}}
	if got := NeededDraft("npm install", "/w", "/w", drafts, false); got != "" {
		t.Errorf("an install needs no cache: %s", got)
	}
	if got := NeededDraft("tar c node_modules", "/w", "/w", drafts, false); got == "" {
		t.Error("a command that names the folder reads the cache too")
	}
}

func TestBuildFolders(t *testing.T) {
	for rel, want := range map[string]string{
		"client/dist/assets/a.js": "client/dist", "dist/a.js": "dist", "build/out/a.js": "build build/out",
		".next/x": ".next", "web/.nuxt/x": "web/.nuxt", ".svelte-kit/x": ".svelte-kit", "coverage/lcov.info": "coverage",
		"dist": "", "src/a.js": "", "distance/a.js": "", "node_modules/a/dist/i.js": "", "builds/a": "",
	} {
		if got := strings.Join(BuildFolders(rel), " "); got != want {
			t.Errorf("%s: %q, want %q", rel, got, want)
		}
	}
	for rel, want := range map[string]bool{
		"coverage/lcov.info": true, "coverage/clover.xml": true, "coverage/coverage-final.json": true, "coverage/index.html": true, "coverage/.last_run.json": true,
		"coverage/coverage.go": false, "coverage/main.py": false, "coverage/data.json": false,
	} {
		if got := CoverageReport(rel); got != want {
			t.Errorf("%s is a report: %v, want %v", rel, got, want)
		}
	}
}

func TestNeededDrafts(t *testing.T) {
	drafts := []Draft{{Path: "node_modules/a/i.js"}, {Path: "node_modules/a/package.json"}, {Path: "node_modules/b"}, {Path: "package.json"}, {Path: "web/node_modules/c/x"}, {Path: "z.txt"}}
	got := NeededDrafts("npm install", "/w", "/w", drafts, false, 10)
	if want := []string{"node_modules", "package.json", "web/node_modules"}; !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
	// The packages come along, the cache of a build does not.
	got = NeededDrafts("rm -rf node_modules && npm install", "/w", "/w", []Draft{{Path: "node_modules/.cache/a", Cache: true}, {Path: "node_modules/.cache/b", Cache: true}}, false, 10)
	if want := []string{"node_modules/.cache"}; !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
}
