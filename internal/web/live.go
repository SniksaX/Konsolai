package web

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/pictures"
	"github.com/SniksaX/Konsolai/internal/redact"
	"github.com/SniksaX/Konsolai/internal/sandbox"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/team"
	"github.com/SniksaX/Konsolai/internal/tools"
	"github.com/SniksaX/Konsolai/internal/trace"
	"github.com/SniksaX/Konsolai/internal/turn"
)

const ringMax = 4096

type frame struct {
	id   uint64
	typ  string
	data []byte
	// of names whose state this is. A newer one of the same takes its place.
	of string
}

type liveTurn struct {
	id         string
	session    string
	workspace  string
	cancel     context.CancelFunc
	startedAt  time.Time
	finishedAt time.Time
	intent     string
	model      string
	// progress is the live model/tool progress the discovery routes publish.
	// The live-visibility layer fills it; nil keeps the documented zero value.
	progress activeProgressPointer
	// policy is the page approval-mode policy of the running turn (G1): the
	// web layer switches it when the session's mode changes while the turn runs.
	// modeBeforeStart holds a switch that arrived before runTurn installed the
	// policy, so the turn still starts in the requested mode.
	policy          *interaction.Policy
	modeBeforeStart *bool
	// baseActionSeq/baseChangeSeq are the newest stored Seq values before this
	// turn started, so the turn_ended fallback summary reports only the rows
	// this turn recorded.
	baseActionSeq int
	baseChangeSeq int
	// userSeq is the stored user message of the turn, 0 without one.
	userSeq int
	// team is who does the turn, nil for a normal one.
	team *liveTeam
	// teamID is the team of the conversation, or 0. It is also there when no team does
	// the turn, such as one that only starts the app.
	teamID int64

	mu     sync.Mutex
	frames []frame
	nextID uint64
	// evicted is the id of the newest frame that the ring lost.
	evicted   uint64
	subs      map[chan struct{}]struct{}
	done      bool
	exit      int
	cancelled bool
	// closed says that nothing may be asked anymore: the server stops.
	closed  bool
	pending map[string]*pendingQuestion
	// waited is how long the answered questions stood open.
	waited  time.Duration
	cancelC chan struct{}
	// scoutStop stops one running scout of the turn (v0.8); nil while the
	// turn offers no scouts.
	scoutStop func(agent string) bool
	// scoutRename renames one agent of the session (v0.9.0); nil while the
	// turn offers no scouts.
	scoutRename func(agent, name string) (string, error)
	// scoutMessage sends one follow-up message to an agent of this turn (the
	// agent chat, group 3e); nil while the turn offers no scouts.
	scoutMessage func(agent, text string) error
	// tryFirst says that the turn works in the sandbox first and asks at the
	// end; nil until the core has decided.
	tryFirst *bool
}

// activeTurnJSON is the discovery view of the one running turn. It is served by
// GET /api/turns/active and embedded as active_turn in the bootstrap and in the
// owning session's detail, so a reattaching page can rebuild its live state.
type activeTurnJSON struct {
	TurnID    string `json:"turn_id"`
	SessionID string `json:"session_id"`
	Workspace string `json:"workspace"`
	Status    string `json:"status"`
	StartedAt string `json:"started_at"`
	// UserSeq is the seq of the stored user message the turn answers, so a page
	// finds the stored rows of the running turn. Absent without one.
	UserSeq         int                  `json:"user_seq,omitempty"`
	Intent          string               `json:"intent"`
	Model           string               `json:"model"`
	PendingQuestion json.RawMessage      `json:"pending_question"`
	LastEventID     uint64               `json:"last_event_id"`
	ModelState      activeModelStateJSON `json:"model_state"`
	RunningTools    []runningToolJSON    `json:"running_tools"`
	// Plan and PlanProgress are the approved plan and its reported steps
	// (v0.8.3), next to pending_question, so the to-do panel survives a
	// reload and shows in a second tab. Absent until a step was reported.
	Plan         *activePlanJSON `json:"plan,omitempty"`
	PlanProgress []planStepJSON  `json:"plan_progress,omitempty"`
	// TryFirst is the data of the last turn_flow frame. Absent until known.
	TryFirst *bool `json:"try_first,omitempty"`
	// WaitedMS is how long the turn has waited for the user, an open question
	// included. It is no part of the turn's time.
	WaitedMS int64 `json:"waited_ms,omitempty"`
}

// newTurn builds the turn state. The caller registers it as the active turn
// under turnMu before starting runTurn, so a turn that finishes at once can
// never leave a stale active pointer behind.
func (s *Server) newTurn(ctx context.Context, sessionID, workspace string, req TurnRequest) (*liveTurn, context.Context) {
	tctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	model := strings.TrimPrefix(req.Model, EntryPrefix)
	if model == "" {
		model = s.mainModelID()
	}
	lt := &liveTurn{
		id: randomID(), session: sessionID, workspace: workspace, cancel: cancel,
		startedAt: time.Now().UTC(),
		intent:    req.Intent, model: model, team: req.live, teamID: req.Team,
		subs: map[chan struct{}]struct{}{}, cancelC: make(chan struct{}),
	}
	if lt.team != nil {
		lt.team.lt = lt
	}
	s.snapshotTurnBaseline(ctx, lt)
	if req.ReuseUserMessage && s.opts.Sessions != nil {
		// It is stored by now, and nothing of the answer is.
		if last, _, err := s.opts.Sessions.LoadMessagesPage(ctx, sessionID, 1, 0); err == nil && len(last) == 1 && last[0].Role == "user" {
			lt.userSeq = last[0].Seq
		}
	}
	return lt, tctx
}

// runTurn runs one turn on the shared core and closes its stream. Every path
// ends with exactly one turn_ended frame, then stream_closed, and frees the
// active slot, so a page can never be left without a terminal frame.
func (s *Server) runTurn(tctx context.Context, req TurnRequest, lt *liveTurn) {
	req.SessionID = lt.session
	req.CWD = lt.workspace
	req.TurnID = lt.id
	sink := &webSink{server: s, turn: lt}
	// The page may pick "ask" or "all_safe" for one turn; an absent value keeps
	// the session's stored approval mode, then the process default. The
	// never-auto rules are inside the policy, so a per-turn mode cannot widen
	// them.
	approval := s.approvalModeForSession(tctx, lt.session, req.Approval)
	// The mode is mutable for the whole turn: publish the policy on the live turn
	// before the starter can ask its first question, and honour a switch that
	// arrived between the turn registration and this point.
	lt.mu.Lock()
	initialAllSafe := approval == "all_safe"
	if lt.modeBeforeStart != nil {
		initialAllSafe = *lt.modeBeforeStart
	}
	policy := NewInteractor(initialAllSafe, &webTransport{turn: lt})
	lt.policy = policy
	lt.mu.Unlock()
	req.AfterStop = lt.afterStop
	res, recovered := s.callStartTurn(tctx, req, sink, policy)
	tctx = context.WithoutCancel(tctx) // a stop is no reason to lose the end
	cancelled := lt.wasCancelled()
	end := sink.takeEnded()
	switch {
	case recovered != nil:
		// A panic in the turn goroutine must not kill the process or leave the
		// page without a terminal frame: log the stack and end the turn failed.
		s.logTurnPanic(lt, recovered)
		end = &turnEnd{status: event.StatusFailed, exitCode: 1, reason: "internal error"}
	case end == nil:
		// The starter returned without publishing a turn_ended (a pre-turn
		// configuration failure, for instance); synthesize the terminal frame so
		// the page always gets a status and exit code.
		end = &turnEnd{status: statusFor(res.ExitCode), exitCode: res.ExitCode}
	}
	if cancelled && (end.exitCode == 3 || end.exitCode == 130) {
		end.exitCode = 130
		end.status = event.StatusAborted
	}
	if end.status == event.StatusFailed && res.UseModel != nil {
		end.useModel, end.reason = res.UseModel, reasonWrongModel
	}
	end.goOn = (end.status == event.StatusFailed || end.exitCode == turn.ExitDoneWithWarnings) && res.GoOn
	s.keepUseModel(lt.session, end.useModel)
	if end.reason == "" && strings.TrimSpace(res.Reason) != "" {
		end.reason = sanitizeReason(res.Reason)
	}
	if end.reason == "" {
		end.reason = turnReason(end.exitCode, cancelled, sink.errorText())
	}
	s.persistTurnReason(tctx, lt.session, end.status, end.reason)
	if end.status == event.StatusFailed {
		s.logTurnFailure(lt, end.reason, sink.errorText())
	}
	endLevel := trace.LevelInfo
	if end.status == "failed" {
		endLevel = trace.LevelError
	} else if end.status == "aborted" || end.status == "refused" || end.status == event.StatusDoneWithWarnings {
		endLevel = trace.LevelWarn
	}
	// WEB-33 footer: the wall time of the turn (start of the turn to now) without
	// the time it waited for the user, never the model+tool sum; the token sums
	// come from the core's stats_ready payload (summed over every provider call
	// of the turn).
	// A finished turn never lasts 0 ms, which would mean that nothing measured it.
	end.durationMS = max(1, (time.Since(lt.startedAt) - lt.waitedFor()).Milliseconds())
	// The token footer sums the recorded llm_calls of this turn (the same source
	// the reloaded session detail uses). The stats_ready payload is a fallback
	// for a turn whose calls are not readable from the store.
	end.promptTokens, end.completionTokens = s.turnTokenTotals(tctx, lt.session)
	if end.promptTokens == 0 && end.completionTokens == 0 {
		if stats := sink.turnStats(); stats != nil {
			end.promptTokens = stats.PromptTokens
			end.completionTokens = stats.CompletionTokens
		}
	}
	trace.Log(endLevel, "turn", "end", "turn", lt.id, "session", lt.session, "status", end.status, "exit_code", end.exitCode, "reason", end.reason, "ms", end.durationMS)
	fallback := s.turnEndedFallback(tctx, lt, end, sink.sawAnswerText())
	end.start = res.Start
	if req.BringBack || req.StartApp {
		fallback = nil // the turn before has the answer
	}
	lt.publishEnded(end, fallback)
	if req.over != nil {
		defer func() { req.over <- res }() // the slot is free by then
	}
	// Free the session's active slot before the final frame is published: once a
	// client has seen stream_closed, a session stream request must already
	// answer 204 instead of replaying the finished turn.
	s.freeTurn(lt)
	lt.finish(end.exitCode)
	s.tellGeneral(tctx, lt, req, cancelled)
}

