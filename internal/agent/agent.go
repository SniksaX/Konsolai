package agent

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SniksaX/Konsolai/internal/apps"
	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/sandbox"
	"github.com/SniksaX/Konsolai/internal/staging"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/tools"
)

type Recorder interface {
	Message(ctx context.Context, m llm.Message) error
	Action(ctx context.Context, a ActionRecord) error
	FileChange(ctx context.Context, c tools.FileChange) error
}

type ActionRecord struct {
	Seq          int
	Tool         string
	Args         json.RawMessage
	Kind         tools.ActionKind
	Decision     string
	RejectReason string
	IsError      bool
	Meta         string
	Duration     time.Duration
	StartedAt    time.Time
	ToolCallID   string
	ExitCode     *int
	Output       string
	// Place is where a shell command ran, as in event.ToolFinished.
	Place string
}

type NopRecorder struct{}

func (NopRecorder) Message(context.Context, llm.Message) error         { return nil }
func (NopRecorder) Action(context.Context, ActionRecord) error         { return nil }
func (NopRecorder) FileChange(context.Context, tools.FileChange) error { return nil }

type Confirmer interface {
	Confirm(summary, preview string) (interaction.Decision, string, error)
	ConfirmForced(summary, preview string) (interaction.Decision, string, error)
}

// planConfirmer is the optional plan-approval question. A frontend that does
// not implement it falls back to the generic Confirm, which keeps the terminal
// prompt bytes unchanged.
type planConfirmer interface {
	ConfirmPlan(summary, preview string) (interaction.Decision, string, error)
}

// sensitiveConfirmer is the optional never-auto-approvable question. The core
// never sends the code-running write through plain Confirm: a frontend that
// does not implement ConfirmSensitive gets ConfirmForced, which ignores an
// earlier approve-all decision.
type sensitiveConfirmer interface {
	ConfirmSensitive(summary, preview string) (interaction.Decision, string, error)
}

// confirmSensitive asks the separate code-running question. It prefers the
// never-auto-approvable method and otherwise uses the forced prompt; plain
// Confirm (which can auto-answer after approve-all) is never used here.
func confirmSensitive(conf Confirmer, summary, preview string) (interaction.Decision, string, error) {
	if c, ok := conf.(sensitiveConfirmer); ok {
		return c.ConfirmSensitive(summary, preview)
	}
	return conf.ConfirmForced(summary, preview)
}

// runWrittenConfirmer is the optional never-auto-approvable run question.
type runWrittenConfirmer interface {
	ConfirmRunWritten(summary, preview string) (interaction.Decision, string, error)
}

func confirmRunWritten(conf Confirmer, summary, preview string) (interaction.Decision, error) {
	if c, ok := conf.(runWrittenConfirmer); ok {
		d, _, err := c.ConfirmRunWritten(summary, preview)
		return d, err
	}
	return interaction.Reject, nil
}

func confirmWrittenRun(cfg Config, target, command string) (interaction.Decision, error) {
	if cfg.AutoApprove {
		return interaction.Reject, nil
	}
	return confirmRunWritten(cfg.Confirmer, "this runs a file written earlier in this turn: "+target, command)
}

func recordWrittenFile(guard *safety.Guard, state *runState, display string) {
	if guard == nil || state == nil || state.written == nil {
		return
	}
	display = strings.TrimSpace(display)
	if display == "" {
		return
	}
	abs, err := guard.ResolvePath(display)
	if err != nil {
		return
	}
	state.written[abs] = display
}

func actionCwd(action tools.Action, guard *safety.Guard) string {
	if c, ok := action.(interface{ EffectiveCwd() string }); ok {
		if cwd := strings.TrimSpace(c.EffectiveCwd()); cwd != "" {
			return cwd
		}
	}
	if guard != nil {
		return guard.Base()
	}
	return ""
}

var (
	shellRedirectWrite = regexp.MustCompile(`(?:^|[^>])>>?\s*("[^"]*"|'[^']*'|[^\s;&|<>]+)`)
	shellTeeWrite      = regexp.MustCompile(`(?:^|[;&|]\s*)tee\s+(?:-a\s+)?("[^"]*"|'[^']*'|[^\s;&|<>]+)`)
	shellSedWrite      = regexp.MustCompile(`(?:^|[;&|]\s*)sed\s+-i[^\s]*\s+(?:[^;&|]*?\s+)?("[^"]*"|'[^']*'|[^\s;&|]+)`)
	shellSegments      = regexp.MustCompile(`[;&|]+`)
)

// shellWrittenTargets lists the files one successful shell command creates or
// modifies: redirects, tee, sed -i, and cp/mv/ln/install/truncate destinations.
func shellWrittenTargets(command string) []string {
	var out []string
	add := func(tok string) {
		tok = strings.Trim(strings.TrimSpace(tok), "\"'")
		if tok == "" || strings.HasPrefix(tok, "-") || strings.HasPrefix(tok, "$") || strings.HasPrefix(tok, "/dev/") || tok == "&1" || tok == "&2" {
			return
		}
		out = append(out, tok)
	}
	for _, re := range []*regexp.Regexp{shellRedirectWrite, shellTeeWrite, shellSedWrite} {
		for _, m := range re.FindAllStringSubmatch(command, -1) {
			add(m[1])
		}
	}
	for _, seg := range shellSegments.Split(command, -1) {
		fields := strings.Fields(seg)
		if len(fields) < 3 {
			continue
		}
		switch strings.ToLower(fields[0]) {
		case "cp", "mv", "ln", "install", "truncate":
			add(fields[len(fields)-1])
		}
	}
	return out
}

// recordShellWrites remembers files a successful shell line wrote, resolved
// against the command's effective cwd and symlinks.
func recordShellWrites(guard *safety.Guard, state *runState, command, cwd string) {
	if guard == nil || state == nil || state.written == nil {
		return
	}
	if cwd == "" {
		cwd = guard.Base()
	}
	for _, target := range shellWrittenTargets(command) {
		abs := filepath.FromSlash(target)
		if !filepath.IsAbs(abs) {
			abs = filepath.Join(cwd, abs)
		}
		abs = safety.ResolvePhysical(abs)
		if abs == "" || !guard.InsideAllowed(abs) {
			continue
		}
		if _, seen := state.written[abs]; !seen {
			state.written[abs] = target
		}
	}
}

func writtenRunTarget(guard *safety.Guard, written map[string]string, command, cwd string) (string, bool) {
	if guard == nil || len(written) == 0 || strings.TrimSpace(command) == "" {
		return "", false
	}
	base := strings.TrimSpace(cwd)
	if base == "" {
		base = guard.Base()
	}
	resolve := func(p string) (string, bool) {
		p = strings.Trim(p, "\"'")
		if p == "" || strings.HasPrefix(p, "-") || strings.HasPrefix(p, "$") {
			return "", false
		}
		if !filepath.IsAbs(p) {
			p = filepath.Join(base, filepath.FromSlash(p))
		}
		abs := safety.ResolvePhysical(p)
		display, ok := written[abs]
		return display, ok
	}
	for _, seg := range safety.SplitPlanCommand(command) {
		fields := strings.Fields(seg)
		if len(fields) == 0 {
			continue
		}
		bin := strings.ToLower(filepath.Base(fields[0]))
		switch bin {
		case "bash", "sh", "python", "python3", "node":
			for i := 1; i < len(fields); i++ {
				if strings.HasPrefix(fields[i], "-") {
					continue
				}
				if display, ok := resolve(fields[i]); ok {
					return display, true
				}
				break
			}
		case "make":
			makefile := "Makefile"
			for i := 1; i < len(fields); i++ {
				if i+1 < len(fields) && (fields[i] == "-f" || fields[i] == "--file") {
					makefile = fields[i+1]
					break
				}
				if strings.HasPrefix(fields[i], "-f") && len(fields[i]) > 2 {
					makefile = fields[i][2:]
					break
				}
			}
			if display, ok := resolve(makefile); ok {
				return display, true
			}
		case "npm", "npm.cmd":
			if display, ok := resolve("package.json"); ok {
				return display, true
			}
		default:
			if strings.Contains(fields[0], "/") || strings.HasPrefix(fields[0], ".") {
				if display, ok := resolve(fields[0]); ok {
					return display, true
				}
			}
		}
	}
	return "", false
}

type Config struct {
	Client         *llm.Client
	Tools          *tools.Registry
	Confirmer      Confirmer
	Out            io.Writer
	MaxSteps       int
	ThinkingPolicy ThinkingPolicy
	// Stop is asked before each step. When it says yes, the run ends as at the
	// step limit: one last call without tools writes the summary.
	Stop        func() bool
	RequirePlan bool
	// Clarify offers ask_clarification before the plan is proposed: the main
	// agent of an act or build turn only, never a scout or a sub-agent.
	Clarify bool
	// Waits is a turn whose message wants a yes before anything changes: it has
	// no tool that changes something, and it ends with the answer.
	Waits       bool
	Prompt      string
	Temperature float64
	Recorder    Recorder
	History     []llm.Message
	// PendingMessages returns user messages queued while the run is going (the
	// agent chat's follow-ups). The loop delivers them at the next step
	// boundary, before the model call; nil ignores the queue.
	PendingMessages func() []string
	// PendingPictures returns what a tool wants to show the model, see PagePictures. Those
	// of an earlier look go then. nil has none. The transcript does not get them.
	PendingPictures func() []llm.Message
	// StepHandoff returns one bounded system note about finished background
	// agent tasks; the loop appends it at the next step boundary. nil keeps no
	// note (agents disabled).
	StepHandoff func() string
	// ShowNow says what is ready to be kept before the turn is over, in one sentence, or "".
	// Only a try-first turn asks it, before each step.
	ShowNow func() string
	// KeptPart runs when the user kept such a part. nil does nothing.
	KeptPart func(context.Context) error
	// StoredTask is what the transcript records as the user message. Empty means
	// task itself; a frontend that adds model-only context sets it so the stored
	// message stays exactly what the user typed.
	StoredTask    string
	AutoApprove   bool
	Approve       string
	TopP          float64
	ExploreBudget int
	ExploreNote   string
	Trace         bool
	SessionID     string
	Intent        string
	Task          string
	RouterTime    time.Duration
	Err           io.Writer
	Stats         *Stats
	Plain         bool
	HideStats     bool
	OnShell       func(output string)
	Guard         *safety.Guard
	// Pictures belong to the message that starts the turn.
	Pictures []llm.Picture
	// Pick is the block of the picked element that ends this message. It is text
	// of the app, so nothing here decides by it.
	Pick string
	// Box is the turn's sandbox, the one run_shell uses. nil means commands run
	// on the host.
	Box *staging.Box
	// Plan finds out whether an approved plan changed anything, or is nil.
	Plan *PlanWatch
	// TryFirst lets the model work in the sandbox without a plan. The user
	// decides at the end, see review.
	TryFirst bool
	// Auto lets the model of a try-first turn show a plan before its first
	// change. NewProject makes that its first call. PlanAgain holds the arguments
	// of a plan that the user is asked about at once, see StoppedPlan.
	Auto, NewProject bool
	PlanAgain        string
	// Part says that the work is one part of a larger one: Run ends without the
	// question about the changes, and the caller takes them from the Box.
	Part bool
	// WorkLimit ends a round of a try-first turn after this much time of the
	// model and the tools.
	WorkLimit time.Duration
	// CheckLimit is how long the last check of a try-first turn may run.
	CheckLimit time.Duration
	// AfterStop gives a try-first turn that the user stopped a new context, so
	// that he is still asked about the work. atQuestion says that the question
	// about all changes was open. nil or false ends the turn without a question.
	AfterStop func(atQuestion bool) (context.Context, bool)
	// BringIn takes the project's version of files that changed there meanwhile into
	// the Box, together with the changes of the turn. note tells the model about it.
	// It returns the files that it leaves alone: there the project's version counts,
	// and the model makes its changes again, as without BringIn.
	BringIn func(ctx context.Context, files []string) (note string, rest []string, err error)
	// Hold takes over work that the user did not keep, so that it can come back.
	// The caller then leaves the Box open.
	Hold func(*Held)
	// Held is such work. The turn goes on with it, in the Box it was made in.
	// Reopen first asks the question about it again, without the model.
	Held   *Held
	Reopen bool
	// Git says that the project is a git repository, and CanUndo that /undo can take
	// the kept changes back.
	Git, CanUndo bool
	// Look lets a try-first turn look at the page that it changed, or is nil.
	Look *LookOptions
	// Unfinished says that others still work on this turn: an app then waits for
	// their changes too, and an answer without finish is asked about once. nil means
	// nobody.
	Unfinished func() bool
	// Apps keeps the apps that start_app starts. nil starts none.
	Apps *apps.Manager

	asked *asked
	// Yes is the --yes flag alone: AutoApprove is also set by the all_safe
	// approval mode, where a user is there to answer.
	Yes               bool
	ResumePlan        bool
	PlanFiles         []string
	PlanCmds          []string
	PlanText          string
	NamedRoots        []string
	TokenCap          int
	ThinkingMaxTokens int
	PlanThink         string
	ElideTrigger      float64
	ElideTarget       float64
	IdenticalRejects  int
	Pricing           Pricing
	Serving           Model
	// ToolChoiceMode is named, required or auto for a forced tool. Empty is
	// named, the local-server default.
	ToolChoiceMode string
	// AnswerPanel frames the final answer on a TTY; JSONMaxLines caps JSON.
	AnswerPanel  bool
	JSONMaxLines int
	// Sink is the typed frontend stream. Nil keeps the legacy writer path.
	Sink event.Sink
	// CallTrace observes each completed model call (F9 deeper trajectory). A nil
	// callback records nothing and never changes the call.
	CallTrace func(llm.CallTrace)
	// OnToolsOffered sees the tool specs of each model request just before it
	// is sent (the pre-plan subset, a forced single tool, the full set after
	// approval). A nil callback changes nothing.
	OnToolsOffered func([]llm.ToolSpec)
	// AllTools are the tools of all modes, for a lookup. A call of one that
	// writes is then an attempt like a mutating command, and nothing of it runs.
	AllTools *tools.Registry
	// Now is the injectable clock of the live-visibility coalescers; nil means
	// time.Now. Tests advance it instead of sleeping.
	Now func() time.Time
}

