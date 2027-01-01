package turn

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/design"
	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/intent"
	"github.com/SniksaX/Konsolai/internal/limits"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/quote"
	"github.com/SniksaX/Konsolai/internal/rag"
	"github.com/SniksaX/Konsolai/internal/redact"
	"github.com/SniksaX/Konsolai/internal/repo"
	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/sandbox"
	"github.com/SniksaX/Konsolai/internal/scout"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/staging"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/sysctx"
	"github.com/SniksaX/Konsolai/internal/tools"
	calltrace "github.com/SniksaX/Konsolai/internal/trace"
)

// RunTurn runs one turn and emits the turn lifecycle events on the sink. The
// body keeps its historical control flow; the terminal sink is silent for these
// two events, so the bytes are unchanged.
func (r *Runner) RunTurn(ctx context.Context, req Request) (ended Result) {
	// Turns on one runner are serialized: the turn-scoped fields (Profile,
	// the last* memory, LastWindow, the escalation flags) are written and read
	// by the running turn only; agents run with their own state.
	r.runMu.Lock()
	defer r.runMu.Unlock()
	r.useModel, r.goOn = nil, false
	defer func() {
		if ended.ExitCode != 0 {
			ended.UseModel, ended.GoOn = r.useModel, r.goOn
		}
	}()
	// One immutable profile per turn: the service snapshot is copied and the
	// turn never re-reads the file, so a live change applies from the next turn.
	if r.Config != nil && !r.ProfileSet {
		if snap := r.Config.Snapshot(); snap.Name != "" {
			r.Profile = snap
		}
	}
	limits.Shared().SetMax(r.Profile.MemoryLimit())
	if r.Sink != nil {
		started := event.TurnStarted{}
		if req.Model != "" {
			started.Model = req.Model
			started.Role = "main"
			started.Remote = r.Profile.ModelRemote(req.Model)
		}
		r.Sink.Emit(started)
	}
	res := r.runTurn(ctx, req)
	if r.Sink != nil {
		r.Sink.Emit(event.TurnEnded{Status: SessionStatus(res.ExitCode), ExitCode: res.ExitCode})
	}
	return res
}

// endPrecreatedSession closes a session the frontend created before the turn
// (the web page does) when the turn fails before its normal end path, so the
// row never stays "active" (0.7.1 A23). No session id or no store is a no-op.
func endPrecreatedSession(ctx context.Context, mem *memory.Guard, sessionID string, code int) {
	if sessionID == "" || mem == nil {
		return
	}
	svc := mem.Service()
	if svc == nil {
		return
	}
	endCtx, cancel := mem.Isolated(ctx)
	defer cancel()
	if err := svc.EndSession(endCtx, sessionID, sessionStoreStatus(code)); err != nil {
		mem.Fail(err)
	}
}

