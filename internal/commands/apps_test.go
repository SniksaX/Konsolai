package commands

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/apps"
)

func TestAppsCommand(t *testing.T) {
	env, out, errb := testEnv(t)
	ctx, reg := context.Background(), Default()
	run := func(args ...string) (string, int) {
		out.Reset()
		errb.Reset()
		code := reg.Dispatch(ctx, env, "apps", args)
		return out.String() + errb.String(), code
	}
	if got, code := run(); code != 0 || !strings.Contains(got, "no app runs") {
		t.Fatalf("without apps: %d %q", code, got)
	}
	if got, code := run("begin"); code != 2 || !strings.Contains(got, "usage: /apps") {
		t.Fatalf("usage: %d %q", code, got)
	}
	env.Apps = apps.New()
	t.Cleanup(func() { env.Apps.Close(time.Second) })
	start := func(project string) apps.App {
		t.Helper()
		a, err := env.Apps.Start(ctx, apps.Spec{Project: projectRoot(project), Folder: ".", Command: "echo up; exit 3", Env: os.Environ()})
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	here, other := start(env.Cwd), start(t.TempDir())
	if got, code := run(); code != 0 || !strings.Contains(got, here.ID) || !strings.Contains(got, other.ID) || !strings.Contains(got, "ended, exit 3") {
		t.Fatalf("list: %d %q", code, got)
	}
	kids := reg.Lookup("apps").Tree(env)
	if len(kids) != 2 || kids[0].Value != "stop" || len(kids[0].Next) != 2 || kids[1].Value != "start" || len(kids[1].Next) != 2 {
		t.Errorf("completion %+v", kids)
	}
	if got, code := run("start"); code != 1 || !strings.Contains(got, "from the terminal") {
		t.Fatalf("start without a terminal: %d %q", code, got)
	}
	if got, code := run("start", "nope"); code != 1 || !strings.Contains(got, "no app has this id") {
		t.Fatalf("start a wrong id: %d %q", code, got)
	}
	if got, code := run("stop"); code != 0 || !strings.Contains(got, "echo up; exit 3") {
		t.Fatalf("stop: %d %q", code, got)
	}
	if list := env.Apps.List(); len(list) != 1 || list[0].ID != other.ID {
		t.Fatalf("left %+v", list)
	}
	if got, code := run("stop"); code != 1 || !strings.Contains(got, "no app of this project runs") {
		t.Fatalf("nothing to stop: %d %q", code, got)
	}
	if got, code := run("stop", "nope"); code != 1 || !strings.Contains(got, "no app has this id") {
		t.Fatalf("a wrong id: %d %q", code, got)
	}
	if _, code := run("stop", other.ID); code != 0 || len(env.Apps.List()) != 0 {
		t.Fatalf("stop by id: %d %+v", code, env.Apps.List())
	}
}
