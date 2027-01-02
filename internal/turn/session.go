package turn

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/intent"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/quote"
	"github.com/SniksaX/Konsolai/internal/repo"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/tools"
)

func UpsertProject(ctx context.Context, mem *memory.Guard, cwd string) *int64 {
	if cwd == "" {
		return nil // a chat
	}
	root := repo.Root(cwd)
	if _, err := os.Stat(filepath.Join(root, ".git")); err != nil {
		return nil
	}
	svc := mem.Service()
	if svc == nil {
		return nil
	}
	p := repo.Detect(root)
	id, err := svc.UpsertProject(ctx, root, p.Kinds, p.Commands)
	if err != nil {
		mem.Fail(err)
		return nil
	}
	return &id
}

func FindCandidates(ctx context.Context, mem *memory.Guard, prof config.Profile, projectID *int64, cwd string) []ResumeCandidate {
	idle := time.Duration(prof.Memory.SessionIdleMinutes) * time.Minute
	svc := mem.Service()
	if svc == nil {
		if sess, ok := memory.LoadLast(prof.Name, cwd, idle); ok {
			age := time.Duration(0)
			if !sess.UpdatedAt.IsZero() {
				age = time.Since(sess.UpdatedAt)
			}
			return []ResumeCandidate{{
				Title: sess.Title, LastUser: lastUserOf(sess.Messages), Age: age, Messages: sess.Messages,
			}}
		}
		return nil
	}
	rows, err := svc.RecentSessions(ctx, prof.Name, projectID, cwd, idle, 3)
	if err != nil {
		mem.Fail(err)
		return nil
	}
	out := make([]ResumeCandidate, 0, len(rows))
	for _, row := range rows {
		out = append(out, ResumeCandidate{ID: row.ID, Title: row.Title, LastUser: row.LastUserMessage, Age: row.Age})
	}
	return out
}

func lastUserOf(msgs []llm.Message) string {
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == llm.RoleUser {
			s := quote.Without(msgs[i].Content)
			if utf8.RuneCountInString(s) > 120 {
				s = string([]rune(s)[:120])
			}
			return s
		}
	}
	return ""
}

// saidBefore are the texts of the user in a conversation, the oldest first. A conversation
// that was made shorter begins with a summary, so its first texts come from the history.
func saidBefore(ctx context.Context, mem *memory.Guard, sessionID string, history []llm.Message) []string {
	if hasSummaryNote(history) {
		rest := history[1:]
		if mem != nil && mem.Service() != nil && sessionID != "" {
			if stored, err := mem.Service().LoadMessages(ctx, sessionID); err == nil {
				rest = memory.ToLLM(stored)
			}
		}
		history = rest
	}
	var out []string
	for _, m := range history {
		if m.Role == llm.RoleUser {
			out = append(out, quote.Without(m.Content))
		}
	}
	return out
}

func ToIntentCandidates(cands []ResumeCandidate) []intent.Candidate {
	out := make([]intent.Candidate, len(cands))
	for i, c := range cands {
		out[i] = intent.Candidate{Title: c.Title, LastUser: c.LastUser, Age: c.Age}
	}
	return out
}

func ApplyResume(newSession bool, dec intent.Decision, cands []ResumeCandidate) ResumeCandidate {
	if newSession || dec.ContinuesSession <= 0 || dec.ContinuesSession > len(cands) {
		return ResumeCandidate{}
	}
	return cands[dec.ContinuesSession-1]
}

// SessionMode clamps a routed or requested intent to one the sessions schema
// accepts. An unknown value falls back to answer.
func SessionMode(intent string) string {
	switch intent {
	case "answer", "lookup", "act", "build", "howto", "do", "code":
		return intent
	}
	return "answer"
}

// UpdateSessionRoute fills the routed intent, serving model and project into a
// session row the frontend created before the intent was known. A no-op when
// memory has no service.
func UpdateSessionRoute(ctx context.Context, mem *memory.Guard, sessionID, intent, model string, projectID *int64) error {
	if sessionID == "" {
		return nil
	}
	svc := mem.Service()
	if svc == nil {
		return nil
	}
	return svc.UpdateSessionRoute(ctx, sessionID, SessionMode(intent), model, projectID)
}

