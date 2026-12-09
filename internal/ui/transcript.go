package ui

// The REPL transcript (v0.8.3 group 5) is a TTY-only way of drawing a turn's
// steps. It is on only when EventSinkOptions.Transcript is set, which the
// frontends do only for a color terminal on stdout: a piped one-shot, --plain
// or NO_COLOR keep the historical bytes of eventsink_terminal.go.
//
// Rules, the same as the web Work card where both show the same thing:
//   - a step line leads with the call's description: "▸ Shell · Inspect repo
//     layout", then "✓ 0.4s" or "✗ exit 1 · 0.4s" when it ends. A call with no
//     description keeps the historical summary and finish line;
//   - a line never wraps: it is cut to the terminal width with "…", and the
//     width is read again on SIGWINCH;
//   - a command shows the last 5 lines of its output (15 when it failed), then
//     "+N lines" when it printed more;
//   - consecutive reads, listings and searches that finished cleanly fold into
//     one line ("▸ Read 4 files");
//   - a model call that reasoned prints one dim "thinking · 3.2s" line, never
//     the reasoning text;
//   - after a plan is approved the plan steps are a compact to-do block kept
//     under the transcript and redrawn in place; it is printed once in its
//     final state when the answer starts or the turn ends;
//   - the turn's agents (v0.9.0) are a compact block the same way: one line
//     per agent with its name, status, current step, tokens and time. An
//     agent's own steps and output never reach the lead's transcript.

import (
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/rivo/uniseg"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/redact"
	"github.com/SniksaX/Konsolai/internal/ui/theme"
)

const (
	// tailLines is how many output lines a finished command shows.
	tailLines = 5
	// tailLinesFailed is how many output lines a failed command shows.
	tailLinesFailed = 15
	// todoFoldAbove is the item count above which done items fold.
	todoFoldAbove = 5
	// maxStepOutput caps the output one step keeps for its tail.
	maxStepOutput = 256 * 1024
)

// TranscriptEnabled reports whether a terminal frontend should draw the REPL
// transcript: stdout is a terminal, plain output is off and colors are on
// (NO_COLOR unset, TERM not dumb).
func TranscriptEnabled(plain bool) bool {
	if plain || os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb" {
		return false
	}
	return stdoutTTY()
}

// liveCols is the terminal width the transcript cuts to, read again on each
// SIGWINCH.
var (
	liveCols  atomic.Int64
	widthOnce sync.Once
)

// watchWidth starts the one SIGWINCH watcher of the process.
func watchWidth() {
	widthOnce.Do(func() {
		liveCols.Store(int64(theme.TermWidth()))
		ch := make(chan os.Signal, 4)
		signal.Notify(ch, syscall.SIGWINCH)
		go func() {
			for range ch {
				liveCols.Store(int64(theme.TermWidth()))
			}
		}()
	})
}

// transcriptWidth is the current terminal width for the transcript.
func transcriptWidth() int {
	watchWidth()
	if n := int(liveCols.Load()); n > 0 {
		return n
	}
	return 80
}

// trStep is one running call.
type trStep struct {
	tool  string
	kind  string
	desc  string
	start string
	out   strings.Builder
	full  bool
}

// trFold is the unit printed last when it is a clean read, listing or search
// (or a fold of them): its two lines can be rewritten in place.
type trFold struct {
	kind  string
	count int
	dur   time.Duration
}

// transcript is the per-sink state of the REPL transcript.
type transcript struct {
	width func() int
	now   func() time.Time

	steps map[string]*trStep
	// fold is the foldable unit directly above the cursor, nil when anything
	// else was printed after it.
	fold *trFold
	// startedRows is the start line of a running foldable call printed after
	// fold (1) or 0.
	startedRows int

	// thinkFrom is when the current model call started reasoning; zero when
	// no reasoning is pending.
	thinkFrom time.Time
	thinkSeen bool
	// answered is set once the answer text started: a late model_call must
	// not print a thinking line under the answer.
	answered bool

	planSteps  []string
	planStatus map[int]string
	planOn     bool
	planDone   bool

	// Footer data of the turn (main agent only).
	promptTok int
	cachedTok int

	// agents is the turn's agents block (v0.9.0), in start order.
	agents     []*trAgent
	agentsDone bool
}

