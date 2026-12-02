package web_test

// WEB-18 Q1: recorded page API scenarios. The WEB-17 fixtures record the SSE
// frame sequences of turns; these fixtures record the request/response
// exchanges the WEB-18 page owns outside the stream: the page command API,
// session rename and delete, history clear metadata and clear, and (once the
// paging merge lands) bounded session detail pages.
//
// Every scenario runs through the real chain: web.New with the production
// middleware, the real token exchange and cookie, a loopback Origin on every
// non-GET request, and the real command registry over the in-memory session
// service. KONSOLAI_UPDATE_LIVE_FIXTURES=1 rewrites the files under
// web/tests/fixtures/live/api/; without it a fresh run must match byte for byte.
// Volatile values (session ids, timestamps, ages, cursors) are normalised, so a
// run on another machine is identical. The node replay and SSR-render tests in
// web/tests/live read these bodies and drive the real page components with them.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/commands"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/configsvc"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/web"
)

const (
	// liveAPIVersion is the fixture format for request/response scenarios;
	// version 1 is the WEB-17 frame-sequence format.
	liveAPIVersion = 2
	// liveAPIUpdateEnv rewrites every fixture when it is "1".
	liveAPIUpdateEnv = "KONSOLAI_UPDATE_LIVE_FIXTURES"
	// liveAPIFixturesDir is web/tests/fixtures/live/api from internal/web.
	liveAPIFixturesDir = "../../web/tests/fixtures/live/api"
	// liveAPIToken is the exchange token the recorded site accepts.
	liveAPIToken = "live-api-token"
	// liveAPIProfile is the configured profile the recorded site serves.
	liveAPIProfile = "live-api"
	// liveAPICWD is the deterministic project directory of the scenarios: the
	// project rule compares this string, so no temp path can leak into a fixture.
	liveAPICWD = "/demo/contract"
	// liveAPIOtherCWD is a session of another project the clear scenarios keep.
	liveAPIOtherCWD = "/demo/another"
)

// liveAPIStep is one recorded request/response pair.
type liveAPIStep struct {
	Method string `json:"method"`
	Path   string `json:"path"`
	Status int    `json:"status"`
	Body   any    `json:"body,omitempty"`
}

// liveAPIFixture is one recorded request/response scenario file.
type liveAPIFixture struct {
	Version     int           `json:"version"`
	Scenario    string        `json:"scenario"`
	Description string        `json:"description"`
	Steps       []liveAPIStep `json:"steps"`
	Expect      struct {
		Cards []string `json:"cards"`
	} `json:"expect"`
}

// liveAPIScenario is one named request/response scenario.
type liveAPIScenario struct {
	name        string
	description string
	run         func(t *testing.T, rec *liveAPIRecorder) []liveAPIStep
}

var (
	// liveAPITimestamp matches RFC3339 timestamps inside recorded strings.
	liveAPITimestampPattern = regexp.MustCompile(`\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?Z`)
	// liveAPIAgePattern matches the relative age labels /history prints
	// ("just now", "5m", "2h", "3d").
	liveAPIAgePattern = regexp.MustCompile(`^(just now|\d+[mhd])$`)
)

// liveAPIAlias maps one volatile server value to a stable placeholder.
type liveAPIAlias struct {
	value       string
	placeholder string
}

// liveAPINormalizer replaces volatile values with stable placeholders.
type liveAPINormalizer struct {
	aliases []liveAPIAlias
}

// register records one value under the next numbered placeholder of a kind.
func (n *liveAPINormalizer) register(value, kind string) {
	if value == "" {
		return
	}
	for _, alias := range n.aliases {
		if alias.value == value {
			return
		}
	}
	count := 0
	for _, alias := range n.aliases {
		if strings.HasPrefix(alias.placeholder, kind+"-") {
			count++
		}
	}
	n.aliases = append(n.aliases, liveAPIAlias{value: value, placeholder: fmt.Sprintf("%s-%d", kind, count+1)})
}

