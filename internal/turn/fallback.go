package turn

import (
	"strings"

	"github.com/SniksaX/Konsolai/internal/trace"
)

// traceFastFallback records one fast-to-main retry. The fast model is optional:
// its failures never reach the user, only this trace line (0.7.1 A10). A nil
// error means the fast model answered nothing usable.
func traceFastFallback(step string, err error) {
	reason := "empty output"
	if err != nil {
		reason = strings.Join(strings.Fields(err.Error()), " ")
		if len(reason) > 200 {
			reason = reason[:200]
		}
	}
	trace.Info("llm", "fallback fast -> main", "step", step, "reason", reason)
}
