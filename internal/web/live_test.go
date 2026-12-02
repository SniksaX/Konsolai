package web

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/turn"
)

func starter(t *testing.T) StartTurn {
	client := (&fakeProvider{}).client(t)
	profile := config.Builtin()
	profile.Name = "default"
	return func(ctx context.Context, req TurnRequest, sink event.Sink, _ interaction.Interactor) turn.Result {
		r := &turn.Runner{Profile: profile, Client: client, Mem: memory.NewGuard(nil, nil),
			Out: io.Discard, Err: io.Discard, Version: "test", Sink: sink,
			OpenConfirm: func(bool) (agent.Confirmer, func(), error) { return refuseConfirmer{}, func() {}, nil }}
		return r.RunTurn(ctx, turn.Request{Text: req.Text, Intent: req.Intent, Cwd: t.TempDir(), Plain: true})
	}
}

func newTestServer(t *testing.T, start StartTurn) (*Server, *http.Client, string) {
	t.Helper()
	srv, err := New(Options{Sessions: session.NewMemory(session.MemoryOptions{}), CWD: t.TempDir(), Models: []Model{{Name: "main", Model: "test"}}, StartTurn: start})
	if err != nil {
		t.Fatal(err)
	}
	h := httptest.NewServer(srv.Handler())
	t.Cleanup(h.Close)
	ts := h.URL
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	resp, err := client.Get(ts + "/?token=" + srv.Token())
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	u, _ := url.Parse(ts)
	client.Transport = originTransport{base: http.DefaultTransport, origin: u.Scheme + "://" + u.Host}
	return srv, client, ts
}

func doJSON(t *testing.T, client *http.Client, method, url string, body string, want int) map[string]any {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != want {
		t.Fatalf("%s %s: status %d want %d body %s", method, url, resp.StatusCode, want, raw)
	}
	out := map[string]any{}
	_ = json.Unmarshal(raw, &out)
	return out
}

func openSSE(t *testing.T, client *http.Client, url, lastID string) *http.Response {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, url, nil)
	if lastID != "" {
		req.Header.Set("Last-Event-ID", lastID)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 200 {
		resp.Body.Close()
		t.Fatalf("events status %d", resp.StatusCode)
	}
	return resp
}

func readSSEEvents(t *testing.T, resp *http.Response) []string {
	t.Helper()
	defer resp.Body.Close()
	var events []string
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	ids := []string{}
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "id: ") {
			ids = append(ids, strings.TrimPrefix(line, "id: "))
		}
		if strings.HasPrefix(line, "event: ") {
			events = append(events, strings.TrimPrefix(line, "event: "))
			if strings.TrimPrefix(line, "event: ") == "stream_closed" {
				return events
			}
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return events
}

func sseEvents(t *testing.T, client *http.Client, url, lastID string) []string {
	t.Helper()
	return readSSEEvents(t, openSSE(t, client, url, lastID))
}

func TestWebAnswerTurnSSE(t *testing.T) {
	_, client, base := newTestServer(t, starter(t))
	out := doJSON(t, client, http.MethodPost, base+"/api/turns", `{"text":"say hello"}`, 201)
	if out["turn_id"] == "" {
		t.Fatalf("turn id missing: %v", out)
	}
	events := sseEvents(t, client, base+"/events", "")
	if len(events) < 3 || events[0] != "turn_started" || events[len(events)-1] != "stream_closed" {
		t.Fatalf("events %v", events)
	}
	n := 0
	for _, e := range events {
		if e == "turn_ended" {
			n++
		}
		if e == "turn_ended" && len(events) > 0 && e != events[len(events)-2] {
			t.Fatalf("turn_ended not immediately before stream_closed: %v", events)
		}
	}
	if n != 1 {
		t.Fatalf("turn_ended count %d in %v", n, events)
	}
}

