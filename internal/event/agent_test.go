package event

import (
	"reflect"
	"strings"
	"testing"
)

// Golden frames: the agent id is additive. Without one the frames keep the
// v0.7.5 bytes; with one each frame names its scout.
func TestAgentIDFramesGolden(t *testing.T) {
	cases := []struct {
		name string
		e    Event
		want string
	}{
		{"tool_started main", ToolStarted{ID: "c1", Tool: "read_file"},
			`{"version":1,"type":"tool_started","data":{"id":"c1","tool":"read_file"}}`},
		{"tool_started scout", ToolStarted{ID: "c1", Tool: "read_file", Agent: "a1"},
			`{"version":1,"type":"tool_started","data":{"id":"c1","tool":"read_file","agent":"a1"}}`},
		{"tool_finished main", ToolFinished{ID: "c1", OK: true},
			`{"version":1,"type":"tool_finished","data":{"id":"c1","ok":true,"duration_ns":0}}`},
		{"tool_finished scout", ToolFinished{ID: "c1", OK: true, Agent: "a2"},
			`{"version":1,"type":"tool_finished","data":{"id":"c1","ok":true,"duration_ns":0,"agent":"a2"}}`},
		{"tool_rejected scout", ToolRejected{ID: "c1", Tool: "write_file", Reason: "unknown tool write_file", Agent: "a1"},
			`{"version":1,"type":"tool_rejected","data":{"id":"c1","tool":"write_file","reason":"unknown tool write_file","agent":"a1"}}`},
		{"tool_output scout", ToolOutput{ID: "c1", Delta: "x", Agent: "a1"},
			`{"version":1,"type":"tool_output","data":{"id":"c1","delta":"x","truncated":false,"agent":"a1"}}`},
		{"agent_started", AgentStarted{Agent: "a1", CallID: "c9", Task: "find the router", Model: "m", StartedAt: "2026-12-06T10:00:00Z"},
			`{"version":1,"type":"agent_started","data":{"agent":"a1","call_id":"c9","task":"find the router","model":"m","started_at":"2026-12-06T10:00:00Z"}}`},
		{"agent_ended", AgentEnded{Agent: "a1", Status: AgentPartial, Summary: "s", TokensIn: 10, TokensOut: 2, DurationMS: 5},
			`{"version":1,"type":"agent_ended","data":{"agent":"a1","status":"partial","summary":"s","tokens_in":10,"tokens_out":2,"duration_ms":5}}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := Marshal(tc.e)
			if err != nil {
				t.Fatal(err)
			}
			if string(raw) != tc.want {
				t.Fatalf("frame\n got %s\nwant %s", raw, tc.want)
			}
			back, err := Unmarshal(raw)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(back, tc.e) {
				t.Fatalf("round trip %#v != %#v", back, tc.e)
			}
		})
	}
}

func TestModelCallAgentIDIsAdditive(t *testing.T) {
	raw, err := Marshal(ModelCall{Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), `"agent"`) {
		t.Fatalf("main model call carries an agent key: %s", raw)
	}
	raw, err = Marshal(ModelCall{Model: "m", Agent: "a3"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"agent":"a3"`) {
		t.Fatalf("scout model call lost its agent id: %s", raw)
	}
}

func TestAgentEventsAreLiveVisibility(t *testing.T) {
	for _, e := range []Event{AgentStarted{}, AgentEnded{}} {
		if !IsLiveVisibility(e) {
			t.Fatalf("%s is not a live-visibility kind; the terminal would render it", Type(e))
		}
	}
}