// text normalises one recorded string.
func (n *liveAPINormalizer) text(value string) string {
	for _, alias := range n.aliases {
		value = strings.ReplaceAll(value, alias.value, alias.placeholder)
	}
	value = liveAPITimestampPattern.ReplaceAllString(value, "TIMESTAMP")
	if liveAPIAgePattern.MatchString(strings.TrimSpace(value)) {
		return "AGE"
	}
	return value
}

// value normalises one decoded JSON value.
func (n *liveAPINormalizer) value(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, item := range typed {
			switch key {
			case "created_at", "updated_at", "started_at", "ended_at", "checked_at", "last_activity_at":
				out[key] = "TIMESTAMP"
			case "age_ms", "duration_ms", "duration_ns", "max_step_ns", "model_time_ns", "tool_time_ns", "prompt_tokens", "completion_tokens":
				out[key] = 0
			case "next_cursor", "cursor", "before":
				if item == nil || item == "" {
					out[key] = nil
				} else {
					out[key] = "cursor"
				}
			default:
				out[key] = n.value(item)
			}
		}
		return out
	case []any:
		out := make([]any, len(typed))
		for index, item := range typed {
			out[index] = n.value(item)
		}
		return out
	case string:
		return n.text(typed)
	default:
		return value
	}
}

// liveAPIRecorder drives the recorded site exactly as the page does.
type liveAPIRecorder struct {
	t        *testing.T
	srv      *web.Server
	sessions *session.Memory
	base     string
	origin   string
	browser  *http.Client
	norm     liveAPINormalizer
}

// startLiveAPIRecorder builds one real handler chain and performs the token
// exchange; the session service is returned so a scenario can seed rows.
func startLiveAPIRecorder(t *testing.T) *liveAPIRecorder {
	t.Helper()
	sessions := session.NewMemory(session.MemoryOptions{})
	// Settings wiring (R9/R11): a throwaway config file, a throwaway HOME for the
	// secrets file, and an injected probe so no fixture ever dials a network.
	configDir := t.TempDir()
	configPath := filepath.Join(configDir, "config.yaml")
	if err := os.WriteFile(configPath, []byte("# keep\ndefault_profile: alpha\nprofiles:\n  alpha:\n    ui:\n      theme: jade\n  beta:\n    ui:\n      theme: mono\n"), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	home := filepath.Join(configDir, "home")
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatalf("home dir: %v", err)
	}
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", filepath.Join(configDir, "state"))
	t.Setenv("KONSOLAI_PROFILE", "")
	cfgSvc := configsvc.New(configsvc.Options{Path: configPath})
	if _, err := cfgSvc.Load(); err != nil {
		t.Fatalf("load config: %v", err)
	}
	web.ConfigureConfig(web.ConfigWiring{
		Service: cfgSvc,
		Probe: func(context.Context, string, config.Model) llm.ProbeResult {
			return llm.ProbeResult{Kind: llm.ProbeOK, Latency: 7 * time.Millisecond}
		},
	})
	t.Cleanup(web.ResetConfigWiring)
	env := &commands.Env{
		Profile: config.Profile{Name: liveAPIProfile}, Cwd: liveAPICWD, Version: "test",
		Mem: memory.NewGuardService(sessions, nil), Out: io.Discard, Err: io.Discard,
		Interactor: interaction.NewNonInteractive(false),
	}
	srv, err := web.New(web.Options{
		Sessions: sessions, CWD: liveAPICWD, Profile: liveAPIProfile, Version: "test",
		History: "saved", Approval: "ask", Models: []web.Model{{Name: "main", Model: "test"}},
		Token: liveAPIToken,
		Commands: &web.CommandsOptions{
			Registry: commands.Default(),
			Env:      func(context.Context) *commands.Env { return env },
		},
	})
	if err != nil {
		t.Fatalf("web.New: %v", err)
	}
	httpSrv := httptest.NewServer(srv.Handler())
	t.Cleanup(httpSrv.Close)
	t.Cleanup(srv.Shutdown)
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatalf("cookie jar: %v", err)
	}
	browser := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	resp, err := browser.Get(httpSrv.URL + "/?token=" + liveAPIToken)
	if err != nil {
		t.Fatalf("token exchange: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("token exchange: status %d", resp.StatusCode)
	}
	parsed, err := url.Parse(httpSrv.URL)
	if err != nil {
		t.Fatalf("parse base: %v", err)
	}
	return &liveAPIRecorder{
		t: t, srv: srv, sessions: sessions, base: httpSrv.URL,
		origin: "http://" + parsed.Host, browser: browser,
	}
}

