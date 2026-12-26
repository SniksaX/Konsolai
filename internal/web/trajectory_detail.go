package web

import (
	"bytes"
	"encoding/json"
	"github.com/SniksaX/Konsolai/internal/tools"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/redact"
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
	// Cached is the prompt tokens served from the provider's cache (v0.8.3);
	// absent when the provider did not say, so older pages see no change.
	Cached *int `json:"cached,omitempty"`
}

// trajectoryTiming is the timing block of one model call.
type trajectoryTiming struct {
	StartedAt     string   `json:"started_at"`
	DurationMS    int64    `json:"duration_ms"`
	FirstTokenMS  *int64   `json:"first_token_ms"`
	GenerationMS  *int64   `json:"generation_ms"`
	ThroughputTPS *float64 `json:"throughput_tps"`
	// RateLimitWaitMS is the total 429 wait before the call answered, apart
	// from DurationMS (model time); absent when the call had no 429.
	RateLimitWaitMS *int64 `json:"rate_limit_wait_ms,omitempty"`
}

// trajectoryDetailEvent is one event of the extended trajectory response. The
// historical fields keep their exact meaning; the F9 fields are null when the
// backend recorded nothing for them.
type trajectoryDetailEvent struct {
	ID         string  `json:"id"`
	Kind       string  `json:"kind"`
	Lane       string  `json:"lane"`
	Summary    string  `json:"summary"`
	Detail     string  `json:"detail"`
	Start      *string `json:"start"`
	DurationMS *int64  `json:"duration_ms"`
	// ExitCode is the process exit status of a tool action (nil when unknown).
	ExitCode      *int                  `json:"exit_code,omitempty"`
	Tokens        *trajectoryTokens     `json:"tokens"`
	Result        *string               `json:"result"`
	Turn          int                   `json:"turn"`
	Step          int                   `json:"step"`
	Schema        string                `json:"schema"`
	ResultPreview string                `json:"result_preview"`
	Timing        *trajectoryTiming     `json:"timing"`
	Reasoning     *string               `json:"reasoning"`
	ToolCalls     []event.ToolCallBlock `json:"tool_calls"`
	// RateLimits are the 429 waits of the step's model call, shown as spans
	// inside the step; absent when the call had none or the row predates them.
	RateLimits []event.RateLimitSpan `json:"rate_limits,omitempty"`
	// Decision is set on a refused tool row only: "denied: <reason>" with the
	// same reason text the chat row shows, or "denied" when none was stored.
	// A refused row never ran, so it has no start, duration or exit code.
	Decision string `json:"decision,omitempty"`
	// Description is the tool call's short description (v0.8.3), shown
	// instead of Summary when present; absent for calls without one.
	Description string `json:"description,omitempty"`
	// Legacy marks a row whose timing or tokens are missing only because the
	// session was stored before they were recorded: a model row in a turn with
	// no llm_calls row (before migration 0014) or a tool action without a start
	// time or exit code (before 0016). The page shows
	// one neutral label instead of a "not recorded" per field.
	Legacy bool `json:"legacy,omitempty"`
	// Agent is the scout id of an agent's model call or tool event (v0.9.0);
	// absent for the lead's events.
	Agent string `json:"agent,omitempty"`
}

// messageStart is the stored row time of a message, nil when unknown.
func messageStart(m store.Message) *string {
	if m.CreatedAt.IsZero() {
		return nil
	}
	started := m.CreatedAt.UTC().Format(time.RFC3339)
	return &started
}

// refusedDecision is the decision line of a refused action ("" when the action
// was not refused): the reason is the one actionOutcome already gives the chat
// row, so the trajectory shows nothing the chat does not.
func refusedDecision(a store.ActionRow) string {
	blocked, denied, waiting, _, reason := actionOutcome(a)
	if !blocked && !denied && !waiting {
		return ""
	}
	if reason = strings.TrimSpace(reason); reason != "" {
		return "denied: " + reason
	}
	return "denied"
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
	sess, err := svc.SessionByID(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "session not found")
		return
	}
	msgs, _ := svc.LoadMessages(r.Context(), id)
	acts, _ := svc.ListActions(r.Context(), id)
	acts = store.WithoutFlow(acts)
	calls, _ := svc.ListLLMCalls(r.Context(), id)
	runs, _ := svc.ListAgentRuns(r.Context(), id)
	events := withAgentEvents(buildTrajectoryAt(msgs, acts, calls, sess.CWD), calls, runs, sess.CWD)
	// No event cap exists in this adapter: every stored model/tool event is
	// returned and total_count states the real size, so the page can never
	// present a cut-off list as complete.
	writeJSON(w, http.StatusOK, map[string]any{"events": events, "total_count": len(events)})
}

