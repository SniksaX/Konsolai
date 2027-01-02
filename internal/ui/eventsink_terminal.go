package ui

// The terminal event sink turns the typed core event stream back into exactly
// the bytes the terminal frontend writes today. It owns every escape sequence
// and TTY/width decision; the event package stays data-only.
//
// Busy events use the existing spinner, tool lines reuse the existing tool
// formatting, plan and diff blocks reuse the existing plan formatting, the
// stats block reuses the historical formulas, and the answer panel keeps the
// historical row-counting rewind. FileChanged and TurnEnded are data for other
// frontends: the turn already prints its own exit lines, so the terminal sink
// stays silent for them.

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/ui/theme"
)

// EventSinkOptions configures the terminal event sink. Zero values write to
// the process streams, render plain is false, and no stats/panel extras are
// emitted.
type EventSinkOptions struct {
	Out          io.Writer
	Err          io.Writer
	Plain        bool
	Panel        bool
	JSONMaxLines int
	Trace        bool
	ShowSummary  bool
	HideSummary  bool
	// Transcript turns on the TTY-only REPL transcript (transcript.go). The
	// frontends set it only through TranscriptEnabled; every other output
	// keeps the historical bytes.
	Transcript bool
	// Width and Now are test hooks for the transcript: the terminal width
	// (default: read again on SIGWINCH) and the clock.
	Width func() int
	Now   func() time.Time
}

// EventSink is the terminal implementation of event.Sink.
type EventSink struct {
	mu      sync.Mutex
	out     io.Writer
	errw    io.Writer
	opts    EventSinkOptions
	busy    map[string]*Live
	rend    *Renderer
	rows    *RowCounter
	toolOut io.Writer
	live    bool
	print   bool
	tr      *transcript
	// told are the notices that come once per start and came.
	told map[string]bool
}

var _ event.Sink = (*EventSink)(nil)

// WantsPlanEvents is false: the terminal prompt (ui.Interactor) owns the plan
// block, so the terminal sink must never render PlanShown as well. The
// transcript takes the event only for the plan step texts of its to-do block
// and prints nothing for it.
func (s *EventSink) WantsPlanEvents() bool { return s != nil && s.tr != nil }

// WantsLiveEvents opts the transcript into the live stream (plan progress,
// model calls, live tool output). Without the transcript the sink keeps the
// historical event list.
func (s *EventSink) WantsLiveEvents() bool { return s != nil && s.tr != nil }

// NewEventSink returns a terminal sink, safe for several emitting goroutines.
func NewEventSink(opts EventSinkOptions) *EventSink {
	out := opts.Out
	if out == nil {
		out = os.Stdout
	}
	errw := opts.Err
	if errw == nil {
		errw = os.Stderr
	}
	sink := &EventSink{out: out, errw: errw, opts: opts, busy: make(map[string]*Live)}
	if opts.Transcript && !opts.Plain {
		sink.tr = newTranscript(opts.Width, opts.Now)
	}
	return sink
}

// Emit renders one event. Nil events are ignored. Emit and every other
// method are safe to call from several goroutines (the lead and its agents):
// one mutex serializes them, so lines never interleave.
func (s *EventSink) Emit(e event.Event) {
	if s == nil || e == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.tr != nil && s.transcriptEmit(e) {
		return
	}
	switch ev := e.(type) {
	case event.TurnStarted:
		// The router line and turn header are core-side data for other
		// frontends; the terminal renderer has no separate bytes for them.
	case event.Busy:
		s.busyEvent(ev)
	case event.TextDelta:
		s.ensureStream()
		if s.rend != nil {
			_, _ = s.rend.Write([]byte(ev.Text))
			s.print = true
		}
	case event.ModelRetry:
		if ev.Agent != "" {
			break // a sub-agent tries again by itself
		}
		if s.rend != nil {
			_ = s.rend.Flush()
		}
		aboveSpinner(func() { fmt.Fprintln(s.errw, Current().Warn(retryLine(ev, s.print))) })
		s.rend, s.rows, s.print = nil, nil, false
	case event.AnswerEnded:
		s.answerEnded(ev)
	case event.ToolStarted:
		s.toolStarted(ev)
	case event.ToolFinished:
		s.toolFinished(ev)
	case event.ToolRejected:
		s.toolRejected(ev)
	case event.PlanShown:
		s.planShown(ev)
	case event.DiffStat:
		s.diffStat(ev)
	case event.FileChanged:
		// Data only; the turn prints its own change summary.
	case event.StatsReady:
		s.statsReady(ev)
	case event.Notice:
		s.notice(ev)
	case event.TurnEnded:
		// The turn owns its exit line; the event carries the status for other
		// frontends.
	}
}

