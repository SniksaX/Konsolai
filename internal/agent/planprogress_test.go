package agent

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
)

const twoStepPlanJSON = `{"summary":"add the loader","steps":["write loader.go","write loader_test.go"],"files":["loader.go","loader_test.go"],"commands":[]}`

// chatCalls is one model reply with several tool calls, given as id, name,
// arguments triples.
func chatCalls(calls ...[3]string) string {
	parts := make([]string, 0, len(calls))
	for _, c := range calls {
		a, _ := json.Marshal(c[2])
		parts = append(parts, `{"id":"`+c[0]+`","type":"function","function":{"name":"`+c[1]+`","arguments":`+string(a)+`}}`)
	}
	return `{"choices":[{"message":{"role":"assistant","tool_calls":[` + strings.Join(parts, ",") + `]}}],"usage":{"prompt_tokens":5,"completion_tokens":2}}`
}

func offersProgress(names []string) bool {
	for _, n := range names {
		if n == PlanProgressToolName {
			return true
		}
	}
	return false
}

func planProgressEvents(s *reasoningSink) []event.PlanProgress {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []event.PlanProgress
	for _, e := range s.events {
		if p, ok := e.(event.PlanProgress); ok {
			out = append(out, p)
		}
	}
	return out
}

// TestPlanProgressOfferedOnlyAfterApproval: plan_progress is absent before the
// plan and offered on every step after it is approved; approval marks step 1
// in progress, a reported step reaches the live sink, an unknown step and an
// unknown status are rejected.
func TestPlanProgressOfferedOnlyAfterApproval(t *testing.T) {
	rec := &offerRecorder{replies: []string{
		chatCall("p1", "propose_plan", twoStepPlanJSON),
		chatCall("g1", PlanProgressToolName, `{"step":1,"status":"done","description":"Loader written"}`),
		chatCalls(
			[3]string{"g2", PlanProgressToolName, `{"step":3,"status":"done"}`},
			[3]string{"g3", PlanProgressToolName, `{"step":2,"status":"finished"}`},
			[3]string{"g4", PlanProgressToolName, `{"step":2,"status":"skipped","extra":1}`},
		),
		chatCall("f1", "finish", `{"summary":"done"}`),
	}}
	sink := &reasoningSink{}
	store, err := clarifyRun(t, rec, &clarifyConfirm{stubConfirm: stubConfirm{d: interaction.Approve}}, false, sink)
	if err != nil {
		t.Fatal(err)
	}
	rec.mu.Lock()
	seen := append([][]string(nil), rec.seen...)
	rec.mu.Unlock()
	if len(seen) != 4 {
		t.Fatalf("%d model calls, want 4", len(seen))
	}
	if offersProgress(seen[0]) {
		t.Fatalf("plan_progress offered before the plan: %v", seen[0])
	}
	for i, names := range seen[1:] {
		if !offersProgress(names) {
			t.Fatalf("step %d after approval misses plan_progress: %v", i+2, names)
		}
	}
	got := planProgressEvents(sink)
	want := []event.PlanProgress{{Step: 1, Status: "in_progress"}, {Step: 1, Status: "done", Note: "Loader written"}}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("plan_progress events %+v, want %+v", got, want)
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	reasons := map[string]string{}
	for _, a := range store.actions {
		if a.Tool == PlanProgressToolName {
			reasons[a.ToolCallID] = a.Output
		}
	}
	if reasons["g1"] != "step 1 done" {
		t.Fatalf("g1 reply %q", reasons["g1"])
	}
	if !strings.Contains(reasons["g2"], "unknown step 3") {
		t.Fatalf("g2 reply %q, want unknown step", reasons["g2"])
	}
	if !strings.Contains(reasons["g3"], "status must be") {
		t.Fatalf("g3 reply %q, want a status error", reasons["g3"])
	}
	if !strings.HasPrefix(reasons["g4"], "error:") {
		t.Fatalf("g4 reply %q, want an unknown-field error", reasons["g4"])
	}
}

// TestPlanProgressSilentForTerminalSinks: a terminal sink never gets a
// plan_progress event, and a call before any plan is rejected.
func TestPlanProgressSilentForTerminalSinks(t *testing.T) {
	rec := &offerRecorder{replies: []string{
		chatCall("g0", PlanProgressToolName, `{"step":1,"status":"done"}`),
		chatCall("p1", "propose_plan", twoStepPlanJSON),
		chatCall("g1", PlanProgressToolName, `{"step":1,"status":"done"}`),
		chatCall("f1", "finish", `{"summary":"done"}`),
	}}
	sink := &noticeSink{}
	store, err := clarifyRun(t, rec, &clarifyConfirm{stubConfirm: stubConfirm{d: interaction.Approve}}, false, sink)
	if err != nil {
		t.Fatal(err)
	}
	sink.mu.Lock()
	for _, e := range sink.events {
		if _, ok := e.(event.PlanProgress); ok {
			t.Fatalf("terminal sink got %+v", e)
		}
	}
	sink.mu.Unlock()
	store.mu.Lock()
	defer store.mu.Unlock()
	for _, a := range store.actions {
		if a.ToolCallID == "g0" && !strings.Contains(a.Output, "only available after a plan is approved") {
			t.Fatalf("g0 reply %q", a.Output)
		}
	}
}
