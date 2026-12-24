package safety

import "testing"

func TestIsCheck(t *testing.T) {
	for cmd, want := range map[string]bool{
		"go test ./...": true, "go vet ./... && go build ./...": true, "npm test": true, "pytest -q | tail -5": true, "make check 2>&1 | grep FAIL": true,
		"python3 app.py": true, "./run.sh": true, "exit 3": true, "touch x && go test ./...": true, "FOO=1 cargo test": true,
		"ls": false, "cat a.txt": false, "echo tests passed": false, "git status": false, "git commit -m x": false, "sed -i s/a/b/ a.txt": false,
		"echo ok > result.txt": false, "mkdir -p out && touch out/x": false, "npm install": false, "curl -o x https://example.test": false,
		"npm ci && npm test": true, "go mod download; go test ./...": true, "npm ci && echo done": false,
		"python3 -m venv .venv && .venv/bin/pip install -r requirements.txt": false, "npm init -y && npm install x": false,
		"python3 -m venv .venv && .venv/bin/pip install pytest && .venv/bin/pytest": true,
		"python3 -m venv .venv": false, "go mod init example.org/x": false, "python3 -m venvs": true,
		// What comes after a check does not undo it.
		"npm test && npm audit": true, "go test ./... && go install ./cmd/app": true, "python3 app.py & sleep 1; curl -s localhost:8000/health": true,
		"docker ps": false, "true": false, "": false,
	} {
		if got := IsCheck(cmd); got != want {
			t.Errorf("%q: %v, want %v", cmd, got, want)
		}
	}
}

func TestWritesGit(t *testing.T) {
	for cmd, want := range map[string]bool{
		"git status": false, "git diff | head": false, "git log --oneline": false, "ls; git show HEAD": false, "echo git commit": false,
		"git commit -m x": true, "git add . && git commit -m x": true, "make && git commit -m x | cat": true, "git checkout -b x": true,
		"git stash": true, "git push": true, "git branch new": true,
	} {
		if got := WritesGit(cmd); got != want {
			t.Errorf("%q: %v, want %v", cmd, got, want)
		}
	}
}