// retryLine says that a model call is made again. shown is that a part of the
// failed answer is on the screen, which cannot be taken back.
func retryLine(ev event.ModelRetry, shown bool) string {
	line := ev.Reason
	if shown {
		line += ", so the answer above does not count"
	}
	if ev.Offline {
		return fmt.Sprintf("%s; waiting up to %s for it", line, (time.Duration(ev.WaitMS) * time.Millisecond).Round(time.Second))
	}
	if ev.WaitMS == 0 {
		return fmt.Sprintf("%s; trying again (%d of %d)", line, ev.Attempt, ev.Of)
	}
	return fmt.Sprintf("%s; trying again in %s (%d of %d)", line, (time.Duration(ev.WaitMS) * time.Millisecond).Round(time.Second), ev.Attempt, ev.Of)
}

func (s *EventSink) busyEvent(ev event.Busy) {
	if ev.On {
		if live, ok := s.busy[ev.ID]; ok {
			live.SetLabel(ev.Label)
			return
		}
		s.busy[ev.ID] = StartLive(ev.Label)
		return
	}
	if live, ok := s.busy[ev.ID]; ok {
		live.Stop()
		delete(s.busy, ev.ID)
	}
}

func (s *EventSink) ensureStream() {
	if s.rend != nil {
		return
	}
	s.rows = NewRowCounter(s.out, theme.TermWidth())
	var dst io.Writer = s.rows
	if !s.opts.Plain {
		dst = NewIndentWriter(s.rows, 4)
	}
	s.rend = NewRenderer(dst, s.opts.Plain)
}

func (s *EventSink) answerEnded(ev event.AnswerEnded) {
	if !s.print && ev.Kind == event.AnswerFinal {
		s.finalAnswer(ev.Text)
		s.rend = nil
		s.rows = nil
		s.print = false
		return
	}
	s.ensureStream()
	if s.rend != nil {
		if !s.print && ev.Text != "" {
			_, _ = s.rend.Write([]byte(ev.Text))
		}
		_ = s.rend.Flush()
	}
	if s.opts.Panel && !s.opts.Plain && s.rows != nil && s.rows.Rows() > 0 && ev.Text != "" {
		if width, height, ok := AnswerPanelAllowed(s.out, 0); ok {
			title := PanelTitle(0)
			panel := AnswerPanel(title, ev.Text, width, s.opts.JSONMaxLines)
			rows := strings.Count(panel, "\n")
			if height >= rows+3 {
				fmt.Fprint(s.out, theme.CursorUp(s.rows.Rows())+theme.ClearBelow)
				fmt.Fprint(s.out, panel)
			} else {
				fmt.Fprint(s.out, "\n"+panel)
			}
		}
	}
	s.rend = nil
	s.rows = nil
	s.print = false
}

// finalAnswer mirrors the historical writeFinalAnswer/writeAnswer path for a
// completed answer that was not streamed through TextDelta events.
func (s *EventSink) finalAnswer(text string) {
	if s.opts.Panel && !s.opts.Plain {
		if width, _, ok := AnswerPanelAllowed(s.out, 0); ok {
			fmt.Fprint(s.out, AnswerPanel("Done", text, width, s.opts.JSONMaxLines))
			return
		}
	}
	if s.opts.Plain {
		fmt.Fprintln(s.out, text)
		return
	}
	BeforeOutput()
	text = CollapseBlankLines(text)
	r := NewRenderer(NewIndentWriter(s.out, 4), false)
	_, _ = r.Write([]byte(text))
	if !strings.HasSuffix(text, "\n") {
		_, _ = r.Write([]byte("\n"))
	}
	_ = r.Flush()
}

