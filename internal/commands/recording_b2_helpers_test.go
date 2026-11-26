package commands

import (
	"bytes"
	"path/filepath"
	"testing"

	"github.com/SniksaX/Konsolai/internal/ui"
)

// b2RecordingEnv isolates the process state a recorded command may touch and
// forces the plain (non-TTY) palette so the recorded bytes are reproducible.
func b2RecordingEnv(t *testing.T) (*Env, *bytes.Buffer, *bytes.Buffer) {
	t.Helper()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	restore := ui.ForceTheme(ui.Palette{})
	t.Cleanup(restore)
	env, out, errb := testEnv(t)
	env.ConfigPath = filepath.Join(t.TempDir(), "config.yaml")
	return env, out, errb
}

// checkB2Recording fails on any byte or exit-code difference.
func checkB2Recording(t *testing.T, name, gotOut, gotErr string, gotCode, wantCode int, wantOut, wantErr string) {
	t.Helper()
	if gotCode != wantCode {
		t.Fatalf("%s: exit %d want %d (out %q err %q)", name, gotCode, wantCode, gotOut, gotErr)
	}
	if gotOut != wantOut {
		t.Fatalf("%s: stdout differs\n got: %q\nwant: %q", name, gotOut, wantOut)
	}
	if gotErr != wantErr {
		t.Fatalf("%s: stderr differs\n got: %q\nwant: %q", name, gotErr, wantErr)
	}
}
