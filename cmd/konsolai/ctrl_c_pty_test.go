package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/creack/pty"
	"golang.org/x/sys/unix"
)

func closedPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	return port
}

func TestOneShotCtrlCDuringUnderstanding(t *testing.T) { testOneShotCtrlC(t, 1, true, "understanding") }

func TestOneShotDoubleCtrlC(t *testing.T) { testOneShotCtrlC(t, 2, true, "understanding") }

// hangingModelServer is the fake model endpoint the Ctrl+C tests point the
// child at: it never answers, so the turn stays in the model call until the
// test interrupts it.
//
// The handler drains the body and caps its own wait. net/http only starts the
// read that detects a closed client after the request body is consumed, so a
// body left unread makes r.Context() never cancel; and a client killed
// mid-body never reaches EOF either. Both cases would otherwise block
// httptest.Server.Close forever after a failed run.
func hangingModelServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		select {
		case <-r.Context().Done():
		case <-time.After(scaledTestWait(10 * time.Second)):
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// TestHangingModelServerReleasesOnCanceledPOST pins the fake model handler: a
// POST with a body is canceled, then Close must return. The handler consumes
// the body so net/http starts its client-close read; without that read the
// request context is never canceled and Close waits forever.
func TestHangingModelServerReleasesOnCanceledPOST(t *testing.T) {
	entered := make(chan struct{}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		entered <- struct{}{}
		<-r.Context().Done()
	}))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL+"/v1/chat/completions", strings.NewReader(`{"model":"test"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	requestDone := make(chan struct{})
	go func() {
		defer close(requestDone)
		if resp, err := http.DefaultClient.Do(req); err == nil {
			resp.Body.Close()
		}
	}()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("the fake model request never reached the handler")
	}
	cancel()
	closed := make(chan struct{})
	go func() {
		srv.Close()
		close(closed)
	}()
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Fatal("httptest.Server.Close blocked after the canceled POST: the handler never saw the client close")
	}
	<-requestDone
}

func testOneShotCtrlC(t *testing.T, presses int, fast bool, spinner string) {
	mainSrv := hangingModelServer(t)
	fastPort := closedPort(t)
	xdg := t.TempDir()
	cfgDir := filepath.Join(xdg, "konsolai")
	if err := os.MkdirAll(cfgDir, 0o700); err != nil {
		t.Fatal(err)
	}
	cfg := "default_profile: default\n" +
		"defaults:\n" +
		"  llm:\n    endpoint: " + mainSrv.URL + "/v1\n    model: test\n" +
		"  fast:\n    enabled: " + map[bool]string{true: "true", false: "false"}[fast] + "\n    endpoint: http://127.0.0.1:" + itoa(fastPort) + "/v1\n    model: fast\n" +
		"  database:\n    url: \"\"\n" +
		"  rag:\n    enabled: false\n" +
		"  ui:\n    banner: false\n    clear_on_start: false\n    theme: dark\n"
	if err := os.WriteFile(filepath.Join(cfgDir, "config.yaml"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	master, slave, err := pty.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer master.Close()
	// The spinner is the readiness signal; v0.8.3 --plain turns it off, so
	// this run keeps the default styling.
	cmd := exec.Command(e2eKonsolai(t), "hello")
	cmd.Dir = t.TempDir()
	cmd.Env = e2eChildEnv(t, xdg)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = slave, slave, slave
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	termios, err := unix.IoctlGetTermios(int(slave.Fd()), termiosGet)
	if err != nil {
		t.Fatal(err)
	}
	if termios.Lflag&unix.ISIG == 0 {
		t.Fatalf("ISIG is off during a one-shot turn")
	}
	slave.Close()
	buf := make([]byte, 0, 4096)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		_ = master.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
		n, _ := master.Read(buf[len(buf):cap(buf)])
		if n > 0 {
			buf = buf[:len(buf)+n]
		}
		if containsAny(string(buf), spinner) {
			break
		}
	}
	if !containsAny(string(buf), spinner) {
		t.Fatalf("spinner %q never appeared: %q", spinner, string(buf))
	}
	for i := 0; i < presses; i++ {
		if _, err := master.Write([]byte{0x03}); err != nil {
			t.Fatal(err)
		}
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		code := 0
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		}
		if code != 130 {
			t.Fatalf("exit %d, want 130 after Ctrl+C", code)
		}
	case <-time.After(5 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatalf("Ctrl+C did not stop the turn; output %q", string(buf))
	}
}

func itoa(n int) string { return fmtInt(n) }

func fmtInt(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if len(sub) > 0 && stringsContains(s, sub) {
			return true
		}
	}
	return false
}

func stringsContains(s, sub string) bool {
	return len(s) >= len(sub) && (func() bool {
		for i := 0; i+len(sub) <= len(s); i++ {
			if s[i:i+len(sub)] == sub {
				return true
			}
		}
		return false
	})()
}
