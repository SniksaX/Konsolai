package commands

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/repo"
	"github.com/SniksaX/Konsolai/internal/result"
	"github.com/SniksaX/Konsolai/internal/turn"
	"github.com/SniksaX/Konsolai/internal/ui"
)

func runStatus(ctx context.Context, env *Env, args []string) int {
	res, err := statusData(ctx, env, args)
	return renderCommandResult(env, res, err)
}

// statusData builds the /status rows as typed key/value data. The renderer
// keeps the historical label column and the muted "not configured" values.
func statusData(ctx context.Context, env *Env, _ []string) (result.Result, error) {
	rows := make([]result.KeyValue, 0, 24)
	add := func(key, value string) { rows = append(rows, result.KeyValue{Key: key, Value: value}) }
	addMuted := func(key, value string) {
		rows = append(rows, result.KeyValue{Key: key, Value: value, Style: result.StyleMuted})
	}
	ver := env.Version
	if ver == "" {
		ver = "dev"
	}
	add("version", ver)
	add("profile", env.Profile.Name)
	ep := env.Profile.MainEndpoint()
	probe := modelsProbe(ctx, env.Profile, env.Profile.Roles.Main, ep)
	add("endpoint", endpointHost(ep, env.Profile.ModelRemote(env.Profile.Roles.Main))+"  "+probe.reach)
	model := env.Profile.MainModelID()
	configured := strings.TrimSpace(model)
	note := ""
	win := 0
	if env.Runner != nil && env.Runner.Client != nil {
		if id, err := env.Runner.Client.ResolveModel(ctx); err == nil && id != "" {
			if model == "" {
				model = id
			}
		} else if err != nil {
			if _, probeErr := llm.AsProbe(err); !probeErr {
				note = resolutionNote(model, err)
				model = dashIfEmpty(model)
			}
		}
		if configured != "" && probe.kind == llm.ProbeOK && !containsID(probe.ids, model) {
			note = "  (not served; server serves: " + strings.Join(limitNames(probe.ids, 8), ", ") + ")"
		}
		win = env.Runner.Client.ContextWindow()
	} else {
		resolved, resolvedNote := servedModel(env.Profile, probe, model)
		model, note = resolved, resolvedNote
	}
	if model == "" {
		model = "-"
	}
	add("model", model+note)
	if win > 0 {
		add("context", fmt.Sprintf("%d", win))
	} else {
		add("context", "unknown")
	}
	fastReach := ""
	if !env.Profile.FastOn() {
		addMuted("fast_endpoint", "not configured")
		addMuted("fast_model", "not configured")
	} else {
		fastEp := env.Profile.FastEndpoint()
		fastProbe := modelsProbe(ctx, env.Profile, env.Profile.Roles.Fast, fastEp)
		fastReach = fastProbe.reach
		fastModel := env.Profile.FastModelID()
		fastNote := ""
		if env.Runner != nil && env.Runner.FastClient != nil {
			if id, err := env.Runner.FastClient.ResolveModel(ctx); err == nil && id != "" {
				if fastModel == "" {
					fastModel = id
				}
			} else if err != nil {
				if _, probeErr := llm.AsProbe(err); !probeErr && fastModel == "" {
					fastModel, fastNote = "-", resolutionNote(fastModel, err)
				}
			}
		} else {
			fastModel, fastNote = servedModel(env.Profile, fastProbe, fastModel)
		}
		if fastModel == "" {
			fastModel = "-"
		}
		add("fast_endpoint", endpointHost(fastEp, env.Profile.ModelRemote(env.Profile.Roles.Fast))+"  "+fastReach)
		add("fast_model", fastModel+fastNote)
	}
	modelsUp, models := 0, 0
	count := func(reach string) {
		models++
		if strings.HasPrefix(reach, "ok") || strings.HasPrefix(reach, "slow") {
			modelsUp++
		}
	}
	if strings.TrimSpace(ep) != "" {
		count(probe.reach)
	}
	if env.Profile.FastOn() {
		count(fastReach)
	}
	routing := "main"
	if env.Runner != nil && env.Runner.RouterSource != "" {
		routing = env.Runner.RouterSource
	} else if strings.HasPrefix(fastReach, "ok") {
		routing = "fast"
	}
	add("routing", routing)
	add("database", dbStatus(ctx, env))
	if startCounts(env) {
		add("memory", memoryCounts(ctx, env))
	}
	cwd := env.Cwd
	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	add("cwd", cwd)
	add("repo", repo.Root(cwd))
	add("clipboard", clipBackend(os.Environ()))
	pol := env.Profile.Agent.BuildThinking
	if pol == "" {
		pol = "plan_step"
	}
	add("build_thinking", pol)
	if env.Sandbox != nil {
		add("sandbox", env.Sandbox.check(ctx).detail)
		add("memory limit", memoryLimitCheck(env).detail)
	}
	if env.Profile.EmbedURL() == "" {
		addMuted("embed", "not configured")
	} else {
		reach := httpReach(ctx, env.Profile.EmbedURL())
		count(reach)
		add("embed", turn.EndpointHost(env.Profile.EmbedURL())+"  "+reach)
	}
	if model, index, state, _ := embedIndexState(ctx, env); state == embedMatch || state == embedMismatch {
		add("embed dims", fmt.Sprintf("%d (index %d)", model, index))
	}
	if env.Profile.RerankURL() == "" {
		addMuted("rerank", "not configured")
	} else {
		reach := httpReach(ctx, env.Profile.RerankURL())
		count(reach)
		add("rerank", turn.EndpointHost(env.Profile.RerankURL())+"  "+reach)
	}
	if startCounts(env) {
		add("models", fmt.Sprintf("%d/%d up", modelsUp, models))
	}
	rows = append(rows, mcpStatusRows(ctx, env)...)
	if env.Mem != nil && env.Mem.Store() != nil && env.Mem.Store().RAGAvailable(ctx) {
		pid := env.ProjectID
		counts, err := env.Mem.Store().ChunkCounts(ctx, env.Profile.Name, pid)
		if err == nil {
			add("chunks", fmt.Sprintf("turn=%d summary=%d web=%d code=%d",
				counts["turn"], counts["summary"], counts["web"], counts["code"]))
		}
		indexed := "no"
		if pid != nil {
			if _, has, err := env.Mem.Store().LastIndexedAt(ctx, *pid); err == nil && has {
				indexed = "yes"
			}
		}
		add("project index", indexed)
	} else if env.Profile.RAGEnabled() {
		add("rag", "unavailable")
	}
	return result.Result{Items: []result.Item{result.KeyValues{Rows: rows}}}, nil
}

