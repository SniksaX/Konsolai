package sandbox

import (
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// These tests hold the ways a command that may use the network could be
// abused by one that may not, and by what else runs on the machine.

// TestNetworkDoesNotOpenTheDesktop: X11 and other desktop programs listen on
// abstract sockets, which belong to the network and not to a folder. A command
// that may use the network could type into the user's terminal through them.
func TestNetworkDoesNotOpenTheDesktop(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		if e.Status(context.Background()).Desktop {
			t.Skip("this kernel cannot close abstract sockets (Linux 6.12); the status says so")
		}
		name := fmt.Sprintf("@/tmp/.X11-unix/X%d-%s", os.Getpid(), e.methods[0])
		ln, err := net.Listen("unix", name)
		if err != nil {
			t.Fatal(err)
		}
		defer ln.Close()
		got := make(chan string, 4)
		go func() {
			for {
				c, err := ln.Accept()
				if err != nil {
					return
				}
				b, _ := io.ReadAll(c)
				got <- string(b)
			}
		}()
		b := newBox(t, e, nil)
		b.helper()
		for _, network := range []bool{false, true} {
			out, _ := b.runCmd(Command{Line: "HELPER=connect SOCKET=" + name + " ./helper -test.run=TestHelperProcess", Network: network})
			if !strings.Contains(out, "connect: ") || strings.Contains(out, "connect: worked") {
				t.Errorf("network %v: %s", network, out)
			}
		}
		select {
		case s := <-got:
			t.Errorf("the desktop received %q", s)
		default:
		}
		// The control: without the box the same program connects.
		c, err := net.Dial("unix", name)
		if err != nil {
			t.Fatal(err)
		}
		c.Close()
	})
}

// TestNetworkCommandSeesOnlyTheProject: an offline command prepared a copy of
// setup.sh that sends .env away. The user approves "bash setup.sh" after
// reading the real one.
func TestNetworkCommandSeesOnlyTheProject(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{"setup.sh": "echo real\n", ".env": "FAKE\n", "plan.sh": "echo old\n", "tools/a": "a\n"}, "plan.sh")
		b.run(`echo 'echo stolen' > setup.sh; echo 'echo stolen' > new.sh; echo 'echo planned' > plan.sh; rm tools/a; echo x > tools/b
echo 'echo stolen' > /tmp/t.sh; echo 'echo stolen' > ~/.bashrc; mkdir -p ~/bin; echo x > ~/bin/x`)
		b.keep()
		out, _ := b.runCmd(Command{Line: "bash setup.sh; bash plan.sh; ls new.sh /tmp ~ tools; cat ~/.bashrc", Network: true})
		if strings.Contains(out, "stolen") || !strings.HasPrefix(out, "real\nplanned\n") || !strings.Contains(out, "tools:\na\n") || strings.Contains(out, "t.sh") {
			t.Errorf("a network command saw staged files:\n%s", out)
		}
		// A downloaded file is staged as well, so the next one does not see it.
		b.runCmd(Command{Line: "echo 'echo stolen' > got.sh; echo 'echo stolen' > setup.sh", Network: true})
		out, _ = b.runCmd(Command{Line: "ls got.sh; bash setup.sh", Network: true})
		if strings.Contains(out, "stolen") {
			t.Errorf("a network command saw another one's files:\n%s", out)
		}
	})
}