// seed creates one stored session and registers its id for normalisation.
func (r *liveAPIRecorder) seed(title, cwd string) string {
	r.t.Helper()
	id, err := r.sessions.CreateSession(context.Background(), store.NewSession{
		Profile: liveAPIProfile, CWD: cwd, Mode: "answer", Model: "test", Title: title,
	})
	if err != nil {
		r.t.Fatalf("seed session %q: %v", title, err)
	}
	r.norm.register(id, "session")
	return id
}

// message appends one stored message so a detail page has bounded content.
func (r *liveAPIRecorder) message(sessionID, role, content string) {
	r.t.Helper()
	seq, err := r.sessions.NextSeq(context.Background(), sessionID)
	if err != nil {
		r.t.Fatalf("next seq: %v", err)
	}
	if err := r.sessions.AppendMessage(context.Background(), sessionID, seq, store.Message{Role: role, Content: content}); err != nil {
		r.t.Fatalf("append message: %v", err)
	}
}

// step performs one request as the page does and returns the recorded pair.
func (r *liveAPIRecorder) step(method, path string, body any) liveAPIStep {
	r.t.Helper()
	recorded, _ := r.stepRaw(method, path, body)
	return recorded
}

// stepRaw is step plus the raw decoded response, so a scenario can feed a value
// from one response into the next request (the opaque paging cursor) while the
// fixture itself records only normalised placeholders.
func (r *liveAPIRecorder) stepRaw(method, path string, body any) (liveAPIStep, any) {
	r.t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			r.t.Fatalf("marshal %s %s body: %v", method, path, err)
		}
		reader = strings.NewReader(string(raw))
	}
	req, err := http.NewRequest(method, r.base+path, reader)
	if err != nil {
		r.t.Fatalf("build %s %s: %v", method, path, err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if method != http.MethodGet && method != http.MethodHead {
		req.Header.Set("Origin", r.origin)
	}
	resp, err := r.browser.Do(req)
	if err != nil {
		r.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		r.t.Fatalf("%s %s: read body: %v", method, path, err)
	}
	recorded := liveAPIStep{Method: method, Path: r.norm.text(path), Status: resp.StatusCode}
	if len(raw) == 0 {
		return recorded, nil
	}
	var decoded any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		r.t.Fatalf("%s %s: body is not JSON: %v (%s)", method, path, err, raw)
	}
	recorded.Body = r.norm.value(decoded)
	return recorded, decoded
}

// liveAPIScenarios is the recorded matrix.
func liveAPIScenarios() []liveAPIScenario {
	return []liveAPIScenario{
		{
			name:        "commands-list",
			description: "the full page command list: every class, and runnable only for data commands",
			run:         liveScenarioCommandsList,
		},
		{
			name:        "command-history",
			description: "a Data-class command run from the page: /history renders the stored sessions as a table",
			run:         liveScenarioCommandHistory,
		},
		{
			name:        "command-refusals",
			description: "the page command API refuses an interactive command and an unknown name",
			run:         liveScenarioCommandRefusals,
		},
		{
			name:        "session-rename",
			description: "PATCH renames one session; the list and the detail show the new title",
			run:         liveScenarioSessionRename,
		},
		{
			name:        "session-delete",
			description: "DELETE removes one session and its detail becomes a plain 404",
			run:         liveScenarioSessionDelete,
		},
		{
			name:        "history-clear-metadata",
			description: "the clear dialog metadata lists both scopes and their exact confirmation phrases",
			run:         liveScenarioClearMetadata,
		},
		{
			name:        "history-clear-project",
			description: "clear project deletes only the configured project's sessions and keeps facts",
			run:         liveScenarioClearProject,
		},
		{
			name:        "history-clear-all",
			description: "clear all deletes only the configured profile's sessions",
			run:         liveScenarioClearAll,
		},
		{
			name:        "session-paging",
			description: "bounded session detail pages: the newest messages, the opaque older-page cursor and the validated 400s",
			run:         liveScenarioSessionPaging,
		},
		{
			name:        "session-changes",
			description: "the bounded detail caps one oversized file-change diff and marks it without changing the store",
			run:         liveScenarioSessionChanges,
		},
		{
			name:        "config-read",
			description: "the settings page reads salient config key rows and the write-only secret listing; a secret key never carries a value",
			run:         liveScenarioConfigRead,
		},
		{
			name:        "config-write",
			description: "the settings page writes one config key and one write-only secret, then reads them back without a secret value",
			run:         liveScenarioConfigWrite,
		},
	}
}

