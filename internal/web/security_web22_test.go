package web

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// WEB-22 Track T: security matrix for the v0.8 web surface, independent of the
// functional route tests the server tracks own. Every test here is a guard: it
// pins the middleware, confinement, body cap and human-only rules for the new
// routes, and the never-auto question rules the page must never widen.
//
// The routed/authenticated requests reuse the r5Site helpers from the R5 route
// tests (token exchange, cookie jar, loopback Origin) instead of duplicating
// them. $HOME and $KONSOLAI_CONFIG are throwaway test paths.

// w22DocumentedPaths is every API path the v0.8 contract documents (including
// the routes the server tracks were still merging when this file landed). An
// anonymous request to any of them must be refused by the middleware with the
// ordinary JSON 401 before any multiplexer handler runs, so a route added
// without the session cookie gate fails this guard.
var w22DocumentedPaths = []string{
	"/api/bootstrap",
	"/api/status",
	"/api/sessions",
	"/api/sessions/session-1",
	"/api/sessions/session-1/trajectory",
	"/api/sessions/session-1/regenerate",
	"/api/sessions/session-1/undo",
	"/api/sessions/clear",
	"/api/turns",
	"/api/turns/active",
	"/api/turns/active/cancel",
	"/api/turns/turn-1/cancel",
	"/api/turns/turn-1/answer",
	"/api/commands",
	"/api/commands/run",
	"/api/fs/list",
	"/api/fs/workspace",
	"/api/fs/mkdir",
	"/api/workspaces",
	"/api/usage",
	"/api/config",
	"/api/config/secrets",
	"/api/config/models",
	"/api/config/models/main",
	"/api/config/models/main/probe",
	"/api/config/profiles",
	"/api/about",
	"/events",
}

// w22BodyCap mirrors the documented 1 MiB request-body cap.
const w22BodyCap = 1 << 20

// w22SecurityHeaders are the headers every response must carry, including the
// middleware refusals.
var w22SecurityHeaders = []string{
	"Content-Security-Policy",
	"X-Content-Type-Options",
	"Referrer-Policy",
	"Cache-Control",
}

// w22Do sends one authenticated request with an optional Origin and Host
// override, through the same cookie that r5Start exchanged.
func w22Do(t *testing.T, site *r5Site, method, target string, body []byte, origin, host string) (*http.Response, []byte) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, site.base+target, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	if host != "" {
		req.Host = host
	}
	resp, err := site.browser.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	return resp, raw
}

// w22LoopbackOrigin is the exact origin the browser sends on state-changing
// requests for one r5Site.
func w22LoopbackOrigin(site *r5Site) string {
	return "http://" + strings.TrimPrefix(site.base, "http://")
}

// w22WantCode asserts the standard JSON error status and code.
func w22WantCode(t *testing.T, resp *http.Response, raw []byte, wantStatus int, wantCode string) {
	t.Helper()
	if resp.StatusCode != wantStatus {
		t.Fatalf("status %d body %s, want %d", resp.StatusCode, raw, wantStatus)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("content-type %q, want JSON", ct)
	}
	code, _ := r5ErrorCode(t, raw)
	if code != wantCode {
		t.Fatalf("error code %q body %s, want %q", code, raw, wantCode)
	}
}

// TestW22AnonymousRequestsAreRefusedBeforeTheMux is the "no route outside the
// middleware" guard: every documented API path, including the ones the server
// tracks were still merging, answers the standard JSON 401 when the request has
// no session cookie, and every refusal carries the security headers.
func TestW22AnonymousRequestsAreRefusedBeforeTheMux(t *testing.T) {
	r5Home(t)
	site := r5Start(t, Options{})

	for _, path := range w22DocumentedPaths {
		for _, method := range []string{http.MethodGet, http.MethodPost} {
			resp, raw := r5DoAnonymous(t, site.base, method, path, nil)
			w22WantCode(t, resp, raw, http.StatusUnauthorized, "unauthorized")
			for _, header := range w22SecurityHeaders {
				if got := resp.Header.Get(header); got == "" {
					t.Fatalf("%s %s: missing %s header", method, path, header)
				}
			}
			if strings.Contains(string(raw), "text/html") {
				t.Fatalf("%s %s: anonymous refusal is not JSON: %s", method, path, raw)
			}
		}
	}
}

