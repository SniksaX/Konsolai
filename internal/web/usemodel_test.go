package web_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/app"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/configsvc"
	"github.com/SniksaX/Konsolai/internal/corestate"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/testsupport"
	"github.com/SniksaX/Konsolai/internal/web"
)

func endOf(t *testing.T, frames []approvalFrame) map[string]any {
	t.Helper()
	assertOneEnded(t, frames)
	var end struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(frames[len(frames)-2].Data, &end); err != nil {
		t.Fatal(err)
	}
	return end.Data
}

// The saved id is not on the server, which offers one model. The page hears
// which one, also after a reload, and saving it makes the message work.
func TestWrongModelIDOffersTheServedOne(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Cleanup(func() { config.SetRuntime(nil); web.ConfigureConfig(web.ConfigWiring{}) })
	path := filepath.Join(t.TempDir(), "config.yaml")
	var svc *configsvc.Service
	a := startApprovalSite(t, "ask", approvalAnswerDecision, func(_ config.Profile, client *llm.Client, _ *testsupport.ScriptedProvider, dir string) web.StartTurn {
		// The server names its model "test".
		body := "defaults:\n  models:\n    first: {endpoint: \"" + client.Endpoint() + "\", model: tes}\n  roles: {main: first}\n  rag: {enabled: false}\n"
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		svc = configsvc.New(configsvc.Options{Path: path})
		profile, err := svc.Load()
		if err != nil {
			t.Fatal(err)
		}
		web.ConfigureConfig(web.ConfigWiring{Service: svc})
		return app.WebStarter(app.WebStarterOptions{Profile: profile, Config: svc, Mem: memory.NewGuard(nil, nil),
			Runtime: corestate.New(corestate.Options{}), Version: "test", CWD: dir})
	}, testsupport.ContentMessage("a mutex is a lock"))

	turnID, id := a.postTurnIDs("what is a mutex", "answer")
	stream := a.openEventsForTurn(turnID)
	defer stream.close()
	end := endOf(t, stream.collectUntilClosed())
	want := `{"entry":"first","model":"test","wrong":"tes"}`
	if end["status"] != "failed" || mustJSON(t, end["use_model"]) != want || end["reason"] != "The saved model is not on the server. The server offers one model." {
		t.Fatalf("end %v", end)
	}
	a.requireNoActiveTurns()
	if got := mustJSON(t, a.sessionDetail(id)["use_model"]); got != want {
		t.Fatalf("session %s", got)
	}

	req, err := http.NewRequest(http.MethodPatch, a.base+"/api/config/models/first", bytes.NewReader([]byte(`{"model":"test"}`)))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := a.browser.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if saved, _ := os.ReadFile(path); resp.StatusCode != http.StatusOK || !strings.Contains(string(saved), "model: test") {
		t.Fatalf("saved %d\n%s", resp.StatusCode, saved)
	}
	if got, ok := a.sessionDetail(id)["use_model"]; ok {
		t.Errorf("still offered: %v", got)
	}
	turnID, _ = a.postTurnIDs("what is a mutex", "answer")
	again := a.openEventsForTurn(turnID)
	defer again.close()
	if end := endOf(t, again.collectUntilClosed()); end["status"] != "finished" || end["use_model"] != nil {
		t.Errorf("after the save: %v", end)
	}
}
