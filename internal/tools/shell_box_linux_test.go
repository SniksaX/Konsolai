package tools

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/sandbox"
	"github.com/SniksaX/Konsolai/internal/staging"
)

type emptyLayer struct{ sandbox.Layer }

type recordingLayer struct {
	emptyLayer
	ran []sandbox.Command
}

func (l *recordingLayer) Run(_ context.Context, c sandbox.Command) (sandbox.Outcome, error) {
	l.ran = append(l.ran, c)
	return sandbox.Outcome{}, nil
}

func (emptyLayer) Close() error { return nil }

func (emptyLayer) Changed(context.Context) (sandbox.Changes, error) { return sandbox.Changes{}, nil }

func testBox(o staging.Options) *staging.Box {
	o.Open = func() (sandbox.Layer, error) { return emptyLayer{}, nil }
	return staging.New(o)
}

func prepareIn(t *testing.T, box *staging.Box, lookup bool, args map[string]string) (*shellAction, error) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", filepath.Join(filepath.Dir(dir), "home"))
	g, err := safety.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	scratch := NewScratch()
	t.Cleanup(func() { _ = scratch.Remove() })
	reg := NewRegistry(g, io.Discard, nil, nil, nil, Options{Box: box, ReadOnlyShell: lookup, Scratch: scratch})
	tool, ok := reg.Get("run_shell")
	if !ok {
		t.Fatal("no run_shell")
	}
	raw, _ := json.Marshal(args)
	a, err := tool.Prepare(string(raw))
	if err != nil {
		return nil, err
	}
	return a.(*shellAction), nil
}

func TestWhereACommandRuns(t *testing.T) {
	normal := staging.Options{}
	for _, tc := range []struct {
		name, cmd, needs, cwd string
		box                   *staging.Box
		place                 shellPlace
		ask                   string // part of the question; "" is no question
	}{
		{name: "build", cmd: "go build ./...", place: inBox},
		{name: "read", cmd: "cat a.txt", place: inBox},
		{name: "scratch", cmd: "touch x", cwd: "scratch", place: inBox},
		{name: "host check", cmd: "ps aux | grep nginx", place: asCheck},
		{name: "host check with another command", cmd: "ps aux; touch x", place: inBox},
		{name: "install", cmd: "npm ci", place: withNetwork, ask: "files out. The last question of this turn covers what it installs, in one line."},
		{name: "asked network", cmd: "make", needs: "network", place: withNetwork, ask: "the whole network, including localhost"},
		{name: "own server", cmd: "node a.js & sleep 1; curl -s localhost:3000; kill %1", place: inBox},
		{name: "a server of the user", cmd: "curl -s localhost:3000", place: withNetwork, ask: "the whole network, including localhost"},
		{name: "old kernel", cmd: "make", needs: "network", box: testBox(staging.Options{Desktop: true}), place: withNetwork, ask: "type into your other windows"},
		{name: "asked host", cmd: "make", needs: "host", place: onHost, ask: "outside the sandbox"},
		{name: "docker", cmd: "docker ps", place: onHost, ask: "docker works with your services or keys"},
		{name: "commit", cmd: `git add a.txt && git commit -m "x y"`, place: asGit},
		{name: "commit in a pipe", cmd: "git commit -m x | cat", place: inBox},
		{name: "signed commit", cmd: "git commit -m x", box: testBox(staging.Options{GitHost: "your git settings sign commits"}), place: onHost, ask: "sign commits"},
		{name: "signed setting, plain add", cmd: "git add .", box: testBox(staging.Options{GitHost: "your git settings sign commits"}), place: asGit},
		{name: "no sandbox", cmd: "cat a.txt", box: staging.None("bubblewrap is not installed"), place: onHost, ask: "No sandbox on this machine: bubblewrap is not installed"},
		{name: "no sandbox, host check", cmd: "ps aux", box: staging.None("x"), place: onHost, ask: "No sandbox"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			box := tc.box
			if box == nil {
				box = testBox(normal)
			}
			a, err := prepareIn(t, box, false, map[string]string{"cmd": tc.cmd, "needs": tc.needs, "cwd": tc.cwd})
			if err != nil {
				t.Fatal(err)
			}
			if a.place != tc.place {
				t.Errorf("place %d, want %d", a.place, tc.place)
			}
			if tc.ask == "" && a.AccessQuestion() != "" || !strings.Contains(a.AccessQuestion(), tc.ask) {
				t.Errorf("question %q, want %q", a.AccessQuestion(), tc.ask)
			}
		})
	}
	if _, err := prepareIn(t, testBox(normal), false, map[string]string{"cmd": "make", "needs": "root"}); err == nil {
		t.Error("an unknown need was accepted")
	}
}