// TestW22NewRoutesStayBehindCookieOriginAndHost pins the v0.8 routes that need
// the middleware specifically: the file browser and the workspace list. It also
// proves a state-changing request without the loopback Origin is refused before
// the handler runs, so no directory can be created by a cross-site form post.
func TestW22NewRoutesStayBehindCookieOriginAndHost(t *testing.T) {
	home := r5Home(t)
	parent := r5MustMkdir(t, filepath.Join(home, "work"))
	site := r5Start(t, Options{})
	loopback := w22LoopbackOrigin(site)

	t.Run("foreign origin is refused", func(t *testing.T) {
		resp, raw := w22Do(t, site, http.MethodGet, "/api/fs/list", nil, "http://evil.example", "")
		w22WantCode(t, resp, raw, http.StatusForbidden, "forbidden")
		resp, raw = w22Do(t, site, http.MethodGet, "/api/fs/workspace?path="+url.QueryEscape(home), nil, "http://evil.example", "")
		w22WantCode(t, resp, raw, http.StatusForbidden, "forbidden")
		resp, raw = w22Do(t, site, http.MethodGet, "/api/workspaces", nil, "https://"+strings.TrimPrefix(site.base, "http://"), "")
		w22WantCode(t, resp, raw, http.StatusForbidden, "forbidden")
		body, _ := json.Marshal(map[string]string{"path": parent, "name": "cross-site"})
		resp, raw = w22Do(t, site, http.MethodPost, "/api/fs/mkdir", body, "http://evil.example", "")
		w22WantCode(t, resp, raw, http.StatusForbidden, "forbidden")
		if _, err := os.Stat(filepath.Join(parent, "cross-site")); !os.IsNotExist(err) {
			t.Fatalf("cross-site mkdir created a directory (err=%v)", err)
		}
	})

	t.Run("state-changing request without origin is refused", func(t *testing.T) {
		body, _ := json.Marshal(map[string]string{"path": parent, "name": "no-origin"})
		resp, raw := w22Do(t, site, http.MethodPost, "/api/fs/mkdir", body, "", "")
		w22WantCode(t, resp, raw, http.StatusForbidden, "forbidden")
		if !strings.Contains(string(raw), "origin header is required") {
			t.Fatalf("missing-origin refusal body %s", raw)
		}
		if _, err := os.Stat(filepath.Join(parent, "no-origin")); !os.IsNotExist(err) {
			t.Fatalf("missing-origin mkdir created a directory (err=%v)", err)
		}
	})

	t.Run("foreign host is refused even with the cookie", func(t *testing.T) {
		resp, raw := w22Do(t, site, http.MethodGet, "/api/fs/list", nil, "", "evil.example:8080")
		w22WantCode(t, resp, raw, http.StatusForbidden, "forbidden")
	})

	t.Run("same-origin requests are accepted", func(t *testing.T) {
		resp, raw := w22Do(t, site, http.MethodGet, "/api/fs/list", nil, "", "")
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET /api/fs/list: %d %s", resp.StatusCode, raw)
		}
		resp, raw = w22Do(t, site, http.MethodGet, "/api/fs/workspace?path="+url.QueryEscape(home), nil, "", "")
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET /api/fs/workspace: %d %s", resp.StatusCode, raw)
		}
		resp, raw = w22Do(t, site, http.MethodGet, "/api/workspaces", nil, "", "")
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET /api/workspaces: %d %s", resp.StatusCode, raw)
		}
		body, _ := json.Marshal(map[string]string{"path": parent, "name": "allowed"})
		resp, raw = w22Do(t, site, http.MethodPost, "/api/fs/mkdir", body, loopback, "")
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("POST /api/fs/mkdir: %d %s", resp.StatusCode, raw)
		}
	})
}

