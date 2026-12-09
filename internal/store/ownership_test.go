package store

import (
	"context"
	"os"
	"runtime"
	"testing"
	"time"
)

// deadPID is a pid that cannot exist (above /proc/sys/kernel/pid_max caps
// typical values, and never observed in practice); the liveness check must
// reject it without spawning anything.
const deadPID = 1 << 30

func TestOwnerAlive(t *testing.T) {
	me := CurrentOwner()
	if me.Host == "" || me.PID != os.Getpid() {
		t.Fatalf("current owner %+v", me)
	}
	if !me.Alive() {
		t.Fatal("the current process is not alive")
	}
	if runtime.GOOS == "linux" && me.Start == "" {
		t.Fatal("linux process start marker is empty")
	}
	if got := ProcessStartMarker(deadPID); got != "" {
		t.Fatalf("dead pid marker %q", got)
	}
	if (Owner{Host: me.Host, PID: deadPID}).Alive() {
		t.Fatal("a dead pid is alive")
	}
	if (Owner{Host: "some-other-host", PID: me.PID, Start: me.Start}).Alive() {
		t.Fatal("an owner on another host is claimed alive")
	}
	if (Owner{Host: me.Host, PID: 0}).Alive() {
		t.Fatal("an owner with no pid is alive")
	}
	if runtime.GOOS == "linux" {
		// The same pid with a different start marker is a reused pid: dead.
		if (Owner{Host: me.Host, PID: me.PID, Start: "stale-marker"}).Alive() {
			t.Fatal("a reused pid is claimed alive")
		}
	}
}

