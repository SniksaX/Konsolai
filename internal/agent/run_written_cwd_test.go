package agent

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/tools"
)

type cwdRunConfirm struct{ asked []string }

func (c *cwdRunConfirm) Confirm(string, string) (interaction.Decision, string, error) {
	return interaction.Approve, "", nil
}
func (c *cwdRunConfirm) ConfirmForced(string, string) (interaction.Decision, string, error) {
	return interaction.Approve, "", nil
}
func (c *cwdRunConfirm) ConfirmSensitive(string, string) (interaction.Decision, string, error) {
	return interaction.Approve, "", nil
}
func (c *cwdRunConfirm) ConfirmRunWritten(summary, preview string) (interaction.Decision, string, error) {
	c.asked = append(c.asked, summary)
	return interaction.Reject, "", nil
}

func namedRootGuard(t *testing.T) (*safety.Guard, string, string) {
	t.Helper()
	root := t.TempDir()
	named := t.TempDir()
	g, err := safety.New(root)
	if err != nil {
		t.Fatal(err)
	}
	g.AllowRoots([]string{named})
	return g, root, named
}

func runInNamedRoot(t *testing.T, g *safety.Guard, replies []llm.Message) (*cwdRunConfirm, error) {
	t.Helper()
	conf := &cwdRunConfirm{}
	reg := tools.NewRegistry(g, io.Discard, nil, nil, nil)
	_, _, err := setupCfg(t, replies, conf, Config{Guard: g, Tools: reg, MaxSteps: 5})
	return conf, err
}

func shellCallJSON(cwd, cmd string) string {
	return `{"cwd":"` + cwd + `","cmd":"` + cmd + `"}`
}

func writeShellRunReplies(path, cwd, cmd string) []llm.Message {
	return []llm.Message{
		assistant(call("w1", "write_file", `{"path":"`+path+`","content":"echo hi"}`)),
		assistant(call("r1", "run_shell", shellCallJSON(cwd, cmd))),
		assistant(call("f1", "finish", `{"summary":"done"}`)),
	}
}

// TestRunWrittenUsesEffectiveCwd: a file written into a named root and run
// with an explicit run_shell cwd (or leading cd) must still ask.
func TestRunWrittenUsesEffectiveCwd(t *testing.T) {
	cases := []struct {
		name     string
		write    func(t *testing.T, named string) string
		cmd      string
		cwd      func(named string) string
		wantFile string
	}{
		{"dot-slash", func(t *testing.T, n string) string { return filepath.Join(n, "build.sh") }, "./build.sh", func(n string) string { return n }, "build.sh"},
		{"bash", func(t *testing.T, n string) string { return filepath.Join(n, "build.sh") }, "bash build.sh", func(n string) string { return n }, "build.sh"},
		{"python", func(t *testing.T, n string) string { return filepath.Join(n, "tool.py") }, "python tool.py", func(n string) string { return n }, "tool.py"},
		{"node", func(t *testing.T, n string) string { return filepath.Join(n, "app.js") }, "node app.js", func(n string) string { return n }, "app.js"},
		{"make", func(t *testing.T, n string) string { return filepath.Join(n, "Makefile") }, "make", func(n string) string { return n }, "Makefile"},
		{"npm-run", func(t *testing.T, n string) string { return filepath.Join(n, "package.json") }, "npm run build", func(n string) string { return n }, "package.json"},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			g, _, named := namedRootGuard(t)
			path := tc.write(t, named)
			conf, err := runInNamedRoot(t, g, writeShellRunReplies(path, tc.cwd(named), tc.cmd))
			if !errorsIsRefused(err) {
				t.Fatalf("err %v, want refused", err)
			}
			if len(conf.asked) != 1 || !strings.Contains(conf.asked[0], tc.wantFile) {
				t.Fatalf("run question %q", conf.asked)
			}
		})
	}
}

