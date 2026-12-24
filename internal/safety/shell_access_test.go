package safety

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHostCheck(t *testing.T) {
	for cmd, want := range map[string]string{
		"ps aux":                              "ps",
		"ps -ef | grep nginx":                 "ps grep",
		"ps aux | awk '{print $2, $11}'":      "ps awk",
		"ss -ltnp | grep ':8080' | head -n 5": "ss grep head",
		"systemctl status nginx --no-pager":   "systemctl",
		"/usr/bin/df -h":                      "df",
		"journalctl -u nginx -n 50":           "journalctl",
		"ps aux | sort -rk 3 | head -5":       "ps sort head",
		"pacman -Qi bash":                     "pacman",
		// Each of these reads a file, runs something else or leaves the list.
		"ps aux | grep x ~/.netrc":        "",
		"ps aux | cat":                    "",
		"ps aux | head -c 100 notes.txt":  "",
		"ps aux | sort notes.txt":         "",
		"ps aux > out":                    "",
		"ps aux && cat a.go":              "",
		"cat a.go":                        "",
		"grep x":                          "",
		"systemctl restart nginx":         "",
		"systemctl status nginx; rm a":    "",
		"/opt/u/bin/ps aux":               "",
		"./ps aux":                        "",
		"PATH=. ps aux":                   "",
		"ps aux | awk '{print > \"x\"}'":  "",
		"ps aux | awk '{print | \"sh\"}'": "",
		"ps aux | awk 'BEGIN{getline<a}'": "",
		"ps aux | grep -f notes.txt":      "",
		"ps aux | grep -r x":              "",
		"docker ps":                       "",
		"yay -Q":                          "",
		"ps -p $PPID":                     "",
		"ps -p \"$PPID\"":                 "",
		"ps -C *":                         "",
		"ps $(id)":                        "",
		"ps aux | sed -n 1,5p":            "",
		"if ps aux; then ps aux; fi":      "",
		// ps prints the variables of other processes for these.
		"ps auxe":       "",
		"ps e -p 1":     "",
		"ps -o environ": "",
	} {
		got, ok := HostCheck(cmd)
		if ok != (want != "") || ok && strings.Join(got, " ") != want {
			t.Errorf("%s: %v %v, want %q", cmd, got, ok, want)
		}
	}
}

func TestPlainGit(t *testing.T) {
	for cmd, want := range map[string]string{
		"git add -A": `[["add" "-A"]]`,
		"git add a.go && git commit -m 'one two'":             `[["add" "a.go"] ["commit" "-m" "one two"]]`,
		"git add -A\ngit commit -m \"a \\\"b\\\" && c; d\"\n": `[["add" "-A"] ["commit" "-m" "a \"b\" && c; d"]]`,
		"git commit -m 'a\nb'":                                `[["commit" "-m" "a\nb"]]`,
		`git add with\ space`:                                 `[["add" "with space"]]`,
		"git reset --hard HEAD~1":                             `[["reset" "--hard" "HEAD~1"]]`,
		"git commit --message=x --author='A <a@b>'":           `[["commit" "--message=x" "--author=A <a@b>"]]`,
		"git commit -m ''":                                    `[["commit" "-m" ""]]`,
		// The shell does something here.
		"git add *.go": "", "git add $X": "", "git commit -m \"$(date)\"": "", "git commit -m \"`id`\"": "", "git add a > b": "",
		"git add a | cat": "", "git add a & rm b": "", "git add a || rm b": "", "git add a && make": "", "make && git add a": "",
		"GIT_DIR=x git add a": "", "git": "", "": "", "git add 'a": "", "git add \"a": "", "git add {a,b}": "", "git add ~/x": "",
		"/tmp/git add a": "", "(git add a)": "", "! git add a": "", "git add a # note": "", "git add a\\": "", "git add a &&& x": "",
	} {
		got, ok := PlainGit(cmd)
		text := ""
		if ok {
			text = fmt.Sprintf("%q", got)
		}
		if text != want {
			t.Errorf("%q: %s, want %s", cmd, text, want)
		}
	}
}

func TestNeedsNetworkAndHost(t *testing.T) {
	for cmd, want := range map[string]bool{
		"npm install": true, "npm ci && npm test": true, "npm test": false, "npm run build": false, "yarn": true, "yarn test": false,
		"python3 -m pip install x": true, "python3 a.py": false, "go get x@v1": true, "go build ./...": false, "go test ./...": false,
		"curl -s localhost:8080": true, "echo curl": false, "FOO=1 npm install": true, "pip list": false, "cargo build": false, "cargo add x": true,
		"npm --prefix web install": true, "npm -w add test": false, "pnpm -w add x": true, "pnpm -C web add x": true, "yarn --cwd web": true, "python3 -m pip": false, "npm": false, "A=1": false,
	} {
		if got := NeedsNetwork(cmd); got != want {
			t.Errorf("%s: %v", cmd, got)
		}
	}
	for cmd, want := range map[string]string{"docker compose up -d": "docker", "gh pr list": "gh", "make && ssh h": "ssh", "echo docker": "", "go test": ""} {
		if got := NeedsHost(cmd); got != want {
			t.Errorf("%s: %q", cmd, got)
		}
	}
}

func TestOutsidePath(t *testing.T) {
	home := t.TempDir()
	home, _ = filepath.EvalSymlinks(home)
	t.Setenv("HOME", home)
	project := filepath.Join(home, "p")
	for _, d := range []string{"p/sub", "other"} {
		if err := os.MkdirAll(filepath.Join(home, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(home, "notes.txt"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	saved := boxFolders
	boxFolders = []string{"/usr", "/etc", "/dev"} // the test's home is below /tmp
	defer func() { boxFolders = saved }()
	g, err := New(project)
	if err != nil {
		t.Fatal(err)
	}
	for cmd, want := range map[string]string{
		"cat ~/notes.txt": "notes.txt", "cat $HOME/notes.txt": "notes.txt", "cat '" + home + "/notes.txt'": "notes.txt", "ls ..": ".", "ls ~": ".",
		"cp a.go ../other/": "other", "tool --out=" + home + "/other/new": "other/new", "X=" + home + "/other make": "other", "echo x >" + home + "/other/x": "other/x",
		"echo x 2>>../other/log": "other/log", "ls " + home + "/*.txt": ".",
		"cat a.go sub/b.go": "", "ls sub/..": "", "cat /etc/os-release /usr/bin/env": "", "grep -r /api/v1 .": "", "sed s/a/b/ a.go": "",
		"echo x > /dev/null": "", "curl https://x/y": "", "cat " + project + "/a.go": "", "grep '~/x' a": "", "echo a/../b": "", "awk '/x/ {print}' a": "",
	} {
		if want != "" {
			want = filepath.Join(home, want)
		}
		if got := g.OutsidePath(cmd, project); got != want {
			t.Errorf("%s: %q, want %q", cmd, got, want)
		}
	}
	if got := g.OutsidePath("cat ../a.go", filepath.Join(project, "sub")); got != "" {
		t.Errorf("a parent inside the project: %q", got)
	}
}
