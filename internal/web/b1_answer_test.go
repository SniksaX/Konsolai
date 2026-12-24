package web_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/testsupport"
	"github.com/SniksaX/Konsolai/internal/turn"
	"github.com/SniksaX/Konsolai/internal/web"
)

// b1WebDir returns web/ and skips when node or the web dependencies are absent.
func b1WebDir(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not on PATH; the real-client test needs the real web client")
	}
	webDir, err := filepath.Abs(filepath.Join("..", "..", "web"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(webDir, "node_modules", "vite", "package.json")); err != nil {
		t.Skip("web/node_modules is not installed; run npm ci in web/ before the real-client test")
	}
	return webDir
}

// b1RunNode runs one live-client script against a server and returns its output.
func b1RunNode(t *testing.T, webDir, script string, args ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), scaledTestTimeout(180*time.Second))
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", append([]string{filepath.Join(webDir, "tests", "live", script)}, args...)...)
	cmd.Dir = webDir
	output, err := cmd.CombinedOutput()
	t.Logf("%s output:\n%s", script, output)
	if err != nil {
		t.Fatalf("%s failed: %v", script, err)
	}
	return string(output)
}

// TestB1PlanAnswerRealClient is the browser path for B1: a real build turn
// (real agent loop, Postgres session service, scripted provider that proposes a
// plan and then writes a file) whose plan question is answered by the REAL
// web/src/api.ts exactly as the page answers it. Then a second turn drops its
// stream while the question is pending, reattaches from GET /api/turns/active,
// receives the replayed question once and answers it. The question frame and the
// answer body are printed by the script so the wire shapes are captured.
func TestB1PlanAnswerRealClient(t *testing.T) {
	webDir := b1WebDir(t)
	server := startPostgresWeb(t, buildDecision,
		approvalPlan("create the shop module", []string{"main.go"}, []string{"go build ./..."}),
		testsupport.Assistant(testsupport.ToolCall("w1", "write_file", `{"path":"main.go","content":"package main\n"}`)),
		testsupport.FinishCall(),
		approvalPlan("write the second file", []string{"main.go"}, []string{"go build ./..."}),
		testsupport.Assistant(testsupport.ToolCall("w2", "write_file", `{"path":"main.go","content":"package main\n\nfunc main() {}\n"}`)),
		testsupport.FinishCall(),
	)
	output := b1RunNode(t, webDir, "client_answer.mjs", server.base, server.srv.Token())
	for _, marker := range []string{
		"MARK question-frame ",
		"MARK answer-body ",
		"MARK turn1-approved",
		"MARK turn1-finished status=finished exit=0",
		"MARK reattach-pending kind=plan_approval",
		"MARK reattach-question-count=1",
		"MARK turn2-approved",
		"MARK turn2-finished status=finished exit=0",
		"LIVE-B1-OK",
	} {
		if !strings.Contains(output, marker) {
			t.Fatalf("the real-client B1 output misses %q\n%s", marker, output)
		}
	}
	if !strings.Contains(output, `"label":"Yes"`) || !strings.Contains(output, `"label":"No"`) {
		t.Fatalf("the question frame does not carry human labels: %s", output)
	}
	written, err := os.ReadFile(filepath.Join(server.projectDir, "main.go"))
	if err != nil {
		t.Fatalf("the approved build turn wrote no main.go: %v", err)
	}
	if !strings.Contains(string(written), "package main") {
		t.Fatalf("main.go content %q", written)
	}
}

// b1RecordedAnswer is one answer the fake core received.
type b1RecordedAnswer struct {
	kind string
	ans  interaction.Answer
}

// b1Question returns the typed question for one kind, as the core builds them.
func b1Question(kind string) (interaction.Question, bool) {
	switch kind {
	case "plan_approval":
		return interaction.PlanApprovalQuestion("approve the plan", "step one"), true
	case "confirm_action":
		return interaction.ConfirmActionQuestion("write_file package.json", "new file"), true
	case "outside_plan":
		return interaction.OutsidePlanQuestion("approve the outside call", "step two"), true
	case "run_confirm":
		return interaction.RunConfirmQuestion("run the block", "echo hi"), true
	case "set_confirm":
		return interaction.SetConfirmQuestion("reset the setting"), true
	case "index_confirm":
		return interaction.IndexConfirmQuestion("build the index"), true
	case "undo_confirm":
		return interaction.UndoConfirmQuestion("undo the changes"), true
	case "sensitive_write":
		return interaction.SensitiveWriteQuestion("write a file that runs code", "#!/bin/sh\ntrue"), true
	case "run_written_file":
		return interaction.RunWrittenFileQuestion("tool.sh", "sh tool.sh"), true
	case "remote_confirm":
		return interaction.RemoteConfirmQuestion("example.test"), true
	case "mcp_private":
		return interaction.MCPPrivateQuestion("srv"), true
	case "host_command":
		return interaction.HostCommandQuestion("this command gets the network", "curl example.test"), true
	case "keep_files":
		return interaction.KeepFilesQuestion("keep these files?", "dist/a.js", []string{"dist (1 file)", "docs (2 files)", "tmp (3 files)"}), true
	case "review":
		return interaction.ReviewQuestion("keep these changes?", "check", "diff --git a/a b/a\n", []interaction.Choice{interaction.ChoiceApprove, interaction.ChoiceChange, interaction.ChoiceContinue, interaction.ChoiceReject}), true
	case "check_running":
		return interaction.CheckRunningQuestion("go test ./..."), true
	}
	return interaction.Question{}, false
}

