package session

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/store"
)

// localFake is a session service whose local-cleanup pair is scripted: the
// rule test needs crafted pre-owner rows without backdating a real store.
type localFake struct {
	Service
	rows   []store.UnknownOwnerSession
	closed []string
}

func (f *localFake) UnknownOwnerActiveSessions(context.Context, string, time.Time) ([]store.UnknownOwnerSession, error) {
	return f.rows, nil
}

func (f *localFake) CloseSessionsAborted(_ context.Context, ids []string) (int64, error) {
	f.closed = append(f.closed, ids...)
	return int64(len(ids)), nil
}

// TestCleanupDeadSessionsWithLocalRules pins WEB-19 B5: a pre-owner active row
// of this profile under this project root closes after one hour only when no
// other Konsolai process is alive on this host; everything else keeps 24 h.
func TestCleanupDeadSessionsWithLocalRules(t *testing.T) {
	now := time.Now()
	base := localFake{Service: NewMemory(MemoryOptions{}), rows: []store.UnknownOwnerSession{
		{ID: "same-root", CWD: "/tmp/shop", LastActivity: now.Add(-2 * time.Hour)},
		{ID: "nested", CWD: "/tmp/shop/sub", LastActivity: now.Add(-2 * time.Hour)},
		{ID: "other-root", CWD: "/tmp/elsewhere", LastActivity: now.Add(-2 * time.Hour)},
	}}
	local := LocalContext{
		Profile:           "p",
		ProjectRoot:       "/tmp/shop",
		OtherKonsolaiLive: func() bool { return false },
	}
	closed := CleanupDeadSessionsWithLocal(context.Background(), &base, store.Owner{}, local, &strings.Builder{})
	if closed != 2 {
		t.Fatalf("closed %d rows, want the same-root and nested rows (2)", closed)
	}
	if len(base.closed) != 2 || base.closed[0] != "same-root" || base.closed[1] != "nested" {
		t.Fatalf("closed rows %v", base.closed)
	}

	live := localFake{Service: NewMemory(MemoryOptions{}), rows: base.rows}
	liveLocal := LocalContext{Profile: "p", ProjectRoot: "/tmp/shop", OtherKonsolaiLive: func() bool { return true }}
	if closed := CleanupDeadSessionsWithLocal(context.Background(), &live, store.Owner{}, liveLocal, &strings.Builder{}); closed != 0 {
		t.Fatalf("another live Konsolai process still closed %d rows", closed)
	}

	otherProfile := localFake{Service: NewMemory(MemoryOptions{}), rows: base.rows}
	noProfile := LocalContext{Profile: "", ProjectRoot: "/tmp/shop", OtherKonsolaiLive: func() bool { return false }}
	if closed := CleanupDeadSessionsWithLocal(context.Background(), &otherProfile, store.Owner{}, noProfile, &strings.Builder{}); closed != 0 {
		t.Fatalf("a context without a profile closed %d rows", closed)
	}
}

// TestUnknownOwnerLocalStaleAfter pins the documented short threshold.
func TestUnknownOwnerLocalStaleAfter(t *testing.T) {
	if UnknownOwnerLocalStaleAfter != time.Hour {
		t.Fatalf("local stale threshold %v, want 1h", UnknownOwnerLocalStaleAfter)
	}
	if UnknownOwnerLocalStaleAfter >= UnknownOwnerStaleAfter {
		t.Fatalf("local threshold %v is not shorter than the conservative %v", UnknownOwnerLocalStaleAfter, UnknownOwnerStaleAfter)
	}
}

// TestUnknownOwnerBackendScan covers the optional read/close pair on the
// in-memory backend and on Postgres when the test database is set.
func TestUnknownOwnerBackendScan(t *testing.T) {
	ctx := context.Background()
	cutoff := time.Now().Add(time.Hour)
	mem := NewMemory(MemoryOptions{})
	id, err := mem.CreateSession(ctx, store.NewSession{Profile: "p", CWD: "/tmp/shop", Mode: "build", Model: "m", Title: "t"})
	if err != nil {
		t.Fatal(err)
	}
	rows, err := mem.UnknownOwnerActiveSessions(ctx, "p", cutoff)
	if err != nil || len(rows) != 1 || rows[0].ID != id {
		t.Fatalf("memory scan rows %v err %v", rows, err)
	}
	if rows, err := mem.UnknownOwnerActiveSessions(ctx, "other", cutoff); err != nil || len(rows) != 0 {
		t.Fatalf("profile filter rows %v err %v", rows, err)
	}
	if err := mem.SetSessionOwner(ctx, id, store.Owner{Host: "h", PID: 1, Start: "s"}); err != nil {
		t.Fatal(err)
	}
	if rows, err := mem.UnknownOwnerActiveSessions(ctx, "p", cutoff); err != nil || len(rows) != 0 {
		t.Fatalf("owned row still scanned: %v err %v", rows, err)
	}
	if n, err := mem.CloseSessionsAborted(ctx, []string{id}); err != nil || n != 0 {
		t.Fatalf("an owned row was closed: %d %v", n, err)
	}
}

// TestCleanupDeadSessionsNilServiceIsSafe keeps the existing nil behaviour.
func TestCleanupDeadSessionsNilServiceIsSafe(t *testing.T) {
	var log strings.Builder
	if closed := CleanupDeadSessionsWithLocal(context.Background(), nil, store.Owner{}, LocalContext{}, &log); closed != 0 {
		t.Fatalf("nil service closed %d rows", closed)
	}
	if log.Len() != 0 {
		t.Fatalf("nil service logged %q", log.String())
	}
	_ = errors.Is
}

// TestUnknownOwnerBackendScanPostgres is the same scan/close pair on the
// Postgres backend (skips without KONSOLAI_TEST_DATABASE_URL).
func TestUnknownOwnerBackendScanPostgres(t *testing.T) {
	databaseURL := os.Getenv("KONSOLAI_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("KONSOLAI_TEST_DATABASE_URL not set; run scripts/test-db.sh up")
	}
	ctx := context.Background()
	st, err := store.Open(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	svc := NewPostgres(st)
	profile := "web19-local-" + time.Now().UTC().Format("150405.000000000")
	id, err := svc.CreateSession(ctx, store.NewSession{Profile: profile, CWD: "/tmp/shop", Mode: "build", Model: "m", Title: "t"})
	if err != nil {
		t.Fatal(err)
	}
	rows, err := svc.UnknownOwnerActiveSessions(ctx, profile, time.Now().Add(time.Hour))
	if err != nil || len(rows) != 1 || rows[0].ID != id {
		t.Fatalf("postgres scan rows %v err %v", rows, err)
	}
	if rows, err := svc.UnknownOwnerActiveSessions(ctx, profile+"-other", time.Now().Add(time.Hour)); err != nil || len(rows) != 0 {
		t.Fatalf("profile filter rows %v err %v", rows, err)
	}
	if err := svc.SetSessionOwner(ctx, id, store.Owner{Host: "h", PID: 1, Start: "s"}); err != nil {
		t.Fatal(err)
	}
	if rows, err := svc.UnknownOwnerActiveSessions(ctx, profile, time.Now().Add(time.Hour)); err != nil || len(rows) != 0 {
		t.Fatalf("owned row still scanned: %v err %v", rows, err)
	}
	if n, err := svc.CloseSessionsAborted(ctx, []string{id}); err != nil || n != 0 {
		t.Fatalf("an owned row was closed: %d %v", n, err)
	}
}
