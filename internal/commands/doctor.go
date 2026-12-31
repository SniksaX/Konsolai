package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/configsvc"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/turn"
	"github.com/SniksaX/Konsolai/internal/ui/theme"
	"golang.org/x/term"
)

const (
	chromeFix = "install Chrome or Chromium, not as a snap, or set KONSOLAI_CHROME"
	modelFix  = "start the server of the model, or choose another one with /set model main <name>"
	dbFix     = "/set database <url>"
)

var doctorChromeBins = []string{
	"chromium",
	"chromium-browser",
	"google-chrome-stable",
	"google-chrome",
	"brave",
	"brave-browser",
}

var (
	doctorLookPath = exec.LookPath
	doctorHome     = os.UserHomeDir
	doctorTermSize = defaultTermSize
)

type doctorCheck struct {
	mark   string
	name   string
	detail string
	fix    string
}

// runDoctor is the compatibility wrapper for the legacy Run field; the data
// path is doctorData and Dispatch prefers Command.RunResult.
func runDoctor(ctx context.Context, env *Env, args []string) int {
	res, err := doctorData(ctx, env, args)
	return renderCommandResult(env, res, err)
}

func doctorChecks(ctx context.Context, env *Env) []doctorCheck {
	timeout := env.Profile.ProbeTimeout()
	out := checkConfigFile(env)
	main := checkModels(ctx, env, "main endpoint", "main", env.Profile.MainEndpoint(), modelFix, timeout)
	out = append(out, main)
	out = append(out, checkWindow(ctx, env, "main", main, timeout)...)
	if env.Profile.FastOn() {
		fast := checkModels(ctx, env, "fast endpoint", "fast", env.Profile.FastEndpoint(), "roles.fast", timeout)
		out = append(out, fast)
		out = append(out, checkWindow(ctx, env, "fast", fast, timeout)...)
	}
	out = append(out, checkRemoteModels(env)...)
	out = append(out, mcpChecks(ctx, env)...)
	if strings.TrimSpace(env.Profile.EmbedURL()) != "" {
		out = append(out, checkKind(ctx, "embed endpoint", env.Profile.EmbedURL(), "embed", "roles.embed", timeout))
	}
	if strings.TrimSpace(env.Profile.RerankURL()) != "" {
		out = append(out, checkKind(ctx, "rerank endpoint", env.Profile.RerankURL(), "rerank", "roles.rerank", timeout))
	}
	out = append(out,
		checkThinking(ctx, env, timeout),
		checkDatabase(ctx, env),
		checkEmbedDims(ctx, env),
		checkPgpass(),
		checkChrome(),
		doctorCheck{mark: "✓", name: "clipboard", detail: clipBackend(os.Environ())},
		checkBinary("git", findGit(), "install git"),
		checkTerminal(),
	)
	if env.Sandbox != nil {
		out = append(out, env.Sandbox.check(ctx), memoryLimitCheck(env), lookCheck(ctx, env))
	}
	return out
}

// checkConfigFile looks at the config and its rights. Without a config there is only one
// thing to say.
func checkConfigFile(env *Env) []doctorCheck {
	var svc *configsvc.Service
	path := env.ConfigPath
	if env.ConfigSvc != nil {
		svc = env.ConfigSvc
		path = svc.Path()
	}
	if path == "" {
		path = config.DefaultPath()
	}
	fi, err := os.Stat(path)
	if err != nil {
		return []doctorCheck{{mark: "✗", name: "config file", detail: "missing: no model is connected yet", fix: "start konsolai web and choose a model, or konsolai /config init"}}
	}
	file := doctorCheck{mark: "✓", name: "config file", detail: path}
	if svc != nil {
		if _, err := svc.Load(); err != nil {
			file = doctorCheck{mark: "✗", name: "config file", detail: firstLine(err.Error()), fix: "konsolai /config validate"}
		}
	} else {
		f, err := config.Load(path)
		if err != nil {
			file = doctorCheck{mark: "✗", name: "config file", detail: firstLine(err.Error()), fix: "konsolai /config validate"}
		} else {
			name := env.Profile.Name
			if name == "" {
				name = "default"
			}
			if _, err := f.Resolve(name); err != nil {
				file = doctorCheck{mark: "✗", name: "config file", detail: firstLine(err.Error()), fix: "konsolai /config validate"}
			}
		}
	}
	perm := fi.Mode().Perm()
	mode := doctorCheck{mark: "✓", name: "config mode", detail: fmt.Sprintf("%04o", perm)}
	if perm != 0600 {
		mode = doctorCheck{mark: "✗", name: "config mode", detail: fmt.Sprintf("%04o", perm), fix: "chmod 0600 " + path}
	}
	return []doctorCheck{file, mode}
}

