package store

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
)

// Migration 0027 on a database with sessions and projects: every row stays as it
// was, and no session has a team.
func TestMigration0027KeepsEveryRow(t *testing.T) {
	s := openSchema(t)
	applySchemaUpTo(t, s, 26)
	ctx := context.Background()
	for _, q := range []string{
		`INSERT INTO shared_projects (profile, name, folder) SELECT 'p', 'project ' || i, '/work/p' || i FROM generate_series(1, 20) i`,
		`INSERT INTO sessions (profile, cwd, mode, model, title, status, kind) SELECT 'p', '/work/p' || i % 20, 'code', 'm', 'session ' || i, 'finished', 'code' FROM generate_series(1, 2000) i`,
		`INSERT INTO messages (session_id, seq, role, content, token_estimate) SELECT id, 1, 'user', 'hello', 3 FROM sessions`,
	} {
		if _, err := s.pool.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	names, before := tables(t, s), map[string][]string{}
	for _, name := range names {
		if name != "schema_migrations" {
			before[name] = rowsOf(t, s, name)
		}
	}
	if err := s.migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.VerifySchema(ctx); err != nil {
		t.Fatal(err)
	}
	for name, want := range before {
		if got := rowsOf(t, s, name, "team_id"); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %d rows before, %d after, or another content", name, len(want), len(got))
		}
	}
	var n int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM sessions WHERE team_id IS NOT NULL`).Scan(&n); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	for _, c := range [][2]string{{"teams", "card"}, {"team_runs", "state"}, {"sessions", "team_id"}} {
		if fix := schemaFix(c[0], c[1]); fix != "0027_teams.sql" {
			t.Error(c, fix)
		}
	}
}

func teamStore(t *testing.T) (*Store, SharedProject) {
	t.Helper()
	s := openSchema(t)
	if err := s.migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	p, err := s.CreateSharedProject(context.Background(), "p", "Shop", "/work/shop")
	if err != nil {
		t.Fatal(err)
	}
	return s, p
}

func newTeam(t *testing.T, s *Store, project int64, name string) Team {
	t.Helper()
	team, err := s.CreateTeam(context.Background(), Team{Profile: "p", ProjectID: project, Name: name, ToGeneral: true, Card: []byte(`{"goal":"a page"}`)})
	if err != nil {
		t.Fatal(err)
	}
	return team
}

func teamSession(t *testing.T, s *Store, team Team, title string) string {
	t.Helper()
	ctx := context.Background()
	id, err := s.CreateSession(ctx, NewSession{Profile: "p", CWD: "/work/shop", Mode: "code", Title: title, TeamID: team.ID})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AppendMessage(ctx, id, 1, Message{Role: "user", Content: "build it"}); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestTeamsAreStored(t *testing.T) {
	s, p := teamStore(t)
	ctx := context.Background()
	const secret = "password: hunter2hunter2"
	team, err := s.CreateTeam(ctx, Team{Profile: "p", ProjectID: p.ID, Name: "Weekly numbers", Card: []byte(`{"goal":"` + secret + `"}`)})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(team.Card), "hunter2") || team.ToGeneral || team.General || team.ProjectID != p.ID || team.UpdatedAt.IsZero() {
		t.Errorf("%+v %s", team, team.Card)
	}
	if _, err := s.CreateTeam(ctx, Team{Profile: "p", ProjectID: p.ID, Name: "weekly NUMBERS", Card: []byte(`{}`)}); !errors.Is(err, ErrTeamNameTaken) {
		t.Error("the same name in one project:", err)
	}
	none := newTeam(t, s, 0, "Weekly numbers")
	if _, err := s.CreateTeam(ctx, Team{Profile: "p", Name: "weekly numbers", Card: []byte(`{}`)}); !errors.Is(err, ErrTeamNameTaken) {
		t.Error("the same name without a project:", err)
	}
	lead, err := s.CreateTeam(ctx, Team{Profile: "p", ProjectID: p.ID, Name: "Z lead", General: true, Card: []byte(`{}`)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateTeam(ctx, Team{Profile: "p", ProjectID: p.ID, Name: "Other lead", General: true, Card: []byte(`{}`)}); !errors.Is(err, ErrGeneralTaken) {
		t.Error("two general leads:", err)
	}
	if _, err := s.CreateTeam(ctx, Team{Profile: "p", ProjectID: p.ID + 99, Name: "Lost", Card: []byte(`{}`)}); !errors.Is(err, ErrNoSharedProject) {
		t.Error("a project that is not there:", err)
	}
	if _, err := s.CreateTeam(ctx, Team{Profile: "other", ProjectID: p.ID, Name: "Lost", Card: []byte(`{}`)}); !errors.Is(err, ErrNoSharedProject) {
		t.Error("a project of another profile:", err)
	}
	list, err := s.Teams(ctx, "p")
	if err != nil || len(list) != 3 || list[0].ID != lead.ID || list[2].ProjectID+list[1].ProjectID != p.ID {
		t.Fatalf("%+v %v", list, err)
	}

	saw := team.UpdatedAt
	team.Name, team.ToGeneral = "Numbers", true
	changed, err := s.UpdateTeam(ctx, team, saw)
	if err != nil || changed.Name != "Numbers" || !changed.ToGeneral || !changed.UpdatedAt.After(saw) {
		t.Fatalf("%+v %v", changed, err)
	}
	if _, err := s.UpdateTeam(ctx, team, saw); !errors.Is(err, ErrTeamChanged) {
		t.Error("an old page wrote over a newer card:", err)
	}
	// A team without a conversation can go to another project, and only to one that is there.
	moved := none
	moved.ProjectID = p.ID
	moved.Name = "Moved"
	if moved, err = s.UpdateTeam(ctx, moved, none.UpdatedAt); err != nil || moved.ProjectID != p.ID {
		t.Fatalf("%+v %v", moved, err)
	}
	lost := moved
	lost.ProjectID += 99
	if _, err := s.UpdateTeam(ctx, lost, moved.UpdatedAt); !errors.Is(err, ErrNoSharedProject) {
		t.Error("a project that is not there:", err)
	}
	if _, err := s.pool.Exec(ctx, `INSERT INTO sessions (profile, cwd, mode, model, title, status, kind, team_id) VALUES ('p', '/w', 'code', 'm', 't', 'finished', 'code', $1)`, moved.ID); err != nil {
		t.Fatal(err)
	}
	back := moved
	back.ProjectID = 0
	if _, err := s.UpdateTeam(ctx, back, moved.UpdatedAt); !errors.Is(err, ErrTeamStarted) {
		t.Error("a team with a conversation left its project:", err)
	}
	if _, err := s.UpdateTeam(ctx, Team{ID: team.ID, Profile: "other", Name: "x", Card: []byte(`{}`)}, changed.UpdatedAt); !errors.Is(err, ErrNoTeam) {
		t.Error("another profile:", err)
	}
	if _, err := s.Team(ctx, "other", none.ID); !errors.Is(err, ErrNoTeam) {
		t.Error("another profile:", err)
	}
}

func TestTeamConversationsStayOutOfTheOtherLists(t *testing.T) {
	s, p := teamStore(t)
	ctx := context.Background()
	team := newTeam(t, s, p.ID, "App")
	alone, err := s.CreateSession(ctx, NewSession{Profile: "p", CWD: "/work/shop", Mode: "code", Title: "alone"})
	if err != nil {
		t.Fatal(err)
	}
	id := teamSession(t, s, team, "with the team")
	if sess, err := s.SessionByID(ctx, id); err != nil || sess.TeamID == nil || *sess.TeamID != team.ID {
		t.Fatalf("%+v %v", sess, err)
	}
	if sess, err := s.SessionByID(ctx, alone); err != nil || sess.TeamID != nil {
		t.Fatalf("%+v %v", sess, err)
	}
	only := func(what string, ids []string, err error) {
		t.Helper()
		if err != nil || !reflect.DeepEqual(ids, []string{alone}) {
			t.Errorf("%s: %v %v, want only %s", what, ids, err, alone)
		}
	}
	listed, err := s.NumberedSessions(ctx, "p", nil, "/work/shop", 10, false)
	only("the list", idsOf(listed, func(r ListedSession) string { return r.ID }), err)
	listed, err = s.SessionsOfKind(ctx, "p", KindCode, "", 10)
	only("code", idsOf(listed, func(r ListedSession) string { return r.ID }), err)
	recent, err := s.RecentSessions(ctx, "p", nil, "/work/shop", time.Hour, 5)
	only("resume", idsOf(recent, func(r RecentSession) string { return r.ID }), err)
	project, err := s.SharedProjectSessions(ctx, "p", p.ID, 10)
	only("the project", idsOf(project, func(r Session) string { return r.ID }), err)
	if one, err := s.SharedProject(ctx, "p", p.ID); err != nil || one.Sessions != 1 {
		t.Errorf("%+v %v", one, err)
	}
	if _, latest, ok, err := s.WelcomeRecent(ctx, "p", nil, "/work/shop", 5); err != nil || !ok || latest.Title != "alone" {
		t.Errorf("%+v %v %v", latest, ok, err)
	}
	if one, ok, err := s.FindResumableSession(ctx, "p", nil, "/work/shop", "code", time.Hour); err != nil || !ok || one.ID != alone {
		t.Errorf("%+v %v", one, err)
	}
	teams, err := s.TeamSessions(ctx, "p", 10)
	if err != nil || len(teams) != 1 || teams[0].ID != id || *teams[0].TeamID != team.ID || teams[0].Run.Status != "" || teams[0].Line != nil {
		t.Fatalf("%+v %v", teams, err)
	}
	// What somebody clears in a folder is what the list shows there.
	if counts, err := s.ClearSessionHistory(ctx, "p", nil, "/work/shop", false, false); err != nil || counts.Sessions != 1 {
		t.Fatalf("%+v %v", counts, err)
	}
	if _, err := s.SessionByID(ctx, id); err != nil {
		t.Error("the conversation of the team was cleared too:", err)
	}
	if counts, err := s.ClearSessionHistory(ctx, "p", nil, "", true, false); err != nil || counts.Sessions != 1 {
		t.Fatalf("%+v %v", counts, err)
	}
}

func idsOf[T any](rows []T, id func(T) string) []string {
	var out []string
	for _, r := range rows {
		out = append(out, id(r))
	}
	return out
}

func TestDeletingATeamAndAProjectWithTeams(t *testing.T) {
	s, p := teamStore(t)
	ctx := context.Background()
	app, texts := newTeam(t, s, p.ID, "App"), newTeam(t, s, p.ID, "Texts")
	one, two := teamSession(t, s, app, "one"), teamSession(t, s, app, "two")
	kept := teamSession(t, s, texts, "kept")
	if err := s.SetTeamRun(ctx, TeamRun{SessionID: one, Turn: 1, Status: "done", State: []byte(`{}`), StartedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	err := s.DeleteSharedProject(ctx, "p", p.ID)
	var teams *ProjectTeamsError
	if !errors.As(err, &teams) || strings.Join(teams.Names, "+") != "App+Texts" {
		t.Fatal("a project with teams:", err)
	}
	// A folder that another project wants is not free while a team is in it.
	if _, err := s.pool.Exec(ctx, `UPDATE shared_projects SET name = '' WHERE id = $1`, p.ID); err != nil {
		t.Fatal(err)
	}
	other, err := s.CreateSharedProject(ctx, "p", "Other", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateSharedProject(ctx, "p", other.ID, SharedProjectChange{Folder: ptr("/work/shop")}); !errors.Is(err, ErrSharedFolderTaken) {
		t.Error("the folder of a project with teams:", err)
	}
	if list, err := s.SharedProjects(ctx, "p"); err != nil || len(list) != 2 {
		t.Errorf("a folder with only teams is a project: %+v %v", list, err)
	}

	if got, err := s.Team(ctx, "p", app.ID); err != nil || got.Sessions != 2 {
		t.Errorf("%+v %v", got, err)
	}
	if _, err := s.DeleteTeam(ctx, "other", app.ID); !errors.Is(err, ErrNoTeam) {
		t.Error("another profile:", err)
	}
	gone, err := s.DeleteTeam(ctx, "p", app.ID)
	if err != nil || len(gone) != 2 {
		t.Fatal(gone, err)
	}
	for _, id := range []string{one, two} {
		if _, err := s.SessionByID(ctx, id); !errors.Is(err, ErrSessionNotFound) {
			t.Error(id, err)
		}
	}
	if _, err := s.SessionByID(ctx, kept); err != nil {
		t.Error("the conversation of another team is gone:", err)
	}
	if n := len(rowsOf(t, s, "team_runs")); n != 0 {
		t.Error(n, "runs are left")
	}
	if _, err := s.DeleteTeam(ctx, "p", texts.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteSharedProject(ctx, "p", p.ID); err != nil {
		t.Error("without teams:", err)
	}
}

func TestTeamRunsAndReports(t *testing.T) {
	s, p := teamStore(t)
	ctx := context.Background()
	app, texts := newTeam(t, s, p.ID, "App"), newTeam(t, s, p.ID, "Texts")
	silent, err := s.CreateTeam(ctx, Team{Profile: "p", ProjectID: p.ID, Name: "Silent", Card: []byte(`{}`)})
	if err != nil {
		t.Fatal(err)
	}
	outside := newTeam(t, s, 0, "Outside")
	first := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
	n := 0
	run := func(id string, turn int, status, report string, over bool) {
		t.Helper()
		n++
		r := TeamRun{SessionID: id, Turn: turn, Status: status, Report: report, StartedAt: first,
			State: []byte(fmt.Sprintf(`{"line":{"working":%d},"why":"api_key=sk-abcdefghijklmnopqrstuvwx1234"}`, n))}
		if end := first.Add(time.Duration(n) * time.Minute); over {
			r.EndedAt = &end
		}
		if err := s.SetTeamRun(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	appID := teamSession(t, s, app, "the page")
	run(appID, 1, "works", "", false)
	run(appID, 1, "done", "the old page", true)
	run(appID, 2, "done", "the new page, password: hunter2hunter2", true)
	run(teamSession(t, s, texts, "the text"), 1, "done", "the text", true)
	run(teamSession(t, s, texts, "more"), 1, "works", "", false)
	run(teamSession(t, s, silent, "hidden"), 1, "done", "not for the general lead", true)
	run(teamSession(t, s, outside, "far"), 1, "done", "no project", true)

	runs, err := s.TeamRuns(ctx, appID)
	if err != nil || len(runs) != 2 || runs[0].Report != "the old page" || runs[1].Turn != 2 || !runs[0].StartedAt.Equal(first) {
		t.Fatalf("%+v %v", runs, err)
	}
	for _, r := range runs {
		if strings.Contains(string(r.State), "sk-abc") || strings.Contains(r.Report, "hunter2") {
			t.Errorf("a secret was stored: %s %s", r.State, r.Report)
		}
	}
	list, err := s.TeamSessions(ctx, "p", 10)
	if err != nil || len(list) != 5 {
		t.Fatalf("%+v %v", list, err)
	}
	for _, one := range list {
		if one.ID == appID && (one.Run.Turn != 2 || string(one.Line) != `{"working": 3}`) {
			t.Errorf("%+v %s", one.Run, one.Line)
		}
	}
	names := func(project int64, name string, want ...string) {
		t.Helper()
		reports, err := s.TeamReports(ctx, "p", project, name, 10)
		var got []string
		for _, r := range reports {
			got = append(got, r.Team+": "+strings.Split(r.Report, ",")[0])
		}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("reports of %q: %q %v, want %q", name, got, err, want)
		}
	}
	names(p.ID, "", "Texts: the text", "App: the new page")
	names(p.ID, "app", "App: the new page", "App: the old page")
	names(p.ID, "Silent")
	names(0, "", "Outside: no project")

	// A general lead is found by the conversations that it follows, sent or planned.
	over, err := s.CreateTeam(ctx, Team{Profile: "p", ProjectID: p.ID, General: true, Name: "Over all", Card: []byte(`{}`)})
	if err != nil {
		t.Fatal(err)
	}
	overID := teamSession(t, s, over, "advice")
	state := fmt.Sprintf(`{"line":{},"sent":[{"team":"App","session_id":%q}],"plan":{"rows":[{"session_id":"planned"}]}}`, appID)
	if err := s.SetTeamRun(ctx, TeamRun{SessionID: overID, Turn: 1, Status: "over", State: []byte(state), StartedAt: first}); err != nil {
		t.Fatal(err)
	}
	// Another conversation of a team that reports to it comes back in its newest one.
	alone, quiet, newest := teamSession(t, s, texts, "on its own"), teamSession(t, s, silent, "quiet"), teamSession(t, s, over, "newest")
	if _, err := s.pool.Exec(ctx, `UPDATE sessions SET last_activity_at = now() + interval '1 hour' WHERE id = $1::uuid`, newest); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{appID: overID, "planned": overID, alone: newest, quiet: "", overID: "", "nobody": ""} {
		if got, err := s.GeneralOf(ctx, "p", id); err != nil || got != want {
			t.Errorf("the general lead of %q: %q %v", id, got, err)
		}
	}
	if got, err := s.GeneralOf(ctx, "other", appID); err != nil || got != "" {
		t.Errorf("another profile sees it: %q %v", got, err)
	}

	// A new answer to the last message takes its run away.
	if _, err := s.DeleteRegenerateTail(ctx, "p", appID); err != nil {
		t.Fatal(err)
	}
	if runs, err := s.TeamRuns(ctx, appID); err != nil || len(runs) != 0 {
		t.Errorf("%+v %v", runs, err)
	}
}

// A project that is deleted while somebody makes a team in it: one of them is told why.
func TestDeletingAProjectWhileATeamIsMade(t *testing.T) {
	s, _ := teamStore(t)
	ctx := context.Background()
	for i := range 20 {
		p, err := s.CreateSharedProject(ctx, "p", fmt.Sprintf("Project %d", i), "")
		if err != nil {
			t.Fatal(err)
		}
		made := make(chan error)
		go func() {
			_, err := s.CreateTeam(ctx, Team{Profile: "p", ProjectID: p.ID, Name: "App", Card: []byte(`{}`)})
			made <- err
		}()
		gone := s.DeleteSharedProject(ctx, "p", p.ID)
		add := <-made
		var teams *ProjectTeamsError
		switch {
		case gone == nil && errors.Is(add, ErrNoSharedProject):
		case add == nil && errors.As(gone, &teams):
		default:
			t.Fatalf("delete: %v, team: %v", gone, add)
		}
	}
}

// The notes can be taken out alone. The next start puts them back and does not say that
// the schema went down.
func TestUpdatedAfterTheNotesWereTakenOut(t *testing.T) {
	s, _ := teamStore(t)
	ctx := context.Background()
	for _, q := range []string{`ALTER TABLE shared_projects DROP COLUMN notes`, `DELETE FROM schema_migrations WHERE version = 26`} {
		if _, err := s.pool.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if got := s.Updated(); got != "The database was updated for this version of Konsolai." {
		t.Error(got)
	}
}
