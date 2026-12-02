package web

import (
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/store"
)

// maxResultPreviewRunes caps the one-line result_preview: the stored output is
// already capped, so this only keeps one line of it for the list view.
const maxResultPreviewRunes = 240

// The deeper trajectory (F9) extends GET /api/sessions/{id}/trajectory. The
// route is mounted through the feature route seam so the file stays disjoint
// from Server.routes, and the live-visibility set gains the model_call kind
// without editing the R13 file.
func init() {
	extraRoutes = append(extraRoutes, func(s *Server, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/sessions/{id}/trajectory", s.trajectoryDetail)
		liveVisibilityEventTypes["model_call"] = struct{}{}
	})
}

// trajectoryTokens is the token block of the extended trajectory. Each field is
// null when the provider did not report it.
type trajectoryTokens struct {
	Prompt     *int `json:"prompt"`
	Completion *int `json:"completion"`
	Reasoning  *int `json:"reasoning"`
}

// trajectoryTiming is the timing block of one model call.
type trajectoryTiming struct {
	StartedAt     string   `json:"started_at"`
	DurationMS    int64    `json:"duration_ms"`
	FirstTokenMS  *int64   `json:"first_token_ms"`
	GenerationMS  *int64   `json:"generation_ms"`
	ThroughputTPS *float64 `json:"throughput_tps"`
}

// trajectoryDetailEvent is one event of the extended trajectory response. The
// historical fields keep their exact meaning; the F9 fields are null when the
// backend recorded nothing for them.
type trajectoryDetailEvent struct {
	ID            string                `json:"id"`
	Kind          string                `json:"kind"`
	Lane          string                `json:"lane"`
	Summary       string                `json:"summary"`
	Detail        string                `json:"detail"`
	Start         *string               `json:"start"`
	DurationMS    *int64                `json:"duration_ms"`
	Tokens        *trajectoryTokens     `json:"tokens"`
	Result        *string               `json:"result"`
	Turn          int                   `json:"turn"`
	Step          int                   `json:"step"`
	Schema        string                `json:"schema"`
	ResultPreview string                `json:"result_preview"`
	Timing        *trajectoryTiming     `json:"timing"`
	Reasoning     *string               `json:"reasoning"`
	ToolCalls     []event.ToolCallBlock `json:"tool_calls"`
}

// trajectoryItem is one stored row in sequence order: a message or an action.
type trajectoryItem struct {
	seq     int
	message *store.Message
	action  *store.ActionRow
}

// trajectoryDetail serves the F9 extended trajectory. Turn and step follow the
// documented rule: a turn starts at each stored user message (1-based); within
// a turn a step starts at each stored assistant message (1-based), and tool
// results plus the actions performed in that step carry the same step. The
// llm_calls rows join on (turn, step); a step with no stored call leaves the
// timing/tokens/reasoning fields null.
func (s *Server) trajectoryDetail(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	svc := s.opts.Sessions
	if svc == nil || id == "" || strings.Contains(id, "/") {
		writeError(w, http.StatusNotFound, "not_found", "session not found")
		return
	}
	if _, err := svc.SessionByID(r.Context(), id); err != nil {
		writeError(w, http.StatusNotFound, "not_found", "session not found")
		return
	}
	msgs, _ := svc.LoadMessages(r.Context(), id)
	acts, _ := svc.ListActions(r.Context(), id)
	calls, _ := svc.ListLLMCalls(r.Context(), id)
	writeJSON(w, http.StatusOK, map[string]any{"events": buildTrajectory(msgs, acts, calls)})
}