func CreateSession(ctx context.Context, mem *memory.Guard, prof config.Profile, projectID *int64, cwd, mode, request string) string {
	svc := mem.Service()
	if svc == nil {
		return ""
	}
	title := session.AutoTitle(request)
	id, err := svc.CreateSession(ctx, store.NewSession{
		Profile: prof.Name, ProjectID: projectID, CWD: cwd,
		Mode: mode, Model: prof.MainModelID(), Title: title,
	})
	if err != nil {
		mem.Fail(err)
		return ""
	}
	return id
}

func LoadFactsBlock(ctx context.Context, mem *memory.Guard, profile string, projectID *int64) string {
	svc := mem.Service()
	if svc == nil {
		return ""
	}
	user, proj, err := svc.ListFacts(ctx, profile, projectID)
	if err != nil {
		mem.Fail(err)
		return ""
	}
	return FormatFacts(user, proj)
}

func FormatFacts(user, proj []store.Fact) string {
	var b string
	write := func(title string, facts []store.Fact) {
		if len(facts) == 0 {
			return
		}
		if len(facts) > 40 {
			facts = facts[:40]
		}
		b += "\n\n" + title + "\n"
		n := 0
		for _, f := range facts {
			line := fmt.Sprintf("- [%d] %s\n", f.ID, f.Fact)
			if n+len(line) > 2048 {
				break
			}
			b += line
			n += len(line)
		}
	}
	write("User facts:", user)
	write("Project facts:", proj)
	return b
}

func SessionStatus(code int) string {
	switch code {
	case 0:
		return "finished"
	case 3, 130:
		return "aborted"
	case 6:
		// The event/API status for a refusal (a refused code-running action or a
		// refused remote model). It is not a database status.
		return "refused"
	case ExitDoneWithWarnings:
		// Not a database status either: stored as finished, with the reason.
		return "done_with_warnings"
	default:
		return "failed"
	}
}

func DecideIntentFloor(ctx context.Context, client *llm.Client, forceIntent, request string, newSession bool, cands []intent.Candidate, inRepo bool, verbs, targets []string, prev string, mcpServers []string) intent.Decision {
	dec, _ := DecideIntentFloorWithError(ctx, client, forceIntent, request, newSession, cands, inRepo, verbs, targets, prev, mcpServers)
	return dec
}

// DecideIntentFloorWithError is DecideIntentFloor plus the router call error.
// The caller stops the turn when a dead router host failed the classification
// (B4): the answer call would hit the same host and only add a second provider
// call sequence. The decision is still the safe fallback.
func DecideIntentFloorWithError(ctx context.Context, client *llm.Client, forceIntent, request string, newSession bool, cands []intent.Candidate, inRepo bool, verbs, targets []string, prev string, mcpServers []string) (intent.Decision, error) {
	floor, hasFloor := intent.ActionFloorPrev(quote.Without(request), prev, verbs, targets, inRepo)
	if forceIntent != "" {
		n := 0
		if !newSession && len(cands) > 0 {
			n = 1
		}
		return intent.Decision{
			Intent: intent.Intent(forceIntent), Language: "en", Reason: "flag",
			ContinuesSession: n, Effort: intent.EffortLow,
		}, nil
	}
	// The identity floor answers "what model are you" from the configured
	// facts without a model call, so no model can guess its own identity.
	if identityFloor(request) {
		return intent.Decision{
			Intent: intent.Answer, Language: identityLanguage(nil, request),
			Reason: "identity floor", Effort: intent.EffortLow, Task: intent.TaskOther,
		}, nil
	}
	d, err := intent.ClassifyWithServers(ctx, client, request, cands, inRepo, mcpServers)
	if hasFloor {
		d = intent.RaiseTo(d, floor)
	}
	return d, err
}