// callStartTurn runs the core with panic recovery: a turn goroutine must never
// take the process down or leave the active slot held.
func (s *Server) callStartTurn(tctx context.Context, req TurnRequest, sink event.Sink, ask interaction.Interactor) (res turn.Result, recovered any) {
	defer func() {
		if p := recover(); p != nil {
			recovered = p
		}
	}()
	return s.opts.StartTurn(tctx, req, sink, ask), nil
}

// logTurnPanic writes the panic and its stack to the server's (injectable) log.
func (s *Server) logTurnPanic(lt *liveTurn, value any) {
	stack := make([]byte, 64<<10)
	stack = stack[:runtime.Stack(stack, false)]
	trace.Error("turn", "panic recovered", "turn", lt.id, "session", lt.session, "panic", value, "stack", string(stack))
	logw := s.opts.LogWriter
	if logw == nil {
		logw = os.Stderr
	}
	fmt.Fprintf(logw, "konsolai web: turn %s panicked: %v\n%s\n", lt.id, value, debug.Stack())
}

// logTurnFailure writes to the terminal of the server why a turn failed. The page
// has only a short phrase; here stands what the core said last, without secrets.
func (s *Server) logTurnFailure(lt *liveTurn, reason, said string) {
	const most = 5
	lines := strings.Split(strings.TrimSpace(said), "\n")
	lines = lines[max(0, len(lines)-most):]
	text := sandbox.Visible(redact.String(sandbox.NoColors(strings.Join(lines, "\n"))))
	if text == "" {
		text = reason
	}
	fmt.Fprintf(s.configLogWriter(), "konsolai web: turn %s failed: %s\n", lt.id, strings.ReplaceAll(text, "\n", "\n  "))
}

// maxRetainedTurns bounds the finished turns whose rings stay replayable, so a
// reattaching page can still replay the turn it had open while memory stays
// bounded. Older finished turns answer 204 on ?turn=.
const maxRetainedTurns = 16

// registerTurnLocked makes one turn the active turn of its session. The caller
// holds turnMu.
func (s *Server) registerTurnLocked(lt *liveTurn) {
	if s.turns == nil {
		s.turns = map[string]*liveTurn{}
	}
	s.turns[lt.session] = lt
}

// fullLocked reports that no more turn can start. A team that waits for another one
// does nothing yet, so it takes no place of a chat. The line is not endless either:
// it has as many places as there are for turns. The caller holds turnMu.
func (s *Server) fullLocked() bool {
	waits := 0
	for _, lt := range s.turns {
		if lt.team != nil && lt.team.lineNow().State == team.RunQueued {
			waits++
		}
	}
	return waits >= s.maxTurns || len(s.turns)-waits >= s.maxTurns
}

// freeTurn removes the turn from its session's active slot and keeps it in the
// bounded recent ring for replay.
func (s *Server) freeTurn(lt *liveTurn) {
	s.turnMu.Lock()
	defer s.turnMu.Unlock()
	if current := s.turns[lt.session]; current == lt {
		delete(s.turns, lt.session)
	}
	lt.finishedAt = time.Now().UTC()
	s.recent = append(s.recent, lt)
	if len(s.recent) > maxRetainedTurns {
		s.recent = append([]*liveTurn(nil), s.recent[len(s.recent)-maxRetainedTurns:]...)
	}
}

// activeTurnsLocked returns the process's active turns in a stable order
// (oldest start first, turn id as the tie breaker). The caller holds turnMu.
func (s *Server) activeTurnsLocked() []*liveTurn {
	out := make([]*liveTurn, 0, len(s.turns))
	for _, lt := range s.turns {
		out = append(out, lt)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].startedAt.Equal(out[j].startedAt) {
			return out[i].id < out[j].id
		}
		return out[i].startedAt.Before(out[j].startedAt)
	})
	return out
}

// activeTurnByID returns the active turn with this id, or nil.
func (s *Server) activeTurnByID(id string) *liveTurn {
	s.turnMu.Lock()
	defer s.turnMu.Unlock()
	for _, lt := range s.turns {
		if lt.id == id {
			return lt
		}
	}
	return nil
}

// turnForStream returns the turn a ?turn= stream names: the active one or a
// retained finished one. It never returns a different turn.
func (s *Server) turnForStream(id string) *liveTurn {
	s.turnMu.Lock()
	defer s.turnMu.Unlock()
	for _, lt := range s.turns {
		if lt.id == id {
			return lt
		}
	}
	for i := len(s.recent) - 1; i >= 0; i-- {
		if s.recent[i].id == id {
			return s.recent[i]
		}
	}
	return nil
}

// idleTurn returns the one active turn when exactly one runs, otherwise the
// newest finished turn. A request for the process stream with several
// concurrent turns is ambiguous and answers no content.
func (s *Server) idleTurn() *liveTurn {
	s.turnMu.Lock()
	defer s.turnMu.Unlock()
	if len(s.turns) == 1 {
		for _, lt := range s.turns {
			return lt
		}
	}
	if len(s.turns) > 1 {
		return nil
	}
	if len(s.recent) > 0 {
		return s.recent[len(s.recent)-1]
	}
	return nil
}

// activeTurnCount reports how many turns run in this process.
func (s *Server) activeTurnCount() int {
	s.turnMu.Lock()
	defer s.turnMu.Unlock()
	return len(s.turns)
}

// reasonURL matches a URL-like token so a raw fallback reason cannot leak an
// endpoint, a connection string or a credential.
var reasonURL = regexp.MustCompile(`[A-Za-z][A-Za-z0-9+.-]*://\S+`)

const (
	reasonRemoteDeclined = "the remote model was declined"
	reasonDropped        = "The connection to the provider dropped and did not come back. The work so far stays."
	reasonSilent         = "the model server stopped responding"
	reasonUnreachable    = "the model server is unreachable"
	reasonUnavailable    = "the model server is not available right now"
	reasonOnlyThought    = "the model spent all its output on reasoning"
	reasonStayedHere     = "nothing was sent to the remote model, as you chose"
)

// turnReason is the short, sanitized reason carried by a failed or aborted
// turn_ended. A finished turn carries none.
func turnReason(exitCode int, cancelled bool, captured string) string {
	switch exitCode {
	case 0:
		return ""
	case 130:
		if cancelled {
			return "canceled by user"
		}
		return "canceled"
	case 3:
		if cancelled {
			return "canceled by user"
		}
		return "aborted"
	case 6:
		// A refusal has its own status. Only a no to a remote model needs words:
		// the turn did nothing, and no step says why.
		if said := classifyTurnError(captured); said == reasonStayedHere || said == reasonRemoteDeclined {
			return said
		}
		return ""
	}
	return classifyTurnError(captured)
}

