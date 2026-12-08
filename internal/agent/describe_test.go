package agent

import (
	"context"
	"io"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// describeRun runs one act turn without a plan requirement (act at low effort).
func describeRun(t *testing.T, rec *offerRecorder, sink event.Sink) (*clarifyRecorder, error) {
	t.Helper()
	g, err := safety.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	store := &clarifyRecorder{}
	cfg := Config{
		Client: rec.client(t), Tools: tools.NewRegistry(g, io.Discard, nil, nil, nil),
		Confirmer: &clarifyConfirm{stubConfirm: stubConfirm{d: interaction.Approve}}, Recorder: store,
		Out: io.Discard, Err: io.Discard, MaxSteps: 8, Intent: "act", Clarify: true, Sink: sink,
	}
	err = testRun(context.Background(), cfg, "sys", "write a note")
	return store, err
}

// TestClarifyGoneAfterAMutatingCall: ask_clarification stays offered after a
// read-only call and leaves the tools array after the first call that changes
// something.
func TestClarifyGoneAfterAMutatingCall(t *testing.T) {
	rec := &offerRecorder{replies: []string{
		chatCall("l1", "list_dir", `{"path":"."}`),
		chatCall("w1", "write_file", `{"path":"note.txt","content":"hi"}`),
		chatCall("f1", "finish", `{"summary":"done"}`),
	}}
	if _, err := describeRun(t, rec, nil); err != nil {
		t.Fatal(err)
	}
	rec.mu.Lock()
	seen := append([][]string(nil), rec.seen...)
	rec.mu.Unlock()
	if len(seen) != 3 {
		t.Fatalf("%d model calls, want 3", len(seen))
	}
	if !offered(seen[0]) || !offered(seen[1]) {
		t.Fatalf("clarify not offered before the write: %v", seen[:2])
	}
	if offered(seen[2]) {
		t.Fatalf("clarify still offered after the write: %v", seen[2])
	}
}

// TestToolStartedCarriesTheDescription: the model's description reaches the
// tool_started event cleaned and masked; a call without one carries none.
func TestToolStartedCarriesTheDescription(t *testing.T) {
	key := "sk-" + strings.Repeat("Q7", 20)
	rec := &offerRecorder{replies: []string{
		chatCall("l1", "list_dir", `{"path":".","description":"  Inspect repo\nlayout with `+key+`  "}`),
		chatCall("l2", "list_dir", `{"path":"sub"}`),
		chatCall("f1", "finish", `{"summary":"done"}`),
	}}
	sink := &noticeSink{}
	store, err := describeRun(t, rec, sink)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	sink.mu.Lock()
	for _, e := range sink.events {
		if s, ok := e.(event.ToolStarted); ok {
			got[s.ID] = s.Description
		}
	}
	sink.mu.Unlock()
	if d := got["l1"]; !strings.HasPrefix(d, "Inspect repo layout with ") || strings.Contains(d, key) || strings.Contains(d, "\n") {
		t.Fatalf("l1 description %q", d)
	}
	if d, ok := got["l2"]; !ok || d != "" {
		t.Fatalf("l2 description %q (seen %v), want empty", d, ok)
	}
	// The stored action keeps the call's arguments, description included.
	store.mu.Lock()
	defer store.mu.Unlock()
	found := false
	for _, a := range store.actions {
		if a.ToolCallID == "l1" && strings.Contains(string(a.Args), "Inspect repo") {
			found = true
		}
	}
	if !found {
		t.Fatal("the stored action lost the description")
	}
}