func checkModels(ctx context.Context, env *Env, name, role, endpoint, fix string, timeout time.Duration) doctorCheck {
	if strings.TrimSpace(endpoint) == "" {
		return doctorCheck{mark: "✗", name: name, detail: "unreachable", fix: fix}
	}
	if timeout <= 0 {
		timeout = 300 * time.Millisecond
	}
	c := llm.New(endpoint, "")
	c.SetAPIKey(env.Profile.APIKeyResolver(roleModelName(env.Profile, role)))
	c.SetProbeTimeout(timeout)
	c.SetRemoteProbeTimeout(env.Profile.RemoteProbeTimeout())
	res := c.Probe(ctx)
	switch res.Kind {
	case llm.ProbeOK:
		detail := "ok"
		if len(res.IDs) > 0 {
			detail = strings.Join(limitNames(res.IDs, 8), ", ")
		}
		return doctorCheck{mark: "✓", name: name, detail: detail}
	case llm.ProbeAuthFailed:
		keyFix := modelKeyFixFor(env.Profile, roleModelName(env.Profile, role))
		return doctorCheck{mark: "!", name: name, detail: "auth failed", fix: keyFix}
	case llm.ProbeHTTPError:
		return doctorCheck{mark: "!", name: name, detail: fmt.Sprintf("http %d", res.Status), fix: fix}
	case llm.ProbeSlow:
		slowFix := "ui.probe_timeout_ms"
		if config.URLIsRemote(endpoint) {
			slowFix = "llm.remote_probe_timeout_ms"
		}
		return doctorCheck{mark: "!", name: name, detail: "slow", fix: slowFix}
	default:
		return doctorCheck{mark: "✗", name: name, detail: "unreachable", fix: fix}
	}
}

// checkWindow says how large the context window of a role's model is and who
// says so. endpoint is the check of its server: while that cannot be reached,
// only the settings and the provider can say it.
func checkWindow(ctx context.Context, env *Env, role string, endpoint doctorCheck, timeout time.Duration) []doctorCheck {
	entry := roleModelName(env.Profile, role)
	m, ok := env.Profile.Models[entry]
	if !ok {
		return nil
	}
	c := llm.New(m.Endpoint, m.Model)
	if role == "fast" {
		c = llm.NewFast(m.Endpoint, m.Model)
	}
	c.SetAPIKey(env.Profile.APIKeyResolver(entry))
	c.SetProbeTimeout(timeout)
	c.SetRemoteProbeTimeout(env.Profile.RemoteProbeTimeout())
	c.SetProviderWindow(m.ProviderWindow())
	c.PinContext(m.Context)
	if _, err := c.ResolveModel(ctx); err != nil {
		return nil // the check of the server says why
	}
	n, from := c.Window()
	out := doctorCheck{mark: "✓", name: role + " context window", detail: turn.Tokens(n) + " tokens, from the " + string(from)}
	if from == llm.WindowGuessed {
		if endpoint.mark == "✗" {
			return nil
		}
		out = doctorCheck{mark: "!", name: out.name, detail: "not known, so " + turn.Tokens(n) + " tokens are used", fix: "/set model context " + entry + " <tokens>"}
	}
	return []doctorCheck{out}
}

func checkKind(ctx context.Context, name, endpoint, kind, fix string, timeout time.Duration) doctorCheck {
	_, hit := probe(ctx, endpoint, kind, timeout)
	hit.name = name
	if hit.mark != "✓" {
		hit.fix = fix
	}
	return hit
}

