package result

import (
	"encoding/json"
	"errors"
	"fmt"
)

// envelope is the version-stamped JSON form of one item.
type envelope struct {
	Version int             `json:"version"`
	Type    string          `json:"type"`
	Data    json.RawMessage `json:"data"`
}

var (
	// ErrUnknownVersion reports a stream encoded by another version.
	ErrUnknownVersion = errors.New("result: unknown stream version")
	// ErrUnknownType reports an item type this build does not know.
	ErrUnknownType = errors.New("result: unknown item type")
	// ErrNilItem reports a nil item.
	ErrNilItem = errors.New("result: nil item")
)

// resultEnvelope is the version-stamped JSON form of a Result.
type resultEnvelope struct {
	Version     int               `json:"version"`
	Items       []json.RawMessage `json:"items,omitempty"`
	ExitCode    int               `json:"exit_code,omitempty"`
	SideEffects []SideEffect      `json:"side_effects,omitempty"`
}

// MarshalItem encodes one item as a version-stamped JSON object.
func MarshalItem(it Item) ([]byte, error) {
	if it == nil {
		return nil, ErrNilItem
	}
	data, err := json.Marshal(it)
	if err != nil {
		return nil, fmt.Errorf("result: marshal %s: %w", Type(it), err)
	}
	raw, err := json.Marshal(envelope{Version: Version, Type: Type(it), Data: data})
	if err != nil {
		return nil, fmt.Errorf("result: marshal envelope: %w", err)
	}
	return raw, nil
}

// UnmarshalItem decodes one version-stamped item.
func UnmarshalItem(data []byte) (Item, error) {
	var env envelope
	if err := json.Unmarshal(data, &env); err != nil {
		return nil, fmt.Errorf("result: decode envelope: %w", err)
	}
	if env.Version != Version {
		return nil, fmt.Errorf("%w: %d", ErrUnknownVersion, env.Version)
	}
	decode, ok := decoders[env.Type]
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrUnknownType, env.Type)
	}
	return decode(env.Data)
}

// Marshal encodes one Result with versioned item envelopes.
func Marshal(r Result) ([]byte, error) {
	items := make([]json.RawMessage, 0, len(r.Items))
	for _, it := range r.Items {
		b, err := MarshalItem(it)
		if err != nil {
			return nil, err
		}
		items = append(items, b)
	}
	raw, err := json.Marshal(resultEnvelope{Version: Version, Items: items, ExitCode: r.ExitCode, SideEffects: r.SideEffects})
	if err != nil {
		return nil, fmt.Errorf("result: marshal: %w", err)
	}
	return raw, nil
}

// Unmarshal decodes one Result with versioned item envelopes.
func Unmarshal(data []byte) (Result, error) {
	var env resultEnvelope
	if err := json.Unmarshal(data, &env); err != nil {
		return Result{}, fmt.Errorf("result: decode: %w", err)
	}
	if env.Version != Version {
		return Result{}, fmt.Errorf("%w: %d", ErrUnknownVersion, env.Version)
	}
	out := Result{ExitCode: env.ExitCode, SideEffects: env.SideEffects}
	for _, raw := range env.Items {
		it, err := UnmarshalItem(raw)
		if err != nil {
			return Result{}, err
		}
		out.Items = append(out.Items, it)
	}
	return out, nil
}

var decoders = map[string]func([]byte) (Item, error){
	"text":       func(b []byte) (Item, error) { return decodeInto[Text](b, "text") },
	"table":      func(b []byte) (Item, error) { return decodeInto[Table](b, "table") },
	"key_values": func(b []byte) (Item, error) { return decodeInto[KeyValues](b, "key_values") },
	"heading":    func(b []byte) (Item, error) { return decodeInto[Heading](b, "heading") },
	"runs":       func(b []byte) (Item, error) { return decodeInto[Runs](b, "runs") },
	"list":       func(b []byte) (Item, error) { return decodeInto[List](b, "list") },
	"diff":       func(b []byte) (Item, error) { return decodeInto[Diff](b, "diff") },
	"status":     func(b []byte) (Item, error) { return decodeInto[Status](b, "status") },
	"notice":     func(b []byte) (Item, error) { return decodeInto[Notice](b, "notice") },
	"progress":   func(b []byte) (Item, error) { return decodeInto[Progress](b, "progress") },
	"error":      func(b []byte) (Item, error) { return decodeInto[Error](b, "error") },
}

func decodeInto[T Item](data []byte, name string) (Item, error) {
	var v T
	if err := json.Unmarshal(data, &v); err != nil {
		return nil, fmt.Errorf("result: decode %s: %w", name, err)
	}
	return v, nil
}
