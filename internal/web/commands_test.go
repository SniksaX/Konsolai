package web

import (
	"bytes"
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

	"github.com/SniksaX/Konsolai/internal/commands"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/turn"
)

// The page command API tests drive Server.Handler end to end, so they exercise
// the phase-2 route registration inside the production security middleware and
// the real command registry.

const commandAPIToken = "command-api-token"

// commandAPISite is one mounted command API with an authenticated browser.
type commandAPISite struct {
	t       *testing.T
	srv     *Server
	base    string
	browser *http.Client
}

// commandAPINew builds the real server (with the command surface wired through
// Options.Commands) and performs the real token exchange.
func commandAPINew(t *testing.T, opts *CommandsOptions) *commandAPISite {
	t.Helper()
	return commandAPINewWithStart(t, opts, nil)
}

// commandAPINewWithStart is commandAPINew with an optional turn starter, so the
// idle-only rule of POST /api/commands/run can be tested against a real turn.
func commandAPINewWithStart(t *testing.T, opts *CommandsOptions, start StartTurn) *commandAPISite {
	t.Helper()
	srv, err := New(Options{Token: commandAPIToken, Commands: opts, StartTurn: start})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	t.Cleanup(srv.Shutdown)
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	browser := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	resp, err := browser.Get(ts.URL + "/?token=" + commandAPIToken)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("token exchange: %d", resp.StatusCode)
	}
	cookies := resp.Cookies()
	if len(cookies) != 1 {
		t.Fatalf("token exchange cookies %+v", cookies)
	}
	u, err := url.Parse(ts.URL)
	if err != nil {
		t.Fatal(err)
	}
	jar.SetCookies(u, cookies)
	// The CSRF rule requires the same-origin Origin header on state-changing
	// requests; the real page sends it, so the test browser must too.
	browser.Transport = originTransport{base: http.DefaultTransport, origin: u.Scheme + "://" + u.Host}
	return &commandAPISite{t: t, srv: srv, base: ts.URL, browser: browser}
}

// commandAPIDo sends one authenticated request.
func (c *commandAPISite) do(method, path string, body any) (*http.Response, []byte) {
	c.t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			c.t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, c.base+path, reader)
	if err != nil {
		c.t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.browser.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	raw, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		c.t.Fatal(err)
	}
	return resp, raw
}

// commandAPICommands is the GET /api/commands body.
type commandAPICommands struct {
	Commands []struct {
		Name      string `json:"name"`
		Summary   string `json:"summary"`
		ArgsUsage string `json:"args_usage"`
		Class     string `json:"class"`
		Runnable  bool   `json:"runnable"`
	} `json:"commands"`
}

// commandAPIBuildOptions wires the real registry and a command Env over the
// in-memory session service. The Env writers are discarded and the interactor
// is the non-interactive policy: exactly what the entry point must provide.
func commandAPIBuildOptions(t *testing.T, svc session.Service) *CommandsOptions {
	t.Helper()
	cwd := t.TempDir()
	env := &commands.Env{
		Profile:    config.Profile{Name: "p1"},
		Cwd:        cwd,
		Version:    "test",
		Mem:        memory.NewGuardService(svc, nil),
		Out:        io.Discard,
		Err:        io.Discard,
		Interactor: interaction.NewNonInteractive(false),
	}
	return &CommandsOptions{
		Registry: commands.Default(),
		Env:      func(context.Context) *commands.Env { return env },
	}
}

