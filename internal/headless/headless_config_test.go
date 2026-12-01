package headless_test

import (
	"bytes"
	"context"
	"fmt"
	"github.com/SniksaX/Konsolai/internal/testsupport"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/configsvc"
	"github.com/SniksaX/Konsolai/internal/corestate"
	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/turn"
)

const headlessConfigBody = `defaults:
  models:
    default:
      endpoint: %s
      model: test
  roles:
    main: default
  ui:
    theme: %s
    stats: false
    trace: false
    badge: false
    answer_panel: false
    display_lines: 1
  agent:
    max_steps:
      lookup: 8
      act: 8
      build: 8
  database:
    url: ""
  rag:
    enabled: false
`

func headlessConfig(t *testing.T, endpoint, theme string) (root, path string, svc *configsvc.Service) {
	t.Helper()
	root = t.TempDir()
	path = filepath.Join(root, "config.yaml")
	body := fmt.Sprintf(headlessConfigBody, endpoint, theme)
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	svc = configsvc.New(configsvc.Options{Path: path})
	if _, err := svc.Load(); err != nil {
		t.Fatal(err)
	}
	return root, path, svc
}

func configTurnRunner(t *testing.T, root, endpoint string, svc *configsvc.Service, replies ...llm.Message) (*turn.Runner, *testsupport.RecordingSink, *testsupport.ScriptedInteractor) {
	t.Helper()
	client, _, _ := testsupport.NewProvider(t, decisionJSON("act", "low", false), replies...)
	runtime := corestate.New(corestate.Options{})
	fake := testsupport.NewScriptedInteractor()
	sink := &testsupport.RecordingSink{}
	var out, errb bytes.Buffer
	prof := svc.Snapshot()
	prof.UI.Stats = false
	prof.UI.Trace = false
	prof.UI.Badge = false
	prof.UI.AnswerPanel = false
	prof.UI.DisplayLines = 1
	runner := &turn.Runner{
		Profile: prof,
		Client:  client,
		Mem:     memory.NewGuard(nil, nil),
		Out:     &out,
		Err:     &errb,
		Sink:    sink,
		Runtime: runtime,
		Config:  svc,
		Version: "headless",
		OpenConfirm: func(bool) (agent.Confirmer, func(), error) {
			return testsupport.NewConfirmerAdapter(fake), func() {}, nil
		},
	}
	client.SetRuntime(runtime)
	return runner, sink, fake
}

// TestHeadlessConfigWritesRefusedViaEveryRoute runs a model turn per route
// against the active config file and asserts the recording Sink sees a
// protected refusal containing the /set pointer, with the file unchanged.
func TestHeadlessConfigWritesRefusedViaEveryRoute(t *testing.T) {
	routes := []struct {
		name string
		tool string
		args string
	}{
		{"write_file", "write_file", `{"path":"config.yaml","content":"x"}`},
		{"edit_file", "edit_file", `{"path":"config.yaml","old_str":"theme: jade","new_str":"theme: rose"}`},
		{"export_doc", "export_doc", `{"path":"config.yaml","format":"html"}`},
		{"shell redirect", "run_shell", `{"cmd":"printf x > config.yaml"}`},
		{"shell tee", "run_shell", `{"cmd":"printf x | tee config.yaml"}`},
		{"shell sed -i", "run_shell", `{"cmd":"sed -i s/jade/rose/ config.yaml"}`},
		{"shell mv", "run_shell", `{"cmd":"mv config.yaml config.yaml.new"}`},
		{"shell cp", "run_shell", `{"cmd":"cp config.yaml config.copy"}`},
	}
	for _, route := range routes {
		route := route
		t.Run(route.name, func(t *testing.T) {
			root, path, svc := headlessConfig(t, "http://127.0.0.1:9/v1", "jade")
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			reply := testsupport.Assistant(testsupport.ToolCall("t1", route.tool, route.args))
			runner, sink, _ := configTurnRunner(t, root, "http://127.0.0.1:9/v1", svc, reply, testsupport.FinishCall())
			res := runner.RunTurn(context.Background(), turn.Request{Text: "write the active config", Cwd: root})
			if res.ExitCode != 0 {
				t.Fatalf("exit %d", res.ExitCode)
			}
			after, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("active config disappeared: %v", err)
			}
			if string(after) != string(before) {
				t.Fatalf("route %s changed the active config", route.name)
			}
			for _, extra := range []string{"config.yaml.new", "config.copy"} {
				if _, err := os.Stat(filepath.Join(root, extra)); err == nil {
					t.Fatalf("route %s created %s", route.name, extra)
				}
			}
			refused := false
			for _, e := range sink.Snapshot() {
				if r, ok := e.(event.ToolRejected); ok && strings.Contains(r.Reason, "/set") {
					refused = true
				}
			}
			if !refused {
				t.Fatalf("route %s: recording sink saw no /set refusal", route.name)
			}
		})
	}
}

// TestHeadlessConfigApplyIsVisibleNextTurnOnly proves a service Apply between
// turns is used by the next turn and not by the running/finished one.
func TestHeadlessConfigApplyIsVisibleNextTurnOnly(t *testing.T) {
	root, path, svc := headlessConfig(t, "http://127.0.0.1:9/v1", "jade")
	_ = path
	// Two answer turns from the same fake provider.
	client, _, _ := testsupport.NewProvider(t, decisionJSON("answer", "low", false), testsupport.ContentMessage("one"), testsupport.ContentMessage("two"))
	runtime := corestate.New(corestate.Options{})
	fake := testsupport.NewScriptedInteractor()
	sink := &testsupport.RecordingSink{}
	var out, errb bytes.Buffer
	prof := svc.Snapshot()
	prof.UI.Stats, prof.UI.Trace, prof.UI.Badge, prof.UI.AnswerPanel = false, false, false, false
	runner := &turn.Runner{
		Profile: prof, Client: client, Mem: memory.NewGuard(nil, nil),
		Out: &out, Err: &errb, Sink: sink, Runtime: runtime, Config: svc, Version: "headless",
		OpenConfirm: func(bool) (agent.Confirmer, func(), error) {
			return testsupport.NewConfirmerAdapter(fake), func() {}, nil
		},
	}
	client.SetRuntime(runtime)
	runner.RunTurn(context.Background(), turn.Request{Text: "one", Cwd: root})
	if got := runner.Profile.UI.Theme; got != "jade" {
		t.Fatalf("first turn theme %q", got)
	}
	if _, snap, err := svc.Apply(configsvc.Change{Key: "ui.theme", Value: "rose"}); err != nil || snap.UI.Theme != "rose" {
		t.Fatalf("apply %q %v", snap.UI.Theme, err)
	}
	runner.RunTurn(context.Background(), turn.Request{Text: "two", Cwd: root})
	if got := runner.Profile.UI.Theme; got != "rose" {
		t.Fatalf("next turn did not use the new snapshot: %q", got)
	}
	// A second service over the same file sees the change only on Load.
	other := configsvc.New(configsvc.Options{Path: path})
	if _, err := other.Load(); err != nil {
		t.Fatal(err)
	}
	if other.Snapshot().UI.Theme != "rose" {
		t.Fatalf("second service snapshot %q", other.Snapshot().UI.Theme)
	}
}