// buildTrajectory merges the stored messages and actions by sequence and
// attaches the model-call data of each step. It is pure so the shape tests do
// not need a server.
func buildTrajectory(msgs []store.Message, acts []store.ActionRow, calls []store.LLMCall) []trajectoryDetailEvent {
	byStep := make(map[[2]int]store.LLMCall, len(calls))
	for _, call := range calls {
		byStep[[2]int{call.Turn, call.Step}] = call
	}
	items := make([]trajectoryItem, 0, len(msgs)+len(acts))
	for i := range msgs {
		items = append(items, trajectoryItem{seq: msgs[i].Seq, message: &msgs[i]})
	}
	for i := range acts {
		items = append(items, trajectoryItem{seq: acts[i].Seq, action: &acts[i]})
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].seq < items[j].seq })

	out := make([]trajectoryDetailEvent, 0, len(items))
	toolNames := map[string]string{}
	turn, step := 0, 0
	for _, item := range items {
		if item.message != nil {
			m := *item.message
			ev := trajectoryDetailEvent{ID: "m" + strconv.Itoa(m.Seq), Summary: m.Content, Detail: m.Content}
			switch m.Role {
			case "user":
				turn++
				step = 0
				ev.Kind, ev.Lane = "USER", "input"
			case "assistant":
				step++
				ev.Kind, ev.Lane = "ASSISTANT", "model"
				if call, ok := byStep[[2]int{turn, step}]; ok {
					attachCall(&ev, call)
				} else if blocks := messageToolBlocks(m.ToolCalls); len(blocks) > 0 {
					ev.ToolCalls = blocks
				}
				for _, block := range ev.ToolCalls {
					if block.ID != "" {
						toolNames[block.ID] = block.Name
					}
				}
			case "tool":
				ev.Kind, ev.Lane = "TOOL", "tools"
				ev.Schema = toolNames[m.ToolCallID]
			default:
				ev.Kind, ev.Lane = "CONTEXT", "input"
			}
			ev.Turn, ev.Step = turn, step
			ev.ResultPreview = previewLine(m.Content)
			out = append(out, ev)
			continue
		}
		a := *item.action
		ev := trajectoryDetailEvent{
			ID: "a" + strconv.Itoa(a.Seq), Kind: "TOOL", Lane: "tools",
			Summary: a.Tool, Detail: a.Output, Turn: turn, Step: step, Schema: a.Tool,
			ResultPreview: previewLine(a.Output),
		}
		if outputText := a.Output; outputText != "" {
			ev.Result = &outputText
		}
		// The stored action carries the tool name and its raw arguments; the
		// page's tool detail tab reads them from this block.
		ev.ToolCalls = []event.ToolCallBlock{{Name: a.Tool, Arguments: string(a.Args)}}
		out = append(out, ev)
	}
	return out
}

// attachCall copies one joined llm_calls row into the event.
func attachCall(ev *trajectoryDetailEvent, call store.LLMCall) {
	started := call.StartedAt.UTC().Format(time.RFC3339)
	timing := &trajectoryTiming{
		StartedAt:    started,
		DurationMS:   call.DurationMS,
		FirstTokenMS: call.FirstTokenMS,
		GenerationMS: call.GenerationMS,
	}
	if call.GenerationMS != nil && *call.GenerationMS > 0 && call.CompletionTokens != nil && *call.CompletionTokens > 0 {
		tps := float64(*call.CompletionTokens) / (float64(*call.GenerationMS) / 1000)
		timing.ThroughputTPS = &tps
	}
	ev.Timing = timing
	if call.PromptTokens != nil || call.CompletionTokens != nil || call.ReasoningTokens != nil {
		ev.Tokens = &trajectoryTokens{Prompt: call.PromptTokens, Completion: call.CompletionTokens, Reasoning: call.ReasoningTokens}
	}
	if call.ReasoningText != "" {
		text := call.ReasoningText
		ev.Reasoning = &text
	}
	ev.ToolCalls = decodedToolCalls(call.ToolCalls)
}

// decodedToolCalls decodes the stored blocks; unreadable data yields nil.
func decodedToolCalls(raw []byte) []event.ToolCallBlock {
	if len(raw) == 0 {
		return nil
	}
	var blocks []event.ToolCallBlock
	if err := json.Unmarshal(raw, &blocks); err != nil {
		return nil
	}
	if len(blocks) == 0 {
		return nil
	}
	return blocks
}

// messageToolBlocks decodes a stored message's tool calls into the page block
// shape: the store keeps llm.ToolCall JSON ({id,type,function{name,arguments}}).
func messageToolBlocks(raw []byte) []event.ToolCallBlock {
	if len(raw) == 0 {
		return nil
	}
	var calls []struct {
		ID       string `json:"id"`
		Function struct {
			Name      string `json:"name"`
			Arguments string `json:"arguments"`
		} `json:"function"`
	}
	if err := json.Unmarshal(raw, &calls); err != nil || len(calls) == 0 {
		return nil
	}
	out := make([]event.ToolCallBlock, 0, len(calls))
	for _, c := range calls {
		out = append(out, event.ToolCallBlock{ID: c.ID, Name: c.Function.Name, Arguments: c.Function.Arguments})
	}
	return out
}

// previewLine keeps one capped line of text.
func previewLine(text string) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return ""
	}
	if i := strings.IndexByte(text, '\n'); i >= 0 {
		text = text[:i]
	}
	text = strings.TrimRight(text, " \t\r")
	if utf8.RuneCountInString(text) <= maxResultPreviewRunes {
		return text
	}
	runes := []rune(text)
	return string(runes[:maxResultPreviewRunes-1]) + "…"
}
