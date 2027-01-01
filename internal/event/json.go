package event

import (
	"encoding/json"
	"errors"
	"fmt"
)

// envelope is the version-stamped JSON form of one event.
type envelope struct {
	Version int             `json:"version"`
	Type    string          `json:"type"`
	Data    json.RawMessage `json:"data"`
}

var (
	// ErrUnknownVersion reports a stream encoded by another event version.
	ErrUnknownVersion = errors.New("event: unknown stream version")
	// ErrUnknownType reports an event type this build does not know.
	ErrUnknownType = errors.New("event: unknown event type")
	// ErrNilEvent reports a nil event.
	ErrNilEvent = errors.New("event: nil event")
)

// Marshal encodes one event as a version-stamped JSON object:
// {"version":1,"type":"...","data":{...}}.
func Marshal(e Event) ([]byte, error) {
	if e == nil {
		return nil, ErrNilEvent
	}
	data, err := json.Marshal(e)
	if err != nil {
		return nil, fmt.Errorf("event: marshal %s: %w", Type(e), err)
	}
	raw, err := json.Marshal(envelope{Version: Version, Type: Type(e), Data: data})
	if err != nil {
		return nil, fmt.Errorf("event: marshal envelope: %w", err)
	}
	return raw, nil
}

// Unmarshal decodes one version-stamped event. Unknown versions and types are
// errors so a frontend never guesses.
func Unmarshal(data []byte) (Event, error) {
	var env envelope
	if err := json.Unmarshal(data, &env); err != nil {
		return nil, fmt.Errorf("event: decode envelope: %w", err)
	}
	if env.Version != Version {
		return nil, fmt.Errorf("%w: %d", ErrUnknownVersion, env.Version)
	}
	decoders := map[string]func([]byte) (Event, error){
		"turn_started": func(b []byte) (Event, error) { return decodeInto[TurnStarted](b, "turn_started") },
		"busy":         func(b []byte) (Event, error) { return decodeInto[Busy](b, "busy") },
		"text_delta":   func(b []byte) (Event, error) { return decodeInto[TextDelta](b, "text_delta") },
		"answer_ended": func(b []byte) (Event, error) { return decodeInto[AnswerEnded](b, "answer_ended") },
		"tool_started": func(b []byte) (Event, error) { return decodeInto[ToolStarted](b, "tool_started") },
		"tool_finished": func(b []byte) (Event, error) {
			return decodeInto[ToolFinished](b, "tool_finished")
		},
		"tool_rejected": func(b []byte) (Event, error) {
			return decodeInto[ToolRejected](b, "tool_rejected")
		},
		"plan_shown": func(b []byte) (Event, error) { return decodeInto[PlanShown](b, "plan_shown") },
		"confirm_required": func(b []byte) (Event, error) {
			return decodeInto[ConfirmRequired](b, "confirm_required")
		},
		"diff_stat":    func(b []byte) (Event, error) { return decodeInto[DiffStat](b, "diff_stat") },
		"file_changed": func(b []byte) (Event, error) { return decodeInto[FileChanged](b, "file_changed") },
		"stats_ready":  func(b []byte) (Event, error) { return decodeInto[StatsReady](b, "stats_ready") },
		"notice":       func(b []byte) (Event, error) { return decodeInto[Notice](b, "notice") },
		"turn_ended":   func(b []byte) (Event, error) { return decodeInto[TurnEnded](b, "turn_ended") },
		"model_status": func(b []byte) (Event, error) { return decodeInto[ModelStatus](b, "model_status") },
		"tool_output":  func(b []byte) (Event, error) { return decodeInto[ToolOutput](b, "tool_output") },
		"reasoning_delta": func(b []byte) (Event, error) {
			return decodeInto[ReasoningDelta](b, "reasoning_delta")
		},
		"agent_now":   func(b []byte) (Event, error) { return decodeInto[AgentNow](b, "agent_now") },
		"model_retry": func(b []byte) (Event, error) { return decodeInto[ModelRetry](b, "model_retry") },
		"plan_progress": func(b []byte) (Event, error) {
			return decodeInto[PlanProgress](b, "plan_progress")
		},
		"model_call": func(b []byte) (Event, error) { return decodeInto[ModelCall](b, "model_call") },
		"agent_started": func(b []byte) (Event, error) {
			return decodeInto[AgentStarted](b, "agent_started")
		},
		"agent_ended": func(b []byte) (Event, error) { return decodeInto[AgentEnded](b, "agent_ended") },
	}
	decode, ok := decoders[env.Type]
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrUnknownType, env.Type)
	}
	return decode(env.Data)
}

// decodeInto decodes one event payload into its value type.
func decodeInto[T Event](data []byte, name string) (Event, error) {
	var v T
	if err := json.Unmarshal(data, &v); err != nil {
		return nil, fmt.Errorf("event: decode %s: %w", name, err)
	}
	return v, nil

}
