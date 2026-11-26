package event

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/interaction"
)

func sampleStats() Stats {
	return Stats{
		Steps: 2, Rejects: 1, OutsidePlan: 3, MCPCalls: 4, ReasoningTokens: 5,
		MaxStep: 1500 * time.Millisecond, PromptTokens: 1200, CompletionTokens: 34,
		ModelTime: 2500 * time.Millisecond, ToolTime: 500 * time.Millisecond,
		Intent:  "act",
		Serving: Model{Name: "default", ID: "served", Role: "main", Remote: true},
		Pricing: Pricing{Remote: true, PriceIn: 0.5, PriceOut: 1.5},
	}
}

func samples() []Event {
	return []Event{
		TurnStarted{Session: "s1", Intent: "act", Model: "m", Role: "main", Remote: true},
		Busy{ID: "b1", Label: "thinking", On: true},
		TextDelta{Text: "hello "},
		AnswerEnded{Text: "hello world", Kind: AnswerFinal},
		ToolStarted{ID: "t1", Tool: "read_file", Summary: "read_file a.go", InPlan: true},
		ToolFinished{ID: "t1", OK: true, Summary: "read_file a.go", Meta: "12 lines", Duration: 1250 * time.Millisecond},
		ToolRejected{ID: "t2", Tool: "write_file", Reason: "outside the plan"},
		PlanShown{Plan: Plan{Summary: "plan: add a file", Preview: "docs: add notes", Steps: []string{"add notes"}, Files: []string{"docs/a.md"}, Commands: []string{"go test ./..."}, MCPTools: []string{"srv:write"}, AbsolutePaths: []string{"/tmp/project"}}},
		ConfirmRequired{Question: interaction.Question{Kind: interaction.PlanApproval, Title: "plan: add a file", Detail: "docs: add notes", Choices: []interaction.Choice{interaction.ChoiceApprove, interaction.ChoiceReject}}},
		DiffStat{Files: []string{" a.go | 2 ++", " b.go | 1 -"}},
		FileChanged{Path: "a.go", Kind: "write", Additions: 2, Deletions: 1},
		StatsReady{Stats: sampleStats()},
		Notice{Level: LevelWarn, Text: "not verified: x"},
		TurnEnded{Status: StatusFinished, ExitCode: 0},
	}
}

// TestJSONRoundTripPerType encodes each event type, checks the version stamp and
// the stable type name, then decodes it back to an equal value.
func TestJSONRoundTripPerType(t *testing.T) {
	seen := make(map[string]bool)
	for _, e := range samples() {
		name := Type(e)
		if name == "" {
			t.Fatalf("empty type for %T", e)
		}
		if seen[name] {
			t.Fatalf("duplicate type %q", name)
		}
		seen[name] = true
		raw, err := Marshal(e)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var env struct {
			Version int             `json:"version"`
			Type    string          `json:"type"`
			Data    json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(raw, &env); err != nil {
			t.Fatalf("%s: decode raw: %v", name, err)
		}
		if env.Version != Version {
			t.Fatalf("%s: version %d want %d", name, env.Version, Version)
		}
		if env.Type != name {
			t.Fatalf("%s: type %q want %q", name, env.Type, name)
		}
		if len(env.Data) == 0 {
			t.Fatalf("%s: missing data", name)
		}
		got, err := Unmarshal(raw)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if reflect.TypeOf(got) != reflect.TypeOf(e) {
			t.Fatalf("%s: decoded %T", name, got)
		}
		if !reflect.DeepEqual(got, e) {
			t.Fatalf("%s: round trip %#v want %#v", name, got, e)
		}
	}
	if len(seen) != 14 {
		t.Fatalf("covered %d event types", len(seen))
	}
}

func TestJSONRejectsBadStreams(t *testing.T) {
	if _, err := Marshal(nil); !errors.Is(err, ErrNilEvent) {
		t.Fatalf("nil: %v", err)
	}
	if _, err := Unmarshal([]byte(`{"version":2,"type":"busy","data":{}}`)); !errors.Is(err, ErrUnknownVersion) {
		t.Fatalf("version: %v", err)
	}
	if _, err := Unmarshal([]byte(`{"version":1,"type":"nope","data":{}}`)); !errors.Is(err, ErrUnknownType) {
		t.Fatalf("type: %v", err)
	}
	if _, err := Unmarshal([]byte(`not json`)); err == nil {
		t.Fatal("bad json accepted")
	}
	if _, err := Unmarshal([]byte(`{"version":1,"type":"busy","data":"wrong"}`)); err == nil {
		t.Fatal("bad data accepted")
	}
}
