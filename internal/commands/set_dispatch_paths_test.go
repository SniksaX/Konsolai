package commands

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/ui"
)

// setForm is one /set argument form: the path Dispatch must pick, whether the
// form can be executed without a prompt, and the exact bytes both paths share.
type setForm struct {
	name     string
	args     []string
	data     bool
	runnable bool
}

func setDispatchForms() []setForm {
	return []setForm{
		{name: "bare", args: nil, runnable: true},
		{name: "bare --session", args: []string{"--session"}, runnable: true},
		{name: "generic show", args: []string{"agent.max_steps.act"}, data: true, runnable: true},
		{name: "generic write", args: []string{"agent.max_steps.act", "20"}, data: true, runnable: true},
		{name: "generic default", args: []string{"agent.max_steps.act", "default"}, data: true, runnable: true},
		{name: "generic write --session", args: []string{"--session", "agent.max_steps.act", "20"}, data: true, runnable: true},
		{name: "generic show llm", args: []string{"llm.top_p"}, data: true, runnable: true},
		{name: "secret show", args: []string{"database.url"}, data: true, runnable: true},
		{name: "secret password refusal", args: []string{"database.url", "postgres://user:pass@example.test/db"}, data: true, runnable: true},
		{name: "unknown", args: []string{"nope"}, data: true, runnable: true},
		{name: "unknown deep", args: []string{"nope.nope", "x"}, data: true, runnable: true},
		{name: "trailing newline arg", args: []string{"llm.top_p", "0.4", "--session"}, data: true, runnable: true},

		{name: "theme show", args: []string{"theme"}, data: true, runnable: true},
		{name: "theme write", args: []string{"theme", "jade"}, data: true, runnable: true},
		{name: "theme default", args: []string{"theme", "default"}, data: true, runnable: true},

		{name: "alias top_p show", args: []string{"top_p"}, data: true, runnable: true},
		{name: "alias top_p write", args: []string{"top_p", "0.5"}, data: true, runnable: true},
		{name: "alias approve", args: []string{"approve", "in_plan"}, data: true, runnable: true},
		{name: "alias sandbox", args: []string{"sandbox", "off"}, data: true, runnable: true},
		{name: "alias trace", args: []string{"trace", "on"}, data: true, runnable: true},
		{name: "alias stats", args: []string{"stats", "off"}, data: true, runnable: true},
		{name: "alias badge", args: []string{"badge", "on"}, data: true, runnable: true},
		{name: "alias banner", args: []string{"banner", "off"}, data: true, runnable: true},
		{name: "alias highlight", args: []string{"highlight", "off"}, data: true, runnable: true},
		{name: "alias cursor", args: []string{"cursor", "off"}, data: true, runnable: true},
		{name: "alias cursor show", args: []string{"cursor"}, data: true, runnable: true},
		{name: "alias memory", args: []string{"memory", "off"}, data: true, runnable: true},
		{name: "alias language", args: []string{"language", "en"}, data: true, runnable: true},
		{name: "alias languages", args: []string{"languages", "en"}, data: true, runnable: true},
		{name: "alias idle", args: []string{"idle", "20"}, data: true, runnable: true},
		{name: "alias retention", args: []string{"retention", "30"}, data: true, runnable: true},
		{name: "alias appearance", args: []string{"appearance", "dark"}, data: true, runnable: true},
		{name: "alias welcome", args: []string{"welcome", "minimal"}, data: true, runnable: true},

		{name: "rag show", args: []string{"rag"}, data: true, runnable: true},
		{name: "rag write", args: []string{"rag", "on"}, data: true, runnable: true},
		{name: "rag reset-dim", args: []string{"rag", "reset-dim"}, data: false},

		{name: "steps show", args: []string{"steps"}, runnable: true},
		{name: "steps default write", args: []string{"steps", "20"}, data: true, runnable: true},
		{name: "steps act write", args: []string{"steps", "act", "25"}, data: true, runnable: true},
		{name: "steps bad", args: []string{"steps", "nope", "25"}, runnable: true},
		{name: "budget usage", args: []string{"budget", "act"}, runnable: true},
		{name: "budget write", args: []string{"budget", "act", "25"}, data: true, runnable: true},
		{name: "budget bad", args: []string{"budget", "nope", "25"}, runnable: true},
		{name: "think show", args: []string{"think"}, runnable: true},
		{name: "think mode", args: []string{"think", "auto"}, data: true, runnable: true},
		{name: "think intent", args: []string{"think", "act", "on"}, data: true, runnable: true},
		{name: "think bad", args: []string{"think", "nope", "on"}, runnable: true},
		{name: "temperature show", args: []string{"temperature"}, runnable: true},
		{name: "temperature write", args: []string{"temperature", "0.3"}, data: true, runnable: true},
		{name: "temperature intent", args: []string{"temperature", "act", "0.3"}, data: true, runnable: true},
		{name: "temperature value first", args: []string{"temperature", "0.3", "act"}, data: true, runnable: true},
		{name: "temperature bad", args: []string{"temperature", "nope", "0.3"}, runnable: true},
		{name: "plan show", args: []string{"plan"}, runnable: true},
		{name: "plan usage", args: []string{"plan", "act_low"}, runnable: true},
		{name: "plan write", args: []string{"plan", "act_low", "on"}, data: true, runnable: true},
		{name: "plan bad", args: []string{"plan", "nope", "on"}, runnable: true},
		{name: "elide show", args: []string{"elide"}, runnable: true},
		{name: "elide usage", args: []string{"elide", "0.5"}, runnable: true},
		{name: "elide write", args: []string{"elide", "0.5", "0.4"}, data: true, runnable: true},
		{name: "ctx show", args: []string{"ctx"}, runnable: true},
		{name: "ctx usage", args: []string{"ctx", "warn"}, runnable: true},
		{name: "ctx write", args: []string{"ctx", "warn", "80"}, data: true, runnable: true},
		{name: "ctx bad", args: []string{"ctx", "nope", "80"}, runnable: true},
		{name: "timeout show", args: []string{"timeout"}, runnable: true},
		{name: "timeout usage", args: []string{"timeout", "shell"}, runnable: true},
		{name: "timeout write", args: []string{"timeout", "shell", "30"}, data: true, runnable: true},
		{name: "timeout bad", args: []string{"timeout", "nope", "30"}, runnable: true},
		{name: "web show", args: []string{"web"}, runnable: true},
		{name: "web write", args: []string{"web", "on"}, data: true, runnable: true},
		{name: "web results", args: []string{"web", "results", "5"}, data: true, runnable: true},
		{name: "web search", args: []string{"web", "search", "searxng"}, data: true, runnable: true},
		{name: "web search bad", args: []string{"web", "search", "nope"}, data: true, runnable: true},
		{name: "web searxng", args: []string{"web", "searxng_url", "http://localhost:8888"}, data: true, runnable: true},
		{name: "web searxng off", args: []string{"web", "searxng_url", "off"}, data: true, runnable: true},
		{name: "web key", args: []string{"web", "key"}, data: false},
		{name: "embed show", args: []string{"embed"}, data: true, runnable: true},
		{name: "embed off", args: []string{"embed", "off"}, data: true, runnable: true},
		{name: "rerank default", args: []string{"rerank", "default"}, data: true, runnable: true},
		{name: "database show", args: []string{"database"}, data: true, runnable: true},
		{name: "database off", args: []string{"database", "off"}, data: true, runnable: true},
		{name: "emoji show", args: []string{"emoji"}, data: true, runnable: true},
		{name: "emoji write", args: []string{"emoji", "off"}, data: true, runnable: true},
		{name: "emoji default", args: []string{"emoji", "default"}, data: true, runnable: true},
		{name: "emoji bad", args: []string{"emoji", "nope"}, data: true, runnable: true},

		{name: "model", args: []string{"model"}, data: false},
		{name: "model add", args: []string{"model", "add", "pub", "--provider", "openai"}, data: false},
		{name: "mcp", args: []string{"mcp"}, data: false},
		{name: "mcp add http", args: []string{"mcp", "add", "http", "docs", "https://example.com/mcp"}, data: false},
		{name: "mcp add stdio", args: []string{"mcp", "add", "stdio", "files", "npx", "-y", "@example/files"}, data: false},
		{name: "key", args: []string{"key"}, data: false},
		{name: "key pub", args: []string{"key", "pub"}, data: false},
		{name: "default invalid", args: []string{"default"}, data: false, runnable: true},
		{name: "default all", args: []string{"default", "all"}, data: false},
		{name: "default all yes", args: []string{"default", "all", "--yes"}, data: false},
		{name: "default theme", args: []string{"default", "theme"}, data: false, runnable: true},
	}
}

