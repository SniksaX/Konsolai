package tools

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// ask prepares a command with network and returns what the user would see, or
// "error: " and the reason. files is nil when the model names none.
func (d *drafts) ask(cmd string, files []string) string {
	d.t.Helper()
	args := m{"cmd": cmd, "needs": "network"}
	if files != nil {
		args["files"] = files
	}
	x, _ := d.reg.Get("run_shell")
	raw, _ := json.Marshal(args)
	a, err := x.Prepare(string(raw))
	if err != nil {
		return "error: " + err.Error()
	}
	l := a.(*shellAction).Lending()
	out := a.(*shellAction).ask + "\n"
	for _, f := range l.Files {
		out += fmt.Sprintf("get %s hidden=%v scripts=%s\n%s", f.Path, f.Hidden, f.Scripts, f.Diff)
	}
	return out + "unseen " + strings.Join(l.Unseen, " ") + "\ndownloads " + strings.Join(l.Downloads, " ") + "\n"
}

// TestNamesOfLentFiles: what the model can write in "files", and what it means.
func TestNamesOfLentFiles(t *testing.T) {
	d := newDrafts(t, false, map[string]string{"package.json": "{}\n", "same.txt": "same\n", "old/a.txt": "a\n", "old/b.txt": "b\n"})
	d.sh(`echo '{"a":1}' > package.json; mkdir -p src/deep; echo 1 > src/one.txt; echo 2 > src/deep/two.txt; echo n > srcnot.txt; rm -r old`)
	all := "unseen old package.json src/deep/two.txt src/one.txt srcnot.txt"
	for _, tc := range []struct {
		name  string
		files []string
		want  []string
	}{
		{"one file", []string{"package.json"}, []string{"get package.json", "unseen old src/deep/two.txt src/one.txt srcnot.txt", `+{"a":1}`}},
		{"unclean", []string{" ./src/../package.json "}, []string{"get package.json"}},
		{"absolute", []string{filepath.Join(d.dir, "package.json")}, []string{"get package.json"}},
		{"twice", []string{"package.json", "package.json", "./package.json"}, []string{"It also gets this file as"}},
		{"folder", []string{"src"}, []string{"get src/deep/two.txt", "get src/one.txt", "unseen old package.json srcnot.txt", "these 2 files"}},
		{"folder with a slash", []string{"src/"}, []string{"get src/one.txt"}},
		{"everything", []string{"."}, []string{"these 5 files", "get old", "deleted folder", "unseen \n"}},
		{"a file of a deleted folder", []string{"old/a.txt"}, []string{"get old "}},
		{"nothing", []string{}, []string{all, "!It also gets"}},
		{"empty names", []string{"", " "}, []string{all}},
		{"no change", []string{"same.txt"}, []string{all, "!It also gets"}},
		{"typo", []string{"pakage.json"}, []string{"error: ", "pakage.json does not exist, neither in the sandbox nor in the project"}},
		{"one good and one typo", []string{"package.json", "pakage.json"}, []string{"error: "}},
		{"outside", []string{"../x"}, []string{"error: ", "can only name files of the project"}},
		{"outside, absolute", []string{"/etc/passwd"}, []string{"error: ", "can only name files of the project"}},
		{"no names", nil, []string{"error: ", "could need or overwrite old, package.json, src/deep/two.txt, src/one.txt, srcnot.txt. Nothing ran"}},
		{"control characters", []string{"a\n\x1b[2Jb"}, []string{"error: ", "!\x1b", "!a\n"}},
	} {
		d.has(tc.name, d.ask("node build.js", tc.files), tc.want...)
	}
	// Even a model that says "none" cannot hide what the package manager reads.
	d.has("npm without names", d.ask("npm install left", []string{}), "error: ", "could need or overwrite package.json")
	d.has("npm with another name", d.ask("npm install left", []string{"src"}), "error: ", "package.json")
	d.has("a named file", d.ask("curl -T src/one.txt x.test", []string{}), "error: ", "src/one.txt")
	d.has("written over", d.ask("curl -o srcnot.txt x.test", []string{}), "error: ", "srcnot.txt")
}