func (r *Runner) runTurn(ctx context.Context, req Request) Result {
	// Only the model reads the picked element. What decides about this turn, such
	// as a folder that the user named, reads the words of the user.
	req.Text, req.pick, req.picked = design.Split(req.Text)
	req.Kind = r.kindOf(ctx, req)
	if req.General != nil && !req.isChat() {
		return Result{SessionID: req.SessionID, ExitCode: 1, Reason: "the general lead has no folder"}
	}
	if req.Team != nil {
		req.Intent = string(intent.Build) // no model has to find that out
	} else if req.General != nil {
		req.Intent = string(intent.Answer)
	}
	cwd := req.Cwd
	if req.isChat() {
		// Not the folder of the process either.
		cwd, req.Cwd = "", ""
		if req.StartApp || req.BringBack {
			return Result{SessionID: req.SessionID, ExitCode: 1, Reason: "a chat has no folder"}
		}
	} else if cwd == "" {
		var err error
		cwd, err = os.Getwd()
		if err != nil {
			fmt.Fprintln(r.errw(), "konsolai:", err)
			return Result{ExitCode: 1}
		}
	}
	r.escalated = false
	r.remoteYes = req.Yes
	r.agentsActive = r.agentsMode(req) == config.AgentsOn // auto decides when the turn needs tools
	r.lastReason, r.lastOutcome, r.lastStart = "", "", nil
	if req.StartApp {
		return r.runStartApp(ctx, req, cwd)
	}
	// The next turn of a session decides about the work that waits to come back.
	waits := takeHeld(heldKey(cmp.Or(req.SessionID, req.ResumeSession), cwd))
	wanted := waits != nil && waits.cwd == cwd && (req.BringBack || req.Intent == "" && IsContinue(req.Text))
	defer func() { waits.release(wanted) }()
	if req.BringBack {
		if !wanted {
			return Result{SessionID: req.SessionID, ExitCode: 1, Reason: "there is nothing to bring back"}
		}
		req.Text = waits.text
	}
	if wanted {
		req.held = waits
	}
	// WEB-33: say once, at turn start, which configured MCP servers are rooted
	// outside this session's workspace.
	if !req.isChat() {
		r.warnMCPRootsOutside(cwd)
	}
	// One runtime per core: clients and the MCP runtime share this runner's
	// corestate, so a policy memory never leaks between two cores.
	r.Client.SetRuntime(r.Runtime)
	r.FastClient.SetRuntime(r.Runtime)
	// The structured trace names the same profile+model identifier on the turn
	// create line and on every provider line (B3): turn create reads the page's
	// model list, the clients carry the profile identity they serve.
	if r.Client != nil {
		r.Client.SetTraceIdentity(r.Profile.Name, r.Profile.MainModelID())
	}
	if r.FastClient != nil {
		r.FastClient.SetTraceIdentity(r.Profile.Name, r.Profile.FastModelID())
	}
	setLiveOptions(r.Client, r.Profile, r.Profile.Roles.Main)
	setLiveOptions(r.FastClient, r.Profile, r.Profile.Roles.Fast)
	r.limitSpending(r.Client, r.Profile.Roles.Main)
	r.limitSpending(r.FastClient, r.Profile.Roles.Fast)
	if r.MCPRuntime != nil {
		r.MCPRuntime.SetRuntime(r.Runtime)
	}
	// An identity question is answered from the configured model facts: it makes
	// no model call, so it needs no client and no remote confirmation.
	if identityFloor(req.Text) && len(req.Pictures) == 0 && req.pick == "" {
		mem := r.mem()
		projectID := UpsertProject(ctx, mem, cwd)
		return r.answerIdentityTurn(ctx, req, cwd, mem, projectID)
	}
	// The remote gate runs on the client that is actually about to call, so a
	// turn served only by local models never prompts. Refusals still happen
	// before that client's request (llm.Client calls the policy first).
	r.beginRemoteSession(ctx, cmp.Or(req.SessionID, req.ResumeSession))
	if r.session.id == "" && req.New {
		r.ranLocal = false
	}
	r.applyRemote(r.Client, "main", r.Profile.Roles.Main)
	r.applyRemote(r.FastClient, "fast", r.Profile.Roles.Fast)
	if r.RebindNext {
		r.Client = nil
		r.FastClient = nil
		r.RebindNext = false
	}
	if r.Profile.UI.Trace {
		req.Trace = true
	}
	text := req.Text
	if extra := strings.TrimRight(req.Stdin, "\n"); extra != "" {
		if strings.TrimSpace(text) == "" {
			text = extra
		} else {
			text = text + "\n\n<stdin>\n" + extra + "\n</stdin>"
		}
	}
	if strings.TrimSpace(text) == "" {
		return Result{ExitCode: 2}
	}
	if !req.BringBack {
		var perr error
		if text, perr = r.takePictures(cwd, &req, text); perr != nil {
			fmt.Fprintln(r.errw(), "konsolai:", perr)
			endPrecreatedSession(ctx, r.mem(), req.SessionID, 2)
			return Result{SessionID: req.SessionID, ExitCode: 2}
		}
		if !req.isChat() {
			expanded, atts := ExpandMentionsWithConfig(ctx, cwd, text, r.Profile.Safety.ExtraSensitivePaths, r.Config)
			if len(atts) > 0 {
				r.printAttachments(atts)
				text = expanded
			}
		}
	}
	req.Text = text

	mem := r.mem()
	projectID := UpsertProject(ctx, mem, cwd)
	// The snapshot describes the session workspace: a web server launched in
	// another folder must never tell the model it works there (0.7.1 A9).
	var snap sysctx.Snapshot
	if !req.isChat() {
		var err error
		if snap, err = sysctx.CollectAt(cwd); err != nil {
			fmt.Fprintln(r.errw(), "konsolai:", err)
			return Result{ExitCode: 1}
		}
	}
	r.beginStats(req.Intent)
	defer r.endStats()
	client := r.client()
	// A remote main is resolved by its first real call, after the gate, so a
	// turn served by local models never probes (or prompts for) the remote
	// host. Local mains keep the early check.
	if !r.Profile.ModelRemote(r.Profile.Roles.Main) && !req.BringBack && !req.byTeam() {
		if _, err := client.ResolveModel(ctx); err != nil {
			r.modelFailed(r.Profile.MainEndpoint(), err, req.Trace)
			code := 1
			if config.IsRemoteRefusal(err) {
				code = 6
			}
			endPrecreatedSession(ctx, mem, req.SessionID, code)
			return Result{ExitCode: code}
		}
	}
	thinkMode := r.ThinkMode
	if thinkMode == ThinkAuto {
		switch strings.ToLower(strings.TrimSpace(r.Profile.Agent.ThinkMode)) {
		case "on":
			thinkMode = ThinkAlways
		case "off":
			thinkMode = ThinkNever
		}
	}
	// v0.9.0 effort preset: low turns thinking off, max on; an explicit
	// think prefix below still wins.
	plan := effortPlanFor(r.consumeEffort(req.Effort), r.Profile)
	r.setTurnEffort(plan.preset)
	if plan.think != ThinkAuto {
		thinkMode = plan.think
	}
	if text, hard := StripThinkPrefix(req.Text); hard {
		req.Text = text
		thinkMode = ThinkAlways
	}
	facts := LoadFactsBlock(ctx, mem, r.Profile.Name, projectID)
	conf, closeConf, err := r.confirm(ctx, req.Yes)
	if err != nil {
		fmt.Fprintln(r.errw(), "konsolai:", err)
		return Result{ExitCode: 1}
	}
	defer closeConf()
	defer func() { r.asked.end(memory.NewRecorder(mem, cmp.Or(req.SessionID, req.ResumeSession), cwd)) }()

	var cands []ResumeCandidate
	root, inRepo := "", false
	if !req.isChat() {
		cands = FindCandidates(ctx, mem, r.Profile, projectID, cwd)
		root = repo.Root(cwd)
		if _, err := os.Stat(filepath.Join(root, ".git")); err == nil {
			inRepo = true
		}
	}
	defer r.sayPictures(ctx, mem, req, cwd, cands)()
	routerCands := ToIntentCandidates(cands)
	if req.New || req.ResumeSession != "" || req.SessionID != "" {
		routerCands = nil
	}
	typed := req.Text
	if req.FullHistory || req.isChat() {
		r.resetContinuity()
	}
	routedAt := time.Now()
	understand := func() {}
	if r.Sink != nil {
		r.Sink.Emit(event.Busy{ID: "understanding", Label: "understanding", On: true})
		understand = func() { r.Sink.Emit(event.Busy{ID: "understanding", On: false}) }
	}
	r.RouterSource = "main"
	routeClient := client
	if !req.isChat() && req.Team == nil {
		routeClient = r.routerClient(ctx)
	}
	dec, continued := intent.Decision{}, false
	switch {
	case req.isChat():
		dec, continued = chatDecision(), true
	case req.Team != nil:
		// It never goes on with the turn before.
	case req.held != nil:
		dec, continued = req.held.dec, true
		dec.Reason = "held"
	default:
		dec, continued = r.agreed(ctx, mem, cmp.Or(req.SessionID, req.ResumeSession), req)
		if !continued && !req.FullHistory {
			dec, continued = r.continueDecision(quote.Without(req.Text))
		}
	}
	r.waited, req.waits = nil, req.held == nil && intent.AsksToWait(req.Text)
	if !continued && req.Intent == "" && r.lastIntent == "" && IsContinue(req.Text) {
		dec, continued = storedContinue(ctx, mem, cmp.Or(req.SessionID, req.ResumeSession), req.ReuseUserMessage)
	}
	if !(continued && dec.Reason == "continue-cut") {
		r.answerCut = false
	}
	spoken := req.Text
	prevCtx := ""
	if !req.FullHistory {
		prevCtx = strings.TrimSpace(r.lastUser + "\n" + r.lastAssistant)
	}
	if !continued {
		var routeErr error
		routedBy := r.RouterSource
		routed := llm.Message{Content: req.Text, Pictures: req.Pictures}.Text() + pickNote(req.picked)
		dec, routeErr = DecideIntentFloorWithError(ctx, routeClient, req.Intent, routed, req.New, routerCands, inRepo, r.Profile.Router.ActionVerbs, r.Profile.Router.Targets, prevCtx, mcpRouterLines(r.Profile))
		// The fast model is optional and only serves cheap steps: when it fails
		// for any reason (dead host, timeout, 5xx, broken tool-call JSON, empty or
		// unparsable output) the step is retried once on main. Only the trace
		// sees it (0.7.1 A10).
		if routedBy == "fast" && (routeErr != nil || dec.Reason == "fallback") {
			if mainClient := r.client(); mainClient != nil && mainClient != routeClient {
				traceFastFallback("router", routeErr)
				routeClient = mainClient
				r.RouterSource = "main"
				dec, routeErr = DecideIntentFloorWithError(ctx, routeClient, req.Intent, routed, req.New, routerCands, inRepo, r.Profile.Router.ActionVerbs, r.Profile.Router.Targets, prevCtx, mcpRouterLines(r.Profile))
			}
		}
		if routeErr != nil && (llm.IsDeadHostError(routeErr) || llm.IsDropped(routeErr)) {
			// The router host is dead, or its connection drops again and again: the
			// answer call would hit the same host, so stop here instead of adding a second provider call sequence (B4).
			endpoint := r.Profile.MainEndpoint()
			if routeClient != nil {
				endpoint = routeClient.Endpoint()
			}
			r.modelFailed(endpoint, routeErr, req.Trace)
			// The frontend may have pre-created the session (the web page does), so
			// close it with the failed status the normal end path would write.
			endPrecreatedSession(ctx, mem, req.SessionID, 1)
			return Result{ExitCode: 1}
		}
		if dec.Reason == "fallback" && !config.IsRemoteRefusal(routeErr) && ctx.Err() == nil && r.Sink != nil {
			r.Sink.Emit(event.Notice{Level: event.LevelWarn, Text: "the router model could not classify this message; continuing as " + string(dec.Intent), Once: "router"})
		}
		// A data question about an MCP server must run where the MCP tools are.
		if req.Intent == "" {
			dec = r.mcpRouteFloor(ctx, dec, quote.Without(req.Text))
		}
	} else if req.isChat() {
		// No router and no note: the history has what came before.
	} else if dec.Reason == "held" {
		// The agent has the messages of that turn, and adds this one to them.
	} else if dec.Reason == "continue-promise" && r.lastUser != "" {
		req.Text = r.lastUser
		req.waits = intent.AsksToWait(req.Text)
		r.lastPromise = false
	} else if dec.Reason == "contradict-claim" && r.lastUser != "" {
		req.Text = intent.WithPreviousExchange(spoken, r.lastUser, r.lastAssistant)
	} else if dec.Reason == "agreed" {
		req.Text, req.plan.agreed = strings.TrimSpace(req.Text)+"\n\n"+agreedNote, true
	} else if dec.Reason == "clarification" {
		req.Text = intent.WithPreviousExchange(req.Text, r.lastUser, r.lastAssistant)
	} else {
		req.Text = strings.TrimSpace(req.Text) + "\n\n" + continueNote
	}
	understand()
	routerTime := time.Since(routedAt)
	r.setStatIntent(string(dec.Intent))
	if thinkMode == ThinkAlways {
		dec.Effort = intent.EffortHigh
	}
	if effort := intent.Effort(req.RouterEffort); req.RouterEffort != "" {
		switch effort {
		case intent.EffortNone, intent.EffortLow, intent.EffortHigh:
			dec.Effort = effort
		}
	}
	r.RouterModel = routeClient.ModelID()
	if r.RouterModel == "" && !req.BringBack && !req.byTeam() {
		if id, err := routeClient.ResolveModel(ctx); err == nil {
			r.RouterModel = id
		}
	}
	if req.Trace {
		r.plainErr(agent.FormatRouter(r.RouterModel, routerTime, string(dec.EffectiveEffort())))
	}

	var picked ResumeCandidate
	switch {
	case req.SessionID != "":
		picked = loadSessionByID(ctx, mem, req.SessionID, cands)
		picked.ID = req.SessionID
	case req.ResumeSession != "":
		picked = loadSessionByID(ctx, mem, req.ResumeSession, cands)
	default:
		picked = ApplyResume(req.New, dec, cands)
	}
	if picked.ID != "" && len(picked.Messages) == 0 {
		if req.FullHistory {
			// Only this session's stored messages; never the local last-session
			// file, which belongs to an older conversation.
			picked.Messages = LoadStoredHistory(ctx, mem, picked.ID)
		} else {
			picked.Messages = LoadCompacted(ctx, mem, picked.ID, r.Profile.Name, cwd)
		}
	}
	sessionID, history := picked.ID, picked.Messages
	if req.ReuseUserMessage {
		history = historyWithoutTrailingUser(history)
	}
	if dec.Reason == "continue" {
		// Before the arguments of older calls are shortened.
		req.plan.stopped, _ = agent.StoppedPlan(history)
		req.plan.agreed = agent.AgreedPlan(history)
		req.waits = waitsAgain(history)
	}
	r.setStatSession(sessionID)
	r.setRemoteSession(sessionID)
	ctx = calltrace.ByCaller(ctx, sessionID, "")
	if req.UpdateRouting {
		if err := UpdateSessionRoute(ctx, mem, sessionID, string(dec.Intent), r.Profile.MainModelID(), projectID); err != nil {
			fmt.Fprintln(r.errw(), "konsolai: update session route:", err)
		}
	}
	win := client.ContextWindow()
	r.LastWindow = win
	if req.held == nil && !req.byTeam() && ShouldCompactRatio(r.LastPromptTokens, win, r.Profile.CompactThreshold()) && len(history) > compactKeep {
		before := client.EstimatePromptTokens(history, nil)
		sum, upto, cerr := CompactMessages(ctx, client, history)
		if cerr != nil && ctx.Err() == nil && r.Sink != nil {
			r.Sink.Emit(event.Notice{Level: event.LevelWarn, Text: "history not compacted: " + strings.TrimPrefix(ModelErrorLine(client.Endpoint(), cerr, req.Trace), "konsolai: ")})
		}
		if cerr == nil && sum != "" {
			PersistCompact(ctx, mem, sessionID, r.Profile.Name, cwd, sum, upto, history)
			if r.Ingest != nil {
				r.Ingest.EnqueueSummary(projectID, sessionID, sum, upto)
			}
			history = HistoryWithSummary(history, sum, upto)
			after := client.EstimatePromptTokens(history, nil)
			r.printCompacted(upto, before, after, win)
		}
	}
	if len(history) > 0 {
		history = agent.LeanResume(history, client.TokensPerChar())
		if req.ResumeSession == "" && req.SessionID == "" {
			r.printContinue(picked.Title)
		}
	}
	if dec.Reason == "continue" && len(history) == 0 && r.stoppedPlan != "" {
		// Without a stored history only this runner knows what was asked.
		history = agent.StoppedAtPlan(r.stoppedRequest, r.stoppedPlan)
		req.plan.stopped = r.stoppedPlan
	}
	if dec.Intent != intent.Answer && dec.Intent != intent.Lookup {
		r.emitBadge(req, string(dec.Intent), false)
	}
	if intent.LooksLikeMemory(quote.Without(req.Text)) {
		dec.NeedsMemory = true
	}
	if req.held != nil || req.byTeam() {
		// Its messages have what was recalled then, and a team has its own.
	} else if hits := r.sessionMemoryHits(ctx, mem, projectID, req.Text, dec.NeedsMemory, req.isChat()); len(hits) > 0 {
		history = AppendRecallBackground(history, hits)
		if r.Sink != nil {
			r.Sink.Emit(event.Notice{Level: event.LevelMuted, Text: fmt.Sprintf("recalled %d memories", len(hits))})
		}
	}
	if sessionID == "" && len(history) == 0 && !req.isChat() {
		sessionID = CreateSession(ctx, mem, r.Profile, projectID, cwd, string(dec.Intent), req.Text)
		r.putIntoProject(ctx, mem, sessionID)
		ctx = calltrace.ByCaller(ctx, sessionID, "")
	}
	r.setStatSession(sessionID)
	r.setRemoteSession(sessionID)
	r.sayWindowGuess(client, sessionID)
	defer func() { r.sayWindowGuess(client, sessionID) }() // a remote server can be asked only by the first call
	if !req.ReuseUserMessage {
		r.savePictures(sessionID, req.Pictures)
	}
	// One shared ownership rule for the REPL, one-shot and web entries: the
	// process that works on a session records its identity on the row, and a
	// running turn keeps its activity fresh for the startup cleanup.
	RecordSessionOwner(ctx, mem, sessionID)
	// A stopped turn can still wait for an answer.
	stopHeartbeat := startSessionHeartbeat(context.WithoutCancel(ctx), mem, sessionID)
	defer stopHeartbeat()
	rec := memory.NewRecorder(mem, sessionID, cwd)
	r.asked.to(rec)
	trace := r.beginTrajectory(sessionID)
	if trace != nil {
		trace.window = client.ContextWindow
	}
	r.trace.Store(trace)
	defer r.endTrajectory()
	tap := &sessionTap{inner: rec, msgs: append([]llm.Message(nil), history...), trace: trace,
		onAction: r.storeScoutRuns(mem, sessionID)}
	if len(tap.msgs) > 20 {
		tap.msgs = tap.msgs[len(tap.msgs)-20:]
	}
	var store agent.Recorder = tap
	if req.ReuseUserMessage && !req.BringBack {
		store = newReuseUserRecorder(tap)
	}
	if !req.byTeam() { // each member of a team gets it for its own model
		req.shared = r.loadShared(ctx, mem, sessionID, client, quote.Without(req.Text), !req.BringBack)
	}
	r.session.stopped = r.session.stopped || ctx.Err() != nil
	history = r.withoutShared(req.shared, history)
	known, knew := req.shared.known(), loadKnown(ctx, mem, sessionID)
	if req.Team != nil {
		known = r.projectOnly(ctx, mem, sessionID).known() // the lead always sees it
	} else if req.General != nil {
		known = knew
	}
	history = withProjectNote(history, knew, known)
	req.shared.count(client, history, dec.Intent != intent.Answer || req.isChat())
	if trace != nil {
		trace.shared = req.shared.inCall
	}
	if dec.Intent == intent.Answer && req.Intent == "" && !req.isChat() && req.shared.needsSearch(ctx, quote.Without(req.Text)) {
		// An answer has no tools, and what the user asks is in a large file.
		dec.Intent = intent.Lookup
		r.setStatIntent(string(dec.Intent))
	}
	if client.ReadsPictures() {
		history = loadPictures(sessionID, history, client.ContextWindow())
	}
	code, answer, ptok, usedMain := r.runProfile(ctx, client, snap, facts, history, store, mem, sessionID, projectID, req, cwd, conf, &dec, routerTime, thinkMode, typed)
	if tap.answer != "" {
		answer = tap.answer
	}
	r.LastWindow = client.ContextWindow()
	r.ranLocal = r.ranLocal || !r.Profile.ModelRemote(r.Profile.Roles.Main)
	r.stoppedPlan, _ = agent.StoppedPlan(tap.msgs)
	if req.plan.stopped == "" || r.stoppedRequest == "" {
		r.stoppedRequest = spoken // else the request is that of the turn before
	}
	if usedMain && ptok > 0 {
		r.LastPromptTokens = ptok
	}
	req.shared.record(ctx, rec)
	if known != knew && answer != "" && !req.BringBack {
		recordKnown(ctx, rec, known)
	}
	r.lastCode = code
	r.lastIntent = dec.Intent
	r.lastLang = dec.Language
	r.lastEffort = dec.EffectiveEffort()
	r.lastTask = dec.Task
	r.lastUser = spoken
	r.lastAssistant = answer
	if sessionID != "" && !req.KeepOpen {
		if svc := mem.Service(); svc != nil {
			endCtx, cancel := mem.Isolated(ctx)
			defer cancel()
			if err := svc.EndSession(endCtx, sessionID, sessionStoreStatus(code)); err != nil {
				mem.Fail(err)
			}
		}
	}
	// What a team made stays out of the memory of the project, like the memory out of it.
	if code == 0 && answer != "" && r.Ingest != nil && !req.byTeam() && (dec.Intent == intent.Answer || dec.Intent == intent.Lookup || dec.Intent == intent.Act || dec.Intent == intent.Build) {
		title := session.AutoTitle(req.Text)
		r.Ingest.EnqueueTurn(projectID, llm.Message{Content: req.Text, Pictures: req.Pictures}.Text(), answer, sessionID, title, 0)
	}
	if mem.Service() == nil && !mem.InMemory() && !req.isChat() {
		title := session.AutoTitle(req.Text)
		prev, ok := memory.LoadLast(r.Profile.Name, cwd, 0)
		if !req.New && ok && prev.Title != "" {
			title = prev.Title
		}
		sum, upto := prev.CompactSummary, prev.CompactedUpto
		_ = memory.SaveLast(memory.LastSession{
			Profile:        r.Profile.Name,
			CWD:            cwd,
			Title:          title,
			Messages:       tap.msgs,
			CompactSummary: sum,
			CompactedUpto:  upto,
		})
	}
	return Result{
		SessionID: sessionID, Intent: string(dec.Intent), ExitCode: code, Reason: r.lastReason, Outcome: r.lastOutcome, Start: r.lastStart, Answer: answer,
		PromptTokens: ptok, Window: r.LastWindow,
	}
}

