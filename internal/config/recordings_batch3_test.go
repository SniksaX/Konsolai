package config

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// Batch 3 Track D Step 0 recordings: the exact load/defaults//set behaviour
// (comment and order preservation, atomic write mode, backups), the config
// protection decisions and the remote/MCP validation messages. A refactor into
// a ConfigService must reproduce these bytes; do not regenerate to hide changes.
//
// Recordings live in a _test.go file (never testdata). Regenerate only with
// KONSOLAI_RECORD=1 go test ./internal/config -run TestRecordBatch3Config.
type batch3ConfigRecording struct {
	State string // deterministic file/values snapshot
	Err   string
}

var batch3ConfigRecordings = map[string]batch3ConfigRecording{}

func batch3Env(t *testing.T) (root, cfgDir string) {
	t.Helper()
	for _, k := range []string{
		"KONSOLAI_CONFIG", "KONSOLAI_PROFILE", "KONSOLAI_DATABASE_URL", "KONSOLAI_ENDPOINT",
		"KONSOLAI_MODEL", "KONSOLAI_FAST_ENDPOINT", "KONSOLAI_FAST_MODEL", "KONSOLAI_BUILD_THINKING",
		"KONSOLAI_EMBED_ENDPOINT", "KONSOLAI_RERANK_ENDPOINT", "KONSOLAI_LLM_MAX_TOKENS",
	} {
		t.Setenv(k, "")
	}
	root = t.TempDir()
	t.Setenv("HOME", filepath.Join(root, "home"))
	cfgDir = filepath.Join(root, "xdg", "konsolai")
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "xdg"))
	if err := os.MkdirAll(cfgDir, 0o700); err != nil {
		t.Fatal(err)
	}
	return root, cfgDir
}

func batch3Files(t *testing.T, root string) string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, rerr := filepath.Rel(root, path)
		if rerr != nil {
			return rerr
		}
		body, _ := os.ReadFile(path)
		fi, _ := os.Stat(path)
		files = append(files, fmt.Sprintf("%s %04o\n%s", filepath.ToSlash(rel), fi.Mode().Perm(), string(body)))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(files)
	return strings.Join(files, "\n---\n")
}

func batch3Show(t *testing.T, c Config) string {
	t.Helper()
	s, err := c.ShowYAML()
	if err != nil {
		t.Fatalf("show: %v", err)
	}
	return s
}

const batch3BaseYAML = `# top comment
defaults:
  # endpoint comment
  models:
    local:
      endpoint: http://127.0.0.1:8000/v1
      model: local-model
  roles:
    main: local
    fast: ""
  agent:
    think_mode: auto
    plan:
      act_high: true
  ui:
    theme: amber
profiles:
  alt:
    agent:
      think_mode: auto
`

func batch3CaseDefaults(t *testing.T) batch3ConfigRecording {
	return batch3ConfigRecording{State: batch3Show(t, Builtin())}
}

func batch3CaseInit(t *testing.T) batch3ConfigRecording {
	return batch3ConfigRecording{State: InitYAML()}
}

func batch3CaseLoadMissing(t *testing.T) batch3ConfigRecording {
	root, cfgDir := batch3Env(t)
	path := filepath.Join(cfgDir, "missing.yaml")
	f, err := Load(path)
	if err != nil {
		return batch3ConfigRecording{Err: err.Error(), State: batch3Files(t, root)}
	}
	c, err := f.Resolve("")
	if err != nil {
		return batch3ConfigRecording{Err: err.Error(), State: batch3Files(t, root)}
	}
	return batch3ConfigRecording{State: batch3Show(t, c)}
}