func (s *EventSink) toolStarted(ev event.ToolStarted) {
	BeforeOutput()
	summary := strings.TrimSpace(ev.Summary)
	if summary == "" {
		summary = ev.Tool
	}
	if ev.Notes {
		if ev.InPlan {
			summary += " " + Current().Muted("(in plan)")
		}
		if ev.ApprovedAll {
			summary += " " + Current().Muted("(outside plan, approved by a)")
		}
		if ev.Skipped != "" {
			summary += " (" + ev.Skipped + ", skipped)"
		}
	}
	fmt.Fprintln(s.out, CallIndent+FormatToolSummary(summary))
}

// Narration renders one muted narration block from a tool-calling step. It is
// an optional capability the core asks for by type assertion.
func (s *EventSink) Narration(text string, block bool) {
	defer s.trAround("text")()
	if s.tr != nil {
		r := NewRenderer(NewIndentWriter(s.out, 1), false)
		r.width = s.tr.cols() - 1
		_, _ = r.Write([]byte(CollapseBlankLines(text)))
		_ = r.Flush()
		return
	}
	BeforeOutput()
	if block {
		fmt.Fprintln(s.out)
	}
	text = CollapseBlankLines(text)
	fmt.Fprint(s.out, Current().Muted(Indent(text, 2)))
	if !strings.HasSuffix(text, "\n") {
		fmt.Fprintln(s.out)
	}
}

// WarnLine renders one warning line on Out.
func (s *EventSink) WarnLine(text string) {
	defer s.trAround("notice")()
	if s.tr != nil {
		s.wrapped(text, asWarn)
		return
	}
	BeforeOutput()
	fmt.Fprintln(s.out, Current().Warn(text))
}

// WarnCall renders one warning line prefixed by the tool call indent.
func (s *EventSink) WarnCall(summary string) {
	defer s.trAround("notice")()
	if s.tr != nil {
		s.wrapped(summary, asWarn)
		return
	}
	BeforeOutput()
	fmt.Fprintln(s.out, Current().Warn(CallIndent+summary))
}

// Badge renders the intent badge for a non-answer turn.
func (s *EventSink) Badge(name string, escalated, plain bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.tr != nil {
		if escalated { // else the lines of the turn say it
			s.trBefore("notice")
			s.wrapped(name+" · escalated", asMuted)
			s.trAfter()
		}
		return
	}
	if plain {
		suffix := ""
		if escalated {
			suffix = " · escalated"
		}
		fmt.Fprintln(s.out, "· "+name+suffix)
		return
	}
	fmt.Fprintln(s.out, IntentBadgeLine(name, escalated))
}

// ContinueLine renders the muted resume line.
func (s *EventSink) ContinueLine(title string) {
	defer s.trAround("notice")()
	if s.tr != nil {
		s.wrapped("↻ continuing session: "+title, asMuted)
		return
	}
	fmt.Fprintln(s.out, Dim("↻ continuing session: "+title))
}

// Compacted renders the muted compaction line on Out (or Err when errStream).
func (s *EventSink) Compacted(n, beforeTok, afterTok, window int, errStream bool) {
	defer s.trAround("notice")()
	if s.tr != nil {
		s.wrapped(compactedText(n, beforeTok, afterTok, window), asMuted)
		return
	}
	line := CompactedLine(n, beforeTok, afterTok, window)
	if errStream {
		fmt.Fprintln(s.errw, line)
		return
	}
	fmt.Fprintln(s.out, line)
}

// CompactedLine is the historical muted compaction line, for a frontend that
// prints it directly (the REPL).
func CompactedLine(n, beforeTok, afterTok, window int) string {
	return Current().Muted(compactedText(n, beforeTok, afterTok, window))
}

func compactedText(n, beforeTok, afterTok, window int) string {
	bp, ap := 0, 0
	if window > 0 {
		bp = int(float64(beforeTok) / float64(window) * 100)
		ap = int(float64(afterTok) / float64(window) * 100)
	}
	return fmt.Sprintf("compacted %d messages (ctx %d%% -> %d%%)", n, bp, ap)
}

