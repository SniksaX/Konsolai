package turn

import (
	"strings"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/intent"
	"github.com/SniksaX/Konsolai/internal/trace"
)

// traceOfferedTools writes one trace line at turn start with the names of the
// tools sent to the model (names only: no schema, no arguments), so the tool
// list can be checked by hand. plan_gate=true means a build or high-effort act
// offers only the read-only subset until the plan is approved.
func traceOfferedTools(in intent.Intent, cfg agent.Config) {
	if cfg.Tools == nil {
		return
	}
	specs := cfg.Tools.Specs()
	names := make([]string, 0, len(specs))
	for _, spec := range specs {
		names = append(names, spec.Function.Name)
	}
	trace.Info("turn", "tools offered", "intent", string(in), "plan_gate", cfg.RequirePlan,
		"count", len(names), "tools", strings.Join(names, ","))
}
