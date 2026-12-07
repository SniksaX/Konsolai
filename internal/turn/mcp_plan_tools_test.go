package turn

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/llm"
)

// TestPlannedMCPToolsAreCallableAfterApproval: forced act, two servers (the fs
// server with 8 tools, then with 14 so the catalog is above max_inline_tools),
// an empty catalog cache. The plan names two billy tools. After the plan is approved
// every model request offers both as callable functions, and the calls reach
// the server. The model never has to search for them.
func TestPlannedMCPToolsAreCallableAfterApproval(t *testing.T) {
	for _, fsTools := range []int{8, 14} {
		t.Run(fmt.Sprintf("fs with %d tools", fsTools), func(t *testing.T) { plannedToolsCallable(t, fsTools) })
	}
}

func plannedToolsCallable(t *testing.T, fsTools int) {
	plan := `{"summary":"Read the schema and count tickets per priority","steps":["call billy__analytics_schema","call billy__analytics_query"],"tools":["billy__analytics_schema","billy__analytics_query"]}`
	p := &mcpProvider{script: []llm.Message{
		matrixCall("p1", "propose_plan", plan),
		matrixCall("c1", "billy__analytics_schema", `{}`),
		matrixCall("c2", "billy__analytics_query", `{"q":"count tickets per priority"}`),
		finishCall("done"),
	}}
	r, _, billy := twoServerRunnerN(t, p, fsTools)
	res := r.RunTurn(context.Background(), Request{Text: billyPrompt, Intent: "act", Yes: true, Cwd: t.TempDir(), New: true})
	if res.ExitCode != 0 {
		t.Fatalf("exit %d", res.ExitCode)
	}
	reqs := p.requests()
	for i, body := range reqs {
		if i == 0 {
			continue
		}
		for _, name := range []string{"billy__analytics_schema", "billy__analytics_query"} {
			if !hasTool(body.toolNames(), name) {
				t.Fatalf("request %d does not offer the planned tool %s: %v", i, name, body.toolNames())
			}
		}
	}
	if got := strings.Join(billy.Calls(), ","); got != "analytics_schema,analytics_query" {
		t.Fatalf("calls that reached billy: %q", got)
	}
}
