package main

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// The built program does not touch a database that v1.0 uses: the page does not
// start, and the terminal goes on without it.
func TestBuiltRefusesAnOlderDatabase(t *testing.T) {
	raw := os.Getenv("KONSOLAI_TEST_DATABASE_URL")
	if raw == "" {
		t.Skip("KONSOLAI_TEST_DATABASE_URL not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), scaledTestWait(60*time.Second))
	defer cancel()
	db, err := pgx.Connect(ctx, raw)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(context.Background())
	schema := "older_" + strconv.FormatInt(time.Now().UnixNano(), 36)
	defer func() { _, _ = db.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE") }()
	for _, q := range []string{"CREATE SCHEMA " + schema, "CREATE TABLE " + schema + ".schema_migrations (version int PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now())",
		"INSERT INTO " + schema + ".schema_migrations (version) SELECT generate_series(1, 24)"} {
		if _, err := db.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	address, err := url.Parse(raw)
	if err != nil {
		t.Fatal("bad test address")
	}
	q := address.Query()
	q.Set("search_path", schema)
	address.RawQuery = q.Encode()

	run := func(args ...string) (string, int) {
		cmd := exec.CommandContext(ctx, e2eKonsolai(t), args...)
		cmd.Dir = t.TempDir()
		cmd.Env = append(e2eChildEnv(t, t.TempDir()), "KONSOLAI_DATABASE_URL="+address.String(), "KONSOLAI_DATABASE_UPGRADE=")
		out, _ := cmd.CombinedOutput()
		return string(out), cmd.ProcessState.ExitCode()
	}
	if out, code := run("web", "--no-open"); code != 1 || !strings.Contains(out, "belongs to an older Konsolai (schema 24)") || !strings.Contains(out, "KONSOLAI_DATABASE_UPGRADE=true") {
		t.Errorf("web: exit %d", code)
	}
	if out, code := run("/history"); code != 0 || !strings.Contains(out, "belongs to an older Konsolai") {
		t.Errorf("terminal: exit %d", code)
	}
	var tables, last int
	if err := db.QueryRow(ctx, fmt.Sprintf(`SELECT (SELECT count(*) FROM information_schema.tables WHERE table_schema = '%s'), (SELECT max(version) FROM %s.schema_migrations)`, schema, schema)).Scan(&tables, &last); err != nil {
		t.Fatal(err)
	}
	if tables != 1 || last != 24 {
		t.Errorf("the database changed: %d tables, version %d", tables, last)
	}
}