// checkRemoteModels prints one line per model that points outside the machine:
// its host, whether a key is stored (never the key itself), and a warning when
// the traffic is plain HTTP. A missing key or plain HTTP is a warning, not a
// failure, because a reachable endpoint still needs no auth and some hosts
// only speak http.
func checkRemoteModels(env *Env) []doctorCheck {
	if env == nil {
		return nil
	}
	var out []doctorCheck
	for _, name := range env.Profile.ModelNames() {
		m := env.Profile.Models[name]
		if !m.Remote() {
			continue
		}
		detail := config.URLHost(m.Endpoint)
		fixes := []string{}
		if modelKeyPresent(env.Profile, name) {
			detail += ", key present"
		} else {
			detail += ", key absent"
			fixes = append(fixes, modelKeyFix(m, name))
		}
		if endpointScheme(m.Endpoint) == "http" {
			detail += ", plain http (not encrypted)"
			fixes = append(fixes, "models."+name+".endpoint needs https")
		}
		mark := "✓"
		if len(fixes) > 0 {
			mark = "!"
		}
		out = append(out, doctorCheck{
			mark: mark, name: "remote " + name, detail: detail, fix: strings.Join(fixes, "; "),
		})
	}
	return out
}

// modelKeyPresent reports whether a stored or exported key exists for a model.
// Only the presence is used; the key is never read into output.
func modelKeyPresent(c config.Config, name string) bool {
	m, ok := c.Models[name]
	if !ok {
		return false
	}
	if variable := strings.TrimSpace(m.APIKeyVariable()); variable != "" {
		if strings.TrimSpace(os.Getenv(variable)) != "" {
			return true
		}
	}
	key, ok := config.ReadSecret(name)
	return ok && strings.TrimSpace(key) != ""
}

func modelKeyFixFor(c config.Config, name string) string {
	m, ok := c.Models[name]
	if !ok {
		return "/set key " + name
	}
	return modelKeyFix(m, name)
}

func modelKeyFix(m config.Model, name string) string {
	if variable := strings.TrimSpace(m.APIKeyVariable()); variable != "" {
		return "export " + variable + " or /set key " + name
	}
	return "/set key " + name
}

func endpointScheme(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Scheme)
}

func checkThinking(ctx context.Context, env *Env, timeout time.Duration) doctorCheck {
	if !env.Profile.MainThinking() {
		return doctorCheck{mark: "✓", name: "thinking kwargs", detail: "off"}
	}
	endpoint := env.Profile.MainEndpoint()
	roleName := roleModelName(env.Profile, "main")
	key, keyErr := env.Profile.ModelAPIKey(roleName)
	if keyErr != nil {
		return doctorCheck{mark: "!", name: "thinking kwargs", detail: "auth failed", fix: modelKeyFixFor(env.Profile, roleName)}
	}
	if key != "" && endpointScheme(endpoint) == "http" && config.URLIsRemote(endpoint) {
		return doctorCheck{mark: "!", name: "thinking kwargs", detail: "key not sent over plain http", fix: "models." + env.Profile.Roles.Main + ".endpoint needs https"}
	}
	code, err := probeThinking(ctx, endpoint, env.Profile.MainModelID(), key, timeout)
	if err != nil {
		return doctorCheck{mark: "!", name: "thinking kwargs", detail: probeErr(err), fix: "models." + env.Profile.Roles.Main + ".thinking_kwargs"}
	}
	if code >= 400 && code < 500 {
		return doctorCheck{mark: "!", name: "thinking kwargs", detail: fmt.Sprintf("http %d", code), fix: "models." + env.Profile.Roles.Main + ".thinking_kwargs"}
	}
	if code < 200 || code >= 300 {
		return doctorCheck{mark: "!", name: "thinking kwargs", detail: fmt.Sprintf("http %d", code), fix: "models." + env.Profile.Roles.Main + ".thinking_kwargs"}
	}
	return doctorCheck{mark: "✓", name: "thinking kwargs", detail: "accepted"}
}