// newSetParityEnv gives one /set run a deterministic env and config file.
func newSetParityEnv(t *testing.T) (*Env, *bytes.Buffer, *bytes.Buffer) {
	t.Helper()
	env, out, errb := testEnv(t)
	env.Profile = config.Builtin()
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("profiles:\n  default: {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	env.ConfigPath = path
	return env, out, errb
}

// TestSetDispatchPicksPathByArguments classifies every argument form and, when
// it can run without a prompt, proves Dispatch and the legacy entry produce the
// same bytes and exit code.
func TestSetDispatchPicksPathByArguments(t *testing.T) {
	restore := ui.ForceTheme(ui.Palette{})
	t.Cleanup(restore)
	reg := Default()
	for _, f := range setDispatchForms() {
		f := f
		t.Run(f.name, func(t *testing.T) {
			env, _, _ := newSetParityEnv(t)
			if got := setUsesData(context.Background(), env, f.args); got != f.data {
				t.Fatalf("setUsesData(%v) = %v, want %v", f.args, got, f.data)
			}
			if !f.runnable {
				return
			}
			dataEnv, dataOut, dataErr := newSetParityEnv(t)
			dataCode := reg.Dispatch(context.Background(), dataEnv, "set", f.args)
			legacyEnv, legacyOut, legacyErr := newSetParityEnv(t)
			legacyCode := runSet(context.Background(), legacyEnv, f.args)
			if dataOut.String() != legacyOut.String() || dataErr.String() != legacyErr.String() || dataCode != legacyCode {
				t.Fatalf("path bytes differ\n data:   %q %q %d\n legacy: %q %q %d",
					dataOut.String(), dataErr.String(), dataCode,
					legacyOut.String(), legacyErr.String(), legacyCode)
			}
		})
	}
}