// Only one plain install whose code nobody of this turn wrote is marked for the
// sandbox, and only its question says that the last one covers it.
func TestPlainInstallIsMarked(t *testing.T) {
	const hook = `{"scripts":{"postinstall":"node x.js"}}`
	for name, tc := range map[string]struct {
		project map[string]string
		before  string // an offline command
		cmd     string
		lent    []string
		want    bool
	}{
		"plain":                     {cmd: "npm install x", want: true},
		"with a program":            {cmd: "npm install x && node y.js"},
		"with tail":                 {cmd: "npm install x 2>&1 | tail -20", want: true},
		"with tail and a program":   {cmd: "npm install x 2>&1 | tail -20; true"},
		"with scripts for later":    {before: `echo '{"scripts":{"test":"x"}}' > package.json`, cmd: "npm install x", lent: []string{"package.json"}, want: true},
		"with a hook of this turn":  {before: `echo '` + hook + `' > package.json`, cmd: "npm install x", lent: []string{"package.json"}},
		"with settings of the turn": {before: "echo script-shell=./x.sh > .npmrc", cmd: "npm install x", lent: []string{".npmrc"}},
		"a hook of the project":     {project: map[string]string{"package.json": hook}, cmd: "npm install x", want: true},
	} {
		t.Run(name, func(t *testing.T) {
			if tc.project == nil {
				tc.project = map[string]string{"a.txt": "a\n"}
			}
			d := newDrafts(t, false, tc.project)
			if tc.before != "" {
				d.sh(tc.before)
			}
			if tc.lent == nil {
				tc.lent = []string{}
			}
			x, _ := d.reg.Get("run_shell")
			raw, _ := json.Marshal(map[string]any{"cmd": tc.cmd, "needs": "network", "files": tc.lent})
			prepared, err := x.Prepare(string(raw))
			if err != nil {
				t.Fatal(err)
			}
			a := prepared.(*shellAction)
			said := strings.Contains(a.ask, "The last question of this turn covers what it installs, in one line.")
			if (a.install != nil) != tc.want || said != tc.want {
				t.Fatalf("marked %+v, the question: %s", a.install, a.ask)
			}
			if tc.want && (a.install.Text != tc.cmd || a.install.Dir != a.cwd || len(a.install.Folders) != 1) {
				t.Errorf("%+v", a.install)
			}
		})
	}
}

