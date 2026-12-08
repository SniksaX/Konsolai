package ui

import (
	"bytes"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/ui/theme"
)

// screen is a minimal terminal: it applies \r, \n, cursor up (CSI n A), clear
// line (CSI 2K) and clear below (CSI J) and drops colors, so a test reads what
// the user would see after the redraws.
type screen struct {
	rows []string
	row  int
	col  int
}

func (s *screen) Write(p []byte) (int, error) {
	text := string(p)
	for i := 0; i < len(text); {
		c := text[i]
		switch {
		case c == '\r':
			s.col = 0
			i++
		case c == '\n':
			s.row++
			s.col = 0
			i++
		case c == 0x1b && i+1 < len(text) && text[i+1] == '[':
			j := i + 2
			for j < len(text) && (text[j] >= '0' && text[j] <= '9' || text[j] == ';' || text[j] == '?') {
				j++
			}
			if j >= len(text) {
				return len(p), nil
			}
			arg := text[i+2 : j]
			switch text[j] {
			case 'A':
				n, _ := strconv.Atoi(arg)
				if n == 0 {
					n = 1
				}
				s.row -= n
				if s.row < 0 {
					s.row = 0
				}
			case 'J':
				s.grow()
				s.rows[s.row] = cutCols(s.rows[s.row], s.col)
				s.rows = s.rows[:s.row+1]
			case 'K':
				s.grow()
				if arg == "2" {
					s.rows[s.row] = ""
				} else {
					s.rows[s.row] = cutCols(s.rows[s.row], s.col)
				}
			}
			i = j + 1
		default:
			s.grow()
			r, size := []rune(text[i:])[0], len(string([]rune(text[i:])[0]))
			line := []rune(s.rows[s.row])
			for len(line) < s.col {
				line = append(line, ' ')
			}
			if s.col < len(line) {
				line[s.col] = r
			} else {
				line = append(line, r)
			}
			s.rows[s.row] = string(line)
			s.col++
			i += size
		}
	}
	return len(p), nil
}

func (s *screen) grow() {
	for len(s.rows) <= s.row {
		s.rows = append(s.rows, "")
	}
}

func cutCols(line string, col int) string {
	r := []rune(line)
	if col < len(r) {
		return string(r[:col])
	}
	return line
}

// lines is the screen without trailing empty rows.
func (s *screen) lines() []string {
	out := append([]string(nil), s.rows...)
	for len(out) > 0 && strings.TrimSpace(out[len(out)-1]) == "" {
		out = out[:len(out)-1]
	}
	return out
}

// trSink is a transcript sink at a fixed width with no colors, a fixed clock
// and a clean sticky block.
func trSink(t *testing.T, width int) (*EventSink, *screen, *bytes.Buffer) {
	t.Helper()
	t.Setenv("NO_COLOR", "1")
	restore := theme.Force(false, false, "amber", theme.Dark)
	t.Cleanup(restore)
	resetSticky()
	t.Cleanup(resetSticky)
	scr := &screen{}
	var errw bytes.Buffer
	clock := time.Unix(1_700_000_000, 0)
	sink := NewEventSink(EventSinkOptions{
		Out: scr, Err: &errw, Transcript: true, ShowSummary: true,
		Width: func() int { return width },
		Now:   func() time.Time { return clock },
	})
	return sink, scr, &errw
}

func resetSticky() {
	sticky.mu.Lock()
	sticky.rows, sticky.w = 0, nil
	sticky.mu.Unlock()
}

var trWidths = []int{60, 80, 120}

// noWrap fails when a screen row is wider than the terminal.
func noWrap(t *testing.T, width int, lines []string) {
	t.Helper()
	for _, line := range lines {
		if w := theme.DisplayWidth(line); w > width {
			t.Errorf("width %d: row is %d columns: %q", width, w, line)
		}
	}
}

func intp(n int) *int { return &n }