// TestQuestionKindAnswerContract iterates every question kind the core can ask:
// the real server emits it, the REAL web/src/api.ts answers every offered choice,
// the server accepts it and the core receives the intended choice and decision;
// a decision that was not offered, an unknown decision and a wrong question id
// are refused with the documented 400. Labels must be the human labels, never
// the raw decision ids.
func TestQuestionKindAnswerContract(t *testing.T) {
	webDir := b1WebDir(t)
	var mu sync.Mutex
	nextKind := "plan_approval"
	control := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		kind := r.URL.Query().Get("kind")
		mu.Lock()
		nextKind = kind
		mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(control.Close)
	answered := make(chan b1RecordedAnswer, 128)
	startTurn := func(ctx context.Context, req web.TurnRequest, sink event.Sink, ask interaction.Interactor) turn.Result {
		mu.Lock()
		kind := nextKind
		mu.Unlock()
		sink.Emit(event.TurnStarted{Session: req.SessionID})
		q, ok := b1Question(kind)
		if !ok {
			return turn.Result{ExitCode: 1}
		}
		ans, err := ask.Ask(ctx, q)
		answered <- b1RecordedAnswer{kind: kind, ans: ans}
		if err != nil {
			return turn.Result{ExitCode: 1}
		}
		return turn.Result{ExitCode: 0}
	}
	srv, err := web.New(web.Options{
		Sessions: session.NewMemory(session.MemoryOptions{}), CWD: t.TempDir(), Profile: "b1",
		Version: "test", History: "not-saved", Approval: "ask",
		Models: []web.Model{{Name: "main", Model: "test"}}, StartTurn: startTurn,
	})
	if err != nil {
		t.Fatal(err)
	}
	httpSrv := httptest.NewServer(srv.Handler())
	t.Cleanup(httpSrv.Close)
	t.Cleanup(srv.Shutdown)
	output := b1RunNode(t, webDir, "client_kinds.mjs", httpSrv.URL, srv.Token(), control.URL)
	for _, marker := range []string{"LIVE-KINDS-OK"} {
		if !strings.Contains(output, marker) {
			t.Fatalf("the kind contract output misses %q\n%s", marker, output)
		}
	}
	// Every offered choice of every kind the script answers must arrive intact
	// and map onto the documented neutral decision, exactly the way the server
	// validated it before delivering it.
	type expectation struct {
		kind   string
		choice interaction.Choice
		needed interaction.Decision
	}
	var expected []expectation
	plan := []interaction.Choice{interaction.ChoiceApprove, interaction.ChoiceReject, interaction.ChoiceApproveAll, interaction.ChoiceQuit}
	for _, kind := range []string{"plan_approval", "confirm_action", "outside_plan", "run_confirm", "set_confirm", "index_confirm", "undo_confirm"} {
		for _, choice := range plan {
			expected = append(expected, expectation{kind, choice, interaction.Answer{Choice: choice}.Decision()})
		}
	}
	for _, choice := range []interaction.Choice{interaction.ChoiceApprove, interaction.ChoiceReject, interaction.ChoiceQuit} {
		expected = append(expected, expectation{"sensitive_write", choice, interaction.Answer{Choice: choice}.Decision()})
	}
	for _, choice := range plan {
		expected = append(expected, expectation{"run_written_file", choice, interaction.Answer{Choice: choice}.Decision()})
	}
	for _, kind := range []string{"remote_confirm", "mcp_private"} {
		for _, choice := range []interaction.Choice{interaction.ChoiceYes, interaction.ChoiceNo} {
			expected = append(expected, expectation{kind, choice, interaction.Answer{Choice: choice}.Decision()})
		}
	}
	for _, choice := range []interaction.Choice{interaction.ChoiceApprove, interaction.ChoiceReject, interaction.ChoiceQuit} {
		expected = append(expected, expectation{"host_command", choice, interaction.Answer{Choice: choice}.Decision()})
	}
	for _, choice := range []interaction.Choice{interaction.ChoiceApprove, interaction.ChoiceKeepSome, interaction.ChoiceReject} {
		expected = append(expected, expectation{"keep_files", choice, interaction.Answer{Choice: choice}.Decision()})
	}
	for _, choice := range []interaction.Choice{interaction.ChoiceApprove, interaction.ChoiceChange, interaction.ChoiceContinue, interaction.ChoiceReject} {
		expected = append(expected, expectation{"review", choice, interaction.Answer{Choice: choice}.Decision()})
	}
	expected = append(expected, expectation{"check_running", interaction.ChoiceSkip, interaction.Answer{Choice: interaction.ChoiceSkip}.Decision()})
	seen := map[string]bool{}
	for {
		select {
		case got := <-answered:
			if got.ans.Choice == interaction.ChoiceKeepSome && got.ans.Text != "1,3" {
				t.Fatalf("keep_some delivered the groups %q, want 1,3", got.ans.Text)
			}
			if got.ans.Choice == interaction.ChoiceChange && got.ans.Text != "use two" {
				t.Fatalf("change delivered the text %q", got.ans.Text)
			}
			for _, want := range expected {
				if got.kind != want.kind || got.ans.Choice != want.choice {
					continue
				}
				seen[got.kind+"/"+string(want.choice)] = true
				if got.ans.Decision() != want.needed {
					t.Fatalf("%s/%s delivered decision %v, want %v", got.kind, want.choice, got.ans.Decision(), want.needed)
				}
			}
		default:
			goto drained
		}
	}
drained:
	for _, want := range expected {
		if !seen[want.kind+"/"+string(want.choice)] {
			t.Fatalf("the core never received the %s/%s answer", want.kind, want.choice)
		}
	}
	if strings.Contains(output, `"label":"approve"`) || strings.Contains(output, `"label":"approve_all"`) {
		t.Fatalf("the question frame still carries raw decision ids as labels: %s", output)
	}
	_ = json.Valid
}