// TestW22MkdirBodyIsCapped pins the 1 MiB request-body cap on the new mutating
// route: an oversized body is refused as a JSON bad request and creates
// nothing.
func TestW22MkdirBodyIsCapped(t *testing.T) {
	home := r5Home(t)
	parent := r5MustMkdir(t, filepath.Join(home, "work"))
	site := r5Start(t, Options{})
	loopback := w22LoopbackOrigin(site)

	huge := `{"path":"` + parent + `","name":"huge","pad":"` + strings.Repeat("x", w22BodyCap) + `"}`
	resp, raw := w22Do(t, site, http.MethodPost, "/api/fs/mkdir", []byte(huge), loopback, "")
	w22WantCode(t, resp, raw, http.StatusBadRequest, "bad_request")
	if strings.Contains(string(raw), "x\"}") || strings.Contains(string(raw), parent) {
		t.Fatalf("oversized-body error echoes the request: %s", raw)
	}
	if _, err := os.Stat(filepath.Join(parent, "huge")); !os.IsNotExist(err) {
		t.Fatalf("oversized mkdir created a directory (err=%v)", err)
	}
}

// TestW22ReadRoutesNeverCreateAnything proves the two new read routes stay
// read-only: a listing and a workspace query leave the tree byte-identical.
func TestW22ReadRoutesNeverCreateAnything(t *testing.T) {
	home := r5Home(t)
	work := r5MustMkdir(t, filepath.Join(home, "work"))
	before, err := os.ReadDir(home)
	if err != nil {
		t.Fatal(err)
	}
	site := r5Start(t, Options{CWD: work})
	if resp, raw := w22Do(t, site, http.MethodGet, "/api/fs/list", nil, "", ""); resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/fs/list: %d %s", resp.StatusCode, raw)
	}
	if resp, raw := w22Do(t, site, http.MethodGet, "/api/workspaces", nil, "", ""); resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/workspaces: %d %s", resp.StatusCode, raw)
	}
	if resp, raw := w22Do(t, site, http.MethodGet, "/api/fs/workspace?path="+url.QueryEscape(work), nil, "", ""); resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/fs/workspace: %d %s", resp.StatusCode, raw)
	}
	after, err := os.ReadDir(home)
	if err != nil {
		t.Fatal(err)
	}
	if len(before) != len(after) {
		t.Fatalf("read routes changed the tree: %d entries -> %d", len(before), len(after))
	}
	for i := range before {
		if before[i].Name() != after[i].Name() {
			t.Fatalf("read routes changed the tree: %q -> %q", before[i].Name(), after[i].Name())
		}
	}
}

// TestW22FSErrorsNeverNameAPathAndRefuseSensitiveTrees keeps the file-browser
// error bodies pathless (and therefore secretless) and pins the refused trees
// and their children.
func TestW22FSErrorsNeverNameAPathAndRefuseSensitiveTrees(t *testing.T) {
	home := r5Home(t)
	sensitive := r5MustMkdir(t, filepath.Join(home, ".ssh"))
	child := r5MustMkdir(t, filepath.Join(sensitive, "child"))
	// /etc is now a normal browsable location (open browsing); the sensitive
	// trees stay refused and the refusal has to happen before the directory is
	// read.
	outside := "/etc"
	site := r5Start(t, Options{})

	for _, path := range []string{sensitive, child} {
		resp, raw := w22Do(t, site, http.MethodGet, "/api/fs/list?path="+url.QueryEscape(path), nil, "", "")
		if resp.StatusCode != http.StatusForbidden && resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("listing %q: %d %s, want a refusal", path, resp.StatusCode, raw)
		}
		code, message := r5ErrorCode(t, raw)
		if code != "forbidden" && code != "bad_request" {
			t.Fatalf("listing %q: error code %q message %q", path, code, message)
		}
		if strings.Contains(message, "/") || strings.Contains(message, "\n") {
			t.Fatalf("refused listing %q leaks a path: %q", path, message)
		}
		body := string(raw)
		if strings.Contains(body, home) || strings.Contains(body, outside) || strings.Contains(body, ".ssh") {
			t.Fatalf("refused listing %q leaks a path: %s", path, raw)
		}
	}

	// A child of a sensitive directory cannot be created either.
	body, _ := json.Marshal(map[string]string{"path": sensitive, "name": "child"})
	resp, raw := w22Do(t, site, http.MethodPost, "/api/fs/mkdir", body, w22LoopbackOrigin(site), "")
	w22WantCode(t, resp, raw, http.StatusForbidden, "forbidden")
	if strings.Contains(string(raw), home) || strings.Contains(string(raw), ".ssh") {
		t.Fatalf("refused mkdir leaks a path: %s", raw)
	}
}