func checkDatabase(ctx context.Context, env *Env) doctorCheck {
	if strings.TrimSpace(env.Profile.Database.URL) == "" {
		return doctorCheck{mark: "!", name: "database", detail: "not configured, so sessions are gone when Konsolai ends", fix: dbFix}
	}
	var st *store.Store
	if env.Mem != nil {
		st = env.Mem.Store()
	}
	if st == nil {
		return doctorCheck{mark: "✗", name: "database", detail: "cannot connect", fix: dbFix}
	}
	ver, err := st.SchemaVersion(ctx)
	if err != nil {
		return doctorCheck{mark: "✗", name: "database", detail: "schema unknown", fix: dbFix}
	}
	latest, err := store.LatestVersion()
	if err != nil {
		return doctorCheck{mark: "✗", name: "database", detail: "schema unknown", fix: dbFix}
	}
	vec, err := st.HasVector(ctx)
	mark := "✓"
	var fixes []string
	vecText := "present"
	if err != nil {
		mark = "✗"
		vecText = "unknown"
		fixes = append(fixes, "database.url")
	} else if !vec {
		mark = "✗"
		vecText = "missing"
		fixes = append(fixes, "CREATE EXTENSION vector")
	}
	detail := fmt.Sprintf("reachable, pgvector %s, schema %d", vecText, ver)
	if ver != latest {
		mark = "✗"
		detail = fmt.Sprintf("reachable, pgvector %s, schema %d want %d", vecText, ver, latest)
		if ver > latest {
			detail += ", this konsolai is too old for the database"
			fixes = append(fixes, "update konsolai")
		} else {
			fixes = append(fixes, "reopen konsolai so migrations run")
		}
	}
	return doctorCheck{mark: mark, name: "database", detail: detail, fix: strings.Join(fixes, "; ")}
}

func checkPgpass() doctorCheck {
	home, err := doctorHome()
	if err != nil {
		return doctorCheck{mark: "!", name: "pgpass", detail: "home unknown", fix: "chmod 0600 ~/.pgpass"}
	}
	path := filepath.Join(home, ".pgpass")
	fi, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return doctorCheck{mark: "✓", name: "pgpass", detail: "absent"}
		}
		return doctorCheck{mark: "!", name: "pgpass", detail: "unreadable", fix: "chmod 0600 ~/.pgpass"}
	}
	perm := fi.Mode().Perm()
	if perm == 0600 {
		return doctorCheck{mark: "✓", name: "pgpass", detail: "0600"}
	}
	return doctorCheck{mark: "✗", name: "pgpass", detail: fmt.Sprintf("%04o", perm), fix: "chmod 0600 ~/.pgpass"}
}

// checkChrome is no fault without a browser: only some work needs one.
func checkChrome() doctorCheck {
	c := checkBinary("chromium", locateChrome(), chromeFix)
	if c.mark == "✗" {
		c.mark, c.detail = "!", "not found; the look at a changed page and the export to PDF need it"
	}
	return c
}

func checkBinary(name, found, fix string) doctorCheck {
	if found == "" {
		return doctorCheck{mark: "✗", name: name, detail: "not found", fix: fix}
	}
	return doctorCheck{mark: "✓", name: name, detail: found}
}

func checkTerminal() doctorCheck {
	w, h := doctorTermSize()
	nc := "off"
	if os.Getenv("NO_COLOR") != "" {
		nc = "on"
	}
	detail := fmt.Sprintf("color=%s width=%d height=%d NO_COLOR=%s", colorName(), w, h, nc)
	return doctorCheck{mark: "✓", name: "terminal", detail: detail}
}

func locateChrome() string {
	if p := strings.TrimSpace(os.Getenv("KONSOLAI_CHROME")); p != "" {
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			return filepath.Base(p)
		}
		return ""
	}
	for _, name := range doctorChromeBins {
		if p, err := doctorLookPath(name); err == nil && p != "" {
			return name
		}
	}
	return ""
}

func findGit() string {
	if p, err := doctorLookPath("git"); err == nil && p != "" {
		return "git"
	}
	return ""
}

