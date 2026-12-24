package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/llm"
)

// TestLocalServiceFailureDetection pins the B6 fixture shapes: the hint fires for
// a refused LOCAL service and never for a remote host or an unrelated failure.
func TestLocalServiceFailureDetection(t *testing.T) {
	cases := []struct {
		name string
		out  string
		want string // "" means no hint
	}{
		{"go dial refused", "dial tcp 127.0.0.1:5432: connect: connection refused", "127.0.0.1:5432"},
		{"econnrefused", "Error: connect ECONNREFUSED 127.0.0.1:6379", "127.0.0.1:6379"},
		{"postgres localhost", "could not connect to server: Connection refused\n\tIs the server running on host \"localhost\" (::1) and accepting\n\tTCP/IP connections on port 5432?", "localhost:5432"},
		{"ipv6 loopback port", "connection refused on [::1]:8529", "::1:8529"},
		{"remote host is not a local service", "dial tcp 203.0.113.9:443: connect: connection refused", ""},
		{"plain failing test", "--- FAIL: TestThing (0.00s)", ""},
		{"timeout is not a refused connection", "dial tcp 127.0.0.1:5432: i/o timeout", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := LocalServiceFailure(tc.out)
			if tc.want == "" {
				if ok {
					t.Fatalf("unexpected hint %q for %q", got, tc.out)
				}
				return
			}
			if !ok || got != tc.want {
				t.Fatalf("hint %q ok=%v, want %q for %q", got, ok, tc.want, tc.out)
			}
		})
	}
}

// hintConfirm is the fake frontend that records the ONE local-service question.
type hintConfirm struct {
	stubConfirm
	decision ServiceHintDecision
	asked    int
	cmd      string
	hostPort string
}

func (h *hintConfirm) ConfirmServiceHint(cmd, hostPort string) (ServiceHintDecision, error) {
	h.asked++
	h.cmd, h.hostPort = cmd, hostPort
	return h.decision, nil
}

// failingServiceShell is the check command: a real shell call that writes one
// marker and fails with connection-refused output for a local port.
func failingServiceShell(id string) llm.Message {
	const cmd = "echo run >> attempts.txt; echo dial tcp 127.0.0.1:5432: connect: connection refused; exit 1"
	return assistant(call(id, "run_shell", `{"command":"`+cmd+`"}`))
}

// TestLocalServiceHintAsksOnceAndDoesNotRetry drives the real agent loop: the
// failed check asks exactly ONE question, and a "continue" answer never re-runs
// the command or changes the recorded exit status.
func TestLocalServiceHintAsksOnceAndDoesNotRetry(t *testing.T) {
	confirm := &hintConfirm{stubConfirm: stubConfirm{d: 0}}
	root, _, err := setupCfg(t, []llm.Message{
		failingServiceShell("1"),
		assistant(call("2", "finish", `{"summary":"checked the service"}`)),
	}, confirm, Config{Intent: "act"})
	if err != nil {
		t.Fatalf("turn error: %v", err)
	}
	if confirm.asked != 1 {
		t.Fatalf("the local-service question was asked %d times, want one", confirm.asked)
	}
	if confirm.hostPort != "127.0.0.1:5432" || !strings.Contains(confirm.cmd, "attempts.txt") {
		t.Fatalf("question names cmd=%q host=%q", confirm.cmd, confirm.hostPort)
	}
	body, err := os.ReadFile(filepath.Join(root, "attempts.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if lines := strings.Count(string(body), "run"); lines != 1 {
		t.Fatalf("the failed check ran %d times, want one (no blind retry): %q", lines, body)
	}
}

// TestLocalServiceHintRetryRunsTheCheckOnce proves the explicit retry answer
// re-runs the command exactly once, still with a single question.
func TestLocalServiceHintRetryRunsTheCheckOnce(t *testing.T) {
	confirm := &hintConfirm{stubConfirm: stubConfirm{d: 0}, decision: ServiceHintRetry}
	st := &Stats{}
	const cmd = "sh check.sh attempts.txt"
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "check.sh"), []byte("echo run >> attempts.txt; test $(wc -l < attempts.txt) = 2 && exit 0; echo dial tcp 127.0.0.1:5432: connect: connection refused; exit 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := runIn(t, root, []llm.Message{
		assistant(call("1", "run_shell", `{"command":"`+cmd+`"}`)),
		assistant(call("2", "finish", `{"summary":"checked the service"}`)),
	}, confirm, Config{Intent: "act", Stats: st})
	if err != nil {
		t.Fatalf("turn error: %v", err)
	}
	if st.LastCheck == nil || st.LastCheck.ExitCode != 0 {
		t.Errorf("the last check is not the one after the retry: %+v", st.LastCheck)
	}
	if confirm.asked != 1 {
		t.Fatalf("asked %d times, want one", confirm.asked)
	}
	body, err := os.ReadFile(filepath.Join(root, "attempts.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if lines := strings.Count(string(body), "run"); lines != 2 {
		t.Fatalf("retry ran the check %d times, want two (original+retry): %q", lines, body)
	}
}