func TestCommandAPIList(t *testing.T) {
	svc := session.NewMemory(session.MemoryOptions{})
	site := commandAPINew(t, commandAPIBuildOptions(t, svc))
	resp, raw := site.do(http.MethodGet, "/api/commands", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/commands: %d %s", resp.StatusCode, raw)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("content-type %q", ct)
	}
	var body commandAPICommands
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatalf("decode %s: %v", raw, err)
	}
	all := commands.Default().All()
	if len(body.Commands) != len(all) {
		t.Fatalf("%d commands listed, want %d", len(body.Commands), len(all))
	}
	counts := map[string]int{}
	byName := map[string]commandAPIRow{}
	for _, row := range body.Commands {
		byName[row.Name] = commandAPIRow{Name: row.Name, Summary: row.Summary, ArgsUsage: row.ArgsUsage, Class: row.Class, Runnable: row.Runnable}
		counts[row.Class]++
		if !row.Runnable {
			continue
		}
		if row.Class != CommandClassData {
			t.Fatalf("runnable %s has class %q", row.Name, row.Class)
		}
	}
	if counts[CommandClassData] != 19 || counts[CommandClassInteractive] != 9 || counts[CommandClassTerminalOnly] != 10 {
		t.Fatalf("class counts %+v, want 19/9/10", counts)
	}
	for name, wantClass := range map[string]string{
		"history": CommandClassData,
		"set":     CommandClassInteractive,
		"resume":  CommandClassInteractive,
		"exit":    CommandClassTerminalOnly,
		"cd":      CommandClassTerminalOnly,
	} {
		row, ok := byName[name]
		if !ok {
			t.Fatalf("command %q missing", name)
		}
		if row.Class != wantClass {
			t.Fatalf("command %q class %q, want %q", name, row.Class, wantClass)
		}
		if row.Runnable != (wantClass == CommandClassData) {
			t.Fatalf("command %q runnable %v", name, row.Runnable)
		}
	}
	history := byName["history"]
	if history.Summary != "List recent sessions" || history.ArgsUsage != "history [n] [--here]" {
		t.Fatalf("history row %+v", history)
	}
	// The registry order is preserved.
	for i, row := range body.Commands {
		if row.Name != all[i].Name {
			t.Fatalf("row %d is %q, want %q", i, row.Name, all[i].Name)
		}
	}
}

// commandAPIRow is one decoded listing row.
type commandAPIRow struct {
	Name      string
	Summary   string
	ArgsUsage string
	Class     string
	Runnable  bool
}

