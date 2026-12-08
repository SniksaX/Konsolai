package turn

import (
	"sort"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/llm"
)

// offeredLines reads the tool names of every "tools offered" trace line, in
// order, each list sorted like the recorder's.
func offeredLines(out string) []string {
	var lists []string
	for _, line := range strings.Split(out, "\n") {
		if !strings.Contains(line, " turn tools offered ") {
			continue
		}
		list := ""
		for _, field := range strings.Fields(line) {
			if names, ok := strings.CutPrefix(field, "tools="); ok {
				parts := strings.Split(names, ",")
				sort.Strings(parts)
				list = strings.Join(parts, " ")
			}
		}
		lists = append(lists, list)
	}
	return lists
}

// TestBuildTurnTracesThePrePlanToolsThenTheApprovedSet: in a build turn the
// first "tools offered" line names exactly the pre-plan tools the model got,
// and one more line names the full set sent after the plan is approved.
func TestBuildTurnTracesThePrePlanToolsThenTheApprovedSet(t *testing.T) {
	buf := installTurnTrace(t)
	rec := &matrixRecorder{reps: []llm.Message{
		matrixCall("1", "propose_plan", `{"summary":"s","steps":["a"],"commands":["go test ./..."]}`),
		matrixCall("2", "finish", `{"summary":"done"}`),
	}}
	sent := matrixRun(t, rec, Request{Text: "build it", Intent: "build", Yes: true, Cwd: t.TempDir(), New: true}, nil, matrixProfile())
	assertLists(t, "build requests", sent, withClarify(matrixPlan), withProgress(namesOf()))
	traced := offeredLines(buf.String())
	want := []string{withClarify(matrixPlan), withProgress(namesOf())}
	if strings.Join(traced, "\n") != strings.Join(want, "\n") {
		t.Fatalf("traced tool lists:\n%s\nwant:\n%s", strings.Join(traced, "\n"), strings.Join(want, "\n"))
	}
}
