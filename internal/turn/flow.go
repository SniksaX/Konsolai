package turn

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/intent"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/repo"
	"github.com/SniksaX/Konsolai/internal/staging"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// The working time of one round of a try-first turn. The user's own time does
// not count, and neither does the last check, which has its own limit.
var (
	buildWorkLimit = 20 * time.Minute
	actWorkLimit   = 5 * time.Minute
	checkLimit     = 10 * time.Minute
)

// tryFirst decides whether this turn works in the sandbox before the user
// agrees. why says what forces a plan although the setting is on, or is "". The
// sandbox itself is checked when it opens.
func (r *Runner) tryFirst(req Request, dec *intent.Decision, conf agent.Confirmer) (on bool, why string) {
	if !r.Profile.TryFirst() || dec.Intent != intent.Act && dec.Intent != intent.Build {
		return false, ""
	}
	switch {
	case r.Sandbox == nil || r.Profile.SandboxOff():
		return false, "the sandbox is off"
	case dec.Task == intent.TaskDocs:
		return false, "documents are written with a plan"
	case r.Profile.Agent.Approve == "in_plan":
		return false, "approve is in_plan"
	case req.Yes && !req.Attended:
		return false, "--yes agrees to a plan, not to changes nobody has seen"
	case !agent.CanAsk(conf):
		return false, "nobody can answer at the end"
	}
	return true, ""
}

// sayPlanFirst reports whether the reason for a plan is worth a line. The
// default flow says nothing where it never applies: without a sandbox, and
// where nobody can answer.
func (r *Runner) sayPlanFirst(req Request, conf agent.Confirmer, box *staging.Box) bool {
	return r.Profile.FlowSet() || !box.Off() && (!req.Yes || req.Attended) && agent.CanAsk(conf)
}

// tryFirstConfig turns the configuration of a plan-first turn into the one of a
// try-first turn.
func tryFirstConfig(cfg *agent.Config, git bool) {
	cfg.TryFirst, cfg.Git = true, git
	cfg.RequirePlan, cfg.ResumePlan = false, false
	cfg.PlanFiles, cfg.PlanCmds, cfg.PlanText = nil, nil, ""
	cfg.Tools = cfg.Tools.Without("propose_plan").Without("export_doc")
	cfg.Prompt = agent.TryFirstPrompt(cfg.Prompt)
	cfg.ExploreNote = agent.TryFirstExploreNote
	cfg.WorkLimit, cfg.CheckLimit = buildWorkLimit, checkLimit
	if cfg.Intent == string(intent.Act) {
		// Trying, reading the error and trying again needs more steps than
		// carrying out a plan.
		cfg.WorkLimit = actWorkLimit
		cfg.MaxSteps *= 2
	}
}

// planBefore is what a message that says to go on takes over of the turn before,
// see agent.StoppedPlan and agent.AgreedPlan.
type planBefore struct {
	stopped string
	agreed  bool
}

// autoConfig lets a try-first turn show a plan before its first change. A build
// in a folder without source files starts with it, unless the user said yes to
// the plan of the turn that goes on.
func autoConfig(ctx context.Context, cfg *agent.Config, root string, before planBefore) {
	cfg.Auto, cfg.PlanAgain = true, before.stopped
	cfg.Prompt = agent.AutoPrompt(cfg.Prompt)
	if cfg.Intent == string(intent.Build) && !before.agreed {
		files, err := repo.Files(ctx, root)
		cfg.NewProject = err == nil && !repo.HasSource(files)
	}
}

func isGit(root string) bool {
	_, err := os.Stat(filepath.Join(root, ".git"))
	return err == nil
}

// flowRow is what storedContinue reads of the row that recordFlow stores.
type flowRow struct {
	Flow    string        `json:"flow"`
	Outcome string        `json:"outcome"`
	Intent  intent.Intent `json:"intent"`
	Task    intent.Task   `json:"task"`
	Effort  intent.Effort `json:"effort"`
	// Done says that the turn came to its normal end.
	Done bool `json:"done"`
	// Waits is a turn that only answers, because its message wants a yes first.
	Waits bool `json:"waits"`
}

// agreedNote goes with the message that says yes to what the turn before
// proposed.
const agreedNote = "The user read what you proposed in your last answer and says yes to it, with what this message adds. Do the whole work now."