// trAgent is one line of the agents block.
type trAgent struct {
	id, name, status, step string
	tokens                 int
	start                  time.Time
	took                   time.Duration
	ended                  bool
}

func newTranscript(width func() int, now func() time.Time) *transcript {
	if width == nil {
		width = transcriptWidth
	}
	if now == nil {
		now = time.Now
	}
	return &transcript{width: width, now: now, steps: map[string]*trStep{}}
}

// cols is the width lines are cut to: one column is kept free so a line that
// fills the terminal never makes the cursor wrap.
func (t *transcript) cols() int {
	w := t.width()
	if w < 20 {
		w = 20
	}
	return w - 1
}

// seg is one styled part of a line; the plain text is cut before styling, so
// a cut line keeps its colors.
type seg struct {
	text  string
	style func(string) string
}

// cutSegs joins the segments, cut to width with "…" when they do not fit.
func cutSegs(width int, segs ...seg) string {
	total := 0
	for _, sg := range segs {
		total += theme.DisplayWidth(sg.text)
	}
	var b strings.Builder
	if total <= width {
		for _, sg := range segs {
			b.WriteString(styled(sg))
		}
		return b.String()
	}
	used := 0
	for _, sg := range segs {
		w := theme.DisplayWidth(sg.text)
		if used+w <= width-1 {
			b.WriteString(styled(sg))
			used += w
			continue
		}
		b.WriteString(styled(seg{text: cutText(sg.text, width-1-used) + "…", style: sg.style}))
		break
	}
	return b.String()
}

func styled(s seg) string {
	if s.style == nil || s.text == "" {
		return s.text
	}
	return s.style(s.text)
}

// cutText keeps the leading graphemes of s that fit in width columns.
func cutText(s string, width int) string {
	if width <= 0 {
		return ""
	}
	var b strings.Builder
	n := 0
	gr := uniseg.NewGraphemes(s)
	for gr.Next() {
		w := theme.DisplayWidth(gr.Str())
		if n+w > width {
			break
		}
		b.WriteString(gr.Str())
		n += w
	}
	return b.String()
}

// cutLine cuts one already-styled line to width, dropping its styles only
// when it must be cut.
func cutLine(line string, width int) string {
	if theme.VisibleWidth(line) <= width {
		return line
	}
	return cutText(theme.StripANSI(line), width-1) + "…"
}

// toolKind classifies a tool name like the web Work card (answerView.ts).
func toolKind(tool string) string {
	name := strings.ToLower(strings.TrimSpace(tool))
	switch name {
	case "read_file", "read_files", "read", "view_file", "cat":
		return "read"
	case "list_dir", "list_files", "list", "glob":
		return "list"
	case "search", "grep", "ripgrep", "find", "find_files":
		return "search"
	case "edit_file", "edit", "apply_patch":
		return "edit"
	case "write_file", "create_file", "mkdir":
		return "create"
	case "run_shell", "shell", "bash", "run_command", "command", "terminal":
		return "run"
	}
	return "other"
}

// toolTitle is the short name a step line leads with.
func toolTitle(tool, kind string) string {
	switch kind {
	case "run":
		return "Shell"
	case "read":
		return "Read"
	case "list":
		return "List"
	case "search":
		return "Search"
	case "edit":
		return "Edit"
	case "create":
		return "Write"
	}
	return tool
}

// foldLabel names a fold like the web groupLabel: "Read 4 files".
func foldLabel(kind string, n int) string {
	verb, one, many := "Read", "file", "files"
	switch kind {
	case "list":
		verb, one, many = "Listed", "folder", "folders"
	case "search":
		verb, one, many = "Ran", "search", "searches"
	}
	noun := many
	if n == 1 {
		noun = one
	}
	return fmt.Sprintf("%s %d %s", verb, n, noun)
}