// canGoOn tells from the stored reason of the last turn that only the connection
// to the model or its server failed, or that the model only thought, for a page that was
// loaded after it. A turn that ends in
// another way replaces or clears the reason.
func canGoOn(reason string) bool {
	if kept, ok := strings.CutPrefix(reason, keptAfterStop); ok { // the user kept the work of the turn
		return strings.HasPrefix(kept, "the connection to the provider dropped") || strings.HasPrefix(kept, reasonSilent) || strings.HasPrefix(kept, reasonUnreachable) || strings.HasPrefix(kept, reasonUnavailable) || strings.HasPrefix(kept, reasonOnlyThought)
	}
	return reason == reasonDropped || reason == reasonSilent || reason == reasonUnreachable || reason == reasonUnavailable || reason == reasonOnlyThought
}

// keptAfterStop begins the reason of a turn that stopped early and whose changes
// the user kept, see agent.ErrStoppedKept.
const keptAfterStop = "stopped early, and the changes were kept: "

// classifyTurnError maps the core's last error line to one short stable phrase.
// Anything unrecognized is sanitized and truncated: a reason never carries a
// URL, SQL, a connection string or a credential.
func classifyTurnError(captured string) string {
	lines := strings.Split(strings.TrimSpace(captured), "\n")
	line := ""
	for i := len(lines) - 1; i >= 0; i-- {
		if trimmed := strings.TrimSpace(lines[i]); trimmed != "" {
			line = trimmed
			break
		}
	}
	lower := strings.ToLower(line)
	switch {
	case strings.Contains(lower, "connection to the provider dropped"):
		return reasonDropped
	case strings.HasPrefix(lower, "konsolai: "+reasonUnavailable):
		return reasonUnavailable
	case strings.HasPrefix(lower, "konsolai: the daily limit of"):
		return dayLimitReason(line)
	case strings.Contains(lower, "all its output on reasoning"):
		return reasonOnlyThought
	case strings.Contains(lower, "nothing was sent to"):
		return reasonStayedHere
	case strings.Contains(lower, "remote use declined"), strings.Contains(lower, "remote confirmation"),
		strings.Contains(lower, "remote use refused"), strings.Contains(lower, "allow_remote is false"):
		return reasonRemoteDeclined
	case strings.Contains(lower, "stopped responding"), strings.Contains(lower, "idle timeout"):
		return reasonSilent
	case strings.Contains(lower, "cannot reach the model server"), strings.Contains(lower, "connection refused"),
		strings.Contains(lower, "connection reset"), strings.Contains(lower, "no such host"):
		return reasonUnreachable
	case strings.Contains(lower, "timed out"), strings.Contains(lower, "timeout"), strings.Contains(lower, "deadline exceeded"):
		return "the model call timed out"
	case strings.Contains(lower, "no answer"):
		return "the model returned no answer"
	case strings.Contains(lower, "propose_plan"):
		return "the model proposed no plan"
	case strings.Contains(lower, "stopped after") && strings.Contains(lower, "steps"):
		return "the step limit was reached"
	case strings.Contains(lower, "stopped:"):
		return "the task was not completed"
	case strings.Contains(lower, "aborted"):
		return "aborted"
	case strings.Contains(lower, "model server returned an error"):
		return "the model server returned an error"
	}
	return sanitizeReason(line)
}

// dayLimitReason keeps the first sentence, which has the numbers.
func dayLimitReason(line string) string {
	line, _, _ = strings.Cut(line, ". Nothing was sent")
	return sanitizeReason(line)
}