// waitConfig turns the configuration of a turn into the one of a turn that only
// answers, because the message wants a yes before any change.
func waitConfig(cfg *agent.Config, lang string) {
	cfg.Waits = true
	cfg.Tools, cfg.AllTools = cfg.Tools.Without("run_shell"), nil
	cfg.Prompt = agent.WaitPrompt + "\n" + lang
	cfg.Task = string(intent.TaskOther)
}

// waitsAgain reports whether the turn that goes on had to wait for a yes. The
// messages that only said to go on do not count.
func waitsAgain(history []llm.Message) bool {
	for i := len(history) - 1; i >= 0; i-- {
		if m := history[i]; m.Role == llm.RoleUser && !IsContinue(m.Content) {
			return intent.AsksToWait(m.Content)
		}
	}
	return false
}

// agreed is the decision for a message that says yes to a turn that waited for
// it: that of the waiting turn. Its proposal needs no second question.
func (r *Runner) agreed(ctx context.Context, mem *memory.Guard, sessionID string, req Request) (intent.Decision, bool) {
	if req.Intent != "" || !intent.IsYes(req.Text) && !IsContinue(req.Text) {
		return intent.Decision{}, false
	}
	dec, ok := intent.Decision{}, false
	if r.waited != nil {
		dec, ok = *r.waited, true
	} else if r.lastIntent == "" {
		if row, _, found := lastFlow(ctx, mem, sessionID, req.ReuseUserMessage); found && row != nil && row.Waits && row.Done {
			dec, ok = intent.Decision{Intent: row.Intent, Task: row.Task, Effort: row.Effort}, true
		}
	}
	dec.Reason = "agreed"
	return dec, ok
}

// recordFlow stores how an act or build turn went, so that the two flows can be
// compared: the questions, the time and what became of the changes. Another turn
// gets a row without a flow when it asked the user, for the time that took. The
// row starts when the turn ends, so that the page knows both.
func recordFlow(ctx context.Context, cfg agent.Config, dec intent.Decision, runErr error) {
	if cfg.Recorder == nil || cfg.Stats == nil {
		return
	}
	st := cfg.Stats
	row := map[string]any{
		"steps": st.Steps, "questions": st.Questions,
		"work_ms": (st.ModelTime + st.ToolTime).Milliseconds(), "answer_ms": st.AnswerTime.Milliseconds(),
		"intent": dec.Intent, "task": dec.Task, "effort": dec.Effort, "done": runErr == nil,
	}
	if cfg.Waits {
		row["waits"] = true
	} else if cfg.Intent == string(intent.Act) || cfg.Intent == string(intent.Build) {
		row["flow"] = "plan_first"
	} else if st.AnswerTime.Milliseconds() == 0 {
		return
	}
	outcome, decision := "finished", "auto"
	if runErr != nil {
		outcome = "not finished"
	}
	if cfg.TryFirst {
		row["flow"], row["check"], row["kept"] = "try_first", st.Check, st.Kept
		if cfg.Auto {
			row["flow"] = "auto"
		}
		if st.Looks > 0 {
			row["looks"], row["look_ms"] = st.Looks, st.LookTime.Milliseconds()
		}
		if st.Plans > 0 {
			row["plans"], row["plan"] = st.Plans, st.Plan
		}
		if outcome = st.Outcome; outcome == "kept" {
			decision = "approved"
		} else if outcome == "dropped" {
			decision = "rejected"
		}
	}
	if cfg.Reopen {
		row["brought_back"] = true // the time since the turn before is not work
	}
	if start := startOf(cfg, runErr); start != nil {
		row["start"] = start
	}
	row["outcome"] = outcome
	args, _ := json.Marshal(row)
	_ = cfg.Recorder.Action(context.WithoutCancel(ctx), agent.ActionRecord{
		Tool: store.FlowTool, Args: args, Kind: tools.ReadOnly, Decision: decision, Meta: outcome,
		Duration: st.ModelTime + st.ToolTime, StartedAt: time.Now(),
	})
}

// limitCode is the exit code of a turn that a limit of the try-first flow
// ended, or 0.
func limitCode(err error) int {
	switch {
	case errors.Is(err, agent.ErrWorkTime):
		return 4
	case errors.Is(err, agent.ErrSameFailure), errors.Is(err, agent.ErrSandboxLost):
		return 5
	}
	return 0
}