type sessionTap struct {
	inner  agent.Recorder
	msgs   []llm.Message
	answer string
	// trace consumes the pending model-call trace of each stored assistant
	// message (F9 deeper trajectory). Nil records nothing.
	trace *trajectoryTrace
	// onAction runs after an action is stored (v0.8: the scout runs behind a
	// "scout" action); nil does nothing.
	onAction func(context.Context, agent.ActionRecord)
}

func (t *sessionTap) Message(ctx context.Context, m llm.Message) error {
	if m.Role != llm.RoleSystem || llm.IsOutcome(m) {
		t.msgs = append(t.msgs, m)
		if len(t.msgs) > 20 {
			t.msgs = t.msgs[len(t.msgs)-20:]
		}
		if m.Role == llm.RoleAssistant && m.Content != "" && len(m.ToolCalls) == 0 {
			t.answer = m.Content
		}
	}
	if t.inner != nil {
		if err := t.inner.Message(ctx, m); err != nil {
			return err
		}
	}
	if t.trace != nil && m.Role == llm.RoleUser {
		t.trace.onUserMessage()
	}
	if t.trace != nil && m.Role == llm.RoleAssistant {
		t.trace.onAssistantMessage(ctx)
	}
	return nil
}

func (t *sessionTap) Action(ctx context.Context, a agent.ActionRecord) error {
	if a.Tool == "finish" && strings.TrimSpace(a.Output) != "" {
		t.answer = a.Output
	}
	if t.inner != nil {
		if err := t.inner.Action(ctx, a); err != nil {
			return err
		}
	}
	if t.onAction != nil {
		t.onAction(ctx, a)
	}
	return nil
}

func (t *sessionTap) FileChange(ctx context.Context, c tools.FileChange) error {
	if t.inner != nil {
		return t.inner.FileChange(ctx, c)
	}
	return nil
}

// identityPhrases are the folded shapes of questions that ask which model is
// answering. They are answered from the configured facts, never generated.
var identityPhrases = []string{
	"what model are you", "which model are you",
	"what model is this", "which model is this",
	"what model am i using", "which model am i using",
	"what model are we using", "what model are you using",
	"what model is answering", "which model is answering",
	"what model is serving", "which model is serving",
	"what model do you use", "what model does this use",
	"what model powers you", "what llm are you",
	"what llm is this", "which llm is this",
	"who are you",
	"quel modele", "quelle modele", "quel modele es tu",
	"tu es quel modele", "c est quel modele",
	"modele utilises tu", "tu utilises quel modele",
}

var identityAccents = strings.NewReplacer(
	"à", "a", "â", "a", "ä", "a", "é", "e", "è", "e", "ê", "e", "ë", "e",
	"î", "i", "ï", "i", "ô", "o", "ö", "o", "ù", "u", "û", "u", "ü", "u", "ç", "c",
)

// identityFloor reports whether text asks which model is answering.
func identityFloor(text string) bool {
	folded := " " + foldIdentity(quote.Without(text)) + " "
	for _, phrase := range identityPhrases {
		if strings.Contains(folded, " "+phrase+" ") {
			return true
		}
	}
	return false
}

func foldIdentity(text string) string {
	s := identityAccents.Replace(strings.ToLower(text))
	var b strings.Builder
	space := false
	for _, r := range s {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
			space = false
			continue
		}
		if !space && b.Len() > 0 {
			b.WriteByte(' ')
			space = true
		}
	}
	return strings.TrimSpace(b.String())
}

// identityLanguage picks the language of the deterministic identity answer.
func identityLanguage(r *Runner, text string) string {
	if r != nil {
		switch strings.ToLower(strings.TrimSpace(r.Profile.Language.Mode)) {
		case "en", "fr":
			return strings.ToLower(strings.TrimSpace(r.Profile.Language.Mode))
		}
	}
	if lang := intent.Detect(quote.Without(text), nil); lang != "" {
		return lang
	}
	if r != nil {
		if def := strings.ToLower(strings.TrimSpace(r.Profile.Language.Default)); def != "" {
			return def
		}
	}
	return "en"
}