// sanitizeReason masks secrets, strips the core prefix and any URL, flattens the
// line and caps its length. It is the last line of defence for the turn_ended reason.
func sanitizeReason(line string) string {
	s := strings.TrimSpace(redact.String(line))
	s = strings.TrimPrefix(s, "konsolai: ")
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	s = reasonURL.ReplaceAllString(s, "<url>")
	s = strings.Map(func(r rune) rune {
		if r < 32 {
			return ' '
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	if runes := []rune(s); len(runes) > 120 {
		s = strings.TrimSpace(string(runes[:120])) + "..."
	}
	if s == "" {
		return "turn failed"
	}
	return s
}

// turnEnd is the terminal state of one turn before it is framed: the closed
// status and exit code plus a short sanitized reason for a failed or aborted
// turn.
type turnEnd struct {
	status   string
	exitCode int
	reason   string
	// WEB-33 footer facts: the turn's WALL duration without the user's answers
	// (not model+tool) and the token sums over every provider call, filled in
	// right before publishing.
	durationMS       int64
	promptTokens     int
	completionTokens int
	// start is how the user can start the app of the turn.
	start *tools.StartCommand
	// useModel is the model that would have served it.
	useModel *turn.UseModel
	// goOn says that only the connection to the model failed.
	goOn bool
}

// turnTokenTotals sums the recorded prompt/completion tokens over the newest
// turn's provider calls. A store error keeps zero (the footer then shows the
// stats_ready fallback or no tokens, never an invented value).
func (s *Server) turnTokenTotals(ctx context.Context, sessionID string) (prompt, completion int) {
	if s == nil || s.opts.Sessions == nil || sessionID == "" {
		return 0, 0
	}
	calls, err := s.opts.Sessions.ListLLMCalls(ctx, sessionID)
	if err != nil {
		return 0, 0
	}
	lastTurn := 0
	for _, call := range calls {
		if call.Turn > lastTurn {
			lastTurn = call.Turn
		}
	}
	for _, call := range calls {
		if call.Turn != lastTurn {
			continue
		}
		if call.PromptTokens != nil {
			prompt += *call.PromptTokens
		}
		if call.CompletionTokens != nil {
			completion += *call.CompletionTokens
		}
	}
	return prompt, completion
}

// turnEndedData is the wire payload of a turn_ended frame. The fallback fields
// are set only when the turn ended without a final assistant message; the text
// is built from recorded data (see fallback.go) and is never a model answer.
type turnEndedData struct {
	Status          string `json:"status"`
	ExitCode        int    `json:"exit_code"`
	Reason          string `json:"reason,omitempty"`
	FallbackSummary string `json:"fallback_summary,omitempty"`
	Generated       bool   `json:"generated,omitempty"`
	// BringBack says that the changes the user did not keep can come back.
	BringBack bool `json:"bring_back,omitempty"`
	// Start is how the user can start the app of the turn.
	Start *tools.StartCommand `json:"start,omitempty"`
	// UseModel is the one model that the server offers instead of the saved one.
	UseModel *turn.UseModel `json:"use_model,omitempty"`
	// GoOn says that only the connection to the model failed, and that the same
	// work can go on.
	GoOn bool `json:"go_on,omitempty"`
	// WEB-33: the footer values. duration_ms is the turn WALL time without the
	// time it waited for the user; the token fields are sums over the turn's
	// provider calls.
	DurationMS       int64 `json:"duration_ms,omitempty"`
	PromptTokens     int   `json:"prompt_tokens,omitempty"`
	CompletionTokens int   `json:"completion_tokens,omitempty"`
	// StartedAt is the server time of the frame (v0.8 live rows).
	StartedAt string `json:"started_at,omitempty"`
}

// publishEnded publishes the single turn_ended frame of the turn.
func (lt *liveTurn) publishEnded(end *turnEnd, fallback *answerFallbackJSON) {
	data := turnEndedData{Status: end.status, ExitCode: end.exitCode, Reason: end.reason,
		DurationMS: end.durationMS, PromptTokens: end.promptTokens, CompletionTokens: end.completionTokens,
		StartedAt: frameTime(), BringBack: turn.HasHeld(lt.session), Start: end.start, UseModel: end.useModel, GoOn: end.goOn}
	if fallback != nil {
		data.FallbackSummary = fallback.Text
		data.Generated = fallback.Generated
	}
	payload, err := json.Marshal(map[string]any{
		"version": event.Version, "type": "turn_ended", "data": data,
	})
	if err != nil {
		return
	}
	lt.publish("turn_ended", payload)
}

// finish publishes the final stream_closed frame and closes the turn. The done
// flag and the terminal frame become visible in the same critical section, so a
// page that opens the stream in that instant always sees the terminal frame
// before the connection ends.
func (lt *liveTurn) finish(code int) {
	lt.mu.Lock()
	if lt.done {
		lt.mu.Unlock()
		return
	}
	lt.done = true
	lt.exit = code
	data, _ := json.Marshal(map[string]any{"exit_code": code, "status": statusFor(code)})
	subs := lt.appendLocked("stream_closed", data)
	lt.mu.Unlock()
	notifySubs(subs)
	close(lt.cancelC)
	lt.stop(false)
}

// markCancelled records the user's stop request so the end frame reports the
// cancellation even when the core exits with its generic abort code.
func (lt *liveTurn) markCancelled() { lt.stop(true) }

// stop ends the running round. After a stop by the user the turn can still ask
// about the work so far; any other stop ends it for good.
func (lt *liveTurn) stop(byUser bool) {
	lt.mu.Lock()
	if byUser {
		lt.cancelled = true
	} else {
		lt.closed = true
	}
	cancel := lt.cancel
	lt.mu.Unlock()
	cancel()
}

// afterStop gives the turn a new context after a stop by the user. The question
// stays on the page until he answers it.
func (lt *liveTurn) afterStop(bool) (context.Context, bool) {
	lt.mu.Lock()
	defer lt.mu.Unlock()
	if !lt.cancelled || lt.closed {
		return nil, false
	}
	ctx, cancel := context.WithCancel(context.Background())
	lt.cancel = cancel
	return ctx, true
}

func (lt *liveTurn) wasCancelled() bool {
	lt.mu.Lock()
	defer lt.mu.Unlock()
	return lt.cancelled
}

func statusFor(code int) string {
	switch code {
	case 0:
		return "finished"
	case 3, 130:
		return "aborted"
	case 6:
		return "refused"
	case 7:
		// Stopped after the turn's last check passed (turn.ExitDoneWithWarnings).
		return event.StatusDoneWithWarnings
	default:
		return "failed"
	}
}

// publish appends one frame to the ring and wakes the live subscribers.
func (lt *liveTurn) publish(typ string, data []byte) {
	lt.mu.Lock()
	subs := lt.appendLocked(typ, data)
	lt.mu.Unlock()
	notifySubs(subs)
}

// publishState publishes the newest state of one owner.
func (lt *liveTurn) publishState(typ, of string, data []byte) {
	lt.mu.Lock()
	subs := lt.appendStateLocked(typ, of, data)
	lt.mu.Unlock()
	notifySubs(subs)
}

// appendLocked appends one frame to the ring and returns the subscribers to
// wake. The id is monotonic: after the ring evicts the oldest frames the ids
// never repeat, so a reconnecting page can dedupe and resume by Last-Event-ID.
func (lt *liveTurn) appendLocked(typ string, data []byte) []chan struct{} {
	return lt.appendStateLocked(typ, "", data)
}

// appendStateLocked is appendLocked for a frame that can be a state. A new state says all
// that the one before of the same owner said, so the ring keeps only the newest.
func (lt *liveTurn) appendStateLocked(typ, of string, data []byte) []chan struct{} {
	lt.nextID++
	if typ == teamRunFrame || of != "" {
		lt.frames = slices.DeleteFunc(lt.frames, func(f frame) bool { return f.typ == typ && f.of == of })
	}
	lt.frames = append(lt.frames, frame{id: lt.nextID, typ: typ, data: data, of: of})
	if !quietFrame(typ) {
		trace.Info("sse", "frame", "turn", lt.id, "type", typ, "seq", lt.nextID)
	}
	if over := len(lt.frames) - ringMax; over > 0 {
		lt.evicted = lt.frames[over-1].id
		lt.frames = lt.frames[over:]
	}
	subs := make([]chan struct{}, 0, len(lt.subs))
	for ch := range lt.subs {
		subs = append(subs, ch)
	}
	return subs
}

// quietFrame is a frame type the core emits several times per second (spinner
// state, model phase, streamed text and tool output); tracing each one buried
// the tool, provider and turn lines (0.7.1 A17).
func quietFrame(typ string) bool {
	switch typ {
	case "busy", "model_status", "text_delta", "reasoning_delta", "tool_output", "agent_now", teamRunFrame:
		return true
	}
	return false
}

func notifySubs(subs []chan struct{}) {
	for _, ch := range subs {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

// questionFields is the question object both a question frame and the active
// turn API's pending_question carry.
func questionFields(p *pendingQuestion) map[string]any {
	choices := make([]map[string]string, 0, len(p.q.Choices))
	for _, c := range p.q.Choices {
		choices = append(choices, map[string]string{"label": p.q.Label(c), "decision": string(c)})
	}
	fields := map[string]any{
		"question_id": p.id, "kind": p.q.Kind.String(), "title": p.q.Title, "detail": p.q.Detail,
		"choices": choices, "default": string(p.q.Default),
	}
	if len(p.q.Options) > 0 {
		// The option texts of a clarifying question or the groups of a
		// keep_files question; absent for every other kind.
		fields["options"] = p.q.Options
	}
	if p.q.Diff != "" {
		// The question at the end of a try-first turn carries what it is about.
		fields["diff"] = p.q.Diff
	}
	if p.q.Plain {
		fields["plain"] = true
	}
	// The same as detail, as facts. Both are the real text and never masked.
	if p.q.Review != nil {
		fields["review"] = p.q.Review
		if diff := p.q.Diff + p.q.Review.ExtraDiff; diff != "" {
			fields["diff"] = diff
		}
	}
	if len(p.q.Matters) > 0 {
		fields["matters"] = p.q.Matters
	}
	if p.q.Access != nil {
		fields["access"] = p.q.Access
	}
	if p.q.Plan != nil {
		fields["plan"] = p.q.Plan
	}
	if p.q.App != nil {
		fields["app"] = p.q.App
	}
	if p.q.Teams != nil {
		fields["teams"] = p.q.Teams
	}
	if p.q.Shared != nil {
		fields["shared"] = p.q.Shared
	}
	return fields
}

// view snapshots the discovery fields of the running turn.
func (lt *liveTurn) view() activeTurnJSON {
	lt.mu.Lock()
	pending := lt.pendingQuestionJSONLocked()
	lastEventID := lt.nextID
	tryFirst := lt.tryFirst
	lt.mu.Unlock()
	now := time.Now()
	progress := lt.progress.Load()
	state, tools := activeStateSnapshot(progress, lt.startedAt, now)
	plan, steps := progress.planSnapshot()
	return activeTurnJSON{
		Plan: plan, PlanProgress: steps,
		TurnID: lt.id, SessionID: lt.session, Workspace: lt.workspace, Status: "running",
		StartedAt: lt.startedAt.UTC().Format(time.RFC3339), UserSeq: lt.userSeq,
		Intent: lt.intent, Model: lt.model,
		PendingQuestion: pending,
		LastEventID:     lastEventID,
		ModelState:      state,
		RunningTools:    tools,
		TryFirst:        tryFirst,
		WaitedMS:        lt.waitedFor().Milliseconds(),
	}
}

// waitedFor is how long the turn has waited for the user's answers until now.
func (lt *liveTurn) waitedFor() time.Duration {
	lt.mu.Lock()
	defer lt.mu.Unlock()
	waited := lt.waited
	for _, p := range lt.pending {
		if p.waits() {
			return waited + time.Since(p.since) // at most one is open
		}
	}
	return waited
}

func (lt *liveTurn) pendingQuestionJSONLocked() json.RawMessage {
	// At most one core question is open at a time; picking the lowest id keeps
	// the view stable if an adapter ever publishes two.
	var chosen *pendingQuestion
	for _, p := range lt.pending {
		if chosen == nil || p.id < chosen.id {
			chosen = p
		}
	}
	if chosen == nil {
		return nil
	}
	payload, _ := json.Marshal(questionFields(chosen))
	return payload
}

// activeTurnViews snapshots every active turn for GET /api/turns/active and
// the bootstrap's active_turns list, without those of teams, which have their own
// list. It is never nil: an idle process answers an empty list.
func (s *Server) activeTurnViews() []activeTurnJSON {
	s.turnMu.Lock()
	defer s.turnMu.Unlock()
	turns := s.activeTurnsLocked()
	out := make([]activeTurnJSON, 0, len(turns))
	for _, lt := range turns {
		if lt.teamID == 0 {
			out = append(out, lt.view())
		}
	}
	return out
}

// activeTurnView is the oldest running turn, or nil when the process is idle.
// It keeps the single-turn helpers (history management guards, command API)
// working on the concurrent surface.
func (s *Server) activeTurnView() *activeTurnJSON {
	s.turnMu.Lock()
	defer s.turnMu.Unlock()
	turns := s.activeTurnsLocked()
	if len(turns) == 0 {
		return nil
	}
	view := turns[0].view()
	return &view
}

// activeTurnForSession is the running turn when it belongs to the session.
// runningTurnForSession returns this process's running turn for one session, or
// nil when that session is idle. The turn manager owns the map, so the page
// selectors can reach exactly the turn they change.
func (s *Server) runningTurnForSession(sessionID string) *liveTurn {
	s.turnMu.Lock()
	defer s.turnMu.Unlock()
	return s.turns[sessionID]
}

// setTurnApprovalMode switches one running turn's page approval mode (G1). The
// switch is recorded even before the turn's policy exists, and applied
// immediately once it does; the policy's mutex makes the change safe against
// the turn goroutine's concurrent question decisions. It never answers the
// question that is already pending: the new mode governs the next one.
func (s *Server) setTurnApprovalMode(lt *liveTurn, allSafe bool) {
	if lt == nil {
		return
	}
	lt.mu.Lock()
	lt.modeBeforeStart = &allSafe
	policy := lt.policy
	lt.mu.Unlock()
	if policy != nil {
		policy.SetMode(allSafe)
	}
}

func (s *Server) activeTurnForSession(sessionID string) *activeTurnJSON {
	s.turnMu.Lock()
	defer s.turnMu.Unlock()
	lt := s.turns[sessionID]
	if lt == nil {
		return nil
	}
	view := lt.view()
	return &view
}

type webSink struct {
	server *Server
	turn   *liveTurn
	mu     sync.Mutex
	ended  *turnEnd
	errBuf []byte
	// answerEmitted records that the turn published non-empty answer text (the
	// streamed answer or the final answer), so the turn_ended fallback summary
	// is only built when the turn produced no answer at all.
	answerEmitted bool
	// stats is the last stats_ready payload: the core sums the prompt and
	// completion tokens over EVERY provider call of the turn, so the footer
	// reads the sums from here (never 0 when the calls reported usage).
	stats *event.Stats
	// calls remembers each tool call's raw arguments from the model_call
	// event, so tool_started and tool_rejected can carry the same target and
	// link path as the stored action (0.7.1 A5).
	calls map[string]event.ToolCallBlock
	// streams holds the unmasked tail of each running tool's output until the
	// next chunk or the end, so a secret split across chunks is masked.
	streams map[string]*redact.Stream
	// idle holds each stream's quiet-spell flush timer (streamIdleFlush).
	idle map[string]*idleFlush
	// emitMu orders the turn's frames with the idle flush: a held tail sent by
	// its timer never interleaves with a frame the turn emits.
	emitMu sync.Mutex
}

// rememberCalls records the tool calls of one model call by agent and id.
func (w *webSink) rememberCalls(agent string, blocks []event.ToolCallBlock) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.calls == nil {
		w.calls = map[string]event.ToolCallBlock{}
	}
	for _, block := range blocks {
		if block.ID != "" {
			w.calls[toolKey(agent, block.ID)] = block
		}
	}
}

// callArguments is the remembered raw arguments of one tool call, capped.
func (w *webSink) callArguments(agent, id string) (string, bool) {
	w.mu.Lock()
	block, ok := w.calls[toolKey(agent, id)]
	w.mu.Unlock()
	if !ok {
		return "", false
	}
	return frameArguments(block.Arguments), true
}

// callView is the display form of one live tool call: from the recorded
// model_call arguments, else from the short argument summary the event has.
func (w *webSink) callView(agent, id, tool, args string) toolView {
	w.mu.Lock()
	block, ok := w.calls[toolKey(agent, id)]
	w.mu.Unlock()
	if ok {
		return toolCallView(tool, []byte(block.Arguments), w.turn.workspace)
	}
	if tool == "run_shell" && strings.TrimSpace(args) != "" {
		return toolView{Target: displayCommand(args, w.turn.workspace)}
	}
	return toolView{}
}

// withFrameFields merges extra keys into a marshalled event's data object.
func withFrameFields(raw []byte, fields map[string]any) []byte {
	var env map[string]json.RawMessage
	if err := json.Unmarshal(raw, &env); err != nil {
		return raw
	}
	data := map[string]any{}
	if len(env["data"]) > 0 {
		if err := json.Unmarshal(env["data"], &data); err != nil {
			return raw
		}
	}
	for key, value := range fields {
		data[key] = value
	}
	encoded, err := json.Marshal(data)
	if err != nil {
		return raw
	}
	env["data"] = encoded
	out, err := json.Marshal(env)
	if err != nil {
		return raw
	}
	return out
}

// maxCapturedError bounds the turn's captured error text.
const maxCapturedError = 8 << 10

// Write captures the core's error lines for this turn (the runner's Err writer
// is bound to the sink), so turn_ended can carry a reason instead of only an
// exit code. It never fails and never blocks the turn.
func (w *webSink) Write(p []byte) (int, error) {
	w.mu.Lock()
	w.errBuf = append(w.errBuf, p...)
	if len(w.errBuf) > maxCapturedError {
		w.errBuf = append([]byte(nil), w.errBuf[len(w.errBuf)-maxCapturedError:]...)
	}
	w.mu.Unlock()
	return len(p), nil
}

// errorText returns the captured error text of this turn.
func (w *webSink) errorText() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return string(w.errBuf)
}

func (w *webSink) WantsPlanEvents() bool { return true }

// TryFirst takes the core's word whether the turn works in the sandbox first and
// asks at the end. The page hears of it when it changes.
func (w *webSink) TryFirst(on bool) {
	w.emitMu.Lock()
	defer w.emitMu.Unlock()
	data, _ := json.Marshal(map[string]any{
		"version": event.Version, "type": "turn_flow", "data": map[string]any{"try_first": on},
	})
	lt := w.turn
	lt.mu.Lock()
	if lt.tryFirst != nil && *lt.tryFirst == on {
		lt.mu.Unlock()
		return
	}
	lt.tryFirst = &on
	subs := lt.appendLocked("turn_flow", data)
	lt.mu.Unlock()
	notifySubs(subs)
}

// takeEnded returns the turn_ended the core published, and forgets it. The
// server publishes it itself once it knows the reason and the final exit code,
// so exactly one terminal frame reaches the ring.
func (w *webSink) takeEnded() *turnEnd {
	w.mu.Lock()
	defer w.mu.Unlock()
	end := w.ended
	w.ended = nil
	return end
}

// sawAnswerText reports whether the turn published non-empty answer text.
func (w *webSink) sawAnswerText() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.answerEmitted
}

// turnStats returns the last stats_ready payload of the turn (nil when the
// turn ended before the core emitted one).
func (w *webSink) turnStats() *event.Stats {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.stats
}

func (w *webSink) recordEnded(e event.TurnEnded) {
	w.mu.Lock()
	if w.ended == nil {
		w.ended = &turnEnd{status: e.Status, exitCode: e.ExitCode}
	}
	w.mu.Unlock()
}

func (w *webSink) Emit(e event.Event) {
	w.emitMu.Lock()
	defer w.emitMu.Unlock()
	switch typed := e.(type) {
	case event.ToolOutput:
		for _, masked := range w.maskToolOutput(typed) {
			w.emit(masked)
		}
		return
	case event.ToolFinished:
		if rest, ok := w.flushToolOutput(typed.Agent, typed.ID); ok {
			w.emit(rest)
		}
	case event.TurnEnded:
		for _, rest := range w.flushAllToolOutput() {
			w.emit(rest)
		}
	}
	w.emit(maskLiveEvent(e))
}

// emit publishes one event whose free text is already masked.
func (w *webSink) emit(e event.Event) {
	switch typed := e.(type) {
	case event.TurnStarted:
		if w.turn.session != "" {
			// The turn belongs to the session the server resolved before the run,
			// so the opening frame names it for the page.
			typed.Session = w.turn.session
			e = typed
		}
	case event.AnswerEnded:
		// Both kinds carry the answer text: the streamed path closes with
		// AnswerStream and the agent's finish path with AnswerFinal. Any
		// non-empty text means the turn answered, so no fallback is invented.
		if strings.TrimSpace(typed.Text) != "" {
			w.mu.Lock()
			w.answerEmitted = true
			w.mu.Unlock()
		}
	case event.StatsReady:
		stats := typed.Stats
		w.mu.Lock()
		w.stats = &stats
		w.mu.Unlock()
	case event.TurnEnded:
		w.recordEnded(typed)
		return
	case event.ModelStatus:
		// The live-visibility producer feeds the discovery snapshot: the page's
		// running indicator reads the same phase/token state from
		// GET /api/turns/active.
		w.turn.updateProgress(func(p *activeProgress) { p.setPhase(typed.Phase, typed.Tokens) })
	case event.ToolStarted:
		traceToolStarted(w.turn.id, w.turn.workspace, typed)
		w.turn.updateProgress(func(p *activeProgress) {
			p.startTool(runningToolJSON{ID: toolKey(typed.Agent, typed.ID), Tool: typed.Tool, Summary: typed.Summary,
				Description: typed.Description, StartedAt: time.Now().UTC().Format(time.RFC3339), Agent: typed.Agent})
		})
	case event.ToolOutput:
		w.turn.updateProgress(func(p *activeProgress) {
			p.updateTool(toolKey(typed.Agent, typed.ID), func(t *runningToolJSON) {
				t.Output, t.Truncated = appendLiveOutput(t.Output, typed.Delta, typed.Truncated)
			})
		})
	case event.ToolRejected:
		traceToolRejected(w.turn.id, typed)
	case event.ToolFinished:
		traceToolFinished(w.turn.id, typed)
		w.turn.updateProgress(func(p *activeProgress) { p.finishTool(toolKey(typed.Agent, typed.ID)) })
	case event.PlanShown:
		w.turn.updateProgress(func(p *activeProgress) { p.showPlan(typed.Plan) })
	case event.PlanProgress:
		at := frameTime()
		w.turn.updateProgress(func(p *activeProgress) { p.reportStep(typed, at) })
	}
	data, err := event.Marshal(e)
	if err != nil {
		return
	}
	switch typed := e.(type) {
	case event.AgentNow:
		w.turn.publishState(event.Type(e), typed.Agent, data)
		return
	case event.TurnStarted:
		// The server's own start time lets a reloaded or reattached page keep
		// the running clock (0.7.1 A8).
		if !w.turn.startedAt.IsZero() {
			data = withFrameFields(data, map[string]any{"started_at": w.turn.startedAt.UTC().Format(time.RFC3339)})
		}
	case event.ModelCall:
		w.rememberCalls(typed.Agent, typed.ToolCalls)
	case event.ToolStarted:
		view := w.callView(typed.Agent, typed.ID, typed.Tool, typed.Args)
		fields := map[string]any{"target": view.Target, "path": view.Path, "started_at": frameTime()}
		if args, ok := w.callArguments(typed.Agent, typed.ID); ok {
			fields["arguments"] = args
		}
		data = withFrameFields(data, fields)
	case event.ToolRejected:
		view := w.callView(typed.Agent, typed.ID, typed.Tool, typed.Args)
		data = withFrameFields(data, map[string]any{"target": view.Target, "path": view.Path,
			"outcome": refusalOutcome("", typed.Reason), "started_at": frameTime()})
	case event.PlanShown, event.TextDelta, event.PlanProgress:
		data = withFrameFields(data, map[string]any{"started_at": frameTime()})
	}
	w.turn.publish(event.Type(e), data)
}

func (s *Server) serveEvents(w http.ResponseWriter, r *http.Request) {
	if s.opts.StartTurn == nil {
		writeError(w, http.StatusNotImplemented, "internal", "event stream is not wired in this adapter yet")
		return
	}
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "bad_request", "method not allowed")
		return
	}
	session := r.URL.Query().Get("session")
	turnID := r.URL.Query().Get("turn")
	var lt *liveTurn
	switch {
	case turnID != "":
		// A turn stream names exactly one turn: the live one, or a retained
		// finished one so a reattaching page can replay its ring. It never
		// silently streams a different turn.
		lt = s.turnForStream(turnID)
	case session != "":
		// A session stream exists only while that session's turn is the active
		// one; a finished turn is never replayed on a session stream, and one
		// session's stream never shows another session's turn.
		s.turnMu.Lock()
		lt = s.turns[session]
		s.turnMu.Unlock()
	default:
		// The process stream is only unambiguous while one turn runs; with
		// several concurrent turns a page must name its session or turn.
		lt = s.idleTurn()
	}
	if lt == nil {
		if turnID != "" || session != "" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		writeError(w, http.StatusNotFound, "not_found", "no turn stream")
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "internal", "streaming unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	// Subscribe before the first snapshot: a frame published in between only
	// sets the wake signal, so the pull loop below never misses or repeats one.
	lastID, _ := strconv.ParseUint(r.Header.Get("Last-Event-ID"), 10, 64)
	trace.Info("sse", "stream open", "turn", lt.id, "session", lt.session, "reattach", lastID > 0, "last_event_id", lastID)
	defer trace.Info("sse", "stream close", "turn", lt.id, "session", lt.session)
	signal := make(chan struct{}, 1)
	lt.mu.Lock()
	if lastID > 0 && lastID < lt.evicted {
		reset, _ := json.Marshal(map[string]any{"version": event.Version, "type": "context_reset", "data": map[string]any{"reason": "history evicted"}})
		_, _ = fmt.Fprintf(w, "event: context_reset\ndata: %s\n\n", reset)
		lastID = lt.evicted
	}
	lt.subs[signal] = struct{}{}
	lt.mu.Unlock()
	defer s.closeSub(lt, signal)

	keepAlive := s.opts.KeepAlive
	if keepAlive <= 0 {
		keepAlive = 20 * time.Second
	}
	ticker := time.NewTicker(keepAlive)
	defer ticker.Stop()

	writeFrame := func(f frame) bool {
		_, err := fmt.Fprintf(w, "id: %d\nevent: %s\ndata: %s\n\n", f.id, f.typ, f.data)
		return err == nil
	}
	sent := lastID
	for {
		frames, done := lt.framesAfter(sent)
		for _, f := range frames {
			if !writeFrame(f) {
				return
			}
			sent = f.id
			if f.typ == "stream_closed" {
				flusher.Flush()
				return
			}
		}
		if len(frames) > 0 {
			flusher.Flush()
		}
		if done {
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
			_, _ = io.WriteString(w, ": keepalive\n\n")
			flusher.Flush()
		case <-signal:
		}
	}
}

func (s *Server) closeSub(lt *liveTurn, ch chan struct{}) {
	lt.mu.Lock()
	delete(lt.subs, ch)
	lt.mu.Unlock()
}

// framesAfter returns every ring frame newer than id, in id order, plus whether
// the turn has finished.
func (lt *liveTurn) framesAfter(id uint64) ([]frame, bool) {
	lt.mu.Lock()
	defer lt.mu.Unlock()
	out := make([]frame, 0, len(lt.frames))
	for _, f := range lt.frames {
		if f.id > id {
			out = append(out, f)
		}
	}
	return out, lt.done
}

func (s *Server) startTurnHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "bad_request", "method not allowed")
		return
	}
	if s.opts.StartTurn == nil {
		writeError(w, http.StatusNotImplemented, "internal", "turns are not wired in this adapter yet")
		return
	}
	if isTurnForm(r) {
		req, err := readTurnForm(r)
		if err != nil {
			// A browser reads the answer only after it could send everything.
			_, _ = io.Copy(io.Discard, r.Body)
			writePictureError(w, err)
			return
		}
		s.startTurn(w, r, req)
		return
	}
	var req TurnRequest
	dec := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes+1))
	if err := dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid turn request")
		return
	}
	s.startTurn(w, r, req)
}

