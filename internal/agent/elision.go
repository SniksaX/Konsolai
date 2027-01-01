package agent

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/tools"
)

type ElideStats struct {
	Count  int
	Before int
	After  int
}

func ctxPct(n, window int) int {
	if window <= 0 {
		return 0
	}
	return int(float64(n)*100/float64(window) + 0.5)
}

func FormatElide(s ElideStats, window int) string {
	if s.Count == 0 {
		return ""
	}
	return fmt.Sprintf("  elided %d tool outputs (ctx %d%% -> %d%%)",
		s.Count, ctxPct(s.Before, window), ctxPct(s.After, window))
}

func (cfg Config) elideTrigger() float64 {
	if cfg.ElideTrigger > 0 {
		return cfg.ElideTrigger
	}
	return contextTrigger
}

func (cfg Config) elideTarget() float64 {
	if cfg.ElideTarget > 0 {
		return cfg.ElideTarget
	}
	return contextTarget
}

func shouldElide(estimate, window, cap int, trigger float64) bool {
	if window <= 0 {
		return false
	}
	if trigger <= 0 {
		trigger = contextTrigger
	}
	if float64(estimate) > trigger*float64(window) {
		return true
	}
	return window-estimate-contextSafety < cap/2
}

func isElided(s string) bool {
	return strings.HasPrefix(s, elidedPrefix) || strings.HasPrefix(s, elidedReadPrefix)
}

func isPlanTool(msgs []llm.Message, i int) bool {
	id := msgs[i].ToolCallID
	if id == "" {
		return false
	}
	for j := i - 1; j >= 0; j-- {
		if msgs[j].Role != llm.RoleAssistant {
			continue
		}
		for _, c := range msgs[j].ToolCalls {
			if c.ID == id && c.Function.Name == "propose_plan" {
				return true
			}
		}
	}
	return false
}

func toolCallOf(msgs []llm.Message, i int) (name, args string) {
	id := msgs[i].ToolCallID
	if id == "" {
		return "tool", ""
	}
	for j := i - 1; j >= 0; j-- {
		if msgs[j].Role != llm.RoleAssistant {
			continue
		}
		for _, c := range msgs[j].ToolCalls {
			if c.ID == id {
				n := c.Function.Name
				if n == "" {
					n = "tool"
				}
				return n, c.Function.Arguments
			}
		}
	}
	return "tool", ""
}

func toolNameOf(msgs []llm.Message, i int) string {
	n, _ := toolCallOf(msgs, i)
	return n
}

func pathFromArgs(raw string) string {
	var a struct {
		Path string `json:"path"`
	}
	_ = json.Unmarshal([]byte(raw), &a)
	return a.Path
}

func dropSpanByID(spans []readSpan, id string) []readSpan {
	if id == "" {
		return spans
	}
	out := spans[:0]
	for _, sp := range spans {
		if sp.toolID != id {
			out = append(out, sp)
		}
	}
	return out
}

func spanVisible(sp readSpan, msgs []llm.Message) bool {
	if sp.toolID == "" {
		return false
	}
	for _, m := range msgs {
		if m.Role != llm.RoleTool || m.ToolCallID != sp.toolID {
			continue
		}
		if isElided(m.Content) || strings.HasPrefix(m.Content, readNotePrefix) {
			return false
		}
		return true
	}
	return false
}

func capElideOutline(s string) string {
	if len(s) <= elideOutlineCap {
		return s
	}
	s = s[:elideOutlineCap]
	for len(s) > 0 && !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}

func fileElidePlaceholder(abs, rel string) (string, bool) {
	if abs == "" {
		return "", false
	}
	fi, err := os.Stat(abs)
	if err != nil || fi.IsDir() {
		return "", false
	}
	if rel == "" {
		rel = filepath.Base(abs)
	}
	n := fileLineCount(abs)
	outline := capElideOutline(tools.FileOutline(abs, rel))
	return fmt.Sprintf("[elided] %s (%d lines). Outline:\n%s\nRe-read only the specific line ranges you need.", rel, n, outline), true
}

func elideSummary(content string) string {
	s := strings.TrimSpace(content)
	s = strings.TrimPrefix(s, "error: ")
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	s = strings.TrimSpace(s)
	if s == "" {
		s = "output"
	}
	r := []rune(s)
	if len(r) > elideSummaryMax {
		s = string(r[:elideSummaryMax])
	}
	return s
}

func elidedMarker(tool, summary string) string {
	return fmt.Sprintf("[tool output elided: %s %s]", tool, summary)
}

type readSpan struct {
	abs   string
	hash  string
	start int
	end   int
	// askedStart and askedEnd are the lines the call requested. An identical
	// repeat is deduped even when the answer was capped; a different range is
	// deduped only when the shown lines already cover it.
	askedStart int
	askedEnd   int
	step       int
	toolID     string
	// at finds the version of abs that counts now, or is nil for the disk.
	at func(abs string) string
}

