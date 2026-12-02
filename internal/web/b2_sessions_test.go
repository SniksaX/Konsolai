package web_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/testsupport"
	"github.com/SniksaX/Konsolai/internal/web"
)

// b2GetProjects GETs /api/sessions through the real browser client.
func b2GetProjects(t *testing.T, a *approvalServer) []struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Sessions []struct {
		ID string `json:"id"`
	} `json:"sessions"`
} {
	t.Helper()
	var list struct {
		Projects []struct {
			ID       string `json:"id"`
			Name     string `json:"name"`
			Sessions []struct {
				ID string `json:"id"`
			} `json:"sessions"`
		} `json:"projects"`
	}
	e2eGetJSON(t, a, "/api/sessions", &list)
	return list.Projects
}

// TestSessionCreationAttachesProject pins B2's root cause: the row the web
// server creates before the turn routes must already carry the same project the
// terminal path attaches, so the running session never falls into a catch-all
// group.
func TestSessionCreationAttachesProject(t *testing.T) {
	want := int64(4242)
	server := startApprovalServerTuned(t, func(opts *web.Options) {
		opts.ProjectID = func(context.Context, string) *int64 { return &want }
	}, approvalPlan("write a file", []string{"a.txt"}, nil), testsupport.Assistant(testsupport.ToolCall("w1", "write_file", `{"path":"a.txt","content":"hello"}`)), testsupport.FinishCall())
	turnID := server.postTurn("write a.txt", "")
	stream := server.openEvents()
	_, frame := stream.collectUntilQuestion()
	server.answerQuestion(turnID, frame.question(t).QuestionID, "approve")
	assertTurnEnd(t, stream.collectUntilClosed(), 0, "finished")
	rows, err := server.sessions.NumberedSessions(context.Background(), "web-approval", nil, server.projectDir, 10, false)
	if err != nil || len(rows) != 1 {
		t.Fatalf("stored sessions: %v %d", err, len(rows))
	}
	row, err := server.sessions.SessionByID(context.Background(), rows[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if row.ProjectID == nil || *row.ProjectID != want {
		t.Fatalf("new session project %v, want %d (the web row is created without its project)", row.ProjectID, want)
	}
}

// TestSessionsGroupProjectsAndOther pins the sidebar groups: project sessions
// group by project with a disambiguated basename suffix, a session with no
// project lands in "Other", and no catch-all "all" group exists. The suffix
// never prints the user's home directory literally.
func TestSessionsGroupProjectsAndOther(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	outside := filepath.Join(t.TempDir(), "shop")
	inside := filepath.Join(home, "demo", "shop")
	for _, dir := range []string{inside, outside, t.TempDir()} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	cwd := outside
	server := startApprovalServerTuned(t, func(opts *web.Options) {
		svc := opts.Sessions
		projectA, err := svc.UpsertProject(context.Background(), inside, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		projectB, err := svc.UpsertProject(context.Background(), outside, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.CreateSession(context.Background(), store.NewSession{
			Profile: opts.Profile, ProjectID: &projectA, CWD: inside, Mode: "build", Model: "test", Title: "inside",
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.CreateSession(context.Background(), store.NewSession{
			Profile: opts.Profile, ProjectID: &projectB, CWD: outside, Mode: "build", Model: "test", Title: "outside",
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.CreateSession(context.Background(), store.NewSession{
			Profile: opts.Profile, CWD: cwd, Mode: "answer", Model: "test", Title: "no project",
		}); err != nil {
			t.Fatal(err)
		}
	})
	_ = cwd
	projects := b2GetProjects(t, server)
	names := map[string]string{}
	other := ""
	for _, project := range projects {
		names[project.ID] = project.Name
		if project.Name == "Other" {
			other = project.ID
		}
		if project.Name == "all" {
			t.Fatalf("the catch-all group is still shown: %+v", projects)
		}
	}
	if other == "" {
		t.Fatalf("no Other group for the session without a project: %+v", projects)
	}
	var suffixes []string
	for id, name := range names {
		if id == other {
			continue
		}
		suffixes = append(suffixes, name)
	}
	want := map[string]bool{
		"shop · " + filepath.Dir(outside): true,
		"shop · ~/demo":                   true,
	}
	for _, suffix := range suffixes {
		if !want[suffix] {
			t.Fatalf("project group name %q, want one of %v", suffix, want)
		}
	}
	if len(suffixes) != 2 {
		t.Fatalf("project groups %v, want 2", suffixes)
	}
	for _, name := range names {
		if len(name) > 0 && name[0] == '/' {
			t.Fatalf("group name %q shows an absolute home path", name)
		}
	}
}

// TestSessionsGroupProjectsPostgres is the same grouping over the Postgres
// session service (skips without KONSOLAI_TEST_DATABASE_URL).
func TestSessionsGroupProjectsPostgres(t *testing.T) {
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
	svc := session.NewPostgres(st)
	home := t.TempDir()
	t.Setenv("HOME", home)
	profileName := e2eUniqueName("web-b2")
	outside := filepath.Join(t.TempDir(), "shop")
	inside := filepath.Join(home, "demo", "shop")
	for _, dir := range []string{inside, outside} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	projectA, err := svc.UpsertProject(ctx, inside, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	projectB, err := svc.UpsertProject(ctx, outside, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, ns := range []store.NewSession{
		{Profile: profileName, ProjectID: &projectA, CWD: inside, Mode: "build", Model: "test", Title: "inside"},
		{Profile: profileName, ProjectID: &projectB, CWD: outside, Mode: "build", Model: "test", Title: "outside"},
		{Profile: profileName, CWD: outside, Mode: "answer", Model: "test", Title: "no project"},
	} {
		if _, err := svc.CreateSession(ctx, ns); err != nil {
			t.Fatal(err)
		}
	}
	srv, err := web.New(web.Options{Sessions: svc, CWD: outside, Profile: profileName, Version: "test",
		History: "saved", Approval: "ask", Models: []web.Model{{Name: "main", Model: "test"}}})
	if err != nil {
		t.Fatal(err)
	}
	httpSrv := httptest.NewServer(srv.Handler())
	t.Cleanup(httpSrv.Close)
	t.Cleanup(srv.Shutdown)
	browser := approvalExchange(t, srv, httpSrv.URL)
	a := &approvalServer{t: t, base: httpSrv.URL, browser: browser, projectDir: outside, srv: srv}
	projects := b2GetProjects(t, a)
	found := map[string]bool{}
	for _, project := range projects {
		if project.Name == "Other" {
			found["other"] = true
		}
		if project.Name == "shop · ~/demo" || project.Name == "shop · "+filepath.Dir(outside) {
			found["project"] = true
		}
	}
	if !found["other"] || !found["project"] {
		t.Fatalf("Postgres groups %+v", projects)
	}
	if _, err := http.Get(httpSrv.URL + "/api/sessions"); err == nil {
		t.Log("sanity: the plain path is refused by the cookie check in other tests")
	}
}