// startTurn validates one already-decoded turn request and starts it through the
// shared turn manager. The HTTP handler and the regenerate route (which supplies
// a BeforeStart hook) use the same path, so the per-session 409, the process cap
// 429 and the workspace/session validation can never diverge.
func (s *Server) startTurn(w http.ResponseWriter, r *http.Request, req TurnRequest) {
	if len(req.Text) > maxBodyBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "bad_request", "turn too large")
		return
	}
	if !s.startTeam(w, r, &req) {
		return
	}
	status, message := 0, ""
	if req.live == nil {
		status, message = s.takeChoice(r.Context(), &req)
	}
	if status == http.StatusConflict {
		writeError(w, status, "model_gone", message)
		return
	} else if status != 0 {
		writeError(w, status, "bad_request", message)
		return
	}
	switch req.Approval {
	case "", "ask", "all_safe":
	default:
		writeError(w, http.StatusBadRequest, "bad_request", "unknown approval mode")
		return
	}
	switch req.Effort {
	case "", turn.EffortLow, turn.EffortMedium, turn.EffortMax:
	default:
		writeError(w, http.StatusBadRequest, "bad_request", "unknown effort")
		return
	}
	if _, ok := config.ParseAgentsMode(req.SubAgents); !ok && req.SubAgents != "" {
		writeError(w, http.StatusBadRequest, "bad_request", "sub_agents must be auto, on or off")
		return
	}
	if refused := req.checkKind(); refused != "" {
		writeError(w, http.StatusBadRequest, "bad_request", refused)
		return
	}
	if !s.startProject(w, r, &req) {
		return
	}
	if req.Workspace != "" {
		// The turn workspace uses exactly the file-browser confinement (R5):
		// absolute, existing, symlink-resolved, inside $HOME or /tmp, never a
		// sensitive directory. The refusal carries the same status/code and a
		// path-free message as GET /api/fs/list.
		resolved, pathErr := s.resolveWorkspacePath(req.Workspace)
		if pathErr != nil {
			pathErr.write(w)
			return
		}
		req.Workspace = resolved
	}
	if !s.takePictures(w, r, &req) || !s.takePick(w, r, &req) {
		return
	}

	s.turnMu.Lock()
	if s.refuseClosing(w) {
		s.turnMu.Unlock()
		return
	}
	// One turn per session: a second turn in the same session must wait for the
	// first to stop, so a session's conversation is never written twice at once.
	if req.SessionID != "" && s.turns[req.SessionID] != nil {
		s.turnMu.Unlock()
		writeError(w, http.StatusConflict, "busy", "a turn is running in this session; stop it first")
		return
	}
	// The process cap bounds how many turns one server runs at once.
	if s.fullLocked() {
		s.turnMu.Unlock()
		w.Header().Set("Retry-After", "1")
		writeError(w, http.StatusTooManyRequests, "busy",
			fmt.Sprintf("too many turns are running in this process (max %d); stop one first", s.maxTurns))
		return
	}
	if req.SessionID == "" {
		req.UpdateRouting = true
	}
	newSession := req.SessionID == ""
	sessionID, sessionCWD, status, code, message := s.turnSessionID(w, r, &req)
	if status != 0 {
		s.turnMu.Unlock()
		if message != "" {
			writeError(w, status, code, message)
		}
		return
	}
	if newSession && req.live == nil {
		s.keepChoice(r.Context(), sessionID, req)
	}
	// The regenerate route's destructive pre-step runs here, under the same lock
	// as the per-session and cap checks: a busy session or a full cap answered
	// before anything was deleted, and no other turn can start in between.
	// WEB-30 T2: store the user message before the turn starts, so a provider
	// failure before the first token still leaves the conversation readable
	// (the core is told to reuse this row instead of appending a second one).
	if !req.ReuseUserMessage && s.opts.Sessions != nil && sessionID != "" {
		var err error
		for _, p := range req.Pictures {
			err = cmp.Or(err, pictures.Save(sessionID, p.Info, p.Data))
		}
		seq := 0
		if err == nil {
			seq, err = s.opts.Sessions.NextSeq(r.Context(), sessionID)
		}
		if err == nil {
			err = s.opts.Sessions.AppendMessage(r.Context(), sessionID, seq, store.Message{
				Role: "user", Content: req.Text,
				Attachments: llm.Message{Pictures: req.Pictures}.PictureInfos(),
			})
			if err == nil {
				err = s.opts.Sessions.TouchSession(r.Context(), sessionID)
			}
		}
		if err != nil {
			s.turnMu.Unlock()
			trace.Error("store", "user message write failed", "session", sessionID, "error", err)
			// A brand-new empty row would surface as a failed session with no
			// conversation; delete it and return the real error to the composer.
			if req.SessionID == "" {
				_, _ = s.opts.Sessions.DeleteSession(r.Context(), s.opts.Profile, sessionID)
			}
			writeError(w, http.StatusInternalServerError, "internal", "could not store the user message: "+sessionErrorCause(err))
			return
		}
		req.ReuseUserMessage = true
	}
	if req.BeforeStart != nil {
		beforeStatus, beforeCode, beforeMessage := req.BeforeStart(r.Context())
		if beforeStatus != 0 {
			s.turnMu.Unlock()
			if beforeMessage != "" {
				writeError(w, beforeStatus, beforeCode, beforeMessage)
			}
			return
		}
	}
	if !newSession && req.live == nil {
		s.keepChoice(r.Context(), sessionID, req)
	}
	s.follow(r.Context(), sessionID, req.Team, req.FromGeneral)
	lt, tctx := s.newTurn(r.Context(), sessionID, sessionCWD, req)
	trace.Info("turn", "create", "turn", lt.id, "session", sessionID, "workspace", sessionCWD,
		"profile", s.opts.Profile, "model", s.turnTraceModelID(req.Model))
	s.registerTurnLocked(lt)
	if req.began != nil {
		req.began(lt)
	}
	s.turnsRun.Go(func() { s.runTurn(tctx, req, lt) })
	s.turnMu.Unlock()
	writeJSON(w, http.StatusCreated, map[string]any{"turn_id": lt.id, "session_id": sessionID})
}

