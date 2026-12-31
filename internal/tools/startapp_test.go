package tools

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/safety"
)

func startRegistry(t *testing.T, on bool) (*Registry, string) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "web"), 0o755); err != nil {
		t.Fatal(err)
	}
	g, err := safety.New(root)
	if err != nil {
		t.Fatal(err)
	}
	reg := NewRegistry(g, io.Discard, nil, nil, nil, Options{StartApps: on})
	return reg, root
}

// A start command passes every check of a run_shell command on the host.
func TestStartAppChecksTheCommand(t *testing.T) {
	t.Setenv("STARTAPP_API_KEY", "not for the app")
	reg, root := startRegistry(t, true)
	tool, ok := reg.Get(StartAppName)
	if !ok {
		t.Fatal("not offered")
	}
	for args, want := range map[string]string{
		`{"command":" "}`:                            "command is required",
		`{"command":"npm start","port":70000}`:       "port must be between",
		`{"command":"npm start","cwd":".."}`:         "",
		`{"command":"npm install && npm start"}`:     "install packages with run_shell first",
		`{"command":"cat ~/.ssh/id_rsa; npm start"}`: "",
		`{"command":"sudo npm start"}`:               "",
		`{"command":"echo x > Makefile; npm start"}`: "writes a file that runs code later",
	} {
		_, err := tool.Prepare(args)
		if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "run_shell:") {
			t.Errorf("%s: %v", args, err)
		}
	}
	a, err := tool.Prepare(`{"command":"npm start","port":3000,"cwd":"web"}`)
	if err != nil {
		t.Fatal(err)
	}
	app := a.(*StartAppAction)
	if app.Folder() != "web" || app.Port() != 3000 || app.PlanCommand() != "npm start" || app.EffectiveCwd() != filepath.Join(root, "web") || app.Kind() != Mutating {
		t.Errorf("%+v", app)
	}
	if env := strings.Join(app.Env(), "\n"); strings.Contains(env, "STARTAPP_API_KEY") || !strings.Contains(env, "PATH=") {
		t.Error("the environment of the app is not the cleaned one")
	}
	if _, err := app.Run(t.Context()); err == nil {
		t.Error("it ran without a question")
	}
}

func TestFinishNamesTheStartCommand(t *testing.T) {
	const args = `{"summary":"done","start_command":" npm start ","start_port":3000}`
	for _, on := range []bool{true, false} {
		reg, _ := startRegistry(t, on)
		tool, _ := reg.Get("finish")
		spec := tool.Spec().Function
		if strings.Contains(string(spec.Parameters), "start_command") != on || strings.Contains(spec.Description, "start_command") != on {
			t.Errorf("%v: %s %s", on, spec.Description, spec.Parameters)
		}
		if _, ok := reg.Get(StartAppName); ok != on {
			t.Errorf("%v: start_app offered: %v", on, ok)
		}
		a, err := tool.Prepare(args)
		if err != nil {
			t.Fatal(err)
		}
		res, err := a.Run(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if (res.Start != nil) != on || on && *res.Start != (StartCommand{Command: "npm start", Port: 3000}) {
			t.Errorf("%v: start %+v", on, res.Start)
		}
	}
}

// A folder with only an HTML page needs no command.
func TestStartAppShowsAPage(t *testing.T) {
	if _, _, ok := pageServer(); !ok {
		t.Skip("no program here shows a page")
	}
	reg, root := startRegistry(t, true)
	tool, _ := reg.Get(StartAppName)
	const none = "command is required"
	if _, err := tool.Prepare(`{}`); err == nil || !strings.Contains(err.Error(), none) {
		t.Errorf("a folder without a page: %v", err)
	}
	put := func(name string) {
		if err := os.WriteFile(filepath.Join(root, "web", name), []byte("{}"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put("tip.html")
	a, err := tool.Prepare(`{"cwd":"web"}`)
	if err != nil {
		t.Fatal(err)
	}
	if app := a.(*StartAppAction); app.Folder() != "web" || app.Port() < 8000 || !strings.Contains(app.PlanCommand(), "127.0.0.1") {
		t.Errorf("%+v", app)
	}
	put("package.json")
	if _, err := tool.Prepare(`{"cwd":"web"}`); err == nil || !strings.Contains(err.Error(), none) {
		t.Errorf("a project with its own start: %v", err)
	}
}