func TestRunWrittenRelativeAndSymlinkTargets(t *testing.T) {
	g, _, named := namedRootGuard(t)
	sub := filepath.Join(named, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("build.sh", filepath.Join(named, "link.sh")); err != nil {
		t.Fatal(err)
	}
	build := filepath.Join(named, "build.sh")
	for _, tc := range []struct{ cwd, cmd string }{
		{sub, "../build.sh"},
		{named, "./link.sh"},
	} {
		conf, err := runInNamedRoot(t, g, []llm.Message{
			assistant(call("w1", "write_file", `{"path":"`+build+`","content":"echo hi"}`)),
			assistant(call("r1", "run_shell", shellCallJSON(tc.cwd, tc.cmd))),
			assistant(call("f1", "finish", `{"summary":"done"}`)),
		})
		if !errorsIsRefused(err) {
			t.Fatalf("%s err %v, want refused", tc.cmd, err)
		}
		if len(conf.asked) != 1 || !strings.Contains(conf.asked[0], "build.sh") {
			t.Fatalf("%s run question %q", tc.cmd, conf.asked)
		}
	}
}

func TestRunWrittenNotWrittenDoesNotAsk(t *testing.T) {
	g, _, named := namedRootGuard(t)
	if err := os.WriteFile(filepath.Join(named, "other.sh"), []byte("echo hi\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	conf, err := runInNamedRoot(t, g, []llm.Message{
		assistant(call("w1", "write_file", `{"path":"`+filepath.Join(named, "build.sh")+`","content":"echo hi"}`)),
		assistant(call("r1", "run_shell", shellCallJSON(named, "./other.sh"))),
		assistant(call("r2", "run_shell", shellCallJSON(named, "cat build.sh"))),
		assistant(call("r3", "run_shell", shellCallJSON(named, "ls build.sh"))),
		assistant(call("f1", "finish", `{"summary":"done"}`)),
	})
	if err != nil {
		t.Fatalf("unexpected refusal: %v", err)
	}
	if len(conf.asked) != 0 {
		t.Fatalf("asked for a file not written: %q", conf.asked)
	}
}

func TestShellWritesCountAsWritten(t *testing.T) {
	cases := []struct {
		name    string
		prepare func(t *testing.T, named string)
		write   string
	}{
		{"redirect", nil, `printf '#!/bin/sh\necho hi\n' > gen.sh`},
		{"tee", nil, `printf '#!/bin/sh\necho hi\n' | tee gen.sh`},
		{"sed-in-place", func(t *testing.T, n string) {
			if err := os.WriteFile(filepath.Join(n, "gen.sh"), []byte("a\n"), 0o755); err != nil {
				t.Fatal(err)
			}
		}, `sed -i 's/a/b/' gen.sh`},
		{"cp-new-name", func(t *testing.T, n string) {
			if err := os.WriteFile(filepath.Join(n, "old.sh"), []byte("old\n"), 0o755); err != nil {
				t.Fatal(err)
			}
		}, `cp old.sh gen.sh`},
		{"mv-new-name", func(t *testing.T, n string) {
			if err := os.WriteFile(filepath.Join(n, "old.sh"), []byte("old\n"), 0o755); err != nil {
				t.Fatal(err)
			}
		}, `mv old.sh gen.sh`},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			g, _, named := namedRootGuard(t)
			if tc.prepare != nil {
				tc.prepare(t, named)
			}
			conf, err := runInNamedRoot(t, g, []llm.Message{
				assistant(call("s1", "run_shell", shellCallJSON(named, tc.write))),
				assistant(call("r1", "run_shell", shellCallJSON(named, "./gen.sh"))),
				assistant(call("f1", "finish", `{"summary":"done"}`)),
			})
			if !errorsIsRefused(err) {
				t.Fatalf("err %v, want refused", err)
			}
			if len(conf.asked) != 1 || !strings.Contains(conf.asked[0], "gen.sh") {
				t.Fatalf("run question %q", conf.asked)
			}
		})
	}
}

// TestRunWrittenEffectiveCwdRefusedByYes shows --yes refuses the question even
// when the run target is resolved through an explicit cwd in a named root.
func TestRunWrittenEffectiveCwdRefusedByYes(t *testing.T) {
	g, _, named := namedRootGuard(t)
	conf := &cwdRunConfirm{}
	reg := tools.NewRegistry(g, io.Discard, nil, nil, nil)
	build := filepath.Join(named, "build")
	_, _, err := setupCfg(t, []llm.Message{
		assistant(call("w1", "write_file", `{"path":"`+build+`","content":"echo hi"}`)),
		assistant(call("r1", "run_shell", shellCallJSON(named, "./build"))),
		assistant(call("f1", "finish", `{"summary":"done"}`)),
	}, conf, Config{Guard: g, Tools: reg, MaxSteps: 5, AutoApprove: true})
	if !errorsIsRefused(err) {
		t.Fatalf("err %v, want refused", err)
	}
	if len(conf.asked) != 0 {
		t.Fatalf("--yes asked instead of refusing: %q", conf.asked)
	}
}

// TestRunWrittenLeadingCDRewrite covers the leading-cd rewrite: the effective
// cwd comes from the rewritten shell action, not the guard base.
func TestRunWrittenLeadingCDRewrite(t *testing.T) {
	g, _, named := namedRootGuard(t)
	build := filepath.Join(named, "build.sh")
	conf, err := runInNamedRoot(t, g, []llm.Message{
		assistant(call("w1", "write_file", `{"path":"`+build+`","content":"echo hi"}`)),
		assistant(call("r1", "run_shell", shellCallJSON("", "cd "+named+" && ./build.sh"))),
		assistant(call("f1", "finish", `{"summary":"done"}`)),
	})
	if !errorsIsRefused(err) {
		t.Fatalf("err %v, want refused", err)
	}
	if len(conf.asked) != 1 || !strings.Contains(conf.asked[0], "build.sh") {
		t.Fatalf("run question %q", conf.asked)
	}
}
