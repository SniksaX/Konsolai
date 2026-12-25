package store

import (
	"context"
	"testing"

	"github.com/SniksaX/Konsolai/internal/pictures"
)

// Migration 0023 adds one nullable column, and a message from before has no
// pictures.
func TestMigration0023MessageAttachments(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	s := openSchema(t)
	applySchemaUpTo(t, s, 22)
	ctx := context.Background()
	id, err := s.CreateSession(ctx, NewSession{Profile: "p", CWD: "/work/app", Mode: "act", Title: "old"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(ctx, `INSERT INTO messages (session_id, seq, role, content, token_estimate) VALUES ($1::uuid, 1, 'user', 'hello', 1)`, id); err != nil {
		t.Fatal(err)
	}
	if err := s.migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if typ, null, def := columnInfo(t, s, "messages", "attachments"); typ != "jsonb" || null != "YES" || def != nil {
		t.Fatalf("%s nullable=%s default=%v", typ, null, def)
	}
	if msgs, err := s.LoadMessages(ctx, id); err != nil || len(msgs) != 1 || msgs[0].Attachments != nil {
		t.Fatalf("%+v %v", msgs, err)
	}

	// The retention deletes the files too.
	shot := pictures.Info{Hash: sha256Hex([]byte("bytes"))}
	if err := pictures.Save(id, shot, []byte("bytes")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(ctx, `UPDATE sessions SET last_activity_at = now() - interval '200 days'`); err != nil {
		t.Fatal(err)
	}
	if err := s.PruneIfDue(ctx, 90); err != nil {
		t.Fatal(err)
	}
	if _, err := pictures.Read(id, shot.Hash); err == nil {
		t.Error("the picture of a pruned session is still there")
	}
}