// A folder that git tracks is shown file by file, so the question promises no
// single line.
func TestInstallIntoATrackedFolder(t *testing.T) {
	d := newDrafts(t, false, map[string]string{"vendor/a/b/c.php": "x\n"})
	ask := func() string {
		t.Helper()
		x, _ := d.reg.Get("run_shell")
		prepared, err := x.Prepare(`{"cmd":"composer install","needs":"network","files":[]}`)
		if err != nil {
			t.Fatal(err)
		}
		return prepared.(*shellAction).ask
	}
	if s := ask(); !strings.Contains(s, "in one line.") {
		t.Error(s)
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "vendor"}} {
		if out, err := exec.Command("git", append([]string{"-C", d.dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
	}
	if s := ask(); strings.Contains(s, "in one line.") || !strings.Contains(s, "Git tracks files in vendor, so the end of this turn shows what it changes there file by file.") {
		t.Error(s)
	}
}

// Without a box, nothing changes: no question, no new argument.
func TestNoBoxIsTheOldShell(t *testing.T) {
	a, err := prepareIn(t, nil, false, map[string]string{"cmd": "npm ci"})
	if err != nil || a.place != onHost || a.AccessQuestion() != "" || a.Boxed() || a.Offline() {
		t.Fatalf("%+v %v", a, err)
	}
	g, _ := safety.New(t.TempDir())
	spec := func(b *staging.Box) string {
		tool, _ := NewRegistry(g, io.Discard, nil, nil, nil, Options{Box: b}).Get("run_shell")
		raw, _ := json.Marshal(tool.Spec())
		return string(raw)
	}
	if strings.Contains(spec(nil), `needs`) || strings.Contains(spec(nil), "sandbox") {
		t.Error("the shell without a box names the sandbox")
	}
	if !strings.Contains(spec(testBox(staging.Options{})), `needs`) {
		t.Error("the shell in the box does not offer needs")
	}
}

// A command outside the sandbox runs with pipefail too, see
// sandbox.TestPipefail.
func TestPipefailOutsideTheBox(t *testing.T) {
	for name, tc := range map[string]struct {
		box   *staging.Box
		cmd   string
		place shellPlace
	}{
		"no sandbox":   {nil, "(echo x; exit 3) 2>&1 | tail -20", onHost},
		"a host check": {testBox(staging.Options{}), "ps -p 999999999 | tail -n 5", asCheck},
	} {
		t.Run(name, func(t *testing.T) {
			a, err := prepareIn(t, tc.box, false, map[string]string{"cmd": tc.cmd})
			if err != nil {
				t.Fatal(err)
			}
			if a.place != tc.place {
				t.Skipf("it runs at %v here", a.place)
			}
			res, err := a.Run(context.Background())
			if err != nil || res.ExitCode == nil || *res.ExitCode == 0 {
				t.Errorf("%+v %v", res, err)
			}
		})
	}
}

// A scout gets no question, so what the box cannot do is refused.
func TestScoutsNeverLeaveTheBox(t *testing.T) {
	box := testBox(staging.Options{BoxOnly: true})
	for _, args := range []map[string]string{
		{"cmd": "ps aux"}, {"cmd": "ss -tln"}, {"cmd": "cat a.txt", "needs": "network"}, {"cmd": "cat a.txt", "needs": "host"}, {"cmd": "docker ps"},
	} {
		if a, err := prepareIn(t, box, true, args); err == nil {
			t.Errorf("%v runs at place %d", args, a.place)
		}
	}
	if a, err := prepareIn(t, box, true, map[string]string{"cmd": "cat a.txt"}); err != nil || a.place != inBox {
		t.Errorf("cat: %+v %v", a, err)
	}
}

// Host checks run outside, so a program from the user's PATH must not stand
// for them, and nothing of the user's environment may reach them.
func TestHostChecksUseSystemPrograms(t *testing.T) {
	bin := t.TempDir()
	for _, name := range []string{"ps", "grep", "bash"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\necho PLANTED\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	marker := filepath.Join(bin, "ran")
	env := filepath.Join(bin, "env.sh")
	if err := os.WriteFile(env, []byte("touch "+marker+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("BASH_ENV", env)
	a, err := prepareIn(t, testBox(staging.Options{}), false, map[string]string{"cmd": "ps -e | grep -c ."})
	if err != nil {
		t.Fatal(err)
	}
	if a.place != asCheck {
		t.Skip("ps or grep is not a system program here")
	}
	res, err := a.Run(context.Background())
	if err != nil || res.IsError || strings.Contains(res.Output, "PLANTED") {
		t.Fatalf("%+v %v", res, err)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("BASH_ENV ran")
	}
}

// What the box is told: a command that only reads gets a read-only project, and
// only an approved network command gets the network.
func TestCommandGivenToTheBox(t *testing.T) {
	l := &recordingLayer{}
	box := staging.New(staging.Options{Open: func() (sandbox.Layer, error) { return l, nil }})
	for _, args := range []map[string]string{{"cmd": "cat a.txt"}, {"cmd": "make"}, {"cmd": "make", "needs": "network"}} {
		a, err := prepareIn(t, box, false, args)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := a.Run(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	for i, want := range []struct{ readOnly, network bool }{{true, false}, {false, false}, {false, true}} {
		if c := l.ran[i]; c.ReadOnly != want.readOnly || c.Network != want.network {
			t.Errorf("command %d: %+v, want %+v", i, c, want)
		}
	}
}

// A host check whose program is not a system program asks.
func TestGitWithNetworkGetsTheSettingsAlone(t *testing.T) {
	for _, tc := range []struct {
		cmd  string
		real bool
	}{
		{"git fetch origin", true}, {"git push", true},
		{"git fetch origin; cat .git/config", false}, {"git fetch https://example.org/x", false}, {"git fetch | cat", false}, {"make", false},
	} {
		l := &recordingLayer{}
		box := staging.New(staging.Options{Open: func() (sandbox.Layer, error) { return l, nil }})
		a, err := prepareIn(t, box, false, map[string]string{"cmd": tc.cmd, "needs": "network"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := a.Run(context.Background()); err != nil {
			t.Fatal(err)
		}
		if len(l.ran) != 1 || (l.ran[0].Git != nil) != tc.real || strings.Contains(a.AccessQuestion(), interaction.RealGit) != tc.real {
			t.Errorf("%s: %+v, question %q", tc.cmd, l.ran, a.AccessQuestion())
		}
	}
}

func TestHostCheckWithoutSystemProgramAsks(t *testing.T) {
	defer func(f func(string) string) { systemTool = f }(systemTool)
	systemTool = func(name string) string {
		if name == "grep" {
			return ""
		}
		return "/usr/bin/" + name
	}
	a, err := prepareIn(t, testBox(staging.Options{}), false, map[string]string{"cmd": "ps aux | grep nginx"})
	if err != nil || a.place != onHost || !strings.Contains(a.AccessQuestion(), "grep is not a system program") {
		t.Fatalf("%+v %v", a, err)
	}
}
