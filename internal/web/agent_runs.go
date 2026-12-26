package web

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/redact"
	"github.com/SniksaX/Konsolai/internal/scout"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/turn"
)

// The stored scouts of a session (v0.8), for a reloaded page: one row per
// scout run with the steps rebuilt from its masked transcript. The steps use
// the same display form as the live tool_started frame, so a reload shows the
// same lanes as the live turn.

// agentRunsMax bounds the scout runs one session detail carries (newest kept).
const agentRunsMax = 50

// agentResultPreview caps the one-line result preview of one step.
const agentResultPreview = 200

// agentTranscriptMax bounds the transcript block of one agent run in the API
// view: the newest DefaultMessagePage messages with their bodies capped like the
// message page, then the oldest messages are dropped until the block fits. The
// stored row is never changed.
const agentTranscriptMax = 256 << 10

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
	Name   string `json:"name,omitempty"`
	Effort string `json:"effort,omitempty"`
	// Why is event.AgentStarted.Why; absent on rows from before it.
	Why        string          `json:"why,omitempty"`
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
	// Transcript is the stored masked scout transcript (the llm.Message array),
	// so a reloaded page rebuilds the agent's v0.8.3 Work rows from the same tool
	// calls and results as the live turn. Omitted when the row has none; masked
	// and bounded on the way out.
	Transcript json.RawMessage `json:"transcript,omitempty"`
}

// agentRunRows converts the stored runs, newest agentRunsMax, in turn order. acts
// are the actions of the session.
func agentRunRows(runs []store.AgentRun, acts []store.ActionRow, workspace string) []agentRunJSON {
	if len(runs) > agentRunsMax {
		runs = runs[len(runs)-agentRunsMax:]
	}
	out := make([]agentRunJSON, 0, len(runs))
	whys := turn.AgentWhys(runs, acts)
	for i, run := range runs {
		row := agentRunJSON{
			// Masked again on the way out: a row stored before the task was
			// masked at write time must not reach the page raw.
			Agent: run.Agent, Name: redact.String(run.Name), Effort: run.Effort, Why: whys[i], CallID: run.ToolCallID, Turn: run.Turn, Task: redact.String(run.Task),
			Status: run.Status, Model: run.Model, TokensIn: run.TokensIn, TokensOut: run.TokensOut,
			StartedAt: run.StartedAt.UTC().Format(time.RFC3339Nano),
			Summary:   redact.String(run.Summary), Error: redact.String(run.Error),
			Steps:      agentSteps(run.Transcript, workspace),
			Transcript: agentTranscriptJSON(run.Transcript),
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
				// Mask again on the way out: a row stored before arguments were
				// masked must not leak its call text or the display parsed from it.
				arguments := redact.Arguments(call.Function.Arguments)
				view := toolCallView(call.Function.Name, []byte(arguments), workspace)
				index[call.ID] = len(steps)
				steps = append(steps, agentStepJSON{CallID: call.ID, Tool: call.Function.Name,
					Target: view.Target, Path: view.Path, Arguments: frameArguments(arguments)})
			}
		case llm.RoleTool:
			i, ok := index[m.ToolCallID]
			if !ok {
				continue
			}
			text := redact.String(strings.TrimSpace(m.Content))
			steps[i].OK = !strings.HasPrefix(text, "error: ")
			if line, _, _ := strings.Cut(text, "\n"); line != "" {
				steps[i].Result = truncateRunes(line, agentResultPreview)
			}
		}
	}
	return steps
}

// agentTranscriptJSON is the API view of one stored agent transcript: the same
// llm.Message array shape the page's stored-agent adapter reads, masked again
// (a row stored before masking must not leak), with the message-page caps
// (DefaultMessagePage newest messages, ToolContentCap bodies, frameArguments
// call arguments) and the whole block bounded to agentTranscriptMax by dropping
// the oldest messages. Empty or malformed JSON is omitted.
func agentTranscriptJSON(raw []byte) json.RawMessage {
	if len(raw) == 0 || !json.Valid(raw) {
		return nil
	}
	var messages []llm.Message
	if err := json.Unmarshal(raw, &messages); err != nil || len(messages) == 0 {
		return nil
	}
	if len(messages) > DefaultMessagePage {
		messages = messages[len(messages)-DefaultMessagePage:]
	}
	for i := range messages {
		content, _, _ := capText("content", redact.String(messages[i].Content), ToolContentCap)
		messages[i].Content = content
		if messages[i].ReasoningContent != "" {
			reasoning, _, _ := capText("reasoning", redact.String(messages[i].ReasoningContent), ToolContentCap)
			messages[i].ReasoningContent = reasoning
		}
		for j := range messages[i].ToolCalls {
			messages[i].ToolCalls[j].Function.Arguments = frameArguments(redact.Arguments(messages[i].ToolCalls[j].Function.Arguments))
		}
	}
	out, err := json.Marshal(messages)
	if err != nil {
		return nil
	}
	// The page caps bound each message; a very long transcript is bounded
	// further by keeping the newest messages (never dropping the newest one).
	for len(out) > agentTranscriptMax && len(messages) > 1 {
		messages = messages[1:]
		out, err = json.Marshal(messages)
		if err != nil {
			return nil
		}
	}
	return out
}