func (r *Runner) emitBadge(req Request, name string, escalated bool) {
	if r == nil || req.NoBadge || !r.Profile.ShowBadge() {
		return
	}
	if b, ok := r.Sink.(interface{ Badge(string, bool, bool) }); ok {
		b.Badge(name, escalated, req.Plain)
		return
	}
	if r.Sink != nil {
		suffix := ""
		if escalated {
			suffix = " · escalated"
		}
		level := event.LevelInfo
		if req.Plain {
			level = event.LevelMuted
		}
		r.Sink.Emit(event.Notice{Level: level, Text: "· " + name + suffix})
	}
}

// The optional sink capabilities below are implemented by the terminal
// frontend. A sink that does not implement them omits the line; the core never
// formats terminal bytes itself.

func (r *Runner) plainErr(text string) {
	if s, ok := r.Sink.(interface{ PlainErr(string) }); ok {
		s.PlainErr(text)
	}
}

func (r *Runner) printAttachments(atts []Attachment) {
	if s, ok := r.Sink.(interface{ Attached(string, int64) }); ok {
		for _, a := range atts {
			s.Attached(a.Display, int64(a.Size))
		}
	}
}

func (r *Runner) printContinue(title string) {
	if s, ok := r.Sink.(interface{ ContinueLine(string) }); ok {
		s.ContinueLine(title)
		return
	}
	if r.Sink != nil {
		r.Sink.Emit(event.Notice{Level: event.LevelMuted, Text: "↻ continuing session: " + title})
	}
}

func (r *Runner) printCompacted(n, before, after, window int) {
	if s, ok := r.Sink.(interface {
		Compacted(int, int, int, int, bool)
	}); ok {
		s.Compacted(n, before, after, window, true)
	}
}

func (r *Runner) warnLine(text string) {
	if s, ok := r.Sink.(interface{ WarnLine(string) }); ok {
		s.WarnLine(text)
		return
	}
	if r.Sink != nil {
		r.Sink.Emit(event.Notice{Level: event.LevelWarn, Text: text})
	}
}

func (r *Runner) toolOutput() io.Writer {
	if s, ok := r.Sink.(interface{ ToolOutput() io.Writer }); ok {
		return s.ToolOutput()
	}
	return io.Discard
}

func loadSessionByID(ctx context.Context, mem *memory.Guard, id string, cands []ResumeCandidate) ResumeCandidate {
	for _, c := range cands {
		if c.ID == id {
			if len(c.Messages) == 0 {
				c.Messages = LoadCompacted(ctx, mem, id, "", "")
			}
			return c
		}
	}
	msgs := LoadCompacted(ctx, mem, id, "", "")
	if msgs == nil {
		return ResumeCandidate{}
	}
	return ResumeCandidate{ID: id, Messages: msgs}
}