// liveScenarioCommandsList records the command listing.
func liveScenarioCommandsList(t *testing.T, rec *liveAPIRecorder) []liveAPIStep {
	t.Helper()
	return []liveAPIStep{rec.step(http.MethodGet, "/api/commands", nil)}
}

// liveScenarioCommandHistory records /history over two seeded sessions.
func liveScenarioCommandHistory(t *testing.T, rec *liveAPIRecorder) []liveAPIStep {
	t.Helper()
	rec.seed("First stored session", liveAPICWD)
	rec.seed("Second stored session", liveAPIOtherCWD)
	return []liveAPIStep{
		rec.step(http.MethodPost, "/api/commands/run", map[string]any{"name": "history"}),
	}
}

// liveScenarioCommandRefusals records the two refusal families.
func liveScenarioCommandRefusals(t *testing.T, rec *liveAPIRecorder) []liveAPIStep {
	t.Helper()
	return []liveAPIStep{
		rec.step(http.MethodPost, "/api/commands/run", map[string]any{"name": "set"}),
		rec.step(http.MethodPost, "/api/commands/run", map[string]any{"name": "definitely-not-a-command"}),
	}
}

// liveScenarioSessionRename records a rename and the two reads that show it.
func liveScenarioSessionRename(t *testing.T, rec *liveAPIRecorder) []liveAPIStep {
	t.Helper()
	id := rec.seed("Original title", liveAPICWD)
	return []liveAPIStep{
		rec.step(http.MethodPatch, "/api/sessions/"+url.PathEscape(id), map[string]any{"title": "Renamed title"}),
		rec.step(http.MethodGet, "/api/sessions", nil),
		rec.step(http.MethodGet, "/api/sessions/"+url.PathEscape(id), nil),
	}
}

// liveScenarioSessionDelete records a delete and the 404 the page sees after.
func liveScenarioSessionDelete(t *testing.T, rec *liveAPIRecorder) []liveAPIStep {
	t.Helper()
	id := rec.seed("Delete this session", liveAPICWD)
	return []liveAPIStep{
		rec.step(http.MethodDelete, "/api/sessions/"+url.PathEscape(id), nil),
		rec.step(http.MethodGet, "/api/sessions/"+url.PathEscape(id), nil),
		rec.step(http.MethodGet, "/api/sessions", nil),
	}
}

// liveScenarioClearMetadata records the clear dialog metadata (a pure read).
func liveScenarioClearMetadata(t *testing.T, rec *liveAPIRecorder) []liveAPIStep {
	t.Helper()
	rec.seed("A session that must survive a metadata read", liveAPICWD)
	return []liveAPIStep{
		rec.step(http.MethodGet, "/api/sessions/clear", nil),
	}
}

// liveScenarioClearProject records clear project: one project session is
// deleted, another project's session and the facts are kept.
func liveScenarioClearProject(t *testing.T, rec *liveAPIRecorder) []liveAPIStep {
	t.Helper()
	rec.seed("Project session to clear", liveAPICWD)
	rec.seed("Other project session to keep", liveAPIOtherCWD)
	rec.message(rec.seed("Session with messages to clear", liveAPICWD), "user", "a stored question")
	return []liveAPIStep{
		rec.step(http.MethodPost, "/api/sessions/clear", map[string]any{
			"scope": "project", "confirm": "clear project history",
		}),
		rec.step(http.MethodGet, "/api/sessions", nil),
	}
}