// startCounts reports whether /status also shows the counts that the start
// screen of the look leaves out. The web page and one-shot runs keep their rows.
func startCounts(env *Env) bool { return env.InRepl && ui.Look() }

func memoryCounts(ctx context.Context, env *Env) string {
	if env.Mem == nil {
		return "offline"
	}
	svc := env.Mem.Service()
	if svc == nil {
		return "offline"
	}
	cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	facts, sessions, err := svc.WelcomeMemory(cctx, env.Profile.Name, env.ProjectID)
	if err != nil {
		return "offline"
	}
	return fmt.Sprintf("%d facts · %d sessions", facts, sessions)
}

// Why returns why commands run without a sandbox and what the user can do, as
// /doctor says it. Both are "" while there is a sandbox.
func (s *SandboxInfo) Why(ctx context.Context) (why, fix string) {
	if s.Wait(ctx) == "" {
		return "", ""
	}
	c := s.check(ctx)
	_, why, _ = strings.Cut(c.detail, ": ")
	return why, c.fix
}

// mcpStatusRows is the data form of writeMCPStatus: the same labels, count,
// server details and capped tool lines, aligned by the renderer.
func mcpStatusRows(ctx context.Context, env *Env) []result.KeyValue {
	if env == nil {
		return nil
	}
	rows := mcpRows(ctx, env)
	if len(rows) == 0 {
		return []result.KeyValue{{Key: mcpStatusLabel, Value: "not configured", Style: result.StyleMuted}}
	}
	up, total := mcpKnownCount(env)
	out := []result.KeyValue{{Key: mcpStatusLabel, Value: mcpCountText(up, total)}}
	for _, r := range rows {
		out = append(out, result.KeyValue{Key: mcpStatusLabel, Value: r.Name + "  " + mcpDetail(r)})
		shown, more := mcpShownTools(r)
		for _, tool := range shown {
			out = append(out, result.KeyValue{Key: mcpToolLabel, Value: r.Name + ": " + tool})
		}
		if more > 0 {
			out = append(out, result.KeyValue{Key: mcpToolLabel, Value: fmt.Sprintf("%s: +%d more tools", r.Name, more)})
		}
	}
	return out
}

// endpointHost is the endpoint host plus the remote marker /set model appends
// to a remote model's host.
func endpointHost(endpoint string, remote bool) string {
	host := turn.EndpointHost(endpoint)
	if remote {
		host += "  remote"
	}
	return host
}