// TestNewLockFile: the lock file of the command's own package manager can be
// named before it exists, and the question says that it will be written.
func TestNewLockFile(t *testing.T) {
	d := newDrafts(t, false, map[string]string{"web/package.json": "{}\n"})
	d.sh("echo '{}' > package.json")
	const refused = "does not exist, neither in the sandbox nor in the project"
	d.has("bun", d.ask("bun add express", []string{"package.json", "bun.lock", "./bun.lock"}), "get package.json", "It will write bun.lock, which does not exist yet.", "!error")
	d.has("npm", d.ask("npm install express 2>&1 | tail -5", []string{"package.json", "package-lock.json"}), "It will write package-lock.json, which does not exist yet.")
	d.has("two", d.ask("bun install", []string{"package.json", "bun.lock", "bun.lockb"}), "It will write bun.lock, bun.lockb, which do not exist yet.")
	d.has("not named", d.ask("bun add express", []string{"package.json"}), "!It will write")
	for name, tc := range map[string]struct{ cmd, file string }{
		"of another one": {"bun add express", "package-lock.json"}, "other file": {"bun add express", "bunfig.toml"}, "other folder": {"bun add express", "web/bun.lock"},
		"no package manager": {"node x.js", "bun.lock"}, "only reads it": {"npm ci", "package-lock.json"}, "outside": {"bun add express", "../bun.lock"},
	} {
		d.has(name, d.ask(tc.cmd, []string{"package.json", tc.file}), "error: ", "!It will write")
	}
	d.has("typo", d.ask("bun add express", []string{"bun.lok"}), "error: ", refused)

	x, _ := d.reg.Get("run_shell")
	a, err := x.Prepare(`{"cmd":"bun add express","needs":"network","files":["package.json","web/bun.lock"],"cwd":"web"}`)
	if err != nil {
		t.Fatal(err)
	}
	const said = "It will write web/bun.lock, which does not exist yet."
	if s := a.(*shellAction); !strings.Contains(s.ask, said) || !slices.Contains(s.Access().Notes, said) {
		t.Errorf("in a folder: %q %q", s.ask, s.Access().Notes)
	}
	d.sh("echo '{ }' > bun.lock")
	d.has("it waits now", d.ask("bun add express", []string{"package.json", "bun.lock"}), "get bun.lock", "!It will write")
}

// TestEnvFilesInTheQuestion: the user reads what the command finds where the
// project keeps its keys.
func TestEnvFilesInTheQuestion(t *testing.T) {
	d := newDrafts(t, false, map[string]string{"package.json": "{}\n", ".env": "K=FAKE\n", ".env.example": "K=\n", ".npmrc": "registry=x\n"})
	const reads, none = "It can read .env.", "It cannot read .env: it finds an empty file there."
	for _, cmd := range []string{"npm install left", "npm ci 2>&1 | tail -5", "python3 -m pip install -r r.txt"} {
		d.has(cmd, d.ask(cmd, []string{}), none, "!can read")
	}
	for _, cmd := range []string{"node build.js", "npm install left && node x.js", "npx vite build", "curl x.test"} {
		d.has(cmd, d.ask(cmd, []string{}), reads, "!cannot read")
	}
	// The turn's own version is not given to an install either.
	d.sh("echo K=NEW > .env; mkdir a b c d; for x in a b c d; do echo K=NEW > $x/.env; done; echo '{ }' > package.json")
	d.has("named for an install", d.ask("npm install left", []string{"package.json", ".env"}), none, "get package.json", "!get .env", "unseen .env a/.env")
	d.has("named for a script", d.ask("node build.js", []string{".env", "a", "b", "c", "d"}), "get .env", "It can read .env, a/.env, b/.env, c/.env and 1 more.")

	d = newDrafts(t, false, map[string]string{".env": "K=FAKE\n", "web/.env.local": "K=FAKE\n"})
	d.has("two", d.ask("npm install left", []string{}), "It cannot read .env, web/.env.local: it finds empty files there.")
	d = newDrafts(t, false, map[string]string{".env.example": "K=\n"})
	d.has("without one", d.ask("npm install left", []string{})+d.ask("node x.js", []string{}), "! read ")
}

// TestLentFilesOneQuestionCanShow: more than the user can read is refused, and
// what a command with network wrote is only named when it is long.
func TestLentFilesOneQuestionCanShow(t *testing.T) {
	d := newDrafts(t, false, map[string]string{"a.txt": "a\n"})
	d.sh("mkdir many; for i in $(seq 51); do echo $i > many/$i; done; seq 60000 > big.txt; seq 401 > long.txt; printf 'a\\0b' > bin; ln -s a.txt link")
	d.has("many", d.ask("node x.js", []string{"many"}), "error: ", "stands for 51 waiting files", "at most 50")
	d.has("big", d.ask("node x.js", []string{"big.txt"}), "error: ")
	d.has("long", d.ask("node x.js", []string{"long.txt"}), "get long.txt hidden=false", "+401")
	d.has("binary", d.ask("node x.js", []string{"bin"}), "error: ", "the command cannot get bin")
	d.has("link", d.ask("node x.js", []string{"link"}), "error: ", "the command cannot get link: a link cannot be given")

	run := d.call("run_shell", m{"cmd": "seq 401 > lock.txt; seq 10 > short.txt", "needs": "network", "files": []string{}})
	d.has("network run", run, "!error")
	d.has("written online", d.ask("node x.js", []string{"lock.txt", "short.txt"}), "get lock.txt hidden=true", "get short.txt hidden=false")
	d.has("downloads", d.ask("node x.js", []string{"short.txt"}), "downloads lock.txt\n", "unseen big.txt bin link long.txt")
	d.sh("echo x >> lock.txt")
	d.has("written online, then changed inside", d.ask("node x.js", []string{"lock.txt"}), "get lock.txt hidden=false", "+x")
}

