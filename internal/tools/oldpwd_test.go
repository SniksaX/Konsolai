package tools

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/safety"
)

// TestShellOldPWDIsTheBase: a command run with cwd ".smoke" (or a rewritten
// leading "cd .smoke &&") sees $OLDPWD as the directory the cwd is relative
// to, as a real "cd" would leave it, never the OLDPWD Konsolai was started
// with.
func TestShellOldPWDIsTheBase(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, ".smoke"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OLDPWD", os.TempDir())
	g, err := safety.New(root)
	if err != nil {
		t.Fatal(err)
	}
	tool, _ := NewRegistry(g, io.Discard, nil, nil, nil).Get("run_shell")
	base := g.Base()
	for _, args := range []string{
		`{"cmd":"echo \"[$OLDPWD]\"","cwd":".smoke"}`,
		`{"cmd":"cd .smoke && echo \"[$OLDPWD]\""}`,
	} {
		act, err := tool.Prepare(args)
		if err != nil {
			t.Fatal(err)
		}
		res, err := act.Run(context.Background())
		if err != nil || res.IsError {
			t.Fatalf("%s: %v %+v", args, err, res)
		}
		if !strings.Contains(res.Output, "["+base+"]") {
			t.Fatalf("%s: OLDPWD in %q, want %q", args, res.Output, base)
		}
	}
}
