package turn

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/sandbox"
	"github.com/SniksaX/Konsolai/internal/staging"
	"github.com/SniksaX/Konsolai/internal/trace"
)

// openBox returns the sandbox for the model's shell commands. nil runs them on
// the host as before: the setting is off, this system has no engine, or a
// container is the only wall. A Linux machine without a safe sandbox gets a box
// that asks before every command. shared are the shared files of the project.
func (r *Runner) openBox(ctx context.Context, guard *safety.Guard, throwaway, tryFirst bool, shared func(context.Context) ([]sandbox.SharedFile, error)) *staging.Box {
	if r.Sandbox == nil || r.Profile.SandboxOff() {
		return nil
	}
	st := r.Sandbox.Status(ctx)
	switch st.State {
	case sandbox.Container, sandbox.Unsupported:
		return nil
	case sandbox.Unavailable:
		return staging.None(st.Reason)
	}
	root := guard.Root()
	t := sandbox.Turn{Project: root, ExtraSensitive: r.Profile.Safety.ExtraSensitivePaths, Throwaway: throwaway, Shared: shared}
	t.Hide = r.hidden()
	gitHost := ""
	if !throwaway {
		gitHost = readGitSettings(ctx, root, &t)
	}
	return staging.New(staging.Options{
		Open: func() (sandbox.Layer, error) {
			if ctx.Err() != nil {
				// The user stopped the turn, and it can still go on in a new layer.
				return r.Sandbox.Open(context.WithoutCancel(ctx), t)
			}
			return r.Sandbox.Open(ctx, t)
		},
		Desktop:  st.Desktop,
		GitHost:  gitHost,
		TryFirst: tryFirst,
	})
}

// hidden are the settings files that no sandbox shows.
func (r *Runner) hidden() []string {
	out := append(config.ProtectedPaths(), trace.CallsDir())
	if r.Config != nil {
		file := r.Config.Path()
		out = append(out, file)
		if copies, err := filepath.Glob(file + ".bak-*"); err == nil {
			out = append(out, copies...)
		}
	}
	return out
}

// openScoutBox is the box of one scout: it keeps nothing and never asks.
func (r *Runner) openScoutBox(ctx context.Context, guard *safety.Guard) *staging.Box {
	b := r.openBox(ctx, guard, true, false, nil)
	if b != nil {
		b.BoxOnly = true
	}
	return b
}

// readGitSettings fills in what a commit in the box needs from the user's git
// settings, which the box does not show. The result says why a commit must run
// outside, or is "".
func readGitSettings(ctx context.Context, root string, t *sandbox.Turn) (host string) {
	cmd := exec.CommandContext(ctx, "git", "-C", root, "config", "-z", "--show-scope", "--type=path", "--get-regexp",
		`^(user\.(name|email)|commit\.gpgsign|tag\.gpgsign|core\.(hookspath|excludesfile))$`)
	out, _ := cmd.Output() // no match is an error too
	fields := strings.Split(string(out), "\x00")
	for i := 0; i+1 < len(fields); i += 2 {
		scope := fields[i]
		key, value, set := strings.Cut(fields[i+1], "\n")
		switch key {
		case "user.name":
			t.GitName = value
		case "user.email":
			t.GitEmail = value
		case "core.excludesfile":
			t.GitIgnore = value
		case "commit.gpgsign", "tag.gpgsign":
			if on := strings.ToLower(value); !set || on == "true" || on == "yes" || on == "on" || on == "1" {
				host = "your git settings sign commits, and the key is not in the sandbox"
			}
		case "core.hookspath":
			// The engine itself checks the settings of the repository.
			if scope != "local" && scope != "worktree" && value != "" {
				host = "your git settings run hooks from a folder outside the project"
			}
		}
	}
	if t.GitIgnore == "" {
		dir := os.Getenv("XDG_CONFIG_HOME")
		if dir == "" {
			if home, err := os.UserHomeDir(); err == nil {
				dir = filepath.Join(home, ".config")
			}
		}
		if dir != "" {
			t.GitIgnore = filepath.Join(dir, "git", "ignore")
		}
	}
	return host
}