// turnSessionID resolves the session and working directory for one turn. A
// given id must exist; its stored cwd wins over a supplied workspace, and a
// mismatch is a 400. An absent id creates a new session in the workspace (or
// the server cwd), so a turn never resumes an older session by cwd or idle
// time. A chat has no directory. A nil session service leaves the id empty.
func (s *Server) turnSessionID(w http.ResponseWriter, r *http.Request, req *TurnRequest) (sessionID, cwd string, status int, code, message string) {
	ctx := r.Context()
	cwd = s.opts.CWD
	if req.Workspace != "" || req.Kind == store.KindChat {
		cwd = req.Workspace
	}
	if s.opts.Sessions == nil {
		if req.SessionID != "" {
			return "", "", http.StatusNotFound, "not_found", "session not found"
		}
		return "", cwd, 0, "", ""
	}
	if req.SessionID != "" {
		sess, err := s.opts.Sessions.SessionByID(ctx, req.SessionID)
		if err != nil {
			return "", "", http.StatusNotFound, "not_found", "session not found"
		}
		if req.Workspace != "" && !sameWorkspace(req.Workspace, sess.CWD) {
			return "", "", http.StatusBadRequest, "bad_request", "workspace does not match the session"
		}
		req.Kind = sess.Kind
		if sess.TeamID != nil {
			req.Team = *sess.TeamID
		}
		return req.SessionID, sess.CWD, 0, "", ""
	}
	title := session.AutoTitle(said(req.Text))
	if short, err := session.CleanSessionTitle(req.Title); err == nil && req.FromGeneral != "" && req.Team != 0 {
		title = short
	}
	// The intent and serving model are only known after the turn's router runs,
	// so the pre-created row carries schema-valid placeholders; the turn writes
	// the routed values back (turn.Request.UpdateRouting).
	var projectID *int64
	if s.opts.ProjectID != nil && req.Kind != store.KindChat {
		projectID = s.opts.ProjectID(ctx, cwd)
	}
	id, err := s.opts.Sessions.CreateSession(ctx, store.NewSession{
		Kind: req.Kind, Profile: s.opts.Profile, ProjectID: projectID, CWD: cwd, Mode: turn.SessionMode(req.Intent),
		Model: s.turnTraceModelID(req.Model), Title: title,
		// A new session starts with the process default; the page can change it
		// per session and later turns read the row.
		ApprovalMode: s.opts.Approval, TeamID: req.Team,
	})
	if err != nil {
		s.writeSessionCreateError(w, err)
		// The response is already written; the sentinel status stops the caller
		// from writing a second one and from starting a turn with no row.
		return "", "", http.StatusInternalServerError, "", ""
	}
	if req.Project != 0 {
		svc, err := session.Projects(s.opts.Sessions)
		if err == nil {
			err = svc.SetSessionSharedProject(ctx, s.opts.Profile, id, &req.Project)
		}
		if err != nil {
			_, _ = s.opts.Sessions.DeleteSession(ctx, s.opts.Profile, id) // nothing is in it
			s.writeSharedError(w, err)
			return "", "", http.StatusInternalServerError, "", ""
		}
	}
	return id, cwd, 0, "", ""
}