func foldable(kind string) bool {
	return kind == "read" || kind == "list" || kind == "search"
}

// --- sticky block ---------------------------------------------------------

// sticky is the to-do block kept under the transcript. Every terminal writer
// erases it first (BeforeOutput, PauseLive, the sink and the guarded turn
// writer), so the block never leaves stray lines.
var sticky struct {
	mu   sync.Mutex
	w    io.Writer
	rows int
}

// stickyErase removes the drawn block, if any.
func stickyErase() {
	sticky.mu.Lock()
	defer sticky.mu.Unlock()
	if sticky.rows > 0 && sticky.w != nil {
		fmt.Fprint(sticky.w, "\r"+theme.CursorUp(sticky.rows)+theme.ClearBelow)
	}
	sticky.rows = 0
}

// stickyDraw draws lines as the block under the cursor.
func stickyDraw(w io.Writer, lines []string) {
	sticky.mu.Lock()
	defer sticky.mu.Unlock()
	if sticky.rows > 0 && sticky.w != nil {
		fmt.Fprint(sticky.w, "\r"+theme.CursorUp(sticky.rows)+theme.ClearBelow)
	}
	sticky.rows = 0
	sticky.w = w
	if len(lines) == 0 || promptOwned() {
		return
	}
	fmt.Fprint(w, "\r"+theme.ClearLine+strings.Join(lines, "\n")+"\n")
	sticky.rows = len(lines)
}

// --- sink side ------------------------------------------------------------

// trBefore runs before the sink writes anything in transcript mode: the block
// is erased and the fold above is no longer directly above.
func (s *EventSink) trBefore(keepFold bool) {
	stickyErase()
	if !keepFold {
		s.tr.fold = nil
		s.tr.startedRows = 0
	}
}

// trAfter redraws the sticky blocks: the to-do block while a plan runs, then
// the agents block while the turn's agents are shown.
func (s *EventSink) trAfter() {
	var lines []string
	if s.tr.planOn && !s.tr.planDone {
		lines = s.todoLines(false)
	}
	if len(s.tr.agents) > 0 && !s.tr.agentsDone {
		lines = append(lines, s.agentLines(false)...)
	}
	if len(lines) > 0 {
		stickyDraw(s.out, lines)
	}
}

