package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/SniksaX/Konsolai/internal/session"
)

type failingPruner struct {
	session.Service
	days int
}

func (f *failingPruner) PruneIfDue(_ context.Context, days int) error {
	f.days = days
	return errors.New("canceling statement due to statement timeout")
}

func TestPruneFailureIsOnlyReported(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	var out bytes.Buffer
	f := &failingPruner{}
	pruneHistory(context.Background(), f, 90, &out)
	if f.days != 90 || !strings.Contains(out.String(), "old history was not cleaned up") {
		t.Fatalf("days %d output %q", f.days, out.String())
	}
}

// The listen port is taken, so the command returns after its startup work and
// never prints a page address.
func TestWebCommandPrunesAtStartup(t *testing.T) {
	raw := os.Getenv("KONSOLAI_TEST_DATABASE_URL")
	if raw == "" {
		t.Skip("KONSOLAI_TEST_DATABASE_URL not set")
	}
	var tok [6]byte
	if _, err := rand.Read(tok[:]); err != nil {
		t.Fatal(err)
	}
	schema := "ktp_" + hex.EncodeToString(tok[:])
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, raw)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = admin.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE") }()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", schema+",public")
	u.RawQuery = q.Encode()

	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, ".state"))
	t.Chdir(home)
	t.Setenv("KONSOLAI_DATABASE_URL", u.String())
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	port := strconv.Itoa(busy.Addr().(*net.TCPAddr).Port)
	if code := runWebCommand([]string{"--no-open", "--port", port}); code != 1 {
		t.Fatalf("exit %d, want 1 on a taken port", code)
	}
	var n int
	if err := admin.QueryRow(ctx, "SELECT count(*) FROM "+schema+".meta WHERE key = 'last_prune'").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatal("konsolai web did not prune at startup")
	}
}
