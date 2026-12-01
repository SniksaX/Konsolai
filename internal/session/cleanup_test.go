package session

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/store"
)

// deadPID is a pid that cannot be alive.
const deadPID = 1 << 30

// backdateMemory ages one in-memory session's activity; the memory backend has
// no SQL, and the cleanup rules must be identical to the stored one.
func backdateMemory(t *testing.T, mem *Memory, id string, age time.Duration) {
	t.Helper()
	mem.mu.Lock()
	defer mem.mu.Unlock()
	s, ok := mem.sessions[id]
	if !ok {
		t.Fatalf("memory session %s missing", id)
	}
	s.LastActivity = time.Now().Add(-age)
}

func memorySession(t *testing.T, mem *Memory, title string) string {
	t.Helper()
	id, err := mem.CreateSession(context.Background(), store.NewSession{Profile: "p", CWD: "/work/app", Mode: "answer", Model: "m", Title: title})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

type failingCleanupService struct {
	Service
	err error
}

func (f failingCleanupService) CloseDeadOwnedSessions(context.Context, store.Owner, time.Duration) (int64, error) {
	return 0, f.err
}

// TestUnknownOwnerStaleAfter pins the conservative threshold the entry points
// use: far beyond any live turn, idle window or heartbeat.
func TestUnknownOwnerStaleAfter(t *testing.T) {
	if UnknownOwnerStaleAfter != 24*time.Hour {
		t.Fatalf("UnknownOwnerStaleAfter %v, want 24h", UnknownOwnerStaleAfter)
	}
}

// TestCleanupDeadSessionsMemoryRules covers the in-memory cleanup: a dead
// same-host owner is closed, a live owner and a foreign host are never closed,
// an unknown owner is closed only when its activity is older than the threshold.
func TestCleanupDeadSessionsMemoryRules(t *testing.T) {
	mem := NewMemory(MemoryOptions{})
	ctx := context.Background()
	me := store.CurrentOwner()

	dead := memorySession(t, mem, "dead")
	if err := mem.SetSessionOwner(ctx, dead, store.Owner{Host: me.Host, PID: deadPID}); err != nil {
		t.Fatal(err)
	}
	live := memorySession(t, mem, "live")
	if err := mem.SetSessionOwner(ctx, live, me); err != nil {
		t.Fatal(err)
	}
	foreign := memorySession(t, mem, "foreign")
	if err := mem.SetSessionOwner(ctx, foreign, store.Owner{Host: "another-host.example", PID: deadPID}); err != nil {
		t.Fatal(err)
	}
	unknownYoung := memorySession(t, mem, "unknown young")
	backdateMemory(t, mem, unknownYoung, 23*time.Hour)
	unknownOld := memorySession(t, mem, "unknown old")
	backdateMemory(t, mem, unknownOld, 25*time.Hour)

	closed := CleanupDeadSessions(ctx, mem, me, nil)
	if closed != 2 {
		t.Fatalf("cleanup closed %d, want the dead owner and the old unknown row", closed)
	}
	for id, want := range map[string]string{
		dead: "aborted", unknownOld: "aborted",
		live: "active", foreign: "active", unknownYoung: "active",
	} {
		row, err := mem.SessionByID(ctx, id)
		if err != nil || row.Status != want {
			t.Fatalf("session %s status %q want %q err=%v", id, row.Status, want, err)
		}
	}
}

// TestCleanupDeadSessionsIsBestEffort covers a store failure: the entry point
// gets 0 and one sanitized log line, never the underlying error.
func TestCleanupDeadSessionsIsBestEffort(t *testing.T) {
	var log bytes.Buffer
	svc := failingCleanupService{Service: NewMemory(MemoryOptions{}), err: errors.New("post" + "gres://postgres:" + "sec" + "ret@db/konsolai: SQLSTATE 08006")}
	if closed := CleanupDeadSessions(context.Background(), svc, store.CurrentOwner(), &log); closed != 0 {
		t.Fatalf("failed cleanup closed %d", closed)
	}
	want := "konsolai: session cleanup skipped: store error\n"
	if got := log.String(); got != want {
		t.Fatalf("log %q, want %q", got, want)
	}
}

// TestCleanupDeadSessionsLogsCount covers the one-line success log.
func TestCleanupDeadSessionsLogsCount(t *testing.T) {
	mem := NewMemory(MemoryOptions{})
	me := store.CurrentOwner()
	id := memorySession(t, mem, "dead")
	if err := mem.SetSessionOwner(context.Background(), id, store.Owner{Host: me.Host, PID: deadPID}); err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	if closed := CleanupDeadSessions(context.Background(), mem, me, &log); closed != 1 {
		t.Fatalf("cleanup closed %d", closed)
	}
	want := "konsolai: closed 1 session(s) left active by a dead process\n"
	if got := log.String(); got != want {
		t.Fatalf("log %q, want %q", got, want)
	}
	// Nothing left behind: a second startup logs nothing.
	log.Reset()
	if closed := CleanupDeadSessions(context.Background(), mem, me, &log); closed != 0 || log.Len() != 0 {
		t.Fatalf("second cleanup closed %d log %q", closed, log.String())
	}
}

// TestCleanupDeadSessionsNilService is a no-op rather than a panic.
func TestCleanupDeadSessionsNilService(t *testing.T) {
	var log bytes.Buffer
	if closed := CleanupDeadSessions(context.Background(), nil, store.Owner{}, &log); closed != 0 || log.Len() != 0 {
		t.Fatalf("nil service closed %d log %q", closed, log.String())
	}
}
