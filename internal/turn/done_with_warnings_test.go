package turn

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/store"
)

// scriptModel replies with one scripted call per step, then repeats the last.
func scriptModel(t *testing.T, calls []llm.Message) *llm.Client {
	t.Helper()
	return scriptModelBodies(t, calls, nil)
}

// scriptModelBodies is scriptModel that also keeps every request body.
func scriptModelBodies(t *testing.T, calls []llm.Message, bodies *[]string) *llm.Client {
	t.Helper()
	var mu sync.Mutex
	step := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			_, _ = w.Write([]byte(`{"data":[{"id":"test","max_model_len":32768}]}`))
			return
		}
		body, _ := io.ReadAll(r.Body)
		if len(body) == 0 { // it asks what the server can
			http.NotFound(w, r)
			return
		}
		mu.Lock()
		if bodies != nil {
			*bodies = append(*bodies, string(body))
		}
		reply := calls[len(calls)-1]
		if step < len(calls) {
			reply = calls[step]
		}
		step++
		mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": reply}},
			"usage":   map[string]int{"prompt_tokens": 10, "completion_tokens": 5},
		})
	}))
	t.Cleanup(srv.Close)
	c := llm.New(srv.URL+"/v1", "test")
	c.PinContext(32768)
	c.SetRetry(0, 0)
	return c
}

func shellCall(id, cmd, cwd string) llm.Message {
	args, _ := json.Marshal(map[string]string{"cmd": cmd, "cwd": cwd})
	return matrixCall(id, "run_shell", string(args))
}

