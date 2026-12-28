package main

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/jackc/pgx/v5"
)

// Ctrl+C in the built program while a turn runs. It waits until the turn has
// stored its end, but not for ever, and a second Ctrl+C ends at once. What was
// stored before is still there.
func TestBuiltWebQuitsDuringATurn(t *testing.T) {
	raw := os.Getenv("KONSOLAI_TEST_DATABASE_URL")
	if raw == "" {
		t.Skip("KONSOLAI_TEST_DATABASE_URL not set")
	}
	for _, tc := range []struct {
		name string
		// blocked: the database does not answer the turn any more.
		blocked, twice bool
		exit           int
		says           string
	}{
		{name: "once"},
		{name: "blocked", blocked: true, says: "a running turn did not end in time"},
		{name: "blocked, twice", blocked: true, twice: true, exit: 130},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithTimeout(context.Background(), scaledTestWait(60*time.Second))
			defer cancel()
			db, err := pgx.Connect(ctx, raw)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close(context.Background())
			schema := "quit_" + strconv.FormatInt(time.Now().UnixNano(), 36)
			if _, err := db.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
				t.Fatal(err)
			}
			defer func() { _, _ = db.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE") }()
			st, err := store.OpenWith(ctx, raw, store.OpenOptions{SearchPath: schema})
			if err != nil {
				t.Fatal(err)
			}
			st.Close()
			address, err := url.Parse(raw)
			if err != nil {
				t.Fatal("bad test address")
			}
			q := address.Query()
			q.Set("search_path", schema+",public")
			address.RawQuery = q.Encode()

			// The first answer is complete, the second never ends.
			asked := make(chan bool, 9)
			model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, "/models") {
					fmt.Fprint(w, `{"data":[{"id":"test","max_model_len":32768}]}`)
					return
				}
				body := new(bytes.Buffer)
				_, _ = body.ReadFrom(r.Body)
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprint(w, `data: {"choices":[{"index":0,"delta":{"content":"a part of the answer"}}]}`+"\n\n")
				if !strings.Contains(body.String(), "the second question") {
					fmt.Fprint(w, `data: {"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`+"\n\ndata: [DONE]\n\n")
					return
				}
				w.(http.Flusher).Flush()
				asked <- true
				<-r.Context().Done()
			}))
			defer model.Close()
			xdg := t.TempDir()
			if err := os.MkdirAll(filepath.Join(xdg, "konsolai"), 0o700); err != nil {
				t.Fatal(err)
			}
			cfg := "defaults:\n  models:\n    big: {endpoint: \"" + model.URL + "/v1\", model: test}\n  roles: {main: big}\n  rag: {enabled: false}\n  store: {query_timeout_ms: 60000}\n"
			if err := os.WriteFile(filepath.Join(xdg, "konsolai", "config.yaml"), []byte(cfg), 0o600); err != nil {
				t.Fatal(err)
			}
			errs := new(bytes.Buffer)
			w := startBuiltWebTo(t, errs, xdg, t.TempDir(), "KONSOLAI_DATABASE_URL="+address.String())
			first, session := w.startTurn("", "answer", "the first question")
			w.finish(first)
			w.startTurn(session, "answer", "the second question")
			select {
			case <-asked:
			case <-ctx.Done():
				t.Fatal("the model was not asked")
			}
			unblock := func() {}
			if tc.blocked {
				tx, err := db.Begin(ctx)
				if err != nil {
					t.Fatal(err)
				}
				unblock = func() { _ = tx.Rollback(context.Background()) }
				defer unblock()
				if _, err := tx.Exec(ctx, fmt.Sprintf("LOCK TABLE %[1]s.sessions, %[1]s.messages, %[1]s.actions, %[1]s.llm_calls", schema)); err != nil {
					t.Fatal(err)
				}
			}
			ended := make(chan struct{})
			go func() {
				defer close(ended)
				_ = w.cmd.Wait()
			}()
			from := time.Now()
			_ = w.cmd.Process.Signal(os.Interrupt)
			if tc.twice {
				select {
				case <-ended:
					t.Fatal("it did not wait for the turn")
				case <-time.After(500 * time.Millisecond):
				}
				from = time.Now()
				_ = w.cmd.Process.Signal(os.Interrupt)
			}
			<-ended
			took := time.Since(from)
			unblock()
			if got := w.cmd.ProcessState.ExitCode(); got != tc.exit || strings.Contains(errs.String(), "panic") || !strings.Contains(errs.String(), tc.says) {
				t.Errorf("exit %d\n%s", got, errs)
			}
			if tc.twice && took > scaledTestWait(2*time.Second) || took > scaledTestWait(10*time.Second) {
				t.Errorf("it took %s", took)
			}
			var status, said string
			if err := db.QueryRow(ctx, fmt.Sprintf(`SELECT status, (SELECT string_agg(role || ' ' || content, '|' ORDER BY seq) FROM %[1]s.messages WHERE session_id = s.id) FROM %[1]s.sessions s WHERE id = $1::uuid`, schema), session).Scan(&status, &said); err != nil {
				t.Fatal(err)
			}
			if !tc.blocked && status != "aborted" || !strings.HasPrefix(said, "user the first question|assistant a part of the answer|user the second question") {
				t.Errorf("stored: %s, %s", status, said)
			}
		})
	}
}