func (r *Runner) runProfile(ctx context.Context, client *llm.Client, snap sysctx.Snapshot, facts string, history []llm.Message, rec agent.Recorder, mem *memory.Guard, sessionID string, projectID *int64, req Request, cwd string, confirmer agent.Confirmer, dec *intent.Decision, routerTime time.Duration, thinkMode ThinkMode, storedText string) (int, string, int, bool) {
	plan := effortPlanFor(r.TurnEffort(), r.Profile)
	if dec == nil {
		return 1, "", 0, true
	}
	switch strings.ToLower(strings.TrimSpace(r.Profile.Language.Mode)) {
	case "en", "fr":
		dec.Language = strings.ToLower(strings.TrimSpace(r.Profile.Language.Mode))
	default:
		dec.Language = intent.ResolveLanguage(quote.Without(req.Text), saidBefore(ctx, mem, sessionID, history), dec.Language, r.Profile.Language.Default, r.Profile.Language.Languages)
	}
	lang := agent.ReplyInstruction(dec.Language)
	snap.Model = r.modelFacts("main")
	if req.General != nil {
		return r.runGeneral(ctx, req, teamTurn{history: history, rec: rec, mem: mem, sessionID: sessionID, asker: confirmer, dec: *dec, lang: lang, stored: storedText})
	}
	if req.Team != nil && req.isChat() {
		return r.runTeam(ctx, req, teamTurn{history: history, rec: rec, mem: mem, sessionID: sessionID, asker: confirmer, dec: *dec, lang: lang, stored: storedText})
	}
	if req.isChat() {
		return r.runChat(ctx, client, req, dec, chatTurn{system: snap.Model.String() + facts, lang: lang, history: history, rec: rec,
			mem: mem, sessionID: sessionID, confirmer: confirmer, storedText: storedText, think: thinkMode, plan: plan})
	}
	if req.waits && (dec.Intent == intent.Answer || dec.Intent == intent.Lookup) {
		// The code comes after the yes, so this is the first half of a build.
		build := *dec
		build.Intent = intent.Build
		if on, _ := r.tryFirst(req, &build, confirmer); on {
			dec.Intent = intent.Build
			r.setStatIntent(string(dec.Intent))
		}
	}
	if dec.Intent == intent.Answer {
		prompt := agent.AnswerPrompt + "\n" + lang
		if tools.NewSearch(r.Profile) != nil {
			prompt += "\n" + agent.SearchAnswerRule
		}
		if r.SlashHelp != "" {
			prompt += "\nSlash commands:\n" + r.SlashHelp
		}
		answerClient := client
		answerRole := "main"
		// The low preset keeps answers on the main model.
		prompt += req.shared.system(false, false)
		if !plan.mainOnly && !r.MainAnswers && !needsMain(req, history) && !r.sharedNeedsMain(ctx, req.shared) {
			if fc := r.fastAnswer(ctx, *dec, snap, history, req.Text, prompt+req.shared.text(), req.Trace); fc != nil {
				answerClient = fc
				answerRole = "fast"
			}
		}
		snap.Model = r.modelFacts(answerRole)
		think := answerThink(dec, r.Profile.AnswerThinking(), thinkMode)
		code, answer, ptok, used, esc := r.runAnswerWithStored(ctx, client, answerClient, snap, history, rec, req.Text, storedText, prompt, think, req, *dec, routerTime)
		if esc != "" && !r.escalated {
			r.escalated = true
			r.lastPromise = true
			r.lastUser = req.Text
			r.lastEscalate = esc
			dec.Intent = esc
			dec.Effort = intent.EffortHigh
			r.emitBadge(req, string(dec.Intent), true)
			// The answer already stored the user message; the escalated run
			// replays the same request without a second row.
			rec = newReuseUserRecorder(rec)
			req.shared.count(client, history, true)
		} else {
			r.lastPromise = intent.ClaimsAction(answer)
			if r.lastPromise {
				r.lastUser = req.Text
				r.lastEscalate = intent.EscalateIntent(quote.Without(req.Text), r.Profile.Router.ActionVerbs, r.Profile.Router.Targets)
			}
			return code, answer, ptok, used
		}
	}

	root := repo.Root(cwd)
	snap.RepoRoot = root
	sg, err := safety.NewAt(root, cwd)
	if err != nil {
		fmt.Fprintln(r.errw(), "konsolai:", err)
		return 1, "", 0, true
	}
	sg.SetExtraDeny(r.Profile.Safety.ExtraReadDeny, r.Profile.Safety.ExtraCommandDeny)
	home, _ := os.UserHomeDir()
	request := req.Text
	if req.held != nil {
		request = req.held.text
	}
	extras := safety.NamedRoots(quote.Without(request), home) // a quote opens no folder
	if len(extras) > 0 {
		sg.AllowRoots(extras)
	}
	lister := func(ctx context.Context) ([]string, error) {
		return repo.Files(ctx, root)
	}
	if req.Team != nil {
		return r.runTeam(ctx, req, teamTurn{guard: sg, history: history, files: lister, rec: rec, mem: mem, sessionID: sessionID, cwd: cwd, asker: confirmer, dec: *dec, lang: lang, stored: storedText})
	}
	toolOut := r.toolOutput()
	onWeb := func(url, title, text string) {
		if r.Ingest != nil {
			r.Ingest.EnqueueWeb(projectID, url, title, text)
		}
	}
	onRecall := func(ctx context.Context, query, scope string, k int) ([]rag.Hit, error) {
		if r.Embed == nil || mem.Store() == nil {
			return nil, nil
		}
		return rag.SearchTune(ctx, mem.Store(), r.Embed, r.Embed, r.Profile.Name, projectID, query, scope, k, rag.TuneFrom(r.Profile))
	}
	var scouts *scout.Turn
	var board *scout.Board
	var current *staging.Box
	waiting := func(ctx context.Context) bool {
		return current != nil && current.TryFirst && current.Waiting(ctx) > 0
	}
	defer r.endScouts()
	// The turn's scratch directory (run_shell cwd "scratch"): created on first
	// use under the OS temp dir, removed when the turn ends.
	scratch := tools.NewScratch()
	defer func() { _ = scratch.Remove() }()
	search := r.webSearch() // one for the turn: a no counts to its end
	var afterStop func(bool) (context.Context, bool)
	if req.AfterStop != nil {
		afterStop = func(atQuestion bool) (context.Context, bool) {
			next, ok := req.AfterStop(atQuestion)
			if ok {
				ctx = next // for the rest of this function too
				r.session.ctx = next
				scouts.SetContext(next)
				board.Stop() // the agents stop with the work
			}
			return next, ok
		}
	}
	why, offer := r.offerScouts(ctx, client, req, plan, sessionID, cwd, root)
	offer = offer && r.agentsMayGoRemote()
	if req.shared.hasFiles() && !r.sharedMayGo(ctx, req.shared, r.Profile.AgentsModel(), req.shared.files, false) {
		offer = false // the lead could tell them what is in the files
	}
	agentSystem := snap.String() + req.shared.rules()
	for attempt := 0; attempt < 2; attempt++ {
		var box *staging.Box
		tryFirst, planWhy := r.tryFirst(req, dec, confirmer)
		mode := dec.Intent // what the turn may do
		if req.held != nil {
			box, tryFirst, planWhy = req.held.box, true, ""
			req.held.used = true
		} else {
			if tryFirst && req.waits {
				// The user's own rule counts more than to work first.
				mode, tryFirst = intent.Lookup, false
			}
			// A lookup keeps nothing, so its box starts empty and ends with it.
			box = r.openBox(ctx, sg, mode == intent.Lookup, tryFirst, req.shared.forBox())
		}
		waits := mode != dec.Intent
		current = box
		var work *agent.Held
		boxHeld := false
		defer func() {
			if !boxHeld {
				box.Close()
			}
		}()
		if tryFirst && box.Off() {
			tryFirst, planWhy = false, "there is no sandbox"
		}
		if s, ok := r.Sink.(interface{ TryFirst(on bool) }); ok {
			s.TryFirst(tryFirst)
		}
		if planWhy != "" && r.Sink != nil && r.sayPlanFirst(req, confirmer, box) {
			r.Sink.Emit(event.Notice{Level: event.LevelMuted, Text: "plan first: " + planWhy})
		}
		if attempt == 0 && box != nil && box.Reason != "" && r.Sandbox.Status(ctx).State == sandbox.Active {
			// The machine is fine and this project is not, so no label says it.
			r.warnLine("no sandbox here: " + box.Reason + "; every command asks")
		}
		reg := r.Tools
		starts := !waits && r.startsApps(req, dec, confirmer)
		var looks *agent.LookOptions
		if tryFirst {
			looks = r.lookOptions(client)
		}
		opts := tools.Options{
			ReadOnlyShell:       mode == intent.Lookup,
			DocsTask:            dec.Task == intent.TaskDocs,
			Request:             request,
			OnWebFetch:          onWeb,
			Recall:              onRecall,
			DisplayLines:        r.Profile.DisplayLines(),
			ShellDefaultTimeout: r.Profile.ShellDefaultTimeout(),
			ShellMaxTimeout:     r.Profile.ShellMaxTimeout(),
			ShellWaitDelay:      r.Profile.ShellWaitDelay(),
			DisableWeb:          !r.Profile.WebOn(),
			Search:              search,
			Busy:                r.ToolBusy,
			Quiet:               r.ToolQuiet,
			ExtraSensitive:      r.Profile.Safety.ExtraSensitivePaths,
			Config:              r.Config,
			Scratch:             scratch,
			Box:                 box,
			StartApps:           starts,
			Look:                looks != nil && looks.Why == "",
			SessionID:           sessionID,
		}
		if reg == nil {
			reg = tools.NewRegistry(sg, toolOut, lister, memory.NewWebCache(mem), memory.NewFactStore(mem, r.Profile.Name, projectID, sessionID), opts)
		}
		opts.StartApps, opts.Look = false, false // the options go to the agents next, which start no app
		reg = registryForRAG(reg, r.Profile.RAGEnabled())
		var mcpOffered []string
		var mcpTools []tools.Tool
		var mcpHidden []tools.MCPHidden
		var mcpUnloaded []string
		if r.MCPRuntime != nil {
			// /set mcp can change trust, allow/deny and the cap between turns;
			// re-read the live profile so this request filters with the policy
			// the user has now, not the one captured at process start.
			r.MCPRuntime.UseProfile(r.Profile)
			// G2(b): a private MCP server's results need the same explicit
			// consent as a remote model, so --yes/approve-all never passes the
			// gate: only the explicit confirmation hook can say yes.
			if extra, hidden, unloaded, mcpErr := r.MCPRuntime.ToolsForCatalog(ctx, r.chat(), string(mode), r.Profile.Main().Remote(), false, r.MCPPrivateConfirm); mcpErr == nil {
				mcpUnloaded = unloaded
				for _, mt := range extra {
					mcpOffered = append(mcpOffered, mt.Spec().Function.Name)
				}
				mcpTools = extra
				mcpHidden = hidden
				reg = reg.Add(extra...)
			}
		}
		// v0.8 scouts: one scout turn per request, when the turn offers them
		// (offerScouts). A scout gets the parent's guard, files, web
		// cache and tool options, and only the MCP tools this turn already
		// passed through the parent's gates.
		if scouts == nil && offer {
			base := r.scoutBase(scout.Config{
				Guard: sg, Files: lister, WebCache: memory.NewWebCache(mem), Options: opts,
				RAG: r.Profile.RAGEnabled(), MCP: mcpTools, Sink: r.Sink, System: agentSystem, Lang: lang,
				MaxSteps: r.Profile.MaxStepsFor("lookup"), Temperature: r.Profile.TemperatureFor("lookup"),
				ModelCall: modelCallEvent, CallTrace: r.agentCallTrace(ctx), Waiting: waiting,
			}, r.servingModel(ctx, client, "main"))
			base.Budget, base.Effort, base.Why = plan.agentBudget, plan.preset, why
			scouts = r.beginScouts(ctx, client, base, mem, sessionID)
		}
		// Group 4: the non-blocking task board runs alongside the legacy scout
		// turn; it adds agent_spawn/agent_wait and guards finish, so the lead
		// keeps working while its agents do.
		if board == nil && offer {
			base := r.scoutBase(scout.Config{
				Guard: sg, Files: lister, WebCache: memory.NewWebCache(mem), Options: opts,
				RAG: r.Profile.RAGEnabled(), MCP: mcpTools, Sink: r.Sink, System: agentSystem, Lang: lang,
				MaxSteps: r.Profile.MaxStepsFor("lookup"), Temperature: r.Profile.TemperatureFor("lookup"),
				ModelCall: modelCallEvent, CallTrace: r.agentCallTrace(ctx), Waiting: waiting,
			}, r.servingModel(ctx, client, "main"))
			base.Budget, base.Effort, base.Why = plan.agentBudget, plan.preset, why
			board = r.beginTaskBoard(ctx, base, mem, sessionID)
		}
		if board != nil {
			// Also in the act run of a lookup that stepped up.
			reg = reg.Add(board.Tools()...)
			if finish, ok := reg.Get("finish"); ok {
				reg = reg.Replace("finish", scout.FinishTool(finish, board))
			}
		}
		sharedNames := []string{}
		if list := req.shared.tools(); len(list) > 0 {
			reg = reg.Add(list...)
			sharedNames = []string{tools.SearchSharedName, tools.ReadSharedName}
		}
		var scoutNames []string
		if scouts != nil {
			reg = reg.Add(scouts.Tool())
			scoutNames = []string{scout.ToolName}
		}
		if board != nil {
			// Group 4: the blocking scout is replaced in the offered list by the
			// non-blocking agent tools; it stays registered (hidden from the
			// specs below) so recorded scout calls/tests still decode.
			scoutNames = []string{scout.SpawnToolName, scout.WaitToolName}
		}
		cfg := agent.Config{
			Client:            client,
			Tools:             reg,
			Confirmer:         confirmer,
			Out:               r.out(),
			Recorder:          rec,
			History:           req.shared.around(history),
			AutoApprove:       req.Yes || r.Profile.Agent.Approve == "all_safe",
			Approve:           r.Profile.Agent.Approve,
			Prompt:            agent.ActPrompt + "\n" + lang,
			ThinkingPolicy:    policyFor(*dec, r.Profile, thinkMode),
			ThinkingMaxTokens: r.Profile.ThinkingMaxTokens(),
			PlanThink:         r.Profile.PlanThink(),
			Trace:             req.Trace,
			SessionID:         sessionID,
			Intent:            string(mode),
			RouterTime:        routerTime,
			Err:               r.errw(),
			Plain:             req.Plain,
			HideStats:         !r.Profile.ShowStatsLine(),
			StepHandoff:       stepHandoff(board),
			Sink:              r.Sink,
			Task:              string(dec.Task),
			Stats:             &agent.Stats{},
			Pricing:           r.turnPricing(true),
			OnShell:           r.RememberShell,
			Guard:             sg,
			NamedRoots:        extras,
			StoredTask:        storedText,
			Pictures:          req.Pictures,
			Pick:              req.pick,
			CallTrace:         r.callTrace(),
			Box:               box,
			Apps:              r.Apps,
			Yes:               req.Yes && !req.Attended,
			Plan:              &agent.PlanWatch{},
		}
		if files, cmds, text, ok := agent.RestoreApprovedPlan(history); ok && strings.Contains(req.Text, continueNote) {
			cfg.ResumePlan = true
			cfg.PlanFiles = files
			cfg.PlanCmds = cmds
			cfg.PlanText = text
		}
		facts := facts + req.shared.system(true, box != nil && !box.Off() && req.shared.hasFiles())
		sys := snap.String() + facts
		if len(extras) > 0 {
			sys += "\nAlso allowed this turn (named by the user): " + safety.DisplayRoots(extras, home)
		}
		sub := ""
		if inSubproject(cwd, root) {
			sub = "\n" + agent.SubprojectNote
		}
		switch mode {
		case intent.Lookup:
			// Group 4: include the legacy scout in the registry so an old
			// recorded call still decodes, but hide it from the offered specs
			// when the board replaced it.
			names := append(append(lookupToolNames(r.Profile.RAGEnabled()), mcpOffered...), append(scoutNames, sharedNames...)...)
			if board != nil {
				names = append(names, scout.ToolName)
			}
			cfg.Tools, cfg.AllTools = reg.Named(names...), reg
			if board != nil {
				cfg.Tools = cfg.Tools.Hide(scout.ToolName)
			}
			cfg.Prompt = agent.LookupPrompt + "\n" + lang + sub
			cfg.MaxSteps = plan.steps(r.Profile, "lookup")
			cfg.ExploreBudget = r.Profile.ExploreBudgetFor("lookup", string(dec.Task))
			cfg.ExploreNote = agent.ExploreNoteLookup
			if waits {
				waitConfig(&cfg, lang+sub)
			}
		case intent.Build:
			cfg.Prompt = agent.CodePrompt + "\n" + lang + "\n" + agent.ScopeRule + sub
			cfg.MaxSteps = plan.steps(r.Profile, "build")
			cfg.RequirePlan = r.Profile.NeedPlan("build", false)
			cfg.ExploreBudget = r.Profile.ExploreBudgetFor("build", string(dec.Task))
			cfg.ExploreNote = agent.ExploreNoteBuild
			sys = codeContext(ctx, snap, root) + facts
		default:
			cfg.Prompt = agent.ActPrompt + "\n" + lang + "\n" + agent.ScopeRule + sub
			cfg.RequirePlan = r.Profile.NeedPlan("act", dec.EffectiveEffort() == intent.EffortHigh)
			cfg.MaxSteps = plan.steps(r.Profile, "act")
			cfg.ExploreBudget = r.Profile.ExploreBudgetFor("act", string(dec.Task))
			cfg.ExploreNote = agent.ExploreNoteLookup
		}
		// Group 4: on every intent the legacy blocking scout is hidden from the
		// offered specs while the non-blocking board tools take its place.
		if board != nil && mode != intent.Lookup {
			cfg.Tools = cfg.Tools.Hide(scout.ToolName)
		}
		// v0.8.2: the main agent of an act or build turn may ask one clarifying
		// question before its plan; scouts and lookup or answer turns never can.
		cfg.Clarify = mode == intent.Act || mode == intent.Build
		// Tools kept from this turn are named to the model: which server, how
		// many, why, and the command that offers them.
		if note := tools.MCPHiddenNote(mcpHidden); note != "" {
			sys += "\n" + note
		}
		if note := tools.MCPUnloadedNote(mcpUnloaded); note != "" {
			sys += "\n" + note
		}
		if _, ok := cfg.Tools.Get(tools.WebSearchName); ok {
			cfg.Prompt += "\n" + agent.SearchRule
		}
		if board != nil {
			cfg.Prompt += "\n" + scout.UseRule
		}
		if starts {
			cfg.Prompt = tools.WithStartCommand(cfg.Prompt)
		}
		if tryFirst {
			tryFirstConfig(&cfg, isGit(root))
			cfg.Look = looks
			if r.Profile.Auto() {
				autoConfig(ctx, &cfg, root, req.plan)
			}
			cfg.CanUndo = mem.Store() != nil
			// On a page without a history nothing says whose work it is.
			if cfg.AfterStop = afterStop; afterStop != nil && (sessionID != "" || !req.FullHistory) {
				cfg.Hold = func(h *agent.Held) { work = h }
			}
			if req.held != nil {
				cfg.Held, cfg.Reopen = req.held.work, req.BringBack
			}
		}
		cfg.Temperature = r.Profile.TemperatureFor(string(dec.Intent))
		cfg.ToolChoiceMode = r.Profile.ChatToolChoiceFor(r.Profile.Roles.Main)
		cfg.AnswerPanel = r.Profile.AnswerPanelOn()
		cfg.JSONMaxLines = r.Profile.JSONMaxLines()
		cfg.TopP = r.Profile.LLM.TopP
		cfg.TokenCap = r.Profile.TokenCap(string(dec.Intent))
		cfg.ElideTrigger = r.Profile.ElideTrigger()
		cfg.ElideTarget = r.Profile.ElideTarget()
		cfg.IdenticalRejects = r.Profile.IdenticalRejectLimit()

		if dec.Intent == intent.Lookup && !r.escalated {
			r.emitBadge(req, "lookup", false)
		}

		cfg.Serving = r.servingModel(ctx, client, "main")
		r.Serving = cfg.Serving
		cfg.OnToolsOffered = offeredToolsTracer(mode, cfg.RequirePlan)
		err = agent.Run(ctx, cfg, sys, req.Text)
		if dec.Intent == intent.Lookup && errors.Is(err, tools.ErrLookupMutating) {
			// Once at most, also after a step up from answer: it is no lookup then.
			r.escalated = true
			dec.Intent = intent.Act
			// What the user answered so far.
			recordFlow(ctx, cfg, *dec, err)
			r.emitBadge(req, "act", true)
			// The lookup run already stored the user message; the act rerun
			// replays the same request without a second row.
			rec = newReuseUserRecorder(rec)
			box.Close()
			continue
		}
		stopped := ctx.Err() != nil || errors.Is(err, context.Canceled) || errors.Is(err, agent.ErrAborted)
		if stopped {
			board.Close()
		}
		if serr := agent.SettleBox(ctx, cfg, stopped); serr != nil && err == nil {
			err = serr
		}
		if err == nil && cfg.Plan.Nothing() {
			err = agent.ErrNothingChanged
		}
		recordFlow(ctx, cfg, *dec, err)
		if waits && err == nil {
			waiting := *dec
			r.waited = &waiting
		}
		r.lastStart = startOf(cfg, err)
		if tryFirst {
			r.lastOutcome = cfg.Stats.Outcome
		}
		if work != nil {
			box.Rest()
			h := &heldTurn{key: heldKey(sessionID, cwd), box: box, work: work, dec: *dec, text: request, cwd: cwd, until: time.Now().Add(HeldFor)}
			h.hold()
			boxHeld = true
		}
		if dec.Intent == intent.Build {
			if lines := diffStatLines(root); len(lines) > 0 && r.Sink != nil {
				r.Sink.Emit(event.DiffStat{Files: lines})
			}
		}
		return r.afterRun(ctx, cfg, err, mem, sessionID, cwd, req.Trace)
	}
	return 1, "", 0, true
}