func parseReadRange(raw string) (start, end int) {
	var a struct {
		StartLine int `json:"start_line"`
		EndLine   int `json:"end_line"`
	}
	_ = json.Unmarshal([]byte(raw), &a)
	start = a.StartLine
	if start < 1 {
		start = 1
	}
	return start, a.EndLine
}

func parseReadHeader(out string) (start, end int, ok bool) {
	line, _, _ := strings.Cut(out, "\n")
	i := strings.LastIndex(line, "(lines ")
	if i < 0 {
		return 0, 0, false
	}
	rest := strings.TrimSuffix(strings.TrimSpace(line[i+7:]), ")")
	rest, _, _ = strings.Cut(rest, " of ")
	var a, b int
	if _, err := fmt.Sscanf(rest, "%d-%d", &a, &b); err != nil {
		return 0, 0, false
	}
	return a, b, true
}

func fileSHA256(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return fmt.Sprintf("%x", sum), nil
}

func fileLineCount(path string) int {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	n := 0
	if len(b) == 0 {
		return 0
	}
	for _, c := range b {
		if c == '\n' {
			n++
		}
	}
	if b[len(b)-1] != '\n' {
		n++
	}
	return n
}

func (s readSpan) covers(start, end int) bool {
	if s.start > start {
		return false
	}
	return s.end >= end
}

func findReadSpan(spans []readSpan, abs, hash string, start, end int) (readSpan, bool) {
	for i := len(spans) - 1; i >= 0; i-- {
		sp := spans[i]
		if sp.abs != abs || sp.hash != hash {
			continue
		}
		if sp.covers(start, end) || (sp.askedStart == start && sp.askedEnd == end) {
			return sp, true
		}
	}
	return readSpan{}, false
}

func purgeElidedReads(spans []readSpan, msgs []llm.Message) []readSpan {
	dead := map[string]bool{}
	for _, m := range msgs {
		if m.Role == llm.RoleTool && isElided(m.Content) && m.ToolCallID != "" {
			dead[m.ToolCallID] = true
		}
	}
	if len(dead) == 0 {
		return spans
	}
	out := spans[:0]
	for _, sp := range spans {
		if !dead[sp.toolID] {
			out = append(out, sp)
		}
	}
	return out
}

// elideOneTool shortens the oldest long part outside the last messages: the
// arguments of a message with calls, or the result of one call.
func elideOneTool(msgs []llm.Message, spans *[]readSpan, seen map[string]struct{}) bool {
	limit := len(msgs) - protectLastMsgs
	if limit <= 0 {
		return false
	}
	for i := 0; i < limit; i++ {
		if calls := msgs[i].ToolCalls; msgs[i].Role == llm.RoleAssistant && elideCalls(&msgs[i]) {
			for _, c := range calls {
				if seen != nil {
					delete(seen, c.Function.Name+"\x00"+canonicalJSON(c.Function.Arguments))
				}
			}
			return true
		}
		if msgs[i].Role != llm.RoleTool || isElided(msgs[i].Content) {
			continue
		}
		if isPlanTool(msgs, i) {
			continue
		}
		name, args := toolCallOf(msgs, i)
		rel := pathFromArgs(args)
		abs := rel
		id := msgs[i].ToolCallID
		if spans != nil {
			for _, sp := range *spans {
				if sp.toolID == id && sp.abs != "" {
					abs = sp.abs
					if rel == "" {
						rel = filepath.Base(abs)
					}
					if sp.at != nil {
						abs = sp.at(abs)
					}
					break
				}
			}
		}
		if !filepath.IsAbs(abs) && abs != "" {
			if a, err := filepath.Abs(abs); err == nil {
				abs = a
			}
		}
		replaced := false
		if name == "read_file" || name == "outline" {
			if ph, ok := fileElidePlaceholder(abs, rel); ok {
				msgs[i].Content = ph
				replaced = true
			}
		}
		if !replaced {
			if name == "" {
				name = "tool"
			}
			msgs[i].Content = elidedMarker(name, elideSummary(msgs[i].Content))
		}
		if spans != nil {
			*spans = dropSpanByID(*spans, id)
		}
		if seen != nil && name != "" && args != "" {
			delete(seen, name+"\x00"+canonicalJSON(args))
		}
		return true
	}
	return false
}

func lastUserTask(msgs []llm.Message, task string) int {
	idx := -1
	for i, m := range msgs {
		if m.Role == llm.RoleUser && m.Content == task {
			idx = i
		}
	}
	return idx
}

// trimResultKeep is how many bytes of an older tool result survive the
// emergency trim.
const trimResultKeep = 400