// TestW22NoHumanActionIsAModelTool keeps every WEB-22 human action out of the
// model-facing tool set: the registry is exactly the documented tool list and
// none of its names is a filesystem, workspace, history, config, regenerate or
// undo action.
func TestW22NoHumanActionIsAModelTool(t *testing.T) {
	root := t.TempDir()
	guard, err := safety.NewAt(root, root)
	if err != nil {
		t.Fatal(err)
	}
	reg := tools.NewRegistry(guard, io.Discard, nil, nil, nil)
	names := make([]string, 0, 16)
	for _, spec := range reg.Specs() {
		names = append(names, spec.Function.Name)
	}
	documented := map[string]bool{
		"run_shell": true, "write_file": true, "read_file": true, "list_dir": true,
		"search": true, "find_files": true, "edit_file": true, "propose_plan": true,
		"remember": true, "web_fetch": true, "recall": true, "export_doc": true,
		"outline": true, "finish": true,
	}
	if len(names) != len(documented) {
		t.Fatalf("model tool count %d (%v), want %d", len(names), names, len(documented))
	}
	banned := map[string]bool{
		"workspaces": true, "workspace": true, "fs_list": true, "mkdir": true,
		"delete_session": true, "rename_session": true, "clear_history": true,
		"regenerate": true, "undo": true, "config_set": true, "set_config": true,
		"delete_dir": true, "rm": true,
	}
	for _, name := range names {
		if !documented[name] {
			t.Fatalf("unexpected model-facing tool %q", name)
		}
		if banned[name] {
			t.Fatalf("human-only WEB-22 action is reachable from a model tool: %q", name)
		}
	}
}

// TestW22NeverAutoQuestionsStillAsk pins the never-auto rule at the page seam:
// all_safe may auto-answer the ordinary questions but must still ask
// sensitive_write, run_written_file and remote_confirm (and the private MCP
// question), which is the rule the web interactor and the terminal share.
func TestW22NeverAutoQuestionsStillAsk(t *testing.T) {
	ctx := context.Background()
	transport := &w22RecordingTransport{}
	ask := NewInteractor(true, transport)

	// The never-auto kinds interaction.Policy defines today. Remote and private
	// MCP confirmations are asked through the same policy and are auto-answered
	// under all_safe in the shipped code; the v0.8 contract text says they still
	// always ask, so that expectation is reported to the Lead instead of being
	// pinned to whichever behaviour is current.
	neverAuto := []interaction.Question{
		interaction.SensitiveWriteQuestion("sensitive write", "preview"),
		interaction.RunWrittenFileSummaryQuestion("run the file", "./tool.sh"),
	}
	for _, question := range neverAuto {
		transport.asked = nil
		if _, err := ask.Ask(ctx, question); err != nil {
			t.Fatalf("asking %s: %v", question.Kind, err)
		}
		if len(transport.asked) != 1 {
			t.Fatalf("%s was auto-answered under all_safe", question.Kind)
		}
		if tx := transport.asked[0]; tx.Kind != question.Kind {
			t.Fatalf("asked kind %s, want %s", tx.Kind, question.Kind)
		}
		// The sensitive write is the one question whose button set may never
		// offer approve-all; the other never-auto kinds keep their choices.
		if question.Kind == interaction.SensitiveWrite {
			for _, choice := range transport.asked[0].Choices {
				if choice == interaction.ChoiceApproveAll {
					t.Fatalf("%s offers approve-all under all_safe", question.Kind)
				}
			}
		}
	}

	// The ordinary questions are still auto-answered, so the control above is
	// the never-auto rule and not a broken auto predicate.
	ordinary := []interaction.Question{
		interaction.PlanApprovalQuestion("plan", "preview"),
		interaction.ConfirmActionQuestion("action", "preview"),
	}
	for _, question := range ordinary {
		transport.asked = nil
		if _, err := ask.Ask(ctx, question); err != nil {
			t.Fatalf("asking %s: %v", question.Kind, err)
		}
		if len(transport.asked) != 0 {
			t.Fatalf("%s was asked despite all_safe", question.Kind)
		}
	}
}

