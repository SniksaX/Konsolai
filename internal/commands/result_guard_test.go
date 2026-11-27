package commands

import (
	"bytes"
	"context"
	"io"
	"os"
	"testing"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/result"
)

// migratedResultCommands lists the commands whose data path must not write the
// terminal itself. The guard below fails if one of them writes Env.Out or the
// process stdout/stderr. Empty until the first migration.
var migratedResultCommands = []string{
	"help",
	"doctor",
	"save",
	"pdf",
	"new",
	"remember",
	"forget",
	"prune",
	"history",
	"models",
	"stats",
	"show",
	"status",
	"facts",
	"diff",
	"output",
	"recall",
	"config",
}

type resultSpy struct {
	bytes.Buffer
}

func (s *resultSpy) Write(p []byte) (int, error) { return s.Buffer.Write(p) }

func guardEnv(t *testing.T) (*Env, *resultSpy, *resultSpy) {
	t.Helper()
	out := &resultSpy{}
	errw := &resultSpy{}
	prof := config.WithMain("http://127.0.0.1:9/v1", "m")
	prof.Name = "default"
	return &Env{
		Profile: prof,
		Out:     out,
		Err:     errw,
		Cwd:     t.TempDir(),
		Version: "test",
		Mem:     memory.NewGuard(nil, nil),
	}, out, errw
}

// TestRunResultAdapterRendersAndReturnsExitCode proves the adapter prefers the
// data path, renders it, and keeps the result's exit code.
func TestRunResultAdapterRendersAndReturnsExitCode(t *testing.T) {
	legacyCalled := false
	reg := Registry{cmds: []Command{{
		Name: "sample",
		Run: func(context.Context, *Env, []string) int {
			legacyCalled = true
			return 9
		},
		RunResult: func(context.Context, *Env, []string) (result.Result, error) {
			return result.Result{
				Items:    []result.Item{result.Notice{Level: result.LevelInfo, Text: "hi"}},
				ExitCode: 3,
			}, nil
		},
	}}}
	env, out, _ := guardEnv(t)
	if code := reg.Dispatch(context.Background(), env, "sample", nil); code != 3 {
		t.Fatalf("exit code %d, want 3", code)
	}
	if legacyCalled {
		t.Fatal("the adapter called the legacy Run")
	}
	if out.String() != "hi\n" {
		t.Fatalf("rendered %q", out.String())
	}
}

// TestMigratedResultCommandsDoNotWrite is the print guard: a migrated command
// must return data, never bytes. A write to Env.Out/Env.Err or to the process
// stdout/stderr fails it.
func TestMigratedResultCommandsDoNotWrite(t *testing.T) {
	if len(migratedResultCommands) == 0 {
		t.Log("no commands migrated to results yet")
		return
	}
	reg := Default()
	for _, name := range migratedResultCommands {
		name := name
		t.Run(name, func(t *testing.T) {
			c := reg.Lookup(name)
			if c == nil {
				t.Fatalf("migrated command %q is not registered", name)
			}
			if c.RunResult == nil {
				t.Fatalf("migrated command %q has no RunResult", name)
			}
			env, out, errw := guardEnv(t)
			stdout, stderr := captureProcessStdio(t, func() {
				defer func() {
					if r := recover(); r != nil {
						t.Fatalf("migrated command %q panicked: %v", name, r)
					}
				}()
				_, _ = c.RunResult(context.Background(), env, nil)
			})
			if out.Len() != 0 || errw.Len() != 0 {
				t.Fatalf("migrated command %q wrote Env: out=%q err=%q", name, out.String(), errw.String())
			}
			if stdout != "" || stderr != "" {
				t.Fatalf("migrated command %q wrote stdio: out=%q err=%q", name, stdout, stderr)
			}
		})
	}
}

// captureProcessStdio redirects os.Stdout/os.Stderr around fn and returns what
// it printed. It is the fmt.Print* half of the guard.
func captureProcessStdio(t *testing.T, fn func()) (string, string) {
	t.Helper()
	oldOut, oldErr := os.Stdout, os.Stderr
	outR, outW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout, os.Stderr = outW, errW
	defer func() { os.Stdout, os.Stderr = oldOut, oldErr }()
	fn()
	_ = outW.Close()
	_ = errW.Close()
	var outBuf, errBuf bytes.Buffer
	_, _ = io.Copy(&outBuf, outR)
	_, _ = io.Copy(&errBuf, errR)
	_ = outR.Close()
	_ = errR.Close()
	return outBuf.String(), errBuf.String()
}