// maxToolArgsRunes keeps the tool summary's arguments to one short line.
const maxToolArgsRunes = 80

// buildTrajectory merges the stored messages, actions and model calls into the
// extended trajectory. One provider call is one ASSISTANT event and one tool
// call is exactly one TOOL event: a stored tool message is the result of the
// action next to it, never a second event. Ids are the stable prefixes m (a
// message), a (an action) and c (a recorded call without a stored assistant
// message), unique within the session. Old rows without timing keep the
// start/duration fields null, so the page can say "not recorded".
func buildTrajectory(msgs []store.Message, acts []store.ActionRow, calls []store.LLMCall) []trajectoryDetailEvent {
	return buildTrajectoryAt(msgs, acts, calls, "")
}

// buildTrajectoryAt is buildTrajectory with the session workspace, so a tool
// event's title names the same workspace-relative target as the chat row
// (0.7.1 A25).
func buildTrajectoryAt(msgs []store.Message, acts []store.ActionRow, calls []store.LLMCall, workspace string) []trajectoryDetailEvent {
	byStep := make(map[[2]int][]store.LLMCall, len(calls))
	callUsed := make(map[int]bool, len(calls))
	turnHasCalls := make(map[int]bool, len(calls))
	// An agent's calls (v0.9.0) never join the lead's steps: withAgentEvents
	// lists them on their own.
	calls = leadCalls(calls)
	for _, call := range calls {
		key := [2]int{call.Turn, call.Step}
		byStep[key] = append(byStep[key], call)
		turnHasCalls[call.Turn] = true
	}

	// Recorded tool-call blocks by id. Actions and stored tool results are
	// paired strictly by tool_call_id, never by tool name or row order.
	blockByID := map[string]event.ToolCallBlock{}
	var assistantBlocks []event.ToolCallBlock
	for i := range msgs {
		for _, block := range messageToolBlocks(msgs[i].ToolCalls) {
			assistantBlocks = append(assistantBlocks, block)
			if block.ID != "" {
				blockByID[block.ID] = block
			}
		}
	}
	for i := range calls {
		for _, block := range decodedToolCalls(calls[i].ToolCalls) {
			if block.ID == "" {
				continue
			}
			if _, ok := blockByID[block.ID]; !ok {
				blockByID[block.ID] = block
			}
		}
	}
	// actionBlock gives an action its recorded call block. The action row's
	// tool_call_id is authoritative (WEB-29b); a row written before the column
	// (WEB-29 dev data) falls back to the recorded block with the exact same
	// tool and arguments, never a name/order guess.
	actionBlock := make([]event.ToolCallBlock, len(acts))
	actionOwnsCall := make(map[string]bool, len(acts))
	usedBlocks := make(map[string]bool, len(assistantBlocks))
	for ai := range acts {
		id := strings.TrimSpace(acts[ai].ToolCallID)
		if id != "" {
			if block, ok := blockByID[id]; ok {
				actionBlock[ai] = block
				usedBlocks[id] = true
			}
			actionOwnsCall[id] = true
			continue
		}
		for _, block := range assistantBlocks {
			if usedBlocks[block.ID] || block.Name != acts[ai].Tool {
				continue
			}
			if !sameToolArguments(block.Arguments, string(acts[ai].Args)) {
				continue
			}
			actionBlock[ai] = block
			if block.ID != "" {
				usedBlocks[block.ID] = true
				actionOwnsCall[block.ID] = true
			}
			break
		}
	}

	type item struct {
		seq    int
		msg    int
		action int
	}
	items := make([]item, 0, len(msgs)+len(acts))
	for i := range msgs {
		items = append(items, item{seq: msgs[i].Seq, msg: i, action: -1})
	}
	for i := range acts {
		items = append(items, item{seq: acts[i].Seq, msg: -1, action: i})
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].seq < items[j].seq })

	out := make([]trajectoryDetailEvent, 0, len(items)+len(calls))
	actionEventByCall := make(map[string]int, len(acts))
	actionOwnedPendingResult := make(map[string]string, len(msgs))
	emittedToolResult := make(map[string]bool, len(msgs))
	turn, step := 0, 0

	appendEvent := func(ev trajectoryDetailEvent) int {
		out = append(out, ev)
		return len(out) - 1
	}

	for _, it := range items {
		if it.msg >= 0 {
			m := msgs[it.msg]
			if m.Role == "tool" {
				id := strings.TrimSpace(m.ToolCallID)
				if actionOwnsCall[id] && id != "" {
					// The action event for this tool_call_id carries the output; the
					// stored result is never a second row, and it may arrive before
					// or after the action row. Keep the text for the action when the
					// action stored no output.
					if index, ok := actionEventByCall[id]; ok {
						if out[index].Result == nil && strings.TrimSpace(m.Content) != "" {
							text := m.Content
							out[index].Result = &text
							out[index].Detail = m.Content
							out[index].ResultPreview = previewLine(m.Content)
						}
					} else if strings.TrimSpace(m.Content) != "" {
						actionOwnedPendingResult[id] = m.Content
					}
					continue
				}
				if emittedToolResult[id] && id != "" {
					continue
				}
				ev := trajectoryDetailEvent{
					ID: "m" + strconv.Itoa(m.Seq), Kind: "TOOL", Lane: "tools",
					Detail: m.Content, Turn: turn, Step: step, ResultPreview: previewLine(m.Content),
				}
				if block, ok := blockByID[id]; ok {
					ev.Schema = block.Name
					ev.Summary = toolSummary(block.Name, block.Arguments, workspace)
					ev.Description = tools.DescriptionOf(block.Arguments)
					ev.ToolCalls = []event.ToolCallBlock{block}
				} else {
					ev.Summary = "tool result"
				}
				if strings.TrimSpace(m.Content) != "" {
					text := m.Content
					ev.Result = &text
				}
				if id != "" {
					emittedToolResult[id] = true
				}
				appendEvent(ev)
				continue
			}
			ev := trajectoryDetailEvent{ID: "m" + strconv.Itoa(m.Seq), Summary: said(m.Content), Detail: withPictures(m)}
			ev.Turn, ev.Step = turn, step
			// A message's own time is its stored row time; a model call below
			// replaces it with the provider call's start.
			ev.Start = messageStart(m)
			switch m.Role {
			case "user":
				turn++
				step = 0
				ev.Kind, ev.Lane = "USER", "input"
				ev.Turn, ev.Step = turn, 0
			case "assistant":
				step++
				ev.Turn, ev.Step = turn, step
				ev.Kind, ev.Lane = "ASSISTANT", "model"
				key := [2]int{turn, step}
				var call *store.LLMCall
				if list := byStep[key]; len(list) > 0 {
					matched := list[0]
					byStep[key] = list[1:]
					callUsed[matched.Seq] = true
					call = &matched
					attachCall(&ev, matched)
				} else if !turnHasCalls[turn] {
					// No model call of this turn was stored: the session predates
					// the llm_calls table. A turn with calls but none for this step
					// is a message with no provider call (the finish summary).
					ev.Legacy = true
				}
				if len(ev.ToolCalls) == 0 {
					ev.ToolCalls = messageToolBlocks(m.ToolCalls)
				}
				// WEB-29 T1: a tool-call-only provider message has no text content,
				// but the page must still show one ASSISTANT event per provider
				// call, so give it a readable summary.
				if strings.TrimSpace(ev.Summary) == "" {
					names := make([]string, 0, len(ev.ToolCalls))
					for _, block := range ev.ToolCalls {
						if block.Name != "" {
							names = append(names, block.Name)
						}
					}
					switch {
					case len(names) > 0:
						ev.Summary = "calls " + strings.Join(names, ", ")
					case call != nil && strings.TrimSpace(call.Model) != "":
						ev.Summary = call.Model
					default:
						ev.Summary = "model call"
					}
				}
				ev.ResultPreview = previewLine(m.Content)
				appendEvent(ev)
				// A retried/second provider call in the same step is its own event.
				for _, call := range byStep[key] {
					if callUsed[call.Seq] {
						continue
					}
					callUsed[call.Seq] = true
					extra := trajectoryDetailEvent{
						ID: "c" + strconv.Itoa(call.Seq), Kind: "ASSISTANT", Lane: "model",
						Turn: turn, Step: step, Summary: call.Model,
					}
					attachCall(&extra, call)
					appendEvent(extra)
				}
				continue
			default:
				ev.Kind, ev.Lane = "CONTEXT", "input"
				ev.ResultPreview = previewLine(m.Content)
			}
			appendEvent(ev)
			continue
		}

		a := acts[it.action]
		ev := trajectoryDetailEvent{
			ID: "a" + strconv.Itoa(a.Seq), Kind: "TOOL", Lane: "tools",
			Summary: toolSummary(a.Tool, string(a.Args), workspace), Detail: a.Output,
			Turn: turn, Step: step, Schema: a.Tool, ResultPreview: previewLine(a.Output),
			Description: tools.DescriptionOf(string(a.Args)),
		}
		if strings.TrimSpace(a.Output) != "" {
			text := a.Output
			ev.Result = &text
		} else if block := actionBlock[it.action]; block.ID != "" {
			if pending, ok := actionOwnedPendingResult[block.ID]; ok && strings.TrimSpace(pending) != "" {
				text := pending
				ev.Result = &text
				ev.Detail = pending
				ev.ResultPreview = previewLine(pending)
			}
		}
		if block := actionBlock[it.action]; block.Name != "" {
			ev.ToolCalls = []event.ToolCallBlock{block}
		}
		if len(ev.ToolCalls) > 0 && ev.ToolCalls[0].ID != "" {
			actionEventByCall[ev.ToolCalls[0].ID] = len(out)
		}
		if len(ev.ToolCalls) == 0 {
			ev.ToolCalls = []event.ToolCallBlock{{Name: a.Tool, Arguments: string(a.Args)}}
		}
		if decision := refusedDecision(a); decision != "" {
			// A refused action never ran: no start, duration, timing or exit code.
			ev.Decision = decision
			appendEvent(ev)
			continue
		}
		// New/recorded rows carry timing; a truly old row keeps both null.
		if a.StartedAt == nil && a.ExitCode == nil {
			ev.Legacy = true
		}
		if a.StartedAt != nil || a.ExitCode != nil {
			duration := a.DurationMS
			ev.DurationMS = &duration
		}
		if a.StartedAt != nil {
			started := a.StartedAt.UTC().Format(time.RFC3339)
			ev.Start = &started
			// 0.7.1 A8: the Timing tab reads the same block as a model call;
			// a tool has no first token, generation time or throughput.
			ev.Timing = &trajectoryTiming{StartedAt: started, DurationMS: a.DurationMS}
		}
		ev.ExitCode = a.ExitCode
		appendEvent(ev)
	}

	// A recorded provider call with no matching stored assistant message (an
	// older or partially stored session) is still one ASSISTANT event.
	for _, call := range calls {
		if callUsed[call.Seq] {
			continue
		}
		callUsed[call.Seq] = true
		summary := strings.TrimSpace(call.Model)
		if summary == "" {
			summary = "model call"
		}
		ev := trajectoryDetailEvent{
			ID: "c" + strconv.Itoa(call.Seq), Kind: "ASSISTANT", Lane: "model",
			Turn: call.Turn, Step: call.Step, Summary: summary,
		}
		attachCall(&ev, call)
		appendEvent(ev)
	}
	return out
}

