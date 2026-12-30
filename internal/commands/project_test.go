package commands

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/turn"
)

func TestProjectCommandNeedsADatabase(t *testing.T) {
	env, _, errb := testEnv(t)
	env.Mem = memory.NewGuardService(session.NewMemory(session.MemoryOptions{}), nil)
	if code := Default().Dispatch(context.Background(), env, "project", nil); code != 1 || !strings.Contains(errb.String(), "/set database") {
		t.Fatalf("%d %q", code, errb.String())
	}
}

func TestProjectCommand(t *testing.T) {
	url := os.Getenv("KONSOLAI_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("KONSOLAI_TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	st, err := store.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	env, out, errb := testEnv(t)
	env.Mem = memory.NewGuard(st, nil)
	env.Profile.Name = "cmd-project-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	svc := session.NewPostgres(st)
	open := ""
	env.CurrentSession = func() string { return open }
	env.Runner = &turn.Runner{}
	reg := Default()
	run := func(want int, text string, args ...string) string {
		t.Helper()
		out.Reset()
		errb.Reset()
		code := reg.Dispatch(ctx, env, "project", args)
		got := out.String() + errb.String()
		if code != want || !strings.Contains(got, text) {
			t.Fatalf("/project %v: %d, want %d with %q:\n%s", args, code, want, text, got)
		}
		return got
	}
	newSession := func(ns store.NewSession) string {
		t.Helper()
		ns.Profile, ns.Mode = env.Profile.Name, "answer"
		id, err := svc.CreateSession(ctx, ns)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}

	run(0, "no project yet")
	run(1, "this folder is no project yet", "rules")
	run(2, "usage: /project", "jump")
	run(2, "usage: /project", "new")
	run(0, "project My Shop is there", "new", "My Shop")
	run(1, "Another project has this name", "new", "my shop")

	// The project is the target only after a session is in it.
	run(1, "this folder is no project yet", "add", "notes.md")
	for name, text := range map[string]string{"notes.md": "The code word is heron.", "paper.pdf": "no PDF", ".env": "KEY=1"} {
		if err := os.WriteFile(filepath.Join(env.Cwd, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	run(0, "shared notes.md (23 B) with every session of My Shop", "add", "notes.md", "--in", "my shop")
	got := run(1, "not every file was shared", "add", "paper.pdf", ".env", "none.txt", ".", filepath.Join(env.Cwd, "notes.md"), "--in", "My Shop")
	for _, want := range []string{"paper.pdf: This file has the name of a PDF, but it is not a PDF.", ".env: Files such as .env", "none.txt: there is no such file", ".: this is no file", "shared notes.md"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q is missing:\n%s", want, got)
		}
	}

	// Without an open session the next one goes into it.
	run(0, "the next session is in My Shop", "use", "My Shop")
	if env.Runner.NextProject == 0 {
		t.Error("the runner does not know")
	}
	run(0, "every session of My Shop follows them", "rules", "Always use Bun")
	run(0, "Always use Bun", "rules")
	run(0, "every session of My Shop knows it", "note", "Deploy", "only", "with", "--yes")
	if got := run(0, "2. Deploy only with --yes", "rules"); !strings.Contains(got, "1. Always use Bun\n") || strings.Contains(got, "REDACTED") {
		t.Errorf("%s", got)
	}
	run(2, "usage: /project", "note")
	run(1, "this replaces all 2 notes of My Shop", "rules", "Always", "use", "Go")
	run(1, "this replaces all 2 notes of My Shop", "rules", "none")
	run(0, "1. Always use Bun\n", "rules")
	if got := run(0, "every session of My Shop follows them", "rules", "Always use Bun", "--yes"); strings.Contains(got, "REDACTED") {
		t.Errorf("%s", got)
	}
	run(0, "it was stored as [REDACTED]", "note", "the password: hunter2xx")
	if got := run(0, "2. the password: [REDACTED", "rules"); strings.Contains(got, "hunter2xx") {
		t.Errorf("%s", got)
	}
	run(0, "it was stored as [REDACTED]", "rules", "the password: hunter2xx", "--yes")
	if got := run(0, "follows them", "rules", "the password: [REDACTED:env]"); strings.Contains(got, "stored as") {
		t.Errorf("%s", got)
	}
	run(0, "follows them", "rules", "Always use Bun")
	run(0, "project of its folder", "leave")
	if env.Runner.NextProject != 0 {
		t.Error("the runner still knows")
	}

	open = newSession(store.NewSession{Kind: store.KindChat, Title: "chat"})
	run(1, "this session is in no project", "show")
	run(0, "the session is in My Shop now", "use", "My Shop")
	n, part := 1000, 250
	if _, err := svc.RecordLLMCall(ctx, open, store.LLMCall{Turn: 1, Model: "m", StartedAt: time.Now(), PromptTokens: &n, SharedTokens: &part}); err != nil {
		t.Fatal(err)
	}
	got = run(0, "about 250 of 1000 input tokens", "show")
	for _, want := range []string{"notes.md", "Always use Bun", "My Shop"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q is missing:\n%s", want, got)
		}
	}
	run(0, "My Shop (here)")
	run(0, "the session is in no project now", "leave")

	code := newSession(store.NewSession{CWD: env.Cwd, Title: "code"})
	open = code
	run(0, "sessions", "show")
	run(0, "the session is in My Shop now", "use", "My Shop")
	run(0, "back in the project of its folder: "+filepath.Base(env.Cwd), "leave")
	open = ""
	run(0, "the session is in My Shop now", "use", "My Shop", "1")
	run(1, "There is no such session", "use", "My Shop", "9")
	run(1, "There is no such project", "use", "Nothing")

	run(0, "is called The shop", "rename", "The", "shop", "--in", "My Shop")
	run(0, "the folder of The shop is "+env.Cwd, "folder", ".", "--in", "The shop")
	run(0, "The shop has no folder now", "folder", "none")
	run(1, "has no shared file", "remove", "other.md", "--in", "The shop")
	run(1, "deletes 1 shared files and the notes of The shop; its 1 sessions stay. To do it: /project delete \"The shop\" --yes", "delete", "The shop")
	run(0, "removed notes.md", "remove", "NOTES.md", "--in", "The shop")
	run(0, "has no notes now", "rules", "none", "--in", "The shop")
	run(0, "deleted The shop", "delete", "The", "shop")
	if _, err := svc.SessionByID(ctx, code); err != nil {
		t.Error(err)
	}
	if kids := reg.Lookup("project").Tree(env); len(kids) != 11 || len(kids[0].Dynamic()) != 1 {
		t.Errorf("completion %+v", kids)
	}
}
