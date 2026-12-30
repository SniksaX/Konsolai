package session

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"github.com/SniksaX/Konsolai/internal/store"
)

// Choice is what the user chose for one session in the message box. An empty
// field is no choice.
type Choice struct {
	// Model is the name of an entry of the settings.
	Model string `json:"model,omitempty"`
	// SubAgents is auto, on or off.
	SubAgents string `json:"sub_agents,omitempty"`
}

// LoadChoice returns the saved choice of a session.
func LoadChoice(ctx context.Context, svc Service, id string) (Choice, error) {
	var c Choice
	args, err := LastArgs(ctx, svc, id, store.ChoiceTool)
	if err != nil || len(args) == 0 {
		return c, err
	}
	return c, json.Unmarshal(args, &c)
}

// SaveChoice saves the choice of a session as an action row that no view shows.
// The newest row counts.
func SaveChoice(ctx context.Context, svc Service, id string, c Choice) error {
	seq, err := svc.NextSeq(ctx, id)
	if err != nil {
		return err
	}
	args, err := json.Marshal(c)
	if err != nil {
		return err
	}
	return svc.RecordAction(ctx, store.ActionIn{
		SessionID: id, Seq: seq, Tool: store.ChoiceTool, Args: args,
		Kind: "readonly", Decision: "auto", StartedAt: time.Now(),
	})
}

// LastArgs returns the arguments of the newest action row of one tool, nil when
// the session has none.
func LastArgs(ctx context.Context, svc Service, id, tool string) (json.RawMessage, error) {
	if fast, ok := svc.(interface {
		LastArgs(ctx context.Context, id, tool string) (json.RawMessage, error)
	}); ok {
		return fast.LastArgs(ctx, id, tool)
	}
	rows, err := svc.ListActions(ctx, id)
	if err != nil {
		return nil, err
	}
	for _, r := range slices.Backward(rows) {
		if r.Tool == tool {
			return r.Args, nil
		}
	}
	return nil, nil
}

// Questions returns when the questions of a session came and how long the user
// took for each.
func Questions(ctx context.Context, svc Service, id string) ([]store.ActionRow, error) {
	if fast, ok := svc.(interface {
		Questions(ctx context.Context, id string) ([]store.ActionRow, error)
	}); ok {
		return fast.Questions(ctx, id)
	}
	rows, err := svc.ListActions(ctx, id)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(slices.Clone(rows), func(r store.ActionRow) bool { return r.Tool != store.QuestionTool || r.StartedAt == nil }), nil
}