// Attached renders one muted attachment line.
func (s *EventSink) Attached(display string, size int64) {
	defer s.trAround("notice")()
	if s.tr != nil {
		s.wrapped(fmt.Sprintf("attached %s (%s)", display, formatEventAttachSize(size)), asMuted)
		return
	}
	fmt.Fprintln(s.out, Current().Muted(fmt.Sprintf("attached %s (%s)", display, formatEventAttachSize(size))))
}

// PlainErr renders one plain line on Err, for trace and router data.
func (s *EventSink) PlainErr(text string) {
	defer s.trAround("notice")()
	if s.tr != nil {
		fmt.Fprintln(s.errw, text)
		return
	}
	fmt.Fprintln(s.errw, text)
}

// ToolOutput is the writer for live tool output: a gutter unless plain.
func (s *EventSink) ToolOutput() io.Writer {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.toolOut == nil {
		if s.tr != nil {
			// The transcript shows the output tail from the live tool output
			// frames when the step ends.
			s.toolOut = io.Discard
		} else if s.opts.Plain {
			s.toolOut = lockedWriter{mu: &s.mu, w: s.out}
		} else {
			s.toolOut = lockedWriter{mu: &s.mu, w: NewGutter(s.out)}
		}
	}
	return s.toolOut
}

// lockedWriter serializes live tool output with the sink's own lines, so
// another goroutine's frame never lands inside a half-written chunk.
type lockedWriter struct {
	mu *sync.Mutex
	w  io.Writer
}