// afterRun turns the end of an agent run into the result of runProfile, and
// says on the error stream why a run failed.
func (r *Runner) afterRun(ctx context.Context, cfg agent.Config, err error, mem *memory.Guard, sessionID, cwd string, trace bool) (int, string, int, bool) {
	tok := 0
	if cfg.Stats != nil {
		tok = cfg.Stats.LastPromptTokens
	}
	if err == nil {
		return 0, "", tok, true
	}
	if ctx.Err() != nil || errors.Is(err, context.Canceled) {
		return 130, "", tok, true
	}
	if errors.Is(err, agent.ErrAborted) {
		fmt.Fprintln(r.errw(), "konsolai: aborted")
		return 3, "", tok, true
	}
	if errors.Is(err, agent.ErrStoppedKept) {
		// The user saw the reason and kept the work, so this is no failure.
		r.goOn = mayGoOn(err)
		var checks []store.ActionRow
		if cfg.Stats != nil {
			checks = checkRows(cfg.Stats.LastCheck, nil)
		}
		r.lastReason = redact.String(strings.TrimPrefix(err.Error(), "agent: ")) + lastCheckWords(checks, cwd) + " · nobody checked the whole"
		fmt.Fprintf(r.errw(), "konsolai: %s\n", r.lastReason)
		return ExitDoneWithWarnings, "", tok, true
	}
	var lastCheck *agent.CheckRun
	if cfg.Stats != nil {
		lastCheck = cfg.Stats.LastCheck
	}
	if errors.Is(err, agent.ErrMaxSteps) || errors.Is(err, agent.ErrStalled) {
		// A stop right after a passing check is not a failure: the most
		// recent verification succeeded, the model only never called finish.
		if lastCheck.Passed() {
			r.lastReason = failureReasonFor(err, cfg.MaxSteps, checkRows(lastCheck, nil), cwd, false)
			fmt.Fprintf(r.errw(), "konsolai: done with warnings: %s\n", r.lastReason)
			return ExitDoneWithWarnings, "", tok, true
		}
	}
	if errors.Is(err, agent.ErrMaxSteps) {
		r.lastReason = failureReasonFor(err, cfg.MaxSteps, checkRows(lastCheck, nil), cwd, false)
		fmt.Fprintf(r.errw(), "konsolai: stopped after %d steps without finishing\n", cfg.MaxSteps)
		return 4, "", tok, true
	}
	if code := limitCode(err); code != 0 {
		r.lastReason = failureReasonFor(err, cfg.MaxSteps, checkRows(lastCheck, nil), cwd, false)
		fmt.Fprintf(r.errw(), "konsolai: stopped: %s; the task was not completed\n", strings.TrimPrefix(err.Error(), "agent: "))
		return code, "", tok, true
	}
	if errors.Is(err, agent.ErrRejected) || errors.Is(err, agent.ErrStalled) || errors.Is(err, agent.ErrMarkupLeak) {
		var stored []store.ActionRow
		if cfg.Stats == nil {
			stored = lastCheckActions(ctx, mem, sessionID)
		}
		checks := checkRows(lastCheck, stored)
		r.lastReason = failureReasonFor(err, cfg.MaxSteps, checks, cwd, false)
		fmt.Fprintf(r.errw(), "konsolai: stopped: %s; the task was not completed\n", strings.TrimPrefix(err.Error(), "agent: "))
		return 5, "", tok, true
	}
	if errors.Is(err, agent.ErrNothingChanged) {
		r.lastReason = err.Error()
		fmt.Fprintln(r.errw(), "konsolai:", r.lastReason)
		return 5, "", tok, true
	}
	if errors.Is(err, agent.ErrNoAnswer) {
		r.lastReason = failureReasonFor(err, cfg.MaxSteps, nil, cwd, false)
	}
	if errors.Is(err, agent.ErrRefused) {
		// The answer already states the refusal; the one-shot run exits with
		// the dedicated refused code.
		return 6, "", tok, true
	}
	if errors.Is(err, agent.ErrNoAnswer) {
		fmt.Fprintln(r.errw(), "konsolai: the model returned no answer")
		return 1, "", tok, true
	}
	if errors.Is(err, agent.ErrNoPlan) {
		fmt.Fprintln(r.errw(), "konsolai: the model did not call propose_plan after the nudge; the task was not started")
		return 1, "", tok, true
	}
	if errors.Is(err, agent.ErrContextOverflow) {
		r.lastReason = reasonOverflow
		fmt.Fprintln(r.errw(), err.Error())
		return 1, "", tok, true
	}
	r.modelFailed(r.Profile.MainEndpoint(), err, trace)
	if config.IsRemoteRefusal(err) {
		return 6, "", tok, true
	}
	return 1, "", tok, true
}

