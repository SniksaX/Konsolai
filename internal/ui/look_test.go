package ui

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/testsupport/vt"
	"github.com/SniksaX/Konsolai/internal/ui/theme"
)

// lookAt gives a terminal of w columns with the look.
func lookAt(t *testing.T, w, h int) *vt.Screen {
	t.Helper()
	t.Setenv("NO_COLOR", "")
	t.Setenv("COLUMNS", itoa(w))
	watchWidth()
	liveCols.Store(int64(w))
	t.Cleanup(theme.Force(true, true, "amber", theme.Dark))
	t.Cleanup(SetLook(true))
	resetSticky()
	t.Cleanup(resetSticky)
	return vt.New(w, h)
}

// design is a target of the design, from line from to line to, counted from 1.
func design(t *testing.T, name string, from, to int) []string {
	t.Helper()
	b, err := os.ReadFile("testdata/look/" + name + ".txt")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	return lines[from-1 : min(to, len(lines))]
}

// sameLines compares what the screen shows with a target. other maps the number
// of a target line, counted from 1, to the lines that stand there instead.
func sameLines(t *testing.T, got string, want []string, other map[int][]string) {
	t.Helper()
	var all []string
	for i, l := range want {
		if repl, ok := other[i+1]; ok {
			all = append(all, repl...)
			continue
		}
		all = append(all, l)
	}
	have := strings.Split(got, "\n")
	for i := range max(len(all), len(have)) {
		var a, b string
		if i < len(all) {
			a = all[i]
		}
		if i < len(have) {
			b = have[i]
		}
		if a != b {
			t.Errorf("line %d\n got %q\nwant %q", i+1, b, a)
		}
	}
	if t.Failed() {
		t.Logf("the screen:\n%s", got)
	}
}

type lookClock struct{ at time.Time }

func (c *lookClock) now() time.Time { return c.at }

func lookSink(s *vt.Screen) (*EventSink, *lookClock) {
	c := &lookClock{at: time.Unix(1_700_000_000, 0)}
	return NewEventSink(EventSinkOptions{Out: s, Err: s, Transcript: true, ShowSummary: true, Now: c.now}), c
}

const (
	asked   = "Add vitest and write tests for slug.js."
	failure = "slug.test.mjs:5   expected \"hello-big-world\", got \"hello-big world\"\nslug.test.mjs:13  expected \"hello-big-world\", got \"hello-  big  world\"\nTests  2 failed | 1 passed (3)\n"
)

type call struct {
	desc, tool, summary, meta, place, out string
	exit                                  int
	took                                  time.Duration
}

func start(s *EventSink, id string, c call) {
	s.Emit(event.ModelCall{})
	s.Emit(event.ToolStarted{ID: id, Tool: c.tool, Summary: c.summary, Description: c.desc})
}

func finish(s *EventSink, id string, c call) {
	if c.out != "" {
		s.Emit(event.ToolOutput{ID: id, Delta: c.out})
	}
	f := event.ToolFinished{ID: id, Name: c.tool, OK: c.exit == 0, Meta: c.meta, Duration: c.took, Place: c.place}
	if c.tool == "run_shell" {
		f.ExitCode = &c.exit
	}
	s.Emit(f)
}

func reads(s *EventSink, n int) {
	for i := range n {
		id := "r" + itoa(i)
		s.Emit(event.ToolStarted{ID: id, Tool: "read_file", Summary: "read a.go"})
		s.Emit(event.ToolFinished{ID: id, Name: "read_file", OK: true, Meta: "3 lines"})
	}
}

func atWork(s *EventSink) {
	s.TryFirst(true)
	reads(s, 3)
	for i, c := range []call{
		{desc: "Install vitest", tool: "run_shell", summary: "run: npm install --save-dev vitest", meta: "exit 0", place: interaction.PlaceNetwork, took: 3500 * time.Millisecond},
		{desc: "Write the tests", tool: "write_file", summary: "write slug.test.mjs", meta: "+14 -0"},
		{desc: "Set the test script", tool: "edit_file", summary: "edit package.json", meta: "+4 -1"},
		{desc: "Run the tests", tool: "run_shell", summary: "run: npm run test", meta: "exit 1", exit: 1, place: interaction.PlaceSealed, took: 700 * time.Millisecond, out: failure},
	} {
		start(s, itoa(i), c)
		finish(s, itoa(i), c)
	}
	s.Narration("Two tests fail: replace(' ', '-') changes only the first space.", false)
	fix := call{desc: "Fix slug.js", tool: "edit_file", summary: "edit slug.js", meta: "+1 -1"}
	start(s, "f", fix)
	finish(s, "f", fix)
}

func TestLookAtWork(t *testing.T) {
	scr := lookAt(t, 96, 40)
	s, clock := lookSink(scr)
	s.Emit(event.TurnStarted{})
	atWork(s)
	clock.at = clock.at.Add(14 * time.Second)
	start(s, "x", call{desc: "Run the tests", tool: "run_shell", summary: "run: npm run test"})
	// The request above it is echoed by the REPL.
	sameLines(t, scr.All(), design(t, "02-at-work", 4, 20), nil)
	if scr.Backgrnd {
		t.Error("a background was painted")
	}
}
