package ui_test

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/creack/pty"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/ui"
	"github.com/SniksaX/Konsolai/internal/ui/theme"
)

func newSink(out, errw *bytes.Buffer, opts ui.EventSinkOptions) *ui.EventSink {
	opts.Out = out
	opts.Err = errw
	return ui.NewEventSink(opts)
}

func agentStats(st event.Stats) agent.Stats {
	return agent.Stats{
		Steps: st.Steps, ModelTime: st.ModelTime, ToolTime: st.ToolTime,
		PromptTokens: st.PromptTokens, CompletionTokens: st.CompletionTokens,
		ReasoningTokens: st.ReasoningTokens, Rejects: st.Rejects,
		OutsidePlan: st.OutsidePlan, MCPCalls: st.MCPCalls, MaxStep: st.MaxStep,
		Pricing: st.Pricing, CachedTokens: st.CachedTokens,
		Serving: agent.Model{Name: st.Serving.Name, ID: st.Serving.ID, Role: st.Serving.Role, Remote: st.Serving.Remote},
	}
}

// TestEventSinkToolLines checks the tool call, finish and reject lines byte for
// byte against the historical formatters.
func TestEventSinkToolLines(t *testing.T) {
	var out, errw bytes.Buffer
	sink := newSink(&out, &errw, ui.EventSinkOptions{})
	sink.Emit(event.ToolStarted{ID: "1", Tool: "read_file", Summary: "read_file a.go", InPlan: true})
	sink.Emit(event.ToolFinished{ID: "1", OK: true, Meta: "12 lines", Duration: 1250 * time.Millisecond})
	sink.Emit(event.ToolFinished{ID: "2", OK: false, Meta: "boom", Duration: 20 * time.Millisecond})
	sink.Emit(event.ToolRejected{ID: "3", Tool: "write_file", Reason: "outside the plan"})

	pal := ui.Current()
	callLine := ui.CallIndent + ui.FormatToolSummary("read_file a.go")
	okLine := fmt.Sprintf("%s%s %s · %s\n", ui.OutIndent, pal.Success("✓"), pal.Muted("12 lines"), pal.Muted("1.2s"))
	failLine := fmt.Sprintf("%s%s %s · %s\n", ui.OutIndent, pal.Error("✗"), pal.Muted("boom"), pal.Muted("0.0s"))
	callRejected, rejectLine := ui.RejectCall("write_file", "", "outside the plan")
	want := callLine + "\n" + okLine + failLine +
		ui.CallIndent + callRejected + "\n" + ui.OutIndent + rejectLine + "\n"
	if out.String() != want {
		t.Fatalf("tool bytes differ\n got: %q\nwant: %q", out.String(), want)
	}
	if errw.Len() != 0 {
		t.Fatalf("tool lines wrote stderr: %q", errw.String())
	}
}

// TestEventSinkPlanAndDiff keeps the plan block and the diff stat block on the
// historical ui formatting functions.
func TestEventSinkPlanAndDiff(t *testing.T) {
	var out, errw bytes.Buffer
	sink := newSink(&out, &errw, ui.EventSinkOptions{})
	plan := event.Plan{Summary: "plan: add a notes file", Preview: "docs: add a short note\ntests: none"}
	sink.Emit(event.PlanShown{Plan: plan})
	sink.Emit(event.DiffStat{Files: []string{" a.go | 2 ++", " b.go | 1 -"}})

	want := "\n" + ui.Current().Heading(plan.Summary) + "\n" + ui.Indent(ui.Numbered(plan.Preview), 4)
	want += ui.Dim(" a.go | 2 ++\n b.go | 1 -") + "\n"
	if out.String() != want {
		t.Fatalf("plan/diff bytes differ\n got: %q\nwant: %q", out.String(), want)
	}
	if errw.Len() != 0 {
		t.Fatalf("stderr: %q", errw.String())
	}
}

