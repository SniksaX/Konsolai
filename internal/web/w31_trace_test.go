package web

// WEB-31: the trace tool lines carry name/mode/call_id/args on start and
// name/call_id/ok/exit_code/ms/error on end; display paths are shortened.

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/trace"
)

func TestW31ToolTraceLines(t *testing.T) {
	dir := t.TempDir()
	var buf bytes.Buffer
	logger, err := trace.Open(dir, &buf)
	if err != nil {
		t.Fatal(err)
	}
	trace.Install(logger)
	t.Cleanup(func() {
		logger.Close()
		trace.Install(nil)
	})
	workspace := "/tmp/w31/project"
	traceToolStarted("t1", workspace, event.ToolStarted{
		ID: "call-1", Tool: "run_shell", Mode: "mutating",
		Args: "cd /tmp/w31/project && bun test",
	})
	code := 1
	traceToolFinished("t1", event.ToolFinished{
		ID: "call-1", Name: "run_shell", OK: false, ExitCode: &code,
		Error: "Expected 2 received 3", Duration: 12 * time.Millisecond,
	})
	traceToolFinished("t1", event.ToolFinished{ID: "call-2", Name: "read_file", OK: true})
	out := buf.String()
	for _, want := range []string{
		"info tool started turn=t1 name=run_shell mode=mutating call_id=call-1 args=cd . && bun test",
		"error tool finished turn=t1 name=run_shell call_id=call-1 ok=false exit_code=1 ms=12 error=Expected 2 received 3",
		"info tool finished turn=t1 name=read_file call_id=call-2 ok=true",
	} {
		if !containsAll(out, want) {
			t.Fatalf("trace misses %q:\n%s", want, out)
		}
	}
}

// containsAll checks every word of the expected fragment appears in one line.
func containsAll(text, fragment string) bool {
	for _, line := range splitLines(text) {
		ok := true
		for _, part := range splitFields(fragment) {
			if !stringsContains(line, part) {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

func splitLines(text string) []string  { return splitOn(text, "\n") }
func splitFields(text string) []string { return splitOn(text, " ") }
func splitOn(text, sep string) []string {
	var out []string
	start := 0
	for i := 0; i+len(sep) <= len(text); i++ {
		if text[i:i+len(sep)] == sep {
			out = append(out, text[start:i])
			start = i + len(sep)
			i += len(sep) - 1
		}
	}
	return append(out, text[start:])
}

func stringsContains(haystack, needle string) bool {
	if needle == "" {
		return true
	}
	for i := 0; i+len(needle) <= len(haystack); i++ {
		if haystack[i:i+len(needle)] == needle {
			return true
		}
	}
	return false
}

func TestW31ActionExitCodeReachesTrajectoryAndSessionJSON(t *testing.T) {
	code := 2
	row := store.ActionRow{
		Seq: 3, Tool: "run_shell", Kind: "command", Args: []byte(`{"cmd":"cd /tmp/w31/project && bun test"}`),
		Output: "exit_code: 2\nfail", ExitCode: &code, DurationMS: 17,
	}
	events := buildTrajectory(nil, []store.ActionRow{row}, nil)
	if len(events) != 1 || events[0].ExitCode == nil || *events[0].ExitCode != 2 {
		t.Fatalf("trajectory tool event lost the exit code: %+v", events)
	}
	if events[0].DurationMS == nil || *events[0].DurationMS != 17 {
		t.Fatalf("trajectory duration %v, want 17", events[0].DurationMS)
	}
	action := pageActionRows([]store.ActionRow{row}, "/tmp/w31/project")[0]
	if action.ExitCode != 2 {
		t.Fatalf("session action exit code %v", action.ExitCode)
	}
	if action.Command != "cd . && bun test" {
		t.Fatalf("session action command %q, want the workspace as .", action.Command)
	}
}

func TestW31SSEFrameCarriesToolModeAndExitCode(t *testing.T) {
	code := 1
	started, err := json.Marshal(event.ToolStarted{ID: "c1", Tool: "run_shell", Mode: "readonly", Args: "go test ./..."})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(started), `"mode":"readonly"`) || !strings.Contains(string(started), `"args":"go test ./..."`) {
		t.Fatalf("tool_started frame misses mode/args: %s", started)
	}
	finished, err := json.Marshal(event.ToolFinished{ID: "c1", Name: "run_shell", OK: false, ExitCode: &code, Error: "FAIL", Duration: 0})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(finished), `"exit_code":1`) || !strings.Contains(string(finished), `"name":"run_shell"`) {
		t.Fatalf("tool_finished frame misses the exit code: %s", finished)
	}
}
