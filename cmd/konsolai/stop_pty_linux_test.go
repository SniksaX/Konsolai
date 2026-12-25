package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/sandbox"
)

// stopLLM answers each request of a turn with the next call. A command that
// sleeps tells the test that it is on its way.
func stopLLM(t *testing.T, calls ...string) (srv *httptest.Server, sleeps chan struct{}) {
	t.Helper()
	sleeps = make(chan struct{}, len(calls))
	n := 0
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "models") {
			_, _ = w.Write([]byte(`{"data":[{"id":"test","max_model_len":32768}]}`))
			return
		}
		raw, _ := io.ReadAll(r.Body)
		reply := map[string]any{"role": "assistant"}
		if strings.Contains(string(raw), "Classify the user's request") {
			reply["content"] = `{"intent":"act","language":"en","reason":"test","reasoning":false,"effort":"low","task":"other","continues_session":0,"needs_memory":false}`
		} else {
			name, args, _ := strings.Cut(calls[min(n, len(calls)-1)], " ")
			n++
			reply["tool_calls"] = []map[string]any{{"id": "c" + itoa(n), "type": "function", "function": map[string]string{"name": name, "arguments": args}}}
			if strings.Contains(args, "sleep") {
				sleeps <- struct{}{}
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": reply}},
			"usage":   map[string]int{"prompt_tokens": 10, "completion_tokens": 5},
		})
	}))
	t.Cleanup(srv.Close)
	return srv, sleeps
}

func startStopE2E(t *testing.T, calls ...string) (s *e2eSess, dir string, stop func()) {
	t.Helper()
	if _, err := os.Stat("/dev/ptmx"); err != nil {
		t.Skip("no /dev/ptmx")
	}
	if st := sandbox.New(sandbox.Options{Dir: t.TempDir()}).Status(context.Background()); st.State != sandbox.Active {
		if os.Getenv("KONSOLAI_TEST_SANDBOX") != "" {
			t.Fatalf("the sandbox must work here: %s", st.Reason)
		}
		t.Skipf("no sandbox here: %s", st.Reason)
	}
	srv, sleeps := stopLLM(t, calls...)
	dir = t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s = startE2ESandbox(t, srv.URL+"/v1", dir, "auto")
	t.Cleanup(s.close)
	s.expect("prompt", slashHas("›"))
	return s, dir, func() {
		t.Helper()
		select {
		case <-sleeps:
		case <-time.After(ptyTimeout() * 5):
			s.failDump("the command did not start")
		}
		time.Sleep(scaledTestWait(700 * time.Millisecond)) // it runs now
		s.send("\x03")
	}
}

const (
	stopWrite = `write_file {"path":"a.txt","content":"two\n"}`
	stopSleep = `run_shell {"cmd":"echo now; sleep 30"}`
	stopTitle = "You stopped it. What about the work so far?"
)

func wantA(t *testing.T, dir, text string) {
	t.Helper()
	if got, err := os.ReadFile(filepath.Join(dir, "a.txt")); err != nil || string(got) != text {
		t.Errorf("a.txt %q %v, want %q", got, err, text)
	}
}

// Ctrl+C during the work asks about it, in every turn of the process. Keep
// nothing can be taken back, and leaving asks once before that ends.
func TestCtrlCAsksAboutTheWork(t *testing.T) {
	s, dir, stop := startStopE2E(t, stopWrite, stopSleep, stopSleep)
	long := ptyTimeout() * 5
	s.typeKeysWithin("do the work\r", nil, long)
	stop()
	s.expectWithin("the question", long, slashHasAll(stopTitle, "a.txt", "keep anyway"))
	s.typeKeysWithin("n\r", slashHas(`send "continue" within an hour`), long)
	wantA(t, dir, "one\n")
	s.typeKeysWithin("/exit\r", slashHas("Leave Konsolai? The changes that were not kept end with it."), long)
	before := strings.Count(s.plain(), stopTitle)
	s.typeKeysWithin("continue sorry\r", nil, long)
	stop() // the second Ctrl+C of the process
	s.expectWithin("the question again", long, func(*slashScreen) bool { return strings.Count(s.plain(), stopTitle) > before })
	s.typeKeysWithin("y\r", slashHas("kept 1 file"), long)
	wantA(t, dir, "two\n")
	s.typeKeysWithin("/exit\r", nil, long)
	s.waitExit(ptyTimeout())
}

// Ctrl+C at the question keeps nothing, and that can be taken back too.
func TestCtrlCAtTheQuestionKeepsNothing(t *testing.T) {
	s, dir, stop := startStopE2E(t, stopWrite, stopSleep)
	long := ptyTimeout() * 5
	s.typeKeysWithin("do the work\r", nil, long)
	stop()
	s.expectWithin("the question", long, slashHasAll(stopTitle, "keep anyway"))
	time.Sleep(scaledTestWait(500 * time.Millisecond))
	s.send("\x03")
	s.expectWithin("the end", long, slashHasAll("the turn was stopped: 1 file not kept", "cancelled"))
	time.Sleep(scaledTestWait(300 * time.Millisecond))
	s.send("\x04")
	s.expectWithin("the question before leaving", long, slashHas("Leave Konsolai?"))
	s.typeKeysWithin("yes\r", nil, long)
	s.waitExit(ptyTimeout())
	wantA(t, dir, "one\n")
}