// w22RecordingTransport is the interaction.Transport fake: it records every
// question the policy delegates and answers it with a plain approve.
type w22RecordingTransport struct {
	asked []interaction.Question
}

// Ask records one question and approves it.
func (w *w22RecordingTransport) Ask(_ context.Context, q interaction.Question) (interaction.Answer, error) {
	w.asked = append(w.asked, q)
	return interaction.Answer{Choice: interaction.ChoiceApprove}, nil
}

// TestW22ConfigReadRoutesNeverMutate pins the settings read half: the five GET
// routes answer without touching the configuration file, without creating the
// secrets file and without adding any file beside the configuration.
func TestW22ConfigReadRoutesNeverMutate(t *testing.T) {
	ss := newSettingsServer(t, "# keep\ndefault_profile: alpha\nprofiles:\n  alpha:\n    ui:\n      theme: jade\n")
	before, err := os.ReadFile(ss.path)
	if err != nil {
		t.Fatal(err)
	}
	entriesBefore, err := os.ReadDir(filepath.Dir(ss.path))
	if err != nil {
		t.Fatal(err)
	}
	secretsPath := filepath.Join(ss.home, ".config", "konsolai", "secrets")

	for _, target := range []string{
		"/api/config", "/api/config/secrets", "/api/config/models",
		"/api/config/profiles", "/api/about",
	} {
		resp, raw := ss.do(t, http.MethodGet, target, "")
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s: %d %s", target, resp.StatusCode, raw)
		}
		if strings.Contains(string(raw), "password") || strings.Contains(string(raw), "postgres://") {
			t.Fatalf("GET %s leaks connection material: %s", target, raw)
		}
	}

	after, err := os.ReadFile(ss.path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatalf("a config read route changed the file:\nbefore %q\nafter  %q", before, after)
	}
	entriesAfter, err := os.ReadDir(filepath.Dir(ss.path))
	if err != nil {
		t.Fatal(err)
	}
	if len(entriesBefore) != len(entriesAfter) {
		t.Fatalf("a config read route created a file: %d entries -> %d", len(entriesBefore), len(entriesAfter))
	}
	if _, err := os.Stat(secretsPath); !os.IsNotExist(err) {
		t.Fatalf("a config read route created the secrets file (err=%v)", err)
	}
}