func batch3CaseLoadFixture(t *testing.T) batch3ConfigRecording {
	root, cfgDir := batch3Env(t)
	path := filepath.Join(cfgDir, "config.yaml")
	if err := os.WriteFile(path, []byte(batch3BaseYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := Load(path)
	if err != nil {
		return batch3ConfigRecording{Err: err.Error(), State: batch3Files(t, root)}
	}
	c, err := f.Resolve("alt")
	if err != nil {
		return batch3ConfigRecording{Err: err.Error(), State: batch3Files(t, root)}
	}
	return batch3ConfigRecording{State: batch3Show(t, c) + "\n==files==\n" + batch3Files(t, root)}
}

func batch3CaseSetScalar(t *testing.T) batch3ConfigRecording {
	root, cfgDir := batch3Env(t)
	path := filepath.Join(cfgDir, "config.yaml")
	if err := os.WriteFile(path, []byte(batch3BaseYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	err := SetFileKey(path, "agent.think_mode", "always", false)
	rec := batch3ConfigRecording{State: batch3Files(t, root)}
	if err != nil {
		rec.Err = err.Error()
	}
	return rec
}

func batch3CaseSetRemove(t *testing.T) batch3ConfigRecording {
	root, cfgDir := batch3Env(t)
	path := filepath.Join(cfgDir, "config.yaml")
	if err := os.WriteFile(path, []byte(batch3BaseYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	err := SetFileKey(path, "agent.think_mode", "", true)
	rec := batch3ConfigRecording{State: batch3Files(t, root)}
	if err != nil {
		rec.Err = err.Error()
	}
	return rec
}

func batch3CaseSetProfile(t *testing.T) batch3ConfigRecording {
	root, cfgDir := batch3Env(t)
	path := filepath.Join(cfgDir, "config.yaml")
	if err := os.WriteFile(path, []byte(batch3BaseYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	err := SetFileKey(path, "agent.think_mode", "off", false)
	rec := batch3ConfigRecording{State: batch3Files(t, root)}
	if err != nil {
		rec.Err = err.Error()
	}
	return rec
}

func batch3CaseUpsertModel(t *testing.T) batch3ConfigRecording {
	root, cfgDir := batch3Env(t)
	path := filepath.Join(cfgDir, "config.yaml")
	if err := os.WriteFile(path, []byte(batch3BaseYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	m := Model{
		Endpoint: "https://api.example.invalid/v1", Model: "m1",
		APIKeyEnv: "M1_KEY", MaxTokensField: "max_completion_tokens",
		SendTemperature: boolPtr(false), PriceIn: 1.5, PriceOut: 6,
		ThinkingKwargs: true, Context: 32768,
		ToolChoiceMode: "auto", ThinkingMode: "disabled", ReasoningEffort: "high",
	}
	err := UpsertModel(path, "m1", m, false)
	rec := batch3ConfigRecording{State: batch3Files(t, root)}
	if err != nil {
		rec.Err = err.Error()
	}
	return rec
}

func boolPtr(v bool) *bool { return &v }

func batch3CaseRemoveModel(t *testing.T) batch3ConfigRecording {
	root, cfgDir := batch3Env(t)
	path := filepath.Join(cfgDir, "config.yaml")
	if err := os.WriteFile(path, []byte(batch3BaseYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	err := UpsertModel(path, "local", Model{}, true)
	rec := batch3ConfigRecording{State: batch3Files(t, root)}
	if err != nil {
		rec.Err = err.Error()
	}
	return rec
}

func batch3Validation(t *testing.T, yamlBody string) batch3ConfigRecording {
	root, cfgDir := batch3Env(t)
	path := filepath.Join(cfgDir, "config.yaml")
	if err := os.WriteFile(path, []byte(yamlBody), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := Load(path)
	if err != nil {
		return batch3ConfigRecording{Err: err.Error(), State: batch3Files(t, root)}
	}
	_, err = f.Resolve("")
	return batch3ConfigRecording{Err: errString(err), State: batch3Files(t, root)}
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func batch3CaseValidationDB(t *testing.T) batch3ConfigRecording {
	return batch3Validation(t, "defaults:\n  database:\n    url: not-a-url\n")
}

func batch3CaseValidationMCPTrust(t *testing.T) batch3ConfigRecording {
	return batch3Validation(t, "defaults:\n  mcp:\n    servers:\n      s:\n        transport: stdio\n        command: x\n        trust: bogus\n")
}

func batch3CaseValidationMCPGlob(t *testing.T) batch3ConfigRecording {
	return batch3Validation(t, "defaults:\n  mcp:\n    servers:\n      s:\n        transport: stdio\n        command: x\n        tools:\n          read_only: ['[']\n")
}

func batch3CaseValidationRemoteRole(t *testing.T) batch3ConfigRecording {
	return batch3Validation(t, "defaults:\n  privacy:\n    allow_remote: true\n    remote_roles: ['bogus']\n  models:\n    remote:\n      endpoint: https://api.example.invalid/v1\n      model: r\n  roles:\n    main: remote\n")
}

func batch3CaseValidationRemoteEndpoint(t *testing.T) batch3ConfigRecording {
	return batch3Validation(t, "defaults:\n  models:\n    remote:\n      endpoint: \"\"\n      model: r\n  roles:\n    main: remote\n")
}

const batch3ProtectYAML = `defaults:
  database:
    url: postgres://user:pass@db.internal.example:5432/konsolai
  mcp:
    servers:
      s:
        transport: http
        url: https://mcp.internal.example/rpc
        command: server-binary
        args: ['--token', 'ARGVALUE']
        env:
          TOKEN: ENVVALUE
        headers:
          Authorization: HEADERVALUE
`

func batch3CaseProtection(t *testing.T) batch3ConfigRecording {
	root, cfgDir := batch3Env(t)
	active := filepath.Join(cfgDir, "config.yaml")
	if err := os.WriteFile(active, []byte(batch3ProtectYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	// A project-visible symlink to the active config (the evidence scenario).
	project := filepath.Join(root, "project")
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(active, filepath.Join(project, "config.yaml")); err != nil {
		t.Fatal(err)
	}
	backup := active + ".bak-1"
	if err := os.WriteFile(backup, []byte(batch3ProtectYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	secrets := filepath.Join(root, "home", ".config", "konsolai", "secrets")
	if err := os.MkdirAll(filepath.Dir(secrets), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(secrets, []byte("main=VALUE\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KONSOLAI_CONFIG", active)
	var b strings.Builder
	for _, p := range []string{active, filepath.Join(project, "config.yaml"), backup, secrets, filepath.Join(project, "normal.go")} {
		kind, ok := ProtectedKindOf(p)
		fmt.Fprintf(&b, "kind %s ok=%v write=%v\n", kind, ok, IsProtectedWritePath(p))
	}
	for _, cmd := range []string{
		"echo hi > config.yaml", "cat config.yaml", "sed -i s/a/b/ config.yaml",
		"cp x config.yaml", "dd of=config.yaml", "python3 -c 'open(\"config.yaml\",\"w\")'",
		"go test ./...",
	} {
		token, hit := ShellProtected(cmd)
		fmt.Fprintf(&b, "shell %q hit=%v token=%s\n", cmd, hit, token)
	}
	raw, _ := os.ReadFile(active)
	b.WriteString("==masked==\n")
	b.WriteString(MaskConfigContent(string(raw)))
	return batch3ConfigRecording{State: b.String()}
}

func batch3CaseMigrationBackup(t *testing.T) batch3ConfigRecording {
	root, cfgDir := batch3Env(t)
	jsonPath := filepath.Join(cfgDir, "config.json")
	body := "{\"default_profile\":\"home\",\"profiles\":{\"home\":{\"database_url\":\"postgres://u@localhost:5432/k\",\"endpoint\":\"http://house/v1\",\"model\":\"home-model\",\"session_idle_minutes\":12,\"memory_rag\":false}}}"
	if err := os.WriteFile(jsonPath, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := Load("")
	notice := strings.ReplaceAll(f.Notice, root, "<tmp>")
	state := batch3Files(t, root)
	if err != nil {
		return batch3ConfigRecording{Err: err.Error(), State: state}
	}
	if _, err := f.Resolve(""); err != nil {
		return batch3ConfigRecording{Err: err.Error(), State: state}
	}
	return batch3ConfigRecording{State: "notice: " + notice + "\n" + state}
}

func batch3CaseAtomicMissing(t *testing.T) batch3ConfigRecording {
	root, cfgDir := batch3Env(t)
	path := filepath.Join(cfgDir, "config.yaml")
	err := SetFileKey(path, "ui.theme", "jade", false)
	rec := batch3ConfigRecording{State: batch3Files(t, root)}
	if err != nil {
		rec.Err = err.Error()
	}
	return rec
}

func batch3Cases(t *testing.T) map[string]func() batch3ConfigRecording {
	t.Helper()
	return map[string]func() batch3ConfigRecording{
		"defaults":                func() batch3ConfigRecording { return batch3CaseDefaults(t) },
		"init-yaml":               func() batch3ConfigRecording { return batch3CaseInit(t) },
		"load-missing":            func() batch3ConfigRecording { return batch3CaseLoadMissing(t) },
		"load-fixture":            func() batch3ConfigRecording { return batch3CaseLoadFixture(t) },
		"set-scalar-comments":     func() batch3ConfigRecording { return batch3CaseSetScalar(t) },
		"set-remove":              func() batch3ConfigRecording { return batch3CaseSetRemove(t) },
		"set-profile-preserved":   func() batch3ConfigRecording { return batch3CaseSetProfile(t) },
		"model-upsert":            func() batch3ConfigRecording { return batch3CaseUpsertModel(t) },
		"model-remove":            func() batch3ConfigRecording { return batch3CaseRemoveModel(t) },
		"atomic-missing":          func() batch3ConfigRecording { return batch3CaseAtomicMissing(t) },
		"validation-db":           func() batch3ConfigRecording { return batch3CaseValidationDB(t) },
		"validation-mcp-trust":    func() batch3ConfigRecording { return batch3CaseValidationMCPTrust(t) },
		"validation-mcp-glob":     func() batch3ConfigRecording { return batch3CaseValidationMCPGlob(t) },
		"validation-remote-role":  func() batch3ConfigRecording { return batch3CaseValidationRemoteRole(t) },
		"validation-remote-empty": func() batch3ConfigRecording { return batch3CaseValidationRemoteEndpoint(t) },
		"protection":              func() batch3ConfigRecording { return batch3CaseProtection(t) },
		"migration-backup":        func() batch3ConfigRecording { return batch3CaseMigrationBackup(t) },
	}
}

func TestBatch3ConfigRecordings(t *testing.T) {
	if len(batch3ConfigRecordings) == 0 {
		t.Skip("recordings data not present yet")
	}
	for name, run := range batch3Cases(t) {
		name, run := name, run
		t.Run(name, func(t *testing.T) {
			want, ok := batch3ConfigRecordings[name]
			if !ok {
				t.Fatalf("no recording for %q; regenerate with KONSOLAI_RECORD=1", name)
			}
			got := run()
			if got.State != want.State {
				t.Fatalf("state differs\n got: %q\nwant: %q", got.State, want.State)
			}
			if got.Err != want.Err {
				t.Fatalf("error differs\n got: %q\nwant: %q", got.Err, want.Err)
			}
		})
	}
}

func TestRecordBatch3Config(t *testing.T) {
	if os.Getenv("KONSOLAI_RECORD") != "1" {
		t.Skip("set KONSOLAI_RECORD=1 to regenerate the recordings")
	}
	cases := batch3Cases(t)
	names := make([]string, 0, len(cases))
	for name := range cases {
		names = append(names, name)
	}
	sort.Strings(names)
	var b strings.Builder
	b.WriteString("// Code generated by KONSOLAI_RECORD=1 go test ./internal/config -run TestRecordBatch3Config; DO NOT EDIT.\n\npackage config\n\nfunc init() {\n\tbatch3ConfigRecordings = map[string]batch3ConfigRecording{\n")
	for _, name := range names {
		rec := cases[name]()
		fmt.Fprintf(&b, "\t\t%q: {State: %q, Err: %q},\n", name, rec.State, rec.Err)
	}
	b.WriteString("\t}\n}\n")
	if err := os.WriteFile("recordings_batch3_data_test.go", []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("wrote recordings_batch3_data_test.go with %d recordings", len(names))
}