const (
	reasonOverflow = "the conversation no longer fits the model's context; start a new session"
	reasonStore    = "the session store failed"
)

// storeFailed reports an error of the database and says what it was, without
// secrets. The page gets only the short reason.
func (r *Runner) storeFailed(err error) bool {
	if !store.Failed(err) {
		return false
	}
	r.lastReason = reasonStore
	fmt.Fprintf(r.errw(), "konsolai: %s: %s\n", reasonStore, redact.String(strings.Join(strings.Fields(err.Error()), " ")))
	return true
}

const fastWindowFillPct = 60

func FastWindowTooFull(est, window int) bool {
	return FastWindowTooFullRatio(est, window, 0)
}

func FastWindowTooFullRatio(est, window int, ratio float64) bool {
	if window <= 0 {
		window = 8192
	}
	if ratio <= 0 || ratio >= 1 {
		ratio = float64(fastWindowFillPct) / 100
	}
	return float64(est) > float64(window)*ratio
}

// answerSystem is the answer turn's system prompt: the brief environment, the
// model facts, and the answer instructions.
func answerSystem(extra string, snap sysctx.Snapshot) string {
	content := extra + "\n\n" + snap.Brief()
	if facts := snap.Model.String(); facts != "" {
		content += "\n\n" + facts
	}
	return content
}

// answerPromptTokens estimates the answer prompt on the fast client.
func (r *Runner) answerPromptTokens(ctx context.Context, fc *llm.Client, snap sysctx.Snapshot, history []llm.Message, query, extra string) int {
	_, _ = fc.ResolveModel(ctx)
	msgs := []llm.Message{{Role: llm.RoleSystem, Content: answerSystem(extra, snap)}}
	msgs = append(msgs, SanitizeAnswerHistory(history)...)
	msgs = append(msgs, llm.Message{Role: llm.RoleUser, Content: query})
	return fc.EstimatePromptTokens(msgs, nil)
}

// fastAnswer returns the fast client when this answer may stream on it. Fast
// answers only greetings and effort-none turns whose prompt is under
// router.answer_main_above_tokens; a zero threshold disables the token gate.
func (r *Runner) fastAnswer(ctx context.Context, dec intent.Decision, snap sysctx.Snapshot, history []llm.Message, query, extra string, trace bool) *llm.Client {
	fc := r.fastClient()
	if fc == nil {
		return nil
	}
	greeting := LooksLikeGreeting(query)
	if !greeting && dec.EffectiveEffort() != intent.EffortNone {
		return nil
	}
	if !fc.Reachable(ctx) {
		return nil
	}
	est := r.answerPromptTokens(ctx, fc, snap, history, query, extra)
	limit := r.Profile.Router.AnswerMainAboveTokens
	if limit > 0 && !greeting && est >= limit {
		if trace {
			fmt.Fprintf(r.errw(), "fast model skipped (prompt %d tokens reaches router.answer_main_above_tokens %d)\n", est, limit)
		}
		return nil
	}
	if FastWindowTooFullRatio(est, fc.ContextWindow(), r.Profile.FastGuardRatio()) {
		if trace {
			fmt.Fprintln(r.errw(), "fast model skipped (history too large)")
		}
		return nil
	}
	return fc
}

// runAnswer is the historical entry point: the stored user message is the query.
func (r *Runner) runAnswer(ctx context.Context, main, client *llm.Client, snap sysctx.Snapshot, history []llm.Message, rec agent.Recorder, query, extra string, think bool, req Request, dec intent.Decision, routerTime time.Duration) (int, string, int, bool, intent.Intent) {
	return r.runAnswerWithStored(ctx, main, client, snap, history, rec, query, query, extra, think, req, dec, routerTime)
}