func identityModel(name, id, host string, remote bool, lang string) string {
	fr := lang == "fr"
	if strings.TrimSpace(name) == "" {
		name = "default"
	}
	if strings.TrimSpace(id) == "" {
		if fr {
			id = "id non définie"
		} else {
			id = "id not set"
		}
	}
	if strings.TrimSpace(host) == "" {
		if fr {
			host = "non configuré"
		} else {
			host = "not configured"
		}
	}
	loc := "local"
	if remote {
		if fr {
			loc = "distant"
		} else {
			loc = "remote"
		}
	}
	if fr {
		return fmt.Sprintf("%s (id : %s) sur %s, %s", name, id, host, loc)
	}
	return fmt.Sprintf("%s (id: %s) at %s, %s", name, id, host, loc)
}

// identityAnswer renders the configured models without calling a model.
func (r *Runner) identityAnswer(lang string) string {
	facts := r.modelFacts("")
	main := identityModel(facts.MainName, facts.MainID, facts.MainHost, facts.MainRemote, lang)
	var b strings.Builder
	if lang == "fr" {
		b.WriteString("Je suis Konsolai, un agent de codage local. Les modèles configurés sont :\n")
		fmt.Fprintf(&b, "- rôle main : %s\n", main)
		if facts.HasFast {
			fmt.Fprintf(&b, "- rôle fast : %s\n", identityModel(facts.FastName, facts.FastID, facts.FastHost, facts.FastRemote, lang))
		} else {
			b.WriteString("- rôle fast : non configuré ; les réponses passent par main\n")
		}
		b.WriteString("Cette réponse vient des faits de configuration, sans appel au modèle.")
		return b.String()
	}
	b.WriteString("I'm Konsolai, a local coding agent. The configured models are:\n")
	fmt.Fprintf(&b, "- main role: %s\n", main)
	if facts.HasFast {
		fmt.Fprintf(&b, "- fast role: %s\n", identityModel(facts.FastName, facts.FastID, facts.FastHost, facts.FastRemote, lang))
	} else {
		b.WriteString("- fast role: not configured; answers use main\n")
	}
	b.WriteString("This answer comes from the configured model facts, not from a model call.")
	return b.String()
}

// answerIdentityTurn answers an identity question from the configured facts,
// persists the exchange like any answer, and makes no model call.
func (r *Runner) answerIdentityTurn(ctx context.Context, req Request, cwd string, mem *memory.Guard, projectID *int64) Result {
	lang := identityLanguage(r, req.Text)
	answer := r.identityAnswer(lang)
	sessionID := req.SessionID
	if sessionID == "" {
		sessionID = req.ResumeSession
	}
	if sessionID == "" && !req.isChat() {
		sessionID = CreateSession(ctx, mem, r.Profile, projectID, cwd, string(intent.Answer), req.Text)
	}
	if req.UpdateRouting {
		if err := UpdateSessionRoute(ctx, mem, sessionID, string(intent.Answer), r.Profile.MainModelID(), projectID); err != nil {
			fmt.Fprintln(r.errw(), "konsolai: update session route:", err)
		}
	}
	rec := memory.NewRecorder(mem, sessionID, cwd)
	user := llm.Message{Role: llm.RoleUser, Content: req.Text}
	assistant := llm.Message{Role: llm.RoleAssistant, Content: answer}
	if !req.ReuseUserMessage {
		_ = rec.Message(ctx, user)
	}
	_ = rec.Message(ctx, assistant)
	if sessionID != "" && !req.KeepOpen {
		if st := mem.Service(); st != nil {
			endCtx, cancel := mem.Isolated(ctx)
			defer cancel()
			_ = st.EndSession(endCtx, sessionID, SessionStatus(0))
		}
	}
	if mem.Store() == nil && !mem.InMemory() && !req.isChat() {
		title := session.AutoTitle(req.Text)
		_ = memory.SaveLast(memory.LastSession{
			Profile: r.Profile.Name, CWD: cwd, Title: title,
			Messages: []llm.Message{user, assistant},
		})
	}
	if req.Trace || r.Profile.UI.Trace {
		fmt.Fprintln(r.errw(), "identity: answered from the configured model facts (no model call)")
	}
	r.lastCode = 0
	r.lastIntent = intent.Answer
	r.lastLang = lang
	r.lastEffort = intent.EffortLow
	r.lastTask = intent.TaskOther
	r.lastUser = req.Text
	r.lastAssistant = answer
	r.lastPromise = false
	r.Serving = agent.Model{Name: "facts", Role: "local"}
	r.LastWindow = 0
	r.LastPromptTokens = 0
	if r.Sink != nil {
		r.Sink.Emit(event.AnswerEnded{Text: answer, Kind: event.AnswerFinal})
	}
	return Result{SessionID: sessionID, Intent: string(intent.Answer), ExitCode: 0, Answer: answer}
}