// elideToolResult shortens a tool result to about keep bytes, on a character
// boundary, and appends how many bytes were left out.
func elideToolResult(content string, keep int) string {
	if len(content) <= keep {
		return content
	}
	cut := keep
	for cut > 0 && !utf8.RuneStart(content[cut]) {
		cut--
	}
	return fmt.Sprintf("%s\n[elided: %d bytes]", content[:cut], len(content)-cut)
}

func aggressiveTrim(msgs []llm.Message, userIdx int) []llm.Message {
	if len(msgs) == 0 {
		return msgs
	}
	keep := make([]bool, len(msgs))
	if msgs[0].Role == llm.RoleSystem {
		keep[0] = true
	}
	if userIdx >= 0 && userIdx < len(msgs) {
		keep[userIdx] = true
	}
	for i, m := range msgs {
		// What the user wrote while the turn ran belongs to the request.
		if userIdx >= 0 && i > userIdx && m.Role == llm.RoleUser && m.Content != MaxStepsNote {
			keep[i] = true
		}
	}
	for i, m := range msgs {
		if m.Role != llm.RoleTool || !isPlanTool(msgs, i) {
			continue
		}
		keep[i] = true
		for j := i - 1; j >= 0; j-- {
			if msgs[j].Role == llm.RoleAssistant {
				keep[j] = true
				break
			}
		}
	}
	start := len(msgs) - 4
	if start < 0 {
		start = 0
	}
	for i := start; i < len(msgs); i++ {
		keep[i] = true
	}
	// Never keep a tool reply without its assistant, and keep every reply of a
	// kept assistant, so the emergency trim cannot cut a tool_calls group.
	for i := 0; i < len(msgs); i++ {
		if !keep[i] || msgs[i].Role != llm.RoleTool {
			continue
		}
		for j := i - 1; j >= 0; j-- {
			if msgs[j].Role != llm.RoleAssistant {
				continue
			}
			keep[j] = true
			for k := j + 1; k < len(msgs) && msgs[k].Role == llm.RoleTool; k++ {
				keep[k] = true
			}
			break
		}
	}
	// The newest tool result is what the model is acting on: it stays whole.
	// Older kept results are shortened and say so.
	newest := -1
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == llm.RoleTool {
			newest = i
			break
		}
	}
	out := make([]llm.Message, 0, len(msgs))
	for i, m := range msgs {
		if !keep[i] {
			continue
		}
		if m.Role == llm.RoleTool && i != newest {
			m.Content = elideToolResult(m.Content, trimResultKeep)
		}
		out = append(out, m)
	}
	// The trim can cut an assistant tool_calls message away from its replies;
	// repair the pairs before the retry so the provider always accepts them.
	return llm.RepairToolCalls(out)
}

func (cfg Config) prepCall(msgs []llm.Message, tools []llm.ToolSpec, spans *[]readSpan, seen map[string]struct{}) (estimate, maxTokens int, elide ElideStats, err error) {
	return prepareCall(cfg.Client, msgs, tools, cfg.Intent, spans, seen, cfg.tokenCap(), cfg.elideTrigger(), cfg.elideTarget())
}

func PrepareCall(client *llm.Client, msgs []llm.Message, tools []llm.ToolSpec, intent string) (estimate, maxTokens int, elide ElideStats, err error) {
	return prepareCall(client, msgs, tools, intent, nil, nil, 0, 0, 0)
}

func prepareCall(client *llm.Client, msgs []llm.Message, tools []llm.ToolSpec, intent string, spans *[]readSpan, seen map[string]struct{}, overrideCap int, trigger, target float64) (estimate, maxTokens int, elide ElideStats, err error) {
	window := client.ContextWindow()
	cap := overrideCap
	if cap <= 0 {
		cap = ProfileCap(intent)
	}
	if trigger <= 0 {
		trigger = contextTrigger
	}
	if target <= 0 {
		target = contextTarget
	}
	estimate = client.EstimatePromptTokens(msgs, tools)
	if shouldElide(estimate, window, cap, trigger) {
		elide.Before = estimate
		for {
			est := client.EstimatePromptTokens(msgs, tools)
			if float64(est) <= target*float64(window) {
				break
			}
			if !elideOneTool(msgs, spans, seen) {
				break
			}
			elide.Count++
		}
		estimate = client.EstimatePromptTokens(msgs, tools)
		elide.After = estimate
	}
	if window-estimate-contextSafety < minOutputTokens {
		return estimate, 0, elide, ErrContextOverflow
	}
	return estimate, MaxTokensFor(window, estimate, cap), elide, nil
}

// readNotePrefix starts the short reply for a read already in this turn.
const readNotePrefix = "already read and unchanged"

