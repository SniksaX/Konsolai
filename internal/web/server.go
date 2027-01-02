package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/SniksaX/Konsolai/internal/apps"
	"github.com/SniksaX/Konsolai/internal/design"
	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/pictures"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/trace"
	"github.com/SniksaX/Konsolai/internal/turn"
)

const (
	Version      = "v1"
	maxBodyBytes = 1 << 20
	maxSSE       = 8
	headerPolicy = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; font-src 'self'; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

	// DefaultMaxTurns is the per-process cap on active turns when the entry
	// passes no --max-turns value.
	DefaultMaxTurns = 4
)

// TurnRequest is the validated input for one web turn. An empty SessionID
// starts a new session; a set one continues that session. Model is a configured
// model name from the bootstrap list; Approval overrides the page approval mode
// for this turn ("ask" or "all_safe").
type TurnRequest struct {
	Text     string
	Intent   string
	Model    string
	Approval string `json:"approval"`
	// Effort is the composer's effort preset (v0.9.0): low, medium or max;
	// empty uses the runner's session preset.
	Effort string `json:"effort,omitempty"`
	// SubAgents is agents.mode for this turn: auto, on or off; empty uses the
	// config.
	SubAgents string `json:"sub_agents,omitempty"`
	SessionID string `json:"session_id"`
	// Workspace is the optional absolute directory a NEW session runs in. With
	// a session id the stored session cwd wins and a different workspace is a
	// 400; the server resolves the authoritative directory into CWD.
	Workspace string `json:"workspace"`
	// Kind is "code" (also when empty) or "chat" for a NEW session. A stored one
	// keeps its own, which the server puts here.
	Kind string `json:"kind"`
	// Project is the id of the project that a NEW session goes into, or 0.
	Project int64 `json:"project"`
	// Team is the id of the team that a NEW session is with, or 0. It decides the
	// project, the folder and the models.
	Team int64 `json:"team"`
	// FromGeneral is the conversation of the general lead from which the user sends this to a
	// team. It then hears of the end.
	FromGeneral string `json:"from_general,omitempty"`
	// Title is what the general lead calls that work: the name of a NEW session. The message
	// of a general lead is long, and its first words say little.
	Title string `json:"title,omitempty"`
	// TeamRun or GeneralRun is what the server made of the team, and live hears it.
	TeamRun    *turn.TeamRun    `json:"-"`
	GeneralRun *turn.GeneralRun `json:"-"`
	live       *liveTeam
	// money, began and over belong to a turn that a general lead starts: the most it may
	// use, who hears that it runs, and who gets its end.
	money float64
	began func(*liveTurn)
	over  chan<- turn.Result
	// UpdateRouting marks a turn whose session row the server pre-created with
	// a placeholder; the core writes the routed intent and serving model back.
	UpdateRouting bool `json:"-"`
	// CWD is the authoritative working directory the server resolved for this
	// turn (the workspace for a new session, the stored cwd for a continued
	// one). The core runs with this as its guard base; json:"-" keeps it off
	// the request body.
	CWD string `json:"-"`
	// TurnID is the server's id for this turn, handed to the per-turn wiring so
	// process-wide helpers can address it. json:"-".
	TurnID string `json:"-"`
	// ReuseUserMessage marks the regenerate route's turn: the session's stored
	// conversation already ends with the user message being replayed, so the
	// core must not append a second user row. Only the regenerate route sets it.
	ReuseUserMessage bool `json:"reuse_user_message,omitempty"`
	// BeforeStart, when set, runs under the turn manager's lock after the
	// per-session and cap checks and after the turn's session resolves, and
	// before the turn is registered. The regenerate route uses it so its
	// destructive tail delete happens atomically with the start: a busy session
	// or a full process cap answers before anything is deleted, and no other
	// turn can slip in between. A non-zero status aborts the start without
	// registering the turn. json:"-".
	BeforeStart func(ctx context.Context) (status int, code, message string) `json:"-"`
	// AfterStop is turn.Request.AfterStop. The server sets it for every turn.
	AfterStop func(atQuestion bool) (context.Context, bool) `json:"-"`
	// BringBack opens the question about the changes that were not kept again.
	// Only its route sets it.
	BringBack bool `json:"-"`
	// StartApp asks about the start command of the last turn. Only its route sets
	// it.
	StartApp bool `json:"-"`
	// StartAgain is turn.Request.StartAgain.
	StartAgain string `json:"-"`
	// StartDev is turn.Request.StartDev.
	StartDev string `json:"-"`
	// Pictures belong to the message. The regenerate route names them without
	// their bytes.
	Pictures []llm.Picture `json:"-"`
	// Pick is the element that the user picked in the running app. The server
	// checks it and adds it to Text.
	Pick *design.Picked `json:"pick,omitempty"`
}

// StartTurn runs one turn through the shared core runner. The server supplies
// the per-turn event sink; the runner is built by the entry with app.NewRunner.
type StartTurn func(ctx context.Context, req TurnRequest, sink event.Sink, ask interaction.Interactor) turn.Result

// EntryPrefix in front of a model name says that it is the name of an entry of
// the settings, and not a label such as "main".
const EntryPrefix = "entry:"

// Model is one bootstrap model row. It carries no endpoint URL or key.
type Model struct {
	Name string `json:"name"`
	// Entry is the name in the settings. The page sends it with EntryPrefix, so
	// a turn gets the model that was shown also when the roles change.
	Entry  string `json:"entry,omitempty"`
	Model  string `json:"model"`
	Remote bool   `json:"remote"`
	Status string `json:"status"`
	// Vision says that the model can read pictures.
	Vision bool `json:"vision"`
}

// Options configures the local server. Sessions is the session service; a nil
// service serves the bootstrap with history not-saved.
type Options struct {
	Sessions session.Service
	CWD      string
	Profile  string
	Version  string
	History  string // "saved" or "not-saved"
	Approval string
	Models   []Model
	// LiveModels, when set, reads the list from the settings of this moment.
	LiveModels func() []Model
	Port       int
	Token      string    // tests; empty generates one
	Dist       fs.FS     // tests; nil uses the embedded build
	StartTurn  StartTurn // nil keeps the turn endpoints at 501
	// StartAgentTurn runs one stored agent's follow-up on a new turn of its
	// session (group 3f). Nil keeps POST
	// /api/sessions/{session}/agents/{agent}/messages at 501.
	StartAgentTurn AgentTurnFunc
	// SuggestTeam makes a team card from the words of the user. Nil keeps its route
	// at 501.
	SuggestTeam func(ctx context.Context, words string, noFolder bool, offline []string) (turn.Suggestion, error)

	// StatusProbe is the per-model probe behind GET /api/status. The entry
	// wires it to the same endpoint probe the terminal welcome uses; a nil
	// seam keeps every model checking.
	StatusProbe StatusProbe
	// statusRefresh overrides the 30 s cache window in tests.
	statusRefresh time.Duration

	// LinkUsed gets the token of the next link when one was used.
	LinkUsed func(token string)

	// LogWriter receives the server's error log (session creation failures and
	// recovered turn panics). Nil writes to os.Stderr; tests pass a buffer.
	LogWriter io.Writer

	// KeepAlive is the SSE keepalive comment interval. Zero uses the 20 s
	// production default; tests inject a short interval to prove a silent turn
	// keeps its stream open.
	KeepAlive time.Duration

	// MaxTurns caps how many turns may run at once in this process. Zero uses
	// DefaultMaxTurns; the entry wires it from --max-turns. A negative value is
	// refused by New.
	MaxTurns int

	// Owner is this process's identity (host, pid, process-start marker). The
	// startup cleanup closes only rows whose recorded owner is proven dead, so
	// one `konsolai web` never closes another live process's session. An empty
	// host (tests, embedders) skips the startup cleanup.
	Owner store.Owner

	// Commands is the page command surface: the same registry the terminal
	// dispatches, wrapped so only Data-class commands can run there. Nil keeps
	// GET /api/commands and POST /api/commands/run at 501.
	Commands *CommandsOptions

	// ProjectID resolves the project row for a working directory with the same
	// upsert the terminal path uses, so the session row the server creates
	// before routing is already attached to its project. Nil leaves the project
	// unset (in-memory tests and embedders).
	ProjectID func(ctx context.Context, cwd string) *int64

	// OtherKonsolaiLive is the startup cleanup's seam for "another Konsolai
	// process is alive on this host". Nil probes the real process list; tests
	// inject a deterministic answer.
	OtherKonsolaiLive func() bool

	// StoreWarning returns a non-empty human line when the store guard has
	// disabled the store at runtime; the bootstrap carries it so the page can
	// show a visible banner instead of silently running without persistence.
	StoreWarning func() string

	// Sandbox returns the badge text when shell commands run without the
	// sandbox, such as "no sandbox", and "" otherwise. It must not block: every
	// bootstrap and status request calls it.
	Sandbox func() string
	// SandboxWhy returns why there is none and what the user can do, as /doctor
	// says it. It is called only while Sandbox has a text.
	SandboxWhy func() (why, fix string)
	// SandboxOn says that they run in the sandbox. While both have nothing to
	// say, the check is not done yet. It must not block either.
	SandboxOn func() bool

	// Apps are the apps of this process. Serve ends them with the server. nil
	// starts none.
	Apps *apps.Manager

	// Setup is the first-run setup screen. Nil never offers it.
	Setup *SetupOptions

	// AnswerBarrier is a test seam that holds the answer POST's 204 until the
	// returned channel closes. It lets a test force the next question's SSE
	// frame to reach the page before the answer response, the order that used to
	// erase the new question. Nil keeps the production response immediate.
	AnswerBarrier func(turnID string) <-chan struct{}
}

// Server is the local web adapter.
type Server struct {
	opts      Options
	dist      fs.FS
	statusSrc *statusSource // guarded by mu
	models    []Model       // guarded by mu; the setup screen replaces it
	mu        sync.Mutex
	handlers  http.Handler

	turnMu sync.Mutex
	// closing is set by Shutdown: no turn starts any more. turnsRun counts the
	// goroutines of the turns, which use the store until they end.
	closing  bool
	turnsRun sync.WaitGroup
	// turns is the active turn per session id: one turn per session, at most
	// maxTurns at once. recent keeps the last finished turns, bounded, so a
	// reattaching page can still replay the turn it had open.
	turns    map[string]*liveTurn
	recent   []*liveTurn
	maxTurns int

	// dayMu guards dayLimits, which stay for dayLimitsFor: the page asks for them often.
	dayMu     sync.Mutex
	dayLimits map[string]turn.DayLimit
	dayRead   time.Time
	// newsMu guards news: the teams that ended a run, by the conversation of the general
	// lead that did not hear of it yet. It is taken before turnMu.
	newsMu sync.Mutex
	news   map[string][]string

	// keyMu guards the token of the next link and the keys that this process gave.
	keyMu sync.Mutex
	token string
	keys  map[string]struct{}

	// appPorts are where the page shows running apps. showMu gives them out.
	appPorts []*appPort
	showMu   sync.Mutex

	// opened are the folders the user opened with POST /api/workspaces/open.
	openedMu sync.Mutex
	opened   openedWorkspaces

	// useModels is what would have helped the failed last turn, by session.
	useMu     sync.Mutex
	useModels map[string]*turn.UseModel
}

// New builds a server. It never listens.
func New(opts Options) (*Server, error) {
	if opts.Port < 0 || opts.Port > 65535 {
		return nil, errors.New("web: invalid port")
	}
	tok := strings.TrimSpace(opts.Token)
	if tok == "" {
		tok = newSecret()
	}
	dist := opts.Dist
	if dist == nil {
		dist = distFS()
	}
	if opts.History == "" {
		opts.History = "not-saved"
	}
	if opts.Version == "" {
		opts.Version = "dev"
	}
	if opts.MaxTurns < 0 {
		return nil, errors.New("web: invalid max turns")
	}
	if opts.MaxTurns == 0 {
		opts.MaxTurns = DefaultMaxTurns
	}
	s := &Server{opts: opts, token: tok, dist: dist, keys: map[string]struct{}{},
		turns: map[string]*liveTurn{}, maxTurns: opts.MaxTurns, models: opts.Models}
	s.statusSrc = newStatusSource(opts.StatusProbe, opts.statusRefresh)
	s.handlers = s.security(s.routes())
	return s, nil
}

// Handler is the full middleware/handler chain.
func (s *Server) Handler() http.Handler { return s.traceHTTP(s.handlers) }

// traceHTTP logs one line per HTTP request: method, path (query stripped),
// status and duration. It never logs headers, bodies or the query string, so no
// key and no token of a link can enter the trace.
func (s *Server) traceHTTP(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !trace.Enabled() {
			next.ServeHTTP(w, r)
			return
		}
		started := time.Now()
		recorder := &traceStatusWriter{ResponseWriter: w, status: http.StatusOK}
		func() {
			defer func() {
				if recovered := recover(); recovered != nil {
					stack := make([]byte, 64<<10)
					stack = stack[:runtime.Stack(stack, false)]
					trace.Error("http", "panic recovered", "method", r.Method, "path", r.URL.Path, "panic", recovered, "stack", string(stack))
					panic(recovered)
				}
			}()
			next.ServeHTTP(recorder, r)
		}()
		if quietPoll(r.Method, r.URL.Path, recorder.status) {
			return
		}
		trace.Info("http", "request", "method", r.Method, "path", r.URL.Path, "status", recorder.status, "ms", time.Since(started).Milliseconds())
	})
}

// quietPoll is a successful background poll the page repeats every couple of
// seconds; logging each one buried the useful lines (0.7.1 A17). A failed poll
// is still traced.
func quietPoll(method, path string, status int) bool {
	if method != http.MethodGet || status >= 400 {
		return false
	}
	return path == "/api/turns/active" || path == "/api/status" || path == "/api/apps"
}

// traceStatusWriter records the response status for the HTTP trace line.
type traceStatusWriter struct {
	http.ResponseWriter
	status int
}

func (w *traceStatusWriter) WriteHeader(status int) {
	if status > 0 {
		w.status = status
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *traceStatusWriter) Write(p []byte) (int, error) { return w.ResponseWriter.Write(p) }

func (w *traceStatusWriter) Flush() {
	if flusher, ok := w.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

func (s *Server) allowedHost(r *http.Request) bool {
	host := r.Host
	port := ""
	if i := strings.LastIndex(host, ":"); i >= 0 {
		port = host[i+1:]
	}
	if s.opts.Port > 0 && port != strconv.Itoa(s.opts.Port) {
		return false
	}
	name := host
	if i := strings.LastIndex(host, ":"); i >= 0 {
		name = host[:i]
	}
	return name == "127.0.0.1" || name == "localhost"
}

func (s *Server) allowedOrigin(origin string) bool {
	if origin == "" {
		return true
	}
	u := origin
	if !strings.HasPrefix(u, "http://") {
		return false
	}
	u = strings.TrimPrefix(u, "http://")
	return s.allowedHost(&http.Request{Host: u})
}

// isSafeMethod reports the methods that run no state change and therefore need
// no CSRF Origin header.
func isSafeMethod(method string) bool {
	return method == http.MethodGet || method == http.MethodHead
}

func (s *Server) security(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", headerPolicy+s.framePolicy(r))
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		// No other page may load anything from here or keep hold of this window.
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		// An app beside the chat has the same host name. This keeps it in a process
		// of its own.
		h.Set("Origin-Agent-Cluster", "?1")
		if !s.allowedHost(r) {
			writeError(w, http.StatusForbidden, "forbidden", "host is not allowed")
			return
		}
		if !s.allowedOrigin(r.Header.Get("Origin")) {
			writeError(w, http.StatusForbidden, "forbidden", "origin is not allowed")
			return
		}
		if strings.Contains(r.URL.Path, "..") {
			writeError(w, http.StatusNotFound, "not_found", "not found")
			return
		}
		if !open(r) && !s.authorized(r) {
			writeError(w, http.StatusUnauthorized, "unauthorized", "missing or invalid key")
			return
		}
		// A browser sends the Origin with every request that changes something, so
		// one without it does not come from the page.
		if !isSafeMethod(r.Method) && r.Header.Get("Origin") == "" {
			writeError(w, http.StatusForbidden, "forbidden", "origin header is required")
			return
		}
		if !isSafeMethod(r.Method) {
			limit := int64(maxBodyBytes)
			if isTurnForm(r) {
				limit = pictureBodyBytes
			} else if isSharedUpload(r) {
				limit = sharedBodyBytes
			}
			r.Body = http.MaxBytesReader(w, r.Body, limit)
		}
		next.ServeHTTP(w, r)
	})
}

// extraRoutes lets a feature file register its handlers without editing this
// function (parallel tracks on disjoint files). It is package-level and only
// appended at init time.
var extraRoutes []func(*Server, *http.ServeMux)

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", s.index)
	mux.HandleFunc("/assets/", s.asset)
	mux.HandleFunc("/favicon.ico", s.favicon)
	mux.HandleFunc(keyPath, s.giveKey)
	mux.HandleFunc("/api/bootstrap", s.bootstrap)
	mux.HandleFunc("/api/status", s.status)
	mux.HandleFunc("/api/sessions", s.sessions)
	mux.HandleFunc("/api/sessions/", s.sessionOne)
	mux.HandleFunc("/events", s.events)
	mux.HandleFunc("/api/turns", s.turn)
	mux.HandleFunc("/api/turns/", s.turnAction)
	// History management and the page command API. The history routes are
	// method specific, so they never shadow the legacy GET /api/sessions/{id}.
	s.historyRoutes(mux)
	commandRoutes(mux, s.opts.Commands, func() bool { return s.activeTurnCount() > 0 })
	for _, register := range extraRoutes {
		register(s, mux)
	}
	return mux
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": message}})
}

// favicon answers the browser's automatic icon request. There is no icon in the
// embedded build, so the route answers 204; it goes through the same security
// middleware (token cookie, Host/Origin, CSP) as every other route.
func (s *Server) favicon(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeError(w, http.StatusMethodNotAllowed, "bad_request", "method not allowed")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// writeSessionCreateError logs the full session-creation failure on the server
// log and returns the contract 500 with a short stable cause. The body never
// carries SQL, a query, a connection string or a credential.
func (s *Server) writeSessionCreateError(w http.ResponseWriter, err error) {
	logw := s.opts.LogWriter
	if logw == nil {
		logw = os.Stderr
	}
	fmt.Fprintf(logw, "konsolai web: create session: %v\n", err)
	writeError(w, http.StatusInternalServerError, "internal", "could not create session: "+sessionErrorCause(err))
}

// sessionErrorCause classifies a session-store error into one short stable
// phrase; the full error is logged separately.
func sessionErrorCause(err error) string {
	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "23514"), strings.Contains(msg, "check constraint"):
		return "invalid session row"
	case strings.Contains(msg, "23503"), strings.Contains(msg, "foreign key"):
		return "unknown project"
	case strings.Contains(msg, "deadline"), strings.Contains(msg, "timeout"):
		return "database timeout"
	case strings.Contains(msg, "connection refused"), strings.Contains(msg, "no such host"), strings.Contains(msg, "connect"):
		return "database unavailable"
	}
	return "database error"
}

// pageAddress are the addresses of the page (web/src/spots.ts). Each one is the same document.
var pageAddress = regexp.MustCompile(`^/(?:(?:chat|code|teams|team|project|usage)(?:/[^/]+){0,3})?$`)

func (s *Server) index(w http.ResponseWriter, r *http.Request) {
	if !pageAddress.MatchString(r.URL.Path) {
		http.NotFound(w, r)
		return
	}
	b, err := fs.ReadFile(s.dist, "index.html")
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "no frontend build")
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(b)
}

func (s *Server) asset(w http.ResponseWriter, r *http.Request) {
	p := path.Clean("/" + strings.TrimPrefix(r.URL.Path, "/assets/"))
	if strings.Contains(p, "..") {
		http.NotFound(w, r)
		return
	}
	b, err := fs.ReadFile(s.dist, path.Join("assets", strings.TrimPrefix(p, "/")))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	ctype := "text/plain; charset=utf-8"
	switch path.Ext(p) {
	case ".js":
		ctype = "text/javascript; charset=utf-8"
	case ".css":
		ctype = "text/css; charset=utf-8"
	case ".html":
		ctype = "text/html; charset=utf-8"
	case ".svg":
		ctype = "image/svg+xml"
	case ".json":
		ctype = "application/json; charset=utf-8"
	case ".woff2":
		ctype = "font/woff2"
	}
	w.Header().Set("Content-Type", ctype)
	_, _ = w.Write(b)
}

// storeWarning is the runtime store-disabled banner line ("" when healthy).
func (s *Server) storeWarning() string {
	if s == nil || s.opts.StoreWarning == nil {
		return ""
	}
	return strings.TrimSpace(s.opts.StoreWarning())
}

func (s *Server) sandboxLabel() string {
	if s.opts.Sandbox == nil {
		return ""
	}
	return s.opts.Sandbox()
}

// addSandbox puts what is known about the sandbox into an answer.
func (s *Server) addSandbox(body map[string]any) {
	if label := s.sandboxLabel(); label != "" {
		body["sandbox"] = label
		if s.opts.SandboxWhy != nil {
			why, fix := s.opts.SandboxWhy()
			for key, text := range map[string]string{"sandbox_why": why, "sandbox_fix": fix} {
				if text != "" {
					body[key] = text
				}
			}
		}
	} else if s.opts.SandboxOn != nil && s.opts.SandboxOn() {
		body["sandbox_on"] = true
	}
}

func (s *Server) bootstrap(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "bad_request", "method not allowed")
		return
	}
	models := s.modelRows()
	payload := map[string]any{
		"version": Version, "app": s.opts.Version, "cwd": s.opts.CWD, "history": s.opts.History,
		"models": models, "approval": s.opts.Approval,
		"capabilities": map[string]bool{"web": true, "trajectory": true, "commands": true, "files": true},
		// active_turns lets a page that just opened attach to the turns it did
		// not start; an empty list means the process is idle.
		"active_turns": s.activeTurnViews(),
	}
	if s.setupNeeded() {
		payload["setup_needed"] = true
	}
	if warning := s.storeWarning(); warning != "" {
		payload["store_warning"] = warning
	}
	s.addSandbox(payload)
	// The page writes a folder as "~/shop" with it.
	if home, err := os.UserHomeDir(); err == nil {
		payload["home"] = home
	}
	// Themes, appearance, the approval mode and other settings come from the
	// feature files (R9/R11) without editing the bootstrap shape here.
	for k, v := range s.bootstrapExtras() {
		payload[k] = v
	}
	writeJSON(w, http.StatusOK, payload)
}

// status serves the cached per-model rows. It never waits for a probe: a stale
// model keeps its last known row and is re-probed in the background.
func (s *Server) status(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	src := s.statusSrc
	s.mu.Unlock()
	src.serveHTTP(w, r, s.modelRows(), s.addSandbox)
}

// modelRows is the current model list. The slice is replaced, never edited.
func (s *Server) modelRows() []Model {
	if s.opts.LiveModels != nil {
		return s.opts.LiveModels()
	}
	s.mu.Lock()
	models := s.models
	s.mu.Unlock()
	return s.liveVision(models)
}

// setModels replaces the model list and forgets the old probe results.
func (s *Server) setModels(models []Model) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.models = models
	s.statusSrc = newStatusSource(s.opts.StatusProbe, s.opts.statusRefresh)
}

type sessionRow struct {
	ID           string `json:"id"`
	Kind         string `json:"kind"`
	Title        string `json:"title"`
	Status       string `json:"status"`
	AgeMS        int64  `json:"age_ms"`
	UpdatedAt    string `json:"updated_at"`
	ApprovalMode string `json:"approval_mode"`
	// LastReason is the persisted sanitized reason of the last failed turn
	// (WEB-31b); omitted when unknown or successful.
	LastReason string `json:"last_reason,omitempty"`
	// ProjectID is the project with shared files and rules, see /api/projects;
	// omitted when there is none.
	ProjectID int64 `json:"project_id,omitempty"`
	// ProjectHome is the project of the session's folder, set when the user put
	// the session into another one.
	ProjectHome int64 `json:"project_home,omitempty"`
}

type projectRow struct {
	ID       string       `json:"id"`
	Name     string       `json:"name"`
	Sessions []sessionRow `json:"sessions"`
}

// projectDisplayName returns the label for one project group: the working
// directory basename plus the parent directory when two projects share that
// basename, so /tmp/shop and ~/demo/shop read "shop · /tmp" and "shop · ~/demo".
// The home directory is never printed literally; it is shown as "~".
func projectDisplayName(cwd string) (base, parent string) {
	base = path.Base(cwd)
	parent = path.Dir(cwd)
	if home, err := os.UserHomeDir(); err == nil && home != "" && home != "/" {
		switch {
		case parent == home:
			parent = "~"
		case strings.HasPrefix(parent, home+string(os.PathSeparator)):
			parent = "~" + strings.TrimPrefix(parent, home)
		}
	}
	return base, parent
}

