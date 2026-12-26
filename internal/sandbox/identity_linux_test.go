package sandbox

import (
	"errors"
	"fmt"
	"os"
	"os/user"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

// TestBoxDoesNotNameTheUser compares with the real user of the machine that runs
// the test, and with a made-up author of commits.
func TestBoxDoesNotNameTheUser(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{"a": "1\n"})
		b.reopen(Turn{GitName: "Ada Example", GitEmail: "ada@example.com"})
		secret := map[string]string{"author": "Ada Example", "email": "ada@example.com", "home folder": e.home, "state folder": e.base}
		if u, err := user.Current(); err == nil {
			for what, v := range map[string]string{"login name": u.Username, "full name": u.Name, "real home folder": u.HomeDir} {
				if len(v) > 3 && v != "user" && v != "root" {
					secret[what] = v
				}
			}
		}
		if h, _ := os.Hostname(); len(h) > 3 && h != boxHost {
			secret["computer name"] = h
		}
		// PWD, the home folder in it and the mount list hold the path of the project.
		const line = `env | grep -v ^PWD=; tr '\0' '\n' < /proc/1/cmdline; tr '\0' '\n' < /proc/1/environ
			git config --list --show-origin; git var GIT_AUTHOR_IDENT; id; whoami; hostname; cat /etc/passwd /etc/group /etc/hosts; echo ~; ls -la . ~ /tmp`
		out, _ := b.run(line)
		for what, v := range secret {
			if strings.Contains(strings.ToLower(out), strings.ToLower(v)) {
				t.Errorf("a command sees the %s", what)
			}
		}
		for _, want := range []string{"bwrap\n--args\n6\n--\n", "\nuser <user@localhost>", "uid=", "\nuser\nlocalhost\n", "\n" + boxHome + "\n"} {
			if !strings.Contains(out, want) {
				t.Errorf("no %q in the output", want)
			}
		}
	})
}

// TestOptionsAreNotOnTheCommandLine reads the list of programs outside the box
// while a command runs.
func TestOptionsAreNotOnTheCommandLine(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, nil)
		b.reopen(Turn{GitName: "Ada Example", GitEmail: "ada@example.com"})
		type programs struct {
			list string
			err  error
		}
		seen := make(chan programs, 1)
		out := writerFunc(func(p []byte) (int, error) {
			list, err := commandLines()
			select {
			case seen <- programs{list, err}:
			default:
			}
			return len(p), nil
		})
		if _, err := b.l.Run(t.Context(), Command{Line: "echo ready; sleep 0.5", Out: out}); err != nil {
			t.Fatal(err)
		}
		found := <-seen
		if found.err != nil {
			t.Fatal(found.err)
		}
		list := found.list
		if !strings.Contains(list, "bwrap --args 6 --") {
			t.Fatal("the list has no box")
		}
		// Every option list names the folder of the layer, and only this box has it.
		for _, line := range strings.Split(list, "\n") {
			if strings.Contains(line, e.home) {
				t.Errorf("the list shows the options: %.300s", line)
			}
		}
	})
}

// commandLines is the command line of every program, one on each line.
func commandLines() (string, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return "", err
	}
	var list strings.Builder
	for _, e := range entries {
		if _, err := strconv.Atoi(e.Name()); err != nil {
			continue
		}
		line, err := os.ReadFile("/proc/" + e.Name() + "/cmdline")
		switch {
		case errors.Is(err, os.ErrNotExist), errors.Is(err, syscall.ESRCH):
			// It ended meanwhile.
		case err != nil:
			return "", err
		default:
			fmt.Fprintln(&list, strings.ReplaceAll(strings.TrimRight(string(line), "\x00"), "\x00", " "))
		}
	}
	return list.String(), nil
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

func TestCommitsKeepTheirAuthor(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newGitBox(t, e)
		b.reopen(Turn{GitName: "Ada Example", GitEmail: "ada@example.com"})
		g := b.git("commit --allow-empty -qm second")
		defer g.Close()
		if _, err := g.Keep(t.Context(), true, b.request(nil)); err != nil {
			t.Fatal(err)
		}
		want(t, "author", b.hostGit("log", "-1", "--format=%an %ae %cn %ce"), "Ada Example ada@example.com Ada Example ada@example.com\n")

		// A test that makes its own repository can commit, without the real name.
		out, code := b.run("mkdir /tmp/r && cd /tmp/r && git init -q && git commit -q --allow-empty -m x && git log --format='%an %ae'")
		if code != 0 || !strings.HasSuffix(out, "user user@localhost\n") {
			t.Errorf("exit %d: %s", code, out)
		}
	})
}

func TestWithoutHost(t *testing.T) {
	const hosts = "127.0.0.1 localhost\n127.0.1.1 MyPC.lan mypc\n203.0.113.2 mypc other.lan\n127.0.0.1 mypc.example\n# text\n"
	const without = "127.0.0.1 localhost\n203.0.113.2 other.lan\n127.0.0.1 mypc.example\n# text\n"
	want(t, "short name", withoutHost(hosts, "mypc"), without)
	want(t, "full name", withoutHost(hosts, "MyPC.lan"), without)
	want(t, "no name", withoutHost(hosts, ""), hosts)
}
