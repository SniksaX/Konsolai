package web

import (
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/store"
)

// v0.7.2: a user message, a context message and an assistant message with no
// recorded provider call take their start from the stored row time; an
// assistant message backed by a call keeps the call's start.
func TestV072TrajectoryMessageStartFromCreatedAt(t *testing.T) {
	userAt := time.Date(2026, 12, 5, 9, 0, 1, 0, time.UTC)
	callAt := time.Date(2026, 12, 5, 9, 0, 2, 0, time.UTC)
	finalAt := time.Date(2026, 12, 5, 9, 0, 9, 0, time.UTC)
	msgs := []store.Message{
		{Seq: 1, Role: "user", Content: "add a module", CreatedAt: userAt},
		{Seq: 2, Role: "system", Content: "context note", CreatedAt: userAt.Add(time.Second)},
		{Seq: 3, Role: "assistant", Content: "looking first", CreatedAt: callAt.Add(time.Second)},
		{Seq: 4, Role: "assistant", Content: "final summary", CreatedAt: finalAt},
		{Seq: 5, Role: "user", Content: "no stored time"},
	}
	calls := []store.LLMCall{{Seq: 1, Turn: 1, Step: 1, Model: "m", StartedAt: callAt, DurationMS: 50}}
	events := buildTrajectoryAt(msgs, nil, calls, "")
	byID := map[string]trajectoryDetailEvent{}
	for _, ev := range events {
		byID[ev.ID] = ev
	}
	cases := []struct {
		id, want string
	}{
		{"m1", "2026-12-05T09:00:01Z"},
		{"m2", "2026-12-05T09:00:02Z"},
		{"m3", "2026-12-05T09:00:02Z"},
		{"m4", "2026-12-05T09:00:09Z"},
	}
	for _, tc := range cases {
		ev, ok := byID[tc.id]
		if !ok || ev.Start == nil || *ev.Start != tc.want {
			t.Errorf("%s start = %v, want %s", tc.id, ev.Start, tc.want)
		}
	}
	if final := byID["m4"]; final.DurationMS != nil || final.Timing != nil || final.Tokens != nil {
		t.Errorf("the no-call final message invented timing: %+v", final)
	}
	if ev := byID["m5"]; ev.Start != nil {
		t.Errorf("a message with no stored time must keep start null, got %q", *ev.Start)
	}
}

// v0.7.2: a refused tool row carries "denied: <reason>" with the same reason
// text the chat row shows, and no start, duration, timing or exit code.
func TestV072TrajectoryRefusedDecision(t *testing.T) {
	started := time.Date(2026, 12, 5, 9, 1, 0, 0, time.UTC)
	exit0 := 0
	acts := []store.ActionRow{
		{Seq: 1, Tool: "run_shell", Args: []byte(`{"cmd":"sudo ls"}`), Kind: "mutating", Decision: "rejected", IsError: true,
			Output: "error: denied by rule privilege: sudo ls", StartedAt: &started, ExitCode: &exit0},
		{Seq: 2, Tool: "write_file", Args: []byte(`{"path":"a.txt","content":"x"}`), Kind: "mutating", Decision: "rejected",
			RejectReason: "user said no"},
		{Seq: 3, Tool: "write_file", Args: []byte(`{"path":"b.txt","content":"x"}`), Kind: "mutating", Decision: "gate_blocked"},
		{Seq: 4, Tool: "run_shell", Args: []byte(`{"cmd":"echo ok"}`), Kind: "readonly", Decision: "auto",
			StartedAt: &started, DurationMS: 3, ExitCode: &exit0, Output: "ok"},
	}
	events := buildTrajectoryAt(nil, acts, nil, "")
	if len(events) != 4 {
		t.Fatalf("%d events", len(events))
	}
	cases := []struct {
		name string
		ev   trajectoryDetailEvent
		want string
	}{
		{"rule refusal keeps the chat reason", events[0], "denied: denied by rule privilege: sudo ls"},
		{"user refusal uses the stored reason", events[1], "denied: user said no"},
		{"no reason stored", events[2], "denied"},
		{"an executed action is not refused", events[3], ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.ev.Decision != tc.want {
				t.Fatalf("decision %q, want %q", tc.ev.Decision, tc.want)
			}
			if tc.want == "" {
				if tc.ev.Start == nil || tc.ev.ExitCode == nil {
					t.Fatalf("an executed row lost its timing or exit code: %+v", tc.ev)
				}
				return
			}
			if tc.ev.Start != nil || tc.ev.DurationMS != nil || tc.ev.Timing != nil || tc.ev.ExitCode != nil {
				t.Fatalf("a refused row must have no start, duration, timing or exit code: %+v", tc.ev)
			}
			if strings.Contains(tc.ev.Decision, "\n") {
				t.Fatalf("decision must be one line: %q", tc.ev.Decision)
			}
		})
	}
}