// runAnswerWithStored is runAnswer with an explicit stored user text, so a
// frontend-added model context stays out of the transcript.
func (r *Runner) runAnswerWithStored(ctx context.Context, main, client *llm.Client, snap sysctx.Snapshot, history []llm.Message, rec agent.Recorder, query, storedText, extra string, think bool, req Request, dec intent.Decision, routerTime time.Duration) (int, string, int, bool, intent.Intent) {
	if rec == nil {
		rec = agent.NopRecorder{}
	}
	system := llm.Message{Role: llm.RoleSystem, Content: agent.WithPickRule(agent.WithPictureRule(answerSystem(extra, snap), req.Pictures, history), req.pick, history)}
	user := llm.Message{Role: llm.RoleUser, Content: query + req.pick, Pictures: req.Pictures}
	storedUser := user
	if strings.TrimSpace(storedText) != "" {
		storedUser.Content = storedText + req.pick
	}
	msgs := []llm.Message{system}
	msgs = append(msgs, req.shared.around(SanitizeAnswerHistory(history))...)
	msgs = append(msgs, user)
	_ = rec.Message(ctx, storedUser)

	usedMain := client == main
	t0 := time.Now()
	gate := &answerGate{dst: nil, onRelease: func() {
		r.emitBadge(req, string(dec.Intent), false)
	}}
	call := answerCall{
		msgs: msgs, tools: answerEscalateTools(client, main), think: think,
		out: gate, errw: r.errw(),
		temp: r.Profile.TemperatureFor("answer"), topP: r.Profile.LLM.TopP,
		tokenCap:    r.Profile.AnswerEffortCap(string(dec.EffectiveEffort())),
		thinkBudget: r.Profile.ThinkingMaxTokens(),
		retryTokens: r.Profile.TokenCap("answer") + r.Profile.ThinkingMaxTokens(),
		trace:       r.callTrace(), sink: r.Sink,
	}
	out, calls, usage, streamErr := streamAnswer(ctx, client, call)
	cut := errors.Is(streamErr, llm.ErrTruncated)
	fastEmpty := streamErr == nil && !usedMain && strings.TrimSpace(out) == "" && len(calls) == 0 && !gate.released
	if (streamErr != nil && !cut && !usedMain && !gate.released) || fastEmpty {
		if req.Trace {
			fmt.Fprintln(r.errw(), "fast model failed; retrying on main")
		}
		traceFastFallback("answer", streamErr)
		client = main
		usedMain = true
		gate.reset()
		call.tools = answerEscalateTools(client, main)
		out, calls, usage, streamErr = streamAnswer(ctx, client, call)
		cut = errors.Is(streamErr, llm.ErrTruncated)
	}
	// The terminal sink renders the answer panel from AnswerEnded. A nil sink
	// draws nothing, so the core never owns the panel here.
	if streamErr == nil && strings.TrimSpace(out) == "" && len(calls) == 0 && !gate.released {
		gate.reset()
		call.msgs = append(append([]llm.Message{system}, req.shared.around(nil)...), user)
		out, calls, usage, streamErr = streamAnswer(ctx, client, call)
		cut = errors.Is(streamErr, llm.ErrTruncated)
	}
	modelTime := time.Since(t0)
	if req.Trace {
		for _, c := range []*llm.Client{client, main} {
			if c != nil && c.LastReasoningFallback() != "" {
				fmt.Fprintf(r.errw(), "reasoning_effort not supported with tools; using %s for this model (retried once)\n", c.LastReasoningFallback())
				break
			}
		}
	}
	ptok := 0
	if usedMain {
		ptok = usage.PromptTokens
	}
	if streamErr != nil && !cut {
		r.answerCut = false
		if errors.Is(streamErr, context.Canceled) {
			return 130, out, ptok, usedMain, ""
		}
		if errors.Is(streamErr, agent.ErrContextOverflow) {
			r.lastReason = reasonOverflow
			fmt.Fprintln(r.errw(), streamErr.Error())
			return 1, out, ptok, usedMain, ""
		}
		r.modelFailed(r.Profile.MainEndpoint(), streamErr, req.Trace)
		if config.IsRemoteRefusal(streamErr) {
			return 6, out, ptok, usedMain, ""
		}
		return 1, out, ptok, usedMain, ""
	}
	if esc := parseEscalate(calls); esc != "" && !r.escalated {
		gate.discard()
		return 0, out, ptok, usedMain, esc
	}
	if strings.TrimSpace(out) == "" && !cut {
		r.answerCut = false
		fmt.Fprintln(r.errw(), "konsolai: the model returned no answer")
		return 1, out, ptok, usedMain, ""
	}
	if !r.escalated && intent.ClaimsAction(out) {
		esc := intent.EscalateIntent(quote.Without(query), r.Profile.Router.ActionVerbs, r.Profile.Router.Targets)
		if gate.released {
			r.warnLine("the previous reply claimed an action that was not performed; retrying as " + string(esc))
		} else {
			gate.discard()
		}
		return 0, out, ptok, usedMain, esc
	}
	if !gate.released {
		gate.release()
	}
	if cut {
		if r.Sink != nil {
			r.Sink.Emit(event.Notice{Level: event.LevelMuted, Text: fmt.Sprintf("· cut at %d tokens; ask 'continue' for more", usage.CompletionTokens)})
		}
		r.answerCut = true
	} else {
		r.answerCut = false
	}
	if strings.TrimSpace(out) != "" {
		_ = rec.Message(ctx, llm.Message{Role: llm.RoleAssistant, Content: out})
	}
	servingRole := "fast"
	if usedMain || client == main {
		servingRole = "main"
	}
	serving := r.servingModel(ctx, client, servingRole)
	r.Serving = serving
	st := agent.Stats{
		Steps:            1,
		ModelTime:        modelTime,
		MaxStep:          modelTime,
		PromptTokens:     usage.PromptTokens,
		LastPromptTokens: usage.PromptTokens,
		CachedTokens:     usage.CachedTokens,
		CompletionTokens: usage.CompletionTokens,
		ReasoningTokens:  usage.ReasoningTokens,
		RouterTime:       routerTime,
		Pricing:          r.turnPricing(usedMain),
		Serving:          serving,
	}
	if req.Trace {
		r.plainErr(agent.FormatTraceServing(serving, 1, think, modelTime, usage.PromptTokens, usage.CompletionTokens, usage.ReasoningTokens, main.ContextWindow(), nil))
	}
	if r.Sink != nil && (r.Profile.ShowStatsLine() || req.Trace) {
		r.Sink.Emit(event.StatsReady{Stats: turnStatsEvent(st, string(dec.Intent))})
	}
	return 0, out, ptok, usedMain, ""
}

func SanitizeAnswerHistory(hist []llm.Message) []llm.Message {
	var keep []llm.Message
	for _, m := range hist {
		switch m.Role {
		case llm.RoleTool:
			continue
		case llm.RoleAssistant:
			if strings.TrimSpace(m.Content) == "" && len(m.ToolCalls) > 0 {
				continue
			}
			// Tool replies are dropped from an answer history, so the calls they
			// answered must go too or the provider rejects the list.
			m.ToolCalls = nil
			keep = append(keep, m)
		case llm.RoleUser:
			keep = append(keep, m)
		}
	}
	if len(keep) > 12 {
		keep = keep[len(keep)-12:]
	}
	return keep
}

// StreamAnswer streams one answer into the given terminal sink. With no sink
// it returns the text without drawing anything.
func StreamAnswer(ctx context.Context, client *llm.Client, msgs []llm.Message, think, _ bool, outw, errw io.Writer, temp, topP float64, sinks ...event.Sink) (string, llm.Usage, error) {
	var sink event.Sink
	if len(sinks) > 0 {
		sink = sinks[0]
	}
	out, _, usage, err := streamAnswer(ctx, client, answerCall{msgs: msgs, think: think, out: outw, errw: errw, temp: temp, topP: topP, sink: sink})
	return out, usage, err
}

func answerEscalateTools(client, main *llm.Client) []llm.ToolSpec {
	if client == nil || main == nil || client != main {
		return nil
	}
	return []llm.ToolSpec{EscalateTool}
}

// answerCall is one streamed answer request.
type answerCall struct {
	msgs  []llm.Message
	tools []llm.ToolSpec
	think bool
	out   io.Writer
	errw  io.Writer
	temp  float64
	topP  float64
	// tokenCap limits the visible answer; 0 keeps the default cap.
	tokenCap int
	// thinkBudget is the thinking budget of a thinking answer. The client adds
	// it, or the headroom of a model that reasons, on top of the cap.
	thinkBudget int
	// retryTokens is the total cap of the one retry after a reply that was all
	// reasoning.
	retryTokens int
	trace       func(llm.CallTrace)
	sink        event.Sink
}

// maxTokens caps the visible answer inside the room PrepareCall found.
func (a answerCall) maxTokens(room int) int {
	if a.tokenCap > 0 {
		return min(room, a.tokenCap)
	}
	return room
}

func streamAnswer(ctx context.Context, client *llm.Client, call answerCall) (string, []llm.ToolCall, llm.Usage, error) {
	msgs, tools, sink := call.msgs, call.tools, call.sink
	outw, errw := call.out, call.errw
	if errw == nil {
		errw = io.Discard
	}
	var filter llm.ThinkFilter
	var collected strings.Builder
	busy := func(label string) {
		if sink != nil {
			sink.Emit(event.Busy{ID: "answer", Label: label, On: true})
		}
	}
	busySet := func(label string) {
		if sink != nil {
			sink.Emit(event.Busy{ID: "answer", Label: label, On: true})
		}
	}
	busyStop := func() {
		if sink != nil {
			sink.Emit(event.Busy{ID: "answer", On: false})
		}
	}
	// The live page reports the answer stream's waiting/thinking/streaming
	// status. Only a sink that opts into live events gets the frames, so the
	// terminal and headless ordered event lists are unchanged.
	var progress func(llm.Progress)
	var onReasoning func(string)
	flushReasoning := func() {}
	var emitter *event.ModelStatusEmitter
	if event.WantsLiveEvents(sink) {
		emitter, progress = agent.TrackModelStatus(sink, nil)
		emitter.Start()
		defer emitter.Stop()
		onReasoning, flushReasoning = agent.TrackReasoning(sink, nil)
		defer flushReasoning()
	}
	busy("thinking")
	first := true
	onRetry := func(rt llm.Retry) {
		// The new answer starts from nothing.
		filter = llm.ThinkFilter{}
		collected.Reset()
		if g, ok := outw.(*answerGate); ok && !g.released {
			g.hold.Reset()
		}
		flushReasoning()
		if sink != nil {
			sink.Emit(agent.RetryEvent(rt))
			first = true
			busy("thinking")
		}
		emitter.Start()
	}
	var consider streamConsiderer
	if c, ok := outw.(streamConsiderer); ok {
		consider = c
	}
	if _, err := client.ResolveModel(ctx); err != nil {
		busyStop()
		return "", nil, llm.Usage{}, err
	}
	_, maxTok, elide, err := agent.PrepareCall(client, msgs, tools, "answer")
	if err != nil {
		busyStop()
		return "", nil, llm.Usage{}, err
	}
	if elide.Count > 0 {
		fmt.Fprintln(errw, agent.FormatElide(elide, client.ContextWindow()))
	}
	temp := call.temp
	if temp <= 0 {
		temp = 0.3
	}
	budget := 0
	if call.think {
		budget = call.thinkBudget
		if budget <= 0 {
			budget = 4096
		}
	}
	msg, usage, err := client.StreamTools(ctx, msgs, tools, llm.ChatOptions{
		Thinking: call.think, ThinkingBudget: budget, Temperature: temp, TopP: call.topP, MaxTokens: call.maxTokens(maxTok),
		ReasoningRetryTokens: call.retryTokens,
		Trace:                call.trace,
		OnReasoning:          onReasoning,
		OnRetry:              onRetry,
		OnProgress: func(p llm.Progress) {
			busySet(agent.ProgressLabel("thinking", p))
			if progress != nil {
				progress(p)
			}
		},
	}, func(delta string) error {
		s := filter.Write(delta)
		if first && s != "" {
			busyStop()
			first = false
		}
		collected.WriteString(s)
		if s != "" && sink != nil {
			sink.Emit(event.TextDelta{Text: s})
		}
		if consider != nil {
			consider.Consider(collected.String())
		}
		return nil
	})
	if first {
		busyStop()
	}
	rest := filter.Flush()
	collected.WriteString(rest)
	if rest != "" {
		if sink != nil {
			sink.Emit(event.TextDelta{Text: rest})
		}
		if consider != nil {
			consider.Consider(collected.String())
		}
	}
	if consider != nil {
		consider.Consider(collected.String())
	}
	if err != nil {
		busyStop()
		if llm.IsDropped(err) {
			return "", nil, usage, err // half an answer is none
		}
		return collected.String(), nil, usage, err
	}
	out := strings.TrimLeft(collected.String(), "\r\n")
	if out == "" {
		out = strings.TrimLeft(msg.Content, "\r\n")
	}
	busyStop()
	// A provider that answered with a plain message (no streamed deltas) drew
	// nothing on the historical path; keep that byte behavior.
	if sink != nil && collected.Len() > 0 {
		sink.Emit(event.AnswerEnded{Text: out, Kind: event.AnswerStream})
	}
	return out, msg.ToolCalls, usage, nil
}

