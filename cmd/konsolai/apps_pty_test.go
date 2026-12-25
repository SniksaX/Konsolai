package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"
)

func answersOn(port int) bool {
	c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), time.Second)
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}

// closeTerminal closes the terminal for real. A Close alone waits for the
// blocked read of the test, so one key wakes it, and it does not block again.
func closeTerminal(s *e2eSess) {
	if c, err := s.ptmx.SyscallConn(); err == nil {
		_ = c.Control(func(fd uintptr) { _ = syscall.SetNonblock(int(fd), true) })
	}
	_, _ = s.ptmx.Write([]byte("x"))
	_ = s.ptmx.Close()
}

// Whatever way the REPL ends, the app that it started ends too.
func TestE2EAppsEndWithTheREPL(t *testing.T) {
	if _, err := os.Stat("/dev/ptmx"); err != nil {
		t.Skip("no /dev/ptmx")
	}
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("no python3")
	}
	for name, end := range map[string]func(*e2eSess){
		"/apps stop": func(s *e2eSess) {
			s.typeKeysWithin("/apps\r", slashHasAll("running", "http://localhost:"), ptyTimeout())
			s.typeKeysWithin("/apps stop\r", slashHas("stopped: python3"), ptyTimeout())
		},
		"/exit":           func(s *e2eSess) { s.typeKeys("/exit\r", nil); s.waitExit(ptyTimeout()) },
		"SIGTERM":         func(s *e2eSess) { _ = s.cmd.Process.Signal(syscall.SIGTERM) },
		"SIGHUP":          func(s *e2eSess) { _ = s.cmd.Process.Signal(syscall.SIGHUP); _ = s.cmd.Wait() },
		"closed terminal": func(s *e2eSess) { closeTerminal(s); _ = s.cmd.Wait() },
	} {
		t.Run(name, func(t *testing.T) {
			port := closedPort(t)
			args, _ := json.Marshal(map[string]any{"command": fmt.Sprintf("python3 -m http.server --bind 127.0.0.1 %d", port), "port": port})
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body)
				var reply map[string]any
				switch s := string(body); {
				case strings.Contains(r.URL.Path, "models"):
					reply = map[string]any{"data": []map[string]any{{"id": "test", "max_model_len": 32768}}}
				case strings.Contains(s, "response_format"):
					reply = e2eChat(`{"intent":"act","language":"en","reason":"do","reasoning":false,"task":"other","continues_session":0}`)
				case strings.Contains(s, `"role":"tool"`):
					reply = e2eTool("finish", `{"summary":"it is up"}`)
				default:
					reply = e2eTool("start_app", string(args))
				}
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(reply)
			}))
			defer srv.Close()
			s := startE2E(t, srv.URL+"/v1", t.TempDir())
			defer s.close()
			s.expect("prompt", slashHas("›"))
			s.typeKeysWithin("start the app\r", slashHas("[y] start it"), ptyTimeout()*5)
			s.typeKeysWithin("y", slashHasAll("your app runs at", "it is up"), ptyTimeout()*5)
			if !answersOn(port) {
				s.failDump("the app does not run")
			}
			end(s)
			for until := time.Now().Add(scaledTestWait(8 * time.Second)); answersOn(port); time.Sleep(50 * time.Millisecond) {
				if time.Now().After(until) {
					t.Fatal("the app is still there")
				}
			}
		})
	}
}