// TestTranscriptStepLeadsWithDescription: "▸ Shell · <description>", then
// "✓ 0.4s"; a failed call "✗ exit 1 · 0.4s".
func TestTranscriptStepLeadsWithDescription(t *testing.T) {
	for _, width := range trWidths {
		t.Run(strconv.Itoa(width), func(t *testing.T) {
			sink, scr, _ := trSink(t, width)
			sink.Emit(event.ToolStarted{ID: "c1", Tool: "run_shell", Summary: "run_shell ls -la", Description: "Inspect repo layout"})
			sink.Emit(event.ToolFinished{ID: "c1", Name: "run_shell", OK: true, Meta: "exit 0", Duration: 400 * time.Millisecond})
			sink.Emit(event.ToolStarted{ID: "c2", Tool: "run_shell", Summary: "run_shell false", Description: "Run the tests"})
			sink.Emit(event.ToolFinished{ID: "c2", Name: "run_shell", OK: false, Meta: "exit 1", Duration: 400 * time.Millisecond})
			want := []string{
				"  ▸ Shell · Inspect repo layout",
				"    ✓ 0.4s",
				"  ▸ Shell · Run the tests",
				"    ✗ exit 1 · 0.4s",
			}
			if got := scr.lines(); strings.Join(got, "\n") != strings.Join(want, "\n") {
				t.Fatalf("screen\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
			}
			noWrap(t, width, scr.lines())
		})
	}
}

// TestTranscriptStepFallsBackToSummary: a call with no description keeps the
// historical summary and finish line.
func TestTranscriptStepFallsBackToSummary(t *testing.T) {
	for _, width := range trWidths {
		t.Run(strconv.Itoa(width), func(t *testing.T) {
			sink, scr, _ := trSink(t, width)
			sink.Emit(event.ToolStarted{ID: "c1", Tool: "edit_file", Summary: "edit_file main.go"})
			sink.Emit(event.ToolFinished{ID: "c1", Name: "edit_file", OK: true, Meta: "+2 -1", Duration: 100 * time.Millisecond})
			want := []string{"  ▸ edit_file main.go", "    ✓ +2 -1 · 0.1s"}
			if got := scr.lines(); strings.Join(got, "\n") != strings.Join(want, "\n") {
				t.Fatalf("screen %q, want %q", got, want)
			}
		})
	}
}

// TestTranscriptLinesNeverWrap: long step, finish and output lines are cut to
// the width with "…".
func TestTranscriptLinesNeverWrap(t *testing.T) {
	for _, width := range trWidths {
		t.Run(strconv.Itoa(width), func(t *testing.T) {
			sink, scr, _ := trSink(t, width)
			long := strings.Repeat("describe the step ", 12)
			sink.Emit(event.ToolStarted{ID: "c1", Tool: "run_shell", Description: long})
			sink.Emit(event.ToolOutput{ID: "c1", Delta: strings.Repeat("output ", 40) + "\n"})
			sink.Emit(event.ToolFinished{ID: "c1", Name: "run_shell", OK: false, Meta: "exit 2 " + strings.Repeat("x", 200), Duration: time.Second})
			sink.Emit(event.ToolStarted{ID: "c2", Tool: "read_file", Summary: "read_file " + strings.Repeat("dir/", 60) + "a.go"})
			lines := scr.lines()
			noWrap(t, width-1, lines)
			cut := 0
			for _, line := range lines {
				if strings.HasSuffix(line, "…") {
					cut++
				}
			}
			if cut != 4 {
				t.Fatalf("%d cut lines, want 4:\n%s", cut, strings.Join(lines, "\n"))
			}
		})
	}
}

// TestTranscriptCommandOutputTail: the last 5 lines, then "+N lines"; a failed
// command shows the last 15.
func TestTranscriptCommandOutputTail(t *testing.T) {
	var out strings.Builder
	for i := 1; i <= 30; i++ {
		fmt.Fprintf(&out, "line %d\n", i)
	}
	for _, width := range trWidths {
		t.Run(strconv.Itoa(width), func(t *testing.T) {
			sink, scr, _ := trSink(t, width)
			sink.Emit(event.ToolStarted{ID: "ok", Tool: "run_shell", Description: "List things"})
			sink.Emit(event.ToolOutput{ID: "ok", Delta: out.String()[:40]})
			sink.Emit(event.ToolOutput{ID: "ok", Delta: out.String()[40:]})
			sink.Emit(event.ToolFinished{ID: "ok", Name: "run_shell", OK: true, Meta: "exit 0", Duration: time.Second})
			lines := scr.lines()
			want := []string{"  ▸ Shell · List things",
				"    │ line 26", "    │ line 27", "    │ line 28", "    │ line 29", "    │ line 30",
				"    +25 lines", "    ✓ 1.0s"}
			if strings.Join(lines, "\n") != strings.Join(want, "\n") {
				t.Fatalf("ok screen\n%s", strings.Join(lines, "\n"))
			}

			sink2, scr2, _ := trSink(t, width)
			sink2.Emit(event.ToolStarted{ID: "bad", Tool: "run_shell", Description: "Run tests"})
			sink2.Emit(event.ToolOutput{ID: "bad", Delta: out.String()})
			sink2.Emit(event.ToolFinished{ID: "bad", Name: "run_shell", OK: false, Meta: "exit 1", Duration: time.Second})
			lines = scr2.lines()
			if len(lines) != 1+15+1+1 || lines[1] != "    │ line 16" || lines[16] != "    +15 lines" || lines[17] != "    ✗ exit 1 · 1.0s" {
				t.Fatalf("failed screen\n%s", strings.Join(lines, "\n"))
			}

			sink3, scr3, _ := trSink(t, width)
			sink3.Emit(event.ToolStarted{ID: "short", Tool: "run_shell", Description: "Echo"})
			sink3.Emit(event.ToolOutput{ID: "short", Delta: "a\nb\n"})
			sink3.Emit(event.ToolFinished{ID: "short", Name: "run_shell", OK: true, Duration: time.Second})
			if got := strings.Join(scr3.lines(), "\n"); got != "  ▸ Shell · Echo\n    │ a\n    │ b\n    ✓ 1.0s" {
				t.Fatalf("short screen\n%s", got)
			}
		})
	}
}

// TestTranscriptFoldsReads: consecutive clean reads, listings and searches
// fold into one line, like the web; a failed read stays on its own.
func TestTranscriptFoldsReads(t *testing.T) {
	for _, width := range trWidths {
		t.Run(strconv.Itoa(width), func(t *testing.T) {
			sink, scr, _ := trSink(t, width)
			for i := 1; i <= 4; i++ {
				id := fmt.Sprintf("r%d", i)
				sink.Emit(event.ToolStarted{ID: id, Tool: "read_file", Summary: fmt.Sprintf("read_file f%d.go", i)})
				sink.Emit(event.ToolFinished{ID: id, Name: "read_file", OK: true, Meta: "10 lines", Duration: 100 * time.Millisecond})
			}
			sink.Emit(event.ToolStarted{ID: "s1", Tool: "search", Summary: "search foo"})
			sink.Emit(event.ToolFinished{ID: "s1", Name: "search", OK: true, Meta: "3 hits", Duration: 100 * time.Millisecond})
			sink.Emit(event.ToolStarted{ID: "s2", Tool: "search", Summary: "search bar"})
			sink.Emit(event.ToolFinished{ID: "s2", Name: "search", OK: true, Meta: "1 hit", Duration: 100 * time.Millisecond})
			sink.Emit(event.ToolStarted{ID: "r5", Tool: "read_file", Summary: "read_file gone.go"})
			sink.Emit(event.ToolFinished{ID: "r5", Name: "read_file", OK: false, Meta: "not found", Duration: 100 * time.Millisecond})
			want := []string{
				"  ▸ Read 4 files", "    ✓ 0.4s",
				"  ▸ Ran 2 searches", "    ✓ 0.2s",
				"  ▸ read_file gone.go", "    ✗ not found · 0.1s",
			}
			if got := scr.lines(); strings.Join(got, "\n") != strings.Join(want, "\n") {
				t.Fatalf("screen\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
			}
		})
	}
}

// TestTranscriptThinkingLine: one dim "thinking · 3.2s" line when the model
// reasoned, never the reasoning text; none when it did not.
func TestTranscriptThinkingLine(t *testing.T) {
	for _, width := range trWidths {
		t.Run(strconv.Itoa(width), func(t *testing.T) {
			sink, scr, _ := trSink(t, width)
			sink.Emit(event.ReasoningDelta{Delta: "secret plan text"})
			sink.Emit(event.ModelCall{DurationMS: 3200, ReasoningTokens: intp(40), Reasoning: "secret plan text"})
			sink.Emit(event.ModelCall{DurationMS: 900})
			sink.Emit(event.ModelCall{DurationMS: 3200, ReasoningTokens: intp(40)})
			got := strings.Join(scr.lines(), "\n")
			if strings.Contains(got, "secret") {
				t.Fatalf("reasoning text reached the screen: %q", got)
			}
			// The first call's reasoning started and ended at the same fixed
			// clock instant; the third has only the model_call data.
			if got != "  thinking · 0.0s\n  thinking · 3.2s" {
				t.Fatalf("screen %q", got)
			}
		})
	}
}

// TestTranscriptTodoBlock: the plan's steps are redrawn in place during the
// turn and printed once in their final state at turn end, with no stray
// lines; done items fold into "K done" past 5 items.
func TestTranscriptTodoBlock(t *testing.T) {
	steps := []string{"Scaffold", "Parser", "Tests", "Docs", "Lint", "Release", "Announce"}
	for _, width := range trWidths {
		t.Run(strconv.Itoa(width), func(t *testing.T) {
			sink, scr, _ := trSink(t, width)
			sink.Emit(event.PlanShown{Plan: event.Plan{Summary: "Ship", Steps: steps}})
			if len(scr.lines()) != 0 {
				t.Fatalf("PlanShown printed: %q", scr.lines())
			}
			sink.Emit(event.PlanProgress{Step: 1, Status: event.StepInProgress})
			if got := scr.lines(); len(got) != 7 || !strings.HasPrefix(got[0], "  ⠋ Scaffold") && !strings.Contains(got[0], "Scaffold") {
				t.Fatalf("block %q", got)
			}
			sink.Emit(event.ToolStarted{ID: "c1", Tool: "run_shell", Description: "Make dirs"})
			sink.Emit(event.ToolFinished{ID: "c1", Name: "run_shell", OK: true, Duration: time.Second})
			sink.Emit(event.PlanProgress{Step: 1, Status: event.StepDone})
			sink.Emit(event.PlanProgress{Step: 2, Status: event.StepInProgress})
			got := scr.lines()
			if got[0] != "  ▸ Shell · Make dirs" || got[1] != "    ✓ 1.0s" || got[2] != "  ✓ 1 done" || !strings.Contains(got[3], "Parser") || len(got) != 2+1+6 {
				t.Fatalf("redrawn block\n%s", strings.Join(got, "\n"))
			}
			sink.Emit(event.PlanProgress{Step: 2, Status: event.StepFailed})
			sink.Emit(event.TurnEnded{Status: event.StatusFinished})
			final := scr.lines()
			want := []string{
				"  ▸ Shell · Make dirs", "    ✓ 1.0s",
				"  ✓ 1 done", "  ✗ Parser", "  · Tests", "  · Docs", "  · Lint", "  · Release", "  · Announce",
			}
			if strings.Join(final, "\n") != strings.Join(want, "\n") {
				t.Fatalf("final\n%s\nwant\n%s", strings.Join(final, "\n"), strings.Join(want, "\n"))
			}
			// Nothing redraws after the turn: a later line lands under it.
			sink.Emit(event.Notice{Text: "next"})
			if got := scr.lines(); len(got) != len(want)+1 || got[len(got)-1] != "next" {
				t.Fatalf("after the turn\n%s", strings.Join(got, "\n"))
			}
			noWrap(t, width, scr.lines())
		})
	}
}

// TestTranscriptTodoBlockSmallPlanNoFold: up to 5 items keep every done item.
func TestTranscriptTodoBlockSmallPlanNoFold(t *testing.T) {
	for _, width := range trWidths {
		t.Run(strconv.Itoa(width), func(t *testing.T) {
			sink, scr, _ := trSink(t, width)
			sink.Emit(event.PlanShown{Plan: event.Plan{Steps: []string{"One", "Two " + strings.Repeat("long ", 40)}}})
			sink.Emit(event.PlanProgress{Step: 1, Status: event.StepDone})
			sink.Emit(event.PlanProgress{Step: 2, Status: event.StepInProgress})
			sink.Emit(event.AnswerEnded{Text: "", Kind: event.AnswerStream})
			got := scr.lines()
			if len(got) != 2 || got[0] != "  ✓ One" || !strings.HasPrefix(got[1], "  · Two") || !strings.HasSuffix(got[1], "…") {
				t.Fatalf("final block %q", got)
			}
			noWrap(t, width-1, got)
		})
	}
}

// TestTranscriptTodoBlockAroundTurnWriter: a line the turn writes itself (the
// guarded writer) erases the block first, so it never leaves stray lines.
func TestTranscriptTodoBlockAroundTurnWriter(t *testing.T) {
	sink, scr, _ := trSink(t, 80)
	sink.Emit(event.PlanShown{Plan: event.Plan{Steps: []string{"A", "B"}}})
	sink.Emit(event.PlanProgress{Step: 1, Status: event.StepInProgress})
	w := sink.GuardWriter(scr)
	fmt.Fprintln(w, "turn line")
	sink.Emit(event.PlanProgress{Step: 1, Status: event.StepDone})
	sink.Emit(event.TurnEnded{Status: event.StatusFinished})
	if got := strings.Join(scr.lines(), "\n"); got != "turn line\n  ✓ A\n  · B" {
		t.Fatalf("screen\n%s", got)
	}
}

// TestTranscriptFooter: the summary line adds the plan count, tokens per second
// and the cache share when the provider sent cached tokens.
func TestTranscriptFooter(t *testing.T) {
	for _, width := range trWidths {
		t.Run(strconv.Itoa(width), func(t *testing.T) {
			sink, _, errw := trSink(t, width)
			sink.Emit(event.PlanShown{Plan: event.Plan{Steps: []string{"a", "b", "c", "d", "e", "f", "g", "h"}}})
			sink.Emit(event.PlanProgress{Step: 1, Status: event.StepDone})
			sink.Emit(event.PlanProgress{Step: 2, Status: event.StepDone})
			sink.Emit(event.ModelCall{PromptTokens: intp(1000), CachedTokens: intp(250)})
			sink.Emit(event.StatsReady{Stats: event.Stats{Intent: "act", Steps: 3, PromptTokens: 1000, CompletionTokens: 200, ModelTime: 4 * time.Second}})
			got := strings.TrimSpace(errw.String())
			for _, part := range []string{"plan 2/8", "50 tok/s", "cache 25%"} {
				if !strings.Contains(got, part) && width >= 100 {
					t.Fatalf("footer %q lacks %q", got, part)
				}
			}
			if !strings.HasPrefix(got, "3 steps") {
				t.Fatalf("footer %q", got)
			}
			if theme.DisplayWidth(got)+4 > width {
				t.Fatalf("footer wraps at %d: %q", width, got)
			}

			sink2, _, errw2 := trSink(t, width)
			sink2.Emit(event.ModelCall{PromptTokens: intp(1000)})
			sink2.Emit(event.StatsReady{Stats: event.Stats{Intent: "act", Steps: 1, CompletionTokens: 10, ModelTime: time.Second}})
			if got := errw2.String(); strings.Contains(got, "plan ") || strings.Contains(got, "cache") {
				t.Fatalf("footer without a plan or cache: %q", got)
			}
		})
	}
}

// TestTranscriptAnswerBoxNoWrap: the answer box stays inside the width, at 80
// columns too, with a long URL, a long code span and a wide table.
func TestTranscriptAnswerBoxNoWrap(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	restore := theme.Force(false, false, "amber", theme.Dark)
	defer restore()
	md := "See https://example.test/" + strings.Repeat("a", 90) + " now.\n\n`" + strings.Repeat("x", 100) + "`\n\n| a | b |\n|---|---|\n| " + strings.Repeat("long ", 30) + " | v |\n"
	for _, width := range trWidths {
		box := AnswerPanel("Done", md, width, 0)
		noWrap(t, width, strings.Split(strings.TrimRight(theme.StripANSI(box), "\n"), "\n"))
		if !strings.Contains(theme.StripANSI(box), "aaaa") {
			t.Fatalf("box lost the text at %d", width)
		}
	}
}

// TestTranscriptOffKeepsHistoricalSink: without the transcript option the
// sink takes no live or plan events and its tool bytes are the historical
// ones, so non-TTY output is unchanged.
func TestTranscriptOffKeepsHistoricalSink(t *testing.T) {
	var out bytes.Buffer
	sink := NewEventSink(EventSinkOptions{Out: &out, Err: &bytes.Buffer{}})
	if sink.WantsLiveEvents() || sink.WantsPlanEvents() {
		t.Fatal("the historical sink opted into live or plan events")
	}
	if sink.GuardWriter(&out) != &out {
		t.Fatal("GuardWriter wrapped the writer without the transcript")
	}
	plain := NewEventSink(EventSinkOptions{Out: &out, Plain: true, Transcript: true})
	if plain.WantsLiveEvents() {
		t.Fatal("--plain drew the transcript")
	}
	t.Setenv("NO_COLOR", "1")
	if TranscriptEnabled(false) {
		t.Fatal("NO_COLOR drew the transcript")
	}
	t.Setenv("NO_COLOR", "")
	if TranscriptEnabled(true) {
		t.Fatal("plain drew the transcript")
	}
	if !stdoutTTY() && TranscriptEnabled(false) {
		t.Fatal("a non-TTY stdout drew the transcript")
	}
}

// TestTranscriptSIGWINCHMidTurn: the width is read again on SIGWINCH, so the
// lines after a resize are cut to the new width.
func TestTranscriptSIGWINCHMidTurn(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	restore := theme.Force(false, false, "amber", theme.Dark)
	defer restore()
	resetSticky()
	t.Setenv("COLUMNS", "120")
	watchWidth()
	liveCols.Store(120)
	scr := &screen{}
	sink := NewEventSink(EventSinkOptions{Out: scr, Err: &bytes.Buffer{}, Transcript: true})
	desc := strings.Repeat("word ", 40)
	sink.Emit(event.ToolStarted{ID: "a", Tool: "run_shell", Description: desc})
	t.Setenv("COLUMNS", "60")
	if err := syscall.Kill(os.Getpid(), syscall.SIGWINCH); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for liveCols.Load() != 60 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if liveCols.Load() != 60 {
		t.Fatalf("SIGWINCH did not update the width: %d", liveCols.Load())
	}
	sink.Emit(event.ToolFinished{ID: "a", Name: "run_shell", OK: true, Duration: time.Second})
	sink.Emit(event.ToolStarted{ID: "b", Tool: "run_shell", Description: desc})
	lines := scr.lines()
	if w := theme.DisplayWidth(lines[0]); w != 119 {
		t.Fatalf("line before the resize is %d wide: %q", w, lines[0])
	}
	if w := theme.DisplayWidth(lines[2]); w != 59 {
		t.Fatalf("line after the resize is %d wide: %q", w, lines[2])
	}
}

// TestTranscriptConcurrentWriters: the guarded writer and the sink can be used
// from two goroutines (race detector).
func TestTranscriptConcurrentWriters(t *testing.T) {
	sink, scr, _ := trSink(t, 80)
	var mu sync.Mutex
	safe := writerFunc(func(p []byte) (int, error) {
		mu.Lock()
		defer mu.Unlock()
		return scr.Write(p)
	})
	sink.out = safe
	w := sink.GuardWriter(safe)
	sink.Emit(event.PlanShown{Plan: event.Plan{Steps: []string{"A"}}})
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 50; i++ {
			fmt.Fprintln(w, "x")
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 50; i++ {
			sink.Emit(event.PlanProgress{Step: 1, Status: event.StepInProgress})
		}
	}()
	wg.Wait()
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }
