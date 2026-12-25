package memory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/tools"
	"github.com/SniksaX/Konsolai/internal/trace"
)

// Backend is the recorder subset of the session service. It stays an alias so
// existing callers that pass *store.Store or a test fake keep compiling.
type Backend = session.RecorderService

var _ Backend = (*store.Store)(nil)

type Guard struct {
	mu       sync.Mutex
	store    Backend
	service  session.Service
	inMemory bool
	disabled bool
	onFail   func(error)
	onResume func()
	isolated time.Duration
	// A transient failure pauses the store until pausedUntil; the next pause is
	// longer while the failures continue. reported is set once per outage.
	pausedUntil time.Time
	pause       time.Duration
	reported    bool
	now         func() time.Time
}

const (
	firstPause = time.Second
	maxPause   = 30 * time.Second
)

// SetOnResume sets the callback for the first write that works after a pause.
func (g *Guard) SetOnResume(fn func()) {
	if g == nil {
		return
	}
	g.mu.Lock()
	g.onResume = fn
	g.mu.Unlock()
}

func (g *Guard) clock() time.Time {
	if g.now != nil {
		return g.now()
	}
	return time.Now()
}

// off reports whether the store must not be used now. The caller holds mu.
func (g *Guard) off() bool {
	return g.disabled || isNilBackend(g.store) || g.clock().Before(g.pausedUntil)
}

func isNilBackend(s Backend) bool {
	if s == nil {
		return true
	}
	st, ok := s.(*store.Store)
	return ok && st == nil
}

func NewGuard(s Backend, onFail func(error)) *Guard {
	if isNilBackend(s) {
		return &Guard{onFail: onFail, disabled: true}
	}
	g := &Guard{store: s, onFail: onFail}
	if st, ok := s.(*store.Store); ok && st != nil {
		g.service = session.NewPostgres(st)
	} else if svc, ok := s.(session.Service); ok {
		g.service = svc
	}
	return g
}

// NewGuardService builds a guard over a session service. `konsolai web` passes
// the in-memory service when no database is available.
func NewGuardService(svc session.Service, onFail func(error)) *Guard {
	if svc == nil {
		return &Guard{onFail: onFail, disabled: true}
	}
	_, inMemory := svc.(*session.Memory)
	return &Guard{store: svc, service: svc, onFail: onFail, inMemory: inMemory}
}

// InMemory reports whether the history lives in this process only: then no copy
// of a conversation may be written to disk either.
func (g *Guard) InMemory() bool { return g != nil && g.inMemory }

// Service returns the session service behind the guard, or nil when memory is
// disabled. Legacy callers keep using Store().
func (g *Guard) Service() session.Service {
	if g == nil {
		return nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.off() {
		return nil
	}
	if g.service != nil {
		return g.service
	}
	if st, ok := g.store.(*store.Store); ok && st != nil {
		g.service = session.NewPostgres(st)
	}
	return g.service
}

// Disabled reports whether the store is unusable now: turned off, or paused
// after a transient failure.
func (g *Guard) Disabled() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.off()
}

// Paused reports a pause after a transient failure of a history that is in use.
func (g *Guard) Paused() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return !g.disabled && !isNilBackend(g.store) && g.off()
}

func (g *Guard) Store() *store.Store {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.off() {
		return nil
	}
	s, ok := g.store.(*store.Store)
	if !ok {
		return nil
	}
	return s
}

func (g *Guard) live() Backend {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.off() {
		return nil
	}
	return g.store
}

// SetIsolatedTimeout sets the detached memory deadline. Zero keeps the built-in limit.
func (g *Guard) SetIsolatedTimeout(d time.Duration) {
	if g == nil {
		return
	}
	g.mu.Lock()
	g.isolated = d
	g.mu.Unlock()
}

// Isolated detaches ctx and bounds the call by the guard's timeout.
func (g *Guard) Isolated(ctx context.Context) (context.Context, context.CancelFunc) {
	d := time.Duration(0)
	if g != nil {
		g.mu.Lock()
		d = g.isolated
		g.mu.Unlock()
	}
	if d <= 0 {
		d = config.Builtin().IsolatedTimeout()
	}
	return context.WithTimeout(context.WithoutCancel(ctx), d)
}

