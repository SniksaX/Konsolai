package store

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestStorableTexts(t *testing.T) {
	if got := storable("a\x00b\xff"); got != "ab?" {
		t.Errorf("%q", got)
	}
	for raw, want := range map[string]string{
		`{"a":"x\u0000y"}`:         `{"a":"xy"}`,
		`{"a":"C:\\u0000","b":""}`: `{"a":"C:\\u0000","b":""}`,
		`{"a":"\\\u0000\n"}`:       `{"a":"\\\n"}`,
		`{"a":"plain"}`:            `{"a":"plain"}`,
	} {
		got := string(storableJSON([]byte(raw)))
		if got != want || !json.Valid([]byte(got)) {
			t.Errorf("%s: %s, not %s", raw, got, want)
		}
	}
	// A NUL in the middle does not hide a secret from the mask.
	run := MaskAgentRun(AgentRun{Task: "pass\x00word: hunter2hunter2", Transcript: []byte(`[{"content":"pass\u0000word: hunter2hunter2"}]`)})
	if all := run.Task + string(run.Transcript); strings.Contains(all, "hunter2") || !strings.Contains(all, "REDACTED") {
		t.Error(all)
	}
}

// A command of a worker can print a NUL. What the run did is stored all the same.
func TestTeamRunWithNul(t *testing.T) {
	s, p := teamStore(t)
	ctx := t.Context()
	id := teamSession(t, s, newTeam(t, s, p.ID, "App"), "x")
	now := time.Now()
	if err := s.SetTeamRun(ctx, TeamRun{SessionID: id, Turn: 1, Status: "over", State: []byte(`{"why":"a\u0000b pass\u0000word: hunter2hunter2"}`), Report: "It\x00 works.\xff", StartedAt: now, EndedAt: &now}); err != nil {
		t.Fatal(err)
	}
	runs, err := s.TeamRuns(ctx, id)
	if err != nil || len(runs) != 1 {
		t.Fatal(runs, err)
	}
	if state := string(runs[0].State); runs[0].Report != "It works.?" || !strings.Contains(state, "ab ") || strings.Contains(state, "hunter2") {
		t.Errorf("%q %s", runs[0].Report, state)
	}
	if _, err := s.RecordAgentRun(ctx, id, AgentRun{Turn: 1, Agent: "a", Status: "done", StartedAt: now, Transcript: []byte(`[{"role":"tool","content":"a\u0000b"}]`)}); err != nil {
		t.Fatal(err)
	}
	talks, err := s.ListAgentRuns(ctx, id)
	if err != nil || len(talks) != 1 || !strings.Contains(string(talks[0].Transcript), `"ab"`) {
		t.Error(talks, err)
	}
}