// seedSession creates one active session for the ownership tests.
func seedSession(t *testing.T, s *Store, title string) string {
	t.Helper()
	ctx := context.Background()
	id, err := s.CreateSession(ctx, NewSession{Profile: "p", CWD: "/work/app", Mode: "answer", Model: "m", Title: title})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func backdateSession(t *testing.T, s *Store, id string, age time.Duration) {
	t.Helper()
	if _, err := s.pool.Exec(context.Background(),
		`UPDATE sessions SET last_activity_at = now() - $2::interval WHERE id = $1::uuid`,
		id, age.String()); err != nil {
		t.Fatal(err)
	}
}

func storeOwner(t *testing.T, s *Store, id string, o Owner) {
	t.Helper()
	if _, err := s.pool.Exec(context.Background(),
		`UPDATE sessions SET owner_host = $2, owner_pid = $3, owner_start = $4 WHERE id = $1::uuid`,
		id, o.Host, o.PID, o.Start); err != nil {
		t.Fatal(err)
	}
}

// TestCloseDeadOwnedSessions covers the death rules: a dead same-host owner and
// a reused pid are closed; the live owner, another host and a young unknown
// owner are never touched; an unknown owner older than the threshold is closed.
func TestCloseDeadOwnedSessions(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	me := CurrentOwner()

	dead := seedSession(t, s, "dead")
	storeOwner(t, s, dead, Owner{Host: me.Host, PID: deadPID})

	reused := seedSession(t, s, "reused pid")
	storeOwner(t, s, reused, Owner{Host: me.Host, PID: me.PID, Start: "a-different-process-start"})

	live := seedSession(t, s, "live owner")
	storeOwner(t, s, live, me)

	otherHost := seedSession(t, s, "other host")
	storeOwner(t, s, otherHost, Owner{Host: "another-host.example", PID: deadPID})

	unknownYoung := seedSession(t, s, "unknown young")
	backdateSession(t, s, unknownYoung, 23*time.Hour)

	unknownOld := seedSession(t, s, "unknown old")
	backdateSession(t, s, unknownOld, 25*time.Hour)

	closed, err := s.CloseDeadOwnedSessions(ctx, me, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if closed != 3 {
		t.Fatalf("closed %d sessions, want 3 (dead, reused pid, old unknown)", closed)
	}
	for id, wantStatus := range map[string]string{
		dead: "aborted", reused: "aborted", unknownOld: "aborted",
		live: "active", otherHost: "active", unknownYoung: "active",
	} {
		sess, err := s.SessionByID(ctx, id)
		if err != nil {
			t.Fatalf("session %s: %v", id, err)
		}
		if sess.Status != wantStatus {
			t.Fatalf("session %s status %q, want %q", id, sess.Status, wantStatus)
		}
		if wantStatus == "aborted" && sess.EndedAt == nil {
			t.Fatalf("closed session %s has no ended_at", id)
		}
	}
	// A second cleanup running as ANOTHER live process on the same host also
	// leaves the live owner's session alone: liveness is judged from the row's
	// owner, never from the cleanup process's own pid.
	anotherProcess := Owner{Host: me.Host, PID: os.Getpid() + 1, Start: "another-live-process"}
	again, err := s.CloseDeadOwnedSessions(ctx, anotherProcess, 24*time.Hour)
	if err != nil || again != 0 {
		t.Fatalf("cleanup from a second live process closed %d err=%v", again, err)
	}
}

// TestCloseDeadOwnedSessionsIsBounded proves one pass closes at most
// one pass's cap of rows and the next pass continues where it stopped.
func TestCloseDeadOwnedSessionsIsBounded(t *testing.T) {
	old := deadSessionPassRows
	deadSessionPassRows = DeadSessionScanLimit
	t.Cleanup(func() { deadSessionPassRows = old })
	s := openTest(t)
	ctx := context.Background()
	me := CurrentOwner()
	for i := 0; i < DeadSessionScanLimit+5; i++ {
		seedSession(t, s, "dead")
	}
	if _, err := s.pool.Exec(ctx, `
		UPDATE sessions SET owner_host = $1, owner_pid = $2, owner_start = $3
		WHERE title = 'dead'`, me.Host, deadPID, ""); err != nil {
		t.Fatal(err)
	}
	first, err := s.CloseDeadOwnedSessions(ctx, me, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if first != DeadSessionScanLimit {
		t.Fatalf("first cleanup closed %d, want the bounded %d", first, DeadSessionScanLimit)
	}
	rest, err := s.CloseDeadOwnedSessions(ctx, me, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if rest != 5 {
		t.Fatalf("second cleanup closed %d, want the remaining 5", rest)
	}
}

// TestSetSessionOwner refreshes activity and records the identity.
func TestSetSessionOwner(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	id := seedSession(t, s, "owner")
	backdateSession(t, s, id, 2*time.Hour)
	before, err := s.SessionByID(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if time.Since(before.LastActivity) < time.Hour {
		t.Fatalf("backdate did not age the row: %v", before.LastActivity)
	}
	me := CurrentOwner()
	if err := s.SetSessionOwner(ctx, id, me); err != nil {
		t.Fatal(err)
	}
	sess, err := s.SessionByID(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if sess.OwnerHost != me.Host || sess.OwnerPID != me.PID || sess.OwnerStart != me.Start {
		t.Fatalf("stored owner %+v, want %+v", sess, me)
	}
	if time.Since(sess.LastActivity) > time.Minute {
		t.Fatalf("owner update did not refresh activity: %v", sess.LastActivity)
	}
}

// TestCloseDeadOwnedSessionsPassesStaleLiveRows: more than one page of older
// active rows that must never be closed (a live local owner, another host)
// do not hide an abandoned row behind them.
func TestCloseDeadOwnedSessionsPassesStaleLiveRows(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	me := CurrentOwner()
	var dead string
	for i := 0; i < DeadSessionScanLimit+20; i++ {
		id := seedSession(t, s, "live")
		backdateSession(t, s, id, 3*time.Hour)
		owner := me
		if i%2 == 1 {
			owner = Owner{Host: "another-host.example", PID: 1}
		}
		if err := s.SetSessionOwner(ctx, id, owner); err != nil {
			t.Fatal(err)
		}
		backdateSession(t, s, id, 3*time.Hour)
	}
	dead = seedSession(t, s, "dead")
	if err := s.SetSessionOwner(ctx, dead, Owner{Host: me.Host, PID: deadPID}); err != nil {
		t.Fatal(err)
	}
	got, err := s.CloseDeadOwnedSessions(ctx, me, 24*time.Hour)
	if err != nil || got != 1 {
		t.Fatalf("closed %d err=%v, want the one dead row behind %d live ones", got, err, DeadSessionScanLimit+20)
	}
	row, err := s.SessionByID(ctx, dead)
	if err != nil || row.Status != "aborted" {
		t.Fatalf("dead row %+v err=%v", row, err)
	}
	var active int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM sessions WHERE title = 'live' AND status = 'active'`).Scan(&active); err != nil || active != DeadSessionScanLimit+20 {
		t.Fatalf("live rows still active %d err=%v", active, err)
	}
}

// TestCloseDeadOwnedSessionsCappedPassContinues: a pass that hits its row cap
// remembers where it stopped, so the next pass reaches the rows behind it.
func TestCloseDeadOwnedSessionsCappedPassContinues(t *testing.T) {
	old := deadSessionPassRows
	deadSessionPassRows = DeadSessionScanLimit
	t.Cleanup(func() { deadSessionPassRows = old })
	s := openTest(t)
	ctx := context.Background()
	me := CurrentOwner()
	for i := 0; i < DeadSessionScanLimit+10; i++ {
		id := seedSession(t, s, "live")
		if err := s.SetSessionOwner(ctx, id, me); err != nil {
			t.Fatal(err)
		}
		backdateSession(t, s, id, 3*time.Hour)
	}
	dead := seedSession(t, s, "dead")
	if err := s.SetSessionOwner(ctx, dead, Owner{Host: me.Host, PID: deadPID}); err != nil {
		t.Fatal(err)
	}
	first, err := s.CloseDeadOwnedSessions(ctx, me, 24*time.Hour)
	if err != nil || first != 0 {
		t.Fatalf("first pass closed %d err=%v, want 0 (capped before the dead row)", first, err)
	}
	second, err := s.CloseDeadOwnedSessions(ctx, me, 24*time.Hour)
	if err != nil || second != 1 {
		t.Fatalf("second pass closed %d err=%v, want the dead row", second, err)
	}
}