// TestWebSecondTurn409 pins the one-turn-per-session rule: a second turn in the
// same session answers 409 with the documented busy message, while a different
// session may start its own turn (the concurrency contract).
func TestWebSecondTurn409(t *testing.T) {
	release := make(chan struct{})
	start := func(ctx context.Context, _ TurnRequest, _ event.Sink, _ interaction.Interactor) turn.Result {
		select {
		case <-release:
		case <-ctx.Done():
			return turn.Result{ExitCode: 3}
		}
		return turn.Result{ExitCode: 0}
	}
	srv, client, base := newTestServer(t, start)
	first := doJSON(t, client, http.MethodPost, base+"/api/turns", `{"text":"one"}`, 201)
	turnID, _ := first["turn_id"].(string)
	sessionID, _ := first["session_id"].(string)
	if turnID == "" || sessionID == "" {
		t.Fatalf("first turn ids %v", first)
	}

	secondBody := `{"text":"two","session_id":"` + sessionID + `"}`
	resp, err := doRaw(t, client, http.MethodPost, base+"/api/turns", secondBody)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("same-session second turn: status %d body %s, want 409", resp.StatusCode, raw)
	}
	if !strings.Contains(string(raw), "a turn is running in this session; stop it first") {
		t.Fatalf("same-session 409 body %s", raw)
	}

	// A different session is accepted while the first turn runs.
	other := doJSON(t, client, http.MethodPost, base+"/api/turns", `{"text":"other session"}`, 201)
	if other["session_id"] == sessionID {
		t.Fatalf("the second session reused %q", sessionID)
	}

	// Stopping the turns drains each turn's own stream deterministically: with
	// two turns active the legacy process stream is ambiguous by contract
	// (404), so subscribe to both per-turn streams before releasing them and
	// then read each to its stream_closed.
	firstStream := openSSE(t, client, base+"/events?turn="+turnID, "")
	otherStream := openSSE(t, client, base+"/events?turn="+other["turn_id"].(string), "")
	close(release)
	for _, stream := range []struct {
		id   string
		resp *http.Response
	}{{turnID, firstStream}, {other["turn_id"].(string), otherStream}} {
		events := readSSEEvents(t, stream.resp)
		ended := false
		for _, e := range events {
			if e == "turn_ended" {
				ended = true
			}
		}
		if len(events) == 0 || events[len(events)-1] != "stream_closed" || !ended {
			t.Fatalf("turn %s stream events %v, want turn_ended..stream_closed", stream.id, events)
		}
	}
	srv.turnMu.Lock()
	remaining := len(srv.turns)
	srv.turnMu.Unlock()
	if remaining != 0 {
		t.Fatalf("%d turns still active after the streams closed", remaining)
	}
}

// doRaw sends one request and returns the response without reading the body.
func doRaw(t *testing.T, client *http.Client, method, url, body string) (*http.Response, error) {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	return client.Do(req)
}

func TestWebCancelTurn(t *testing.T) {
	start := func(ctx context.Context, _ TurnRequest, _ event.Sink, _ interaction.Interactor) turn.Result {
		<-ctx.Done()
		return turn.Result{ExitCode: 3}
	}
	_, client, base := newTestServer(t, start)
	out := doJSON(t, client, http.MethodPost, base+"/api/turns", `{"text":"wait"}`, 201)
	id, _ := out["turn_id"].(string)
	u, _ := url.Parse(base + "/api/turns/" + id + "/cancel")
	req, _ := http.NewRequest(http.MethodPost, u.String(), nil)
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 204 {
		t.Fatalf("cancel status %d", resp.StatusCode)
	}
}

func TestWebSecurityOnTurnEndpoints(t *testing.T) {
	_, client, base := newTestServer(t, starter(t))
	noCookie := &http.Client{}
	req, _ := http.NewRequest(http.MethodPost, base+"/api/turns", strings.NewReader(`{"text":"x"}`))
	resp, err := noCookie.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 401 {
		t.Fatalf("no-cookie status %d", resp.StatusCode)
	}
	req, _ = http.NewRequest(http.MethodPost, base+"/api/turns", strings.NewReader(`{"text":"x"}`))
	req.Header.Set("Origin", "http://evil.example")
	resp, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 403 {
		t.Fatalf("bad-origin status %d", resp.StatusCode)
	}
}
