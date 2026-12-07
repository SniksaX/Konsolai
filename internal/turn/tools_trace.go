package turn

import (
	"strings"

	"github.com/SniksaX/Konsolai/internal/intent"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/trace"
)

// offeredToolsTracer returns the agent's OnToolsOffered callback: one trace
// line with the names of the tools sent to the model (names only: no schema,
// no arguments) at the first request, and one more each time a request sends
// a different set, such as the full set after a plan is approved. plan_gate=true
// means a build or high-effort act offers only the read-only subset until the
// plan is approved.
func offeredToolsTracer(in intent.Intent, planGate bool) func([]llm.ToolSpec) {
	last, logged := "", false
	return func(specs []llm.ToolSpec) {
		names := make([]string, 0, len(specs))
		for _, spec := range specs {
			names = append(names, spec.Function.Name)
		}
		list := strings.Join(names, ",")
		if logged && list == last {
			return
		}
		last, logged = list, true
		trace.Info("turn", "tools offered", "intent", string(in), "plan_gate", planGate,
			"count", len(names), "tools", list)
	}
}
