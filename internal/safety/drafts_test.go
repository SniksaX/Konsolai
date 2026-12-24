package safety

import (
	"path"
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
