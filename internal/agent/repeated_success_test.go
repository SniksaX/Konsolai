package agent

import (
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/llm"
)

const alreadyRan = "this command already ran at step 1 with exit 0, and it is not run again while nothing changed"

// TestRepeatedSuccessfulCommandIsAnswered: a command identical (or identical
// after whitespace) to one that already succeeded this turn does not run
// again; the result says so and shows the output of that run, without the advice
// to finish, and the row is rejected with that reason.
func TestRepeatedSuccessfulCommandIsAnswered(t *testing.T) {
	rec := &event.Recorder{}
	_, rep, err := setupCfg(t, []llm.Message{
		assistant(call("1", "run_shell", `{"cmd":"echo  ok"}`)),
		assistant(call("2", "run_shell", `{"cmd":"echo ok"}`)),
		assistant(call("3", "run_shell", `{"cmd":" echo   ok "}`)),
		assistant(call("4", "finish", `{"summary":"done"}`)),
	}, nil, Config{Sink: rec, MaxSteps: 6})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"2", "3"} {
		if got := rep.toolContent(id); !strings.Contains(got, alreadyRan) {
			t.Fatalf("call %s result %q", id, got)
		}
	}
	if got := rep.toolContent("2"); strings.Contains(got, "finish") || !strings.HasSuffix(got, "The last lines of its output then:\nok") {
		t.Errorf("the model reads %q", got)
	}
	got := rejectedEvents(rec)
	if len(got) != 2 || got[0].Reason != alreadyRan || !got[0].Repeated {
		t.Fatalf("tool_rejected %+v", got)
	}
	if strings.Contains(rep.toolContent("3"), "already failed") {
		t.Fatalf("a repeated success reads as a failure: %q", rep.toolContent("3"))
	}
}

// Space in quotes is part of an argument, so that is another command.
func TestRepeatedCommandWithOtherQuotedSpaceRuns(t *testing.T) {
	_, rep, err := setupCfg(t, []llm.Message{
		assistant(call("1", "run_shell", `{"cmd":"bash -c 'echo ok' 'a b'"}`)),
		assistant(call("2", "run_shell", `{"cmd":"bash -c 'echo ok' 'a  b'"}`)),
		assistant(call("3", "finish", `{"summary":"done"}`)),
	}, nil, Config{MaxSteps: 6})
	if err != nil {
		t.Fatal(err)
	}
	if got := rep.toolContent("2"); strings.Contains(got, "already ran") {
		t.Errorf("another argument was refused: %q", got)
	}
}

// TestRepeatedCommandRunsAfterAFileChange: a write in between makes the same
// command a new check (tests after an edit, by a tool or a shell command),
// and a failed command may be retried as before.
func TestRepeatedCommandRunsAfterAFileChange(t *testing.T) {
	rec := &event.Recorder{}
	_, rep, err := setupCfg(t, []llm.Message{
		assistant(call("1", "run_shell", `{"cmd":"echo ok"}`)),
		assistant(call("2", "write_file", `{"path":"a.txt","content":"x"}`)),
		assistant(call("3", "run_shell", `{"cmd":"echo ok"}`)),
		assistant(call("4", "run_shell", `{"cmd":"exit 1"}`)),
		assistant(call("5", "run_shell", `{"cmd":"exit 1"}`)),
		assistant(call("6", "run_shell", `{"cmd":"sed -i s/x/y/ a.txt"}`)),
		assistant(call("7", "run_shell", `{"cmd":"echo ok"}`)),
		assistant(call("8", "finish", `{"summary":"done"}`)),
	}, nil, Config{Sink: rec, MaxSteps: 10})
	if err != nil {
		t.Fatal(err)
	}
	if got := rep.toolContent("3"); strings.Contains(got, "already ran") {
		t.Fatalf("the rerun after a write was refused: %q", got)
	}
	if got := rep.toolContent("5"); strings.Contains(got, "already ran") {
		t.Fatalf("a failed command retry was refused: %q", got)
	}
	if got := rep.toolContent("7"); strings.Contains(got, "already ran") {
		t.Fatalf("the rerun after a shell edit was refused: %q", got)
	}
	if got := rejectedEvents(rec); len(got) != 0 {
		t.Fatalf("tool_rejected %+v", got)
	}
}

// TestRepeatedCheckRunsAfterAnotherCommand: a command can change files in ways
// that its text does not show, so the same check may run again after it.
func TestRepeatedCheckRunsAfterAnotherCommand(t *testing.T) {
	_, rep, err := setupCfg(t, []llm.Message{
		assistant(call("1", "run_shell", `{"cmd":"bash -c 'echo ok'"}`)),
		assistant(call("2", "run_shell", `{"cmd":"python3 -c 'open(\"b.txt\",\"w\").write(\"x\")' || true"}`)),
		assistant(call("3", "run_shell", `{"cmd":"bash -c 'echo ok'"}`)),
		assistant(call("4", "run_shell", `{"cmd":"cat b.txt"}`)),
		assistant(call("5", "run_shell", `{"cmd":"bash -c 'echo ok'"}`)),
		assistant(call("6", "finish", `{"summary":"done"}`)),
	}, nil, Config{MaxSteps: 8})
	if err != nil {
		t.Fatal(err)
	}
	if got := rep.toolContent("3"); strings.Contains(got, "already ran") {
		t.Errorf("the check after another command was refused: %q", got)
	}
	if got := rep.toolContent("5"); !strings.Contains(got, "already ran") {
		t.Errorf("the check after a look ran again: %q", got)
	}
}

// TestRepeatedCommandShowsItsOutput: exit 0 can hide that the app does not work,
// so the model gets the last lines of the run, and no more than the end.
func TestRepeatedCommandShowsItsOutput(t *testing.T) {
	long := `{"cmd":"seq 1 40; echo 'GET / 500'"}`
	_, rep, err := setupCfg(t, []llm.Message{
		assistant(call("1", "run_shell", long)),
		assistant(call("2", "run_shell", long)),
		assistant(call("3", "run_shell", `{"cmd":"true"}`)),
		assistant(call("4", "run_shell", `{"cmd":"true"}`)),
		assistant(call("5", "finish", `{"summary":"done"}`)),
	}, nil, Config{MaxSteps: 8})
	if err != nil {
		t.Fatal(err)
	}
	if got := rep.toolContent("2"); !strings.HasSuffix(got, "\n34\n35\n36\n37\n38\n39\n40\nGET / 500") || strings.Contains(got, "\n33\n") || strings.Contains(got, "exit_code") {
		t.Errorf("the output of the first run: %q", got)
	}
	if got := rep.toolContent("4"); !strings.HasSuffix(got, "It had no output then.") {
		t.Errorf("a run without output: %q", got)
	}
}