// transcriptEmit handles one event in transcript mode and reports whether it
// did; an unhandled event takes the historical path.
func (s *EventSink) transcriptEmit(e event.Event) bool {
	t := s.tr
	if s.trAgentEvent(e) {
		return true
	}
	switch ev := e.(type) {
	case event.ToolStarted:
		if ev.Agent != "" {
			return true
		}
		s.trFlushThinking()
		s.trToolStarted(ev)
	case event.ToolFinished:
		if ev.Agent != "" {
			return true
		}
		s.trToolFinished(ev)
	case event.ToolRejected:
		if ev.Agent != "" {
			return true
		}
		s.trFlushThinking()
		s.trBefore(false)
		BeforeOutput()
		callLine, rejectLine := RejectCall(ev.Tool, ev.Args, ev.Reason)
		fmt.Fprintln(s.out, cutLine(CallIndent+callLine, t.cols()))
		fmt.Fprintln(s.out, cutLine(OutIndent+rejectLine, t.cols()))
		s.trAfter()
	case event.ToolOutput:
		if ev.Agent != "" {
			return true
		}
		if st, ok := t.steps[ev.ID]; ok && !st.full {
			st.out.WriteString(ev.Delta)
			if st.out.Len() > maxStepOutput {
				st.full = true
			}
		}
	case event.ReasoningDelta:
		if ev.Agent == "" && t.thinkFrom.IsZero() {
			t.thinkFrom = t.now()
		}
	case event.ModelStatus:
		switch ev.Phase {
		case event.ModelThinking:
			if t.thinkFrom.IsZero() {
				t.thinkFrom = t.now()
			}
		case event.ModelStreaming:
			s.trFlushThinking()
		}
	case event.ModelCall:
		if ev.Agent != "" {
			return true
		}
		if ev.PromptTokens != nil {
			t.promptTok += *ev.PromptTokens
		}
		if ev.CachedTokens != nil {
			t.cachedTok += *ev.CachedTokens
		}
		reasoned := ev.Reasoning != "" || (ev.ReasoningTokens != nil && *ev.ReasoningTokens > 0)
		if reasoned && t.thinkFrom.IsZero() && !t.thinkSeen && !t.answered {
			s.trThinkingLine(time.Duration(ev.DurationMS) * time.Millisecond)
		} else {
			s.trFlushThinking()
		}
		t.thinkSeen = false
	case event.PlanShown:
		t.planSteps = append([]string(nil), ev.Plan.Steps...)
		t.planStatus = map[int]string{}
		t.planOn, t.planDone = false, false
	case event.PlanProgress:
		if len(t.planSteps) == 0 || t.planDone {
			return true
		}
		t.planStatus[ev.Step] = ev.Status
		t.planOn = true
		s.trAfter()
	case event.TextDelta:
		s.trFlushThinking()
		t.answered = true
		s.trCommitPlan()
		s.trCommitAgents()
		s.trBefore(false)
		return false
	case event.AnswerEnded:
		s.trFlushThinking()
		t.answered = true
		s.trCommitPlan()
		s.trCommitAgents()
		s.trBefore(false)
		return false
	case event.Notice:
		s.trBefore(false)
		s.notice(ev)
		s.trAfter()
	case event.DiffStat:
		s.trBefore(false)
		s.diffStat(ev)
		s.trAfter()
	case event.StatsReady:
		s.trStats(ev)
	case event.TurnEnded:
		s.trFlushThinking()
		s.trCommitPlan()
		s.trCommitAgents()
		s.trBefore(false)
		s.trReset()
	case event.ConfirmRequired, event.FileChanged, event.AgentStarted, event.AgentEnded:
		// Data for other frontends.
	default:
		return false
	}
	return true
}

// trReset forgets the turn.
func (s *EventSink) trReset() {
	t := s.tr
	t.steps = map[string]*trStep{}
	t.fold, t.startedRows = nil, 0
	t.thinkFrom, t.thinkSeen, t.answered = time.Time{}, false, false
	t.planSteps, t.planStatus, t.planOn, t.planDone = nil, nil, false, false
	t.promptTok, t.cachedTok = 0, 0
	t.agents, t.agentsDone = nil, false
}

// trFlushThinking prints the pending thinking line.
func (s *EventSink) trFlushThinking() {
	t := s.tr
	if t.thinkFrom.IsZero() {
		return
	}
	d := t.now().Sub(t.thinkFrom)
	t.thinkFrom = time.Time{}
	t.thinkSeen = true
	s.trThinkingLine(d)
}

func (s *EventSink) trThinkingLine(d time.Duration) {
	s.trBefore(false)
	BeforeOutput()
	line := cutSegs(s.tr.cols(), seg{text: CallIndent + "thinking · " + formatEventDuration(d), style: Dim})
	fmt.Fprintln(s.out, line)
	s.trAfter()
}

// trToolStarted prints a step line.
func (s *EventSink) trToolStarted(ev event.ToolStarted) {
	t := s.tr
	kind := toolKind(ev.Tool)
	desc := strings.TrimSpace(ev.Description)
	st := &trStep{tool: ev.Tool, kind: kind, desc: desc}
	t.steps[ev.ID] = st
	keep := foldable(kind) && t.fold != nil && t.fold.kind == kind && t.startedRows == 0
	s.trBefore(keep)
	BeforeOutput()
	pal := Current()
	width := t.cols()
	var line string
	if desc != "" {
		line = cutSegs(width,
			seg{text: CallIndent},
			seg{text: "▸", style: func(x string) string { return theme.Style(theme.Accent, x) }},
			seg{text: " "},
			seg{text: toolTitle(ev.Tool, kind), style: func(x string) string { return theme.Style(theme.Primary, x) }},
			seg{text: " · ", style: pal.Muted},
			seg{text: desc, style: func(x string) string { return theme.Style(theme.Meta, x) }},
		)
	} else {
		summary := strings.TrimSpace(ev.Summary)
		if summary == "" {
			summary = ev.Tool
		}
		if ev.Notes {
			if ev.InPlan {
				summary += " " + pal.Muted("(in plan)")
			}
			if ev.ApprovedAll {
				summary += " " + pal.Muted("(outside plan, approved by a)")
			}
			if ev.Skipped != "" {
				summary += " (" + ev.Skipped + ", skipped)"
			}
		}
		line = cutLine(CallIndent+FormatToolSummary(summary), width)
	}
	st.start = line
	fmt.Fprintln(s.out, line)
	if keep {
		t.startedRows = 1
	} else if foldable(kind) {
		t.startedRows = 1
		t.fold = nil
	}
	s.trAfter()
}

