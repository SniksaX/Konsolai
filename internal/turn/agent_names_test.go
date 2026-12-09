package turn

import (
	"context"
	"testing"

	"github.com/SniksaX/Konsolai/internal/event"
)

// renameSink records the rename function the runner hands a live frontend.
type renameSink struct {
	rename func(agent, name string) (string, error)
}

func (s *renameSink) Emit(event.Event) {}

func (s *renameSink) AttachScoutRename(fn func(agent, name string) (string, error)) { s.rename = fn }

// TestScoutNamesPerSession: scouts get names, a rename shows in /agents rows,
// a name stays unique across the turns of one session, and a live sink gets
// the rename function. The id stays the key.
func TestScoutNamesPerSession(t *testing.T) {
	model := &scoutModel{}
	r, svc, dir := scoutRunner(t, model, &countConfirm{}, true)
	sink := &renameSink{}
	r.Sink = sink
	res := r.RunTurn(context.Background(), Request{Text: "map the project with scouts", Intent: "act", Cwd: dir, New: true})
	if res.ExitCode != 0 {
		t.Fatalf("exit %d", res.ExitCode)
	}
	_, finished := r.Scouts()
	if len(finished) != 2 {
		t.Fatalf("finished %+v", finished)
	}
	for _, f := range finished {
		if f.Name == "" {
			t.Fatalf("scout %s has no name", f.ID)
		}
	}
	// The stored runs carry the name and effort they ran with (0021).
	stored, err := svc.ListAgentRuns(context.Background(), res.SessionID)
	if err != nil || len(stored) != 2 {
		t.Fatalf("stored runs %+v err %v", stored, err)
	}
	for _, run := range stored {
		if run.Name == "" || run.Effort != "medium" {
			t.Fatalf("stored run %s name %q effort %q", run.Agent, run.Name, run.Effort)
		}
	}
	if sink.rename == nil {
		t.Fatal("live sink got no rename function")
	}
	if got, err := r.RenameScout("a1", "Main Finder"); err != nil || got != "main-finder" {
		t.Fatalf("rename = %q %v", got, err)
	}
	if _, err := r.RenameScout("a2", "main-finder"); err == nil {
		t.Fatal("duplicate name accepted")
	}
	if _, err := r.RenameScout("a9", "x"); err == nil {
		t.Fatal("unknown agent renamed")
	}
	_, finished = r.Scouts()
	for _, f := range finished {
		if f.ID == "a1" && f.Name != "main-finder" {
			t.Fatalf("a1 row name %q", f.Name)
		}
	}
	if got, err := sink.rename("a2", "second"); err != nil || got != "second" {
		t.Fatalf("sink rename = %q %v", got, err)
	}
	// The name set is the session's: the next turn of the same session gets
	// the same set (so names stay unique), another session a fresh one.
	r.scoutMu.Lock()
	same := r.agentNamesLocked(res.SessionID)
	other := r.agentNamesLocked("another-session")
	r.scoutMu.Unlock()
	if same.Name("a1") != "main-finder" || other.Name("a1") != "" {
		t.Fatalf("session scoping: same %q other %q", same.Name("a1"), other.Name("a1"))
	}
}