// TestEventSinkStats checks the trace stats line and the summary block against
// the historical agent formatters.
func TestEventSinkStats(t *testing.T) {
	st := event.Stats{
		Steps: 2, Rejects: 1, OutsidePlan: 3, MCPCalls: 4, ReasoningTokens: 5,
		MaxStep: 1500 * time.Millisecond, PromptTokens: 1200, CompletionTokens: 34,
		ModelTime: 2500 * time.Millisecond, ToolTime: 500 * time.Millisecond, Intent: "act",
		Serving: event.Model{Name: "default", ID: "served", Role: "main", Remote: true},
		Pricing: event.Pricing{Remote: true, PriceIn: 0.5, PriceOut: 1.5},
	}
	var out, errw bytes.Buffer
	sink := newSink(&out, &errw, ui.EventSinkOptions{Trace: true, ShowSummary: true})
	sink.Emit(event.StatsReady{Stats: st})
	as := agentStats(st)
	want := agent.FormatStatsLine(as) + "\n"
	want += "\n" + "    " + ui.Current().Muted(agent.FormatSummary(st.Intent, as)) + "\n"
	if errw.String() != want {
		t.Fatalf("stats bytes differ\n got: %q\nwant: %q", errw.String(), want)
	}
	if out.Len() != 0 {
		t.Fatalf("stats wrote stdout: %q", out.String())
	}

	// Cached tokens have their own price.
	errw.Reset()
	st.CachedTokens, st.Pricing.PriceCached = 1000, new(float64)
	sink.Emit(event.StatsReady{Stats: st})
	as = agentStats(st)
	if got := errw.String(); strings.Count(got, "$0.000151") != 2 || !strings.Contains(got, agent.FormatStatsLine(as)) {
		t.Fatalf("cached tokens in the cost: %q", got)
	}

	// The summary can be hidden while the trace line stays.
	errw.Reset()
	sink = newSink(&out, &errw, ui.EventSinkOptions{Trace: true, ShowSummary: true, HideSummary: true})
	sink.Emit(event.StatsReady{Stats: st})
	if errw.String() != agent.FormatStatsLine(as)+"\n" {
		t.Fatalf("hidden summary bytes %q", errw.String())
	}
}

// TestEventSinkNotices pins the notice levels and their streams.
func TestEventSinkNotices(t *testing.T) {
	var out, errw bytes.Buffer
	sink := newSink(&out, &errw, ui.EventSinkOptions{})
	pal := ui.Current()
	sink.Emit(event.Notice{Level: event.LevelInfo, Text: "plain"})
	sink.Emit(event.Notice{Level: event.LevelWarn, Text: "careful"})
	sink.Emit(event.Notice{Level: event.LevelMuted, Text: "quiet"})
	sink.Emit(event.Notice{Level: event.LevelError, Text: "broken"})
	wantOut := "plain\n" + pal.Warn("careful") + "\n" + pal.Muted("quiet") + "\n"
	if out.String() != wantOut {
		t.Fatalf("notice stdout %q want %q", out.String(), wantOut)
	}
	if errw.String() != pal.Error("broken")+"\n" {
		t.Fatalf("notice stderr %q", errw.String())
	}
}

// TestEventSinkSilentEvents keeps data-only events off the terminal.
func TestEventSinkSilentEvents(t *testing.T) {
	var out, errw bytes.Buffer
	sink := newSink(&out, &errw, ui.EventSinkOptions{Trace: true, ShowSummary: true})
	sink.Emit(event.TurnStarted{Session: "s", Intent: "act", Model: "m", Role: "main", Remote: true})
	sink.Emit(event.FileChanged{Path: "a.go", Kind: "write", Additions: 1})
	sink.Emit(event.TurnEnded{Status: event.StatusFinished, ExitCode: 0})
	if out.Len() != 0 || errw.Len() != 0 {
		t.Fatalf("silent events wrote out=%q err=%q", out.String(), errw.String())
	}
}

// TestEventSinkBusyIsSilentWithoutTTY keeps the spinner's own TTY guard.
func TestEventSinkBusyIsSilentWithoutTTY(t *testing.T) {
	restore := ui.TestHook(io.Discard, false, 0, nil)
	defer restore()
	var out, errw bytes.Buffer
	sink := newSink(&out, &errw, ui.EventSinkOptions{})
	sink.Emit(event.Busy{ID: "b", Label: "thinking", On: true})
	sink.Emit(event.Busy{ID: "b", Label: "writing · 1 tok", On: true})
	sink.Emit(event.Busy{ID: "missing", On: false})
	sink.Emit(event.Busy{ID: "b", On: false})
	if out.Len() != 0 || errw.Len() != 0 {
		t.Fatalf("busy wrote out=%q err=%q", out.String(), errw.String())
	}
}

// TestEventSinkPlainAnswer checks the plain final answer path (historical
// writeAnswer) and a streamed plain answer (historical renderer path).
func TestEventSinkPlainAnswer(t *testing.T) {
	var out, errw bytes.Buffer
	sink := newSink(&out, &errw, ui.EventSinkOptions{Plain: true})
	sink.Emit(event.AnswerEnded{Text: "hello", Kind: event.AnswerFinal})
	if out.String() != "hello\n" {
		t.Fatalf("plain final answer %q", out.String())
	}
	out.Reset()
	sink = newSink(&out, &errw, ui.EventSinkOptions{Plain: true})
	sink.Emit(event.TextDelta{Text: "hel"})
	sink.Emit(event.TextDelta{Text: "lo"})
	sink.Emit(event.AnswerEnded{Text: "hello", Kind: event.AnswerStream})
	var want bytes.Buffer
	rend := ui.NewRenderer(&want, true)
	_, _ = rend.Write([]byte("hel"))
	_, _ = rend.Write([]byte("lo"))
	_ = rend.Flush()
	if out.String() != want.String() {
		t.Fatalf("plain stream %q want %q", out.String(), want.String())
	}
}