// sameWorkspace compares two directories after symlink resolution, so the
// stored session cwd and a re-supplied workspace name the same directory even
// when one path uses a symlinked prefix.
func sameWorkspace(a, b string) bool {
	resolve := func(p string) string {
		if real, err := filepath.EvalSymlinks(p); err == nil {
			return filepath.Clean(real)
		}
		return filepath.Clean(p)
	}
	return resolve(a) == resolve(b)
}

// mainModelID is the configured main model id the bootstrap models list carries
// (the sessions.model column needs a value; an empty configured id is allowed).
// turnTraceModelID resolves the model identifier the turn create trace line
// names. It is the same identifier the turn runner installs on the llm client
// for the provider lines (B3): the page-selected model's configured id, or the
// main role's model id when no model was picked.
func (s *Server) turnTraceModelID(requested string) string {
	if m, ok := s.modelRow(requested); ok {
		return m.Model
	}
	return s.mainModelID()
}

func (s *Server) mainModelID() string {
	for _, m := range s.modelRows() {
		if m.Name == "main" {
			return m.Model
		}
	}
	if rows := s.modelRows(); len(rows) > 0 {
		return rows[0].Model
	}
	return ""
}

func (s *Server) turnActionHTTP(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/turns/")
	if path == "active" {
		s.activeTurnHTTP(w, r)
		return
	}
	if path == "active/cancel" {
		s.cancelActiveHTTP(w, r)
		return
	}
	id, action, ok := strings.Cut(path, "/")
	if ok && strings.HasPrefix(action, "agents/") {
		s.stopAgentHTTP(w, r, id, action)
		return
	}
	if ok && action == "cancel" && r.Method == http.MethodPost {
		lt := s.activeTurnByID(id)
		if lt == nil {
			writeError(w, http.StatusNotFound, "not_found", "turn not found")
			return
		}
		lt.markCancelled()
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if ok && action == "answer" {
		s.answerHTTP(w, r, id)
		return
	}
	writeError(w, http.StatusNotFound, "not_found", "turn not found")
}

// cancelActiveHTTP serves POST /api/turns/active/cancel: stop every turn this
// process is running, without naming ids. It is idempotent and answers 204 when
// the process is already idle, so a page's Stop-all never races a turn id.
func (s *Server) cancelActiveHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "bad_request", "method not allowed")
		return
	}
	s.turnMu.Lock()
	turns := s.activeTurnsLocked()
	s.turnMu.Unlock()
	for _, lt := range turns {
		lt.markCancelled()
	}
	w.WriteHeader(http.StatusNoContent)
}

