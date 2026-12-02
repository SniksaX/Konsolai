package store

import (
	"context"
	"errors"
	"testing"
)

// TestRegenerateTail is the Postgres regenerate contract: the point reads the
// last user message and its still-applied file changes; the tail delete removes
// every child row after it and keeps the earlier transcript; the compact state
// is cleared only when its summary covered the deleted tail.
func TestRegenerateTail(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()

	seed := func(title string) (string, int) {
		t.Helper()
		id, err := s.CreateSession(ctx, NewSession{Profile: "p", CWD: "/work/app", Mode: "answer", Model: "m", Title: title})
		if err != nil {
			t.Fatalf("create session: %v", err)
		}
		add := func(role, content string) int {
			seq, err := s.NextSeq(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			if err := s.AppendMessage(ctx, id, seq, Message{Role: role, Content: content}); err != nil {
				t.Fatal(err)
			}
			return seq
		}
		add("user", "first question")
		add("assistant", "first answer")
		lastSeq := add("user", "second question")
		after := add("assistant", "second answer")
		if after <= lastSeq {
			t.Fatalf("tail seq %d", after)
		}
		return id, lastSeq
	}

	id, lastSeq := seed("tail")
	changeSeq, err := s.NextSeq(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RecordAction(ctx, ActionIn{SessionID: id, Seq: changeSeq, Tool: "write_file", Args: []byte(`{"path":"notes.txt"}`), Kind: "write", Decision: "approved"}); err != nil {
		t.Fatal(err)
	}
	fileSeq, err := s.NextSeq(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RecordFileChange(ctx, FileChangeIn{SessionID: id, Seq: fileSeq, Path: "notes.txt", AfterHash: "hash", Diff: "diff"}); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordTurnStat(ctx, TurnStat{SessionID: id, Intent: "answer", Model: "m", Endpoint: "e", PromptTokens: 1}); err != nil {
		t.Fatal(err)
	}

	point, err := s.RegeneratePoint(ctx, "p", id)
	if err != nil {
		t.Fatalf("regenerate point: %v", err)
	}
	if point.LastUserSeq != lastSeq || point.LastUserText != "second question" || point.FilesChanged != 1 {
		t.Fatalf("point %+v, want seq %d and one file", point, lastSeq)
	}
	rows, err := s.RegenerateFileChanges(ctx, "p", id)
	if err != nil || len(rows) != 1 || rows[0].Path != "notes.txt" {
		t.Fatalf("file changes %+v err=%v", rows, err)
	}

	counts, err := s.DeleteRegenerateTail(ctx, "p", id)
	if err != nil {
		t.Fatalf("delete tail: %v", err)
	}
	if counts.Messages != 1 || counts.Actions != 1 || counts.FileChanges != 1 || counts.TurnStats != 1 {
		t.Fatalf("counts %+v, want 1/1/1/1", counts)
	}
	msgs, err := s.LoadMessages(ctx, id)
	if err != nil || len(msgs) != 3 || msgs[2].Content != "second question" {
		t.Fatalf("kept messages %+v err=%v", msgs, err)
	}
	var stats int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM turn_stats WHERE session_id = $1::uuid`, id).Scan(&stats); err != nil || stats != 0 {
		t.Fatalf("turn stats left %d err=%v", stats, err)
	}
	if acts, err := s.ListActions(ctx, id); err != nil || len(acts) != 0 {
		t.Fatalf("actions left %+v err=%v", acts, err)
	}
	if changes, err := s.ListFileChanges(ctx, id); err != nil || len(changes) != 0 {
		t.Fatalf("file changes left %+v err=%v", changes, err)
	}

	// A session with no user message cannot be regenerated; an unknown id is a
	// history not-found.
	empty := seedNoUser(t, ctx, s, "empty")
	if _, err := s.RegeneratePoint(ctx, "p", empty); !errors.Is(err, ErrNoLastUserMessage) {
		t.Fatalf("empty session err %v, want ErrNoLastUserMessage", err)
	}
	if _, err := s.RegeneratePoint(ctx, "p", "00000000-0000-0000-0000-000000000000"); !errors.Is(err, ErrSessionNotFound) {
		t.Fatalf("unknown session err %v, want ErrSessionNotFound", err)
	}
}

func seedNoUser(t *testing.T, ctx context.Context, s *Store, title string) string {
	t.Helper()
	id, err := s.CreateSession(ctx, NewSession{Profile: "p", CWD: "/work/app", Mode: "answer", Model: "m", Title: title})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// TestRegenerateTailCompactState pins the summary rule: a summary over deleted
// messages is cleared with its bound, a summary over kept messages survives.
func TestRegenerateTailCompactState(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	newSession := func(t *testing.T) (string, int) {
		t.Helper()
		id, err := s.CreateSession(ctx, NewSession{Profile: "p", CWD: "/work/app", Mode: "answer", Model: "m", Title: "compact"})
		if err != nil {
			t.Fatal(err)
		}
		add := func(role, content string) int {
			seq, err := s.NextSeq(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			if err := s.AppendMessage(ctx, id, seq, Message{Role: role, Content: content}); err != nil {
				t.Fatal(err)
			}
			return seq
		}
		add("user", "first")
		add("assistant", "answer")
		last := add("user", "second")
		seq, err := s.NextSeq(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.AppendMessage(ctx, id, seq, Message{Role: "assistant", Content: "tail"}); err != nil {
			t.Fatal(err)
		}
		return id, last
	}

	t.Run("summary over the deleted tail is cleared", func(t *testing.T) {
		id, last := newSession(t)
		if err := s.SetCompact(ctx, id, last+1, "summary over the deleted assistant row"); err != nil {
			t.Fatal(err)
		}
		if _, err := s.DeleteRegenerateTail(ctx, "p", id); err != nil {
			t.Fatal(err)
		}
		sess, err := s.SessionByID(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if sess.CompactedUpto != nil || sess.CompactSummary != "" {
			t.Fatalf("compact state %v %q, want cleared", sess.CompactedUpto, sess.CompactSummary)
		}
	})

	t.Run("summary over kept messages survives", func(t *testing.T) {
		id, last := newSession(t)
		if err := s.SetCompact(ctx, id, last-1, "summary over the kept turn"); err != nil {
			t.Fatal(err)
		}
		if _, err := s.DeleteRegenerateTail(ctx, "p", id); err != nil {
			t.Fatal(err)
		}
		sess, err := s.SessionByID(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if sess.CompactedUpto == nil || *sess.CompactedUpto != last-1 || sess.CompactSummary != "summary over the kept turn" {
			t.Fatalf("compact state %v %q, want kept", sess.CompactedUpto, sess.CompactSummary)
		}
	})
}
