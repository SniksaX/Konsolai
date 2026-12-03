package store

// WEB-30 T1: every store write error is traced with table + operation + error
// class, through the one redaction function.

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/trace"
)

func TestW30StoreWriteErrorIsTraced(t *testing.T) {
	dir := t.TempDir()
	var buf bytes.Buffer
	logger, err := trace.Open(dir, &buf)
	if err != nil {
		t.Fatal(err)
	}
	trace.Install(logger)
	t.Cleanup(func() {
		logger.Close()
		trace.Install(nil)
	})
	s := openTest(t)
	ctx := context.Background()
	id, err := s.CreateSession(ctx, NewSession{Profile: "p", CWD: "/tmp/w30", Mode: "act", Title: "writes"})
	if err != nil {
		t.Fatal(err)
	}
	// Force a real write error without touching another test's schema.
	if _, err := s.pool.Exec(ctx, `DROP TABLE actions`); err != nil {
		t.Fatal(err)
	}
	err = s.RecordAction(ctx, ActionIn{SessionID: id, Seq: 1, Tool: "read_file", Args: []byte(`{}`), Kind: "read", Decision: "auto"})
	if err == nil {
		t.Fatal("RecordAction succeeded after the actions table was dropped")
	}
	out := buf.String()
	for _, want := range []string{" store write error ", "table=actions", "op=insert", "error_class="} {
		if !strings.Contains(out, want) {
			t.Fatalf("trace misses %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "password=") || strings.Contains(out, "Bearer ") {
		t.Fatalf("trace write error leaked a secret:\n%s", out)
	}
}