// trToolFinished prints the finish line and the output tail, folding a clean
// read, listing or search into the unit above.
func (s *EventSink) trToolFinished(ev event.ToolFinished) {
	t := s.tr
	st, ok := t.steps[ev.ID]
	if !ok {
		st = &trStep{kind: toolKind(ev.Name)}
	}
	delete(t.steps, ev.ID)
	width := t.cols()
	if foldable(st.kind) && ev.OK && t.startedRows == 1 {
		// The start line is the last printed line.
		stickyErase()
		BeforeOutput()
		up := 1
		count, dur := 1, ev.Duration
		if t.fold != nil && t.fold.kind == st.kind {
			up += 2
			count += t.fold.count
			dur += t.fold.dur
		}
		fmt.Fprint(s.out, "\r"+theme.CursorUp(up)+theme.ClearBelow)
		if count == 1 {
			fmt.Fprintln(s.out, st.start)
		} else {
			fmt.Fprintln(s.out, cutSegs(width,
				seg{text: CallIndent},
				seg{text: "▸", style: func(x string) string { return theme.Style(theme.Accent, x) }},
				seg{text: " "},
				seg{text: foldLabel(st.kind, count), style: func(x string) string { return theme.Style(theme.Primary, x) }},
			))
		}
		fmt.Fprintln(s.out, s.trFinishLine(ev, st, count > 1, dur))
		t.fold = &trFold{kind: st.kind, count: count, dur: dur}
		t.startedRows = 0
		s.trAfter()
		return
	}
	s.trBefore(false)
	BeforeOutput()
	if st.kind == "run" {
		limit := tailLines
		if !ev.OK {
			limit = tailLinesFailed
		}
		for _, line := range tailOf(st.out.String(), limit, width) {
			fmt.Fprintln(s.out, line)
		}
	}
	fmt.Fprintln(s.out, s.trFinishLine(ev, st, false, ev.Duration))
	s.trAfter()
}

// trFinishLine is "✓ 0.4s", "✗ exit 1 · 0.4s", or the historical finish line
// for a call with no description.
func (s *EventSink) trFinishLine(ev event.ToolFinished, st *trStep, folded bool, took time.Duration) string {
	pal := Current()
	dur := formatEventDuration(took)
	mark, markStyle := "✓", pal.Success
	if !ev.OK {
		mark, markStyle = "✗", pal.Error
	}
	meta := ev.Meta
	if meta == "" {
		meta = ev.Summary
	}
	if !ev.OK && ev.ExitCode == nil && strings.TrimSpace(ev.Error) != "" {
		// A call refused before it ran (approval refused, code-running write)
		// shows why instead of its meta.
		meta = ev.Error
	}
	width := s.tr.cols()
	if st.desc == "" && !folded {
		return cutSegs(width, seg{text: OutIndent}, seg{text: mark, style: markStyle}, seg{text: " "},
			seg{text: meta, style: pal.Muted}, seg{text: " · ", style: pal.Muted}, seg{text: dur, style: pal.Muted})
	}
	if ev.OK || strings.TrimSpace(meta) == "" {
		return cutSegs(width, seg{text: OutIndent}, seg{text: mark, style: markStyle}, seg{text: " "}, seg{text: dur, style: pal.Muted})
	}
	return cutSegs(width, seg{text: OutIndent}, seg{text: mark, style: markStyle}, seg{text: " "},
		seg{text: meta, style: pal.Muted}, seg{text: " · ", style: pal.Muted}, seg{text: dur, style: pal.Muted})
}