func codeContext(ctx context.Context, snap sysctx.Snapshot, root string) string {
	var b strings.Builder
	b.WriteString(snap.String())
	b.WriteString("\n\nrepo root: ")
	b.WriteString(root)
	proj := repo.Detect(root)
	if len(proj.Kinds) > 0 {
		b.WriteString("\nproject kinds: ")
		b.WriteString(strings.Join(proj.Kinds, ", "))
	}
	if len(proj.Commands) > 0 {
		b.WriteString("\nproject commands:\n")
		for _, c := range proj.Commands {
			b.WriteString("- ")
			b.WriteString(c)
			b.WriteByte('\n')
		}
	}
	files, err := repo.Files(ctx, root)
	if err == nil {
		if m := repo.Map(files, 120); m != "" {
			b.WriteString("\nrepo map:\n")
			b.WriteString(m)
			b.WriteByte('\n')
		}
	}
	instr, err := repo.Instructions(root)
	if err == nil && instr != "" {
		b.WriteString("\nproject instructions:\n")
		b.WriteString(instr)
		if !strings.HasSuffix(instr, "\n") {
			b.WriteByte('\n')
		}
	}
	return b.String()
}

func AttachMemories(user string, hits []rag.Hit) (string, int) {
	if len(hits) == 0 {
		return user, 0
	}
	return rag.PrependMemory(user, hits), len(hits)
}

func registryForRAG(reg *tools.Registry, rag bool) *tools.Registry {
	if rag {
		return reg
	}
	return reg.Without("recall")
}

func lookupToolNames(rag bool) []string {
	names := []string{"list_dir", "read_file", "outline", "search", "find_files", "web_fetch", tools.WebSearchName}
	if rag {
		names = append(names, "recall")
	}
	return append(names, "run_shell", "finish")
}

func inSubproject(cwd, root string) bool {
	c, err := filepath.EvalSymlinks(cwd)
	if err != nil {
		c = filepath.Clean(cwd)
	}
	rt, err := filepath.EvalSymlinks(root)
	if err != nil {
		rt = filepath.Clean(root)
	}
	return c != rt
}

// streamConsiderer releases held answer text once it is safe to show.
type streamConsiderer interface {
	Consider(text string)
}

// answerGate holds rendered answer bytes until the first complete line is
// not a promise, then copies them to dst. A pure promise stays unreleased
// so the caller can discard it and escalate.
type answerGate struct {
	dst       io.Writer
	hold      bytes.Buffer
	released  bool
	suppress  bool
	onRelease func()
}

func (g *answerGate) Write(p []byte) (int, error) {
	if g == nil {
		return len(p), nil
	}
	if g.released {
		if g.dst == nil {
			return len(p), nil
		}
		return g.dst.Write(p)
	}
	return g.hold.Write(p)
}

func (g *answerGate) Consider(text string) {
	if g == nil || g.released || g.suppress {
		return
	}
	if strings.TrimSpace(text) == "" || !strings.Contains(text, "\n") {
		return
	}
	if intent.ClaimsAction(text) {
		return
	}
	g.release()
}

func (g *answerGate) release() {
	if g == nil || g.released || g.suppress {
		return
	}
	g.released = true
	if g.onRelease != nil {
		fn := g.onRelease
		g.onRelease = nil
		fn()
	}
	if g.hold.Len() == 0 || g.dst == nil {
		g.hold.Reset()
		return
	}
	_, _ = io.Copy(g.dst, &g.hold)
	g.hold.Reset()
}

func (g *answerGate) discard() {
	if g == nil {
		return
	}
	g.suppress = true
	g.hold.Reset()
}

func (g *answerGate) reset() {
	if g == nil {
		return
	}
	g.released = false
	g.suppress = false
	g.hold.Reset()
}

func diffStatLines(root string) []string {
	if _, err := os.Stat(filepath.Join(root, ".git")); err != nil {
		return nil
	}
	out, err := exec.Command("git", "-C", root, "diff", "--stat").Output()
	if err != nil {
		return nil
	}
	s := strings.TrimRight(string(out), "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

// greetingSet holds the short greetings the fast model may answer. Anything
// else needs effort "none" and a prompt under router.answer_main_above_tokens.
var greetingSet = map[string]bool{
	"hi": true, "hello": true, "hey": true, "yo": true, "hiya": true, "howdy": true,
	"salut": true, "bonjour": true, "bonsoir": true, "coucou": true,
	"hi there": true, "hey there": true, "hello there": true,
	"good morning": true, "good afternoon": true, "good evening": true,
	"how are you": true, "how are you doing": true, "how is it going": true,
	"what s up": true, "sup": true,
	"ca va": true, "comment vas tu": true, "comment ca va": true, "tu vas bien": true,
	"thanks": true, "thank you": true, "thx": true, "merci": true, "merci beaucoup": true,
}

// LooksLikeGreeting reports whether the whole message is a short greeting.
func LooksLikeGreeting(text string) bool {
	return greetingSet[foldIdentity(text)]
}

// turnStatsEvent maps the turn's agent stats onto the typed event payload.
func turnStatsEvent(st agent.Stats, intentName string) event.Stats {
	return agent.EventStats(st, intentName)
}

// stepLimitReason names the step-limit class explicitly.
func stepLimitReason(maxSteps int) string {
	if maxSteps < 1 {
		maxSteps = 1
	}
	return fmt.Sprintf("step limit reached (%d steps)", maxSteps)
}

// failureReasonFor is the specific turn-end reason with the real cause first:
// a rejected/outside-plan stop, the step limit, or a silent model stop. A failed
// check is only the primary reason when the turn ended because of verification;
// otherwise it is appended as the last-check suffix. The workspace root is shown
// as "." and no output text decides the class.
func failureReasonFor(err error, maxSteps int, checks []store.ActionRow, cwd string, verification bool) string {
	if verification {
		if cmd, code, ok := lastFailedCheck(checks, cwd); ok {
			return fmt.Sprintf("checks failed: %s (exit %d)", cmd, code)
		}
	}
	reason := ""
	switch {
	case errors.Is(err, agent.ErrMaxSteps):
		reason = stepLimitReason(maxSteps)
	case errors.Is(err, agent.ErrRejected):
		reason = "stopped: it went round in circles"
	case errors.Is(err, agent.ErrStalled):
		reason = "stopped after steps with no new result"
	case limitCode(err) != 0:
		reason = "stopped: " + strings.TrimPrefix(err.Error(), "agent: ")
	case errors.Is(err, agent.ErrMarkupLeak):
		reason = "model answered with tool-call markup"
	case errors.Is(err, agent.ErrNoAnswer):
		reason = "model stopped without finishing"
	}
	if reason == "" {
		return ""
	}
	return reason + lastCheckWords(checks, cwd)
}

// lastCheckWords is what a reason adds about the last check, or "".
func lastCheckWords(checks []store.ActionRow, cwd string) string {
	cmd, code, ok := lastCheck(checks, cwd)
	switch {
	case !ok:
		return ""
	case len(checks) == 1 && checks[0].Meta == noTestsRan:
		return fmt.Sprintf(" · no tests ran in the last check: %s (exit %d)", cmd, code)
	case code == 0:
		return fmt.Sprintf(" · last check passed: %s (exit 0)", cmd)
	}
	return fmt.Sprintf(" · last check failed: %s (exit %d)", cmd, code)
}

// checkRows is the turn's own last check (from the agent's stats, turn-scoped
// and present without a store), or else the stored actions.
func checkRows(last *agent.CheckRun, stored []store.ActionRow) []store.ActionRow {
	if last == nil {
		return stored
	}
	args, _ := json.Marshal(map[string]string{"cmd": last.Cmd})
	code := last.ExitCode
	row := store.ActionRow{Tool: "run_shell", Args: args, ExitCode: &code}
	if last.NoTests {
		row.Meta = noTestsRan
	}
	return []store.ActionRow{row}
}

const noTestsRan = "no tests ran"

// lastCheckActions reads the last stored actions of the turn so its reason can
// name a failing check; a missing/unavailable store simply yields none.
func lastCheckActions(ctx context.Context, mem *memory.Guard, sessionID string) []store.ActionRow {
	if mem == nil || sessionID == "" {
		return nil
	}
	svc := mem.Service()
	if svc == nil {
		return nil
	}
	acts, _, err := svc.ListActionsPage(ctx, sessionID, 20)
	if err != nil {
		return nil
	}
	return acts
}

// lastFailedCheck picks the newest run_shell action with a recorded non-zero
// exit code and returns its display command (workspace as ".", home as "~",
// one line) plus the code. Output text is never inspected.
func lastFailedCheck(checks []store.ActionRow, cwd string) (string, int, bool) {
	return newestCheck(checks, cwd, true)
}

// lastCheck is the newest run_shell action with a recorded exit code, passed
// or failed: "last check" names the most recent check and its real result.
func lastCheck(checks []store.ActionRow, cwd string) (string, int, bool) {
	return newestCheck(checks, cwd, false)
}

func newestCheck(checks []store.ActionRow, cwd string, failedOnly bool) (string, int, bool) {
	for i := len(checks) - 1; i >= 0; i-- {
		action := checks[i]
		if action.Tool != "run_shell" || action.ExitCode == nil || (failedOnly && *action.ExitCode == 0) {
			continue
		}
		var args struct {
			Cmd     string `json:"cmd"`
			Command string `json:"command"`
		}
		if err := json.Unmarshal(action.Args, &args); err != nil {
			continue
		}
		command := args.Cmd
		if strings.TrimSpace(command) == "" {
			command = args.Command
		}
		if strings.TrimSpace(command) == "" {
			continue
		}
		return displayCheckCommand(command, cwd), *action.ExitCode, true
	}
	return "", 0, false
}

// displayCheckCommand shortens a command for the reason: the workspace root is
// ".", the home directory "~", one line and a short cap (display only). Secrets
// are masked first: the reason is stored, and a cut one no longer looks like one.
func displayCheckCommand(cmd, cwd string) string {
	cmd = strings.TrimSpace(redact.String(cmd))
	if cwd != "" {
		if clean := filepath.Clean(cwd); clean != "" && clean != "/" {
			cmd = strings.ReplaceAll(cmd, clean, ".")
		}
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" && home != "/" {
		cmd = strings.ReplaceAll(cmd, home, "~")
	}
	cmd = tools.CommandHeadline(cmd)
	cmd = strings.Join(strings.Fields(cmd), " ")
	runes := []rune(cmd)
	if len(runes) > 80 {
		cmd = string(runes[:79]) + "…"
	}
	return cmd
}