// Pricing is the serving model's location and its prices per million tokens.
// A local model or two unset prices keep the turn's cost line off.
type Pricing = event.Pricing

type Stats struct {
	Steps            int
	ModelTime        time.Duration
	ToolTime         time.Duration
	PromptTokens     int
	LastPromptTokens int
	CachedTokens     int
	CompletionTokens int
	ReasoningTokens  int
	RouterTime       time.Duration
	Rejects          int
	OutsidePlan      int
	MCPCalls         int
	MaxStep          time.Duration
	Pricing          Pricing
	Serving          Model
	// Questions counts what the user was asked, and AnswerTime is how long the
	// answers took.
	Questions  int
	AnswerTime time.Duration
	// Outcome says what became of the changes of a try-first turn, Kept how many
	// files reached the project, and Check how the last check ended.
	Outcome string
	Kept    int
	Check   string
	// Looks counts how often Konsolai looked at the page, and LookTime is how long
	// that took.
	Looks    int
	LookTime time.Duration
	// Plans counts the plans that an Auto turn showed, and Plan is the last
	// answer: approved, changed or stopped.
	Plans int
	Plan  string
	// LastCheck is the turn's last command that checked something (see
	// safety.ReadCheck), or nil when nothing did since the last change. lastRun is
	// one that counts only when finish names it.
	LastCheck, lastRun *CheckRun
	// Start is how the user can start the app of this turn, or nil.
	Start *tools.StartCommand
}

// CheckRun is one run_shell command of the turn and its exit code.
type CheckRun struct {
	Cmd      string
	ExitCode int
	Step     int
	// NoTests says that it executed no test, so it proves nothing.
	NoTests bool
}

// Passed reports a check that proves something. No check is none.
func (c *CheckRun) Passed() bool { return c != nil && c.ExitCode == 0 && !c.NoTests }

// noteCheck keeps the last check of the work in LastCheck.
func (s *Stats) noteCheck(cmd string, kind tools.ActionKind, r tools.Result, oldCode bool) {
	// One whose output was cut before any test showed can have run none.
	c := safety.ReadCheck(cmd)
	ran := &CheckRun{Cmd: cmd, ExitCode: *r.ExitCode, Step: s.Steps, NoTests: r.NoTests || c.Lists}
	switch counts := c.Runs && c.Shown && !oldCode && !(r.Cut && *r.ExitCode == 0); {
	case counts && c.Known:
		s.LastCheck, s.lastRun = ran, nil
	case kind != tools.ReadOnly:
		s.LastCheck, s.lastRun = nil, nil // it may have changed what was checked
		if counts && !c.Inline {
			s.lastRun = ran
		}
	}
}

// named takes the last command as the check when finish names it.
func (s *Stats) named(check string) {
	if s.lastRun != nil && foldSpace(s.lastRun.Cmd) == foldSpace(check) {
		s.LastCheck, s.lastRun = s.lastRun, nil
	}
}

func (s *Stats) noteModel(d time.Duration) {
	s.ModelTime += d
	if d > s.MaxStep {
		s.MaxStep = d
	}
}

var (
	ErrAborted         = errors.New("agent: aborted")
	ErrMaxSteps        = errors.New("agent: max steps exceeded")
	ErrNoAnswer        = errors.New("agent: no answer")
	ErrNoPlan          = errors.New("agent: the model did not call propose_plan after the nudge")
	ErrRejected        = errors.New("agent: it goes round in circles")
	ErrRefused         = errors.New("agent: the action was refused")
	ErrContextOverflow = errors.New("konsolai: the conversation no longer fits the model's context; start a new session with `new`.")
)

const (
	elidedPrefix      = "[tool output elided:"
	elidedReadPrefix  = "[elided] "
	contextSafety     = 1024
	contextTrigger    = 0.60
	contextTarget     = 0.40
	minOutputTokens   = 2048
	protectLastMsgs   = 6
	elideSummaryMax   = 80
	elideOutlineCap   = 1536
	postPlanNoteAt    = 4
	postPlanForceAt   = 6
	postPlanDocsAt    = 3
	docsExportNoteAt  = 2
	docsExportForceAt = 3
)

// runState holds the flags, counters and slices that the steps of one Run
// share. Run keeps the control flow; the struct only gives the state a name.
type runState struct {
	// searchOff says that the user refused web search, so it is not offered.
	searchOff bool
	// clarified is set once ask_clarification asked its one question;
	// clarifyClosed once a plan was proposed or a mutating call ran (the tool is offered no more).
	clarified        bool
	clarifyClosed    bool
	written          map[string]string
	refused          bool
	checkNoted       bool
	seenFail         map[string]struct{}
	seenRead         map[string]struct{}
	prepRejectKey    string
	prepRejects      int
	userRejectKey    string
	userRejects      int
	readSpans        []readSpan
	planApproved     bool
	planApprovedHere bool
	planFiles        []string
	planTools        []string
	planCmds         []string
	planText         string
	// planSteps are the steps of the plan approved in this turn (v0.8.3); a
	// step's id is its 1-based index.
	planSteps []string
	// planStatus is each reported step's last status, by step id.
	planStatus        map[int]string
	explore           int
	noteSent          bool
	forcePropose      bool
	planNudged        bool
	changeNudged      bool
	sawGateReject     bool
	readonlyAfterNote int
	sourceReads       int
	toolsGone         bool
	goneNoteAdded     bool
	wroteFile         bool
	verified          []VerifiedCall
	exportedDoc       bool
	docsNudged        bool
	docsWriteNoted    bool
	docsExportNoted   bool
	docsExportWait    int
	postPlanReads     int
	forceMutating     bool
	forceExport       bool
	shellFail         bool
	serviceHintAsked  bool
	planRejected      bool
	approvedAll       bool
	printedBlock      bool
	consecFail        int
	skipSummary       bool
	markupNudged      bool
	stall             int
	seenResult        map[string]struct{}
	// shellOK has the run_shell commands that ended with exit 0 in this turn
	// (whitespace normalized, with their cwd); a file change clears it.
	shellOK map[string]okRun
	// did is what the turn did so far, for the summary of a long turn.
	did journal
	// stuckOn says to the model what it repeated when the round ended in a
	// circle. closed says that the turn already ended with an answer.
	stuckOn string
	closed  bool
	// kept maps files that commands changed in the project to their names.
	kept map[string]string
	// The rest is for a try-first turn. runs are its commands, and check is the
	// one that finish named. acted is set once something may have changed.
	runs  []commandRun
	check string
	acted bool
	// openNudged says that the model heard once that others still work.
	openNudged bool
	// failedRuns are the commands that failed at least once in this turn, by
	// proofKey.
	failedRuns map[string]bool
	// before is the state of the waiting files before the last command with
	// network.
	before string
	// fails counts equal failures of the same command.
	fails map[string]int
	// built is the last build that passed, or nil. See Config.builtNow.
	built *build
	// failedWith has every failure that the model saw, see newFailure.
	failedWith map[string]bool
	// work is the time of the model and the tools in this round.
	work time.Duration
	// plans counts the plans of an Auto turn, and planCalls the requests that
	// offered nothing else. planClosed ends them for this turn.
	plans, planCalls int
	planClosed       bool
	// start is the start command that finish named. appArgs holds the arguments of
	// a start_app call that waits for the changes, and appRefused a no to one.
	start      *tools.StartCommand
	appArgs    string
	appRefused bool
	// look is the page that finish named, and answer the last final answer.
	// afterLook is the state of the sandbox when the model got a look, or "" in
	// any other round.
	look              *tools.LookAt
	answer, afterLook string
}

// toolChoiceFor is the tool_choice value for a forced tool call. Auto mode
// omits the field and relies on the prompt plus the plan nudge; required asks
// for any tool; named asks for one function.
func (cfg Config) toolChoiceFor(name string) string {
	switch strings.ToLower(strings.TrimSpace(cfg.ToolChoiceMode)) {
	case "auto":
		return "auto"
	case "required":
		return "required"
	}
	if name == "" {
		return "required"
	}
	return name
}

// planNudgeNeeded reports whether a forced plan has to be enforced by a
// nudge: auto and required modes cannot name the tool, and a client that
// rejected tool_choice has been downgraded to auto.
func (cfg Config) planNudgeNeeded() bool {
	switch strings.ToLower(strings.TrimSpace(cfg.ToolChoiceMode)) {
	case "auto", "required":
		return true
	}
	return cfg.Client != nil && cfg.Client.ForcedToolChoiceDisabled()
}

func newRunState(cfg Config) *runState {
	return &runState{
		written:      make(map[string]string),
		kept:         make(map[string]string),
		seenFail:     make(map[string]struct{}),
		shellOK:      make(map[string]okRun),
		seenRead:     make(map[string]struct{}),
		planApproved: cfg.ResumePlan,
		planFiles:    cfg.PlanFiles,
		planCmds:     cfg.PlanCmds,
		planText:     cfg.PlanText,
	}
}