func probe(ctx context.Context, endpoint, kind string, timeout time.Duration) ([]string, doctorCheck) {
	if strings.TrimSpace(endpoint) == "" {
		return nil, doctorCheck{mark: "✗", detail: "unreachable"}
	}
	if timeout <= 0 {
		timeout = 300 * time.Millisecond
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := probeRequest(cctx, endpoint, kind)
	if err != nil {
		return nil, doctorCheck{mark: "✗", detail: "unreachable"}
	}
	resp, err := (&http.Client{Timeout: timeout}).Do(req)
	if err != nil {
		return nil, doctorCheck{mark: "✗", detail: probeErr(err)}
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, doctorCheck{mark: "✗", detail: fmt.Sprintf("http %d", resp.StatusCode)}
	}
	if kind != "models" {
		return nil, doctorCheck{mark: "✓", detail: "ok"}
	}
	var parsed struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &parsed)
	var ids []string
	for _, d := range parsed.Data {
		if d.ID != "" {
			ids = append(ids, d.ID)
		}
	}
	return ids, doctorCheck{mark: "✓", detail: "ok"}
}

func probeRequest(ctx context.Context, endpoint, kind string) (*http.Request, error) {
	endpoint = strings.TrimRight(strings.TrimSpace(endpoint), "/")
	switch kind {
	case "embed":
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint+"/embed", bytes.NewReader([]byte(`{"inputs":["ok"]}`)))
		if err == nil {
			req.Header.Set("Content-Type", "application/json")
		}
		return req, err
	case "rerank":
		return http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"/info", nil)
	default:
		return http.NewRequestWithContext(ctx, http.MethodGet, modelsURL(endpoint), nil)
	}
}

func probeThinking(ctx context.Context, endpoint, model, key string, timeout time.Duration) (int, error) {
	if timeout <= 0 {
		timeout = 300 * time.Millisecond
	}
	if model == "" {
		model = "probe"
	}
	payload := []byte(`{"model":` + jsonString(model) + `,"messages":[{"role":"user","content":"ok"}],"max_tokens":1,"chat_template_kwargs":{"enable_thinking":false}}`)
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	raw := strings.TrimRight(strings.TrimSpace(endpoint), "/") + "/chat/completions"
	req, err := http.NewRequestWithContext(cctx, http.MethodPost, raw, bytes.NewReader(payload))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := (&http.Client{Timeout: timeout}).Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1024))
	return resp.StatusCode, nil
}

func modelsURL(endpoint string) string {
	if strings.HasSuffix(endpoint, "/v1") {
		return endpoint + "/models"
	}
	return endpoint + "/v1/models"
}

func probeErr(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return "timeout"
	}
	var ue *url.Error
	if errors.As(err, &ue) && ue.Timeout() {
		return "timeout"
	}
	return "unreachable"
}

func jsonString(s string) string {
	b, err := json.Marshal(s)
	if err != nil {
		return `""`
	}
	return string(b)
}

func limitNames(names []string, n int) []string {
	if len(names) <= n {
		return names
	}
	out := append([]string{}, names[:n]...)
	out = append(out, fmt.Sprintf("+%d", len(names)-n))
	return out
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

func colorName() string {
	switch theme.Mode() {
	case theme.ColorTrue:
		return "truecolor"
	case theme.Color256:
		return "256"
	default:
		return "none"
	}
}

func defaultTermSize() (int, int) {
	w, h := 80, 24
	if n, ok := envInt("COLUMNS"); ok {
		w = n
	}
	if n, ok := envInt("LINES"); ok {
		h = n
	}
	tw, th, err := term.GetSize(int(os.Stdout.Fd()))
	if err != nil {
		return w, h
	}
	if _, ok := envInt("COLUMNS"); !ok && tw > 0 {
		w = tw
	}
	if _, ok := envInt("LINES"); !ok && th > 0 {
		h = th
	}
	return w, h
}

func envInt(key string) (int, bool) {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return 0, false
	}
	n := 0
	for _, c := range v {
		if c < '0' || c > '9' {
			return 0, false
		}
		n = n*10 + int(c-'0')
	}
	if n <= 0 {
		return 0, false
	}
	return n, true
}