func (s *Server) sessions(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "bad_request", "method not allowed")
		return
	}
	if s.opts.Sessions == nil {
		writeJSON(w, http.StatusOK, map[string]any{"projects": []projectRow{}})
		return
	}
	rows, err := s.opts.Sessions.NumberedSessions(r.Context(), s.opts.Profile, nil, s.opts.CWD, 100, false)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "could not list sessions")
		return
	}
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	type projectGroup struct {
		id       string
		cwd      string
		sessions []sessionRow
	}
	groups := map[string]*projectGroup{}
	order := make([]string, 0, 4)
	basenames := map[string]string{}
	basenameCount := map[string]int{}
	for _, row := range rows {
		if q != "" && !strings.Contains(strings.ToLower(row.Title+" "+row.FirstUser), q) {
			continue
		}
		key := "other"
		if row.Kind == store.KindChat {
			key = "chats"
			basenames[key] = chatsProject
		} else if row.ProjectID != nil {
			key = strconv.FormatInt(*row.ProjectID, 10)
			base, _ := projectDisplayName(row.CWD)
			basenames[key] = base
			basenameCount[base]++
		}
		group := groups[key]
		if group == nil {
			group = &projectGroup{id: key, cwd: row.CWD}
			groups[key] = group
			order = append(order, key)
		}
		group.sessions = append(group.sessions, newSessionRow(row.Session))
	}
	for _, group := range groups {
		s.addProjects(r.Context(), group.sessions)
	}
	out := make([]projectRow, 0, len(order))
	for _, key := range order {
		group := groups[key]
		name := "Other"
		if key != "other" {
			name = basenames[key]
			if key != "chats" && basenameCount[name] > 1 {
				_, parent := projectDisplayName(group.cwd)
				name = name + " · " + parent
			}
		}
		out = append(out, projectRow{ID: group.id, Name: name, Sessions: group.sessions})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if (out[i].ID == "other") != (out[j].ID == "other") {
			return out[j].ID == "other"
		}
		return out[i].Name < out[j].Name
	})
	body := map[string]any{"projects": out}
	if q != "" {
		body["team_sessions"] = s.findTeamSessions(r.Context(), q)
	}
	writeJSON(w, http.StatusOK, body)
}

type messageJSON struct {
	Seq        int             `json:"seq"`
	Role       string          `json:"role"`
	Content    string          `json:"content"`
	HTML       string          `json:"html"`
	ToolCalls  json.RawMessage `json:"tool_calls"`
	ToolCallID string          `json:"tool_call_id"`
	CWD        string          `json:"cwd"`
	// Attachments describes the pictures of a user message.
	Attachments []pictures.Info `json:"attachments,omitempty"`
	// Picked is the element that went with a user message. Content is without it.
	Picked *design.Picked `json:"picked,omitempty"`
	// A tool result is capped in the API view only; the stored row is untouched.
	ContentTruncated bool `json:"content_truncated"`
	ContentBytes     int  `json:"content_bytes"`
	// CreatedAt is when it was stored (RFC 3339); absent when nobody knows it.
	CreatedAt string `json:"created_at,omitempty"`
}

type actionJSON struct {
	Seq  int    `json:"seq"`
	Tool string `json:"tool"`
	Kind string `json:"kind"`
	// WEB-33: the stored decision/error flags are always present (the page types
	// require decision string + is_error bool); the outcome flags are additive
	// and true only for their state.
	Decision string `json:"decision"`
	IsError  bool   `json:"is_error"`
	Blocked  bool   `json:"blocked,omitempty"`
	Denied   bool   `json:"denied,omitempty"`
	Timeout  bool   `json:"timeout,omitempty"`
	TimedOut bool   `json:"timed_out,omitempty"`
	// Reason names why a blocked/denied/timed-out action did not produce a
	// process exit code; empty for a normal action.
	Reason     string `json:"reason,omitempty"`
	DurationMS any    `json:"duration_ms"`
	// ExitCode is the process exit status when the action recorded one.
	ExitCode any `json:"exit_code"`
	// Command is the EXACT display form of a shell action's command: only the
	// workspace root (".") and home directory ("~") are replaced, then a
	// 120-rune cap (display only).
	Command string `json:"command,omitempty"`
	Output  string `json:"output"`
	// The output is capped in the API view only; the stored row is untouched.
	OutputTruncated bool `json:"output_truncated"`
	OutputBytes     int  `json:"output_bytes"`
	// 0.7.1: the call id, the display target and the workspace-relative link
	// path (toolCallView, shared with the live tool_started frame), the start
	// time, and the plan-gate "waiting" state.
	CallID    string `json:"call_id,omitempty"`
	Target    string `json:"target,omitempty"`
	Path      string `json:"path,omitempty"`
	StartedAt string `json:"started_at,omitempty"`
	Waiting   bool   `json:"waiting,omitempty"`
	// Repeated: the command already succeeded in this turn, so it was not
	// repeated.
	Repeated bool `json:"repeated,omitempty"`
	// Description is the call's short description (v0.8.3); absent when the
	// model gave none.
	Description string `json:"description,omitempty"`
	// Cwd is the working folder a shell call named (v0.8.3), relative to the
	// workspace; absent for the workspace root and for other tools.
	Cwd string `json:"cwd,omitempty"`
	// Place is where a shell command ran: sealed, network or host; absent when
	// it was not recorded.
	Place string `json:"place,omitempty"`
	// Added and Removed are the lines of exactly this edit; absent when they are
	// not known.
	Added   *int `json:"added,omitempty"`
	Removed *int `json:"removed,omitempty"`
}

