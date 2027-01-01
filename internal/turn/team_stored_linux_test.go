package turn

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/team"
)

// brokenMessages is a history that does not answer when the messages are read.
type brokenMessages struct{ *teamsService }

func (brokenMessages) LoadMessages(context.Context, string) ([]store.Message, error) {
	return nil, errors.New("timeout")
}

// The number of a run is that of its message. When nobody can count the messages, the run
// does not write over an earlier one.
func TestRunWithoutANumberIsNotStored(t *testing.T) {
	stored := func(svc session.Service, pause bool) {
		t.Helper()
		r := &Runner{Mem: memory.NewGuardService(svc, nil)}
		id := newChat(t, svc, "x")
		if pause {
			r.Mem.Fail(errors.New("timeout"))
		}
		l := r.beginTeamLog(t.Context(), Request{Team: &TeamRun{Stored: true}}, teamTurn{sessionID: id})
		r.Mem = memory.NewGuardService(svc, nil) // the database answers again
		b := team.Board{}
		b.Line.State = team.RunOver
		l.finish(b, "The second report.")
	}
	svc := newTeamsService(t)
	stored(svc, false)
	if len(svc.runs) != 1 || svc.runs[0].Turn != 1 {
		t.Fatalf("the first run: %+v", svc.runs)
	}
	stored(svc, true)
	stored(brokenMessages{svc}, false)
	if len(svc.runs) != 1 {
		t.Errorf("stored without a number: %+v", svc.runs[1:])
	}
}

// oldSessions has some conversations. The retention deletes those in old.
type oldSessions struct {
	session.Service
	all map[string]store.Session
	old []string
}

func (s *oldSessions) SessionByID(_ context.Context, id string) (store.Session, error) {
	if one, ok := s.all[id]; ok {
		return one, nil
	}
	return store.Session{}, session.ErrSessionNotFound
}

func (s *oldSessions) PruneIfDue(context.Context, int) error {
	for _, id := range s.old {
		delete(s.all, id)
	}
	return nil
}

func TestRunsOnDiskGoWithTheirConversation(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	ctx, id := t.Context(), int64(7)
	svc := &oldSessions{all: map[string]store.Session{}, old: []string{"old"}}
	if err := Prune(ctx, svc, 90); err != nil {
		t.Fatal("without a run:", err)
	}
	for _, name := range []string{"old", "new", "other-database"} {
		if err := os.MkdirAll(filepath.Join(TeamSessionDir(name), "copy"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	svc.all["old"] = store.Session{ID: "old", Profile: "p", TeamID: &id}
	svc.all["new"] = store.Session{ID: "new", Profile: "p", TeamID: &id}

	lock, err := team.LockFile(filepath.Join(TeamSessionDir("new"), "lock"))
	if err != nil {
		t.Fatal(err)
	}
	for profile, want := range map[string]bool{"p": true, "q": false} {
		if busy, err := TeamsKeepHistory(ctx, svc, profile); busy != want || err != nil {
			t.Errorf("at work, profile %s: %v %v", profile, busy, err)
		}
	}
	lock.Close()
	if busy, err := TeamsAtWork(ctx, svc); len(busy) != 0 || err != nil {
		t.Error("nobody works:", busy, err)
	}

	if err := Prune(ctx, svc, 90); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]bool{"old": false, "new": true, "other-database": true} {
		if _, err := os.Stat(TeamSessionDir(name)); (err == nil) != want {
			t.Errorf("the run of %s is there: %v", name, err == nil)
		}
	}
}
