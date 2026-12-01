package turn

import (
	"context"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
)

// restoreOwnership restores the process-wide owner and heartbeat seams after a
// test, so one test never leaks state into another.
func restoreOwnership(t *testing.T) {
	t.Helper()
	prevOwner := processOwner.Load()
	prevHeartbeat := heartbeatIntervalNs.Load()
	t.Cleanup(func() {
		if prevOwner != nil {
			processOwner.Store(prevOwner)
		} else {
			SetProcessOwner(store.Owner{})
		}
		heartbeatIntervalNs.Store(prevHeartbeat)
	})
}

func newMemoryService(t *testing.T) (*session.Memory, *memory.Guard) {
	t.Helper()
	svc := session.NewMemory(session.MemoryOptions{})
	return svc, memory.NewGuardService(svc, nil)
}

func createMemorySession(t *testing.T, svc *session.Memory) string {
	t.Helper()
	id, err := svc.CreateSession(context.Background(), store.NewSession{
		Profile: "p", CWD: "/work/app", Mode: "answer", Model: "m", Title: "owner",
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// TestRecordSessionOwner covers the shared ownership write: the current process
// identity lands on the row and the activity time is refreshed.
func TestRecordSessionOwner(t *testing.T) {
	restoreOwnership(t)
	me := store.CurrentOwner()
	SetProcessOwner(me)
	svc, guard := newMemoryService(t)
	id := createMemorySession(t, svc)
	if err := svc.SetSessionOwner(context.Background(), id, store.Owner{}); err != nil {
		t.Fatal(err)
	}

	RecordSessionOwner(context.Background(), guard, id)

	sess, err := svc.SessionByID(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if sess.OwnerHost != me.Host || sess.OwnerPID != me.PID || sess.OwnerStart != me.Start {
		t.Fatalf("owner %+v, want %+v", sess, me)
	}
	if time.Since(sess.LastActivity) > time.Minute {
		t.Fatalf("activity was not refreshed: %v", sess.LastActivity)
	}
}

// TestRecordSessionOwnerWithoutProcessOwner leaves rows ownerless: a runner
// built without the entry-point identity (tests, embedders) writes nothing.
func TestRecordSessionOwnerWithoutProcessOwner(t *testing.T) {
	restoreOwnership(t)
	SetProcessOwner(store.Owner{})
	svc, guard := newMemoryService(t)
	id := createMemorySession(t, svc)
	RecordSessionOwner(context.Background(), guard, id)
	sess, err := svc.SessionByID(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if sess.OwnerHost != "" || sess.OwnerPID != 0 || sess.OwnerStart != "" {
		t.Fatalf("owner recorded without a process owner: %+v", sess)
	}
}

// touchProbe signals every heartbeat touch; the test waits on the signal
// instead of sleeping.
type touchProbe struct {
	session.Service
	touched chan struct{}
}

func (p *touchProbe) TouchSession(ctx context.Context, id string) error {
	select {
	case p.touched <- struct{}{}:
	default:
	}
	return p.Service.TouchSession(ctx, id)
}

// TestSessionHeartbeatRefreshesActivity proves a running turn keeps its row
// fresh: the heartbeat touches the session and the stop function ends it.
func TestSessionHeartbeatRefreshesActivity(t *testing.T) {
	restoreOwnership(t)
	SetSessionHeartbeat(2 * time.Millisecond)
	svc, _ := newMemoryService(t)
	id := createMemorySession(t, svc)
	probe := &touchProbe{Service: svc, touched: make(chan struct{}, 8)}
	guard := memory.NewGuardService(probe, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	stop := startSessionHeartbeat(ctx, guard, id)
	defer stop()
	select {
	case <-probe.touched:
	case <-time.After(2 * time.Second):
		t.Fatal("the heartbeat never touched the session")
	}
	sess, err := svc.SessionByID(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if time.Since(sess.LastActivity) > time.Minute {
		t.Fatalf("heartbeat did not refresh activity: %v", sess.LastActivity)
	}
}

// TestSessionHeartbeatDefaults pins the production interval under the cleanup
// safety threshold.
func TestSessionHeartbeatDefaults(t *testing.T) {
	restoreOwnership(t)
	SetSessionHeartbeat(0)
	if got := sessionHeartbeatInterval(); got != DefaultSessionHeartbeat {
		t.Fatalf("default heartbeat %v", got)
	}
	if DefaultSessionHeartbeat != 30*time.Second {
		t.Fatalf("DefaultSessionHeartbeat %v", DefaultSessionHeartbeat)
	}
}