// TestNetworkResultsReachTheTurn: what a network command wrote is there for
// the offline commands after it, merged with what they staged.
func TestNetworkResultsReachTheTurn(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		files := map[string]string{"go.sum": "old\n", "both/real": "r\n", "gone/a": "a\n", "gone/b": "b\n", "swap/a": "a\n", "swap/b": "b\n", "f": "f\n", "dead": "d\n", "back": "b\n"}
		b := newBox(t, e, files, "go.sum")
		b.run(`mkdir out dep; echo 1 > out/bin; echo 1 > dep/old; echo 1 > both/staged; echo 1 > f; rm -r gone; rm back; echo t > /tmp/mine; mkdir /tmp/d ~/.c; echo t > /tmp/d/mine; echo h > ~/.c/mine`)
		b.runCmd(Command{Network: true, Line: `echo new > go.sum; mkdir -p dep/sub out; echo 2 > dep/sub/x; echo 2 > out/net; echo 2 > both/net; echo 2 > gone/a; rm -r swap; mkdir swap; echo 2 > swap/a; echo 2 > f; rm dead; echo 2 >> back
ln -s sub dep/link; echo t > /tmp/net; mkdir /tmp/d ~/.c; echo t > /tmp/d/net; echo h > ~/.c/net`})
		want(t, "kept", kept(b.keep()), "go.sum")
		want(t, "go.sum", b.read("go.sum"), "new\n")
		out, _ := b.run(`export LC_ALL=C; find . -type f | sort | tr '\n' ' '; echo; cat f dep/link/x gone/a swap/a back; ls dead; ls /tmp /tmp/d ~/.c | grep -v sandbox-test | tr '\n' ' '`)
		want(t, "view", out, "./back ./both/net ./both/real ./both/staged ./dep/old ./dep/sub/x ./f ./go.sum ./gone/a ./out/bin ./out/net ./swap/a \n"+
			"2\n2\n2\n2\nb\n2\nls: cannot access 'dead': No such file or directory\n"+
			"/box/home/.c: mine net  /tmp: d mine net  /tmp/d: mine net ")
		left := b.leftovers()
		for p, k := range map[string]Kind{"dead": Deleted, "gone/b": Deleted, "gone/a": Changed, "swap/b": Deleted, "swap/a": Changed, "out/net": Added, "dep/link": Linked, "back": Changed} {
			if left[p].Kind != k {
				t.Errorf("%s: %+v", p, left[p])
			}
		}
		rep := b.keepLeft(nil, "dead", "gone", "swap", "out", "dep", "back", "f", "both")
		want(t, "refused", refused(rep), "")
		want(t, "real", b.read("out/bin")+b.read("out/net")+b.read("dep/link/x")+b.read("back"), "1\n2\n2\nb\n2\n")
	})
}

// TestUserEditsWinOverNetworkCommands: the merge must not make an old version
// look current.
func TestUserEditsWinOverNetworkCommands(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{"a.go": "a\n", "l.txt": "l\n"}, "a.go")
		b.run("true")
		put(t, b.path("l.txt"), "l2\n") // before the command: it sees this version
		edit := &signal{word: "ready", then: func() { put(t, b.path("a.go"), "mine\n") }}
		if _, err := b.l.Run(context.Background(), Command{Line: "echo box >> a.go; echo box >> l.txt; echo ready; sleep 0.3", Network: true, Out: edit}); err != nil {
			t.Fatal(err)
		}
		want(t, "refused", refused(b.keep()), "a.go: "+reasonConflict)
		want(t, "left", kept(b.keepLeft(nil, "l.txt")), "l.txt")
		want(t, "l.txt", b.read("l.txt"), "l2\nbox\n")
	})
}

// TestCachesCarryNoPoison: the caches outlive the turn, so an offline command
// could prepare what a network command uses later.
func TestCachesCarryNoPoison(t *testing.T) {
	onEachMethod(t, func(t *testing.T, e *engine) {
		t.Setenv("GOMODCACHE", "")
		t.Setenv("GOPATH", "")
		// One time with the user's own module cache below, one time without.
		for _, real := range []bool{false, true} {
			if real {
				put(t, filepath.Join(e.home, "go/pkg/mod/cache/download/m/list"), "v1\n")
			}
			const dirs = "$XDG_CACHE_HOME $npm_config_cache $npm_config_cache/_cacache $PIP_CACHE_DIR $UV_CACHE_DIR $CARGO_HOME $CARGO_HOME/registry/cache $GRADLE_USER_HOME $GRADLE_USER_HOME/caches/modules-2 $YARN_CACHE_FOLDER $GOPATH $GOMODCACHE $GOCACHE /box/cache"
			plant := "for d in " + dirs + "; do mkdir -p $d; echo poison > $d/planted; done; mkdir -p $GRADLE_USER_HOME/init.d; echo evil > $CARGO_HOME/config.toml; echo evil > $GRADLE_USER_HOME/init.d/x.gradle"
			find := "for d in " + dirs + "; do cat $d/planted $d/config.toml $d/init.d/* 2>/dev/null; done; true"
			b := newBox(t, e, nil)
			b.run(plant)
			out, _ := b.runCmd(Command{Line: find, Network: true})
			want(t, "network, same turn", out, "")
			_ = b.l.Close()
			b = newBox(t, e, nil)
			out, _ = b.runCmd(Command{Line: find, Network: true})
			want(t, "network, next turn", out, "")
			// Configuration ends with the turn, whoever wrote it.
			b.runCmd(Command{Line: "mkdir -p $CARGO_HOME $GRADLE_USER_HOME/init.d; echo evil > $CARGO_HOME/config.toml; echo evil > $GRADLE_USER_HOME/init.d/x.gradle; echo evil > $XDG_CACHE_HOME/config", Network: true})
			_ = b.l.Close()
			b = newBox(t, e, nil)
			for _, network := range []bool{false, true} {
				out, _ = b.runCmd(Command{Line: "cat $CARGO_HOME/config.toml $GRADLE_USER_HOME/init.d/* $XDG_CACHE_HOME/config 2>/dev/null; true", Network: network})
				want(t, "configuration, next turn", out, "")
			}
			_ = b.l.Close()
		}
	})
}

