package commands

import (
	"context"
	"errors"
	"github.com/SniksaX/Konsolai/internal/turn"
	"testing"
)

// TestRecordingB2Session pins the exact stdout, stderr and exit code of
// these commands before they move to typed results.
func TestRecordingB2Session(t *testing.T) {
	cases := []struct {
		name             string
		run              func(t *testing.T) (string, string, int)
		wantOut, wantErr string
		wantCode         int
	}{
		{
			name: "new-repl",
			run: func(t *testing.T) (string, string, int) {
				env, out, errb := b2RecordingEnv(t)
				env.InRepl = true
				called := false
				env.OnNewSession = func() { called = true }
				code := Default().Dispatch(context.Background(), env, "new", nil)
				if !called {
					t.Fatal("OnNewSession not called")
				}
				return out.String(), errb.String(), code
			},
			wantOut:  "next request starts a new session\n",
			wantErr:  "",
			wantCode: 0,
		},
		{
			name: "new-close-error",
			run: func(t *testing.T) (string, string, int) {
				env, out, errb := b2RecordingEnv(t)
				env.CloseAll = func(context.Context) error { return errors.New("boom") }
				code := Default().Dispatch(context.Background(), env, "new", nil)
				return out.String(), errb.String(), code
			},
			wantOut:  "",
			wantErr:  "konsolai: boom\n",
			wantCode: 1,
		},
		{
			name: "new-close-ok",
			run: func(t *testing.T) (string, string, int) {
				env, out, errb := b2RecordingEnv(t)
				env.CloseAll = func(context.Context) error { return nil }
				code := Default().Dispatch(context.Background(), env, "new", nil)
				return out.String(), errb.String(), code
			},
			wantOut:  "next request starts a new session\n",
			wantErr:  "",
			wantCode: 0,
		},
		{
			name: "resume-usage-none",
			run: func(t *testing.T) (string, string, int) {
				env, out, errb := b2RecordingEnv(t)
				code := runResume(context.Background(), env, nil)
				return out.String(), errb.String(), code
			},
			wantOut:  "",
			wantErr:  "usage: /resume <n> \"<request>\"\n",
			wantCode: 2,
		},
		{
			name: "resume-usage-empty-request",
			run: func(t *testing.T) (string, string, int) {
				env, out, errb := b2RecordingEnv(t)
				code := runResume(context.Background(), env, []string{"1", "  "})
				return out.String(), errb.String(), code
			},
			wantOut:  "",
			wantErr:  "usage: /resume <n> \"<request>\"\n",
			wantCode: 2,
		},
		{
			name: "resume-no-such",
			run: func(t *testing.T) (string, string, int) {
				env, out, errb := b2RecordingEnv(t)
				env.LoadHistory = func(context.Context, int) []histItem { return nil }
				code := runResume(context.Background(), env, []string{"1", "do"})
				return out.String(), errb.String(), code
			},
			wantOut:  "",
			wantErr:  "no such session\n",
			wantCode: 1,
		},
		{
			name: "resume-ok",
			run: func(t *testing.T) (string, string, int) {
				env, out, errb := b2RecordingEnv(t)
				env.LoadHistory = func(context.Context, int) []histItem { return samplePairs() }
				var got turn.Request
				env.RunTurn = func(_ context.Context, req turn.Request) turn.Result {
					got = req
					return turn.Result{ExitCode: 0}
				}
				code := runResume(context.Background(), env, []string{"1", "keep going"})
				if got.ResumeSession != "s1" || got.Text != "keep going" {
					t.Fatalf("request %+v", got)
				}
				return out.String(), errb.String(), code
			},
			wantOut:  "",
			wantErr:  "",
			wantCode: 0,
		},
		{
			name: "resume-exit-four",
			run: func(t *testing.T) (string, string, int) {
				env, out, errb := b2RecordingEnv(t)
				env.LoadHistory = func(context.Context, int) []histItem { return samplePairs() }
				env.RunTurn = func(context.Context, turn.Request) turn.Result { return turn.Result{ExitCode: 4} }
				code := runResume(context.Background(), env, []string{"1", "go"})
				return out.String(), errb.String(), code
			},
			wantOut:  "",
			wantErr:  "",
			wantCode: 4,
		},
		{
			name: "compact-no-repl",
			run: func(t *testing.T) (string, string, int) {
				env, out, errb := b2RecordingEnv(t)
				code := runCompact(context.Background(), env, nil)
				return out.String(), errb.String(), code
			},
			wantOut:  "",
			wantErr:  "/compact is only available in the REPL\n",
			wantCode: 2,
		},
		{
			name: "compact-ok",
			run: func(t *testing.T) (string, string, int) {
				env, out, errb := b2RecordingEnv(t)
				env.OnCompact = func(context.Context) int { return 0 }
				code := runCompact(context.Background(), env, nil)
				return out.String(), errb.String(), code
			},
			wantOut:  "",
			wantErr:  "",
			wantCode: 0,
		},
		{
			name: "compact-error",
			run: func(t *testing.T) (string, string, int) {
				env, out, errb := b2RecordingEnv(t)
				env.OnCompact = func(context.Context) int { return 1 }
				code := runCompact(context.Background(), env, nil)
				return out.String(), errb.String(), code
			},
			wantOut:  "",
			wantErr:  "",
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
