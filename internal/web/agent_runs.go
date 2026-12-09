package web

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/redact"
	"github.com/SniksaX/Konsolai/internal/scout"
	"github.com/SniksaX/Konsolai/internal/store"
)

// The stored scouts of a session (v0.8), for a reloaded page: one row per
// scout run with the steps rebuilt from its masked transcript. The steps use
// the same display form as the live tool_started frame, so a reload shows the
// same lanes as the live turn.

// agentRunsMax bounds the scout runs one session detail carries (newest kept).
const agentRunsMax = 50

// agentResultPreview caps the one-line result preview of one step.
const agentResultPreview = 200

type agentStepJSON struct {
	CallID    string `json:"call_id"`
	Tool      string `json:"tool"`
	Target    string `json:"target"`
	Path      string `json:"path,omitempty"`
	Arguments string `json:"arguments"`
	OK        bool   `json:"ok"`
	Result    string `json:"result_preview"`
}

type agentRunJSON struct {
	Agent string `json:"agent"`
	// Name and Effort are the agent's name and preset (v0.9.0); absent on
	// rows stored before them.
	Name       string          `json:"name,omitempty"`
	Effort     string          `json:"effort,omitempty"`
	CallID     string          `json:"call_id"`
	Turn       int             `json:"turn"`
	Task       string          `json:"task"`
	Status     string          `json:"status"`
	Model      string          `json:"model"`
	TokensIn   int             `json:"tokens_in"`
	TokensOut  int             `json:"tokens_out"`
	StartedAt  string          `json:"started_at"`
	EndedAt    *string         `json:"ended_at"`
	DurationMS *int64          `json:"duration_ms"`
	Summary    string          `json:"summary"`
	Error      string          `json:"error,omitempty"`
	Steps      []agentStepJSON `json:"steps"`
}

// agentRunRows converts the stored runs, newest agentRunsMax, in turn order.
func agentRunRows(runs []store.AgentRun, workspace string) []agentRunJSON {
	if len(runs) > agentRunsMax {
		runs = runs[len(runs)-agentRunsMax:]
	}
	out := make([]agentRunJSON, 0, len(runs))
	for _, run := range runs {
		row := agentRunJSON{
			// Masked again on the way out: a row stored before the task was
			// masked at write time must not reach the page raw.
			Agent: run.Agent, Name: redact.String(run.Name), Effort: run.Effort, CallID: run.ToolCallID, Turn: run.Turn, Task: redact.String(run.Task),
			Status: run.Status, Model: run.Model, TokensIn: run.TokensIn, TokensOut: run.TokensOut,
			StartedAt: run.StartedAt.UTC().Format(time.RFC3339Nano),
			Summary:   redact.String(run.Summary), Error: redact.String(run.Error),
			Steps: agentSteps(run.Transcript, workspace),
		}
		if run.EndedAt != nil {
			ended := run.EndedAt.UTC().Format(time.RFC3339Nano)
			ms := run.EndedAt.Sub(run.StartedAt).Milliseconds()
			row.EndedAt, row.DurationMS = &ended, &ms
		}
		out = append(out, row)
	}
	return out
}

// agentSteps rebuilds the tool steps of one scout from its transcript: each
// tool call of an assistant message, joined with its tool result. The scout's
// own finish call is its report, not a step.
func agentSteps(raw []byte, workspace string) []agentStepJSON {
	steps := make([]agentStepJSON, 0, 8)
	if len(raw) == 0 {
		return steps
	}
	var msgs []llm.Message
	if err := json.Unmarshal(raw, &msgs); err != nil {
		return steps
	}
	index := map[string]int{}
	for _, m := range msgs {
		switch m.Role {
		case llm.RoleAssistant:
			for _, call := range m.ToolCalls {
				if call.Function.Name == "finish" || call.Function.Name == scout.ToolName {
					continue
				}
				view := toolCallView(call.Function.Name, []byte(call.Function.Arguments), workspace)
				index[call.ID] = len(steps)
				steps = append(steps, agentStepJSON{CallID: call.ID, Tool: call.Function.Name,
					Target: view.Target, Path: view.Path, Arguments: frameArguments(call.Function.Arguments)})
			}
		case llm.RoleTool:
			i, ok := index[m.ToolCallID]
			if !ok {
				continue
			}
			text := strings.TrimSpace(m.Content)
			steps[i].OK = !strings.HasPrefix(text, "error: ")
			if line, _, _ := strings.Cut(text, "\n"); line != "" {
				steps[i].Result = truncateRunes(line, agentResultPreview)
			}
		}
	}
	return steps
}