func (l lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

func formatEventAttachSize(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	return fmt.Sprintf("%.1f KiB", float64(n)/1024)
}

func (s *EventSink) toolFinished(ev event.ToolFinished) {
	meta := ev.Meta
	if meta == "" {
		meta = ev.Summary
	}
	pal := Current()
	mark := pal.Success("✓")
	if !ev.OK {
		mark = pal.Error("✗")
	}
	fmt.Fprintf(s.out, "%s%s %s · %s\n", OutIndent, mark, pal.Muted(meta), pal.Muted(formatEventDuration(ev.Duration)))
}

func (s *EventSink) toolRejected(ev event.ToolRejected) {
	if ev.Refused {
		// The approval prompt already showed the refusal; output is unchanged.
		return
	}
	BeforeOutput()
	callLine, rejectLine := RejectCall(ev.Tool, ev.Args, ev.Reason)
	fmt.Fprintln(s.out, CallIndent+callLine)
	fmt.Fprintln(s.out, OutIndent+rejectLine)
}

func (s *EventSink) planShown(ev event.PlanShown) {
	fmt.Fprintln(s.out)
	fmt.Fprintln(s.out, Current().Heading(ev.Plan.Summary))
	if ev.Plan.Preview != "" {
		body := ev.Plan.Preview
		if isDiffPreview(ev.Plan.Preview) {
			body = ColorDiff(ev.Plan.Preview)
			if !strings.HasSuffix(body, "\n") {
				body += "\n"
			}
		} else {
			body = Numbered(body)
		}
		fmt.Fprint(s.out, Indent(body, 4))
	}
}

func (s *EventSink) diffStat(ev event.DiffStat) {
	lines := make([]string, 0, len(ev.Files))
	for _, line := range ev.Files {
		lines = append(lines, strings.TrimRight(line, "\n"))
	}
	body := strings.TrimRight(strings.Join(lines, "\n"), "\n")
	if body == "" {
		return
	}
	fmt.Fprintln(s.out, Dim(body))
}

func (s *EventSink) statsReady(ev event.StatsReady) {
	if s.opts.Trace {
		fmt.Fprintln(s.errw, formatEventStatsLine(ev.Stats))
	}
	if s.opts.ShowSummary && !s.opts.HideSummary {
		line := formatEventSummary(ev.Stats)
		if line != "" {
			fmt.Fprintln(s.errw)
			fmt.Fprintln(s.errw, "    "+Current().Muted(line))
		}
	}
}

func (s *EventSink) notice(ev event.Notice) {
	pal := Current()
	if s.tr != nil && ev.Level != event.LevelError {
		style := map[string]func(string) string{event.LevelWarn: asWarn, event.LevelMuted: asMuted}[ev.Level]
		s.wrapped(ev.Text, style)
		return
	}
	w, text := s.out, ev.Text
	switch ev.Level {
	case event.LevelWarn:
		text = pal.Warn(ev.Text)
	case event.LevelMuted:
		text = pal.Muted(ev.Text)
	case event.LevelError:
		w, text = s.errw, pal.Error(ev.Text)
	}
	aboveSpinner(func() { fmt.Fprintln(w, text) })
}

func formatEventDuration(d time.Duration) string {
	return fmt.Sprintf("%.1fs", d.Seconds())
}

func formatEventTok(n int) string {
	if n >= 1000 {
		return fmt.Sprintf("%.1fk", float64(n)/1000)
	}
	return strconv.Itoa(n)
}

func eventModelDisplay(m event.Model) string {
	if id := strings.TrimSpace(m.ID); id != "" {
		return id
	}
	if name := strings.TrimSpace(m.Name); name != "" {
		return name
	}
	return "-"
}

func eventModelValid(m event.Model) bool {
	return strings.TrimSpace(m.Name) != "" || strings.TrimSpace(m.ID) != ""
}

func eventModelLabel(m event.Model) string {
	role := strings.TrimSpace(m.Role)
	if role == "" {
		role = "main"
	}
	out := eventModelDisplay(m) + " (" + role + ")"
	if m.Remote {
		out += " remote"
	}
	return out
}

// formatEventStatsLine is the historical --trace stats line.
func formatEventStatsLine(st event.Stats) string {
	line := fmt.Sprintf("stats: steps=%d rejects=%d outside_plan=%d", st.Steps, st.Rejects, st.OutsidePlan)
	if st.MCPCalls > 0 {
		line += fmt.Sprintf(" mcp=%d", st.MCPCalls)
	}
	line += fmt.Sprintf(" think_tokens=%d max_step_s=%s", st.ReasoningTokens,
		strconv.FormatFloat(st.MaxStep.Seconds(), 'f', 3, 64))
	if eventModelValid(st.Serving) {
		line += " model=" + eventModelLabel(st.Serving)
	}
	if cost, ok := st.Cost(); ok {
		line += fmt.Sprintf(" cost=%s in=%s out=%s", event.FormatUSD(cost), formatEventTok(st.PromptTokens), formatEventTok(st.CompletionTokens))
	}
	return line
}

// formatEventSummary is the historical end-of-turn summary line.
func formatEventSummary(st event.Stats) string {
	total := st.ModelTime + st.ToolTime
	var parts []string
	if eventModelValid(st.Serving) {
		parts = append(parts, "model "+eventModelLabel(st.Serving))
	}
	if st.Intent != "answer" && st.Intent != "lookup" && st.Steps > 0 {
		if st.Steps == 1 {
			parts = append(parts, "1 step")
		} else {
			parts = append(parts, fmt.Sprintf("%d steps", st.Steps))
		}
	}
	if st.Intent == "build" || st.Intent == "act" {
		var inner []string
		if st.ModelTime > 0 {
			inner = append(inner, "model "+formatEventDuration(st.ModelTime))
		}
		if st.ToolTime > 0 {
			inner = append(inner, "tools "+formatEventDuration(st.ToolTime))
		}
		dur := formatEventDuration(total)
		if len(inner) > 0 {
			dur += " (" + strings.Join(inner, ", ") + ")"
		}
		if total > 0 || len(inner) > 0 {
			parts = append(parts, dur)
		}
	} else if total > 0 {
		parts = append(parts, formatEventDuration(total))
	}
	if st.PromptTokens > 0 || st.CompletionTokens > 0 {
		tok := formatEventTok(st.PromptTokens) + " → " + formatEventTok(st.CompletionTokens) + " tok"
		if st.ReasoningTokens > 0 {
			tok += " · think " + formatEventTok(st.ReasoningTokens)
		}
		parts = append(parts, tok)
	}
	if st.Intent == "answer" && st.CompletionTokens > 0 && st.ModelTime > 0 {
		secs := st.ModelTime.Seconds()
		if secs > 0 {
			rate := int(float64(st.CompletionTokens)/secs + 0.5)
			parts = append(parts, fmt.Sprintf("%d tok/s", rate))
		}
	}
	if cost, ok := st.Cost(); ok {
		parts = append(parts, event.FormatUSD(cost))
	}
	return strings.Join(parts, " · ")
}
