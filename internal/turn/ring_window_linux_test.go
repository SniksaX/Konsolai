package turn

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
)

// ringModel is a model on another machine: only its first call asks it for the
// size of its window.
func ringModel(t *testing.T, r *Runner, calls ...llm.Message) {
	t.Helper()
	config.ResetRemoteState()
	config.SetRemoteInteractive(func() bool { return true })
	t.Cleanup(func() { config.ResetRemoteState(); config.SetRemoteInteractive(nil) })
	config.Runtime().Remote().Remember("203.0.113.9", true)
	var step atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if strings.HasSuffix(req.URL.Path, "/models") {
			_, _ = io.WriteString(w, `{"data":[{"id":"far-id","context_length":128000}]}`)
			return
		}
		body, _ := io.ReadAll(req.Body)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": calls[min(int(step.Add(1)), len(calls))-1]}},
			"usage":   map[string]int{"prompt_tokens": len(body) / 4, "completion_tokens": 5},
		})
	}))
	t.Cleanup(srv.Close)
	r.Profile.Models = map[string]config.Model{"far": {Endpoint: "http://203.0.113.9/v1", Model: "far-id"}}
	r.Profile.Roles.Main = "far"
	r.Profile.Privacy.AllowRemote = true
	r.AskRemote = func(context.Context, interaction.Question) (interaction.Answer, error) {
		return interaction.Answer{Choice: interaction.ChoiceYes}, nil
	}
	r.Client = llm.New(srv.URL+"/v1", "far-id")
	r.Client.SetRetry(0, 0)
}

// ringFrames checks what the page gets for its ring.
func ringFrames(t *testing.T, sink *traceSink, calls int) {
	t.Helper()
	n := 0
	for _, e := range sink.snapshot() {
		c, ok := e.(event.ModelCall)
		if !ok {
			continue
		}
		n++
		if c.ContextWindow != 128000 || c.PromptTokens == nil {
			t.Errorf("call %d has a window of %d tokens, used known: %v", n, c.ContextWindow, c.PromptTokens != nil)
		}
	}
	if n < calls {
		t.Errorf("%d calls, want at least %d", n, calls)
	}
}

// The ring in the message box needs the real window from the first call on, also
// after "Go on" at a question.
func TestRingHasTheWindowOfTheModel(t *testing.T) {
	b := newTryTurn(t, boxEngine(t))
	b.write("t.sh", "echo ok\n", b.dir)
	check := sh("c", "sh t.sh")
	b.setup = func(r *Runner) {
		ringModel(t, r, write("w", "a.txt", "two\n"), check, check, check, write("v", "a.txt", "three\n"), finishCall("done"))
	}
	b.at(pick(interaction.ChoiceContinue, ""), pick(interaction.ChoiceApprove, ""))
	b.run()
	if len(b.last()) != 2 {
		t.Fatalf("exit %d %s, asked %s\n%s", b.res.ExitCode, b.res.Reason, b.user.kinds(), b.warnings())
	}
	b.want("a.txt", "three\n")
	ringFrames(t, b.sink, 6)

	// "go on" as a message is a new turn with a new runner, and it needs no router.
	b.sink, b.intent, b.text = &traceSink{}, "", "go on"
	b.setup = func(r *Runner) { ringModel(t, r, finishCall("done")) }
	b.run()
	ringFrames(t, b.sink, 1)
}
