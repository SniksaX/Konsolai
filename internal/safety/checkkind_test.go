package safety

import "testing"

// Only a test, a build, a type check or a linter counts as a check by itself.
func TestCheckKind(t *testing.T) {
	known := []string{
		"npm test", "npm run build", "npm run test:unit", "pnpm lint", "yarn build", "bun test", "npx tsc --noEmit", "npx vitest run", "npx eslint .", "npx --yes next build",
		"go test ./...", "go -C api test ./...", "go vet ./...", "go build ./...", "cargo clippy", "make", "make check", "gradle test", "mvn verify", "cmake --build out",
		"pytest -q", "python3 -m pytest", "python3 -m unittest", "python3 -m mypy .", "python manage.py test", "uv run pytest", "poetry run mypy .", "ruff check .",
		"sh test.sh", "./scripts/check.sh", "node test.js", "node --test", "node --check a.js", "bash -n run.sh", "gofmt -l .", "sh smoke.sh",
		"cd web && npm ci && npm run build", "npm run build 2>&1 | tail -20", "bash -c 'npm test'",
	}
	for _, cmd := range known {
		if c := ReadCheck(cmd); !c.Runs || !c.Known || c.Inline {
			t.Errorf("%q: %+v, want a check", cmd, c)
		}
	}
	for _, cmd := range []string{"python3 app.py", "node server.js", "sh run.sh", "npm start", "npm run dev", "go run .", "make install", "./run.sh", "gofmt -w ."} {
		if c := ReadCheck(cmd); c.Known || c.Inline {
			t.Errorf("%q: %+v, want one that counts only by name", cmd, c)
		}
	}
	for _, cmd := range []string{"node -e 'require(\"./a\")'", "node --eval='1'", "python3 -c 'import a'", "ruby -e 1", "php -r 'x();'", "perl -e 1", "deno eval 1", "python3 - <<'E'\nimport a\nE", "npx tsx -e 1", "bash -c 'node -e 1'"} {
		if c := ReadCheck(cmd); c.Known || !c.Inline {
			t.Errorf("%q: %+v, want inline code", cmd, c)
		}
	}
	if c := ReadCheck("node -e 1 && npm test"); !c.Known || c.Inline {
		t.Errorf("a chain with a test: %+v", c)
	}
}

func TestTestLeftover(t *testing.T) {
	for _, tc := range []struct {
		rel, cmd string
		want     bool
	}{
		{"server.log", "", true}, {"tmp/app.pid", "", true}, {"nohup.out", "", true}, {"cookies.txt", "", true}, {".cookies", "", true}, {"cookie.jar", "", true}, {"cookies.ts", "", false},
		{"notes.txt", "echo a > notes.txt", false}, {"changelog", "", false}, {"src/log.ts", "", false},
		{"answer.json", "curl -s localhost:3000/api > answer.json", true}, {"answer.json", "curl -s localhost:3000/api -o answer.json", true}, {"jar", "curl -sc jar localhost", true},
		{"page.html", "wget -qO page.html localhost", true}, {"out.txt", "npm run build > out.txt 2>&1", true}, {"out.txt", "npm test &> out.txt", true}, {"data.json", "node make-data.js > data.json", false},
		{"answer.json", "curl -s localhost | jq . ; echo 1 > answer.json", false},
	} {
		if got := TestLeftover(tc.rel, tc.cmd); got != tc.want {
			t.Errorf("%s by %q: %v", tc.rel, tc.cmd, got)
		}
	}
}