// TestLentRunAndResult: the command gets exactly the named files, and what it
// writes joins the waiting files. The project stays as it was.
func TestLentRunAndResult(t *testing.T) {
	d := newDrafts(t, false, map[string]string{"a.txt": "a\n", "b.txt": "b\n"})
	d.sh("echo A > a.txt; echo B > b.txt")
	net := func(cmd string, files ...string) string {
		return d.call("run_shell", m{"cmd": cmd, "needs": "network", "files": files})
	}
	d.has("run", net("cat a.txt; ls; echo more >> a.txt; echo n > new.txt", "a.txt"), "A\n", "!B", "!error")
	d.has("after", d.sh("cat a.txt b.txt new.txt"), "A\nmore\nB\nn\n")
	d.has("over an unseen file", net("f=b; echo C | tee $f.txt; echo lost > other.txt", "a.txt"), "error: ", "b.txt", `name them in "files"`)
	d.has("after a conflict", d.sh("cat b.txt; ls"), "B\n", "!other.txt")
	d.has("a lent file is removed", net("rm new.txt a.txt", "a.txt", "new.txt"), "!error")
	d.has("after a removal", d.sh("ls"), "b.txt", "!a.txt", "!new.txt")
	for name, want := range map[string]string{"a.txt": "a\n", "b.txt": "b\n"} {
		if got, _ := os.ReadFile(filepath.Join(d.dir, name)); string(got) != want {
			t.Errorf("the project's %s is %q", name, got)
		}
	}
}

// TestLentAccessKey: a yes for one choice of files is none for another.
func TestLentAccessKey(t *testing.T) {
	d := newDrafts(t, false, map[string]string{"a.txt": "a\n"})
	d.sh("echo A > a.txt; echo B > b.txt")
	key := func(files ...string) string {
		x, _ := d.reg.Get("run_shell")
		raw, _ := json.Marshal(m{"cmd": "true", "needs": "network", "files": files})
		a, err := x.Prepare(string(raw))
		if err != nil {
			t.Fatal(err)
		}
		return a.(*shellAction).AccessKey()
	}
	seen := map[string]bool{key(): true, key("a.txt"): true, key("b.txt"): true, key("a.txt", "b.txt"): true}
	if len(seen) != 4 || key("a.txt") != key("./a.txt") {
		t.Errorf("keys: %v", seen)
	}
	before := key("a.txt")
	d.sh("echo AA > a.txt")
	if key("a.txt") == before {
		t.Error("another version has the same key")
	}
}

// TestLentTextOnTheTerminal: a lent file cannot steer the terminal that shows
// its diff.
func TestLentTextOnTheTerminal(t *testing.T) {
	d := newDrafts(t, false, map[string]string{"a.txt": "a\n"})
	const evil = `printf 'x\033[2J\033[1A\r+ok\342\200\256\n' > `
	d.sh(evil + "a.txt")
	d.has("written by the model", d.ask("node x.js", []string{"a.txt"}), "error: ", "it has invisible characters", "!\x1b")
	d.has("network run", d.call("run_shell", m{"cmd": evil + "b.txt", "needs": "network", "files": []string{}}), "!error")
	d.has("written online", d.ask("node x.js", []string{"b.txt"}), "get b.txt hidden=false", "U+001B", "U+202E", "!\x1b", "!\r", "!\u202e")
}

// TestOwnServerOnLocalhost: one command can start a server, call it and stop it
// without network, and a server that does not answer is no reason to ask for one.
func TestOwnServerOnLocalhost(t *testing.T) {
	for _, tool := range []string{"python3", "curl"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(err)
		}
	}
	d := newDrafts(t, false, map[string]string{"a.txt": "served\n"})
	d.has("own server", d.sh("python3 -m http.server 8123 >/dev/null 2>&1 & for i in 1 2 3 4 5 6 7 8 9 10; do sleep 0.3; curl -s localhost:8123/a.txt && break; done; kill %1"), "served", "!error")
	d.has("no answer", d.sh("sleep 1 & curl -sS localhost:8124"), "Read the server's output", "!"+OfflineNote)
}

// After a build, a network command of the package manager needs the manifests
// that wait in the build output. The refusal names them, and exactly those names
// are enough: the whole folder is too much for one question.
func TestRefusalNamesWhatToPass(t *testing.T) {
	d := newDrafts(t, false, map[string]string{"a.txt": "a\n"})
	d.sh(`echo '{"name":"shop"}' > package.json; echo '{}' > package-lock.json; mkdir -p .next/types; echo '{}' > .next/package.json; echo '{}' > .next/types/package.json; for i in $(seq 60); do echo $i > .next/$i.js; done`)
	first := d.ask("npm audit", nil)
	d.has("without names", first, "error: ", ".next/package.json, .next/types/package.json, package-lock.json, package.json.", "exactly as they are named here", "at most 50 files")
	d.has("some names", d.ask("npm audit", []string{"package.json", "package-lock.json"}), "error: ", "overwrite .next/package.json, .next/types/package.json.", "next to what you named already")
	d.has("the folder", d.ask("npm audit", []string{"package.json", "package-lock.json", ".next"}), "error: ", "stands for 64 waiting files")
	d.has("the names", d.ask("npm audit", []string{"package.json", "package-lock.json", ".next/package.json", ".next/types/package.json"}), "get .next/package.json", "get package.json", "unseen .next/1.js")
}