// endStats reports the stats of the whole turn once.
func (cfg Config) endStats(c *carry) {
	if c.state == nil {
		return
	}
	c.st.Questions, c.st.AnswerTime = cfg.asked.n, cfg.asked.took
	c.st.Start = cfg.offeredStart(c.state.start)
	if cfg.Stats != nil {
		*cfg.Stats = c.st
	}
	intent := cfg.Intent
	if intent == "" {
		intent = "act"
	}
	showSummary := !c.state.skipSummary && !cfg.HideStats && (cfg.Intent != "" || cfg.Err != nil) && !(cfg.Reopen && c.st.Steps == 0)
	if cfg.Sink != nil && (cfg.Trace || showSummary) {
		cfg.Sink.Emit(event.StatsReady{Stats: EventStats(c.st, intent)})
	}
}

// steps runs one round of a turn: until the model finishes or a limit ends it.
func (cfg Config) steps(ctx context.Context, systemContext string, c *carry) error {
	task := c.task
	prompt := cfg.Prompt
	if prompt == "" {
		prompt = ActPrompt
	}
	temp := cfg.Temperature
	if temp == 0 {
		temp = 0.2
	}
	rec := cfg.Recorder
	if rec == nil {
		rec = NopRecorder{}
	}
	if _, err := cfg.Client.ResolveModel(ctx); err != nil {
		return err
	}
	msgs, userIdx := c.msgs, c.userIdx
	if c.state == nil {
		msgs = []llm.Message{
			{Role: llm.RoleSystem, Content: WithPickRule(WithPictureRule(prompt, cfg.Pictures, cfg.History), cfg.Pick, cfg.History) + "\n\n" + systemContext},
		}
		msgs = append(msgs, cfg.History...)
		userMsg := llm.Message{Role: llm.RoleUser, Content: task + cfg.Pick, Pictures: cfg.Pictures}
		msgs = append(msgs, userMsg)
		userIdx = len(msgs) - 1
		storedUser := userMsg
		if strings.TrimSpace(cfg.StoredTask) != "" {
			storedUser.Content = cfg.StoredTask + cfg.Pick
		}
		_ = rec.Message(ctx, storedUser)
	}
	// If the step ends early (interrupt, abort, rejected, final call), the last
	// assistant tool_calls message may not have all its replies. Record them so
	// the stored history stays valid for a resume. The closure reads the final
	// msgs value, which grows as the loop appends.
	defer func() {
		RecordMissingToolReplies(ctx, rec, msgs)
		c.msgs, c.userIdx, c.tools = append(msgs, llm.MissingToolReplies(msgs)...), userIdx, cfg.Tools
	}()
	if c.tools != nil {
		cfg.Tools = c.tools // with what this turn discovered
	}
	specs := cfg.Tools.Specs()
	state := c.state
	if state == nil {
		state = newRunState(cfg)
		c.state = state
		c.st = Stats{Pricing: cfg.Pricing, Serving: cfg.Serving, RouterTime: cfg.RouterTime}
	} else {
		state.nextRound()
	}
	if state.planApproved && cfg.Guard != nil {
		cfg.Guard.AllowPlanFiles(state.planFiles)
	}
	if state.planApproved {
		cfg.Box.SetPlan(state.planFiles)
	}
	st := &c.st
	rec = noting{Recorder: rec, j: &state.did, st: st}

	if cfg.PlanAgain != "" && state.plans == 0 && cfg.showPlanOffered(state) {
		var err error
		if msgs, err = cfg.planAgain(ctx, state, st, rec, msgs); err != nil {
			return err
		}
	}

	for step := 0; step < analysisLimit(cfg, state.sourceReads); step++ {
		if cfg.TryFirst && cfg.WorkLimit > 0 && state.work >= cfg.WorkLimit {
			return ErrWorkTime
		}
		if cfg.Stop != nil && cfg.Stop() {
			break
		}
		if cfg.TryFirst && !cfg.Part && cfg.ShowNow != nil {
			if c.part = cfg.ShowNow(); c.part != "" {
				return errShowNow
			}
		}
		if cfg.PendingMessages != nil {
			for _, text := range cfg.PendingMessages() {
				if strings.TrimSpace(text) == "" {
					continue
				}
				queued := llm.Message{Role: llm.RoleUser, Content: text}
				msgs = append(msgs, queued)
				_ = rec.Message(ctx, queued)
			}
		}
		if cfg.PendingPictures != nil {
			if shown := cfg.PendingPictures(); len(shown) > 0 {
				dropPagePictures(msgs)
				msgs = append(msgs, shown...)
			}
		}
		if cfg.StepHandoff != nil {
			if note := strings.TrimSpace(cfg.StepHandoff()); note != "" {
				handoff := llm.Message{Role: llm.RoleSystem, Content: note}
				msgs = append(msgs, handoff)
				_ = rec.Message(ctx, handoff)
			}
		}
		think := cfg.ThinkingPolicy.enabled(state.planApproved, state.shellFail, state.consecFail)
		if cfg.TryFirst && cfg.ThinkingPolicy != ThinkOff {
			// There is no plan step to think in: the first step takes its place.
			think = think || step == 0 || state.shellFail || state.consecFail >= 2
		}
		if cfg.ThinkingPolicy == ThinkPlanStep && state.planRejected && !state.planApproved {
			think = true
		}
		// Only a policy that never thinks says so to the provider. In the others
		// a step without extra thinking keeps the model's own way.
		opts := llm.ChatOptions{Thinking: think, ModelDecides: cfg.ThinkingPolicy != ThinkOff, Temperature: temp, TopP: cfg.TopP, Trace: cfg.CallTrace, SmallSteps: cfg.Part}
		state.shellFail = false
		forcingPlan := state.toolsGone && cfg.RequirePlan && !state.planApproved
		if forcingPlan && cfg.ThinkingPolicy == ThinkPlanStep {
			think = true
			opts.Thinking = true
		}
		label := "working"
		if cfg.RequirePlan && !state.planApproved {
			label = "planning"
		} else if think {
			label = "thinking"
		}
		if state.toolsGone && !state.goneNoteAdded {
			note := ToolsGoneNote
			if forcingPlan {
				note = ForcedPlanNote
			}
			gone := llm.Message{Role: llm.RoleSystem, Content: note}
			msgs = append(msgs, gone)
			_ = rec.Message(ctx, gone)
			state.goneNoteAdded = true
		}
		stepSpecs := specs
		if cfg.RequirePlan && !state.planApproved && !state.toolsGone && !state.forcePropose && !state.planNudged {
			// Before the plan, only read-only exploration and propose_plan are
			// offered: a mutating call cannot be wasted on "call propose_plan first".
			stepSpecs = prePlanSpecs(specs)
		}
		planForced := false
		if state.toolsGone {
			if forcingPlan {
				stepSpecs = planOnlySpecs(specs)
				opts.ToolChoice = cfg.toolChoiceFor("propose_plan")
				planForced = true
			} else if !cfg.RequirePlan {
				stepSpecs = nil
			}
		} else if state.forceExport && state.planApproved && !state.exportedDoc {
			stepSpecs = exportOnlySpecs(specs)
			opts.ToolChoice = cfg.toolChoiceFor("export_doc")
		} else if state.forceMutating && state.planApproved {
			stepSpecs = mutatingSpecs(specs, cfg.Tools)
			opts.ToolChoice = cfg.toolChoiceFor("")
		}
		if state.forcePropose && cfg.RequirePlan && !state.planApproved && !state.toolsGone {
			state.forcePropose = false
			stepSpecs = planOnlySpecs(specs)
			if len(stepSpecs) == 0 {
				stepSpecs = specs
			}
			opts.ToolChoice = cfg.toolChoiceFor("propose_plan")
			planForced = true
			if cfg.ThinkingPolicy == ThinkPlanStep {
				think = true
				opts.Thinking = true
				label = "thinking"
			}
		} else if state.forcePropose {
			state.forcePropose = false
		}
		if state.planNudged && cfg.RequirePlan && !state.planApproved {
			// The nudge retry is still a forced plan step, so the same enforcement
			// applies if the model ignores it again.
			planForced = true
			stepSpecs = planOnlySpecs(specs)
			if len(stepSpecs) == 0 {
				stepSpecs = specs
			}
			opts.ToolChoice = cfg.toolChoiceFor("propose_plan")
		}
		showPlan := cfg.showPlanForced(state)
		if showPlan {
			state.planCalls++
			stepSpecs = []llm.ToolSpec{showPlanSpec()}
			opts.ToolChoice = cfg.toolChoiceFor(ShowPlanToolName)
		} else if cfg.showPlanOffered(state) {
			stepSpecs = append(append([]llm.ToolSpec(nil), stepSpecs...), showPlanSpec())
		}
		if clarifyOffered(cfg, state) && !planForced && !showPlan && !state.toolsGone {
			stepSpecs = append(append([]llm.ToolSpec(nil), stepSpecs...), clarifySpec())
		}
		if planProgressOffered(state) && !planForced && !state.toolsGone && opts.ToolChoice == "" {
			stepSpecs = append(append([]llm.ToolSpec(nil), stepSpecs...), planProgressSpec())
		}
		if state.searchOff {
			stepSpecs = slices.DeleteFunc(slices.Clone(stepSpecs), func(s llm.ToolSpec) bool { return s.Function.Name == tools.WebSearchName })
		}
		var maxTok int
		var err error
		if msgs, userIdx, maxTok, err = cfg.prepFit(msgs, stepSpecs, userIdx, task, state); err != nil {
			return err
		}
		opts.MaxTokens = maxTok
		busy := startBusy(cfg, "agent-step", label)
		opts.OnProgress = func(p llm.Progress) {
			busy.SetLabel(ProgressLabel(label, p))
		}
		t0 := time.Now()
		applyThinkBudget(&opts, cfg.thinkingBudget())
		msg, usage, err := cfg.completeWithModelStatus(ctx, msgs, stepSpecs, opts)
		modelElapsed := time.Since(t0)
		busy.Stop()
		if cfg.Trace && cfg.Client != nil && cfg.Client.LastReasoningFallback() != "" {
			fmt.Fprintf(cfg.Err, "reasoning_effort not supported with tools; using %s for this model (retried once)\n", cfg.Client.LastReasoningFallback())
		}
		if errors.Is(err, llm.ErrTruncated) {
			msgs, userIdx = cfg.compact(msgs, userIdx, task, state)
			room := MaxTokensFor(cfg.Client.ContextWindow(), cfg.Client.EstimatePromptTokens(msgs, stepSpecs), max(cfg.tokenCap(), retryOutputTokens))
			if room < minOutputTokens {
				return ErrContextOverflow
			}
			opts.MaxTokens = room
			busy = startBusy(cfg, "agent-step", label)
			opts.OnProgress = func(p llm.Progress) {
				busy.SetLabel(ProgressLabel(label, p))
			}
			t0 = time.Now()
			applyThinkBudget(&opts, cfg.thinkingBudget())
			msg, usage, err = cfg.completeWithModelStatus(ctx, msgs, stepSpecs, opts)
			modelElapsed += time.Since(t0)
			busy.Stop()
			if errors.Is(err, llm.ErrTruncated) {
				return ErrContextOverflow
			}
		}
		if err != nil {
			return err
		}
		if planForced && cfg.planNudgeNeeded() && !hasProposePlan(msg) {
			// A forced plan must actually arrive. Auto/required modes cannot use a
			// named tool_choice, so ask once more and then fail clearly.
			st.Steps++
			st.noteModel(modelElapsed)
			st.PromptTokens += usage.PromptTokens
			st.CachedTokens += usage.CachedTokens
			st.CompletionTokens += usage.CompletionTokens
			st.ReasoningTokens += usage.ReasoningTokens
			msgs = append(msgs, msg)
			_ = rec.Message(ctx, msg)
			for _, call := range msg.ToolCalls {
				tm := llm.Message{Role: llm.RoleTool, ToolCallID: call.ID, Content: "not executed: propose_plan must be called first"}
				msgs = append(msgs, tm)
				_ = rec.Message(ctx, tm)
			}
			if state.planNudged {
				return ErrNoPlan
			}
			state.planNudged = true
			nudge := llm.Message{Role: llm.RoleSystem, Content: ForcedPlanNote}
			msgs = append(msgs, nudge)
			_ = rec.Message(ctx, nudge)
			continue
		}
		if cfg.ThinkingPolicy == ThinkPlanStep && !think && !state.planApproved && hasProposePlan(msg) && (!proposePlanValid(cfg.Tools, msg) || planThinkAlways(cfg.PlanThink)) {
			if cfg.Trace {
				st.Steps++
				st.noteModel(modelElapsed)
				st.PromptTokens += usage.PromptTokens
				st.CachedTokens += usage.CachedTokens
				st.CompletionTokens += usage.CompletionTokens
				st.ReasoningTokens += usage.ReasoningTokens
				if usage.PromptTokens > 0 {
					st.LastPromptTokens = usage.PromptTokens
				}
				dumpTrace(cfg.SessionID, st.Steps, msg)
				sinkPlainErr(cfg, FormatTraceServing(cfg.Serving, st.Steps, think, modelElapsed, usage.PromptTokens, usage.CompletionTokens, usage.ReasoningTokens, cfg.Client.ContextWindow(), FormatTraceCalls(msg.ToolCalls)))
			} else {
				st.Steps++
				st.noteModel(modelElapsed)
				st.PromptTokens += usage.PromptTokens
				st.CachedTokens += usage.CachedTokens
				st.CompletionTokens += usage.CompletionTokens
				st.ReasoningTokens += usage.ReasoningTokens
				if usage.PromptTokens > 0 {
					st.LastPromptTokens = usage.PromptTokens
				}
			}
			think = true
			opts.Thinking = true
			opts.ToolChoice = cfg.toolChoiceFor("propose_plan")
			stepSpecs = planOnlySpecs(specs)
			if len(stepSpecs) == 0 {
				stepSpecs = specs
			}
			label = "thinking"
			if msgs, userIdx, maxTok, err = cfg.prepFit(msgs, stepSpecs, userIdx, task, state); err != nil {
				return err
			}
			opts.MaxTokens = maxTok
			busy = startBusy(cfg, "agent-step", label)
			opts.OnProgress = func(p llm.Progress) {
				busy.SetLabel(ProgressLabel(label, p))
			}
			t0 := time.Now()
			applyThinkBudget(&opts, cfg.thinkingBudget())
			msg, usage, err = cfg.completeWithModelStatus(ctx, msgs, stepSpecs, opts)
			modelElapsed = time.Since(t0)
			busy.Stop()
			if errors.Is(err, llm.ErrTruncated) {
				msgs, userIdx = cfg.compact(msgs, userIdx, task, state)
				room := MaxTokensFor(cfg.Client.ContextWindow(), cfg.Client.EstimatePromptTokens(msgs, stepSpecs), max(cfg.tokenCap(), retryOutputTokens))
				if room < minOutputTokens {
					return ErrContextOverflow
				}
				opts.MaxTokens = room
				busy = startBusy(cfg, "agent-step", label)
				opts.OnProgress = func(p llm.Progress) {
					busy.SetLabel(ProgressLabel(label, p))
				}
				t0 = time.Now()
				applyThinkBudget(&opts, cfg.thinkingBudget())
				msg, usage, err = cfg.completeWithModelStatus(ctx, msgs, stepSpecs, opts)
				modelElapsed += time.Since(t0)
				busy.Stop()
				if errors.Is(err, llm.ErrTruncated) {
					return ErrContextOverflow
				}
			}
			if err != nil {
				return err
			}
		}
		if forcingPlan {
			msg.Content = ""
		}
		st.Steps++
		st.noteModel(modelElapsed)
		state.work += modelElapsed
		st.PromptTokens += usage.PromptTokens
		st.CachedTokens += usage.CachedTokens
		st.CompletionTokens += usage.CompletionTokens
		st.ReasoningTokens += usage.ReasoningTokens
		if usage.PromptTokens > 0 {
			st.LastPromptTokens = usage.PromptTokens
		}
		if cfg.Trace {
			dumpTrace(cfg.SessionID, st.Steps, msg)
			sinkPlainErr(cfg, FormatTraceServing(cfg.Serving, st.Steps, think, modelElapsed, usage.PromptTokens, usage.CompletionTokens, usage.ReasoningTokens, cfg.Client.ContextWindow(), FormatTraceCalls(msg.ToolCalls)))
		}
		narration := trimLeadingBlanks(msg.Content)
		if strings.TrimSpace(narration) != "" && len(msg.ToolCalls) > 0 && !hasFinishCall(msg) {
			sinkNarration(cfg, narration, state.printedBlock)
			state.printedBlock = true
		}
		if len(msg.ToolCalls) > 0 {
			msg.Content = truncateNarration(msg.Content)
		}
		msgs = append(msgs, msg)
		_ = rec.Message(ctx, msg)

		if showPlan && !hasCall(msg, ShowPlanToolName) {
			for _, call := range msg.ToolCalls {
				tm := llm.Message{Role: llm.RoleTool, ToolCallID: call.ID, Content: planFirstOne}
				msgs = append(msgs, tm)
				_ = rec.Message(ctx, tm)
			}
			nudge := llm.Message{Role: llm.RoleSystem, Content: planNudge}
			if !cfg.showPlanForced(state) {
				nudge.Content = planGoOn
			}
			msgs = append(msgs, nudge)
			_ = rec.Message(ctx, nudge)
			continue
		}

		if len(msg.ToolCalls) == 0 {
			if cfg.RequirePlan && !state.planApproved && !state.changeNudged && !state.sawGateReject && (cfg.Intent == "act" || cfg.Intent == "build") {
				// A change request answered with prose: the mutating tools are
				// locked behind the plan, so nudge once to call propose_plan.
				state.changeNudged = true
				nudge := llm.Message{Role: llm.RoleSystem, Content: PlanUnlockNote}
				msgs = append(msgs, nudge)
				_ = rec.Message(ctx, nudge)
				continue
			}
			if cfg.TryFirst && !state.acted && !state.changeNudged {
				// The model described the work instead of doing it.
				state.changeNudged = true
				nudge := llm.Message{Role: llm.RoleSystem, Content: startNote}
				msgs = append(msgs, nudge)
				_ = rec.Message(ctx, nudge)
				continue
			}
			if cfg.Unfinished != nil && !state.openNudged && cfg.Unfinished() {
				// Words alone end the turn, and the work of the others with it.
				state.openNudged = true
				nudge := llm.Message{Role: llm.RoleSystem, Content: unfinishedNote}
				msgs = append(msgs, nudge)
				_ = rec.Message(ctx, nudge)
				continue
			}
			if cfg.Task == "docs" && state.planApproved && !state.wroteFile && !state.exportedDoc && !state.docsNudged {
				state.docsNudged = true
				note := DocsFileNote
				if wantsDocExport(task, state.planFiles) {
					note = DocsExportNote
				}
				nudge := llm.Message{Role: llm.RoleSystem, Content: note}
				msgs = append(msgs, nudge)
				_ = rec.Message(ctx, nudge)
				continue
			}
			text := trimLeadingBlanks(msg.Content)
			leaked := false
			if strings.TrimSpace(text) == "" {
				return ErrNoAnswer
			}
			if leaksToolMarkup(text) {
				if !state.markupNudged {
					state.markupNudged = true
					nudge := llm.Message{Role: llm.RoleSystem, Content: markupNudge}
					msgs = append(msgs, nudge)
					_ = rec.Message(ctx, nudge)
					continue
				}
				text = markupLine
				leaked = true
			}
			if before, ok := cfg.answerStands(ctx, state, text); ok {
				storeFinishSummary(ctx, rec, &msgs, before)
				return nil
			}
			state.answer = text
			if state.printedBlock && cfg.Sink != nil {
				fmt.Fprintln(cfg.Out)
			}
			emit(cfg, event.AnswerEnded{Text: text, Kind: event.AnswerFinal})
			for _, claim := range UnverifiedClaims(text, state.verified) {
				sinkWarnLine(cfg, "· not verified: "+claim)
			}
			if leaked {
				return ErrMarkupLeak
			}
			return nil
		}

		noteWasSent := state.noteSent
		stepReadOnly := 0
		stepOther := 0
		lastReadOnly := -1
		hadLiveOut := false
		stepProgress := false
		sameFails := 0
		newPlan := false
		for _, call := range msg.ToolCalls {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := cfg.lost(); err != nil {
				return err
			}
			if newPlan {
				tm := llm.Message{Role: llm.RoleTool, ToolCallID: call.ID, Content: planNotNow}
				msgs = append(msgs, tm)
				_ = rec.Message(ctx, tm)
				continue
			}
			if call.Function.Name == ShowPlanToolName && cfg.Auto {
				because := ""
				if showPlan {
					because = interaction.BecauseNewProject
				}
				shown := state.plans
				tm, changed, perr := cfg.runShowPlan(ctx, state, st, rec, call, because)
				msgs = append(msgs, tm)
				if perr != nil {
					return perr
				}
				newPlan, stepProgress = changed, stepProgress || state.plans > shown
				continue
			}
			if call.Function.Name == ClarifyToolName {
				from := time.Now()
				tm, cerr := runClarify(ctx, cfg, state, rec, call)
				cfg.asked.since(from)
				if cerr != nil {
					return cerr
				}
				msgs = append(msgs, tm)
				stepProgress = true
				continue
			}
			if call.Function.Name == PlanProgressToolName {
				tm, changed := runPlanProgress(ctx, cfg, state, rec, call)
				msgs = append(msgs, tm)
				stepProgress = stepProgress || changed
				continue
			}
			if call.Function.Name == "propose_plan" {
				state.clarifyClosed = true
			}
			tool, ok := cfg.Tools.Get(call.Function.Name)
			args := json.RawMessage(call.Function.Arguments)
			if !ok && writesElsewhere(cfg.AllTools, call.Function.Name) {
				return lookupStepsUp(state, call)
			}
			if !ok {
				state.prepRejectKey = ""
				state.prepRejects = 0
				reason := "unknown tool " + call.Function.Name
				if cfg.Waits {
					reason = call.Function.Name + waitsReason
				}
				emit(cfg, event.ToolRejected{ID: call.ID, Tool: call.Function.Name, Reason: reason})
				st.Rejects++
				tm := llm.Message{
					Role:       llm.RoleTool,
					Content:    "error: " + reason,
					ToolCallID: call.ID,
				}
				msgs = append(msgs, tm)
				_ = rec.Message(ctx, tm)
				_ = rec.Action(ctx, ActionRecord{Tool: call.Function.Name, Args: args, Decision: "invalid", IsError: true, Output: tm.Content, ToolCallID: call.ID})
				continue
			}
			action, err := tool.Prepare(call.Function.Arguments)
			if err == nil && copiesElided(call.Function.Name, call.Function.Arguments) {
				err = errElidedArgs
			}
			repeatedOK, told := false, ""
			if err == nil {
				var reason string
				if reason, told = state.askedBefore(call, action, cfg.Guard); reason != "" {
					err, repeatedOK = errors.New(reason), true
				}
			}
			if err != nil {
				if errors.Is(err, tools.ErrLookupMutating) {
					return lookupStepsUp(state, call)
				}
				offered := false
				for _, spec := range stepSpecs {
					if spec.Function.Name == call.Function.Name {
						offered = true
						break
					}
				}
				cause := err.Error()
				decision := "invalid"
				decodeErr := strings.Contains(cause, "json:") || strings.Contains(cause, "decode ") || strings.Contains(cause, "unknown field")
				if decodeErr && !offered && cfg.RequirePlan && !state.planApproved &&
					call.Function.Name != "finish" && call.Function.Name != "propose_plan" {
					// A locked mutating tool whose arguments are wrong must still get
					// the plan gate message, not a decoder error from the registry.
					cause = call.Function.Name + " is locked until a plan is approved; call propose_plan"
					decision = "gate_blocked"
					if !state.sawGateReject {
						state.sawGateReject = true
						state.forcePropose = true
					}
				} else if decodeErr && !offered {
					cause = call.Function.Name + " is not available in this step"
				} else if decodeErr {
					cause = argumentError(tool.Spec(), call.Function.Arguments, err)
				}
				emit(cfg, event.ToolRejected{ID: call.ID, Tool: call.Function.Name, Reason: cause, Args: shortArgSummary(call.Function.Arguments), Repeated: repeatedOK})
				st.Rejects++
				content, meta := "error: "+cause, ""
				if repeatedOK {
					content, meta = "error: "+told, store.RepeatedMeta
				}
				failKey := call.Function.Name + "\x00" + call.Function.Arguments
				if failKey == state.prepRejectKey {
					state.prepRejects++
				} else {
					state.prepRejectKey = failKey
					state.prepRejects = 1
				}
				if _, dup := state.seenFail[failKey]; dup && !repeatedOK {
					content += "\n\nnote: this exact call already failed with identical output. Do not retry it; inspect files or change approach."
				} else {
					state.seenFail[failKey] = struct{}{}
				}
				tm := llm.Message{
					Role:       llm.RoleTool,
					Content:    content,
					ToolCallID: call.ID,
				}
				msgs = append(msgs, tm)
				_ = rec.Message(ctx, tm)
				_ = rec.Action(ctx, ActionRecord{Tool: call.Function.Name, Args: args, Decision: decision, IsError: true, Meta: meta, Output: tm.Content, ToolCallID: call.ID})
				if state.prepRejects >= identicalRejectLimit(cfg) {
					what := shortArgSummary(call.Function.Arguments)
					if repeatedOK && call.Function.Name == pageTool {
						return state.circle(fmt.Sprintf("the model asked %d more times for the same look at a page while nothing changed", state.prepRejects),
							"You asked again and again for the same look at the page, although nothing changed: "+inShort(what, deedWhatMax))
					}
					if repeatedOK {
						return state.circle(fmt.Sprintf("the model asked %d more times for a command that had already run while nothing changed, %s", state.prepRejects, shownCmd(what)),
							"You asked again and again for this command, although it had already run with exit 0 and nothing changed: "+inShort(what, deedWhatMax))
					}
					return state.circle(fmt.Sprintf("the model made the same call %d times, and it was refused each time: %s %s", state.prepRejects, call.Function.Name, shownCmd(what)),
						fmt.Sprintf("You made the same call %d times, and it was refused each time: %s %s. The reason: %s", state.prepRejects, call.Function.Name, inShort(what, deedWhatMax), inShort(cause, deedResultMax)))
				}
				continue
			}
			state.prepRejectKey = ""
			state.prepRejects = 0
			kind := action.Kind()
			if kind == tools.Plan && state.planApprovedHere {
				// The plan is approved; another plan is a loop, not progress.
				reason := "plan already approved, execute it"
				emit(cfg, event.ToolRejected{ID: call.ID, Tool: call.Function.Name, Reason: reason})
				st.Rejects++
				tm := llm.Message{Role: llm.RoleTool, Content: "error: " + reason, ToolCallID: call.ID}
				msgs = append(msgs, tm)
				_ = rec.Message(ctx, tm)
				_ = rec.Action(ctx, ActionRecord{Tool: call.Function.Name, Args: args, Kind: kind, Decision: "invalid", IsError: true, Output: tm.Content, ToolCallID: call.ID})
				continue
			}
			// WEB-33: a mutating MCP tool must not write outside the session
			// workspace. A filesystem-like write is refused before the call (blocked
			// row + recorded blocked action); an unknown writing tool keeps its
			// approval flow and the card warns instead.
			writeOutsideDisplay := ""
			if kind == tools.Mutating {
				if scope, ok := action.(tools.WriteScope); ok {
					targets, filesystemLike := scope.WriteTargets()
					refusal := ""
					if cfg.TryFirst && filesystemLike {
						refusal = mcpRefusal(action, targets, cfg.Guard)
					}
					if refusal != "" {
						emit(cfg, event.ToolRejected{ID: call.ID, Tool: call.Function.Name, Reason: refusal})
						st.Rejects++
						tm := llm.Message{Role: llm.RoleTool, Content: "error: " + refusal, ToolCallID: call.ID}
						msgs = append(msgs, tm)
						_ = rec.Message(ctx, tm)
						_ = rec.Action(ctx, ActionRecord{Tool: call.Function.Name, Args: args, Kind: kind, Decision: "invalid", IsError: true, Output: tm.Content, ToolCallID: call.ID})
						continue
					}
					if _, display := outsideProjectTarget(targets, cfg.Guard); display != "" {
						if filesystemLike {
							reason := writeOutsideReason(display)
							emit(cfg, event.ToolRejected{ID: call.ID, Tool: call.Function.Name, Reason: reason})
							st.Rejects++
							tm := llm.Message{Role: llm.RoleTool, Content: "error: " + reason, ToolCallID: call.ID}
							msgs = append(msgs, tm)
							_ = rec.Message(ctx, tm)
							// "invalid" is the stored refusal decision the actions table
							// accepts (0010); the recorded reason says why.
							_ = rec.Action(ctx, ActionRecord{Tool: call.Function.Name, Args: args, Kind: kind, Decision: "invalid", IsError: true, Output: tm.Content, ToolCallID: call.ID})
							continue
						}
						writeOutsideDisplay = display
					}
				}
			}
			if kind == tools.Mutating && cfg.RequirePlan && !state.planApproved {
				reason := call.Function.Name + " is locked until a plan is approved; call propose_plan"
				emit(cfg, event.ToolRejected{ID: call.ID, Tool: call.Function.Name, Reason: reason})
				st.Rejects++
				tm := llm.Message{
					Role:       llm.RoleTool,
					Content:    "error: " + reason,
					ToolCallID: call.ID,
				}
				msgs = append(msgs, tm)
				_ = rec.Message(ctx, tm)
				_ = rec.Action(ctx, ActionRecord{Tool: call.Function.Name, Args: args, Kind: kind, Decision: "gate_blocked", IsError: true, Output: tm.Content, ToolCallID: call.ID})
				// A gate reject is not an state.explore step. Only the first one forces propose_plan.
				if !state.sawGateReject {
					state.sawGateReject = true
					state.forcePropose = true
				}
				continue
			}
			if kind == tools.ReadOnly {
				stepReadOnly++
			} else if kind != tools.Plan {
				stepOther++
			}
			if app, ok := action.(*tools.StartAppAction); ok {
				tm, asked, aerr := cfg.startAppCall(ctx, state, st, rec, call, app)
				if aerr != nil {
					return aerr
				}
				msgs = append(msgs, tm)
				stepProgress = stepProgress || asked
				continue
			}
			decision := "auto"
			summary := action.Summary()
			outside := false
			inPlanHit := false
			if kind == tools.Mutating && cfg.RequirePlan && state.planApproved {
				if server, tool, ok := mcpIdentity(action); ok {
					if mcpInPlan(state.planTools, call.Function.Name, server, tool) {
						inPlanHit = true
					} else {
						outside = true
					}
				} else if p, ok := filePathOf(action); ok {
					planRoot, planBase := "", ""
					if cfg.Guard != nil {
						planRoot, planBase = cfg.Guard.Root(), cfg.Guard.Base()
					}
					if inPlanPath(state.planFiles, p, planRoot, planBase) {
						inPlanHit = true
					} else {
						outside = true
					}
				} else if c, ok := commandOf(action); ok {
					okHit, hits := safety.MatchPlan(safety.Plan{Files: state.planFiles, Commands: state.planCmds, Text: state.planText}, c)
					if cfg.Trace {
						for _, h := range hits {
							mark := "✗"
							if h.OK {
								mark = "✓"
							}
							fmt.Fprintln(cfg.Err, h.Rule+" "+mark)
						}
					}
					if okHit {
						inPlanHit = true
					} else {
						outside = true
					}
				} else {
					outside = true
				}
				if outside {
					summary = "⚠ outside plan: " + summary
					st.OutsidePlan++
				}
			}
			approvedAll := false
			accessRunsWritten := false
			planNote := ""
			if outside && cfg.Approve == "in_plan" && kind == tools.Mutating {
				reason := "outside the plan"
				emit(cfg, event.ToolRejected{ID: call.ID, Tool: call.Function.Name, Reason: reason})
				st.Rejects++
				tm := llm.Message{Role: llm.RoleTool, Content: "error: " + reason, ToolCallID: call.ID}
				msgs = append(msgs, tm)
				_ = rec.Message(ctx, tm)
				_ = rec.Action(ctx, ActionRecord{Tool: call.Function.Name, Args: args, Kind: kind, Decision: "rejected", IsError: true, Output: tm.Content, ToolCallID: call.ID})
				continue
			}
			access := accessQuestion(action)
			if kind == tools.ReadOnly {
				if _, dup := state.seenRead[call.Function.Name+"\x00"+canonicalJSON(call.Function.Arguments)]; dup {
					access = "" // answered below without running
				}
			}
			if access != "" || !inPlanHit && kind != tools.ReadOnly && kind != tools.Final && !cfg.waits(action) {
				_, isCmd := commandOf(action)
				if access == "" && outside && state.approvedAll && isCmd && !cfg.AutoApprove && writeOutsideDisplay == "" {
					approvedAll = true
					decision = "approved_all"
				} else {
					var d interaction.Decision
					var reason string
					var err error
					forceAsk := outside && !cfg.AutoApprove
					if outside && cfg.Approve == "all_safe" {
						if _, ok := filePathOf(action); ok {
							forceAsk = true
						}
					}
					preview := action.Preview()
					if forceAsk {
						preview = namedPreview(preview, cfg.NamedRoots)
					}
					if writeOutsideDisplay != "" {
						preview += "\n\n" + approvalOutsideWarning(writeOutsideDisplay)
					}
					if kind == tools.Plan && event.WantsPlanEvents(cfg.Sink) {
						// The plan is data for a frontend that renders its own prompt:
						// emit the block (and the neutral question carrying the same
						// Detail) exactly once per proposed plan. The terminal sink
						// opts out, so its bytes stay unchanged.
						plan := event.Plan{
							Summary: summary, Preview: preview,
							Steps: planStepsOf(action), Files: planFilesOf(action),
							Commands: planCmdsOf(action), MCPTools: planToolsOf(action),
							AbsolutePaths: append([]string(nil), cfg.NamedRoots...),
							Sealed:        cfg.Box != nil && !cfg.Box.Off(),
						}
						if a, ok := action.(interface{ PlanLaterFiles() []string }); ok {
							plan.Later = a.PlanLaterFiles()
						}
						cfg.Sink.Emit(event.PlanShown{Plan: plan})
						cfg.Sink.Emit(event.ConfirmRequired{Question: interaction.Question{
							Kind: interaction.PlanApproval, Title: summary, Detail: preview,
							Choices: []interaction.Choice{interaction.ChoiceApprove, interaction.ChoiceReject, interaction.ChoiceApproveAll, interaction.ChoiceQuit},
						}})
					}
					from := time.Now()
					if access != "" {
						// The question about what leaves the sandbox stands for the
						// ordinary one, and no earlier "yes for all" answers it.
						var notes []string
						if outside {
							access = "⚠ outside plan. " + access
							notes = append(notes, "This command is outside the plan.")
						}
						command, _ := commandOf(action)
						for _, files := range []map[string]string{state.written, state.kept} {
							if target, ok := writtenRunTarget(cfg.Guard, files, command, actionCwd(action, cfg.Guard)); ok {
								note := "It runs " + target + ", which was changed in this turn."
								access += " " + note
								notes = append(notes, note)
								accessRunsWritten = true
								break
							}
						}
						d, reason, err = cfg.askAccess(ctx, state, action, access, notes...)
					} else if writeOutsideDisplay != "" || previewWarnsOutsideProject(preview) {
						// WEB-33b: an approval whose card warns "outside the project"
						// must ALWAYS ask: it takes the same never-auto question as a
						// code-running write / remote confirmation, so all_safe,
						// "Yes for all" and one-shot --yes cannot answer it.
						d, reason, err = confirmSensitive(cfg.Confirmer, summary, preview)
					} else if forceAsk {
						d, reason, err = cfg.Confirmer.ConfirmForced(summary, preview)
					} else if kind == tools.Plan {
						if pc, ok := cfg.Confirmer.(planConfirmer); ok {
							d, reason, err = pc.ConfirmPlan(summary, preview)
						} else {
							d, reason, err = cfg.Confirmer.Confirm(summary, preview)
						}
					} else {
						if outside && cfg.AutoApprove {
							sinkWarnCall(cfg, summary)
						}
						d, reason, err = cfg.Confirmer.Confirm(summary, preview)
					}
					if access == "" && (!cfg.AutoApprove || writeOutsideDisplay != "") {
						cfg.asked.since(from) // cfg.ask counts the others
					}
					if err != nil {
						return err
					}
					switch d {
					case interaction.Reject:
						st.Rejects++
						if kind == tools.Plan {
							state.planRejected = true
						}
						tm := llm.Message{
							Role:       llm.RoleTool,
							Content:    "user rejected: " + reason,
							ToolCallID: call.ID,
						}
						msgs = append(msgs, tm)
						_ = rec.Message(ctx, tm)
						_ = rec.Action(ctx, ActionRecord{Tool: call.Function.Name, Args: args, Kind: kind, Decision: "rejected", RejectReason: reason, IsError: true, Output: tm.Content, ToolCallID: call.ID})
						if kind != tools.Plan {
							// A rejected plan is its own card, not a tool row.
							emit(cfg, event.ToolRejected{ID: call.ID, Tool: call.Function.Name, Reason: approvalRefusedReason(reason),
								Args: shortArgSummary(call.Function.Arguments), Refused: true})
						}
						rejectKey := call.Function.Name + "\x00" + call.Function.Arguments
						if rejectKey == state.userRejectKey {
							state.userRejects++
						} else {
							state.userRejectKey, state.userRejects = rejectKey, 1
						}
						if state.userRejects >= identicalRejectLimit(cfg) {
							what := shortArgSummary(call.Function.Arguments)
							return state.circle(fmt.Sprintf("the model asked %d times for what you had refused: %s %s", state.userRejects, call.Function.Name, shownCmd(what)),
								fmt.Sprintf("You asked %d times for something that the user refused: %s %s", state.userRejects, call.Function.Name, inShort(what, deedWhatMax)))
						}
						continue
					case interaction.Quit:
						return ErrAborted
					case interaction.Approve:
						state.userRejectKey, state.userRejects = "", 0
						decision = "approved"
						if cfg.AutoApprove && access == "" {
							decision = "auto"
						}
						if kind == tools.Plan {
							state.planApproved = true
							state.planApprovedHere = true
							state.planNudged = false
							state.planRejected = false
							state.planFiles = planFilesOf(action)
							state.planCmds = planCmdsOf(action)
							state.planTools = planToolsOf(action)
							state.planText = planTextOf(action)
							if cfg.Guard != nil {
								cfg.Guard.AllowPlanFiles(state.planFiles)
							}
							cfg.Plan.approved(cfg.Guard, state.planFiles)
							if planNote, err = cfg.approveBoxPlan(ctx, rec, state); err != nil {
								return err
							}
							cfg, specs = offerPlannedTools(cfg, specs, state.planTools)
							startPlanProgress(cfg, state, action)
						}
					case interaction.ApproveAll:
						decision = "approved_all"
						state.approvedAll = true
						if cfg.AutoApprove {
							decision = "auto"
						}
						if kind == tools.Plan {
							state.planApproved = true
							state.planApprovedHere = true
							state.planRejected = false
							state.planFiles = planFilesOf(action)
							state.planCmds = planCmdsOf(action)
							state.planTools = planToolsOf(action)
							state.planText = planTextOf(action)
							if cfg.Guard != nil {
								cfg.Guard.AllowPlanFiles(state.planFiles)
							}
							cfg.Plan.approved(cfg.Guard, state.planFiles)
							if planNote, err = cfg.approveBoxPlan(ctx, rec, state); err != nil {
								return err
							}
							cfg, specs = offerPlannedTools(cfg, specs, state.planTools)
							startPlanProgress(cfg, state, action)
						}
					}
				}
			}
			finish := action.Kind() == tools.Final
			if f, ok := action.(interface{ CheckCommand() string }); ok && cfg.TryFirst && !state.checkNoted && !state.toolsGone && step < cfg.MaxSteps-2 && cfg.Box.Waiting(ctx) > 0 {
				if note := plainCheckNote(state.runs, cfg.namedCheck(f.CheckCommand()), cfg.waitingMark(ctx)); note != "" {
					// Once: after that the user sees that the check says nothing.
					state.checkNoted = true
					tm := llm.Message{Role: llm.RoleTool, Content: note, ToolCallID: call.ID}
					msgs = append(msgs, tm)
					_ = rec.Message(ctx, tm)
					stepProgress = true
					continue
				}
			}
			if call.Function.Name == "read_file" {
				if skipped, tm := skipCoveredRead(action, call, state.readSpans, msgs, cfg); skipped {
					msgs = append(msgs, tm)
					_ = rec.Message(ctx, tm)
					lastReadOnly = len(msgs) - 1
					// Only the MCP tools are held to "new results"; a repeated
					// file read is bounded by the step and read budgets.
					stepProgress = true
					continue
				}
			}
			if kind == tools.ReadOnly && call.Function.Name != "read_file" {
				key := call.Function.Name + "\x00" + canonicalJSON(call.Function.Arguments)
				if _, dup := state.seenRead[key]; dup {
					if !finish {
						if hadLiveOut && cfg.Sink != nil {
							fmt.Fprintln(cfg.Out)
						}
						emit(cfg, event.ToolStarted{ID: call.ID, Tool: call.Function.Name, Summary: summary,
							InPlan: inPlanHit, OutsidePlan: outside, Notes: true, Skipped: "duplicate",
							Mode: toolModeName(kind), Args: toolTraceArgs(call), Description: tools.DescriptionOf(call.Function.Arguments)})
						state.printedBlock = true
					}
					tm := llm.Message{
						Role: llm.RoleTool, Content: "note: you already made this exact call; its result is above.",
						ToolCallID: call.ID,
					}
					msgs = append(msgs, tm)
					_ = rec.Message(ctx, tm)
					lastReadOnly = len(msgs) - 1
					if _, mcp := tool.(tools.MCPBacked); !mcp && call.Function.Name != tools.MCPFindToolName {
						stepProgress = true
					}
					continue
				}
				state.seenRead[key] = struct{}{}
			}
			if !finish {
				if hadLiveOut && cfg.Sink != nil {
					fmt.Fprintln(cfg.Out)
				}
				emit(cfg, event.ToolStarted{ID: call.ID, Tool: call.Function.Name, Summary: summary,
					InPlan: inPlanHit, OutsidePlan: outside, ApprovedAll: approvedAll, Notes: true,
					Mode: toolModeName(kind), Args: toolTraceArgs(call), Description: tools.DescriptionOf(call.Function.Arguments)})
				state.printedBlock = true
			}
			if kind == tools.Mutating {
				// v0.8.3: once something changed, the clarifying question is
				// no longer offered this turn.
				state.clarifyClosed = true
			}
			start, waited := time.Now(), cfg.asked.time()
			if _, ok := action.(interface{ MCPServer() string }); ok {
				st.MCPCalls++
			}
			var result tools.Result
			var liveChange *tools.FileChange
			codeRunning := false
			if sensitive, ok := action.(interface{ SensitiveReason() string }); ok && kind == tools.Mutating && strings.TrimSpace(sensitive.SensitiveReason()) != "" {
				reason := sensitive.SensitiveReason()
				codeRunning = true
				switch {
				case cfg.AutoApprove:
					decision = "code_running_refused"
					state.refused = true
					result = tools.Result{Output: "refused: " + action.Summary() + " runs code later; the user must approve this write themselves", IsError: true,
						ErrorLine: "refused: runs code later; the user must approve this write"}
				default:
					// The user decides about the real text, also where it looks
					// like a secret: code can stand there. It goes to the
					// question only.
					summary := "runs code later: " + sandbox.VisibleName(action.Summary())
					preview := sandbox.Visible(strings.ReplaceAll(action.Preview(), "\r\n", "\n"))
					// The sensitive reason is the heading, not preview content:
					// the prompter numbers preview lines, so leaving the reason
					// in the preview shifted the file content to line 2+. The
					// trailing newline keeps the historical blank line between
					// the heading and the numbered file preview.
					summary += "\n" + reason + "\n"
					if strings.TrimSpace(preview) == "" {
						preview = ""
					}
					from := time.Now()
					d, rejectReason, derr := confirmSensitive(cfg.Confirmer, summary, preview)
					cfg.asked.since(from)
					if derr != nil {
						return derr
					}
					switch d {
					case interaction.Approve, interaction.ApproveAll:
						decision = "code_running_approved"
						codeRunning = false
					case interaction.Quit:
						return ErrAborted
					default:
						decision = "code_running_rejected"
						state.refused = true
						msg := "user rejected the code-running write"
						if strings.TrimSpace(rejectReason) != "" {
							msg += ": " + rejectReason
						}
						result = tools.Result{Output: msg, IsError: true, Meta: reason, ErrorLine: approvalRefusedReason(rejectReason)}
					}
				}
			}
			if !codeRunning && !accessRunsWritten && call.Function.Name == "run_shell" {
				if cmdAction, ok := action.(interface{ PlanCommand() string }); ok {
					cwd := actionCwd(action, cfg.Guard)
					if target, written := writtenRunTarget(cfg.Guard, state.written, cmdAction.PlanCommand(), cwd); written {
						from := time.Now()
						d, derr := confirmWrittenRun(cfg, target, cmdAction.PlanCommand())
						cfg.asked.since(from)
						if derr != nil {
							return derr
						}
						switch d {
						case interaction.Approve, interaction.ApproveAll:
							decision = "run_written_approved"
						case interaction.Quit:
							return ErrAborted
						default:
							decision = "run_written_rejected"
							state.refused = true
							result = tools.Result{Output: "user rejected running " + target + " written earlier in this turn", IsError: true, Meta: target,
								ErrorLine: "approval refused: running " + target + " written earlier in this turn"}
							codeRunning = true
						}
					}
				}
			}
			if search, ok := action.(*tools.WebSearchAction); ok {
				answer, err := cfg.askSearch(ctx, search)
				if err != nil {
					return err
				}
				decision = cmp.Or(answer, decision)
				state.searchOff = state.searchOff || answer == "rejected"
			}
			var kept []sandbox.Change
			if !codeRunning {
				cfg.markBefore(ctx, state, action)
				liveCtx, flushLive := cfg.toolLiveOutput(tools.WithCallID(ctx, call.ID), call)
				result, kept, err = cfg.runAction(liveCtx, rec, state, action)
				if errors.Is(err, tools.ErrNeedsAccess) {
					// Only git shows that late that the sandbox cannot do it.
					d, reason, aerr := cfg.askAccess(ctx, state, action, accessQuestion(action))
					switch {
					case aerr != nil:
						return aerr
					case d == interaction.Quit:
						return ErrAborted
					case d == interaction.Approve:
						decision = "approved"
						result, kept, err = cfg.runAction(liveCtx, rec, state, action)
					default:
						decision = "rejected"
						if reason == "" {
							reason = accessQuestion(action)
						}
						result, err = tools.Result{Output: "user rejected: " + reason, IsError: true,
							Meta: "rejected", ErrorLine: approvalRefusedReason(reason)}, nil
					}
				}
				if flushLive != nil {
					flushLive()
				}
			}
			if err == nil {
				note := planNote
				var kerr error
				if kind != tools.Plan {
					var copied []sandbox.Change
					copied, note, kerr = cfg.keepFromBox(ctx, rec, state, action)
					kept = append(kept, copied...)
				}
				if note != "" {
					result.Output = strings.TrimRight(result.Output, "\n") + "\n" + note
				}
				if kerr != nil {
					// The user stopped at a question about one file. The command ran,
					// and other files may already be in the project.
					cfg.recordStopped(ctx, rec, call, args, kind, decision, result, action, start, kept)
					return kerr
				}
			}
			// The user's own time at a question about this call is no work.
			elapsed := time.Since(start) - (cfg.asked.time() - waited)
			if err == nil && !result.IsError {
				if d, ok := action.(tools.Discoverer); ok {
					if extra := d.DiscoveredTools(); len(extra) > 0 {
						// A find-tool result makes the discovered schemas callable for the
						// rest of this turn; the caller's registry is not mutated.
						cfg.Tools = cfg.Tools.Add(extra...)
						specs = cfg.Tools.Specs()
					}
				}
				cfg, specs = retireExhausted(cfg, specs, call.Function.Name, tool)
			}
			st.ToolTime += elapsed
			state.work += elapsed
			if err != nil {
				if ctx.Err() != nil {
					cfg.recordCancelled(ctx, rec, call, args, kind, decision, action, start)
					for _, c := range kept {
						cfg.emitFileChanged(changeOf(c))
					}
					return err
				}
				result = tools.Result{Output: err.Error(), IsError: true, Meta: err.Error()}
			}
			if result.Final {
				result.Output = longerText(narration, result.Output)
			}
			if call.Function.Name == "run_shell" && cfg.OnShell != nil {
				cfg.OnShell(result.Output)
			}
			place := placeOf(action, result, err)
			_ = rec.Action(ctx, ActionRecord{
				Tool: call.Function.Name, Args: args, Kind: kind, Decision: decision,
				IsError: result.IsError, Meta: result.Meta, Duration: elapsed, StartedAt: start, ToolCallID: call.ID,
				ExitCode: result.ExitCode, Output: result.Output, Place: place,
			})
			if call.Function.Name == "run_shell" {
				if kind != tools.ReadOnly {
					// It may have changed what a look showed.
					clear(state.seenRead)
				}
				cfg.noteRun(ctx, state, action, result)
			}
			if kind == tools.Mutating {
				cfg.closePlan(ctx, state, action)
			}
			if call.Function.Name == "run_shell" && result.ExitCode != nil {
				if cmd, ok := commandOf(action); ok {
					st.noteCheck(cmd, kind, result, cfg.missedChanges(action))
					if kind != tools.ReadOnly {
						// Any other command that is not only a look makes earlier checks
						// new again: it may have changed files, caches or installed tools.
						key := shellOKKey(action, cfg.Guard)
						maps.DeleteFunc(state.shellOK, func(k string, _ okRun) bool { return k != key })
					}
					if *result.ExitCode == 0 && !result.IsError {
						if _, seen := state.shellOK[shellOKKey(action, cfg.Guard)]; !seen {
							state.shellOK[shellOKKey(action, cfg.Guard)] = okRun{step: st.Steps, tail: ranTail(result.Output)}
						}
					}
				}
			}
			if call.Function.Name == pageTool && !result.IsError {
				state.noteLook(call, st.Steps)
			}
			if kind == tools.Mutating && !result.IsError {
				state.acted = true
			}
			if result.Change != nil && !result.IsError {
				// A changed file makes the same command a new check.
				clear(state.shellOK)
				st.LastCheck, st.lastRun = nil, nil
			}
			if result.Draft != "" && !result.IsError {
				// The same command is a new check, and so is a listing.
				clear(state.shellOK)
				clear(state.seenRead)
				st.LastCheck, st.lastRun = nil, nil
			}
			if result.Change != nil {
				change := *result.Change
				change.Path = projectPath(cfg.Guard, change.Path)
				_ = rec.FileChange(ctx, change)
				cfg.noteChange(change)
				liveChange = &change
				cfg.syncBox(change.Path)
				if !result.IsError {
					recordWrittenFile(cfg.Guard, state, result.Change.Path)
				}
			}
			if call.Function.Name == "run_shell" && !result.IsError && !cfg.waits(action) {
				if cmdAction, ok := action.(interface{ PlanCommand() string }); ok {
					recordShellWrites(cfg.Guard, state, cmdAction.PlanCommand(), actionCwd(action, cfg.Guard))
				}
			}
			if !result.IsError {
				state.verified = append(state.verified, VerifiedCall{
					Tool: call.Function.Name, Args: call.Function.Arguments, Out: result.Output,
				})
				switch call.Function.Name {
				case "write_file":
					state.wroteFile = true
				case "export_doc":
					state.exportedDoc = true
				case "read_file":
					if p, ok := action.(interface{ ResolvedPath() string }); ok {
						if hash, err := fileSHA256(cfg.currentPath(p.ResolvedPath())); err == nil {
							// Record only the lines the result actually showed: a
							// capped read must not cover the tail it never returned.
							start, end := result.ReadStart, result.ReadEnd
							if start <= 0 || end < start {
								if hdrStart, hdrEnd, okHdr := parseReadHeader(result.Output); okHdr {
									start, end = hdrStart, hdrEnd
								}
							}
							if start > 0 && end >= start {
								askedStart, askedEnd := parseReadRange(call.Function.Arguments)
								if askedEnd < 1 {
									askedEnd = fileLineCount(cfg.currentPath(p.ResolvedPath()))
								}
								state.readSpans = append(state.readSpans, readSpan{
									abs: p.ResolvedPath(), hash: hash,
									start: start, end: end,
									askedStart: askedStart, askedEnd: askedEnd,
									step: st.Steps, toolID: call.ID, at: cfg.currentPath,
								})
							}
						}
					}
				}
			}
			if result.Final {
				state.finished(result)
				st.named(cfg.namedCheck(result.Check).cmd)
				text := trimLeadingBlanks(result.Output)
				if before, ok := cfg.answerStands(ctx, state, text); ok {
					storeFinishSummary(ctx, rec, &msgs, before)
					return nil
				}
				if strings.TrimSpace(text) == "" {
					return ErrNoAnswer
				}
				leaked := false
				if leaksToolMarkup(text) {
					text = markupLine
					leaked = true
				}
				// The finish call's reply and the final answer are stored here: the
				// reply keeps the tool_calls group loadable with the real summary,
				// and the summary becomes the final assistant message content so a
				// page can render it whole as markdown (never the synthetic
				// "not executed: turn ended" row).
				storeFinishSummary(ctx, rec, &msgs, text)
				state.answer = text
				if state.printedBlock {
					fmt.Fprintln(cfg.Out)
				}
				emit(cfg, event.AnswerEnded{Text: text, Kind: event.AnswerFinal})
				for _, claim := range UnverifiedClaims(text, state.verified) {
					sinkWarnLine(cfg, "· not verified: "+claim)
				}
				if state.refused {
					return ErrRefused
				}
				if leaked {
					return ErrMarkupLeak
				}
				return nil
			}
			// The frontend owns the hidden-line notice; nothing is written here.
			meta := displayMeta(result)
			guardRoot := ""
			if cfg.Guard != nil {
				guardRoot = cfg.Guard.Root()
			}
			finished := event.ToolFinished{ID: call.ID, Name: call.Function.Name, OK: !result.IsError, Meta: meta,
				ExitCode: result.ExitCode, Error: toolErrorReason(result, guardRoot), Duration: elapsed, Place: place}
			if added, removed, ok := tools.EditLines(call.Function.Name, args, result.Meta); ok && !result.IsError {
				finished.Added, finished.Removed = &added, &removed
			}
			emit(cfg, finished)
			if liveChange != nil {
				// The file change follows the tool line that produced it, so a live
				// page renders the change after the call it belongs to.
				cfg.emitFileChanged(*liveChange)
			}
			for _, c := range kept {
				cfg.emitFileChanged(changeOf(c))
			}
			// B6: a failed check command whose output shows a local service is
			// unreachable gets ONE user question instead of a blind retry loop.
			// The detection is a hint: the action's recorded exit code is unchanged.
			if call.Function.Name == "run_shell" && result.IsError && !state.serviceHintAsked && !offline(action) {
				if hostPort, ok := LocalServiceFailure(result.Output); ok {
					state.serviceHintAsked = true
					if asker, ok := cfg.Confirmer.(ServiceHintConfirmer); ok {
						cmd, _ := commandOf(action)
						from := time.Now()
						hint, herr := asker.ConfirmServiceHint(cmd, hostPort)
						cfg.asked.since(from)
						if herr != nil {
							return herr
						}
						switch hint {
						case ServiceHintStop:
							return ErrAborted
						case ServiceHintRetry:
							again, changed := prepareAgain(tool, action, call.Function.Arguments)
							if changed {
								const why = "it was not started again, because the files it uses changed since the question"
								sinkWarnLine(cfg, "· "+oneLine(cmd)+": "+why)
								result.Output = strings.TrimRight(result.Output, "\n") + "\nnote: the command ran once. The user started the service and wanted it to run again, but " + why + ". Call run_shell again; the user is asked about the new versions"
								break
							}
							action = again
							liveCtx, flushLive := cfg.toolLiveOutput(ctx, call)
							cfg.markBefore(ctx, state, action)
							retried, kept, retryErr := cfg.runAction(liveCtx, rec, state, action)
							if flushLive != nil {
								flushLive()
							}
							for _, c := range kept {
								cfg.emitFileChanged(changeOf(c))
							}
							if retryErr != nil && ctx.Err() != nil {
								return retryErr
							}
							result = retried
							if retryErr != nil {
								result = tools.Result{Output: retryErr.Error(), IsError: true, Meta: retryErr.Error()}
							}
							cfg.noteRun(ctx, state, action, result)
							if result.ExitCode != nil {
								st.noteCheck(cmd, kind, result, cfg.missedChanges(action))
							}
							var note string
							var kerr error
							kept, note, kerr = cfg.keepFromBox(ctx, rec, state, action)
							if kerr != nil {
								cfg.recordStopped(ctx, rec, call, args, kind, decision, result, action, start, kept)
								return kerr
							}
							if note != "" {
								result.Output = strings.TrimRight(result.Output, "\n") + "\n" + note
							}
							for _, c := range kept {
								cfg.emitFileChanged(changeOf(c))
							}
						}
					}
				}
			}
			hadLiveOut = toolPrintedOutput(call.Function.Name, result)
			content := result.Output
			if cfg.Task == "analysis" && analysisSourceRead(call.Function.Name, call.Function.Arguments) && !result.IsError {
				state.sourceReads++
			}
			if result.IsError {
				state.consecFail++
				cmd, _ := commandOf(action)
				if state.newFailure(call.Function.Name, call.Function.Arguments, actionCwd(action, cfg.Guard), cmd, result.Output) {
					stepProgress = true
				}
				sum := sha256.Sum256([]byte(result.Output))
				key := call.Function.Name + call.Function.Arguments + string(sum[:])
				if cfg.TryFirst && call.Function.Name == "run_shell" && result.ExitCode != nil {
					// After an edit the same failure is counted, up to a limit. A
					// missing network is no failure of the work.
					looks := kind == tools.ReadOnly // such as a grep that finds nothing
					if !looks && !strings.Contains(result.Output, tools.OfflineNote) {
						sameFails = max(sameFails, state.sameFailure(actionCwd(action, cfg.Guard), cmd, result.Output))
					}
					if sameFails >= sameFailNote {
						content += fmt.Sprintf("\n\nnote: this command failed %d times with the same result. Change the approach. After %d times the turn stops, and sooner when you change nothing in between.", sameFails, sameFailStop)
					}
				} else if _, dup := state.seenFail[key]; dup {
					content += "\n\nnote: this exact call already failed with identical output. Do not retry it; inspect files or change approach."
				} else {
					state.seenFail[key] = struct{}{}
				}
			} else {
				state.consecFail = 0
				if state.noteProgress(call.Function.Name, call.Function.Arguments, result.Output, kind, tool) {
					stepProgress = true
				}
			}
			tm := llm.Message{
				Role:       llm.RoleTool,
				Content:    content,
				ToolCallID: call.ID,
			}
			msgs = append(msgs, tm)
			_ = rec.Message(ctx, tm)
			if kind == tools.ReadOnly {
				lastReadOnly = len(msgs) - 1
			}
			if call.Function.Name == "run_shell" && result.IsError {
				state.shellFail = true
			}
		}
		if err := cfg.lost(); err != nil {
			return err // before the model says that all is done
		}
		if sameFails >= sameFailStop {
			if d := state.did.last("run_shell"); d.what != "" {
				state.stuckOn = "This command failed the same way " + strconv.Itoa(sameFails) + " times: " + d.what + ". It ended with " + d.result
			}
			return fmt.Errorf("%w %d times", ErrSameFailure, sameFails)
		}
		if stepProgress {
			state.stall = 0
		} else if state.stall++; state.stall >= stallLimit {
			return ErrStalled
		}
		if state.planApproved && (cfg.RequirePlan || cfg.Intent == "act" || cfg.Intent == "build") {
			if stepReadOnly > 0 && stepOther == 0 {
				state.postPlanReads++
				if cfg.Task == "docs" && !state.wroteFile && state.postPlanReads == postPlanDocsAt && !state.docsWriteNoted {
					state.docsWriteNoted = true
					nudge := llm.Message{Role: llm.RoleSystem, Content: docsPlannedWriteNote(state.planFiles)}
					msgs = append(msgs, nudge)
					_ = rec.Message(ctx, nudge)
				}
				if state.postPlanReads == postPlanNoteAt {
					nudge := llm.Message{Role: llm.RoleSystem, Content: PostPlanNote}
					msgs = append(msgs, nudge)
					_ = rec.Message(ctx, nudge)
				}
				if state.postPlanReads >= postPlanForceAt {
					state.forceMutating = true
				}
			} else if stepOther > 0 {
				state.postPlanReads = 0
				state.forceMutating = false
			}
		}
		if cfg.Task == "docs" && state.wroteFile && !state.exportedDoc {
			state.docsExportWait++
			if state.docsExportWait == docsExportNoteAt && !state.docsExportNoted {
				state.docsExportNoted = true
				nudge := llm.Message{Role: llm.RoleSystem, Content: DocsExportNote}
				msgs = append(msgs, nudge)
				_ = rec.Message(ctx, nudge)
			}
			if state.docsExportWait >= docsExportForceAt {
				state.forceExport = true
			}
		} else if state.exportedDoc {
			state.docsExportWait = 0
			state.forceExport = false
		}
		if cfg.TryFirst {
			// Reading is counted until the first change, and never ends the turn.
			if stepReadOnly > 0 && stepOther == 0 && !state.acted {
				if state.explore++; state.explore == cfg.ExploreBudget && lastReadOnly >= 0 {
					msgs[lastReadOnly].Content += "\n\n" + cfg.ExploreNote
				}
			}
			continue
		}
		prePlanEvery := !state.planApproved && (cfg.RequirePlan || cfg.Intent == "act" || cfg.Intent == "build")
		if prePlanEvery && (stepReadOnly > 0 || stepOther > 0) {
			state.explore++
			if cfg.ExploreBudget > 0 && state.explore >= cfg.ExploreBudget && cfg.ExploreNote != "" && lastReadOnly >= 0 {
				msgs[lastReadOnly].Content += "\n\n" + exploreNote(cfg, state.sourceReads)
				state.noteSent = true
			}
			if noteWasSent {
				state.readonlyAfterNote++
				if state.readonlyAfterNote >= hardStopAfter(cfg, state.sourceReads) {
					state.toolsGone = true
				}
			}
		} else if stepOther > 0 {
			state.explore = 0
		} else if stepReadOnly > 0 && (!cfg.RequirePlan || !state.planApproved) {
			state.explore++
			if cfg.ExploreBudget > 0 && state.explore >= cfg.ExploreBudget && cfg.ExploreNote != "" && lastReadOnly >= 0 {
				msgs[lastReadOnly].Content += "\n\n" + exploreNote(cfg, state.sourceReads)
				state.noteSent = true
			}
			if noteWasSent {
				state.readonlyAfterNote++
				if state.readonlyAfterNote >= hardStopAfter(cfg, state.sourceReads) {
					state.toolsGone = true
				}
			}
		}
	}
	// Group 3c/6b: the step-limit note is an internal instruction, not the
	// user's words. The model request keeps the historical user-role message
	// (the frozen Batch-2 terminal recording pins those bytes), but the stored
	// transcript carries it as a SYSTEM note, so the web and REPL render it as
	// a system note and no user message/count is invented.
	msgs = append(msgs, llm.Message{Role: llm.RoleUser, Content: MaxStepsNote})
	_ = rec.Message(ctx, llm.Message{Role: llm.RoleSystem, Content: MaxStepsNote})
	_, maxTok, elide, prepErr := PrepareCall(cfg.Client, msgs, nil, cfg.Intent)
	if errors.Is(prepErr, ErrContextOverflow) {
		msgs, userIdx = cfg.compact(msgs, userIdx, task, state)
		_, maxTok, elide, prepErr = PrepareCall(cfg.Client, msgs, nil, cfg.Intent)
	}
	if prepErr != nil {
		return prepErr
	}
	if cfg.Trace && elide.Count > 0 {
		fmt.Fprintln(cfg.Err, FormatElide(elide, cfg.Client.ContextWindow()))
	}
	busy := startBusy(cfg, "agent-summary", "thinking")
	t0 := time.Now()
	msg, usage, err := cfg.completeWithModelStatus(ctx, msgs, nil, llm.ChatOptions{
		Thinking: false, Temperature: temp, MaxTokens: maxTok, Trace: cfg.CallTrace,
		OnProgress: func(p llm.Progress) { busy.SetLabel(ProgressLabel("thinking", p)) },
	})
	busy.Stop()
	if err != nil {
		if cfg.Trace {
			fmt.Fprintln(cfg.Err, "max-steps summary:", err)
		}
	} else {
		st.Steps++
		st.noteModel(time.Since(t0))
		st.PromptTokens += usage.PromptTokens
		st.CachedTokens += usage.CachedTokens
		st.CompletionTokens += usage.CompletionTokens
		if usage.PromptTokens > 0 {
			st.LastPromptTokens = usage.PromptTokens
		}
		text := trimLeadingBlanks(msg.Content)
		if strings.TrimSpace(text) != "" {
			if state.printedBlock && cfg.Sink != nil {
				fmt.Fprintln(cfg.Out)
			}
			emit(cfg, event.AnswerEnded{Text: text, Kind: event.AnswerFinal})
			state.closed = true
			final := llm.Message{Role: llm.RoleAssistant, Content: text}
			msgs = append(msgs, final)
			_ = rec.Message(ctx, final)
		}
	}
	return ErrMaxSteps
}