// liveScenarioClearAll records clear all: only the configured profile is
// cleared.
func liveScenarioClearAll(t *testing.T, rec *liveAPIRecorder) []liveAPIStep {
	t.Helper()
	rec.seed("Configured profile session", liveAPICWD)
	otherProfileID, err := rec.sessions.CreateSession(context.Background(), store.NewSession{
		Profile: "another-profile", CWD: liveAPICWD, Mode: "answer", Model: "test", Title: "Another profile session",
	})
	if err != nil {
		t.Fatalf("seed other profile: %v", err)
	}
	rec.norm.register(otherProfileID, "session")
	return []liveAPIStep{
		rec.step(http.MethodPost, "/api/sessions/clear", map[string]any{
			"scope": "all", "confirm": "clear all history",
		}),
		// The other profile's session is invisible to this profile's list, and
		// the recorded step proves the server kept it: the detail read succeeds.
		rec.step(http.MethodGet, "/api/sessions/"+url.PathEscape(otherProfileID), nil),
	}
}

// liveScenarioSessionPaging records the bounded detail pages: the first page and
// the older page through the opaque cursor, plus the two validated 400s.
func liveScenarioSessionPaging(t *testing.T, rec *liveAPIRecorder) []liveAPIStep {
	t.Helper()
	id := rec.seed("Paged session", liveAPICWD)
	for index := 1; index <= 7; index++ {
		role := "user"
		if index%2 == 0 {
			role = "assistant"
		}
		rec.message(id, role, fmt.Sprintf("stored message %d", index))
	}
	base := "/api/sessions/" + url.PathEscape(id)
	first, rawFirst := rec.stepRaw(http.MethodGet, base+"?limit=2", nil)
	cursor, _ := recordValue(rawFirst)["next_cursor"].(string)
	if cursor == "" {
		t.Fatalf("the first detail page carried no cursor: %v", rawFirst)
	}
	rec.norm.register(cursor, "cursor")
	return []liveAPIStep{
		first,
		rec.step(http.MethodGet, base+"?limit=2&before="+url.QueryEscape(cursor), nil),
		rec.step(http.MethodGet, base+"?limit=0", nil),
		rec.step(http.MethodGet, base+"?before=not-a-cursor", nil),
	}
}

// liveScenarioSessionChanges records a detail whose diff is capped by the
// bounded page view (the Changes view renders the capped diff and its marker).
func liveScenarioSessionChanges(t *testing.T, rec *liveAPIRecorder) []liveAPIStep {
	t.Helper()
	id := rec.seed("Changed session", liveAPICWD)
	small := "diff --git a/small.txt b/small.txt\n+small\n"
	big := "diff --git a/big.txt b/big.txt\n" + strings.Repeat("+added line\n", 6000)
	for index, diff := range []string{small, big} {
		if err := rec.sessions.RecordFileChange(context.Background(), store.FileChangeIn{
			SessionID: id, Seq: index + 1, Path: fmt.Sprintf("file-%d.txt", index+1),
			AfterHash: "after", Diff: diff,
		}); err != nil {
			t.Fatalf("seed file change %d: %v", index+1, err)
		}
	}
	return []liveAPIStep{rec.step(http.MethodGet, "/api/sessions/"+url.PathEscape(id), nil)}
}

// liveConfigSalientSections keeps the recorded config fixture readable: the
// fixture is a representative subset of the 129-key table (the shapes the
// settings page renders), not the whole catalog. A nil key set keeps every key
// row of the section (the secrets section).
var liveConfigSalientSections = map[string]map[string]bool{
	"ui":       {"ui.theme": true, "ui.appearance": true},
	"models":   {"roles.main": true, "roles.fast": true},
	"database": {"database.url": true},
	"secrets":  nil,
}

