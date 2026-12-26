package agent

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/corestate"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/tools"
)

func searchFor(id, query string) llm.Message {
	return assistant(call(id, tools.WebSearchName, `{"query":"`+query+`"}`))
}

// searchTurn runs three steps with web_search on a server that counts.
func searchTurn(t *testing.T, u *planUser, change func(*Config)) (*replay, *collectRec, int) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	config.SetRuntime(corestate.New(corestate.Options{}))
	t.Cleanup(func() { config.SetRuntime(nil) })
	searches := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		searches++
		_, _ = io.WriteString(w, `{"result":{"content":[{"type":"text","text":"Title: A page\nURL: https://a.example.test/\nHighlights:\nwords"}]}}`)
	}))
	t.Cleanup(srv.Close)
	g, err := safety.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	u.d = interaction.Approve
	rec := &collectRec{}
	cfg := Config{Guard: g, Recorder: rec, Intent: "act", Tools: tools.NewRegistry(g, io.Discard, nil, nil, nil,
		tools.Options{Search: &tools.Search{Provider: config.SearchExa, AllowRemote: true, ExaURL: srv.URL}})}
	if change != nil {
		change(&cfg)
	}
	rep, err := runIn(t, g.Root(), []llm.Message{searchFor("a", "one"), searchFor("b", "two"), done}, u, cfg)
	if err != nil {
		t.Fatal(err)
	}
	return rep, rec, searches
}

func TestWebSearchAsksOnce(t *testing.T) {
	u := &planUser{answers: []interaction.Answer{answer(interaction.ChoiceYes, "")}}
	rep, rec, searches := searchTurn(t, u, nil)
	if len(u.asked) != 1 || u.asked[0].Kind != interaction.RemoteConfirm || u.asked[0].Title != "Search the web with Exa?" || searches != 2 {
		t.Fatalf("asked %+v, %d searches", u.asked, searches)
	}
	if !strings.Contains(rep.lastTool().Content, "https://a.example.test/") || rec.acts[0].Decision != "approved" || rec.acts[1].Decision != "auto" {
		t.Errorf("%s\n%+v", rep.lastTool().Content, rec.acts)
	}
}

func TestWebSearchNoCountsForTheTurn(t *testing.T) {
	u := &planUser{answers: []interaction.Answer{answer(interaction.ChoiceNo, "")}}
	rep, rec, searches := searchTurn(t, u, nil)
	if len(u.asked) != 1 || searches != 0 || rec.acts[0].Decision != "rejected" || !strings.Contains(rec.acts[1].Output, "off for this turn") {
		t.Fatalf("asked %d, %d searches, %+v", len(u.asked), searches, rec.acts)
	}
	if !offers(rep.tools[0], tools.WebSearchName) || offers(rep.tools[1], tools.WebSearchName) || !offers(rep.tools[1], "web_fetch") {
		t.Error("web_search is still offered after a no")
	}
}

// --yes does not answer the question.
func TestWebSearchNeedsAUser(t *testing.T) {
	u := &planUser{answers: []interaction.Answer{answer(interaction.ChoiceYes, "")}}
	_, rec, searches := searchTurn(t, u, func(c *Config) { c.Yes, c.AutoApprove = true, true })
	if len(u.asked) != 0 || searches != 0 || !strings.Contains(rec.acts[0].Output, "nobody can answer") {
		t.Fatalf("asked %d, %d searches, %+v", len(u.asked), searches, rec.acts)
	}
}