func TestCommandAPIRunData(t *testing.T) {
	svc := session.NewMemory(session.MemoryOptions{})
	ctx := context.Background()
	if _, err := svc.CreateSession(ctx, store.NewSession{
		Profile: "p1", CWD: t.TempDir(), Mode: "answer", Model: "test", Title: "listed session",
	}); err != nil {
		t.Fatal(err)
	}
	site := commandAPINew(t, commandAPIBuildOptions(t, svc))
	resp, raw := site.do(http.MethodPost, "/api/commands/run", map[string]any{"name": "history"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST run history: %d %s", resp.StatusCode, raw)
	}
	var body struct {
		Command  string `json:"command"`
		ExitCode int    `json:"exit_code"`
		Result   struct {
			Version int               `json:"version"`
			Items   []json.RawMessage `json:"items"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatalf("decode %s: %v", raw, err)
	}
	if body.Command != "history" || body.ExitCode != 0 {
		t.Fatalf("envelope %+v", body)
	}
	if body.Result.Version != 1 || len(body.Result.Items) != 1 {
		t.Fatalf("result %+v", body.Result)
	}
	var item struct {
		Version int             `json:"version"`
		Type    string          `json:"type"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(body.Result.Items[0], &item); err != nil {
		t.Fatalf("decode item: %v", err)
	}
	if item.Version != 1 || item.Type != "table" {
		t.Fatalf("item %+v", item)
	}

	// A leading slash is accepted like the terminal.
	resp, raw = site.do(http.MethodPost, "/api/commands/run", map[string]any{"name": "/history"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST run /history: %d %s", resp.StatusCode, raw)
	}
}

func TestCommandAPIListWithoutRegistryIs501(t *testing.T) {
	site := commandAPINew(t, nil)
	for _, tc := range []struct {
		method, path string
	}{
		{http.MethodGet, "/api/commands"},
		{http.MethodPost, "/api/commands/run"},
	} {
		resp, raw := site.do(tc.method, tc.path, map[string]any{"name": "history"})
		if resp.StatusCode != http.StatusNotImplemented {
			t.Fatalf("%s %s: %d %s", tc.method, tc.path, resp.StatusCode, raw)
		}
		if body := histError(t, raw); body.Error.Code != "internal" ||
			body.Error.Message != "commands are not wired in this adapter yet" {
			t.Fatalf("%s %s error %+v", tc.method, tc.path, body)
		}
	}
}

func TestCommandAPIRefusals(t *testing.T) {
	svc := session.NewMemory(session.MemoryOptions{})
	site := commandAPINew(t, commandAPIBuildOptions(t, svc))

	for _, name := range []string{"resume", "set", "clear", "exit", "cd"} {
		resp, raw := site.do(http.MethodPost, "/api/commands/run", map[string]any{"name": name})
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("run %q: %d %s", name, resp.StatusCode, raw)
		}
		if body := histError(t, raw); body.Error.Code != "forbidden" ||
			body.Error.Message != "command is not runnable from the web page" {
			t.Fatalf("run %q error %+v", name, body)
		}
	}
	resp, raw := site.do(http.MethodPost, "/api/commands/run", map[string]any{"name": "not-a-command"})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("unknown: %d %s", resp.StatusCode, raw)
	}
	if body := histError(t, raw); body.Error.Code != "bad_request" || body.Error.Message != "unknown command" {
		t.Fatalf("unknown error %+v", body)
	}
	req, err := http.NewRequest(http.MethodPost, site.base+"/api/commands/run", strings.NewReader("{"))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err = site.browser.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid body: %d %s", resp.StatusCode, raw)
	}
	if body := histError(t, raw); body.Error.Message != "invalid command request" {
		t.Fatalf("invalid body error %+v", body)
	}

	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/api/commands/run"},
		{http.MethodPut, "/api/commands"},
		{http.MethodDelete, "/api/commands"},
	} {
		resp, raw := site.do(tc.method, tc.path, nil)
		if resp.StatusCode != http.StatusMethodNotAllowed {
			t.Fatalf("%s %s: %d %s", tc.method, tc.path, resp.StatusCode, raw)
		}
		if body := histError(t, raw); body.Error.Code != "bad_request" || body.Error.Message != "method not allowed" {
			t.Fatalf("%s %s error %+v", tc.method, tc.path, body)
		}
	}
}

func TestCommandAPIActiveTurnIsBusy(t *testing.T) {
	svc := session.NewMemory(session.MemoryOptions{})
	started := make(chan struct{}, 1)
	done := make(chan struct{})
	start := func(ctx context.Context, _ TurnRequest, _ event.Sink, _ interaction.Interactor) turn.Result {
		select {
		case started <- struct{}{}:
		default:
		}
		<-ctx.Done()
		close(done)
		return turn.Result{ExitCode: 130}
	}
	site := commandAPINewWithStart(t, commandAPIBuildOptions(t, svc), start)
	resp, raw := site.do(http.MethodPost, "/api/turns", map[string]any{"text": "blocking turn"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /api/turns: %d %s", resp.StatusCode, raw)
	}
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("turn did not start")
	}
	// Listing stays available while a turn runs.
	resp, raw = site.do(http.MethodGet, "/api/commands", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list during turn: %d %s", resp.StatusCode, raw)
	}
	resp, raw = site.do(http.MethodPost, "/api/commands/run", map[string]any{"name": "history"})
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("run during turn: %d %s", resp.StatusCode, raw)
	}
	if body := histError(t, raw); body.Error.Code != "busy" ||
		body.Error.Message != "a turn is active in this process; stop it before running a command" {
		t.Fatalf("busy error %+v", body)
	}
	if resp, raw := site.do(http.MethodPost, "/api/turns/active/cancel", nil); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("cancel: %d %s", resp.StatusCode, raw)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("turn did not stop after cancel")
	}
}