// DefaultSessionHeartbeat is how often a running turn refreshes its session
// row's activity. A live turn must never look abandoned to another process's
// startup cleanup; the default stays well below any cleanup threshold.
const DefaultSessionHeartbeat = 30 * time.Second

var (
	// processOwner is set once by each entry point before it runs a turn. It is
	// process-wide because owner identity is a property of the process, not of
	// one turn.
	processOwner atomic.Pointer[store.Owner]
	// heartbeatIntervalNs overrides DefaultSessionHeartbeat in tests.
	heartbeatIntervalNs atomic.Int64
)

// SetProcessOwner records this process's owner identity for the session rows it
// opens. Entries call it once at startup; tests may call it (and reset it with
// the zero Owner).
func SetProcessOwner(o store.Owner) {
	processOwner.Store(&o)
}

// SetSessionHeartbeat overrides the activity refresh interval; zero restores
// the default. Test-only seam: production never changes it.
func SetSessionHeartbeat(d time.Duration) {
	heartbeatIntervalNs.Store(int64(d))
}

func currentProcessOwner() (store.Owner, bool) {
	o := processOwner.Load()
	if o == nil || o.Host == "" || o.PID <= 0 {
		return store.Owner{}, false
	}
	return *o, true
}

func sessionHeartbeatInterval() time.Duration {
	if ns := heartbeatIntervalNs.Load(); ns > 0 {
		return time.Duration(ns)
	}
	return DefaultSessionHeartbeat
}

// RecordSessionOwner stamps the owning process onto one session row and
// refreshes its activity. It is best-effort: a failed write never stops or
// fails the turn, because ownership only guides another process's cleanup.
func RecordSessionOwner(ctx context.Context, mem *memory.Guard, sessionID string) {
	owner, ok := currentProcessOwner()
	if !ok || sessionID == "" {
		return
	}
	svc := mem.Service()
	if svc == nil {
		return
	}
	_ = svc.SetSessionOwner(ctx, sessionID, owner)
}

// startSessionHeartbeat refreshes the session row while the turn runs, so a
// live turn is never mistaken for an abandoned one. The returned function stops
// the refresher; it is safe to call once (runTurn defers it).
func startSessionHeartbeat(ctx context.Context, mem *memory.Guard, sessionID string) func() {
	svc := mem.Service()
	if svc == nil || sessionID == "" {
		return func() {}
	}
	done := make(chan struct{})
	go func() {
		ticker := time.NewTicker(sessionHeartbeatInterval())
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
				_ = svc.TouchSession(ctx, sessionID)
			}
		}
	}()
	return func() { close(done) }
}

// sessionStoreStatus maps the event status to the sessions table vocabulary
// (active|finished|aborted|failed): a refusal is stored as failed, a turn done
// with warnings as finished (its reason is kept on the session).
func sessionStoreStatus(code int) string {
	switch SessionStatus(code) {
	case "refused":
		return "failed"
	case "done_with_warnings":
		return "finished"
	}
	return SessionStatus(code)
}
