package ui

import (
	"context"
	"strings"
	"testing"
)

// TestRemoteConfirmNeverAutoAnsweredByApproveAll drives the real terminal
// interactor's remote prompt under approve-all state (the terminal /yes
// predicate or a configured all_safe mode): the question must reach the line
// reader, and only the typed answer decides it.
func TestRemoteConfirmNeverAutoAnsweredByApproveAll(t *testing.T) {
	for _, name := range []string{"approve-all", "all_safe"} {
		t.Run(name, func(t *testing.T) {
			script := &lineScript{lines: []string{"n\n"}}
			in := NewInteractor(InteractorOptions{
				AutoApprove: func() bool { return true },
				LineReader:  script.read,
			})
			ok, err := in.AskRemote(context.Background(), "example.test", false)
			if err != nil {
				t.Fatal(err)
			}
			if ok {
				t.Fatal("approve-all state approved the remote confirmation (the C1 leak)")
			}
			if len(script.prompts) != 1 || !strings.Contains(script.prompts[0], "this sends your prompts and file contents to example.test") {
				t.Fatalf("prompts %v, want exactly the remote prompt", script.prompts)
			}
		})
	}
}

// TestRemoteConfirmExplicitYesStillApproves keeps the explicit y answer under
// approve-all state, so removing the auto-answer does not block a user who
// reads and accepts the question.
func TestRemoteConfirmExplicitYesStillApproves(t *testing.T) {
	script := &lineScript{lines: []string{"y\n"}}
	in := NewInteractor(InteractorOptions{AutoApprove: func() bool { return true }, LineReader: script.read})
	ok, err := in.AskRemote(context.Background(), "example.test", false)
	if err != nil || !ok {
		t.Fatalf("explicit yes: ok=%v err=%v", ok, err)
	}
	if len(script.prompts) != 1 {
		t.Fatalf("prompts %v", script.prompts)
	}
}
