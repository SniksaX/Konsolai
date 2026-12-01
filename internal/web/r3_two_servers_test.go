package web_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/turn"
	"github.com/SniksaX/Konsolai/internal/web"
)

// r3Turn is a turn starter a test holds open, one per web server (one per
// process in production).
type r3Turn struct {
	started chan struct{}
	release chan struct{}
}

func newR3Turn() *r3Turn {
	return &r3Turn{started: make(chan struct{}, 1), release: make(chan struct{})}
}

func (c *r3Turn) start() web.StartTurn {
	return func(ctx context.Context, _ web.TurnRequest, sink event.Sink, _ interaction.Interactor) turn.Result {
		sink.Emit(event.TurnStarted{})
		select {
		case c.started <- struct{}{}:
		default:
		}
		select {
		case <-c.release:
			return turn.Result{ExitCode: 0}
		case <-ctx.Done():
			return turn.Result{ExitCode: 130}
		}
	}
}

// startR3Server builds one real web server over the shared session service.
// Two of them in one test stand for the two `konsolai web` processes that may
// share one database.
func startR3Server(t *testing.T, svc session.Service, ctrl *r3Turn) *approvalServer {
	t.Helper()
	projectDir := t.TempDir()
	srv, err := web.New(web.Options{
		Sessions: svc, CWD: projectDir, Profile: "p", Version: "test",
		History: "saved", Approval: "ask", Models: []web.Model{{Name: "main", Model: "test"}},
		StartTurn: ctrl.start(),
	})
	if err != nil {
		t.Fatal(err)
	}
	raw := httptest.NewServer(srv.Handler())
	t.Cleanup(raw.Close)
	t.Cleanup(srv.Shutdown)
	browser := approvalExchange(t, srv, raw.URL)
	return &approvalServer{t: t, base: raw.URL, browser: browser, projectDir: projectDir, srv: srv, sessions: svc}
}

// sharedR3Service returns the session service two servers share: the real
// Postgres service in an isolated schema when the test database is available,
// the in-memory backend otherwise.
func sharedR3Service(t *testing.T) session.Service {
	t.Helper()
	if os.Getenv("KONSOLAI_TEST_DATABASE_URL") == "" {
		return session.NewMemory(session.MemoryOptions{})
	}
	st, _ := openIsolatedStore(t)
	return session.NewPostgres(st)
}

// TestTwoWebServersOwnTheirTurns covers two `konsolai web` processes on one
// database: each server reports and streams its own active turn, one cannot
// cancel the other's turn by id, and stopping one leaves the other running.
func TestTwoWebServersOwnTheirTurns(t *testing.T) {
	svc := sharedR3Service(t)
	ctrlA, ctrlB := newR3Turn(), newR3Turn()
	serverA := startR3Server(t, svc, ctrlA)
	serverB := startR3Server(t, svc, ctrlB)

	turnA, sessionA := serverA.postTurnIDs("turn a", "")
	select {
	case <-ctrlA.started:
	case <-time.After(5 * time.Second):
		t.Fatal("server A's turn never started")
	}
	streamA := serverA.openEventsForTurn(turnA)
	defer streamA.close()

	turnB, sessionB := serverB.postTurnIDs("turn b", "")
	select {
	case <-ctrlB.started:
	case <-time.After(5 * time.Second):
		t.Fatal("server B's turn never started")
	}
	streamB := serverB.openEventsForTurn(turnB)
	defer streamB.close()

	if sessionA == sessionB {
		t.Fatalf("both servers used session %q, want distinct session rows", sessionA)
	}
	if status, active := serverA.getActiveTurn(); status != http.StatusOK || active.TurnID != turnA || active.SessionID != sessionA {
		t.Fatalf("server A active turn %d %+v, want %q/%q", status, active, turnA, sessionA)
	}
	if status, active := serverB.getActiveTurn(); status != http.StatusOK || active.TurnID != turnB || active.SessionID != sessionB {
		t.Fatalf("server B active turn %d %+v, want %q/%q", status, active, turnB, sessionB)
	}

	// A server cannot stream or cancel the other server's turn by id.
	if status := serverA.getBounded("/events?turn=" + turnB); status != http.StatusNoContent {
		t.Fatalf("server A streamed server B's turn: status %d, want 204", status)
	}
	if status := postEmpty(t, serverA, "/api/turns/"+turnB+"/cancel"); status != http.StatusNotFound {
		t.Fatalf("server A cancelled server B's turn: status %d, want 404", status)
	}
	if status, active := serverB.getActiveTurn(); status != http.StatusOK || active.TurnID != turnB {
		t.Fatalf("server B's turn after A cancelled it: %d %+v", status, active)
	}
	if status := postEmpty(t, serverB, "/api/turns/"+turnA+"/cancel"); status != http.StatusNotFound {
		t.Fatalf("server B cancelled server A's turn: status %d, want 404", status)
	}

	// Stopping server A's own turn leaves B's running and stream isolated.
	if status := postEmpty(t, serverA, "/api/turns/active/cancel"); status != http.StatusNoContent {
		t.Fatalf("server A cancel: status %d", status)
	}
	assertSingleAbort(t, streamA.collectUntilClosed())
	if status, active := serverB.getActiveTurn(); status != http.StatusOK || active.TurnID != turnB {
		t.Fatalf("server B's turn after A stopped: %d %+v", status, active)
	}
	if got := serverA.getBounded("/events?turn=" + turnB); got != http.StatusNoContent {
		t.Fatalf("server A streamed B's turn after its own ended: %d", got)
	}

	// Both stored session rows exist in the shared database; ending B leaves it
	// finished only for B's process.
	if _, err := svc.SessionByID(context.Background(), sessionA); err != nil {
		t.Fatalf("session A in the shared store: %v", err)
	}
	if _, err := svc.SessionByID(context.Background(), sessionB); err != nil {
		t.Fatalf("session B in the shared store: %v", err)
	}
	close(ctrlB.release)
	assertTurnEnd(t, streamB.collectUntilClosed(), 0, "finished")
}