func httpReach(ctx context.Context, endpoint string) string {
	if endpoint == "" {
		return "unreachable"
	}
	url := strings.TrimRight(endpoint, "/") + "/info"
	cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	t0 := time.Now()
	req, err := http.NewRequestWithContext(cctx, http.MethodGet, url, nil)
	if err != nil {
		return "unreachable"
	}
	resp, err := http.DefaultClient.Do(req)
	d := time.Since(t0).Round(time.Millisecond)
	if err != nil {
		return "unreachable"
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return fmt.Sprintf("error %d %s", resp.StatusCode, d)
	}
	return "ok " + d.String()
}

// modelProbe is one /models probe for the status lines.
type modelProbe struct {
	reach string
	ids   []string
	kind  llm.ProbeKind
}

// modelsProbe probes one role's endpoint with the key the turn would send.
// A local endpoint keeps the 3s status budget; a remote one reads the
// configured remote probe timeout.
func modelsProbe(ctx context.Context, prof config.Profile, role, endpoint string) modelProbe {
	if strings.TrimSpace(endpoint) == "" {
		return modelProbe{reach: "unreachable"}
	}
	c := llm.New(endpoint, "")
	c.SetAPIKey(prof.APIKeyResolver(roleModelName(prof, role)))
	c.SetProbeTimeout(3 * time.Second)
	c.SetRemoteProbeTimeout(prof.RemoteProbeTimeout())
	res := c.Probe(ctx)
	lat := res.Latency.Round(time.Millisecond)
	out := modelProbe{ids: res.IDs, kind: res.Kind}
	switch res.Kind {
	case llm.ProbeOK:
		out.reach = "ok " + lat.String()
	case llm.ProbeSlow:
		out.reach = "slow " + lat.String()
	case llm.ProbeAuthFailed:
		out.reach = "auth failed " + lat.String()
	case llm.ProbeHTTPError:
		out.reach = fmt.Sprintf("http %d %s", res.Status, lat)
	default:
		out.reach = "unreachable"
	}
	return out
}

// servedModel picks the id the status line may show without making one up:
// the configured id when the server serves it, the single served id when the
// configuration leaves it empty, and a clear note otherwise.
func servedModel(prof config.Profile, probe modelProbe, configured string) (string, string) {
	configured = strings.TrimSpace(configured)
	if configured == "" {
		if probe.kind == llm.ProbeOK {
			switch len(probe.ids) {
			case 1:
				return probe.ids[0], ""
			case 0:
				return "-", ""
			default:
				return "-", "  (server serves: " + strings.Join(limitNames(probe.ids, 8), ", ") + "; set a model id)"
			}
		}
		return "-", ""
	}
	if probe.kind == llm.ProbeOK && !containsID(probe.ids, configured) {
		return configured, "  (not served; server serves: " + strings.Join(limitNames(probe.ids, 8), ", ") + ")"
	}
	return configured, ""
}

func resolutionNote(configured string, err error) string {
	msg := strings.TrimPrefix(err.Error(), "llm: ")
	return "  (" + dashIfEmpty(configured) + ": " + msg + ")"
}

func dashIfEmpty(v string) string {
	if strings.TrimSpace(v) == "" {
		return "-"
	}
	return v
}

func containsID(ids []string, id string) bool {
	for _, v := range ids {
		if v == id {
			return true
		}
	}
	return false
}

func roleModelName(prof config.Profile, role string) string {
	if role == "fast" {
		if name := strings.TrimSpace(prof.Roles.Fast); name != "" {
			return name
		}
		return "default"
	}
	if name := strings.TrimSpace(prof.Roles.Main); name != "" {
		return name
	}
	return "default"
}

func dbStatus(ctx context.Context, env *Env) string {
	if env.Profile.Database.URL == "" {
		return "disabled: not configured"
	}
	if env.Mem == nil || env.Mem.Store() == nil {
		return "disabled: cannot connect"
	}
	host, db := redactDB(env.Profile.Database.URL)
	ver, err := env.Mem.Store().SchemaVersion(ctx)
	if err != nil {
		return host + "/" + db + " (schema unknown)"
	}
	return fmt.Sprintf("%s/%s schema %d", host, db, ver)
}

func redactDB(raw string) (host, db string) {
	u, err := url.Parse(raw)
	if err != nil {
		return "db", ""
	}
	host = u.Hostname()
	if p := u.Port(); p != "" {
		host += ":" + p
	}
	db = strings.TrimPrefix(u.Path, "/")
	if i := strings.IndexByte(db, '?'); i >= 0 {
		db = db[:i]
	}
	return host, db
}

func clipBackend(env []string) string {
	get := func(k string) string {
		for _, e := range env {
			if key, val, ok := strings.Cut(e, "="); ok && key == k {
				return val
			}
		}
		return ""
	}
	if get("WAYLAND_DISPLAY") != "" {
		return "wl-copy"
	}
	if get("DISPLAY") != "" {
		return "xclip"
	}
	return "osc52"
}