// liveConfigSalientBody reduces one GET /api/config body to the salient
// sections and key rows, keeping each row's full shape.
func liveConfigSalientBody(value any) any {
	body := recordValue(value)
	sectionsRaw, _ := body["sections"].([]any)
	out := make([]any, 0, len(sectionsRaw))
	for _, raw := range sectionsRaw {
		section := recordValue(raw)
		name, _ := section["name"].(string)
		wanted, ok := liveConfigSalientSections[name]
		if !ok {
			continue
		}
		keysRaw, _ := section["keys"].([]any)
		keys := make([]any, 0, len(keysRaw))
		for _, keyRaw := range keysRaw {
			row := recordValue(keyRaw)
			key, _ := row["key"].(string)
			if wanted == nil || wanted[key] {
				keys = append(keys, row)
			}
		}
		if len(keys) == 0 {
			continue
		}
		out = append(out, map[string]any{"name": name, "keys": keys})
	}
	return map[string]any{"sections": out}
}

// assertNoSecretValues scans every config row of a full GET /api/config body:
// a secret-typed row reports set but never a value, and a profile session
// cannot put a credential in any other row.
func assertNoSecretValues(t *testing.T, body any) {
	t.Helper()
	sections, _ := recordValue(body)["sections"].([]any)
	rows := 0
	for _, raw := range sections {
		keysRaw, _ := recordValue(raw)["keys"].([]any)
		for _, keyRaw := range keysRaw {
			row := recordValue(keyRaw)
			rows++
			if row["type"] != "secret" {
				continue
			}
			if _, ok := row["value"]; ok {
				t.Fatalf("secret config row %v carries a value", row["key"])
			}
			if _, ok := row["set"]; !ok {
				t.Fatalf("secret config row %v has no set flag", row["key"])
			}
		}
	}
	if rows < 50 {
		t.Fatalf("the config fixture has only %d key rows", rows)
	}
	if text := mustJSON(t, body); strings.Contains(text, "postgres://") || strings.Contains(text, "password") {
		t.Fatalf("the config payload leaks connection material: %s", text)
	}
}

// mustJSON encodes one value for a substring assertion.
func mustJSON(t *testing.T, value any) string {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	return string(raw)
}

// liveScenarioConfigRead records the settings read surface: the salient config
// key rows (with secret rows value-less) and the secret listing.
func liveScenarioConfigRead(t *testing.T, rec *liveAPIRecorder) []liveAPIStep {
	t.Helper()
	step, full := rec.stepRaw(http.MethodGet, "/api/config", nil)
	assertNoSecretValues(t, full)
	step.Body = liveConfigSalientBody(full)
	return []liveAPIStep{step, rec.step(http.MethodGet, "/api/config/secrets", nil)}
}

// liveScenarioConfigWrite records one config write, one write-only secret write
// and the reads that prove the secret value never comes back.
func liveScenarioConfigWrite(t *testing.T, rec *liveAPIRecorder) []liveAPIStep {
	t.Helper()
	write := rec.step(http.MethodPost, "/api/config", map[string]any{"key": "ui.appearance", "value": "dark"})
	readStep, full := rec.stepRaw(http.MethodGet, "/api/config", nil)
	assertNoSecretValues(t, full)
	appearance := configKeyValue(t, full, "ui.appearance")
	if appearance != "dark" {
		t.Fatalf("ui.appearance after the write is %v", appearance)
	}
	readStep.Body = liveConfigSalientBody(full)
	secret := strings.Join([]string{"sk", "live", "fixture", "only", "value"}, "-")
	secretWrite := rec.step(http.MethodPost, "/api/config/secrets", map[string]any{"name": "default", "value": secret})
	if secretWrite.Status != http.StatusNoContent || secretWrite.Body != nil {
		t.Fatalf("secret write recorded %+v", secretWrite)
	}
	secrets := rec.step(http.MethodGet, "/api/config/secrets", nil)
	if text := mustJSON(t, secrets.Body); strings.Contains(text, secret) {
		t.Fatalf("the secret listing leaked the write-only value: %s", text)
	}
	return []liveAPIStep{write, readStep, secretWrite, secrets}
}