func Isolated(ctx context.Context) (context.Context, context.CancelFunc) {
	return (&Guard{}).Isolated(ctx)
}

func CausedByCancel(err error) bool {
	return err != nil && errors.Is(err, context.Canceled)
}

// Fail records a store failure. Only a permanent error turns the store off for
// the process; a rejected row is dropped, and anything else pauses the store.
func (g *Guard) Fail(err error) {
	switch {
	case err == nil || CausedByCancel(err):
	case permanentError(err):
		g.disable(err)
	case rejectedRow(err):
		trace.Error("store", "a row was rejected", "error", err)
	default:
		g.pauseFor(err)
	}
}

// permanentError reports a failure that no retry can fix: a schema that does
// not match, or a database that refuses this user.
func permanentError(err error) bool {
	var schema *store.SchemaError
	if errors.As(err, &schema) {
		return true
	}
	var pg *pgconn.PgError
	if !errors.As(err, &pg) {
		return false
	}
	// 28 authorization, 3D and 3F missing database or schema, 42 missing
	// table, column or privilege.
	for _, class := range []string{"28", "3D", "3F", "42"} {
		if strings.HasPrefix(pg.Code, class) {
			return true
		}
	}
	return false
}

// rejectedRow reports a failure that concerns one row only (22 bad data, 23
// constraint), such as a message for a session that was just deleted.
func rejectedRow(err error) bool {
	if errors.Is(err, store.ErrSessionNotFound) {
		return true
	}
	var pg *pgconn.PgError
	return errors.As(err, &pg) && (strings.HasPrefix(pg.Code, "22") || strings.HasPrefix(pg.Code, "23"))
}

func (g *Guard) pauseFor(err error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.disabled || g.store == nil {
		return
	}
	now := g.clock()
	if now.Before(g.pausedUntil) {
		return
	}
	if g.pause == 0 || now.Sub(g.pausedUntil) > 2*maxPause {
		g.pause, g.reported = firstPause, false
	} else {
		g.pause = min(2*g.pause, maxPause)
	}
	g.pausedUntil = now.Add(g.pause)
	trace.Error("store", "history paused", "error", err, "retry_in", g.pause.String())
	if !g.reported && g.onFail != nil {
		g.onFail(&config.HistoryPausedError{Err: err})
	}
	g.reported = true
}

func (g *Guard) worked() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.pause == 0 || g.off() {
		return
	}
	g.pause, g.reported = 0, false
	trace.Info("store", "history resumed")
	if g.onResume != nil {
		g.onResume()
	}
}

func (g *Guard) disable(err error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.disabled {
		return
	}
	g.disabled = true
	if g.store != nil {
		trace.Error("store", "guard disabled the store", "error", err)
		g.store.Close()
		g.store = nil
	}
	g.service = nil
	if g.onFail != nil {
		g.onFail(err)
	}
}

func (g *Guard) Do(fn func(Backend) error) {
	s := g.live()
	if s == nil {
		return
	}
	if err := fn(s); err != nil {
		g.Fail(err)
		return
	}
	g.worked()
}

type Recorder struct {
	g         *Guard
	sessionID string
	cwd       string
}

func NewRecorder(g *Guard, sessionID, cwd string) *Recorder {
	return &Recorder{g: g, sessionID: sessionID, cwd: cwd}
}

// do runs one write of the session. A turn that started during a pause has no
// session row, so nothing of it can be stored.
func (r *Recorder) do(fn func(Backend) error) {
	if r.sessionID != "" {
		r.g.Do(fn)
	}
}

func (r *Recorder) Message(ctx context.Context, m llm.Message) error {
	r.do(func(s Backend) error {
		seq, err := s.NextSeq(ctx, r.sessionID)
		if err != nil {
			return err
		}
		var calls []byte
		if len(m.ToolCalls) > 0 {
			calls, err = json.Marshal(m.ToolCalls)
			if err != nil {
				return err
			}
		}
		if err := s.AppendMessage(ctx, r.sessionID, seq, store.Message{
			Role: string(m.Role), Content: m.Content, ToolCalls: calls, ToolCallID: m.ToolCallID, CWD: r.cwd,
			Attachments: m.PictureInfos(),
		}); err != nil {
			return err
		}
		return s.TouchSession(ctx, r.sessionID)
	})
	return nil
}

