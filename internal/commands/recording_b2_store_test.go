package commands

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/memory"
)

// TestRecordingB2Store pins the commands that need the session store: the
// memory mutations and the deterministic /index modes. It uses the isolated
// per-test schema from the test database and skips without it.
func TestRecordingB2Store(t *testing.T) {
	raw := os.Getenv("KONSOLAI_TEST_DATABASE_URL")
	if raw == "" {
		t.Skip("KONSOLAI_TEST_DATABASE_URL not set")
	}
	cases := []struct {
		name    string
		run     func(t *testing.T) (string, string, int)
		wantOut string
		wantErr string
		want    int
	}{
		{
			name: "remember-user",
			run: func(t *testing.T) (string, string, int) {
				st := openHistoryStore(t, raw)
				env, out, errb := b2RecordingEnv(t)
				env.Mem = memory.NewGuard(st, func(error) {})
				env.Profile = config.Profile{Name: "b2rec"}
				env.Cwd = t.TempDir()
				code := runRemember(context.Background(), env, []string{"a fact"})
				return out.String(), errb.String(), code
			},
			wantOut: "remembered\n",
		},
		{
			name: "remember-project",
			run: func(t *testing.T) (string, string, int) {
				st := openHistoryStore(t, raw)
				env, out, errb := b2RecordingEnv(t)
				env.Mem = memory.NewGuard(st, func(error) {})
				env.Profile = config.Profile{Name: "b2rec"}
				env.Cwd = t.TempDir()
				if err := os.Mkdir(filepath.Join(env.Cwd, ".git"), 0755); err != nil {
					t.Fatal(err)
				}
				code := runRemember(context.Background(), env, []string{"--project", "proj fact"})
				return out.String(), errb.String(), code
			},
			wantOut: "remembered\n",
		},
		{
			name: "forget-user",
			run: func(t *testing.T) (string, string, int) {
				st := openHistoryStore(t, raw)
				ctx := context.Background()
				env, out, errb := b2RecordingEnv(t)
				env.Mem = memory.NewGuard(st, func(error) {})
				env.Profile = config.Profile{Name: "b2rec"}
				env.Cwd = t.TempDir()
				id, err := st.AddUserFact(ctx, env.Profile.Name, "forget me", "explicit")
				if err != nil {
					t.Fatal(err)
				}
				code := runForget(ctx, env, []string{"user", strconv.FormatInt(id, 10)})
				return out.String(), errb.String(), code
			},
			wantOut: "forgotten\n",
		},
		{
			name: "forget-project",
			run: func(t *testing.T) (string, string, int) {
				st := openHistoryStore(t, raw)
				ctx := context.Background()
				env, out, errb := b2RecordingEnv(t)
				env.Mem = memory.NewGuard(st, func(error) {})
				env.Profile = config.Profile{Name: "b2rec"}
				cwd := t.TempDir()
				env.Cwd = cwd
				pid, err := st.UpsertProject(ctx, cwd, nil, nil)
				if err != nil {
					t.Fatal(err)
				}
				id, err := st.AddProjectFact(ctx, pid, "forget me", nil)
				if err != nil {
					t.Fatal(err)
				}
				code := runForget(ctx, env, []string{"project", strconv.FormatInt(id, 10)})
				return out.String(), errb.String(), code
			},
			wantOut: "forgotten\n",
		},
		{
			name: "prune",
			run: func(t *testing.T) (string, string, int) {
				st := openHistoryStore(t, raw)
				env, out, errb := b2RecordingEnv(t)
				env.Mem = memory.NewGuard(st, func(error) {})
				env.Profile = config.Profile{Name: "b2rec"}
				env.Cwd = t.TempDir()
				code := runPrune(context.Background(), env, nil)
				return out.String(), errb.String(), code
			},
			wantOut: "pruned\n",
		},
		{
			name: "index-status-fresh",
			run: func(t *testing.T) (string, string, int) {
				st := openHistoryStore(t, raw)
				ctx := context.Background()
				env, out, errb := b2RecordingEnv(t)
				env.Mem = memory.NewGuard(st, func(error) {})
				env.Profile = config.Profile{Name: "b2rec"}
				cwd := t.TempDir()
				env.Cwd = cwd
				pid, err := st.UpsertProject(ctx, cwd, nil, nil)
				if err != nil {
					t.Fatal(err)
				}
				env.ProjectID = &pid
				code := runIndex(ctx, env, []string{"status"})
				return out.String(), errb.String(), code
			},
			wantOut: "files          0\nchunks         0\nlast indexed   never\n",
		},
		{
			name: "index-clear-fresh",
			run: func(t *testing.T) (string, string, int) {
				st := openHistoryStore(t, raw)
				ctx := context.Background()
				env, out, errb := b2RecordingEnv(t)
				env.Mem = memory.NewGuard(st, func(error) {})
				env.Profile = config.Profile{Name: "b2rec"}
				cwd := t.TempDir()
				env.Cwd = cwd
				pid, err := st.UpsertProject(ctx, cwd, nil, nil)
				if err != nil {
					t.Fatal(err)
				}
				env.ProjectID = &pid
				code := runIndex(ctx, env, []string{"clear"})
				return out.String(), errb.String(), code
			},
			wantOut: "index cleared\n",
		},
		{
			name: "index-no-embed",
			run: func(t *testing.T) (string, string, int) {
				st := openHistoryStore(t, raw)
				ctx := context.Background()
				env, out, errb := b2RecordingEnv(t)
				env.Mem = memory.NewGuard(st, func(error) {})
				env.Profile = config.Profile{Name: "b2rec"}
				cwd := t.TempDir()
				env.Cwd = cwd
				pid, err := st.UpsertProject(ctx, cwd, nil, nil)
				if err != nil {
					t.Fatal(err)
				}
				env.ProjectID = &pid
				code := runIndex(ctx, env, nil)
				return out.String(), errb.String(), code
			},
			wantErr: "rag is not configured\n",
			want:    1,
		},
	}
	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			out, errs, code := c.run(t)
			checkB2Recording(t, c.name, out, errs, code, c.want, c.wantOut, c.wantErr)
		})
	}
}