// checkDir is a project with checks to run.
func checkDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for name, text := range map[string]string{"tests.sh": "echo 3 passed\n", "test-bad.sh": "exit 3\n", "smoke.sh": "echo smoke ok\n", "test-none.sh": "echo 0 passed\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// stallAfter runs an act turn whose model runs the given checks, then makes
// three refused calls (no new result), so the stall rule stops it.
func stallAfter(t *testing.T, checks ...llm.Message) (Result, []event.Event) {
	t.Helper()
	calls := append([]llm.Message(nil), checks...)
	calls = append(calls,
		shellCall("x1", "ls", "../outside-a"),
		shellCall("x2", "ls", "../outside-b"),
		shellCall("x3", "ls", "../outside-c"),
	)
	r := testRunner(t, scriptModel(t, calls), autoConfirm{})
	sink := &event.Recorder{}
	r.Sink = sink
	res := r.RunTurn(context.Background(), Request{Text: "build the cli", Intent: "act", Cwd: checkDir(t), New: true, Yes: true})
	return res, sink.Events()
}

func turnEnded(t *testing.T, events []event.Event) event.TurnEnded {
	t.Helper()
	for _, e := range events {
		if te, ok := e.(event.TurnEnded); ok {
			return te
		}
	}
	t.Fatal("no turn_ended")
	return event.TurnEnded{}
}

// TestStallAfterPassingCheckIsDoneWithWarnings: the hand check. An earlier
// command failed (exit 127), the tests and a smoke test then passed, and three
// refused retries stalled the turn. The turn ends "done with warnings", and
// "last check" names the smoke test with its real result.
func TestStallAfterPassingCheckIsDoneWithWarnings(t *testing.T) {
	res, events := stallAfter(t,
		shellCall("c1", "exit 127", ""),
		shellCall("c2", "sh tests.sh", ""),
		shellCall("c3", "sh smoke.sh", ""),
	)
	if res.ExitCode != ExitDoneWithWarnings {
		t.Fatalf("exit %d, want %d (done with warnings)", res.ExitCode, ExitDoneWithWarnings)
	}
	if te := turnEnded(t, events); te.Status != event.StatusDoneWithWarnings {
		t.Fatalf("turn_ended status %q", te.Status)
	}
	want := "stopped after steps with no new result · last check passed: sh smoke.sh (exit 0)"
	if res.Reason != want {
		t.Fatalf("reason %q, want %q", res.Reason, want)
	}
	if SessionStatus(res.ExitCode) != "done_with_warnings" || sessionStoreStatus(res.ExitCode) != "finished" {
		t.Fatalf("status %q / stored %q", SessionStatus(res.ExitCode), sessionStoreStatus(res.ExitCode))
	}
}

// TestStallAfterFailingCheckStaysFailed: when the most recent check failed, the
// turn still fails and "last check" names that check, not an older one.
func TestStallAfterFailingCheckStaysFailed(t *testing.T) {
	res, events := stallAfter(t,
		shellCall("c1", "exit 127", ""),
		shellCall("c2", "sh tests.sh", ""),
		shellCall("c3", "sh test-bad.sh", ""),
	)
	if res.ExitCode != 5 {
		t.Fatalf("exit %d, want 5", res.ExitCode)
	}
	if te := turnEnded(t, events); te.Status != event.StatusFailed {
		t.Fatalf("turn_ended status %q", te.Status)
	}
	want := "stopped after steps with no new result · last check failed: sh test-bad.sh (exit 3)"
	if res.Reason != want {
		t.Fatalf("reason %q, want %q", res.Reason, want)
	}
}

// TestStallAfterAnEmptyCheckStaysFailed: a run without tests, and one whose
// exit code hides the result, prove nothing.
func TestStallAfterAnEmptyCheckStaysFailed(t *testing.T) {
	res, _ := stallAfter(t, shellCall("c1", "sh test-none.sh", ""))
	if want := "stopped after steps with no new result · no tests ran in the last check: sh test-none.sh (exit 0)"; res.ExitCode != 5 || res.Reason != want {
		t.Errorf("exit %d, reason %q, want %q", res.ExitCode, res.Reason, want)
	}
	for _, cmd := range []string{"sh tests.sh | tail -f", "sh test-none.sh | tail -1", "sh tests.sh || true", "sh tests.sh; echo done"} {
		if res, _ := stallAfter(t, shellCall("c1", cmd, "")); res.ExitCode != 5 || strings.Contains(res.Reason, "last check") {
			t.Errorf("%s: exit %d, reason %q", cmd, res.ExitCode, res.Reason)
		}
	}
}

// TestStallWithoutACheckOfTheLastChangeFails: looking at a file is no check,
// and a check does not stand for what was changed after it.
func TestStallWithoutACheckOfTheLastChangeFails(t *testing.T) {
	for name, calls := range map[string][]llm.Message{
		"only looks":       {shellCall("c1", "ls", ""), shellCall("c2", "echo tests passed", "")},
		"edit after check": {shellCall("c1", "sh tests.sh", ""), matrixCall("w1", "write_file", `{"path":"a.go","content":"package a\n"}`)},
		"shell edit after": {shellCall("c1", "sh tests.sh", ""), shellCall("c2", "touch a.go", "")},
	} {
		t.Run(name, func(t *testing.T) {
			res, _ := stallAfter(t, calls...)
			if res.ExitCode != 5 || strings.Contains(res.Reason, "last check") {
				t.Errorf("exit %d, reason %q", res.ExitCode, res.Reason)
			}
		})
	}
}

// TestStepLimitAfterPassingCheckIsDoneWithWarnings: the step limit counts the
// same way as the stall rule.
func TestStepLimitAfterPassingCheckIsDoneWithWarnings(t *testing.T) {
	calls := []llm.Message{shellCall("c1", "sh tests.sh", "")}
	for i := 0; i < 6; i++ {
		calls = append(calls, shellCall("r"+string(rune('a'+i)), "sh tests.sh "+string(rune('a'+i)), ""))
	}
	r := testRunner(t, scriptModel(t, calls), autoConfirm{})
	prof := r.Profile
	prof.Agent.MaxSteps.Act = 3
	r.Profile = prof
	res := r.RunTurn(context.Background(), Request{Text: "build the cli", Intent: "act", Cwd: checkDir(t), New: true, Yes: true})
	if res.ExitCode != ExitDoneWithWarnings {
		t.Fatalf("exit %d, want %d", res.ExitCode, ExitDoneWithWarnings)
	}
	if !strings.HasPrefix(res.Reason, "step limit reached (3 steps) · last check passed: sh tests.sh ") {
		t.Fatalf("reason %q", res.Reason)
	}
}

// TestFailureReasonNamesNewestCheck: the hand-check sequence (127, then two
// passing checks) names the newest check, not the old failure.
func TestFailureReasonNamesNewestCheck(t *testing.T) {
	row := func(cmd string, code int) store.ActionRow {
		args, _ := json.Marshal(map[string]string{"cmd": cmd})
		return store.ActionRow{Tool: "run_shell", Args: args, ExitCode: &code}
	}
	checks := []store.ActionRow{row("todo --help", 127), row("pytest -q", 0), row("python todo.py add x", 0)}
	got := failureReasonFor(agent.ErrStalled, 15, checks, "", false)
	want := "stopped after steps with no new result · last check passed: python todo.py add x (exit 0)"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
