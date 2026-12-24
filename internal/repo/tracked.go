package repo

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Tracked returns which of dirs, folders below root, hold a file that git tracks.
// The repository can be root or a folder above it. When there is one and git
// cannot answer, every folder counts. Nothing in the repository's settings can
// start a program here.
func Tracked(ctx context.Context, root string, dirs []string) map[string]bool {
	out := map[string]bool{}
	if len(dirs) == 0 {
		return out
	}
	if _, err := os.Lstat(filepath.Join(Root(root), ".git")); os.IsNotExist(err) {
		return out // no repository
	}
	args := append([]string{"--literal-pathspecs", "-c", "core.fsmonitor=false", "-C", root, "ls-files", "-z", "--"}, dirs...)
	cmd := exec.CommandContext(ctx, "git", args...)
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "GIT_") {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	cmd.Env = append(cmd.Env, "GIT_OPTIONAL_LOCKS=0", "GIT_NO_LAZY_FETCH=1")
	list, err := cmd.Output()
	for _, d := range dirs {
		out[d] = err != nil
	}
	for _, p := range strings.Split(string(list), "\x00") {
		for _, d := range dirs {
			if p == d || strings.HasPrefix(p, d+"/") {
				out[d] = true
			}
		}
	}
	return out
}
