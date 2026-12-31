package commands

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/interaction/fake"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/result"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/team"
	"github.com/SniksaX/Konsolai/internal/turn"
)

// historyManageEnv builds one command Env over an in-memory session service and
// a scripted interactor, so every confirmation is recorded and deterministic.
func historyManageEnv(t *testing.T, cwd string, svc session.Service, answers ...interaction.Answer) (*Env, *bytes.Buffer, *bytes.Buffer, *fake.Interactor) {
	t.Helper()
	var out, errb bytes.Buffer
	asker := fake.New(answers...)
	env := &Env{
		Profile:    config.Profile{Name: "p1"},
		Mem:        memory.NewGuardService(svc, nil),
		Cwd:        cwd,
		Out:        &out,
		Err:        &errb,
		Version:    "test",
		Interactor: asker,
	}
	return env, &out, &errb, asker
}

// historyManageSession creates one session with one user message.
func historyManageSession(t *testing.T, svc session.Service, profile string, pid *int64, cwd, title string) string {
	t.Helper()
	ctx := context.Background()
	id, err := svc.CreateSession(ctx, store.NewSession{
		Profile: profile, ProjectID: pid, CWD: cwd, Mode: "answer", Model: "test", Title: title,
	})
	if err != nil {
		t.Fatal(err)
	}
	seq, err := svc.NextSeq(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.AppendMessage(ctx, id, seq, store.Message{Role: "user", Content: "hello"}); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestHistoryManageDataListingFormsAreNotHandled(t *testing.T) {
	env, _, _, _ := historyManageEnv(t, t.TempDir(), session.NewMemory(session.MemoryOptions{}))
	for _, args := range [][]string{nil, {}, {"5"}, {"--here"}} {
		if _, handled, err := historyManageData(context.Background(), env, args); handled || err != nil {
			t.Fatalf("args %v handled=%v err=%v", args, handled, err)
		}
	}
}

func TestHistoryDeleteCommand(t *testing.T) {
	t.Run("approve deletes and reports counts", func(t *testing.T) {
		svc := session.NewMemory(session.MemoryOptions{})
		cwd := t.TempDir()
		historyManageSession(t, svc, "p1", nil, cwd, "target session")
		historyManageSession(t, svc, "p1", nil, cwd, "other session")
		// The numbered list is newest-first; resolve the ids from the same list
		// the command uses instead of guessing a tie in creation timestamps.
		rows, err := svc.NumberedSessions(context.Background(), "p1", nil, cwd, 50, false)
		if err != nil || len(rows) != 2 {
			t.Fatalf("sessions %d err %v", len(rows), err)
		}
		newer, older := rows[0], rows[1]
		env, _, _, asker := historyManageEnv(t, cwd, svc, interaction.Answer{Choice: interaction.ChoiceApprove})

		res, handled, err := historyManageData(context.Background(), env, []string{"delete", "2"})
		if err != nil || !handled {
			t.Fatalf("handled=%v err=%v", handled, err)
		}
		if res.ExitCode != 0 {
			t.Fatalf("exit %d: %+v", res.ExitCode, res.Items)
		}
		text := resultText(res)
		if !strings.Contains(text, "deleted session 2 (1 messages, 0 actions, 0 file changes)") {
			t.Fatalf("notice %q", text)
		}
		questions := asker.Questions()
		if len(questions) != 1 || questions[0].Kind != interaction.SetConfirm ||
			!strings.Contains(questions[0].Title, "delete session 2: "+older.Title+"? this cannot be undone") {
			t.Fatalf("questions %+v", questions)
		}
		if asker.Resets() != 1 {
			t.Fatalf("resets %d", asker.Resets())
		}
		if _, err := svc.SessionByID(context.Background(), older.ID); err == nil {
			t.Fatal("deleted session still resolves")
		}
		if _, err := svc.SessionByID(context.Background(), newer.ID); err != nil {
			t.Fatalf("other session: %v", err)
		}
	})

	t.Run("reject cancels without a side effect", func(t *testing.T) {
		svc := session.NewMemory(session.MemoryOptions{})
		cwd := t.TempDir()
		id := historyManageSession(t, svc, "p1", nil, cwd, "keep me")
		env, _, _, asker := historyManageEnv(t, cwd, svc, interaction.Answer{Choice: interaction.ChoiceReject})
		res, handled, err := historyManageData(context.Background(), env, []string{"delete", "1"})
		if err != nil || !handled {
			t.Fatalf("handled=%v err=%v", handled, err)
		}
		if res.ExitCode != 3 || !strings.Contains(resultText(res), "canceled") {
			t.Fatalf("exit %d items %+v", res.ExitCode, res.Items)
		}
		if _, err := svc.SessionByID(context.Background(), id); err != nil {
			t.Fatalf("rejected delete removed the session: %v", err)
		}
		if len(asker.Questions()) != 1 {
			t.Fatalf("questions %+v", asker.Questions())
		}
	})

	t.Run("interactor failure keeps the session", func(t *testing.T) {
		svc := session.NewMemory(session.MemoryOptions{})
		cwd := t.TempDir()
		id := historyManageSession(t, svc, "p1", nil, cwd, "keep me")
		env, _, _, asker := historyManageEnv(t, cwd, svc)
		asker.ScriptError(errors.New("prompt failed"))
		res, _, _ := historyManageData(context.Background(), env, []string{"delete", "1"})
		if res.ExitCode != 1 {
			t.Fatalf("exit %d", res.ExitCode)
		}
		if _, err := svc.SessionByID(context.Background(), id); err != nil {
			t.Fatalf("failed confirmation removed the session: %v", err)
		}
	})

	t.Run("usage and missing sessions", func(t *testing.T) {
		svc := session.NewMemory(session.MemoryOptions{})
		cwd := t.TempDir()
		historyManageSession(t, svc, "p1", nil, cwd, "only")
		env, _, _, _ := historyManageEnv(t, cwd, svc, interaction.Answer{Choice: interaction.ChoiceApprove})
		for _, args := range [][]string{{"delete"}, {"delete", "abc"}, {"delete", "1", "2"}} {
			res, handled, _ := historyManageData(context.Background(), env, args)
			if !handled || res.ExitCode != 2 {
				t.Fatalf("args %v exit %d handled %v", args, res.ExitCode, handled)
			}
		}
		res, _, _ := historyManageData(context.Background(), env, []string{"delete", "9"})
		if res.ExitCode != 1 || !strings.Contains(resultText(res), "no such session") {
			t.Fatalf("missing session exit %d items %+v", res.ExitCode, res.Items)
		}
		if _, err := svc.SessionByID(context.Background(), "mem-1"); err != nil {
			t.Fatalf("session removed by a usage/missing error: %v", err)
		}
	})

	t.Run("no session store", func(t *testing.T) {
		env, _, _, _ := historyManageEnv(t, t.TempDir(), session.NewMemory(session.MemoryOptions{}))
		env.Mem = memory.NewGuard(nil, nil)
		res, handled, _ := historyManageData(context.Background(), env, []string{"delete", "1"})
		if !handled || res.ExitCode != 1 || !strings.Contains(resultText(res), "memory is not configured") {
			t.Fatalf("exit %d items %+v", res.ExitCode, res.Items)
		}
	})
}

func TestHistoryClearCommand(t *testing.T) {
	projectCwd := func(t *testing.T) string {
		t.Helper()
		root := t.TempDir()
		if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
			t.Fatal(err)
		}
		return root
	}

	t.Run("project scope clears only the project", func(t *testing.T) {
		root := projectCwd(t)
		svc := session.NewMemory(session.MemoryOptions{})
		ctx := context.Background()
		pid, err := svc.UpsertProject(ctx, root, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		target := historyManageSession(t, svc, "p1", &pid, root, "project session")
		outsideDir := t.TempDir()
		outside := historyManageSession(t, svc, "p1", nil, outsideDir, "outside session")
		env, _, _, asker := historyManageEnv(t, root, svc, interaction.Answer{Choice: interaction.ChoiceApprove})

		res, handled, err := historyManageData(ctx, env, []string{"clear", "--project"})
		if err != nil || !handled {
			t.Fatalf("handled=%v err=%v", handled, err)
		}
		if res.ExitCode != 0 {
			t.Fatalf("exit %d items %+v", res.ExitCode, res.Items)
		}
		text := resultText(res)
		if !strings.Contains(text, "cleared 1 sessions (1 messages, 0 actions, 0 file changes, 0 turn stats)") {
			t.Fatalf("notice %q", text)
		}
		if strings.Contains(text, "facts") {
			t.Fatalf("project clear without --facts mentioned facts: %q", text)
		}
		questions := asker.Questions()
		if len(questions) != 1 || questions[0].Kind != interaction.SetConfirm ||
			!strings.Contains(questions[0].Title, "this project's session history") {
			t.Fatalf("questions %+v", questions)
		}
		if _, err := svc.SessionByID(ctx, target); err == nil {
			t.Fatal("project session survived")
		}
		if _, err := svc.SessionByID(ctx, outside); err != nil {
			t.Fatalf("outside session: %v", err)
		}
	})

	t.Run("all scope with facts reports what it removed", func(t *testing.T) {
		root := projectCwd(t)
		svc := session.NewMemory(session.MemoryOptions{})
		ctx := context.Background()
		pid, err := svc.UpsertProject(ctx, root, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		historyManageSession(t, svc, "p1", &pid, root, "project session")
		historyManageSession(t, svc, "p1", nil, t.TempDir(), "outside session")
		if _, err := svc.AddUserFact(ctx, "p1", "user fact", "explicit"); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.AddProjectFact(ctx, pid, "project fact", nil); err != nil {
			t.Fatal(err)
		}
		env, _, _, asker := historyManageEnv(t, root, svc, interaction.Answer{Choice: interaction.ChoiceApprove})

		res, handled, _ := historyManageData(ctx, env, []string{"clear", "--all", "--facts"})
		if !handled || res.ExitCode != 0 {
			t.Fatalf("handled=%v exit %d items %+v", handled, res.ExitCode, res.Items)
		}
		text := resultText(res)
		if !strings.Contains(text, "cleared 2 sessions") {
			t.Fatalf("clear notice %q", text)
		}
		if !strings.Contains(text, "removed 1 user facts and 1 project facts") {
			t.Fatalf("facts notice %q", text)
		}
		if !strings.Contains(asker.Questions()[0].Title, "this profile's user facts and the cleared projects' facts") {
			t.Fatalf("question %q", asker.Questions()[0].Title)
		}
	})
}

func TestHistoryClearCommandRejectAndUsage(t *testing.T) {
	root := t.TempDir()
	svc := session.NewMemory(session.MemoryOptions{})
	pid, err := svc.UpsertProject(context.Background(), root, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	target := historyManageSession(t, svc, "p1", &pid, root, "keep")
	env, _, _, asker := historyManageEnv(t, root, svc, interaction.Answer{Choice: interaction.ChoiceReject})

	res, handled, _ := historyManageData(context.Background(), env, []string{"clear", "--all"})
	if !handled || res.ExitCode != 3 {
		t.Fatalf("handled=%v exit %d items %+v", handled, res.ExitCode, res.Items)
	}
	if title := asker.Questions()[0].Title; !strings.Contains(title, "conversations of teams and their open runs") {
		t.Errorf("the question does not name the teams: %q", title)
	}
	if _, err := svc.SessionByID(context.Background(), target); err != nil {
		t.Fatalf("rejected clear removed the session: %v", err)
	}
	if len(asker.Questions()) != 1 {
		t.Fatalf("questions %+v", asker.Questions())
	}

	for _, args := range [][]string{
		{"clear"},
		{"clear", "--bogus"},
		{"clear", "--project", "--all"},
		{"clear", "--all", "--project"},
	} {
		res, handled, _ := historyManageData(context.Background(), env, args)
		if !handled || res.ExitCode != 2 || !strings.Contains(resultText(res), "usage: /history clear") {
			t.Fatalf("args %v exit %d items %+v", args, res.ExitCode, res.Items)
		}
	}
}

// resultText flattens every notice/error text of a result for assertions.
func resultText(res result.Result) string {
	var b strings.Builder
	for _, item := range res.Items {
		switch v := item.(type) {
		case result.Notice:
			b.WriteString(v.Text)
			b.WriteString("\n")
		case result.Error:
			b.WriteString(v.Text)
			b.WriteString("\n")
		case result.Text:
			b.WriteString(v.Text)
			b.WriteString("\n")
		}
	}
	return b.String()
}

// teamHistory is a history with one conversation of a team.
type teamHistory struct {
	session.Service
	id      string
	cleared bool
}

func (h *teamHistory) SessionByID(_ context.Context, id string) (store.Session, error) {
	if id != h.id || h.cleared {
		return store.Session{}, session.ErrSessionNotFound
	}
	return store.Session{ID: id, Profile: "p1", TeamID: new(int64)}, nil
}

func (h *teamHistory) ClearSessions(context.Context, string, string, bool, bool) (session.HistoryCounts, error) {
	h.cleared = true
	return session.HistoryCounts{Sessions: 1}, nil
}

func TestHistoryClearWhileATeamWorks(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	svc := &teamHistory{Service: session.NewMemory(session.MemoryOptions{}), id: "s1"}
	dir := turn.TeamSessionDir(svc.id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	lock, err := team.LockFile(filepath.Join(dir, "lock"))
	if err != nil {
		t.Fatal(err)
	}
	yes := interaction.Answer{Choice: interaction.ChoiceApprove}
	env, _, _, _ := historyManageEnv(t, t.TempDir(), svc, yes, yes)
	res, _, err := historyManageData(t.Context(), env, []string{"clear", "--all"})
	if err != nil || res.ExitCode != 1 || svc.cleared || !strings.Contains(resultText(res), "a team works in another Konsolai") {
		t.Errorf("while it works: %v %+v cleared %v", err, res, svc.cleared)
	}
	lock.Close()
	res, _, err = historyManageData(t.Context(), env, []string{"clear", "--all"})
	if err != nil || res.ExitCode != 0 || !svc.cleared {
		t.Errorf("afterwards: %v %+v", err, res)
	}
	if _, err := os.Stat(dir); err == nil {
		t.Error("the run is still on disk")
	}
}
