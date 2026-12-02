package web_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/web"
)

// preOwnerSessions is a session service whose pre-owner scan and close are
// scripted, so the web startup cleanup can be tested without backdating a real
// row. All other reads go to the embedded in-memory backend.
type preOwnerSessions struct {
	session.Service
	row    store.Session
	closed []string
}

func (s *preOwnerSessions) UnknownOwnerActiveSessions(context.Context, string, time.Time) ([]store.UnknownOwnerSession, error) {
	return []store.UnknownOwnerSession{{ID: s.row.ID, CWD: s.row.CWD, LastActivity: s.row.LastActivity}}, nil
}

func (s *preOwnerSessions) CloseSessionsAborted(_ context.Context, ids []string) (int64, error) {
	s.closed = append(s.closed, ids...)
	if s.row.Status == "active" {
		s.row.Status = "aborted"
	}
	return int64(len(ids)), nil
}

func (s *preOwnerSessions) NumberedSessions(ctx context.Context, profile string, projectID *int64, cwd string, limit int, hereOnly bool) ([]store.ListedSession, error) {
	return []store.ListedSession{{Session: s.row}}, nil
}

// TestWebReapsLocalPreOwnerSession pins WEB-19 B5 on the web startup path: a
// pre-owner active session of this profile and project root is closed after the
// short threshold, and the page no longer shows it as active.
func TestWebReapsLocalPreOwnerSession(t *testing.T) {
	root := t.TempDir()
	svc := &preOwnerSessions{
		Service: session.NewMemory(session.MemoryOptions{}),
		row: store.Session{
			ID: "pre-owner-session", Profile: "p", CWD: filepath.Join(root, "shop"), Mode: "build",
			Model: "test", Title: "old session", Status: "active",
			LastActivity: time.Now().Add(-2 * time.Hour),
		},
	}
	var log strings.Builder
	srv, err := web.New(web.Options{
		Sessions:          svc,
		CWD:               filepath.Join(root, "shop"),
		Profile:           "p",
		Version:           "test",
		History:           "not-saved",
		Approval:          "ask",
		Models:            []web.Model{{Name: "main", Model: "test"}},
		Owner:             store.CurrentOwner(),
		OtherKonsolaiLive: func() bool { return false },
		LogWriter:         &log,
	})
	if err != nil {
		t.Fatal(err)
	}
	if closed := srv.ReapDeadSessions(context.Background()); closed != 1 {
		t.Fatalf("startup cleanup closed %d rows, want the local pre-owner row", closed)
	}
	if !strings.Contains(log.String(), "closed 1 session(s) left active by a dead process") {
		t.Fatalf("cleanup log %q", log.String())
	}
	httpSrv := httptest.NewServer(srv.Handler())
	t.Cleanup(httpSrv.Close)
	t.Cleanup(srv.Shutdown)
	browser := approvalExchange(t, srv, httpSrv.URL)
	a := &approvalServer{t: t, base: httpSrv.URL, browser: browser, srv: srv}
	var list struct {
		Projects []struct {
			Sessions []struct {
				ID     string `json:"id"`
				Status string `json:"status"`
			} `json:"sessions"`
		} `json:"projects"`
	}
	e2eGetJSON(t, a, "/api/sessions", &list)
	found := false
	for _, project := range list.Projects {
		for _, row := range project.Sessions {
			if row.ID == "pre-owner-session" {
				found = true
				if row.Status != "aborted" {
					t.Fatalf("the page still shows the stale session as %q", row.Status)
				}
			}
		}
	}
	if !found {
		t.Fatal("the reaped session is missing from /api/sessions")
	}
}

// TestWebReapSkipsWhenAnotherKonsolaiLives keeps the live-process guard: with
// another live Konsolai process the short threshold does not apply.
func TestWebReapSkipsWhenAnotherKonsolaiLives(t *testing.T) {
	root := t.TempDir()
	svc := &preOwnerSessions{
		Service: session.NewMemory(session.MemoryOptions{}),
		row: store.Session{ID: "pre-owner-session", Profile: "p", CWD: filepath.Join(root, "shop"),
			Mode: "build", Model: "test", Title: "old", Status: "active", LastActivity: time.Now().Add(-2 * time.Hour)},
	}
	srv, err := web.New(web.Options{
		Sessions: svc, CWD: filepath.Join(root, "shop"), Profile: "p", Version: "test", History: "not-saved",
		Approval: "ask", Models: []web.Model{{Name: "main", Model: "test"}}, Owner: store.CurrentOwner(),
		OtherKonsolaiLive: func() bool { return true }, LogWriter: &strings.Builder{},
	})
	if err != nil {
		t.Fatal(err)
	}
	if closed := srv.ReapDeadSessions(context.Background()); closed != 0 {
		t.Fatalf("cleanup closed %d rows while another Konsolai process lives", closed)
	}
	if svc.row.Status != "active" {
		t.Fatalf("row status %q, want active", svc.row.Status)
	}
	_ = http.MethodGet
}