// sameToolArguments compares two JSON argument documents semantically, so the
// legacy (pre-column) action fallback pairs on recorded data, never order.
func sameToolArguments(a, b string) bool {
	var compactA, compactB bytes.Buffer
	if json.Compact(&compactA, []byte(a)) == nil && json.Compact(&compactB, []byte(b)) == nil {
		return compactA.String() == compactB.String()
	}
	return strings.TrimSpace(a) == strings.TrimSpace(b)
}

// toolSummary is the one-line tool title: the tool name and the display
// target the chat row shows (0.7.1 A25). A call whose arguments name no target
// keeps its short arguments.
func toolSummary(tool, args, workspace string) string {
	if view := toolCallView(tool, []byte(args), workspace); view.Target != "" {
		return tool + " " + view.Target
	}
	args = strings.TrimSpace(args)
	if args == "" || args == "{}" || args == "null" {
		return tool
	}
	var compact strings.Builder
	for _, r := range args {
		if r == '\n' || r == '\r' || r == '\t' {
			compact.WriteByte(' ')
			continue
		}
		compact.WriteRune(r)
	}
	text := strings.Join(strings.Fields(compact.String()), " ")
	runes := []rune(text)
	if len(runes) > maxToolArgsRunes {
		text = string(runes[:maxToolArgsRunes-1]) + "…"
	}
	return tool + " " + text
}

