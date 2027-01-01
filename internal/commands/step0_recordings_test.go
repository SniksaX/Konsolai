package commands

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/result"
	"github.com/SniksaX/Konsolai/internal/turn"
	"github.com/SniksaX/Konsolai/internal/ui"
)

// Step 0 of the command-as-data work: the exact Out/Err bytes and exit code of
// every command in its main modes, frozen before any production change. The
// recordings live in this file (never in testdata). Run with
// KONSOLAI_STEP0_DUMP=1 to print a fresh literal map when intentionally
// re-baselining; without it a byte difference fails the test.
type step0Recording struct {
	Out  string
	Err  string
	Code int
}

// step0Site gives a scenario a deterministic environment: no colour, no
// clipboard, cleared KONSOLAI overrides, a fixed cwd, and temp roots that are
// replaced by <tmp> in the recorded bytes.
type step0Site struct {
	t     *testing.T
	roots []string
}

func newStep0Site(t *testing.T) *step0Site {
	t.Helper()
	t.Setenv("NO_COLOR", "1")
	t.Setenv("WAYLAND_DISPLAY", "")
	t.Setenv("DISPLAY", "")
	t.Setenv("HISTFILE", "")
	t.Setenv("KONSOLAI_CONFIG", "")
	t.Setenv("KONSOLAI_PROFILE", "")
	t.Setenv("KONSOLAI_ENDPOINT", "")
	t.Setenv("KONSOLAI_MODEL", "")
	t.Setenv("KONSOLAI_FAST_ENDPOINT", "")
	t.Setenv("KONSOLAI_FAST_MODEL", "")
	t.Setenv("KONSOLAI_EMBED_ENDPOINT", "")
	t.Setenv("KONSOLAI_DATABASE_URL", "")
	t.Setenv("KONSOLAI_CHROME", "")
	return &step0Site{t: t}
}

// dir is a temp directory whose absolute path is replaced by <tmp>.
func (s *step0Site) dir() string {
	d := s.t.TempDir()
	s.roots = append(s.roots, d)
	return d
}

func (s *step0Site) normalize(text string) string {
	for _, root := range s.roots {
		text = strings.ReplaceAll(text, root, "<tmp>")
	}
	return text
}

// env is a command Env with fixed cwd, version and writers.
func (s *step0Site) env() (*Env, *bytes.Buffer, *bytes.Buffer) {
	env, out, errb := testEnv(s.t)
	env.Cwd = "/work/project"
	env.Version = "test"
	return env, out, errb
}

func (s *step0Site) offlineEnv() (*Env, *bytes.Buffer, *bytes.Buffer) {
	env, out, errb := s.env()
	env.Mem = memory.NewGuard(nil, nil)
	return env, out, errb
}

type step0Case struct {
	Name string
	Run  func(t *testing.T, site *step0Site) step0Recording
}

func step0Run(t *testing.T, site *step0Site, fn func() int) step0Recording {
	t.Helper()
	code := fn()
	return step0Recording{Code: code}
}

func step0Out(t *testing.T, site *step0Site, env *Env, out, errb fmt.Stringer, code int) step0Recording {
	t.Helper()
	return step0Recording{Out: site.normalize(out.String()), Err: site.normalize(errb.String()), Code: code}
}

// step0RenderData runs one migrated data path and renders it exactly like
// Dispatch does, for the commands whose command-level dispatch is still legacy.
func step0RenderData(t *testing.T, site *step0Site, env *Env, out, errb *bytes.Buffer, res result.Result, err error) step0Recording {
	t.Helper()
	code := res.ExitCode
	if err != nil {
		fmt.Fprintln(errb, err)
		code = 1
	} else {
		renderer := ui.NewResultRenderer(ui.ResultOptions{Out: out, Err: errb, Plain: env.Plain})
		if renderErr := renderer.Render(res); renderErr != nil {
			fmt.Fprintln(errb, renderErr)
			code = 1
		}
	}
	return step0Out(t, site, env, out, errb, code)
}

func step0HistItems() []histItem {
	return []histItem{
		{
			ID: "s1", Title: "first session", Mode: "answer", Status: "finished",
			CWD: "/work/project", Age: 2 * time.Hour,
			Msgs: []llm.Message{
				{Role: llm.RoleUser, Content: "hello"},
				{Role: llm.RoleAssistant, Content: "hi there"},
			},
		},
		{
			ID: "s2", Title: "a much longer session title that gets clipped", Mode: "build", Status: "failed",
			CWD: "/other/project", Other: true, Age: 30 * time.Minute,
			Msgs: []llm.Message{
				{Role: llm.RoleUser, Content: "do it"},
				{Role: llm.RoleAssistant, Content: "done"},
			},
			Changes: []fileChange{{Path: "a.txt", Diff: "--- a/a.txt\n+++ b/a.txt\n@@ -1 +1 @@\n-old\n+new\n"}},
		},
	}
}

