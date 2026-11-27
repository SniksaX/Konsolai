package headless_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/SniksaX/Konsolai/internal/commands"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/result"
)

// jsonRenderer is the test frontend for command data: it never imports the
// terminal renderer. It writes the versioned result JSON and returns the exit
// code the frontend would exit with.
type jsonRenderer struct {
	lines []string
}

func (r *jsonRenderer) render(res result.Result) (int, error) {
	raw, err := result.Marshal(res)
	if err != nil {
		return 1, err
	}
	r.lines = append(r.lines, string(raw))
	return res.ExitCode, nil
}

func (r *jsonRenderer) last(t *testing.T) result.Result {
	t.Helper()
	if len(r.lines) == 0 {
		t.Fatal("renderer saw no result")
	}
	res, err := result.Unmarshal([]byte(r.lines[len(r.lines)-1]))
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func dataEnv(t *testing.T) (*commands.Env, *bytes.Buffer, *bytes.Buffer, string) {
	t.Helper()
	var out, errb bytes.Buffer
	prof := config.Builtin()
	prof.Name = "headless"
	prof.UI.ProbeTimeoutMS = 300
	cwd := t.TempDir()
	cfgPath := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(cfgPath, []byte("profiles:\n  headless: {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	env := &commands.Env{
		Profile: prof, Out: &out, Err: &errb, Cwd: cwd, Version: "test",
		Mem: memory.NewGuard(nil, nil), ConfigPath: cfgPath,
	}
	return env, &out, &errb, cfgPath
}

func runData(t *testing.T, env *commands.Env, name string, args []string) (result.Result, []byte) {
	t.Helper()
	cmd := commands.Default().Lookup(name)
	if cmd == nil {
		t.Fatalf("command %q not registered", name)
	}
	if cmd.RunResult == nil {
		t.Fatalf("command %q has no data path", name)
	}
	res, err := cmd.RunResult(context.Background(), env, args)
	if err != nil {
		t.Fatalf("%s RunResult: %v", name, err)
	}
	r := &jsonRenderer{}
	code, err := r.render(res)
	if err != nil {
		t.Fatalf("%s JSON: %v", name, err)
	}
	if code != res.ExitCode {
		t.Fatalf("%s renderer exit %d want %d", name, code, res.ExitCode)
	}
	raw := []byte(r.lines[len(r.lines)-1])
	return res, raw
}

func itemTypes(res result.Result) []string {
	out := make([]string, len(res.Items))
	for i, it := range res.Items {
		out[i] = result.Type(it)
	}
	return out
}

func TestHeadlessDataCommands(t *testing.T) {
	cases := []struct {
		name     string
		command  string
		args     []string
		setup    func(*commands.Env)
		wantExit int
		want     []string
	}{
		{"status", "status", nil, nil, 0, []string{"key_values"}},
		{"show-usage", "show", nil, nil, 2, []string{"error"}},
		{"show-missing", "show", []string{"1"}, nil, 1, []string{"error"}},
		{"facts-offline", "facts", nil, nil, 1, []string{"error"}},
		{"diff-missing", "diff", nil, nil, 1, []string{"error"}},
		{"output-none", "output", nil, nil, 1, []string{"error"}},
		{"recall-offline", "recall", []string{"auth"}, nil, 1, []string{"error"}},
		{"config-show", "config", []string{"show"}, nil, 0, []string{"text"}},
		{"config-path", "config", []string{"path"}, nil, 0, []string{"text"}},
		{"config-validate", "config", []string{"validate"}, nil, 0, []string{"text"}},
		{"config-diff", "config", []string{"diff"}, nil, 0, []string{"text"}},
	}
	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			env, out, errb, cfgPath := dataEnv(t)
			_ = cfgPath
			if c.command == "status" {
				env.Profile = config.WithMain("http://127.0.0.1:9/v1", "m")
				env.Profile.UI.ProbeTimeoutMS = 300
			}
			if c.setup != nil {
				c.setup(env)
			}
			if stringsHas(c.command, "config") {
				// The config data path reads the profile and the file only.
			}
			res, raw := runData(t, env, c.command, c.args)
			if res.ExitCode != c.wantExit {
				t.Fatalf("exit %d want %d (raw %s)", res.ExitCode, c.wantExit, raw)
			}
			got := itemTypes(res)
			if len(got) != len(c.want) {
				t.Fatalf("items %v want %v", got, c.want)
			}
			for i := range c.want {
				if got[i] != c.want[i] {
					t.Fatalf("items %v want %v", got, c.want)
				}
			}
			decoded, err := result.Unmarshal(raw)
			if err != nil {
				t.Fatalf("round trip: %v", err)
			}
			if decoded.ExitCode != c.wantExit {
				t.Fatalf("decoded exit %d", decoded.ExitCode)
			}
			if out.Len() != 0 || errb.Len() != 0 {
				t.Fatalf("data path wrote writers out=%q err=%q", out.String(), errb.String())
			}
		})
	}
}

// minifier keeps the helper independent of strings import growth.
func stringsHas(s, sub string) bool {
	return len(s) >= len(sub) && len(sub) > 0 && (s == sub || len(s) > len(sub) && indexOf(s, sub) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
