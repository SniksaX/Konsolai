package sandbox

import (
	"bytes"
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/limits"
	"github.com/SniksaX/Konsolai/internal/testsupport/grow"
)

// withLimit runs a test with a low memory limit, with and without systemd.
func withLimit(t *testing.T, max int64, fn func(t *testing.T, b *box, g *limits.Group)) {
	for _, systemd := range []bool{true, false} {
		t.Run(map[bool]string{true: "systemd", false: "processes"}[systemd], func(t *testing.T) {
			g := limits.New(limits.Options{Max: max, NoSystemd: !systemd})
			if g.Systemd() != systemd {
				t.Skip("no systemd for the user here")
			}
			onEachMethod(t, func(t *testing.T, e *engine) {
				e.limits = g
				b := newBox(t, e, map[string]string{"a": "old\n"})
				grow.Copy(t, b.project)
				fn(t, b, g)
			})
		})
	}
}

// An endless loop is stopped as a whole, and the work before it stays.
func TestMemoryLimit(t *testing.T) {
	withLimit(t, 80<<20, func(t *testing.T, b *box, _ *limits.Group) {
		b.run("echo new > a")
		for _, network := range []bool{false, true} {
			var out bytes.Buffer
			start := time.Now()
			_, err := b.l.Run(context.Background(), Command{Line: "echo early > made; GROW_MB=200 ./grow; echo after", Network: network, Out: &out})
			var stop *limits.Stop
			if !errors.As(err, &stop) || time.Since(start) > 20*time.Second {
				t.Fatalf("network %v: %v, output %q", network, err, out.String())
			}
			if strings.Contains(out.String(), "after") {
				t.Errorf("network %v: the command went on", network)
			}
		}
		if got, _ := b.run("cat a made"); got != "new\nearly\n" {
			t.Errorf("the work before the stop: %q", got)
		}
	})
}

// Command.Memory holds for all processes in the box together, also in the last
// check, and is no limit for the next command.
func TestMemoryOfOneCommand(t *testing.T) {
	withLimit(t, 2<<30, func(t *testing.T, b *box, _ *limits.Group) {
		const line = "GROW_MB=70 GROW_HOLD=1 setsid ./grow & GROW_MB=70 GROW_HOLD=1 ./grow; echo after"
		var stop *limits.Stop
		if _, err := b.l.Run(context.Background(), Command{Line: line, Memory: 100 << 20}); !errors.As(err, &stop) || stop.Limit != 100<<20 {
			t.Errorf("a command: %v", err)
		}
		if _, _, err := b.l.Recheck(context.Background(), Check{Line: line, Memory: 100 << 20}); !errors.As(err, &stop) || stop.Limit != 100<<20 {
			t.Errorf("a check: %v", err)
		}
		if out, code := b.run("GROW_MB=120 ./grow; echo $?"); code != 0 || out != "3\n" {
			t.Errorf("the next command: %q, exit %d", out, code)
		}
	})
}

func TestLittleFreeMemory(t *testing.T) {
	e := testEngine(t, methodUnshare)
	b := newBox(t, e, nil)
	b.run("echo kept > a")
	usual := e.limits
	e.limits = limits.New(limits.Options{NoSystemd: true, Free: func() int64 { return 400 << 20 }})
	var none *limits.NoRoom
	if _, err := b.l.Run(context.Background(), Command{Line: "true"}); !errors.As(err, &none) {
		t.Fatal(err)
	}
	low := func() int64 { return 600 << 20 }
	e.limits = limits.New(limits.Options{NoSystemd: true, Free: low})
	if got, code := b.run("cat a; exit 3"); got != "kept\n" || code != 3 {
		t.Errorf("on a computer that is low on memory: %q, exit %d", got, code)
	}
	// The probe of the sandbox does not depend on it.
	again := newEngine(Options{Dir: tempDir(t), Home: e.home, Limits: e.limits})
	if s := again.Status(context.Background()); s.State != Active {
		t.Errorf("status %+v", s)
	}
	e.limits = usual
	if got, _ := b.run("cat a"); got != "kept\n" {
		t.Errorf("after it: %q", got)
	}
}

// A loop that starts processes finds an end in the box, and the user's own
// programs do not count.
func TestProcessLimit(t *testing.T) {
	withLimit(t, 0, func(t *testing.T, b *box, _ *limits.Group) {
		out, _ := b.run("sleep 3 & w=$!; (while :; do sleep 30 & done) 2>/dev/null & wait $w; set -- /proc/[0-9]*; echo $#")
		if n, _ := strconv.Atoi(strings.TrimSpace(out)); n < 300 || n > 512 {
			t.Errorf("processes: %q", out)
		}
		if out, _ := b.run("cat /proc/self/oom_score_adj"); out != "800\n" {
			t.Errorf("score %q", out)
		}
		if out, _ := b.run("env"); strings.Contains(out, "SYSTEMD") || strings.Contains(out, "INVOCATION") || strings.Contains(out, "XDG_RUNTIME") {
			t.Errorf("environment %q", out)
		}
	})
}