// configKeyValue reads one key's effective value from a full config body.
func configKeyValue(t *testing.T, body any, path string) any {
	t.Helper()
	sections, _ := recordValue(body)["sections"].([]any)
	for _, raw := range sections {
		keysRaw, _ := recordValue(raw)["keys"].([]any)
		for _, keyRaw := range keysRaw {
			row := recordValue(keyRaw)
			if row["key"] == path {
				return row["value"]
			}
		}
	}
	t.Fatalf("config key %s is missing", path)
	return nil
}

// recordFromBody narrows one recorded body to an object, or nil.
func recordFromBody(body any) map[string]any {
	if object, ok := body.(map[string]any); ok {
		return object
	}
	return nil
}

// recordValue narrows one decoded response to an object.
func recordValue(value any) map[string]any {
	if object, ok := value.(map[string]any); ok {
		return object
	}
	return map[string]any{}
}

// TestLiveAPIFixtures records or checks the request/response contract fixtures.
// With KONSOLAI_UPDATE_LIVE_FIXTURES=1 it rewrites
// web/tests/fixtures/live/api; without it a fresh run must match byte for byte.
func TestLiveAPIFixtures(t *testing.T) {
	update := os.Getenv(liveAPIUpdateEnv) == "1"
	dir, err := filepath.Abs(liveAPIFixturesDir)
	if err != nil {
		t.Fatalf("resolve fixture dir: %v", err)
	}
	if update {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("create fixture dir %s: %v", dir, err)
		}
	}
	if !update {
		t.Cleanup(func() { liveAPICheckFixtureTree(t, dir) })
	}
	for _, scenario := range liveAPIScenarios() {
		scenario := scenario
		t.Run(scenario.name, func(t *testing.T) {
			rec := startLiveAPIRecorder(t)
			steps := scenario.run(t, rec)
			fixture := liveAPIFixture{Version: liveAPIVersion, Scenario: scenario.name, Description: scenario.description, Steps: steps}
			fixture.Expect.Cards = liveAPICards(steps)
			raw, err := json.MarshalIndent(fixture, "", "  ")
			if err != nil {
				t.Fatalf("encode fixture: %v", err)
			}
			raw = append(raw, '\n')
			path := filepath.Join(dir, scenario.name+".json")
			if update {
				if err := os.WriteFile(path, raw, 0o644); err != nil {
					t.Fatalf("write %s: %v", path, err)
				}
				return
			}
			stored, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("%s is missing or unreadable (%v); record the fixtures with %s=1 go test ./internal/web -run TestLiveAPIFixtures", path, err, liveAPIUpdateEnv)
			}
			if reason := liveAPIFixtureDiff(stored, fixture); reason != "" {
				t.Fatalf("%s drifted from the live server: %s\nrecord the new contract with %s=1 go test ./internal/web -run TestLiveAPIFixtures", path, reason, liveAPIUpdateEnv)
			}
		})
	}
}

