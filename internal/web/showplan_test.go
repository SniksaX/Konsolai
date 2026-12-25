package web

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/interaction"
)

// The page gets the plan in the frame and after a reload, a change needs a text,
// and an answered plan is gone from the replay.
func TestShowPlanFrame(t *testing.T) {
	q := interaction.ShowPlanQuestion(interaction.PlanCard{Title: "A to-do app", Why: "small", NeedsNetwork: true, Because: interaction.BecauseNewProject,
		Steps: []interaction.PlanStep{{What: "Server", How: "Express"}, {What: "Tests", How: "Vitest"}}})
	lt := &liveTurn{id: "t", cancelC: make(chan struct{}), subs: map[chan struct{}]struct{}{}}
	got := make(chan interaction.Answer, 1)
	go func() {
		a, _ := (&webTransport{turn: lt}).Ask(context.Background(), q)
		got <- a
	}()
	var id string
	var raw json.RawMessage
	for i := 0; i < 1000 && raw == nil; i++ {
		time.Sleep(time.Millisecond)
		lt.mu.Lock()
		for id = range lt.pending {
			raw = lt.pendingQuestionJSONLocked()
		}
		lt.mu.Unlock()
	}
	var reloaded map[string]any
	if err := json.Unmarshal(raw, &reloaded); err != nil {
		t.Fatal(err)
	}
	live := frameData(t, lt, "question")
	want := map[string]any{"title": "A to-do app", "why": "small", "needs_network": true, "because": "this is a new project",
		"steps": []any{map[string]any{"what": "Server", "how": "Express"}, map[string]any{"what": "Tests", "how": "Vitest"}}}
	for name, data := range map[string]map[string]any{"frame": live, "reload": reloaded} {
		if data["kind"] != "show_plan" || !reflect.DeepEqual(data["plan"], want) {
			t.Errorf("%s: %v", name, data)
		}
	}
	if s := string(raw); !strings.Contains(s, "Build it") || !strings.Contains(s, "Change something") || !strings.Contains(s, "Stop") {
		t.Errorf("labels: %s", s)
	}
	if code, _ := lt.answer(id, interaction.Answer{Choice: interaction.ChoiceChange, Text: " "}); code == 204 {
		t.Fatal("a change without a text was taken")
	}
	if code, why := lt.answer(id, interaction.Answer{Choice: interaction.ChoiceChange, Text: "use Go"}); code != 204 {
		t.Fatal(why)
	}
	if a := <-got; a.Choice != interaction.ChoiceChange || a.Text != "use Go" {
		t.Errorf("%+v", a)
	}
	if data := frameData(t, lt, "question_ended"); data["question_id"] != id {
		t.Errorf("end frame %v", data)
	}
	if data := frameData(t, lt, "question"); data["plan"] != nil {
		t.Errorf("the replay still has the plan: %v", data)
	}
}