// tailOf is the last n lines of out as gutter lines, then "+N lines" when out
// has more.
func tailOf(out string, n, width int) []string {
	out = strings.TrimRight(strings.ReplaceAll(out, "\r\n", "\n"), "\n")
	if strings.TrimSpace(out) == "" {
		return nil
	}
	lines := strings.Split(out, "\n")
	hidden := 0
	if len(lines) > n {
		hidden = len(lines) - n
		lines = lines[hidden:]
	}
	p := Current()
	res := make([]string, 0, len(lines)+1)
	for _, line := range lines {
		line = theme.StripANSI(strings.ReplaceAll(line, "\t", "    "))
		res = append(res, cutSegs(width, seg{text: OutIndent}, seg{text: "│ ", style: p.Subtle}, seg{text: line}))
	}
	if hidden > 0 {
		res = append(res, cutSegs(width, seg{text: OutIndent}, seg{text: fmt.Sprintf("+%d lines", hidden), style: p.Muted}))
	}
	return res
}

// todoLines is the to-do block: one line per plan step, or "K done" for the
// done items when the plan has more than todoFoldAbove steps.
func (s *EventSink) todoLines(final bool) []string {
	t := s.tr
	p := Current()
	width := t.cols()
	frame := braille[int(t.now().UnixNano()/int64(100*time.Millisecond))%len(braille)]
	var lines []string
	fold := len(t.planSteps) > todoFoldAbove
	done := 0
	for i := range t.planSteps {
		if t.planStatus[i+1] == event.StepDone {
			done++
		}
	}
	if fold && done > 0 {
		lines = append(lines, cutSegs(width, seg{text: CallIndent}, seg{text: "✓", style: p.Success}, seg{text: " "},
			seg{text: fmt.Sprintf("%d done", done), style: p.Muted}))
	}
	for i, step := range t.planSteps {
		status := t.planStatus[i+1]
		if fold && status == event.StepDone {
			continue
		}
		var mark seg
		text := seg{text: step}
		switch status {
		case event.StepInProgress:
			if final {
				mark = seg{text: "·", style: p.Muted}
			} else {
				mark = seg{text: frame, style: func(x string) string { return theme.Style(theme.Accent, x) }}
			}
		case event.StepDone:
			mark = seg{text: "✓", style: p.Success}
			text.style = p.Muted
		case event.StepFailed:
			mark = seg{text: "✗", style: p.Error}
		case event.StepSkipped:
			mark = seg{text: "–", style: p.Muted}
			text.style = p.Muted
		default:
			mark = seg{text: "·", style: p.Muted}
			text.style = p.Muted
		}
		lines = append(lines, cutSegs(width, seg{text: CallIndent}, mark, seg{text: " "}, text))
	}
	return lines
}

// trCommitPlan prints the to-do block once in its final state and stops
// redrawing it.
func (s *EventSink) trCommitPlan() {
	t := s.tr
	if !t.planOn || t.planDone {
		return
	}
	stickyErase()
	BeforeOutput()
	for _, line := range s.todoLines(true) {
		fmt.Fprintln(s.out, line)
	}
	t.planDone = true
	t.fold, t.startedRows = nil, 0
}

// planCounts is the done and total count of the turn's plan.
func (t *transcript) planCounts() (done, total int) {
	for i := range t.planSteps {
		if t.planStatus[i+1] == event.StepDone {
			done++
		}
	}
	return done, len(t.planSteps)
}

