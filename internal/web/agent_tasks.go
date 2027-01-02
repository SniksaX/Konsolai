package web

import (
	"context"
	"encoding/json"

	"github.com/SniksaX/Konsolai/internal/store"
)

// Group 4: the session detail's additive agent task board. The frontend task
// board (web/src/tasks.ts) reads exactly these fields; a missing/empty list is
// tolerated by older pages.
type agentTaskJSON struct {
	ID         int64    `json:"id"`
	Key        string   `json:"key"`
	Turn       int      `json:"turn"`
	Title      string   `json:"title"`
	Brief      string   `json:"brief"`
	Owner      string   `json:"owner"`
	Effort     string   `json:"effort"`
	Targets    []string `json:"targets"`
	DependsOn  []string `json:"depends_on"`
	Acceptance string   `json:"acceptance"`
	Status     string   `json:"status"`
	AgentRunID *int64   `json:"agent_run_id,omitempty"`
	Tokens     int      `json:"tokens"`
}

// agentTaskLister is the optional session capability for the additive
// agent_tasks table; it stays optional so old session fakes compile.
type agentTaskLister interface {
	ListAgentTasks(ctx context.Context, sessionID string) ([]store.AgentTask, error)
}

// sessionAgentTasks builds the session detail's agent task board in turn and
// creation order, with the token cost from the linked agent run when present.
// It always returns a non-nil slice so the JSON carries an empty array for a
// session that never spawned an agent.
func (s *Server) sessionAgentTasks(ctx context.Context, sessionID string) []agentTaskJSON {
	out := make([]agentTaskJSON, 0)
	if s == nil || s.opts.Sessions == nil || sessionID == "" {
		return out
	}
	lister, ok := s.opts.Sessions.(agentTaskLister)
	if !ok {
		return out
	}
	tasks, err := lister.ListAgentTasks(ctx, sessionID)
	if err != nil {
		return out
	}
	if len(tasks) == 0 {
		return out // the stored talks can be long
	}
	tokens := map[int64]int{}
	if runs, runErr := s.opts.Sessions.ListAgentRuns(ctx, sessionID); runErr == nil {
		for _, run := range runs {
			tokens[run.ID] = run.TokensIn + run.TokensOut
		}
	}
	for _, task := range tasks {
		row := agentTaskJSON{
			ID: task.ID, Key: task.Key, Turn: task.Turn, Title: task.Title, Brief: task.Brief,
			Owner: task.Owner, Effort: task.Effort, Acceptance: task.Acceptance, Status: task.Status,
			Targets: decodeTaskStrings(task.Targets), DependsOn: decodeTaskStrings(task.DependsOn),
		}
		if task.AgentRunID != nil {
			id := *task.AgentRunID
			row.AgentRunID = &id
			row.Tokens = tokens[id]
		}
		out = append(out, row)
	}
	return out
}

// decodeTaskStrings reads one stored JSON string array; nil/malformed values
// are tolerated as an empty list.
func decodeTaskStrings(raw []byte) []string {
	out := make([]string, 0)
	if len(raw) == 0 {
		return out
	}
	_ = json.Unmarshal(raw, &out)
	if out == nil {
		out = make([]string, 0)
	}
	return out
}