// TestEventSinkModelRetry: what is printed cannot be taken back, so a line on
// stderr says that it does not count, and the new answer starts on its own line.
func TestEventSinkModelRetry(t *testing.T) {
	var out, errw bytes.Buffer
	sink := newSink(&out, &errw, ui.EventSinkOptions{Plain: true})
	retry := event.ModelRetry{Reason: "the connection to the provider dropped", Attempt: 1, Of: 3, WaitMS: 2000}
	sink.Emit(retry)
	sink.Emit(event.ModelRetry{Reason: "other", Agent: "a1", Attempt: 1, Of: 3})
	sink.Emit(event.TextDelta{Text: "half an ans"})
	retry.Attempt, retry.WaitMS = 2, 5000
	sink.Emit(retry)
	sink.Emit(event.TextDelta{Text: "whole"})
	sink.Emit(event.AnswerEnded{Text: "whole", Kind: event.AnswerStream})
	if want := "half an ans\nwhole\n"; out.String() != want {
		t.Errorf("stdout %q want %q", out.String(), want)
	}
	sink.Emit(event.ModelRetry{Reason: "no room", Attempt: 1, Of: 2})
	pal := ui.Current()
	want := pal.Warn("the connection to the provider dropped; trying again in 2s (1 of 3)") + "\n" +
		pal.Warn("the connection to the provider dropped, so the answer above does not count; trying again in 5s (2 of 3)") + "\n" +
		pal.Warn("no room; trying again (1 of 2)") + "\n"
	if errw.String() != want {
		t.Errorf("stderr %q want %q", errw.String(), want)
	}
}

// ttyBuffer captures writes but reports a real TTY file for width/height
// decisions, so the answer panel path can be exercised without a second PTY.
type ttyBuffer struct {
	bytes.Buffer
	f *os.File
}

func (b *ttyBuffer) Unwrap() io.Writer { return b.f }

// TestEventSinkAnswerPanelReplacesStreamedText exercises the row-counting
// rewind and the panel bytes on a TTY-sized writer.
func TestEventSinkAnswerPanelReplacesStreamedText(t *testing.T) {
	restoreTheme := ui.ForceTheme(ui.Palette{Enabled: true, Truecolor: true, Scheme: "amber"})
	defer restoreTheme()
	ptmx, tty, err := pty.Open()
	if err != nil {
		t.Skip("no pty")
	}
	defer ptmx.Close()
	defer tty.Close()
	if err := pty.Setsize(ptmx, &pty.Winsize{Rows: 24, Cols: 80}); err != nil {
		t.Fatal(err)
	}
	out := &ttyBuffer{f: tty}
	errw := &bytes.Buffer{}
	sink := ui.NewEventSink(ui.EventSinkOptions{Out: out, Err: errw, Panel: true})

	text := "first line\n\nsecond paragraph\n"
	sink.Emit(event.TextDelta{Text: "first line\n\n"})
	sink.Emit(event.TextDelta{Text: "second paragraph\n"})
	sink.Emit(event.AnswerEnded{Text: text, Kind: event.AnswerStream})

	// Expected stream: the same renderer over the same indent and row counter.
	var stream bytes.Buffer
	rows := ui.NewRowCounter(&stream, 80)
	body := ui.NewIndentWriter(rows, 4)
	rend := ui.NewRenderer(body, false)
	_, _ = rend.Write([]byte("first line\n\n"))
	_, _ = rend.Write([]byte("second paragraph\n"))
	_ = rend.Flush()
	width, height, ok := ui.AnswerPanelAllowed(out, 0)
	if !ok {
		t.Fatal("panel not allowed for the TTY buffer")
	}
	panel := ui.AnswerPanel(ui.PanelTitle(0), text, width, 0)
	want := stream.String()
	if strings.Count(panel, "\n")+3 <= height {
		want += theme.CursorUp(rows.Rows()) + theme.ClearBelow + panel
	} else {
		want += "\n" + panel
	}
	if got := out.String(); got != want {
		t.Fatalf("panel bytes differ\n got: %q\nwant: %q", got, want)
	}
}

// themeCursorUp and themeClearBelow mirror the theme constants used by the
// historical rewind without exporting them from the test.
func themeCursorUp(n int) string { return fmt.Sprintf("\x1b[%dA", n) }
func themeClearBelow() string    { return "\x1b[0J" }