// trStats prints the historical summary line with the transcript extras: the
// plan count, tokens per second and the cache share.
func (s *EventSink) trStats(ev event.StatsReady) {
	if s.opts.Trace {
		fmt.Fprintln(s.errw, formatEventStatsLine(ev.Stats))
	}
	if !s.opts.ShowSummary || s.opts.HideSummary {
		return
	}
	s.trFlushThinking()
	s.trCommitPlan()
	s.trCommitAgents()
	s.trBefore(false)
	line := formatEventSummary(ev.Stats)
	if line == "" {
		return
	}
	st := ev.Stats
	var extra []string
	t := s.tr
	if done, total := t.planCounts(); total > 0 && (t.planOn || t.planDone) {
		extra = append(extra, fmt.Sprintf("plan %d/%d", done, total))
	}
	if st.Intent != "answer" && st.CompletionTokens > 0 && st.ModelTime > 0 {
		extra = append(extra, fmt.Sprintf("%d tok/s", int(float64(st.CompletionTokens)/st.ModelTime.Seconds()+0.5)))
	}
	if t.cachedTok > 0 && t.promptTok > 0 {
		extra = append(extra, fmt.Sprintf("cache %d%%", t.cachedTok*100/t.promptTok))
	}
	if len(extra) > 0 {
		line += " · " + strings.Join(extra, " · ")
	}
	fmt.Fprintln(s.errw)
	fmt.Fprintln(s.errw, cutLine("    "+Current().Muted(line), t.cols()))
}

// trAround brackets a write from a sink helper outside Emit (narration,
// warnings) in transcript mode; the returned func ends it.
func (s *EventSink) trAround() func() {
	s.mu.Lock()
	if s.tr == nil {
		// The lock alone: the lead's direct calls never interleave with an
		// agent's frame mid-line.
		return s.mu.Unlock
	}
	s.trBefore(false)
	return func() {
		s.trAfter()
		s.mu.Unlock()
	}
}

// GuardWriter wraps w so a write from outside the sink (the turn's own exit
// lines) first erases the to-do block. Without the transcript it returns w.
func (s *EventSink) GuardWriter(w io.Writer) io.Writer {
	if s == nil || s.tr == nil {
		return w
	}
	return guardWriter{s: s, w: w}
}

type guardWriter struct {
	s *EventSink
	w io.Writer
}

func (g guardWriter) Write(p []byte) (int, error) {
	g.s.mu.Lock()
	defer g.s.mu.Unlock()
	g.s.trBefore(false)
	return g.w.Write(p)
}

// --- agents block (v0.9.0) -------------------------------------------------

// trAgentEvent updates the agents block from one agent frame and reports
// whether the frame was an agent's: those never print in the transcript.
func (s *EventSink) trAgentEvent(e event.Event) bool {
	t := s.tr
	switch ev := e.(type) {
	case event.AgentStarted:
		if ev.Agent == "" {
			return false
		}
		if t.agentsDone {
			// A new batch after the block was committed starts a new block.
			t.agents, t.agentsDone = nil, false
		}
		a := t.agent(ev.Agent)
		a.name, a.status, a.ended = redact.String(ev.Name), "running", false
		a.start = t.now()
		if at, err := time.Parse(time.RFC3339Nano, ev.StartedAt); err == nil {
			a.start = at
		}
	case event.AgentEnded:
		if ev.Agent == "" {
			return false
		}
		a := t.agent(ev.Agent)
		if name := redact.String(ev.Name); name != "" {
			a.name = name
		}
		a.status, a.ended = ev.Status, true
		if n := ev.TokensIn + ev.TokensOut; n > 0 {
			a.tokens = n
		}
		a.took = time.Duration(ev.DurationMS) * time.Millisecond
	case event.ModelCall:
		if ev.Agent == "" {
			return false
		}
		a := t.agent(ev.Agent)
		if !a.ended {
			if ev.PromptTokens != nil {
				a.tokens += *ev.PromptTokens
			}
			if ev.CompletionTokens != nil {
				a.tokens += *ev.CompletionTokens
			}
		}
	case event.ToolStarted:
		if ev.Agent == "" {
			return false
		}
		step := strings.TrimSpace(ev.Description)
		if step == "" {
			step = strings.TrimSpace(ev.Summary)
		}
		if step == "" {
			step = ev.Tool
		}
		t.agent(ev.Agent).step = redact.String(step)
	case event.ToolFinished:
		return ev.Agent != ""
	case event.ToolRejected:
		return ev.Agent != ""
	case event.ToolOutput:
		return ev.Agent != ""
	case event.ReasoningDelta:
		if ev.Agent == "" {
			return false
		}
		if a := t.agent(ev.Agent); a.step == "" {
			a.step = "thinking"
		}
	default:
		return false
	}
	if !t.agentsDone {
		s.trBefore(true)
		s.trAfter()
	}
	return true
}

