package turn

import (
	"strings"

	"github.com/SniksaX/Konsolai/internal/intent"
)

const continueNote = "The previous attempt stopped before finishing; continue from where it stopped."

// resetContinuity drops the previous-turn memory a continuing terminal session
// uses. A frontend with full history resets it before every turn, so one
// session's exchange can never leak into another.
func (r *Runner) resetContinuity() {
	r.lastIntent = ""
	r.lastUser = ""
	r.lastAssistant = ""
	r.lastLang = ""
	r.lastTask = ""
	r.lastEscalate = ""
	r.lastEffort = ""
	r.lastCode = 0
	r.lastPromise = false
	r.answerCut = false
}

func isContinue(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "continue", "go on", "keep going", "vas-y", "continue stp", "poursuis", "go ahead", "ok do it", "fais-le":
		return true
	default:
		return false
	}
}

func incompleteTurn(code int) bool {
	return code == 1 || code == 3 || code == 4 || code == 5 || code == ExitDoneWithWarnings
}

func (r *Runner) continueDecision(text string) (intent.Decision, bool) {
	if r == nil {
		return intent.Decision{}, false
	}
	if intent.IsContradiction(text) && r.lastIntent == intent.Answer && r.lastUser != "" {
		return intent.Decision{
			Intent: intent.Act, Language: r.lastLang, Reason: "contradict-claim",
			Effort: intent.EffortHigh, Task: r.lastTask,
		}, true
	}
	if intent.IsPromiseContinue(text) && r.lastPromise && r.lastUser != "" && r.lastEscalate != "" {
		return intent.Decision{
			Intent: r.lastEscalate, Language: r.lastLang, Reason: "continue-promise",
			Effort: intent.EffortHigh, Task: r.lastTask,
		}, true
	}
	if isContinue(text) && r.answerCut && r.lastIntent == intent.Answer {
		return intent.Decision{
			Intent: intent.Answer, Language: r.lastLang, Reason: "continue-cut",
			Effort: r.lastEffort, Task: r.lastTask, ContinuesSession: 1,
		}, true
	}
	if !isContinue(text) || !incompleteTurn(r.lastCode) || r.lastIntent == "" {
		if intent.HoldIntent(r.lastIntent, r.lastAssistant, text) {
			return intent.Decision{
				Intent: r.lastIntent, Language: r.lastLang, Reason: "clarification",
				Effort: r.lastEffort, Task: r.lastTask,
			}, true
		}
		return intent.Decision{}, false
	}
	return intent.Decision{
		Intent: r.lastIntent, Language: r.lastLang, Reason: "continue",
		Effort: r.lastEffort, Task: r.lastTask,
	}, true
}