func step0ModelsProfile() config.Config {
	c := config.WithMain("http://127.0.0.1:9/v1", "m")
	c.Models["alt"] = config.Model{Endpoint: "http://127.0.0.1:9/alt/v1", Model: "alt"}
	c.Roles.Fast = "alt"
	return c
}

func step0MCPListProfile() config.Config {
	c := config.Builtin()
	fs := config.DefaultMCPServer()
	fs.Transport = config.MCPTransportStdio
	fs.Command = "npx"
	web := config.DefaultMCPServer()
	web.Transport = config.MCPTransportHTTP
	web.URL = "https://example.com/mcp"
	web.Enabled = false
	web.Trust = config.MCPTrustAuto
	web.Private = true
	c.MCP.Servers = map[string]config.MCPServer{"fs": fs, "web": web}
	return c
}

func step0ConfigFile(t *testing.T, site *step0Site, body string) string {
	t.Helper()
	dir := site.dir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func step0WriteFile(t *testing.T, site *step0Site) string {
	t.Helper()
	return step0ConfigFile(t, site, "defaults:\n  ui:\n    theme: amber\n")
}

var step0Cases = []step0Case{
	{Name: "history.default", Run: func(t *testing.T, site *step0Site) step0Recording {
		env, out, errb := site.offlineEnv()
		env.LoadHistory = func(context.Context, int) []histItem { return step0HistItems() }
		code := runHistory(context.Background(), env, nil)
		return step0Out(t, site, env, out, errb, code)
	}},
	{Name: "history.here", Run: func(t *testing.T, site *step0Site) step0Recording {
		env, out, errb := site.offlineEnv()
		env.LoadHistory = func(context.Context, int) []histItem { return step0HistItems() }
		code := runHistory(context.Background(), env, []string{"--here"})
		return step0Out(t, site, env, out, errb, code)
	}},
	{Name: "history.empty", Run: func(t *testing.T, site *step0Site) step0Recording {
		env, out, errb := site.offlineEnv()
		code := runHistory(context.Background(), env, nil)
		return step0Out(t, site, env, out, errb, code)
	}},
	{Name: "show.first", Run: func(t *testing.T, site *step0Site) step0Recording {
		env, out, errb := site.offlineEnv()
		env.LoadHistory = func(context.Context, int) []histItem { return step0HistItems() }
		code := runShow(context.Background(), env, []string{"1"})
		return step0Out(t, site, env, out, errb, code)
	}},
	{Name: "show.missing", Run: func(t *testing.T, site *step0Site) step0Recording {
		env, out, errb := site.offlineEnv()
		env.LoadHistory = func(context.Context, int) []histItem { return step0HistItems() }
		code := runShow(context.Background(), env, []string{"9"})
		return step0Out(t, site, env, out, errb, code)
	}},
	{Name: "models.default", Run: func(t *testing.T, site *step0Site) step0Recording {
		env, out, errb := site.env()
		env.Profile = config.WithMain("http://127.0.0.1:9/v1", "m")
		code := runModels(context.Background(), env, nil)
		return step0Out(t, site, env, out, errb, code)
	}},
	{Name: "models.roles", Run: func(t *testing.T, site *step0Site) step0Recording {
		env, out, errb := site.env()
		env.Profile = step0ModelsProfile()
		code := runModels(context.Background(), env, nil)
		return step0Out(t, site, env, out, errb, code)
	}},
	{Name: "status.offline", Run: func(t *testing.T, site *step0Site) step0Recording {
		env, out, errb := site.env()
		env.Profile = config.WithMain("http://127.0.0.1:9/v1", "m")
		env.Profile.Name = "home"
		env.Profile.UI.ProbeTimeoutMS = 300
		code := runStatus(context.Background(), env, nil)
		return step0Out(t, site, env, out, errb, code)
	}},
	{Name: "facts.offline", Run: func(t *testing.T, site *step0Site) step0Recording {
		env, out, errb := site.offlineEnv()
		code := runFacts(context.Background(), env, nil)
		return step0Out(t, site, env, out, errb, code)
	}},
	{Name: "stats.offline", Run: func(t *testing.T, site *step0Site) step0Recording {
		env, out, errb := site.offlineEnv()
		code := runStats(context.Background(), env, nil)
		return step0Out(t, site, env, out, errb, code)
	}},
	{Name: "diff.session", Run: func(t *testing.T, site *step0Site) step0Recording {
		env, out, errb := site.offlineEnv()
		env.LoadHistory = func(context.Context, int) []histItem { return step0HistItems() }
		code := runDiff(context.Background(), env, []string{"2"})
		return step0Out(t, site, env, out, errb, code)
	}},
	{Name: "diff.none", Run: func(t *testing.T, site *step0Site) step0Recording {
		env, out, errb := site.offlineEnv()
		env.LoadHistory = func(context.Context, int) []histItem {
			return []histItem{{ID: "s1", Title: "plain", Mode: "answer", Status: "finished", CWD: "/work/project"}}
		}
		code := runDiff(context.Background(), env, nil)
		return step0Out(t, site, env, out, errb, code)
	}},
	{Name: "output.runner", Run: func(t *testing.T, site *step0Site) step0Recording {
		env, out, errb := site.offlineEnv()
		r := &turn.Runner{}
		r.RememberShell("hello\nworld\n")
		env.Runner = r
		code := runOutput(context.Background(), env, nil)
		return step0Out(t, site, env, out, errb, code)
	}},
	{Name: "output.none", Run: func(t *testing.T, site *step0Site) step0Recording {
		env, out, errb := site.offlineEnv()
		code := runOutput(context.Background(), env, nil)
		return step0Out(t, site, env, out, errb, code)
	}},
	{Name: "explain.none", Run: func(t *testing.T, site *step0Site) step0Recording {
		env, out, errb := site.env()
		code := runExplain(context.Background(), env, nil)
		return step0Out(t, site, env, out, errb, code)
	}},
	{Name: "explain.captured", Run: func(t *testing.T, site *step0Site) step0Recording {
		env, out, errb := site.env()
		env.FailedShell = func() (string, int, string, bool) { return "ls /nope", 2, "ls: cannot access '/nope'\n", true }
		env.RunTurn = func(context.Context, turn.Request) turn.Result { return turn.Result{ExitCode: 0} }
		code := runExplain(context.Background(), env, nil)
		return step0Out(t, site, env, out, errb, code)
	}},
	{Name: "recall.offline", Run: func(t *testing.T, site *step0Site) step0Recording {
		env, out, errb := site.offlineEnv()
		code := runRecall(context.Background(), env, []string{"auth"})
		return step0Out(t, site, env, out, errb, code)
	}},
	{Name: "mcp.list.empty", Run: func(t *testing.T, site *step0Site) step0Recording {
		env, out, errb := site.env()
		env.Profile = config.Builtin()
		code := runMCP(context.Background(), env, nil)
		return step0Out(t, site, env, out, errb, code)
	}},
	{Name: "mcp.list.rows", Run: func(t *testing.T, site *step0Site) step0Recording {
		env, out, errb := site.env()
		env.Profile = step0MCPListProfile()
		env.MCP = fakeMCPManager{"fs": {State: "connected", Tools: 4, ToolsKnown: true}}
		code := runMCP(context.Background(), env, nil)
		return step0Out(t, site, env, out, errb, code)
	}},
	{Name: "mcp.tools.docs", Run: func(t *testing.T, site *step0Site) step0Recording {
		env, out, errb := site.env()
		env.Profile = mcpInspectProfile(t)
		env.MCP = mcpInspectInspector()
		code := runMCP(context.Background(), env, []string{"tools", "docs"})
		return step0Out(t, site, env, out, errb, code)
	}},
	{Name: "mcp.tools.unknown", Run: func(t *testing.T, site *step0Site) step0Recording {
		env, out, errb := site.env()
		env.Profile = mcpInspectProfile(t)
		env.MCP = mcpInspectInspector()
		code := runMCP(context.Background(), env, []string{"tools", "nope"})
		return step0Out(t, site, env, out, errb, code)
	}},
	{Name: "mcp.tools.disabled", Run: func(t *testing.T, site *step0Site) step0Recording {
		env, out, errb := site.env()
		env.Profile = mcpInspectProfile(t)
		env.MCP = mcpInspectInspector()
		code := runMCP(context.Background(), env, []string{"tools", "off"})
		return step0Out(t, site, env, out, errb, code)
	}},
	{Name: "mcp.tools.no-manager", Run: func(t *testing.T, site *step0Site) step0Recording {
		env, out, errb := site.env()
		env.Profile = mcpInspectProfile(t)
		env.MCP = nil
		code := runMCP(context.Background(), env, []string{"tools", "docs"})
		return step0Out(t, site, env, out, errb, code)
	}},
	{Name: "mcp.test.docs", Run: func(t *testing.T, site *step0Site) step0Recording {
		env, out, errb := site.env()
		env.Profile = mcpInspectProfile(t)
		env.MCP = mcpInspectInspector()
		code := runMCP(context.Background(), env, []string{"test", "docs"})
		return step0Out(t, site, env, out, errb, code)
	}},
	{Name: "mcp.test.down", Run: func(t *testing.T, site *step0Site) step0Recording {
		env, out, errb := site.env()
		env.Profile = mcpInspectProfile(t)
		inspector := mcpInspectInspector()
		inspector.probeErr["docs"] = fmt.Errorf("connect refused")
		env.MCP = inspector
		code := runMCP(context.Background(), env, []string{"test", "docs"})
		return step0Out(t, site, env, out, errb, code)
	}},
	{Name: "config.show", Run: func(t *testing.T, site *step0Site) step0Recording {
		env, out, errb := site.env()
		env.Profile = config.Builtin()
		env.Profile.Name = "home"
		code := Default().Dispatch(context.Background(), env, "config", []string{"show"})
		return step0Out(t, site, env, out, errb, code)
	}},
	{Name: "config.path", Run: func(t *testing.T, site *step0Site) step0Recording {
		env, out, errb := site.env()
		path := step0ConfigFile(t, site, "defaults: {}\n")
		env.ConfigPath = path
		code := Default().Dispatch(context.Background(), env, "config", []string{"path"})
		return step0Out(t, site, env, out, errb, code)
	}},
	{Name: "config.validate", Run: func(t *testing.T, site *step0Site) step0Recording {
		env, out, errb := site.env()
		path := step0ConfigFile(t, site, "profiles:\n  default: {}\n")
		env.ConfigPath = path
		env.Profile.Name = "default"
		code := Default().Dispatch(context.Background(), env, "config", []string{"validate"})
		return step0Out(t, site, env, out, errb, code)
	}},
	{Name: "config.validate.bad", Run: func(t *testing.T, site *step0Site) step0Recording {
		env, out, errb := site.env()
		path := step0ConfigFile(t, site, "profiles:\n  default:\n    llm:\n      endpoint: not-a-url\n")
		env.ConfigPath = path
		env.Profile.Name = "default"
		code := Default().Dispatch(context.Background(), env, "config", []string{"validate"})
		return step0Out(t, site, env, out, errb, code)
	}},
	{Name: "config.diff", Run: func(t *testing.T, site *step0Site) step0Recording {
		env, out, errb := site.env()
		path := step0ConfigFile(t, site, "defaults:\n  llm:\n    temperature:\n      answer: 0.4\n")
		env.ConfigPath = path
		code := Default().Dispatch(context.Background(), env, "config", []string{"diff"})
		return step0Out(t, site, env, out, errb, code)
	}},
	{Name: "set.scalar", Run: func(t *testing.T, site *step0Site) step0Recording {
		env, out, errb := site.env()
		env.Profile = config.Builtin()
		env.ConfigPath = step0WriteFile(t, site)
		code := Default().Dispatch(context.Background(), env, "set", []string{"agent.max_steps.act", "20"})
		return step0Out(t, site, env, out, errb, code)
	}},
	{Name: "set.show", Run: func(t *testing.T, site *step0Site) step0Recording {
		env, out, errb := site.env()
		env.Profile = config.Builtin()
		code := Default().Dispatch(context.Background(), env, "set", []string{"llm.top_p"})
		return step0Out(t, site, env, out, errb, code)
	}},
	{Name: "set.theme", Run: func(t *testing.T, site *step0Site) step0Recording {
		env, out, errb := site.env()
		env.Profile = config.Builtin()
		env.ConfigPath = step0WriteFile(t, site)
		code := Default().Dispatch(context.Background(), env, "set", []string{"theme", "jade"})
		return step0Out(t, site, env, out, errb, code)
	}},
	{Name: "set.default.theme", Run: func(t *testing.T, site *step0Site) step0Recording {
		env, out, errb := site.env()
		env.Profile = config.Builtin()
		env.ConfigPath = step0WriteFile(t, site)
		code := Default().Dispatch(context.Background(), env, "set", []string{"theme", "default"})
		return step0Out(t, site, env, out, errb, code)
	}},
	{Name: "set.provider", Run: func(t *testing.T, site *step0Site) step0Recording {
		env, out, errb := site.env()
		env.Profile = config.Builtin()
		code := Default().Dispatch(context.Background(), env, "set", []string{"model", "add", "pub", "--provider", "openai", "--session"})
		return step0Out(t, site, env, out, errb, code)
	}},
	{Name: "set.mcp.list", Run: func(t *testing.T, site *step0Site) step0Recording {
		env, out, errb := site.env()
		env.Profile = config.Builtin()
		code := Default().Dispatch(context.Background(), env, "set", []string{"mcp"})
		return step0Out(t, site, env, out, errb, code)
	}},
	{Name: "set.mcp.add.http", Run: func(t *testing.T, site *step0Site) step0Recording {
		env, out, errb := site.env()
		env.Profile = config.Builtin()
		env.ConfigPath = step0WriteFile(t, site)
		code := Default().Dispatch(context.Background(), env, "set", []string{"mcp", "add", "http", "docs", "https://example.com/mcp"})
		return step0Out(t, site, env, out, errb, code)
	}},
	{Name: "set.unknown", Run: func(t *testing.T, site *step0Site) step0Recording {
		env, out, errb := site.env()
		env.Profile = config.Builtin()
		code := Default().Dispatch(context.Background(), env, "set", []string{"nope"})
		return step0Out(t, site, env, out, errb, code)
	}},
	{Name: "doctor.offline", Run: func(t *testing.T, site *step0Site) step0Recording {
		env, out, errb := site.env()
		homeDir := site.dir()
		path := filepath.Join(site.dir(), "config.yaml")
		if err := os.WriteFile(path, []byte("profiles:\n  default: {}\n"), 0600); err != nil {
			t.Fatal(err)
		}
		env.ConfigPath = path
		env.Profile = config.WithMain("http://127.0.0.1:9/v1", "m")
		env.Profile.Name = "default"
		env.Profile.UI.ProbeTimeoutMS = 300
		look, homeHook, size := doctorLookPath, doctorHome, doctorTermSize
		t.Cleanup(func() { doctorLookPath, doctorHome, doctorTermSize = look, homeHook, size })
		doctorLookPath = func(name string) (string, error) { return "/usr/bin/" + name, nil }
		doctorHome = func() (string, error) { return homeDir, nil }
		doctorTermSize = func() (int, int) { return 80, 24 }
		code := Default().Dispatch(context.Background(), env, "doctor", nil)
		return step0Out(t, site, env, out, errb, code)
	}},
}

var step0Golden = map[string]step0Recording{
	"history.default":      {Out: "1  2h   answer  finished  first session                                  /work/project\n2  30m  build   failed    a much longer session title that gets clipped  /other/project\n", Err: "", Code: 0},
	"history.here":         {Out: "1  2h   answer  finished  first session                                  /work/project\n2  30m  build   failed    a much longer session title that gets clipped  /other/project\n", Err: "", Code: 0},
	"history.empty":        {Out: "no sessions\n", Err: "", Code: 0},
	"show.first":           {Out: "Prompt\n\nhello\n\nAnswer\n\nhi there\n\n", Err: "", Code: 0},
	"show.missing":         {Out: "", Err: "no such session\n", Code: 1},
	"models.default":       {Out: "now: /set model\n› default  main  127.0.0.1:9  m  ctx 32768 (not known, a guess)  down\n  embed  not configured\n  rerank  not configured\n", Err: "", Code: 0},
	"models.roles":         {Out: "now: /set model\n› alt  fast  127.0.0.1:9  alt  ctx 32768 (not known, a guess)  down\n› default  main  127.0.0.1:9  m  ctx 32768 (not known, a guess)  down\n  embed  not configured\n  rerank  not configured\n", Err: "", Code: 0},
	"status.offline":       {Out: "version        test\nprofile        home\nendpoint       127.0.0.1:9  unreachable\nmodel          m\ncontext        unknown\nfast_endpoint  not configured\nfast_model     not configured\nrouting        main\ndatabase       disabled: not configured\ncwd            /work/project\nrepo           /work/project\nclipboard      osc52\nbuild_thinking plan_step\nembed          not configured\nrerank         not configured\nmcp            not configured\n", Err: "", Code: 0},
	"facts.offline":        {Out: "", Err: "memory is not configured (see ~/.config/konsolai/config.yaml)\n", Code: 1},
	"stats.offline":        {Out: "stats need the database (memory is not configured)\n", Err: "", Code: 1},
	"diff.session":         {Out: "a.txt\n--- a/a.txt\n+++ b/a.txt\n@@ -1 +1 @@\n-old\n+new\n\n", Err: "", Code: 0},
	"diff.none":            {Out: "no file changes\n", Err: "", Code: 0},
	"output.runner":        {Out: "hello\nworld\n", Err: "", Code: 0},
	"output.none":          {Out: "", Err: "no shell output\n", Code: 1},
	"explain.none":         {Out: "no failed command to explain\n", Err: "", Code: 1},
	"explain.captured":     {Out: "", Err: "", Code: 0},
	"recall.offline":       {Out: "", Err: "rag is not configured\n", Code: 1},
	"mcp.list.empty":       {Out: "no MCP servers configured\n", Err: "", Code: 0},
	"mcp.list.rows":        {Out: "name             transport state     trust      private  tools  status\nfs               stdio     enabled   ask        -        4      connected\nweb              http      disabled  auto       private  -      not connected\n", Err: "", Code: 0},
	"mcp.tools.docs":       {Out: "mcp docs: http, trust ask, 2 tools (2 allowed, 0 hidden, 2 offered now)\n  tool                     class        state    offered                    reason                     description\n  read_file                read-only    allowed  yes                        read_only glob read_*      Read a file from the vault\n  write_file               unclassified allowed  yes                        no hint, no read_only glob Write a file to the vault\nhint: 1 unclassified tool is not offered in lookup turns. If they only read, run: /set mcp readonly docs '*'\n", Err: "", Code: 0},
	"mcp.tools.unknown":    {Out: "", Err: "mcp: no MCP server \"nope\"\n", Code: 2},
	"mcp.tools.disabled":   {Out: "", Err: "mcp: server \"off\" is disabled\n", Code: 1},
	"mcp.tools.no-manager": {Out: "", Err: "mcp: no MCP manager is connected\n", Code: 1},
	"mcp.test.docs":        {Out: "mcp docs: connected in 12ms, 3 tools\nhint: 1 unclassified tool is not offered in lookup turns. If they only read, run: /set mcp readonly docs '*'\n", Err: "", Code: 0},
	"mcp.test.down":        {Out: "", Err: "mcp test docs: connect refused\n", Code: 1},
	"config.show":          {Out: "profile: home\nmodels:\n  default:\n    endpoint: http://localhost:8000/v1   # OpenAI-compatible API base\n    model: \"\"   # empty uses the server default\n    api_key_env: \"\"   # environment variable holding the bearer key\n    max_tokens_field: \"\"   # max_tokens or max_completion_tokens\n    send_temperature: true   # some providers reject temperature\n    price_in: 0   # USD per million input tokens\n    price_out: 0   # USD per million output tokens\n    thinking_kwargs: false   # send chat_template_kwargs.enable_thinking\n    tool_choice_mode: \"\"   # named, required or auto when a tool is forced\n    thinking_mode: \"\"   # enabled or disabled (DeepSeek thinking toggle)\n    reasoning_effort: \"\"   # default, none, minimal, low, medium or high\n    context: 0   # 0 uses the server context window\n    notes: \"\"   # optional note\nroles:\n  main: default   # name of the main chat model\n  fast: \"\"   # name of the fast model, or empty\n  embed: \"\"   # embedding service URL, or empty\n  rerank: \"\"   # rerank service URL, or empty\nllm:\n  idle_timeout_seconds: 120   # stream idle limit\n  max_tokens:\n    answer: 4096   # answer intent token cap\n    answer_low: 600   # answer token cap at low effort\n    answer_high: 2400   # answer token cap at high effort\n    lookup: 4096   # lookup intent token cap\n    act: 4096   # act intent token cap\n    build: 12288   # build intent token cap\n  thinking_max_tokens: 4096   # thinking token cap\n  temperature:\n    answer: 0.3   # answer sampling temperature\n    lookup: 0.2   # lookup sampling temperature\n    act: 0.2   # act sampling temperature\n    build: 0.3   # build sampling temperature\n  top_p: 0   # nucleus sampling; 0 omits the field\n  retries: 3   # extra tries after a dropped connection or an unavailable model server\n  retry_wait_ms: 2000   # pause before the first extra try; later ones wait longer\n  remote_probe_timeout_ms: 3000   # timeout for one remote model probe\n  tool_choice_mode: named   # how a forced tool is requested: named, required or auto\n  reasoning_effort: default   # default built-in reasoning_effort: default, none, minimal, low, medium or high\n  sticky_slots: auto   # give each agent its own server slot: auto (when /slots answers), on or off\nfast:\n  context_guard_ratio: 0.6   # skip fast when the prompt fills past this fraction of its window\ndatabase:\n  url: \"\"   # Postgres URL; empty disables memory\nmemory:\n  enabled: true   # use the database when a URL is set\n  session_idle_minutes: 30   # resume a session newer than this\n  retention_days: 90   # prune facts older than this\n  compact_threshold: 0.7   # compact history past this fraction of the window\n  isolated_timeout_ms: 2000   # memory calls detached from the turn\ncontext:\n  elide_trigger: 0.6   # start eliding tool output above this fraction\n  elide_target: 0.4   # elide down toward this fraction; must stay below the trigger\nagent:\n  max_steps:\n    lookup: 10   # lookup turn step cap\n    act: 15   # act turn step cap\n    build: 60   # build turn step cap\n  explore_budget:\n    lookup: 6   # read-only steps before the lookup nudge\n    lookup_analysis: 10   # lookup analysis read budget\n    act: 6   # act read budget before the nudge\n    build: 8   # build read budget before the plan nudge\n    build_docs: 16   # docs-task read budget\n    build_analysis: 12   # build analysis read budget\n  build_thinking: plan_step   # plan_step | until_plan\n  plan_think: on_reject   # always | on_reject\n  think_mode: auto   # auto | on | off\n  think_answer: auto   # auto | on | off\n  think_lookup: auto   # auto | on | off | plan_step | until_plan\n  think_act: plan_step   # on | off | plan_step | until_plan\n  approve: ask   # ask | in_plan | all_safe\n  flow: auto   # show a plan for bigger work and ask at the end: auto | try_first | plan_first\n  look: auto   # look at the page that a turn changed, in a browser in the sandbox: auto | off\n  team: true   # offer teams: a lead and workers share one job\n  team_runs: 2   # teams that may work at the same time, 1 to 4; one more waits\n  plan:\n    act_low: false   # require a plan for a low-effort act turn\n    act_high: true   # require a plan for a high-effort act turn\n    build: true   # require a plan for a build turn\n  identical_rejects: 2   # stop after this many identical rejected tool calls\nrag:\n  enabled: false   # index and search project memory\n  embed_batch: 32   # texts per embed request\n  chunk:\n    turn_tokens: 1200   # tokens per stored turn chunk\n    web_tokens: 600   # tokens per fetched-page chunk\n    web_overlap_tokens: 80   # overlap between web chunks\n    code_window_lines: 60   # lines per code chunk\n    code_overlap_lines: 10   # overlap between code chunks\n    go_max_decl_lines: 200   # keep a Go declaration whole up to this many lines\n    go_split_window_lines: 120   # window once a Go declaration is split\n    go_split_overlap_lines: 20   # overlap for a split Go declaration\n  search:\n    vector_top: 30   # vector candidates before fusion\n    text_top: 30   # text candidates before fusion\n    rrf_k: 60   # reciprocal-rank fusion constant\n    rerank_top: 20   # candidates sent to the reranker\n    k: 6   # chunks returned to the model\n    rerank_threshold: 0.1   # drop reranked chunks at or below this score\n  index:\n    max_file_kb: 512   # skip files larger than this\n    confirm_over_minutes: 5   # ask before an index expected to take longer\nui:\n  display_lines: 60   # tool-output lines kept on screen\n  paste_chip_lines: 11   # lines shown for a pasted chip\n  paste_chip_chars: 1000   # characters shown for a pasted chip\n  output_keep_kb: 256   # tool output retained for the model\n  theme: amber   # amber | glacier | nebula | jade | rose | mono\n  appearance: auto   # auto | dark | light\n  cursor_color: true   # color the prompt cursor\n  banner: true   # draw the wordmark at startup\n  welcome: split   # split | frame | minimal\n  code_highlight: true   # highlight fenced code\n  answer_panel: true   # render the final answer inside a titled panel on a TTY\n  json_max_lines: 40   # JSON lines kept in the answer panel before ... n more; 0 keeps 40\n  clear_on_start: true   # clear the terminal when the REPL starts\n  clear_header: full   # full redraws the welcome after a clear; compact keeps one line; none leaves the screen blank\n  pinned_header: false   # pin the welcome; lines scrolled inside the region may not enter scrollback\n  strip_emoji: true   # drop emoji from model text\n  probe_deadline_ms: 400   # welcome gather budget\n  probe_timeout_ms: 300   # one endpoint probe\n  esc_timeout_ms: 30   # gap allowed between bytes of one escape sequence\n  git_query_ms: 200   # git status during welcome and in the footer\n  memory_query_ms: 200   # facts and recent sessions on the welcome screen\n  startup_cap_ms: 500   # longest wait before the prompt appears\n  welcome_cache_seconds: 60   # refresh a cached welcome in the background after this\n  model_rate_calls: 20   # recent calls used for tokens per second\n  model_slow_ms: 1000   # welcome marks a model slow at this latency\n  ctx_warn_pct: 60   # footer meter turns warn at this context percent\n  trace: false   # print per-call traces\n  stats: true   # print the end-of-turn stats line\n  badge: true   # print the intent badge\n  ctx_hot_pct: 85   # footer meter turns hot at this context percent\n  ctx_cells: 8   # cells in the footer context meter\n  ctx_narrow_cols: 90   # below this width the meter is text only\n  layout:\n    tiny_height: 22   # below this height the welcome is a short strip\n    recent_height: 30   # at or above this, show the recent panel\n    tiny_width: 64   # below this width, skip the wordmark\n    narrow_width: 110   # below this, stack the welcome instead of splitting it\n    frame_width: 120   # frame layout needs at least this width\ntools:\n  shell:\n    default_timeout_sec: 120   # run_shell timeout when the model omits one\n    max_timeout_sec: 600   # longest run_shell timeout\n    wait_delay_ms: 2000   # how long a cancelled shell may take to exit\n  web:\n    enabled: true   # offer the web_fetch tool\n    results: 0   # web result cap; 0 means no cap\n    search: exa   # who searches the web: exa | searxng | off\n    searxng_url: \"\"   # address of a SearXNG server for searxng\nstore:\n  query_timeout_ms: 2000   # database query limit\n  migrate_timeout_ms: 15000   # schema migration limit\nstats:\n  insert_timeout_ms: 2000   # turn stat insert limit\ndocs:\n  render_timeout_ms: 60000   # mermaid diagram render limit\nlanguage:\n  mode: auto   # auto | en | fr\n  languages: [\"en\", \"fr\"]   # reply languages the router may pick\n  default: en   # language used when detection is unsure\nsafety:\n  extra_read_deny: []   # extra path prefixes to refuse\n  extra_command_deny: []   # extra command substrings to refuse\n  extra_sensitive_paths: []   # extra write globs that need confirmation\n  sandbox: auto   # run the model's shell commands in a sandbox: auto | off\n  memory_limit: \"\"   # most memory for all commands and apps together, such as 4GB; empty is half of the RAM\nrouter:\n  action_verbs: [\"create\", \"write\", \"make\", \"add\", \"generate\", \"fix\", \"update\", \"edit\", \"change\", \"refactor\", \"rename\", \"delete\", \"remove\", \"install\", \"run\", \"build\", \"deploy\", \"commit\", \"move\", \"copy\", \"kill\", \"stop\", \"start\", \"restart\", \"test\", \"free\", \"close\", \"open\", \"launch\", \"crée\", \"créer\", \"écris\", \"écrire\", \"ajoute\", \"ajouter\", \"génère\", \"générer\", \"corrige\", \"corriger\", \"modifie\", \"modifier\", \"supprime\", \"supprimer\", \"installe\", \"installer\", \"lance\", \"lancer\", \"déplace\", \"renomme\", \"tue\", \"tuer\", \"arrête\", \"arrete\", \"arrêter\", \"arreter\", \"démarre\", \"demarre\", \"relance\", \"teste\", \"libère\", \"libere\", \"ferme\"]   # verbs that suggest an act or build turn\n  targets: [\"file\", \"folder\", \"directory\", \"project\", \"repo\", \"branch\", \"readme\", \"test\", \"function\", \"endpoint\", \"fichier\", \"dossier\", \"projet\", \"branche\", \"process\", \"pid\", \"port\", \"server\", \"container\", \"service\", \"processus\", \"serveur\", \"conteneur\"]   # nouns that suggest a project target\n  answer_main_above_tokens: 200   # answer on main above this many prompt tokens; 0 = off\nprivacy:\n  allow_remote: true   # allow prompts to be sent to a remote model\n  remote_roles: [\"main\", \"fast\"]   # roles that may point at a remote model\n  session_token_cap: 0   # stop remote calls after this many tokens; 0 = off\nagents:\n  mode: auto   # read-only sub-agents search at the same time: auto (only in a big project) | on | off\n  max_per_turn: 4   # sub-agents one turn may start\n  depth: 1   # fixed at 1: a sub-agent cannot start sub-agents\n  model: \"\"   # model name sub-agents use; empty uses the main model\n  token_budget: 100000   # tokens one sub-agent may spend before it must summarize\n  max_parallel: 0   # concurrent model requests per endpoint; 0 uses the server slots or the host default\nmcp:\n  max_inline_tools: 15   # inline MCP tool cap; larger catalogs are listed on demand\n  servers: {}\n", Err: "", Code: 0},
	"config.path":          {Out: "<tmp>/config.yaml\n<tmp>/config.yaml\n", Err: "", Code: 0},
	"config.validate":      {Out: "ok\n", Err: "", Code: 0},
	"config.validate.bad":  {Out: "", Err: "config: models.default.endpoint is not a valid URL: \"not-a-url\"\n", Code: 1},
	"config.diff":          {Out: "llm.temperature.answer  0.3 -> 0.4  (file)\n", Err: "", Code: 0},
	"set.scalar":           {Out: "from the next turn\n", Err: "", Code: 0},
	"set.show":             {Out: "llm.top_p\nvalue    0\nsource   default\ndefault  0\ntype     float\ndoc      nucleus sampling; 0 omits the field\n", Err: "", Code: 0},
	"set.theme":            {Out: "applied now\n", Err: "", Code: 0},
	"set.default.theme":    {Out: "applied now\n", Err: "", Code: 0},
	"set.provider":         {Out: "pub: https://api.openai.com/v1, ctx 128000, key from OPENAI_API_KEY\nfrom the next turn; store the key with /set key pub\n", Err: "", Code: 0},
	"set.mcp.list":         {Out: "max_inline_tools: 15\nno MCP servers configured\n", Err: "", Code: 0},
	"set.mcp.add.http":     {Out: "added docs (http, trust ask)\nrestart required: docs connects the next time Konsolai starts\n", Err: "", Code: 0},
	"set.unknown":          {Out: "", Err: "unknown setting \"nope\"; try /set\n", Code: 2},
	"doctor.offline":       {Out: "✓  config file       <tmp>/config.yaml\n✓  config mode       0600\n✗  main endpoint     unreachable\n   fix: start the server of the model, or choose another one with /set model main <name>\n✓  thinking kwargs   off\n!  database          not configured, so sessions are gone when Konsolai ends\n   fix: /set database <url>\n!  embed dims        not configured\n✓  pgpass            absent\n✓  chromium          chromium\n✓  clipboard         osc52\n✓  git               git\n✓  terminal          color=none width=80 height=24 NO_COLOR=on\n", Err: "", Code: 1},
}

func TestStep0Recordings(t *testing.T) {
	for _, c := range step0Cases {
		c := c
		t.Run(c.Name, func(t *testing.T) {
			site := newStep0Site(t)
			got := c.Run(t, site)
			want, ok := step0Golden[c.Name]
			if !ok {
				t.Fatalf("no recording for %q", c.Name)
			}
			if got != want {
				t.Fatalf("%s recording changed\n got out=%q err=%q code=%d\nwant out=%q err=%q code=%d",
					c.Name, got.Out, got.Err, got.Code, want.Out, want.Err, want.Code)
			}
		})
	}
}

func TestStep0Dump(t *testing.T) {
	if os.Getenv("KONSOLAI_STEP0_DUMP") != "1" {
		t.Skip("set KONSOLAI_STEP0_DUMP=1 to print the recording literal")
	}
	for _, c := range step0Cases {
		c := c
		got := c.Run(t, newStep0Site(t))
		fmt.Printf("\t%q: {Out: %q, Err: %q, Code: %d},\n", c.Name, got.Out, got.Err, got.Code)
	}
}