func (r *Recorder) Action(ctx context.Context, a agent.ActionRecord) error {
	r.do(func(s Backend) error {
		seq, err := s.NextSeq(ctx, r.sessionID)
		if err != nil {
			return err
		}
		if err := s.RecordAction(ctx, store.ActionIn{
			SessionID: r.sessionID, Seq: seq, Tool: a.Tool, Args: a.Args,
			Kind: a.Kind.String(), Decision: a.Decision, RejectReason: a.RejectReason,
			IsError: a.IsError, Meta: a.Meta, Duration: a.Duration,
			StartedAt: a.StartedAt, ToolCallID: a.ToolCallID, ExitCode: a.ExitCode, Output: a.Output, Place: a.Place,
		}); err != nil {
			return err
		}
		return s.TouchSession(ctx, r.sessionID)
	})
	return nil
}

// errPaused says a write came during the pause after a failed one.
var errPaused = errors.New("the history is paused after an error")

// FileChange returns an error when the history is in use and did not take this
// change, also during a pause: the sandbox writes a file only when its record
// is there. Without a history there is nothing to report.
func (r *Recorder) FileChange(ctx context.Context, c tools.FileChange) error {
	if r.sessionID != "" && r.g.Paused() {
		return errPaused
	}
	var failed error
	r.do(func(s Backend) error {
		seq, err := s.NextSeq(ctx, r.sessionID)
		if err != nil {
			failed = err
			return err
		}
		if err := s.RecordFileChange(ctx, store.FileChangeIn{
			SessionID: r.sessionID, Seq: seq, Path: c.Path, ExistedBefore: c.ExistedBefore,
			Before: c.Before, AfterHash: c.AfterHash, Diff: c.Diff,
		}); err != nil {
			failed = err
			return err
		}
		return s.TouchSession(ctx, r.sessionID)
	})
	return failed
}

var (
	_ agent.Recorder  = (*Recorder)(nil)
	_ tools.WebCache  = (*WebCache)(nil)
	_ tools.FactStore = (*FactStore)(nil)
)

type WebCache struct{ g *Guard }

func NewWebCache(g *Guard) *WebCache { return &WebCache{g: g} }

func (w *WebCache) Get(ctx context.Context, url string) (title, text string, ok bool) {
	s := w.g.live()
	if s == nil {
		return "", "", false
	}
	title, text, ok, err := s.GetWebCache(ctx, url)
	if err != nil {
		w.g.Fail(err)
		return "", "", false
	}
	return title, text, ok
}

func (w *WebCache) Put(ctx context.Context, url, title, text string, ttl time.Duration) error {
	w.g.Do(func(s Backend) error {
		return s.PutWebCache(ctx, url, title, text, ttl)
	})
	return nil
}

type FactStore struct {
	g         *Guard
	profile   string
	projectID *int64
	sessionID string
}

func NewFactStore(g *Guard, profile string, projectID *int64, sessionID string) *FactStore {
	return &FactStore{g: g, profile: profile, projectID: projectID, sessionID: sessionID}
}

func (f *FactStore) Add(ctx context.Context, fact, scope string) error {
	s := f.g.live()
	if s == nil {
		return fmt.Errorf("memory: not configured")
	}
	var err error
	switch scope {
	case "project":
		if f.projectID == nil {
			return fmt.Errorf("memory: no project for this directory")
		}
		var sid *string
		if f.sessionID != "" {
			sid = &f.sessionID
		}
		_, err = s.AddProjectFact(ctx, *f.projectID, fact, sid)
	default:
		_, err = s.AddUserFact(ctx, f.profile, fact, "explicit")
	}
	if err != nil {
		f.g.Fail(err)
		return err
	}
	return nil
}

func ToLLM(msgs []store.Message) []llm.Message {
	out := make([]llm.Message, 0, len(msgs))
	for _, m := range msgs {
		lm := llm.Message{Role: llm.Role(m.Role), Content: m.Content, ToolCallID: m.ToolCallID, Pictures: llm.PicturesOf(m.Attachments)}
		if len(m.ToolCalls) > 0 {
			_ = json.Unmarshal(m.ToolCalls, &lm.ToolCalls)
		}
		out = append(out, lm)
	}
	return out
}