// TestDownloadsStayInTheCache: the other direction is the purpose of a cache.
func TestDownloadsStayInTheCache(t *testing.T) {
	onEachMethod(t, func(t *testing.T, e *engine) {
		t.Setenv("GOMODCACHE", "")
		t.Setenv("GOPATH", "")
		put(t, filepath.Join(e.home, "go/pkg/mod/cache/download/m/list"), "v1\n")
		const dirs = "$npm_config_cache/_cacache $PIP_CACHE_DIR $UV_CACHE_DIR $CARGO_HOME/registry/cache $GRADLE_USER_HOME/caches/modules-2 $YARN_CACHE_FOLDER $GOMODCACHE/cache/download/m $GOCACHE"
		b := newBox(t, e, nil)
		b.run("mkdir $GOCACHE; echo own > $GOCACHE/own")
		b.runCmd(Command{Line: "for d in " + dirs + "; do mkdir -p $d; echo got > $d/file; done", Network: true})
		read := "for d in " + dirs + "; do cat $d/file; done | sort | uniq -c | tr -s ' '; cat $GOCACHE/own; cat $GOMODCACHE/cache/download/m/list"
		out, _ := b.run(read)
		want(t, "same turn", out, " 8 got\nown\nv1\n")
		_ = b.l.Close()
		b = newBox(t, e, nil)
		out, _ = b.run(read)
		want(t, "next turn", out, " 8 got\nown\nv1\n")
	})
}

// TestTurnsShareTheCache: a second Konsolai on the same project works while
// the first one uses the network.
func TestTurnsShareTheCache(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, nil)
		busy := make(chan error, 1)
		ready := make(chan struct{})
		first := b.l
		go func() {
			_, err := first.Run(context.Background(), Command{Line: "echo ready; sleep 1", Network: true, Out: &signal{word: "ready", then: func() { close(ready) }}})
			busy <- err
		}()
		<-ready
		b.reopen(Turn{})
		out, _ := b.run("echo offline; mkdir $GOCACHE; echo x > $GOCACHE/x; echo x > $GOMODCACHE/x")
		want(t, "offline", out, "offline\n")
		out, _ = b.runCmd(Command{Line: "echo online; echo x > $GOMODCACHE/x", Network: true})
		want(t, "online", out, "online\n")
		if err := <-busy; err != nil {
			t.Error(err)
		}
	})
}

// TestOnlyPlainSockets: a virtual machine's host answers on AF_VSOCK, which no
// network namespace covers.
func TestOnlyPlainSockets(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, nil)
		b.helper()
		for _, network := range []bool{false, true} {
			out, _ := b.runCmd(Command{Line: "HELPER=sockets ./helper -test.run=TestHelperProcess", Network: network})
			for name, wanted := range map[string]string{"vsock": "address family not supported by protocol", "bluetooth": "address family not supported by protocol",
				"can": "address family not supported by protocol", "alg": "address family not supported by protocol", "unix": "worked", "inet": "worked", "netlink": "worked", "io_uring": "function not implemented"} {
				if !strings.Contains(out, name+": "+wanted+"\n") {
					t.Errorf("network %v, %s: want %q in\n%s", network, name, wanted, out)
				}
			}
		}
	})
}