type fileChangeJSON struct {
	// Seq places the change in the conversation (turn attribution, 0.7.1).
	Seq        int    `json:"seq"`
	Path       string `json:"path"`
	Existed    bool   `json:"existed"`
	BeforeHash string `json:"before_hash"`
	AfterHash  string `json:"after_hash"`
	Diff       string `json:"diff"`
	// The diff is kept for the Changes view but capped in the API view only.
	DiffTruncated bool `json:"diff_truncated"`
	DiffBytes     int  `json:"diff_bytes"`
	// Line counts of the full stored diff and the new/deleted flags.
	Added     int  `json:"added"`
	Removed   int  `json:"removed"`
	IsNew     bool `json:"is_new"`
	IsDeleted bool `json:"is_deleted"`
	// FileCount is set when Path is a new folder kept as one change.
	FileCount int `json:"file_count,omitempty"`
}

func (s *Server) sessionOne(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/api/sessions/")
	// Group 3f: POST /api/sessions/{session}/agents/{agent}/messages resumes a
	// stored agent on a new turn of the session.
	if cut := strings.Index(id, "/agents/"); cut > 0 {
		agent, action, ok := strings.Cut(id[cut+len("/agents/"):], "/")
		if ok && action == "messages" {
			s.agentSessionMessageHTTP(w, r, id[:cut], agent)
			return
		}
	}
	if r.Method != http.MethodGet || s.opts.Sessions == nil {
		http.NotFound(w, r)
		return
	}
	if strings.HasSuffix(id, "/trajectory") {
		s.trajectory(w, r, strings.TrimSuffix(id, "/trajectory"))
		return
	}
	if id == "" || strings.Contains(id, "/") {
		http.NotFound(w, r)
		return
	}
	sess, err := s.opts.Sessions.SessionByID(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "session not found")
		return
	}
	// The detail response is bounded: one newest message page (with a cursor for
	// the older pages), the newest actions and the newest file changes. Without
	// query parameters the first page keeps the historical message content and
	// order, so an existing client simply ignores the extra fields.
	limit, beforeSeq, err := messagePageParams(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	msgs, hasMore, err := s.opts.Sessions.LoadMessagesPage(r.Context(), id, limit, beforeSeq)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "could not load session messages")
		return
	}
	acts, _, _ := s.opts.Sessions.ListActionsPage(r.Context(), id, ActionsMax)
	flows := acts // with the rows that no view shows
	acts = store.WithoutFlow(acts)
	changes, moreChanges, changesErr := s.opts.Sessions.ListFileChangesPage(r.Context(), id, FileChangesMax)
	var nextCursor *string
	if hasMore && len(msgs) > 0 {
		cursor := encodeMessageCursor(msgs[0].Seq)
		nextCursor = &cursor
	}
	detail := map[string]any{"id": sess.ID, "kind": sess.Kind, "title": sess.Title, "status": sess.Status,
		"approval_mode": sess.ApprovalMode,
		"created_at":    sess.StartedAt.UTC().Format(time.RFC3339), "updated_at": sess.LastActivity.UTC().Format(time.RFC3339),
		"messages": pageMessageRows(msgs), "has_more": hasMore, "next_cursor": nextCursor,

		"actions": pageActionRows(acts, sess.CWD), "file_changes": pageFileChangeRows(changes),
		// A session detail names the running turn when this session owns it, so
		// a reloaded page can show Stop again instead of Send.
		"active_turn": s.activeTurnForSession(sess.ID)}
	s.addChoice(r.Context(), sess.ID, detail)
	if project := s.projectOfSession(r.Context(), sess.ID); project != nil {
		detail["project"] = project
	}
	if sess.TeamID != nil {
		detail["team"] = s.teamOfSession(r.Context(), *sess.TeamID)
	}
	if moreChanges {
		detail["file_changes_more"] = true
	}
	if turn.HasHeld(sess.ID) {
		detail["bring_back"] = true
	}
	if use := s.useModelOf(sess.ID); use != nil {
		detail["use_model"] = use
	}
	if folder := sessionFolder(sess.CWD); folder != "" {
		detail["folder"] = folder
	}
	if branch, known := gitBranch(sess.CWD); branch != "" {
		detail["branch"] = branch
	} else if known {
		detail["branch"] = nil // no git repository
	}
	// Group 4: the additive agent task board is present only for a session
	// that actually spawned agents, so old session details (and the frozen
	// live-API fixtures) keep their exact bytes.
	if tasks := s.sessionAgentTasks(r.Context(), id); len(tasks) > 0 {
		detail["agent_tasks"] = tasks
	}
	if reason := strings.TrimSpace(sess.LastReason); reason != "" {
		detail["last_reason"] = reason
		if canGoOn(reason) {
			detail["go_on"] = true
		}
	}
	// WEB-32b: when the last turn ended without a final assistant message, the
	// recorded-data fallback summary keeps the conversation readable.
	if fallback := answerFallbackForSession(sess, msgs, hasMore, acts, changes); fallback != nil {
		detail["answer_fallback"] = fallback
	}
	// WEB-33 / 0.7.1 A24: the footer facts of every loaded turn (wall duration,
	// token sums, serving model, actions and files), keyed by the user message
	// seq, so a reloaded conversation shows each turn's own footer. turn_stats
	// stays the last turn's block for older pages.
	if turns := s.turnStatsForSession(r.Context(), sess.ID, msgs, hasMore, acts, changes); len(turns) > 0 {
		asked, err := session.Questions(r.Context(), s.opts.Sessions, sess.ID)
		if err != nil {
			s.logHistoryError("the questions of a session", err)
		}
		addTurnFlows(turns, beforeSeq, flows, asked, changes, moreChanges || changesErr != nil)
		s.addTurnShared(r.Context(), turns, beforeSeq, flows)
		detail["turns"] = turns
		detail["turn_stats"] = turns[len(turns)-1]
	}
	// v0.8: the session's stored scouts, so a reloaded page rebuilds the agent
	// rows and lanes. Absent when the session never ran a scout.
	if runs, err := s.opts.Sessions.ListAgentRuns(r.Context(), sess.ID); err == nil && len(runs) > 0 {
		if sess.TeamID != nil {
			// The page asks /team/talk for what a worker said. Each pause of a run stores it all again.
			for i := range runs {
				runs[i].Transcript = nil
			}
		}
		detail["agent_runs"] = agentRunRows(runs, acts, sess.CWD)
	}
	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) events(w http.ResponseWriter, r *http.Request) { s.serveEvents(w, r) }