// agent is the block line of one agent, added when first seen.
func (t *transcript) agent(id string) *trAgent {
	for _, a := range t.agents {
		if a.id == id {
			return a
		}
	}
	a := &trAgent{id: id, status: "running", start: t.now()}
	t.agents = append(t.agents, a)
	return a
}

// agentTokens is the short token count of an agent line.
func agentTokens(n int) string {
	return formatEventTok(n) + " tok"
}

// agentLines is the agents block: one line per agent, its step description
// cut so the name, status, tokens and time always fit the terminal width.
func (s *EventSink) agentLines(final bool) []string {
	t := s.tr
	p := Current()
	width := t.cols()
	frame := braille[int(t.now().UnixNano()/int64(100*time.Millisecond))%len(braille)]
	lines := make([]string, 0, len(t.agents))
	for _, a := range t.agents {
		var mark seg
		switch a.status {
		case "running":
			if final {
				mark = seg{text: "·", style: p.Muted}
			} else {
				mark = seg{text: frame, style: func(x string) string { return theme.Style(theme.Accent, x) }}
			}
		case event.AgentDone:
			mark = seg{text: "✓", style: p.Success}
		case event.AgentFailed:
			mark = seg{text: "✗", style: p.Error}
		case event.AgentStopped:
			mark = seg{text: "–", style: p.Muted}
		default:
			mark = seg{text: "!", style: p.Warn}
		}
		name := a.name
		if name == "" {
			name = a.id
		}
		took := a.took
		if !a.ended {
			took = t.now().Sub(a.start)
			if took < 0 {
				took = 0
			}
		}
		head := []seg{{text: CallIndent}, mark, {text: " "}, {text: name, style: func(x string) string { return theme.Style(theme.Primary, x) }},
			{text: " · ", style: p.Muted}, {text: a.status, style: p.Muted}}
		var tail []seg
		if a.tokens > 0 {
			tail = append(tail, seg{text: " · ", style: p.Muted}, seg{text: agentTokens(a.tokens), style: p.Muted})
		}
		tail = append(tail, seg{text: " · ", style: p.Muted}, seg{text: formatEventDuration(took), style: p.Muted})
		used := 0
		for _, sg := range append(append([]seg(nil), head...), tail...) {
			used += theme.DisplayWidth(sg.text)
		}
		segs := head
		if step := strings.Join(strings.Fields(a.step), " "); step != "" {
			// " · " plus at least a few columns of the step, else no step.
			if room := width - used - 3; room >= 4 {
				if theme.DisplayWidth(step) > room {
					step = cutText(step, room-1) + "…"
				}
				segs = append(segs, seg{text: " · ", style: p.Muted}, seg{text: step, style: func(x string) string { return theme.Style(theme.Meta, x) }})
			}
		}
		segs = append(segs, tail...)
		lines = append(lines, cutSegs(width, segs...))
	}
	return lines
}

// trCommitAgents prints the agents block once in its final state and stops
// redrawing it.
func (s *EventSink) trCommitAgents() {
	t := s.tr
	if len(t.agents) == 0 || t.agentsDone {
		return
	}
	stickyErase()
	BeforeOutput()
	for _, line := range s.agentLines(true) {
		fmt.Fprintln(s.out, line)
	}
	t.agentsDone = true
	t.fold, t.startedRows = nil, 0
}
