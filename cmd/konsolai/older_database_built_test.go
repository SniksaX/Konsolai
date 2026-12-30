package main

import (
	"context"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/creack/pty"
	"github.com/jackc/pgx/v5"

	"github.com/SniksaX/Konsolai/internal/store"
)

// olderDatabase is a database as v1.0 leaves it, with one session, and the
// address of it. The way back of docs/projects.md makes it.
func olderDatabase(t *testing.T, ctx context.Context, db *pgx.Conn, raw, name string) string {
	t.Helper()
	schema := "older_" + name + strconv.FormatInt(time.Now().UnixNano(), 36)
	if _, err := db.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = db.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE") })
	st, err := store.OpenWith(ctx, raw, store.OpenOptions{SearchPath: schema})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.CreateSession(ctx, store.NewSession{Profile: "default", CWD: "/work/shop", Mode: "code", Title: "An old session"}); err != nil {
		t.Fatal(err)
	}
	docs, err := os.ReadFile("../../docs/projects.md")
	if err != nil {
		t.Fatal(err)
	}
	_, back, _ := strings.Cut(string(docs), "To take all of the projects out")
	_, back, _ = strings.Cut(back, "```sql\n")
	back, _, ok := strings.Cut(back, "```")
	if !ok || !strings.Contains(back, "WHERE version IN (25, ") {
		t.Fatal("docs/projects.md has no way back")
	}
	if _, err := db.Exec(ctx, "SET search_path TO "+schema+", public"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, back); err != nil {
		t.Fatal(err)
	}
	address, err := url.Parse(raw)
	if err != nil {
		t.Fatal("bad test address")
	}
	q := address.Query()
	q.Set("search_path", schema+",public")
	address.RawQuery = q.Encode()
	return address.String()
}

// The built program updates a database that v1.0 used at the first start, says so
// in one line, and finds the session: the web page, one command and the terminal,
// which clears its screen first. The second start says nothing.
func TestBuiltUpdatesAnOlderDatabase(t *testing.T) {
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
	t.Cleanup(func() { _ = db.Close(context.Background()) })
	last, err := store.LatestVersion()
	if err != nil {
		t.Fatal(err)
	}
	line := "The database was updated for this version of Konsolai (schema 24 to " + strconv.Itoa(last) + ")."
	program := func(address string, args ...string) *exec.Cmd {
		xdg := t.TempDir()
		if err := os.MkdirAll(filepath.Join(xdg, "konsolai"), 0o700); err != nil {
			t.Fatal(err)
		}
		// Nothing answers there, and no turn runs.
		cfg := "defaults:\n  models:\n    big: {endpoint: \"http://127.0.0.1:9/v1\", model: test}\n  roles: {main: big}\n  rag: {enabled: false}\n"
		if err := os.WriteFile(filepath.Join(xdg, "konsolai", "config.yaml"), []byte(cfg), 0o600); err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(ctx, e2eKonsolai(t), args...)
		cmd.Dir = t.TempDir()
		cmd.Env = append(e2eChildEnv(t, xdg), "KONSOLAI_DATABASE_URL="+address)
		return cmd
	}
	// until runs a program in a terminal until it printed the text, then ends it.
	until := func(cmd *exec.Cmd, want, keys string) string {
		t.Helper()
		pt, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: 40, Cols: 100})
		if err != nil {
			t.Fatal(err)
		}
		s := &e2eSess{t: t, cmd: cmd, ptmx: pt, rows: 40, cols: 100}
		done := make(chan struct{})
		go func() {
			defer close(done)
			buf := make([]byte, 4096)
			for {
				n, err := pt.Read(buf)
				s.mu.Lock()
				s.buf.Write(buf[:n])
				s.mu.Unlock()
				if err != nil {
					return
				}
			}
		}()
		for !strings.Contains(s.plain(), want) {
			if ctx.Err() != nil {
				t.Fatalf("no %q", want) // the screen of the page has its token
			}
			time.Sleep(10 * time.Millisecond)
		}
		time.Sleep(200 * time.Millisecond)
		shown := s.screen().dump()
		if keys == "" {
			_ = cmd.Process.Signal(os.Interrupt)
		} else {
			_, _ = pt.WriteString(keys)
		}
		<-done
		_ = cmd.Wait()
		_ = pt.Close()
		return shown
	}

	web := olderDatabase(t, ctx, db, raw, "web")
	for start, want := range []int{1, 0} {
		if out := until(program(web, "web", "--no-open"), "#token=", ""); strings.Count(strings.Join(strings.Fields(out), " "), line) != want {
			t.Errorf("start %d of the page does not say %d times that it updated the database", start+1, want)
		}
	}
	command := olderDatabase(t, ctx, db, raw, "command")
	for start, want := range []int{1, 0} {
		out, err := program(command, "/history").CombinedOutput()
		if err != nil || strings.Count(string(out), line) != want || !strings.Contains(string(out), "An old session") {
			t.Errorf("start %d of a command: %v\n%s", start+1, err, out)
		}
	}
	terminal := olderDatabase(t, ctx, db, raw, "terminal")
	for start, want := range []int{1, 0} {
		if out := until(program(terminal), "ask anything", "/exit\r"); strings.Count(out, line) != want {
			t.Errorf("start %d of the terminal:\n%s", start+1, out)
		}
	}
	var sessions int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM sessions WHERE title = 'An old session'`).Scan(&sessions); err != nil || sessions != 1 {
		t.Errorf("%d sessions %v", sessions, err)
	}
}