// namedPreview appends the write roots the request named, so the forced
// confirmation shows everything the turn will allow.
func namedPreview(preview string, roots []string) string {
	if len(roots) == 0 {
		return preview
	}
	line := "write roots named by the request: " + strings.Join(roots, ", ")
	if strings.TrimSpace(preview) == "" {
		return line
	}
	return strings.TrimRight(preview, "\n") + "\n" + line
}

// The optional sink capabilities below are implemented by the terminal
// frontend. A sink that does not implement them simply omits the line: a nil
// sink is silent, and the core never formats terminal bytes itself.

func sinkNarration(cfg Config, text string, block bool) {
	if s, ok := cfg.Sink.(interface{ Narration(string, bool) }); ok {
		s.Narration(text, block)
	}
}

func sinkWarnLine(cfg Config, text string) {
	if s, ok := cfg.Sink.(interface{ WarnLine(string) }); ok {
		s.WarnLine(text)
		return
	}
	if cfg.Sink != nil {
		cfg.Sink.Emit(event.Notice{Level: event.LevelWarn, Text: text})
	}
}

func sinkWarnCall(cfg Config, summary string) {
	if s, ok := cfg.Sink.(interface{ WarnCall(string) }); ok {
		s.WarnCall(summary)
	}
}

func sinkPlainErr(cfg Config, text string) {
	if s, ok := cfg.Sink.(interface{ PlainErr(string) }); ok {
		s.PlainErr(text)
	}
}

