package turn

import (
	"bytes"
	"context"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/SniksaX/Konsolai/internal/trace"
)

type traceBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *traceBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *traceBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func installTurnTrace(t *testing.T) *traceBuffer {
	t.Helper()
	buf := &traceBuffer{}
	logger, err := trace.Open(t.TempDir(), buf)
	if err != nil {
		t.Fatal(err)
	}
	trace.Install(logger)
	t.Cleanup(func() {
		trace.Install(nil)
		logger.Close()
	})
	return buf
}

// offeredTools reads the names of the one "tools offered" trace line.
func offeredTools(t *testing.T, out string) []string {
	t.Helper()
	var lines []string
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, " turn tools offered ") {
			lines = append(lines, line)
		}
	}
	if len(lines) != 1 {
		t.Fatalf("want one tools offered line, got %d:\n%s", len(lines), out)
	}
	for _, field := range strings.Fields(lines[0]) {
		if names, ok := strings.CutPrefix(field, "tools="); ok {
			list := strings.Split(names, ",")
			sort.Strings(list)
			return list
		}
	}
	t.Fatalf("no tools= field: %s", lines[0])
	return nil
}

// TestTurnTracesOfferedToolNames: one trace line at turn start lists the tool
// names sent to the model (names only, no schema), with scout only while
// agents are on.
func TestTurnTracesOfferedToolNames(t *testing.T) {
	for _, enabled := range []bool{true, false} {
		model := &scoutModel{}
		r, _, dir := scoutRunner(t, model, &countConfirm{}, enabled)
		buf := installTurnTrace(t)
		_ = r.RunTurn(context.Background(), Request{Text: "where is main", Intent: "lookup", Cwd: dir, New: true})
		got := offeredTools(t, buf.String())
		model.mu.Lock()
		if len(model.mainTools) == 0 {
			model.mu.Unlock()
			t.Fatal("no main call")
		}
		sent := model.mainTools[0]
		model.mu.Unlock()
		if strings.Join(got, " ") != strings.Join(sent, " ") {
			t.Fatalf("agents=%v traced %v, model got %v", enabled, got, sent)
		}
		hasScout, hasSpawn := false, false
		for _, name := range got {
			hasScout = hasScout || name == "scout"
			hasSpawn = hasSpawn || name == "agent_spawn"
		}
		if hasScout {
			t.Fatalf("the blocking scout must not be offered: %v", got)
		}
		if hasSpawn != enabled {
			t.Fatalf("agents=%v agent_spawn traced=%v", enabled, hasSpawn)
		}
		if out := buf.String(); strings.Contains(out, "parameters") || strings.Contains(out, `"type"`) {
			t.Fatalf("trace carries a schema:\n%s", out)
		}
	}
}
