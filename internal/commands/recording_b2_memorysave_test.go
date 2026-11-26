package commands

import (
	"context"
	"errors"
	"github.com/SniksaX/Konsolai/internal/memory"
	"os"
	"path/filepath"
	"testing"
)

// TestRecordingB2MemorySave pins the exact stdout, stderr and exit code of
// these commands before they move to typed results.
func TestRecordingB2MemorySave(t *testing.T) {
	cases := []struct {
		name             string
		run              func(t *testing.T) (string, string, int)
		wantOut, wantErr string
		wantCode         int
	}{
		{
			name: "remember-usage",
			run: func(t *testing.T) (string, string, int) {
				env, out, errb := b2RecordingEnv(t)
				code := runRemember(context.Background(), env, nil)
				return out.String(), errb.String(), code
			},
			wantOut:  "",
			wantErr:  "usage: /remember [--project] \"<fact>\"\n",
			wantCode: 2,
		},
		{
			name: "remember-offline",
			run: func(t *testing.T) (string, string, int) {
				env, out, errb := b2RecordingEnv(t)
				env.Mem = memory.NewGuard(nil, nil)
				code := runRemember(context.Background(), env, []string{"a fact"})
				return out.String(), errb.String(), code
			},
			wantOut:  "",
			wantErr:  "memory is not configured (see ~/.config/konsolai/config.yaml)\n",
			wantCode: 1,
		},
		{
			name: "forget-usage",
			run: func(t *testing.T) (string, string, int) {
				env, out, errb := b2RecordingEnv(t)
				code := runForget(context.Background(), env, []string{"bad"})
				return out.String(), errb.String(), code
			},
			wantOut:  "",
			wantErr:  "usage: /forget user|project <id>\n",
			wantCode: 2,
		},
		{
			name: "forget-offline",
			run: func(t *testing.T) (string, string, int) {
				env, out, errb := b2RecordingEnv(t)
				env.Mem = memory.NewGuard(nil, nil)
				code := runForget(context.Background(), env, []string{"user", "1"})
				return out.String(), errb.String(), code
			},
			wantOut:  "",
			wantErr:  "memory is not configured (see ~/.config/konsolai/config.yaml)\n",
			wantCode: 1,
		},
		{
			name: "prune-offline",
			run: func(t *testing.T) (string, string, int) {
				env, out, errb := b2RecordingEnv(t)
				env.Mem = memory.NewGuard(nil, nil)
				code := runPrune(context.Background(), env, nil)
				return out.String(), errb.String(), code
			},
			wantOut:  "",
			wantErr:  "memory is not configured (see ~/.config/konsolai/config.yaml)\n",
			wantCode: 1,
		},
		{
			name: "save-no-answers",
			run: func(t *testing.T) (string, string, int) {
				env, out, errb := b2RecordingEnv(t)
				code := runSave(context.Background(), env, nil)
				return out.String(), errb.String(), code
			},
			wantOut:  "",
			wantErr:  "no answers\n",
			wantCode: 1,
		},
		{
			name: "save-usage",
			run: func(t *testing.T) (string, string, int) {
				env, out, errb := b2RecordingEnv(t)
				code := runSave(context.Background(), env, []string{"a", "b"})
				return out.String(), errb.String(), code
			},
			wantOut:  "",
			wantErr:  "usage: /save [file]\n",
			wantCode: 2,
		},
		{
			name: "save-default",
			run: func(t *testing.T) (string, string, int) {
				env, out, errb := b2RecordingEnv(t)
				env.LoadHistory = func(context.Context, int) []histItem { return samplePairs() }
				env.Cwd = t.TempDir()
				code := runSave(context.Background(), env, nil)
				return out.String(), errb.String(), code
			},
			wantOut:  "saved one-liner.md (40 B)\n",
			wantErr:  "",
			wantCode: 0,
		},
		{
			name: "save-refuse-overwrite",
			run: func(t *testing.T) (string, string, int) {
				env, out, errb := b2RecordingEnv(t)
				env.LoadHistory = func(context.Context, int) []histItem { return samplePairs() }
				env.Cwd = t.TempDir()
				if err := os.WriteFile(filepath.Join(env.Cwd, "one-liner.md"), []byte("old"), 0644); err != nil {
					t.Fatal(err)
				}
				code := runSave(context.Background(), env, nil)
				return out.String(), errb.String(), code
			},
			wantOut:  "",
			wantErr:  "refusing to overwrite one-liner.md (pass --force)\n",
			wantCode: 1,
		},
		{
			name: "save-force",
			run: func(t *testing.T) (string, string, int) {
				env, out, errb := b2RecordingEnv(t)
				env.LoadHistory = func(context.Context, int) []histItem { return samplePairs() }
				env.Cwd = t.TempDir()
				if err := os.WriteFile(filepath.Join(env.Cwd, "one-liner.md"), []byte("old"), 0644); err != nil {
					t.Fatal(err)
				}
				code := runSave(context.Background(), env, []string{"--force"})
				return out.String(), errb.String(), code
			},
			wantOut:  "saved one-liner.md (40 B)\n",
			wantErr:  "",
			wantCode: 0,
		},
		{
			name: "pdf-no-answers",
			run: func(t *testing.T) (string, string, int) {
				env, out, errb := b2RecordingEnv(t)
				code := runPDF(context.Background(), env, nil)
				return out.String(), errb.String(), code
			},
			wantOut:  "",
			wantErr:  "no answers\n",
			wantCode: 1,
		},
		{
			name: "pdf-usage",
			run: func(t *testing.T) (string, string, int) {
				env, out, errb := b2RecordingEnv(t)
				code := runPDF(context.Background(), env, []string{"a", "b"})
				return out.String(), errb.String(), code
			},
			wantOut:  "",
			wantErr:  "usage: /pdf [file]\n",
			wantCode: 2,
		},
		{
			name: "pdf-skipped",
			run: func(t *testing.T) (string, string, int) {
				env, out, errb := b2RecordingEnv(t)
				env.LoadHistory = func(context.Context, int) []histItem { return samplePairs() }
				env.Cwd = t.TempDir()
				saved := renderChrome
				renderChrome = func() (string, error) { return "", errors.New("no chrome") }
				defer func() { renderChrome = saved }()
				code := runPDF(context.Background(), env, nil)
				return out.String(), errb.String(), code
			},
			wantOut:  "",
			wantErr:  "pdf skipped: no chrome\n",
			wantCode: 1,
		},
	}
	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			out, errs, code := c.run(t)
			checkB2Recording(t, c.name, out, errs, code, c.wantCode, c.wantOut, c.wantErr)
		})
	}
}