// currentPath is where the version of a file that the tools read lies on disk,
// or "" when there is none.
func (cfg Config) currentPath(abs string) string {
	at, err := tools.CurrentPath(cfg.Guard, cfg.Box, abs)
	if err != nil {
		return ""
	}
	return at
}

func skipCoveredRead(action tools.Action, call llm.ToolCall, spans []readSpan, msgs []llm.Message, cfg Config) (bool, llm.Message) {
	type hasResolved interface{ ResolvedPath() string }
	rp, ok := action.(hasResolved)
	if !ok {
		return false, llm.Message{}
	}
	abs := rp.ResolvedPath()
	hash, err := fileSHA256(cfg.currentPath(abs))
	if err != nil {
		return false, llm.Message{}
	}
	start, end := parseReadRange(call.Function.Arguments)
	if end < 1 {
		end = fileLineCount(cfg.currentPath(abs))
	}
	sp, ok := findReadSpan(spans, abs, hash, start, end)
	if !ok || !spanVisible(sp, msgs) {
		return false, llm.Message{}
	}
	summary := action.Summary()
	emit(cfg, event.ToolStarted{ID: call.ID, Tool: call.Function.Name, Summary: summary, Notes: true, Skipped: "already shown",
		Description: tools.DescriptionOf(call.Function.Arguments)})
	return true, llm.Message{
		Role:       llm.RoleTool,
		Content:    fmt.Sprintf("%s since step %d (lines %d-%d); its content is above.", readNotePrefix, sp.step, sp.start, sp.end),
		ToolCallID: call.ID,
	}
}

const (
	resumeTokenCap   = 6000
	resumeArgMax     = 200
	resumeToolElided = "[tool output from an earlier turn elided]"
)

func LeanResume(hist []llm.Message, tokensPerChar float64) []llm.Message {
	if len(hist) == 0 {
		return hist
	}
	if tokensPerChar <= 0 {
		tokensPerChar = 0.30
	}
	lastUser := -1
	for i := len(hist) - 1; i >= 0; i-- {
		if hist[i].Role == llm.RoleUser {
			lastUser = i
			break
		}
	}
	out := make([]llm.Message, len(hist))
	copy(out, hist)
	for i := range out {
		if n := len(out[i].ToolCalls); n > 0 {
			tcs := make([]llm.ToolCall, n)
			copy(tcs, out[i].ToolCalls)
			out[i].ToolCalls = tcs
		}
	}
	for i := range out {
		if out[i].Role == llm.RoleAssistant {
			for j := range out[i].ToolCalls {
				out[i].ToolCalls[j].Function.Arguments = resumeArguments(out[i].ToolCalls[j].Function.Arguments)
			}
		}
		if i < lastUser && out[i].Role == llm.RoleTool {
			out[i].Content = resumeToolElided
		}
	}
	for resumeTokens(out, tokensPerChar) > resumeTokenCap && canDropPair(out) {
		out = dropOldestPair(out)
	}
	return out
}

// resumeArgPreview is how many characters of an elided argument string stay
// visible in its replacement.
const resumeArgPreview = 120

// resumeArguments is the argument string of a replayed tool call. A short,
// valid one stays whole. Anything else becomes a valid JSON object that says it
// was elided: providers such as llama.cpp parse every replayed argument string
// and answer HTTP 500 on a string that was cut in the middle.
func resumeArguments(args string) string {
	if len(args) <= resumeArgMax && json.Valid([]byte(args)) {
		return args
	}
	preview := args
	if r := []rune(preview); len(r) > resumeArgPreview {
		preview = string(r[:resumeArgPreview])
	}
	b, err := json.Marshal(struct {
		Elided  bool   `json:"elided"`
		Bytes   int    `json:"bytes"`
		Preview string `json:"preview"`
	}{true, len(args), preview})
	if err != nil {
		return `{"elided":true}`
	}
	return string(b)
}

func resumeTokens(msgs []llm.Message, ratio float64) int {
	return int(float64(llm.MessageChars(msgs)) * ratio)
}

func canDropPair(msgs []llm.Message) bool {
	users := 0
	for _, m := range msgs {
		if m.Role == llm.RoleUser {
			users++
		}
	}
	if users >= 2 {
		return true
	}
	return len(msgs) > 0 && msgs[0].Role != llm.RoleUser && users >= 1
}

func dropOldestPair(msgs []llm.Message) []llm.Message {
	if len(msgs) == 0 {
		return msgs
	}
	if msgs[0].Role != llm.RoleUser {
		i := 0
		for i < len(msgs) && msgs[i].Role != llm.RoleUser {
			i++
		}
		if i > 0 {
			return msgs[i:]
		}
	}
	i := 1
	for i < len(msgs) && msgs[i].Role != llm.RoleUser {
		i++
	}
	return msgs[i:]
}