func (s *Server) turn(w http.ResponseWriter, r *http.Request) { s.startTurnHTTP(w, r) }

func (s *Server) turnAction(w http.ResponseWriter, r *http.Request) { s.turnActionHTTP(w, r) }

var _ = context.Background
var _ = store.Session{}

type trajectoryEvent struct {
	ID         string  `json:"id"`
	Kind       string  `json:"kind"`
	Lane       string  `json:"lane"`
	Summary    string  `json:"summary"`
	Detail     string  `json:"detail"`
	Start      *string `json:"start"`
	DurationMS *int64  `json:"duration_ms"`
	Tokens     *int    `json:"tokens"`
	Result     *string `json:"result"`
}

// trajectory derives the session view from stored messages and actions only.
func (s *Server) trajectory(w http.ResponseWriter, r *http.Request, id string) {
	if id == "" || strings.Contains(id, "/") {
		http.NotFound(w, r)
		return
	}
	if _, err := s.opts.Sessions.SessionByID(r.Context(), id); err != nil {
		writeError(w, http.StatusNotFound, "not_found", "session not found")
		return
	}
	msgs, _ := s.opts.Sessions.LoadMessages(r.Context(), id)
	acts, _ := s.opts.Sessions.ListActions(r.Context(), id)
	acts = store.WithoutFlow(acts)
	events := make([]trajectoryEvent, 0, len(msgs)+len(acts))
	for _, m := range msgs {
		kind := "CONTEXT"
		lane := "input"
		switch m.Role {
		case "user":
			kind = "USER"
		case "assistant":
			kind, lane = "ASSISTANT", "model"
		case "tool":
			kind, lane = "TOOL", "tools"
		}
		events = append(events, trajectoryEvent{ID: "m" + strconv.Itoa(m.Seq), Kind: kind, Lane: lane,
			Summary: said(m.Content), Detail: withPictures(m)})
	}
	for _, a := range acts {
		out := a.Output
		events = append(events, trajectoryEvent{ID: "a" + strconv.Itoa(a.Seq), Kind: "TOOL", Lane: "tools",
			Summary: a.Tool, Detail: a.Output, Result: &out})
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": events})
}

// Shutdown cancels every active turn and releases their pending questions, and
// ends the changes that could still come back. No turn starts after it. The
// server stops listening; a second signal is the caller's decision.
func (s *Server) Shutdown() {
	if s == nil {
		return
	}
	s.turnMu.Lock()
	s.closing = true
	turns := s.activeTurnsLocked()
	s.turnMu.Unlock()
	for _, lt := range turns {
		lt.stop(false)
	}
	turn.DropAllHeld()
}

// waitTurns waits after Shutdown until the turns have stored their end. It is
// false when one still runs after the limit.
func (s *Server) waitTurns(limit time.Duration) bool {
	ended := make(chan struct{})
	go func() {
		s.turnsRun.Wait()
		close(ended)
	}()
	select {
	case <-ended:
		return true
	case <-time.After(limit):
		return false
	}
}

func (s *Server) isClosing() bool {
	s.turnMu.Lock()
	defer s.turnMu.Unlock()
	return s.closing
}

// refuseClosing answers a request for a turn while the server stops. The caller
// holds turnMu.
func (s *Server) refuseClosing(w http.ResponseWriter) bool {
	if s.closing {
		writeError(w, http.StatusServiceUnavailable, "busy", "Konsolai is stopping")
	}
	return s.closing
}

// waitingChanges counts the sessions whose changes wait for an answer or can
// still come back. They end with the process.
func (s *Server) waitingChanges() int {
	s.turnMu.Lock()
	turns := s.activeTurnsLocked()
	s.turnMu.Unlock()
	n := len(turn.HeldSessions())
	for _, lt := range turns {
		if lt.asksToKeep() {
			n++
		}
	}
	return n
}
