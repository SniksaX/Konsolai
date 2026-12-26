package agent

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/apps"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// runUser answers the question about a written file too.
type runUser struct {
	planUser
	written interaction.Decision
	runs    []string
}

func (u *runUser) ConfirmRunWritten(summary, _ string) (interaction.Decision, string, error) {
	u.runs = append(u.runs, summary)
	return u.written, "", nil
}

// appConfig can start apps in a project of its own.
func appConfig(t *testing.T) (Config, *collectRec, string) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	g, err := safety.New(root)
	if err != nil {
		t.Fatal(err)
	}
	m, rec := apps.New(), &collectRec{}
	t.Cleanup(func() { m.Close(time.Second) })
	return Config{Guard: g, Tools: tools.NewRegistry(g, io.Discard, nil, nil, nil, tools.Options{StartApps: true}),
		Apps: m, Recorder: rec, SessionID: "s1", Intent: "act"}, rec, root
}

func startCall(id, command string) llm.Message {
	return assistant(call(id, tools.StartAppName, tools.StartAppCall(tools.StartCommand{Command: command})))
}

func (c *collectRec) startRow(t *testing.T) ActionRecord {
	t.Helper()
	for _, a := range c.acts {
		if a.Tool == tools.StartAppName {
			return a
		}
	}
	t.Fatalf("no start_app row: %+v", c.acts)
	return ActionRecord{}
}

func TestStartAppAsksAndStarts(t *testing.T) {
	cfg, rec, root := appConfig(t)
	u := &planUser{answers: []interaction.Answer{answer(interaction.ChoiceApprove, "")}}
	u.d = interaction.Approve
	rep, err := runIn(t, root, []llm.Message{startCall("s", "echo it broke; exit 3"), done}, u, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(u.asked) != 1 || u.asked[0].Kind != interaction.StartApp || u.asked[0].App.Command != "echo it broke; exit 3" || u.asked[0].App.Folder != "." {
		t.Fatalf("asked %+v", u.asked)
	}
	row := rec.startRow(t)
	if row.Place != interaction.PlaceHost || !row.IsError || row.ExitCode == nil || *row.ExitCode != 3 || !strings.Contains(row.Output, "it broke") {
		t.Errorf("row %+v", row)
	}
	if len(rep.tools) != 2 {
		t.Errorf("%d requests", len(rep.tools))
	}
	if list := cfg.Apps.List(); len(list) != 1 || list[0].SessionID != "s1" || list[0].Project != root {
		t.Errorf("apps %+v", list)
	}
}

// A no is for the whole turn, and nothing starts.
func TestStartAppRefused(t *testing.T) {
	cfg, rec, root := appConfig(t)
	u := &planUser{answers: []interaction.Answer{answer(interaction.ChoiceReject, "")}}
	u.d = interaction.Approve
	if _, err := runIn(t, root, []llm.Message{startCall("s", "touch started"), startCall("s2", "touch  started"), done}, u, cfg); err != nil {
		t.Fatal(err)
	}
	if len(u.asked) != 1 || len(cfg.Apps.List()) != 0 || rec.startRow(t).Decision != "rejected" {
		t.Errorf("asked %d times, apps %+v", len(u.asked), cfg.Apps.List())
	}
	if _, err := os.Stat(filepath.Join(root, "started")); err == nil {
		t.Error("it ran")
	}
}

// Nothing asked about a file of this turn yet, so a start asks like run_shell.
func TestStartAppOfAWrittenFile(t *testing.T) {
	writes := assistant(call("w", "write_file", `{"path":"run.sh","content":"touch started\n"}`))
	for _, d := range []interaction.Decision{interaction.Reject, interaction.Approve} {
		cfg, _, root := appConfig(t)
		u := &runUser{written: d}
		u.d, u.answers = interaction.Approve, []interaction.Answer{answer(interaction.ChoiceApprove, "")}
		if _, err := runIn(t, root, []llm.Message{writes, startCall("s", "sh run.sh"), done}, u, cfg); err != nil {
			t.Fatal(err)
		}
		if len(u.runs) != 1 || !strings.Contains(u.runs[0], "run.sh") {
			t.Fatalf("asked about the file: %q", u.runs)
		}
		if yes := d == interaction.Approve; (len(u.asked) == 1) != yes || (len(cfg.Apps.List()) == 1) != yes {
			t.Errorf("%v: %d questions, apps %+v", d, len(u.asked), cfg.Apps.List())
		}
	}
}

// The button asks the same question, and the next turn learns how it went.
func TestStartAppWithoutTheModel(t *testing.T) {
	for choice, want := range map[interaction.Choice]string{
		interaction.ChoiceApprove: "ended with exit code 3", interaction.ChoiceReject: "did not want to start it",
	} {
		cfg, rec, _ := appConfig(t)
		u := &planUser{answers: []interaction.Answer{answer(choice, "")}}
		cfg.Confirmer, cfg.Out, cfg.Err = u, io.Discard, io.Discard
		if err := StartApp(context.Background(), cfg, tools.StartCommand{Command: "exit 3"}); err != nil {
			t.Fatal(err)
		}
		if len(u.asked) != 1 || len(rec.msgs) != 1 || rec.msgs[0].Role != llm.RoleSystem || !strings.Contains(rec.msgs[0].Content, want) {
			t.Errorf("%s: %d questions, messages %+v", choice, len(u.asked), rec.msgs)
		}
	}
}

// Only an app that answers on a port "runs".
func TestAppRunsOnlyWhenItAnswers(t *testing.T) {
	for _, a := range []apps.App{{State: apps.Running}, {State: apps.Starting}} {
		meta, text, said := appResult(a)
		if meta != "no answer yet" || !strings.Contains(text, "no port has answered yet") || strings.Contains(said, "runs") || !strings.Contains(said, "no port has answered yet") {
			t.Errorf("%q %q %q", meta, text, said)
		}
	}
	meta, text, said := appResult(apps.App{State: apps.Running, URL: "http://localhost:1234"})
	if meta != "running" || !strings.HasPrefix(text, "The app runs at http://localhost:1234") || !strings.Contains(said, "runs at http://localhost:1234") {
		t.Errorf("%q %q %q", meta, text, said)
	}
}