// toolModeName is the trace/frame mode label of one action kind.
func toolModeName(kind tools.ActionKind) string {
	switch kind {
	case tools.ReadOnly:
		return "readonly"
	case tools.Mutating:
		return "mutating"
	case tools.Plan:
		return "plan"
	case tools.Final:
		return "final"
	}
	return "unknown"
}

// toolTraceArgs is the short argument text the trace shows: for run_shell the
// command string, empty for non-shell tools.
func toolTraceArgs(call llm.ToolCall) string {
	if call.Function.Name != "run_shell" {
		return ""
	}
	var args struct {
		Cmd     string `json:"cmd"`
		Command string `json:"command"`
	}
	if err := json.Unmarshal([]byte(call.Function.Arguments), &args); err != nil {
		return ""
	}
	if strings.TrimSpace(args.Cmd) != "" {
		return args.Cmd
	}
	return args.Command
}

// approvalRefusedReason is the row reason of a call the user refused at the
// approval prompt, with the reason they typed when there is one.
func approvalRefusedReason(typed string) string {
	if typed = strings.TrimSpace(typed); typed != "" {
		return "approval refused: " + typed
	}
	return "approval refused"
}

// shellOKKey identifies a run_shell call for the repeated-success rule: the
// command with its whitespace normalized outside quotes, and the directory it runs in.
func shellOKKey(action tools.Action, g *safety.Guard) string {
	cmd, _ := commandOf(action)
	key := foldSpace(cmd) + "\x00" + actionCwd(action, g)
	if a, ok := action.(interface{ AccessKey() string }); ok {
		key += "\x00" + a.AccessKey()
	}
	return key
}
