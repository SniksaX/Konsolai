package web

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
)

// TestActiveTurnCarriesThePlanAndItsProgress: the discovery view gets the
// shown plan and each reported step next to pending_question, with the times a
// step started and ended; a turn with no reported step carries neither field,
// and a new plan clears the old progress.
func TestActiveTurnCarriesThePlanAndItsProgress(t *testing.T) {
	lt := &liveTurn{id: "t1", session: "s1", startedAt: time.Now()}
	empty, err := json.Marshal(lt.view())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(empty), `"plan`) {
		t.Fatalf("a turn without a plan carries plan fields: %s", empty)
	}
	lt.updateProgress(func(p *activeProgress) {
		p.showPlan(event.Plan{Summary: "add the loader", Steps: []string{"write loader.go", "test it"}})
	})
	if plan, steps := lt.progress.Load().planSnapshot(); plan != nil || steps != nil {
		t.Fatalf("a shown plan without a reported step is published: %+v %+v", plan, steps)
	}
	lt.updateProgress(func(p *activeProgress) { p.reportStep(event.PlanProgress{Step: 1, Status: "in_progress"}, "t-1") })
	lt.updateProgress(func(p *activeProgress) {
		p.reportStep(event.PlanProgress{Step: 1, Status: "done", Note: "Loader written"}, "t-2")
	})
	lt.updateProgress(func(p *activeProgress) { p.reportStep(event.PlanProgress{Step: 2, Status: "in_progress"}, "t-3") })
	raw, err := json.Marshal(lt.view())
	if err != nil {
		t.Fatal(err)
	}
	var view struct {
		PendingQuestion json.RawMessage `json:"pending_question"`
		Plan            *activePlanJSON `json:"plan"`
		PlanProgress    []planStepJSON  `json:"plan_progress"`
	}
	if err := json.Unmarshal(raw, &view); err != nil {
		t.Fatal(err)
	}
	if view.Plan == nil || view.Plan.Summary != "add the loader" || len(view.Plan.Steps) != 2 {
		t.Fatalf("plan %+v", view.Plan)
	}
	want := []planStepJSON{
		{Step: 1, Status: "done", Note: "Loader written", StartedAt: "t-1", EndedAt: "t-2"},
		{Step: 2, Status: "in_progress", StartedAt: "t-3"},
	}
	if len(view.PlanProgress) != 2 || view.PlanProgress[0] != want[0] || view.PlanProgress[1] != want[1] {
		t.Fatalf("plan_progress %+v, want %+v", view.PlanProgress, want)
	}
	lt.updateProgress(func(p *activeProgress) { p.showPlan(event.Plan{Summary: "second plan", Steps: []string{"x"}}) })
	if _, steps := lt.progress.Load().planSnapshot(); steps != nil {
		t.Fatalf("a new plan kept the old progress: %+v", steps)
	}
}

// TestPlanProgressNoteIsMasked: a key in the step's note never reaches the page.
func TestPlanProgressNoteIsMasked(t *testing.T) {
	key := "sk-" + strings.Repeat("Q7", 20)
	masked, ok := maskLiveEvent(event.PlanProgress{Step: 1, Status: "done", Note: "used " + key}).(event.PlanProgress)
	if !ok {
		t.Fatal("maskLiveEvent changed the event type")
	}
	if strings.Contains(masked.Note, key) || !strings.HasPrefix(masked.Note, "used ") {
		t.Fatalf("note %q", masked.Note)
	}
}
