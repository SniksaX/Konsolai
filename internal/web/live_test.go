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
	"time"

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

func sseEvents(t *testing.T, client *http.Client, url, lastID string) []string {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, url, nil)
	if lastID != "" {
		req.Header.Set("Last-Event-ID", lastID)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("events status %d", resp.StatusCode)
	}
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
	_, client, base := newTestServer(t, start)
	first := doJSON(t, client, http.MethodPost, base+"/api/turns", `{"text":"one"}`, 201)
	if first["turn_id"] == "" {
		t.Fatal("no turn id")
	}
	doJSON(t, client, http.MethodPost, base+"/api/turns", `{"text":"two"}`, 409)
	close(release)
	time.Sleep(50 * time.Millisecond)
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
