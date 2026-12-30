package ui

import (
	"bytes"
	"fmt"
	"io"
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
	t.Setenv("COLUMNS", strconv.Itoa(width))
	watchWidth()
	liveCols.Store(int64(width))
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
	sticky.widths, sticky.w, sticky.partial, sticky.hidden = nil, nil, false, false
	sticky.mu.Unlock()
	liveOwned.Store(false)
	turnSink.Store(nil)
	setShownPlan(nil)
	HoldPrompt(false)
}

// row is a line of the transcript: left at the left edge, right at the right one.
func trRow(width int, left, right string) string {
	return left + strings.Repeat(" ", width-theme.DisplayWidth(left)-theme.DisplayWidth(right)) + right
}

func trWant(t *testing.T, scr *screen, want ...string) {
	t.Helper()
	if got := strings.Join(scr.lines(), "\n"); got != strings.Join(want, "\n") {
		t.Fatalf("screen\n%s\nwant\n%s", got, strings.Join(want, "\n"))
	}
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

// A step is one line: the description, the command from 80 columns on, how it
// ended and how long it took.
func TestTranscriptStepLeadsWithDescription(t *testing.T) {
	for _, width := range trWidths {
		t.Run(strconv.Itoa(width), func(t *testing.T) {
			sink, scr, _ := trSink(t, width)
			w := min(width, 100)
			for _, c := range []call{
				{desc: "Inspect repo layout", tool: "run_shell", summary: "run: ls -la", meta: "exit 0", took: 400 * time.Millisecond},
				{desc: "Run the tests", tool: "run_shell", summary: "run: false", meta: "exit 1", exit: 1, took: 14 * time.Second},
				{desc: "Say hello", tool: "run_shell", summary: "run: true", meta: "exit 0"},
			} {
				start(sink, "c", c)
				finish(sink, "c", c)
			}
			sink.Emit(event.TurnEnded{})
			mid := func(left, middle string) string {
				if width < 80 {
					return left
				}
				return left + strings.Repeat(" ", 25-len([]rune(left))) + middle
			}
			trWant(t, scr,
				trRow(w, mid(" ✓ Inspect repo layout", "ls -la"), "exit 0   0.4s"),
				trRow(w, mid(" ✗ Run the tests", "false"), "exit 1    14s"),
				trRow(w-7, mid(" ✓ Say hello", "true"), "exit 0"))
		})
	}
}

// A call without a description is named by what it does. Without the middle
// column the path goes into the title.
func TestTranscriptStepFallsBackToSummary(t *testing.T) {
	for _, width := range trWidths {
		t.Run(strconv.Itoa(width), func(t *testing.T) {
			sink, scr, _ := trSink(t, width)
			sink.Emit(event.ToolStarted{ID: "c1", Tool: "edit_file", Summary: "edit main.go"})
			sink.Emit(event.ToolFinished{ID: "c1", Name: "edit_file", OK: true, Meta: "+2 -1", Duration: 100 * time.Millisecond})
			sink.Emit(event.TurnEnded{})
			left := " ✓ Edit                  main.go"
			if width < 80 {
				left = " ✓ Edit main.go"
			}
			trWant(t, scr, trRow(min(width, 100), left, "+2   -1   0.1s"))
		})
	}
}

// Long steps and output are cut to the width with "…", also in the live block.
func TestTranscriptLinesNeverWrap(t *testing.T) {
	for _, width := range trWidths {
		t.Run(strconv.Itoa(width), func(t *testing.T) {
			sink, scr, _ := trSink(t, width)
			long := strings.Repeat("describe the step ", 12)
			sink.Emit(event.ToolStarted{ID: "c1", Tool: "run_shell", Description: long})
			sink.Emit(event.ToolOutput{ID: "c1", Delta: strings.Repeat("output ", 40) + "\n"})
			sink.Emit(event.ToolFinished{ID: "c1", Name: "run_shell", OK: false, Meta: "exit 2", Duration: time.Second})
			sink.Emit(event.ToolStarted{ID: "c2", Tool: "read_file", Summary: "read " + strings.Repeat("dir/", 60) + "a.go"})
			lines := scr.lines()
			noWrap(t, width, lines)
			cut := strings.Count(strings.Join(lines, "\n"), "…")
			if cut != 3 || !strings.Contains(lines[0], "exit 2") {
				t.Fatalf("%d cut lines, want 3:\n%s", cut, strings.Join(lines, "\n"))
			}
		})
	}
}

// The output of a command shows only when it failed: the last 15 lines, then how
// many more there are.
func TestTranscriptCommandOutputTail(t *testing.T) {
	var out strings.Builder
	for i := 1; i <= 30; i++ {
		fmt.Fprintf(&out, "line %d\n", i)
	}
	for _, width := range trWidths {
		t.Run(strconv.Itoa(width), func(t *testing.T) {
			sink, scr, _ := trSink(t, width)
			sink.Emit(event.ToolStarted{ID: "ok", Tool: "run_shell", Description: "List things"})
			sink.Emit(event.ToolOutput{ID: "ok", Delta: out.String()})
			sink.Emit(event.ToolFinished{ID: "ok", Name: "run_shell", OK: true, Meta: "exit 0", Duration: time.Second})
			sink.Emit(event.ToolStarted{ID: "bad", Tool: "run_shell", Description: "Run tests"})
			sink.Emit(event.ToolOutput{ID: "bad", Delta: out.String()[:40]})
			sink.Emit(event.ToolOutput{ID: "bad", Delta: out.String()[40:]})
			sink.Emit(event.ToolFinished{ID: "bad", Name: "run_shell", OK: false, Meta: "exit 1", Duration: time.Second})
			sink.Emit(event.TurnEnded{})
			w := min(width, 100)
			want := []string{trRow(w, " ✓ List things", "exit 0   1.0s"), trRow(w, " ✗ Run tests", "exit 1   1.0s")}
			for i := 16; i <= 30; i++ {
				want = append(want, fmt.Sprintf("   │ line %d", i))
			}
			trWant(t, scr, append(want, "   +15 lines")...)
		})
	}
}

// Clean reads and searches in a row are one line, a failed read is one of its
// own.
func TestTranscriptFoldsReads(t *testing.T) {
	for _, width := range trWidths {
		t.Run(strconv.Itoa(width), func(t *testing.T) {
			sink, scr, _ := trSink(t, width)
			for i := 1; i <= 4; i++ {
				id := fmt.Sprintf("r%d", i)
				sink.Emit(event.ToolStarted{ID: id, Tool: "read_file", Summary: fmt.Sprintf("read f%d.go", i)})
				sink.Emit(event.ToolFinished{ID: id, Name: "read_file", OK: true, Meta: "10 lines", Duration: 100 * time.Millisecond})
			}
			for _, id := range []string{"s1", "s2"} {
				sink.Emit(event.ToolStarted{ID: id, Tool: "search", Summary: "search foo"})
				sink.Emit(event.ToolFinished{ID: id, Name: "search", OK: true, Meta: "3 hits", Duration: 100 * time.Millisecond})
			}
			sink.Emit(event.ToolStarted{ID: "r5", Tool: "read_file", Summary: "read gone.go"})
			sink.Emit(event.ToolFinished{ID: "r5", Name: "read_file", OK: false, Meta: "not found", Duration: 100 * time.Millisecond})
			sink.Emit(event.TurnEnded{})
			w, left := min(width, 100), " ✗ Read                  gone.go"
			if width < 80 {
				left = " ✗ Read gone.go"
			}
			trWant(t, scr, trRow(w, " ✓ Read 4 files", "0.4s"), trRow(w, " ✓ Ran 2 searches", "0.2s"), trRow(w, left, "not found   0.1s"))
		})
	}
}

// The live line says that the model thinks. Its reasoning is never on the screen,
// and no line stays.
func TestTranscriptThinkingLine(t *testing.T) {
	for _, width := range trWidths {
		t.Run(strconv.Itoa(width), func(t *testing.T) {
			sink, scr, _ := trSink(t, width)
			sink.Emit(event.Busy{ID: "m", Label: "thinking", On: true})
			sink.Emit(event.ReasoningDelta{Delta: "secret plan text"})
			trWant(t, scr, trRow(min(width, 100), " Thinking   0s", "ctrl+c stops"))
			sink.Emit(event.ModelCall{DurationMS: 3200, ReasoningTokens: intp(40), Reasoning: "secret plan text"})
			sink.Emit(event.TurnEnded{})
			trWant(t, scr)
		})
	}
}

// The time of the live line stands still while a question is open, and starts
// again with the next turn.
func TestTranscriptTimeWithoutQuestions(t *testing.T) {
	sink, scr, _ := trSink(t, 80)
	clock := time.Unix(1_700_000_000, 0)
	sink.tr.now = func() time.Time { return clock }
	line := func(want string) {
		t.Helper()
		sink.Emit(event.Busy{ID: "m", Label: "thinking", On: true})
		if out := strings.Join(scr.lines(), "\n"); !strings.Contains(out, trRow(80, " Thinking   "+want, "ctrl+c stops")) {
			t.Errorf("want %s:\n%s", want, out)
		}
	}
	line("0s")
	for range 2 {
		clock = clock.Add(18 * time.Second)
		q := draw(io.Discard, drawn{}, true)
		clock = clock.Add(4 * time.Minute)
		q.release()
	}
	line("36s")
	sink.Emit(event.TurnEnded{})
	line("0s")
	sink.Emit(event.TurnEnded{})
}

func TestTranscriptModelRetry(t *testing.T) {
	sink, scr, _ := trSink(t, 120)
	sink.Emit(event.TextDelta{Text: "half an ans"})
	sink.Emit(event.ModelRetry{Reason: "the connection to the provider dropped", Attempt: 1, Of: 3, WaitMS: 2000})
	sink.Emit(event.ModelRetry{Reason: "other", Agent: "a1", Attempt: 1, Of: 3})
	sink.Emit(event.TextDelta{Text: "whole"})
	sink.Emit(event.AnswerEnded{Text: "whole", Kind: event.AnswerStream})
	sink.Emit(event.TurnEnded{})
	text := strings.Join(strings.Fields(strings.Join(scr.rows, " ")), " ")
	for _, want := range []string{"half an ans the connection to the provider dropped, so the answer above does not count; trying again in 2s (1 of 3)", "whole"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}
	if strings.Contains(text, "other") {
		t.Errorf("the try of a sub-agent is shown\n%s", text)
	}
}

// The steps of an approved plan stand above the live line and are redrawn in
// place. They are printed once, in their last state. Done ones fold when there
// are more than 5.
func TestTranscriptTodoBlock(t *testing.T) {
	steps := []string{"Scaffold", "Parser", "Tests", "Docs", "Lint", "Release", "Announce"}
	for _, width := range trWidths {
		t.Run(strconv.Itoa(width), func(t *testing.T) {
			sink, scr, _ := trSink(t, width)
			w := min(width, 100)
			sink.Emit(event.TurnStarted{})
			sink.Emit(event.PlanShown{Plan: event.Plan{Summary: "Ship", Steps: steps}})
			trWant(t, scr, trRow(w, " Working   0s", "ctrl+c stops"))
			sink.Emit(event.PlanProgress{Step: 1, Status: event.StepInProgress})
			waiting := []string{"   3  Tests", "   4  Docs", "   5  Lint", "   6  Release", "   7  Announce"}
			live := func(n int) string {
				return trRow(w, fmt.Sprintf(" Running the plan   %d of 7 · 0s", n), "ctrl+c stops")
			}
			spin := " " + spinFrame(sink.tr.now())
			trWant(t, scr, append(append([]string{spin + " 1  Scaffold", "   2  Parser"}, waiting...), "", live(0))...)
			start(sink, "c1", call{desc: "Make dirs", tool: "run_shell", summary: "run: mkdir a"})
			finish(sink, "c1", call{desc: "Make dirs", tool: "run_shell", meta: "exit 0", took: time.Second})
			sink.Emit(event.PlanProgress{Step: 1, Status: event.StepDone})
			sink.Emit(event.PlanProgress{Step: 2, Status: event.StepInProgress})
			step := trRow(w, map[bool]string{true: " ✓ Make dirs", false: " ✓ Make dirs             mkdir a"}[width < 80], "exit 0   1.0s")
			trWant(t, scr, append(append([]string{step, "", " ✓ 1 done", spin + " 2  Parser"}, waiting...), "", live(1))...)
			sink.Emit(event.PlanProgress{Step: 2, Status: event.StepFailed})
			sink.Emit(event.TurnEnded{Status: event.StatusFinished})
			want := append([]string{step, "", " ✓ 1 done", " ✗ 2  Parser"}, waiting...)
			trWant(t, scr, want...)
			// Nothing redraws after the turn: a later line lands under it.
			sink.Emit(event.Notice{Text: "next"})
			trWant(t, scr, append(want, " next")...)
		})
	}
}

// A plan of up to 5 steps keeps every done one.
func TestTranscriptTodoBlockSmallPlanNoFold(t *testing.T) {
	for _, width := range trWidths {
		t.Run(strconv.Itoa(width), func(t *testing.T) {
			sink, scr, _ := trSink(t, width)
			sink.Emit(event.PlanShown{Plan: event.Plan{Steps: []string{"One", "Two " + strings.Repeat("long ", 40)}}})
			sink.Emit(event.PlanProgress{Step: 1, Status: event.StepDone})
			sink.Emit(event.PlanProgress{Step: 2, Status: event.StepInProgress})
			sink.Emit(event.AnswerEnded{Text: "", Kind: event.AnswerStream})
			sink.Emit(event.TurnEnded{})
			got := scr.lines()
			if len(got) != 2 || got[0] != " ✓ 1  One" || !strings.HasPrefix(got[1], " · 2  Two") || !strings.HasSuffix(got[1], "…") {
				t.Fatalf("final block %q", got)
			}
			noWrap(t, width, got)
		})
	}
}

// TestTranscriptTodoBlockAroundTurnWriter: a line the turn writes itself (the
// guarded writer) erases the block first, so it never leaves stray lines.
func TestTranscriptTodoBlockAroundTurnWriter(t *testing.T) {
	sink, scr, _ := trSink(t, 80)
	sink.Emit(event.TurnStarted{})
	sink.Emit(event.PlanShown{Plan: event.Plan{Steps: []string{"A", "B"}}})
	sink.Emit(event.PlanProgress{Step: 1, Status: event.StepInProgress})
	w := sink.GuardWriter(scr)
	fmt.Fprintln(w, "turn line")
	sink.Emit(event.PlanProgress{Step: 1, Status: event.StepDone})
	sink.Emit(event.TurnEnded{Status: event.StatusFinished})
	trWant(t, scr, "turn line", "", " ✓ 1  A", "   2  B")
}

// The last line of a turn has the model, the steps, the time, the tokens and the
// cost of a model with a price. It wraps and is never cut.
func TestTranscriptFooter(t *testing.T) {
	for _, width := range append([]int{30}, trWidths...) {
		t.Run(strconv.Itoa(width), func(t *testing.T) {
			sink, scr, errw := trSink(t, width)
			st := event.Stats{Intent: "act", Steps: 7, PromptTokens: 60_000, CompletionTokens: 5_000, ModelTime: 15 * time.Second, ToolTime: time.Second,
				Serving: event.Model{Name: "deepseek-flash", Role: "main"}, Pricing: event.Pricing{Remote: true, PriceIn: 3, PriceOut: 3}}
			sink.Emit(event.StatsReady{Stats: st})
			sink.Emit(event.TurnEnded{})
			got := strings.Join(strings.Fields(strings.Join(scr.lines(), " ")), " ")
			if got != "deepseek-flash · 7 steps · 16s · 65k tokens · $0.195" || errw.Len() > 0 {
				t.Fatalf("footer %q %q", got, errw)
			}
			noWrap(t, width, scr.lines())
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
	c := call{desc: desc, tool: "run_shell", meta: "exit 0"}
	start(sink, "0", c)
	finish(sink, "0", c)
	if w := theme.DisplayWidth(scr.lines()[0]); w < 90 || w > 100 {
		t.Fatalf("a line before the resize is %d wide: %q", w, scr.lines()[0])
	}
	start(sink, "a", c)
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
	finish(sink, "a", c)
	sink.Emit(event.TurnEnded{})
	noWrap(t, 60, scr.lines()[len(scr.lines())-1:])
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

// The row of a new sub-agent says why there are some, where it fits.
func TestTranscriptSaysWhySubAgents(t *testing.T) {
	const why = "(Auto: this project has more than 100,000 tokens of code)"
	for width, fits := range map[int]bool{80: false, 140: true} {
		sink, scr, _ := trSink(t, width)
		sink.Emit(event.ToolStarted{ID: "1", Tool: "agent_spawn", Description: "Look for the tests", Summary: "agent_spawn tests"})
		sink.Emit(event.ToolFinished{ID: "1", Name: "agent_spawn", OK: true, Meta: "a1 started " + why, Duration: time.Second})
		lines := strings.Join(scr.lines(), "\n")
		if !strings.Contains(lines, "Look for the tests") || !strings.Contains(lines, "a1 started") || strings.Contains(lines, why) != fits {
			t.Errorf("width %d:\n%s", width, lines)
		}
	}
}
