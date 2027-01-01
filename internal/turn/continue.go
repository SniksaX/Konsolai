package turn

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/SniksaX/Konsolai/internal/intent"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/quote"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/tools"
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
	r.waited = nil
	r.stoppedPlan, r.stoppedRequest = "", ""
}

// goOnWords start a message that lets the last turn go on, in the form of
// foldIdentity.
var goOnWords = []string{"continue", "go on", "keep going", "go ahead", "resume", "finish it", "ok do it", "vas y", "reprends", "poursuis", "fais le"}

// goOnFillers can follow them. Any other word names something to do, as in
// "continue the report about cats", and that is a request of its own.
var goOnFillers = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`and the it this that then do with from where there here you we i were was are left off stopped
		work working task job now again on please pls plz sorry ok okay yes thanks thank
		et le la l les ca cela ce que avec de du d ou tu t vous on en y es as etes avez etais etait arrete arretes arretee
		continue reprends poursuis travail tache maintenant encore s il te plait stp svp desole desolee pardon oui merci`) {
		goOnFillers[w] = true
	}
}

// IsContinue reports a short message that only says to go on: at most six words,
// in English or French. Case, accents and punctuation do not matter.
func IsContinue(s string) bool {
	s = quote.Without(s)
	lower := strings.ToLower(strings.TrimSpace(s))
	if len(strings.Fields(s)) > 6 || strings.HasPrefix(lower, "résum") {
		return false // "résume" asks for a summary
	}
	folded := foldIdentity(s)
	for _, start := range goOnWords {
		rest, ok := strings.CutPrefix(folded+" ", start+" ")
		if ok && !slices.ContainsFunc(strings.Fields(rest), func(w string) bool { return !goOnFillers[w] }) {
			return true
		}
	}
	return false
}

// incompleteTurn reports an exit code after which there is something to go on
// with. A stop (130) and work that was not kept (6) count too.
func incompleteTurn(code int) bool {
	switch code {
	case 1, 3, 4, 5, 6, ExitDoneWithWarnings, 130:
		return true
	}
	return false
}

// storedContinue is the decision for a message that says to go on when this
// runner does not know the turn before, as on the web page: the intent of the
// session's last turn, when that turn did not finish. current says that the
// message itself is stored already.
func storedContinue(ctx context.Context, mem *memory.Guard, sessionID string, current bool) (intent.Decision, bool) {
	none := intent.Decision{}
	last, did, ok := lastFlow(ctx, mem, sessionID, current)
	if !ok {
		return none, false
	}
	if last == nil || last.Intent == "" && last.Flow == "" {
		// A lookup has a row only when it asked something, and a turn whose
		// process died has none.
		sess, err := mem.Service().SessionByID(ctx, sessionID)
		return intent.Decision{Intent: did, Reason: "continue"}, did != "" && err == nil && sess.Status != "finished"
	}
	dec := intent.Decision{Intent: last.Intent, Task: last.Task, Effort: last.Effort, Reason: "continue"}
	if dec.Intent == "" { // a row of an older version
		dec.Intent = intent.Act
		last.Done = last.Outcome == "finished" || last.Outcome == "kept" || last.Outcome == "no changes"
	}
	return dec, !last.Done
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
	if (intent.IsPromiseContinue(text) || IsContinue(text)) && r.lastPromise && r.lastUser != "" && r.lastEscalate != "" {
		return intent.Decision{
			Intent: r.lastEscalate, Language: r.lastLang, Reason: "continue-promise",
			Effort: intent.EffortHigh, Task: r.lastTask,
		}, true
	}
	if IsContinue(text) && r.answerCut && r.lastIntent == intent.Answer {
		return intent.Decision{
			Intent: intent.Answer, Language: r.lastLang, Reason: "continue-cut",
			Effort: r.lastEffort, Task: r.lastTask, ContinuesSession: 1,
		}, true
	}
	if !IsContinue(text) || !incompleteTurn(r.lastCode) || r.lastIntent == "" {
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

// lastFlow reads how the last turn of a session went: its flow row, or nil, and
// for a turn without one what its steps say. current says that the message of the
// new turn is stored already.
func lastFlow(ctx context.Context, mem *memory.Guard, sessionID string, current bool) (last *flowRow, did intent.Intent, ok bool) {
	svc := mem.Service()
	if svc == nil || sessionID == "" {
		return nil, "", false
	}
	msgs, err := svc.LoadMessages(ctx, sessionID)
	if err != nil {
		return nil, "", false
	}
	acts, err := svc.ListActions(ctx, sessionID)
	if err != nil {
		return nil, "", false
	}
	if n := len(msgs); current && n > 0 && msgs[n-1].Role == "user" {
		msgs = msgs[:n-1]
	}
	from := 0
	for _, m := range msgs {
		if m.Role == "user" {
			from = m.Seq
		}
	}
	for _, a := range acts {
		var row flowRow
		switch {
		case from == 0 || a.Seq <= from || a.Tool == store.ChoiceTool || a.Tool == store.QuestionTool || a.Tool == store.SharedTool || a.Tool == store.KnownTool:
		case a.Tool == store.FlowTool:
			// Work that was brought back has a second row, and that one counts.
			if json.Unmarshal(a.Args, &row) == nil {
				last = &row
			}
		case a.Kind == tools.Mutating.String():
			did = intent.Act
		case did == "":
			did = intent.Lookup
		}
	}
	return last, did, true
}