// activeTurnHTTP serves GET /api/turns/active: always 200 with a turns list, so
// a page can attach to (or stop) the turns it did not start. An idle process
// answers an empty list.
func (s *Server) activeTurnHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "bad_request", "method not allowed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"turns": s.activeTurnViews()})
}

func randomID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("%x", b)
}

func (s *Server) answerHTTP(w http.ResponseWriter, r *http.Request, turnID string) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "bad_request", "method not allowed")
		return
	}
	// The one documented answer shape: the pending question id and the stable
	// decision id of an offered choice. The choice's human label is presentation
	// and never sent back; unknown fields (for example an index-style "choice")
	// are refused so a client can never answer with a list position instead of
	// the decision the server validates.
	var body struct {
		QuestionID string `json:"question_id"`
		Decision   string `json:"decision"`
		// Text is the typed answer of a clarifying question's option_4
		// (v0.8.2) or the group numbers of a keep_files question's keep_some;
		// any other answer refuses it.
		Text string `json:"text"`
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes+1))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil ||
		strings.TrimSpace(body.QuestionID) == "" || strings.TrimSpace(body.Decision) == "" {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid answer")
		return
	}
	lt := s.activeTurnByID(turnID)
	if lt == nil {
		writeError(w, http.StatusBadRequest, "bad_request", "turn is not active")
		return
	}
	// An approve_all answer on a plan or per-action confirmation stores the
	// session's all_safe mode; the answer itself is delivered unchanged below.
	s.answerSessionApprovalMode(r.Context(), lt, body.QuestionID, body.Decision)
	status, msg := lt.answer(body.QuestionID, interaction.Answer{Choice: interaction.Choice(body.Decision), Text: body.Text})
	if status == 204 && s.opts.AnswerBarrier != nil {
		if barrier := s.opts.AnswerBarrier(turnID); barrier != nil {
			select {
			case <-barrier:
			case <-r.Context().Done():
				return
			}
		}
	}
	if status != 204 {
		writeError(w, status, "bad_request", msg)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// traceToolStarted is the tool-start trace line: name, mode, call id and the
// short redacted argument summary (run_shell: the command only, capped 120).
func traceToolStarted(turn, workspace string, ev event.ToolStarted) {
	kv := []any{"turn", turn, "name", ev.Tool, "mode", ev.Mode, "call_id", ev.ID, "args", displayCommand(ev.Args, workspace)}
	if ev.Agent != "" {
		kv = append(kv, "agent", ev.Agent)
	}
	trace.Info("tool", "started", kv...)
}

// traceToolRejected is the trace line of a refused tool call: the tool name
// and the reason (the trace masks it), never the arguments.
func traceToolRejected(turn string, ev event.ToolRejected) {
	kv := []any{"turn", turn, "name", ev.Tool, "call_id", ev.ID, "reason", truncateRunes(ev.Reason, 200)}
	if ev.Agent != "" {
		kv = append(kv, "agent", ev.Agent)
	}
	trace.Log(trace.LevelWarn, "tool", "rejected", kv...)
}

// traceToolFinished is the tool-end trace line; a failed tool is level error and
// carries the exit code and the first error line (capped 200, redacted).
func traceToolFinished(turn string, ev event.ToolFinished) {
	level := trace.LevelInfo
	if !ev.OK {
		level = trace.LevelError
	}
	exitCode := any("")
	if ev.ExitCode != nil {
		exitCode = *ev.ExitCode
	}
	kv := []any{"turn", turn, "name", ev.Name, "call_id", ev.ID,
		"ok", ev.OK, "exit_code", exitCode, "ms", ev.Duration.Milliseconds(),
		"error", truncateRunes(ev.Error, 200)}
	if ev.Agent != "" {
		kv = append(kv, "agent", ev.Agent)
	}
	trace.Log(level, "tool", "finished", kv...)
}

// displayCommand shortens a command for display/trace: the workspace root is
// shown as "." and the home directory as "~" (display only; the command that
// runs is never changed), one line, at most 120 runes.
func displayCommand(cmd, workspace string) string {
	cmd = strings.TrimSpace(cmd)
	if cmd == "" {
		return ""
	}
	if workspace != "" {
		clean := filepath.Clean(workspace)
		if clean != "" && clean != "/" {
			cmd = strings.ReplaceAll(cmd, clean, ".")
		}
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" && home != "/" {
		cmd = strings.ReplaceAll(cmd, home, "~")
	}
	// WEB-33: the display command is EXACT except the workspace/home prefixes
	// above and the 120-rune cap: quotes, $vars and interior whitespace are
	// preserved (no strings.Fields collapsing).
	return truncateRunes(cmd, 120)
}

// truncateRunes caps a display string without splitting a rune.
func truncateRunes(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit-1]) + "…"
}

// sessionReasonWriter is the optional persistence path for the last turn reason
// (migration 0017). A memory or Postgres session service implements it; a test
// double that does not simply keeps the row unchanged.
type sessionReasonWriter interface {
	SetSessionLastReason(ctx context.Context, id, reason string) error
}

// persistTurnReason stores the sanitized failure reason on the session (also the
// warning of a turn done with warnings, stored as finished, and the reason of a
// refusal that has one), or clears it when
// the turn finished cleanly. A write failure is traced but never
// turns a finished turn into a failure.
func (s *Server) persistTurnReason(ctx context.Context, sessionID, status, reason string) {
	if s == nil || sessionID == "" || s.opts.Sessions == nil {
		return
	}
	writer, ok := s.opts.Sessions.(sessionReasonWriter)
	if !ok {
		return
	}
	value := ""
	if status == event.StatusFailed || status == event.StatusDoneWithWarnings || status == "refused" && reason != "" {
		value = sanitizeReason(reason)
	}
	if err := writer.SetSessionLastReason(ctx, sessionID, value); err != nil {
		trace.Warn("store", "could not persist the turn reason", "session", sessionID, "error", err)
	}
}
