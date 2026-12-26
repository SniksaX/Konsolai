package apps

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// server is a program that answers on a port: this test binary itself.
func TestMain(m *testing.M) {
	if port := os.Getenv("APPS_TEST_SERVER"); port != "" {
		l, err := net.Listen("tcp", "127.0.0.1:"+port)
		if err != nil {
			fmt.Println(err)
			os.Exit(1)
		}
		fmt.Println(os.Getenv("APPS_TEST_SAYS"))
		for {
			c, err := l.Accept()
			if err != nil {
				os.Exit(1)
			}
			_ = c.Close()
		}
	}
	os.Exit(m.Run())
}

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func serve(port int, says string) string {
	return fmt.Sprintf("APPS_TEST_SERVER=%d APPS_TEST_SAYS='%s' '%s'", port, says, os.Args[0])
}

func newManager(t *testing.T) (*Manager, string) {
	t.Helper()
	m := New()
	t.Cleanup(func() { m.Close(time.Second) })
	return m, t.TempDir()
}

func spec(root, command string, port int) Spec {
	return Spec{SessionID: "s1", Project: root, Folder: ".", Command: command, Port: port, Env: os.Environ()}
}

func shortWait(m *Manager, d time.Duration) { m.startWait, m.latePoll = d, 50*time.Millisecond }

func TestStartWaitsForThePort(t *testing.T) {
	m, root := newManager(t)
	port := freePort(t)
	a, err := m.Start(context.Background(), spec(root, "sleep 0.3; "+serve(port, "hello"), port))
	if err != nil {
		t.Fatal(err)
	}
	if want := "http://localhost:" + strconv.Itoa(port); a.State != Running || a.URL != want || a.Name != filepath.Base(root) {
		t.Fatalf("got %+v, want it running at %s", a, want)
	}
	if out, cut, ok := m.Output(a.ID); !ok || cut || !strings.Contains(out, "hello") {
		t.Fatalf("output = %q %v %v", out, cut, ok)
	}
	if !m.Stop(a.ID) || answers(port) || len(m.List()) != 0 {
		t.Fatal("the app is still there after stop")
	}
	if m.Stop(a.ID) {
		t.Fatal("stopped twice")
	}
}

func TestStartReadsTheAddressFromTheOutput(t *testing.T) {
	for _, says := range []string{"  Local:   http://localhost:%d/", "Listening on port %d", "server running on :%d"} {
		m, root := newManager(t)
		port := freePort(t)
		a, err := m.Start(context.Background(), spec(root, serve(port, fmt.Sprintf(says, port)), 0))
		if err != nil || a.Port != port || a.URL == "" {
			t.Errorf("%q: got %+v, %v", says, a, err)
		}
	}
	if got := places("see https://example.test:8443 and v1.2:30"); len(got) != 0 {
		t.Errorf("an address of another machine counts: %v", got)
	}
}

func TestAnAppThatEndsSaysHow(t *testing.T) {
	m, root := newManager(t)
	a, err := m.Start(context.Background(), spec(root, "echo no such module; exit 3", 0))
	if err != nil || a.State != Ended || a.ExitCode == nil || *a.ExitCode != 3 {
		t.Fatalf("got %+v, %v", a, err)
	}
	if out, _, _ := m.Output(a.ID); out != "no such module\n" {
		t.Fatalf("output = %q", out)
	}
	if len(m.List()) != 1 || !m.Stop(a.ID) || len(m.List()) != 0 {
		t.Fatal("an ended app stays until it is dismissed")
	}
}

func TestAnAppWithoutAPortRunsAndGetsItsAddressLater(t *testing.T) {
	m, root := newManager(t)
	shortWait(m, 200*time.Millisecond)
	port := freePort(t)
	a, err := m.Start(context.Background(), spec(root, "sleep 0.6; "+serve(port, "up"), port))
	if err != nil || a.State != Running || a.URL != "" {
		t.Fatalf("got %+v, %v", a, err)
	}
	for range 100 {
		if a, _ = m.Of(root); a.URL != "" {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("the address never came")
}

func TestOneAppForEachProject(t *testing.T) {
	m, root := newManager(t)
	shortWait(m, 100*time.Millisecond)
	first, err := m.Start(context.Background(), spec(root, "sleep 60", 0))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Start(context.Background(), spec(root, "sleep 61", 0)); err == nil {
		t.Fatal("a second app replaced the first without a yes")
	}
	s := spec(root, "sleep 61", 0)
	s.Replaces = first.ID
	second, err := m.Start(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Start(context.Background(), spec(t.TempDir(), "sleep 62", 0)); err != nil {
		t.Fatal(err)
	}
	if now, _ := m.Of(root); now.ID != second.ID || len(m.List()) != 2 {
		t.Fatalf("list = %+v", m.List())
	}
}

func TestAPortInUseIsNotTheApp(t *testing.T) {
	m, root := newManager(t)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if _, err := m.Start(context.Background(), spec(root, "sleep 60", l.Addr().(*net.TCPAddr).Port)); err == nil || !strings.Contains(err.Error(), "already used") {
		t.Fatalf("err = %v", err)
	}
}

func TestAStoppedTurnStopsAStartingApp(t *testing.T) {
	m, root := newManager(t)
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if _, err := m.Start(ctx, spec(root, "sleep 60", 0)); !errors.Is(err, context.DeadlineExceeded) || len(m.List()) != 0 {
		t.Fatalf("err = %v, list = %+v", err, m.List())
	}
}

// The whole group ends, also a child that does not listen to SIGTERM.
func TestCloseEndsTheWholeGroup(t *testing.T) {
	m, root := newManager(t)
	shortWait(m, 300*time.Millisecond)
	_, err := m.Start(context.Background(), spec(root, `(trap "" TERM; while :; do sleep 0.1; done) & echo $! > child; wait`, 0))
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(root, "child"))
	if err != nil {
		t.Fatal(err)
	}
	child, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	begin := time.Now()
	m.Close(300 * time.Millisecond)
	if took := time.Since(begin); took > 3*time.Second {
		t.Errorf("close took %s", took)
	}
	for i := 0; syscall.Kill(child, 0) == nil; i++ {
		if i == 100 {
			t.Fatal("a child outlived its app")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if _, err := m.Start(context.Background(), spec(root, "sleep 60", 0)); !errors.Is(err, ErrClosed) {
		t.Errorf("a closed manager started an app: %v", err)
	}
}

func TestOutputIsMaskedAndShort(t *testing.T) {
	key := "sk-" + strings.Repeat("a1B2", 12)
	var r ring
	_, _ = r.Write([]byte("\x1b[32mkey " + key + "\x1b[0m\r\n"))
	if text, cut := r.text(); cut || strings.Contains(text, key) || strings.Contains(text, "\x1b") {
		t.Errorf("text = %q", text)
	}
	for i := range 40000 {
		fmt.Fprintf(&r, "line %d\n", i)
	}
	text, cut := r.text()
	if !cut || len(text) > maxOutput || !strings.HasPrefix(text, "line ") || !strings.HasSuffix(text, "line 39999\n") {
		t.Errorf("cut = %v, %d bytes", cut, len(text))
	}
	if n := strings.Count(LastLines(text), "\n"); n != 14 {
		t.Errorf("last lines = %d", n+1)
	}
}
