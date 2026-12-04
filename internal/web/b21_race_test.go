package web_test

import (
	"context"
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
	"github.com/SniksaX/Konsolai/internal/turn"
	"github.com/SniksaX/Konsolai/internal/web"
)

// TestB21AnswerRaceRealClient proves the stuck-turn race deterministically with
// the REAL web/src/api.ts and the REAL reducer: the answer POST's 204 is held
// until the next question frame has been flushed to the page. The page must keep
// the newer question after its answer-success handler runs.
func TestB21AnswerRaceRealClient(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not on PATH; the real-client race test needs the real web client")
	}
	webDir, err := filepath.Abs(filepath.Join("..", "..", "web"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(webDir, "node_modules", "vite", "package.json")); err != nil {
		t.Skip("web/node_modules is not installed; run npm ci in web/ before the race test")
	}
	var mu sync.Mutex
	var release chan struct{}
	released := false
	nextBarrier := func(string) <-chan struct{} {
		mu.Lock()
		defer mu.Unlock()
		if released {
			return nil
		}
		if release == nil {
			release = make(chan struct{})
		}
		return release
	}
	startTurn := func(ctx context.Context, req web.TurnRequest, sink event.Sink, ask interaction.Interactor) turn.Result {
		sink.Emit(event.TurnStarted{Session: req.SessionID})
		if _, err := ask.Ask(ctx, interaction.ConfirmActionQuestion("write_file package.json", "new file")); err != nil {
			return turn.Result{ExitCode: 1}
		}
		// The next question is emitted immediately after the first answer is
		// delivered, which is exactly the frame that races the 204.
		if _, err := ask.Ask(ctx, interaction.SensitiveWriteQuestion("package.json runs code later", "start: bun run src/index.ts")); err != nil {
			return turn.Result{ExitCode: 1}
		}
		return turn.Result{ExitCode: 0}
	}
	srv, err := web.New(web.Options{
		Sessions: session.NewMemory(session.MemoryOptions{}), CWD: t.TempDir(), Profile: "b21",
		Version: "test", History: "not-saved", Approval: "ask",
		Models: []web.Model{{Name: "main", Model: "test"}}, StartTurn: startTurn,
		AnswerBarrier: nextBarrier,
	})
	if err != nil {
		t.Fatal(err)
	}
	httpSrv := httptest.NewServer(srv.Handler())
	t.Cleanup(httpSrv.Close)
	t.Cleanup(srv.Shutdown)
	control := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/release" || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		mu.Lock()
		if release != nil {
			close(release)
			release = nil
		}
		released = true
		mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(control.Close)
	ctx, cancel := context.WithTimeout(context.Background(), scaledTestTimeout(120*time.Second))
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", filepath.Join(webDir, "tests", "live", "client_race.mjs"), httpSrv.URL, srv.Token(), control.URL)
	cmd.Dir = webDir
	output, err := cmd.CombinedOutput()
	t.Logf("race client output:\n%s", output)
	if err != nil {
		t.Fatalf("the real-client race script failed: %v", err)
	}
	text := string(output)
	for _, marker := range []string{
		"MARK answered-first",
		"MARK second-question-frame kind=sensitive_write",
		"MARK newer-question-survived id=true",
		"MARK answered-second",
		"MARK turn-finished",
		"LIVE-RACE-OK",
	} {
		if !strings.Contains(text, marker) {
			t.Fatalf("race output misses %q\n%s", marker, text)
		}
	}
}
