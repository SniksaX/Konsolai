package memory

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/tools"
)

type flaky struct {
	fake
	err error
}

func (f *flaky) NextSeq(ctx context.Context, id string) (int, error) {
	if f.err != nil {
		return 0, fmt.Errorf("store: next seq: %w", f.err)
	}
	return f.fake.NextSeq(ctx, id)
}

func send(g *Guard, text string) {
	_ = NewRecorder(g, "s", "").Message(context.Background(), llm.Message{Role: llm.RoleUser, Content: text})
}

func TestTransientErrorPausesAndResumes(t *testing.T) {
	for name, transient := range map[string]error{
		"timeout":  context.DeadlineExceeded,
		"shutdown": &pgconn.PgError{Code: "57P01"},
	} {
		t.Run(name, func(t *testing.T) {
			f := &flaky{}
			var failures []error
			resumed := 0
			g := NewGuard(f, func(err error) { failures = append(failures, err) })
			g.SetOnResume(func() { resumed++ })
			now := time.Now()
			g.now = func() time.Time { return now }

			f.err = transient
			send(g, "lost")
			var paused *config.HistoryPausedError
			if len(failures) != 1 || !errors.As(failures[0], &paused) || !g.Disabled() || f.closed {
				t.Fatalf("failures %v disabled %v closed %v", failures, g.Disabled(), f.closed)
			}
			// A second failed try waits longer and does not report again.
			now = now.Add(firstPause)
			send(g, "lost too")
			now = now.Add(firstPause)
			if len(failures) != 1 || !g.Disabled() {
				t.Fatalf("failures %d disabled %v", len(failures), g.Disabled())
			}
			f.err = nil
			now = now.Add(firstPause)
			send(g, "stored")
			if f.msgs != 1 || g.Disabled() || resumed != 1 {
				t.Fatalf("msgs %d disabled %v resumed %d", f.msgs, g.Disabled(), resumed)
			}
		})
	}
}

func TestPermanentErrorDisables(t *testing.T) {
	for name, permanent := range map[string]error{
		"schema": &store.SchemaError{Table: "a", Column: "b"},
		"auth":   &pgconn.PgError{Code: "28P01"},
		"column": &pgconn.PgError{Code: "42703"},
	} {
		t.Run(name, func(t *testing.T) {
			f := &flaky{err: permanent}
			g := NewGuard(f, nil)
			g.now = func() time.Time { return time.Now().Add(time.Hour) }
			send(g, "x")
			if !g.Disabled() || !f.closed {
				t.Fatalf("disabled %v closed %v", g.Disabled(), f.closed)
			}
		})
	}
}

func TestRejectedRowDoesNotPause(t *testing.T) {
	f := &flaky{err: &pgconn.PgError{Code: "23503"}}
	g := NewGuard(f, nil)
	send(g, "for a deleted session")
	if g.Disabled() || f.closed {
		t.Fatal("one rejected row stopped the history")
	}
}

type changeStore struct {
	fake
	err, touchErr error
}

func (c *changeStore) RecordFileChange(ctx context.Context, in store.FileChangeIn) error {
	if c.err != nil {
		return c.err
	}
	return c.fake.RecordFileChange(ctx, in)
}

func (c *changeStore) TouchSession(context.Context, string) error { return c.touchErr }

// TestFileChangeReportsALostRecord: the sandbox writes a file only after its
// change is recorded, so it must learn when the history did not take it. No
// history, or a paused one, is not an error: edit_file writes then too.
func TestFileChangeReportsALostRecord(t *testing.T) {
	record := func(g *Guard, id string) error {
		return NewRecorder(g, id, "").FileChange(context.Background(), tools.FileChange{Path: "a.go"})
	}
	if err := record(NewGuard(nil, nil), "s"); err != nil {
		t.Errorf("no history: %v", err)
	}
	rejected := &pgconn.PgError{Code: "22021"}
	s := &changeStore{err: rejected}
	g := NewGuard(s, nil)
	if err := record(g, ""); err != nil {
		t.Errorf("a turn without a session: %v", err)
	}
	for range 2 {
		if err := record(g, "s"); !errors.Is(err, rejected) || g.Disabled() {
			t.Errorf("a rejected row: %v, disabled %v", err, g.Disabled())
		}
	}
	s.err = context.DeadlineExceeded
	if err := record(g, "s"); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("a failed write: %v", err)
	}
	if err := record(g, "s"); err != nil || !g.Disabled() {
		t.Errorf("a paused history: %v, disabled %v", err, g.Disabled())
	}
	// The change itself was stored.
	s = &changeStore{touchErr: context.DeadlineExceeded}
	if err := record(NewGuard(s, nil), "s"); err != nil || s.files != 1 {
		t.Errorf("a failed time stamp: %v, files %d", err, s.files)
	}
}