// attachCall copies one joined llm_calls row into the event.
func attachCall(ev *trajectoryDetailEvent, call store.LLMCall) {
	started := call.StartedAt.UTC().Format(time.RFC3339)
	if !call.StartedAt.IsZero() {
		start := started
		ev.Start = &start
		duration := call.DurationMS
		ev.DurationMS = &duration
	}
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
		ev.Tokens = &trajectoryTokens{Prompt: call.PromptTokens, Completion: call.CompletionTokens, Reasoning: call.ReasoningTokens, Cached: call.CachedTokens}
	}
	if call.ReasoningText != "" {
		text := call.ReasoningText
		ev.Reasoning = &text
	}
	ev.ToolCalls = decodedToolCalls(call.ToolCalls)
	if spans := decodedRateLimits(call.RateLimits); len(spans) > 0 {
		ev.RateLimits = spans
		var waited int64
		for _, sp := range spans {
			waited += sp.WaitedMS
		}
		timing.RateLimitWaitMS = &waited
	}
}

// decodedRateLimits decodes the stored 429 waits; NULL or unreadable data
// yields nil, so such a row displays exactly as before.
func decodedRateLimits(raw []byte) []event.RateLimitSpan {
	if len(raw) == 0 {
		return nil
	}
	var spans []event.RateLimitSpan
	if err := json.Unmarshal(raw, &spans); err != nil || len(spans) == 0 {
		return nil
	}
	return spans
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

// leadCalls drops the agents' calls (v0.9.0), keeping the lead's in order.
func leadCalls(calls []store.LLMCall) []store.LLMCall {
	out := make([]store.LLMCall, 0, len(calls))
	for _, call := range calls {
		if call.Agent == "" {
			out = append(out, call)
		}
	}
	return out
}

// withAgentEvents adds the agents' stored model calls (v0.9.0) to the lead's
// trajectory: one ASSISTANT event per call and one TOOL event per tool call
// it made, each carrying the agent, the tool result read from the scout's
// masked transcript. An agent's events follow the lead's events of the same
// turn, before the next turn starts.
func withAgentEvents(lead []trajectoryDetailEvent, calls []store.LLMCall, runs []store.AgentRun, workspace string) []trajectoryDetailEvent {
	results := map[string]map[string]string{}
	for _, run := range runs {
		var msgs []llm.Message
		if len(run.Transcript) == 0 || json.Unmarshal(run.Transcript, &msgs) != nil {
			continue
		}
		for _, m := range msgs {
			if m.Role != llm.RoleTool || m.ToolCallID == "" {
				continue
			}
			if results[run.Agent] == nil {
				results[run.Agent] = map[string]string{}
			}
			results[run.Agent][m.ToolCallID] = redact.String(m.Content)
		}
	}
	byTurn := map[int][]trajectoryDetailEvent{}
	var turns []int
	for _, call := range calls {
		if call.Agent == "" {
			continue
		}
		summary := strings.TrimSpace(call.Model)
		if summary == "" {
			summary = "model call"
		}
		ev := trajectoryDetailEvent{
			ID: "c" + strconv.Itoa(call.Seq), Kind: "ASSISTANT", Lane: "model",
			Turn: call.Turn, Step: call.Step, Summary: summary, Agent: call.Agent,
		}
		attachCall(&ev, call)
		if _, seen := byTurn[call.Turn]; !seen {
			turns = append(turns, call.Turn)
		}
		group := append(byTurn[call.Turn], ev)
		for i, block := range ev.ToolCalls {
			if block.Name == "finish" {
				continue
			}
			tool := trajectoryDetailEvent{
				ID: "c" + strconv.Itoa(call.Seq) + "t" + strconv.Itoa(i+1), Kind: "TOOL", Lane: "tools",
				Turn: call.Turn, Step: call.Step, Schema: block.Name, Agent: call.Agent,
				Summary:     toolSummary(block.Name, block.Arguments, workspace),
				Description: tools.DescriptionOf(block.Arguments),
				ToolCalls:   []event.ToolCallBlock{block},
			}
			if text, ok := results[call.Agent][block.ID]; ok && strings.TrimSpace(text) != "" {
				tool.Result, tool.Detail, tool.ResultPreview = &text, text, previewLine(text)
			}
			group = append(group, tool)
		}
		byTurn[call.Turn] = group
	}
	if len(turns) == 0 {
		return lead
	}
	sort.Ints(turns)
	out := make([]trajectoryDetailEvent, 0, len(lead)+len(calls))
	next := 0
	flush := func(before int) {
		for next < len(turns) && turns[next] < before {
			out = append(out, byTurn[turns[next]]...)
			next++
		}
	}
	for _, ev := range lead {
		flush(ev.Turn)
		out = append(out, ev)
	}
	flush(int(^uint(0) >> 1))
	return out
}