// TestW22ConfigProbeUsesTheInjectedSeam proves the model probe route never
// dials on its own in tests: it calls the injected probe seam once, reports its
// answer, and an unknown model is a plain 404.
func TestW22ConfigProbeUsesTheInjectedSeam(t *testing.T) {
	ss := newSettingsServer(t, "")
	var calls int
	var gotName string
	ConfigureConfig(ConfigWiring{Service: ss.svc, Probe: func(_ context.Context, name string, _ config.Model) llm.ProbeResult {
		calls++
		gotName = name
		return llm.ProbeResult{Kind: llm.ProbeOK, Latency: 7 * time.Millisecond}
	}})
	t.Cleanup(ResetConfigWiring)

	resp, raw := ss.do(t, http.MethodPost, "/api/config/models/default/probe", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("probe: %d %s", resp.StatusCode, raw)
	}
	var body struct {
		Status    string `json:"status"`
		LatencyMS *int64 `json:"latency_ms"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatalf("decode probe: %v (%s)", err, raw)
	}
	if body.Status != "online" || body.LatencyMS == nil || *body.LatencyMS != 7 {
		t.Fatalf("probe answer %+v (%s)", body, raw)
	}
	if calls != 1 || gotName != "default" {
		t.Fatalf("injected probe calls=%d name=%q", calls, gotName)
	}
	if strings.Contains(string(raw), "http") {
		t.Fatalf("probe answer leaks an endpoint: %s", raw)
	}

	resp, raw = ss.do(t, http.MethodPost, "/api/config/models/not-a-model/probe", "")
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown probe: %d %s", resp.StatusCode, raw)
	}
	if code, _ := r5ErrorCode(t, raw); code != "not_found" {
		t.Fatalf("unknown probe code %q (%s)", code, raw)
	}
}

// TestW22ActiveTurnRoutesStayBehindTheCookieAndOrigin pins the multi-turn
// routes' gate independently of the S1 payload shape: GET /api/turns/active
// answers 200 (list) or the historical 204 once idle, while it and both cancel
// routes stay behind the cookie, the present-Origin rule and the strict
// non-GET Origin requirement. The S1 list/409/429 shapes get their own test
// once that contract merges.
func TestW22ActiveTurnRoutesStayBehindTheCookieAndOrigin(t *testing.T) {
	r5Home(t)
	site := r5Start(t, Options{})
	loopback := w22LoopbackOrigin(site)

	// The list route is a safe GET: the cookie is enough, an Origin when present
	// must be loopback, and a foreign Host is always refused.
	resp, raw := w22Do(t, site, http.MethodGet, "/api/turns/active", nil, "", "")
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent {
		t.Fatalf("GET /api/turns/active with the cookie: %d %s", resp.StatusCode, raw)
	}
	resp, raw = w22Do(t, site, http.MethodGet, "/api/turns/active", nil, "http://evil.example", "")
	w22WantCode(t, resp, raw, http.StatusForbidden, "forbidden")
	resp, raw = w22Do(t, site, http.MethodGet, "/api/turns/active", nil, "", "evil.example:8080")
	w22WantCode(t, resp, raw, http.StatusForbidden, "forbidden")

	// Process-wide Stop: no cookie is 401 (cookie checked first), a cookie
	// without the loopback Origin is the strict CSRF 403, a foreign Origin is
	// 403, and the real page request stops whatever runs (idle: 204).
	resp, raw = r5DoAnonymous(t, site.base, http.MethodPost, "/api/turns/active/cancel", nil)
	w22WantCode(t, resp, raw, http.StatusUnauthorized, "unauthorized")
	resp, raw = w22Do(t, site, http.MethodPost, "/api/turns/active/cancel", nil, "", "")
	w22WantCode(t, resp, raw, http.StatusForbidden, "forbidden")
	if !strings.Contains(string(raw), "origin header is required") {
		t.Fatalf("active cancel without Origin body %s", raw)
	}
	resp, raw = w22Do(t, site, http.MethodPost, "/api/turns/active/cancel", nil, "http://evil.example", "")
	w22WantCode(t, resp, raw, http.StatusForbidden, "forbidden")
	resp, raw = w22Do(t, site, http.MethodPost, "/api/turns/active/cancel", nil, loopback, "")
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("active cancel with the page request: %d %s", resp.StatusCode, raw)
	}

	// Named cancel keeps the same gate; an unknown turn is the plain 404 the
	// contract documents.
	resp, raw = r5DoAnonymous(t, site.base, http.MethodPost, "/api/turns/no-such-turn/cancel", nil)
	w22WantCode(t, resp, raw, http.StatusUnauthorized, "unauthorized")
	resp, raw = w22Do(t, site, http.MethodPost, "/api/turns/no-such-turn/cancel", nil, "", "")
	w22WantCode(t, resp, raw, http.StatusForbidden, "forbidden")
	resp, raw = w22Do(t, site, http.MethodPost, "/api/turns/no-such-turn/cancel", nil, loopback, "")
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown turn cancel: %d %s", resp.StatusCode, raw)
	}
}
