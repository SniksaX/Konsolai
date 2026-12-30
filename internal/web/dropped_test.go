package web_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/SniksaX/Konsolai/internal/app"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/corestate"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/testsupport"
	"github.com/SniksaX/Konsolai/internal/web"
)

// The connection breaks off in every answer. The page hears of each extra try,
// and at the end that the turn can go on, also after a reload.
func TestDroppedConnectionOnThePage(t *testing.T) {
	var calls atomic.Int32
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			_, _ = io.WriteString(w, `{"data":[{"id":"test","max_model_len":16384}]}`)
			return
		}
		calls.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, `data: {"choices":[{"delta":{"content":"half an ans"}}]}`+"\n\n")
		w.(http.Flusher).Flush()
		panic(http.ErrAbortHandler)
	}))
	t.Cleanup(model.Close)
	a := startApprovalSite(t, "ask", approvalAnswerDecision, func(profile config.Profile, _ *llm.Client, _ *testsupport.ScriptedProvider, dir string) web.StartTurn {
		profile.SetMain(model.URL+"/v1", "test", false)
		profile.LLM.RetryWaitMS = 1
		return app.WebStarter(app.WebStarterOptions{Profile: profile, Mem: memory.NewGuard(nil, nil),
			Runtime: corestate.New(corestate.Options{}), Version: "test", CWD: dir})
	})
	turnID, id := a.postTurnIDs("what is a mutex", "answer")
	stream := a.openEventsForTurn(turnID)
	defer stream.close()
	frames := stream.collectUntilClosed()
	end := endOf(t, frames)
	const reason = "The connection to the provider dropped and did not come back. The work so far stays."
	if end["status"] != "failed" || end["go_on"] != true || end["reason"] != reason {
		t.Fatalf("end %v", end)
	}
	tries := 0
	for _, f := range frames {
		if strings.Contains(string(f.Data), `"type":"model_retry"`) {
			tries++
		}
	}
	if tries != 3 || calls.Load() != 4 {
		t.Errorf("%d extra tries on the page, %d calls", tries, calls.Load())
	}
	a.requireNoActiveTurns()
	if detail := a.sessionDetail(id); detail["go_on"] != true || detail["last_reason"] != reason {
		t.Errorf("session: status %v, go_on %v, last_reason %v", detail["status"], detail["go_on"], detail["last_reason"])
	}
}
