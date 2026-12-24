package commands

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/store"
)

// TestDoctorSchemaAdvice: a database that is newer than the program needs a
// newer program. No migration of this version can help there.
func TestDoctorSchemaAdvice(t *testing.T) {
	raw := os.Getenv("KONSOLAI_TEST_DATABASE_URL")
	if raw == "" {
		t.Skip("KONSOLAI_TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	st := openHistoryStore(t, raw)
	schema, err := st.CurrentSchema(ctx)
	if err != nil {
		t.Fatal(err)
	}
	admin, err := pgxpool.New(ctx, raw)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	latest, err := store.LatestVersion()
	if err != nil {
		t.Fatal(err)
	}
	env, _, _ := testEnv(t)
	env.Mem = memory.NewGuard(st, nil)
	env.Profile.Database.URL = "set"
	for _, c := range []struct {
		change string
		args   []any
		mark   string
		want   string
	}{
		{"SELECT 1", nil, "✓", ""},
		{"INSERT INTO " + schema + ".schema_migrations (version) VALUES ($1)", []any{latest + 1}, "✗", "update konsolai"},
		{"DELETE FROM " + schema + ".schema_migrations WHERE version >= $1", []any{latest}, "✗", "reopen konsolai so migrations run"},
	} {
		if _, err := admin.Exec(ctx, c.change, c.args...); err != nil {
			t.Fatal(err)
		}
		got := checkDatabase(ctx, env)
		if got.mark != c.mark || got.fix != c.want {
			t.Errorf("%s: %+v, want fix %q", c.change, got, c.want)
		}
		if newer := c.want == "update konsolai"; newer != strings.Contains(got.detail, "this konsolai is too old") {
			t.Errorf("detail %q", got.detail)
		}
	}
}