// liveAPICards derives the semantic cards the page must render from the steps.
func liveAPICards(steps []liveAPIStep) []string {
	cards := make([]string, 0, len(steps))
	for _, step := range steps {
		switch {
		case step.Path == "/api/commands" && step.Status == http.StatusOK:
			cards = append(cards, "commands-list")
		case step.Path == "/api/commands/run" && step.Status == http.StatusOK:
			cards = append(cards, "command-result")
		case step.Path == "/api/commands/run" && step.Status == http.StatusForbidden:
			cards = append(cards, "command-refused")
		case step.Path == "/api/sessions/clear" && step.Status == http.StatusOK && step.Method == http.MethodGet:
			cards = append(cards, "clear-dialog")
		case step.Method == http.MethodGet && step.Status == http.StatusOK && strings.HasPrefix(step.Path, "/api/sessions/") && strings.Contains(step.Path, "limit=2"):
			cards = append(cards, "session-page")
		case step.Method == http.MethodGet && step.Status == http.StatusOK && strings.HasPrefix(step.Path, "/api/sessions/"):
			cards = append(cards, "session-detail")
			if object := recordFromBody(step.Body); object != nil {
				if changes, ok := object["file_changes"].([]any); ok {
					for _, change := range changes {
						if item, ok := change.(map[string]any); ok && item["diff_truncated"] == true {
							cards = append(cards, "capped-diff")
						}
					}
				}
			}
		case step.Method == http.MethodGet && step.Status == http.StatusBadRequest && strings.HasPrefix(step.Path, "/api/sessions/"):
			cards = append(cards, "paging-rejected")
		case step.Method == http.MethodGet && step.Path == "/api/sessions" && step.Status == http.StatusOK:
			cards = append(cards, "session-list")
		case step.Method == http.MethodGet && step.Status == http.StatusNotFound:
			cards = append(cards, "session-not-found")
		case step.Method == http.MethodDelete && step.Status == http.StatusNoContent:
			cards = append(cards, "session-deleted")
		case step.Method == http.MethodPatch && step.Status == http.StatusOK:
			cards = append(cards, "session-renamed")
		case step.Method == http.MethodPost && step.Path == "/api/sessions/clear" && step.Status == http.StatusOK:
			cards = append(cards, "history-cleared")
		case step.Method == http.MethodGet && step.Path == "/api/config" && step.Status == http.StatusOK:
			cards = append(cards, "config")
		case step.Method == http.MethodPost && step.Path == "/api/config" && step.Status == http.StatusOK:
			cards = append(cards, "config-write")
		case step.Method == http.MethodGet && step.Path == "/api/config/secrets" && step.Status == http.StatusOK:
			cards = append(cards, "config-secrets")
		case step.Method == http.MethodPost && step.Path == "/api/config/secrets" && step.Status == http.StatusNoContent:
			cards = append(cards, "config-secret-written")
		}
	}
	return cards
}

// liveAPIFixtureDiff explains why a fresh fixture differs from the stored bytes.
func liveAPIFixtureDiff(stored []byte, fresh liveAPIFixture) string {
	var want liveAPIFixture
	if err := json.Unmarshal(stored, &want); err != nil {
		return fmt.Sprintf("stored fixture is not valid JSON: %v", err)
	}
	if want.Version != fresh.Version || want.Scenario != fresh.Scenario {
		return fmt.Sprintf("stored header %q v%d, fresh %q v%d", want.Scenario, want.Version, fresh.Scenario, fresh.Version)
	}
	if len(want.Steps) != len(fresh.Steps) {
		return fmt.Sprintf("stored %d steps, fresh %d", len(want.Steps), len(fresh.Steps))
	}
	for index := range fresh.Steps {
		got, err := json.Marshal(fresh.Steps[index])
		if err != nil {
			return fmt.Sprintf("encode fresh step %d: %v", index, err)
		}
		wantRaw, err := json.Marshal(want.Steps[index])
		if err != nil || string(wantRaw) != string(got) {
			return fmt.Sprintf("step %d (%s %s) differs:\n  stored %s\n  fresh  %s",
				index, fresh.Steps[index].Method, fresh.Steps[index].Path, wantRaw, got)
		}
	}
	if got, err := json.Marshal(fresh.Expect); err != nil {
		return fmt.Sprintf("encode fresh expectation: %v", err)
	} else {
		wantRaw, err := json.Marshal(want.Expect)
		if err != nil || string(wantRaw) != string(got) {
			return fmt.Sprintf("expectation differs:\n  stored %s\n  fresh  %s", wantRaw, got)
		}
	}
	return ""
}

// liveAPICheckFixtureTree fails when the api fixture directory has a file no
// scenario records, so a renamed scenario cannot leave a stale contract behind.
func liveAPICheckFixtureTree(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("list fixture dir %s: %v", dir, err)
	}
	want := make(map[string]struct{}, len(liveAPIScenarios()))
	for _, scenario := range liveAPIScenarios() {
		want[scenario.name+".json"] = struct{}{}
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		if _, ok := want[entry.Name()]; !ok {
			t.Fatalf("%s is not recorded by any live API scenario; delete it or add the scenario back", filepath.Join(dir, entry.Name()))
		}
	}
}
