package store

import (
	"context"
	"fmt"
	"testing"
)

// seedPagingRows creates one session with n messages, n actions and n file
// changes so the page boundaries can be asserted.
func seedPagingRows(t *testing.T, s *Store, n int) string {
	t.Helper()
	ctx := context.Background()
	id, err := s.CreateSession(ctx, NewSession{Profile: "p", CWD: "/work/app", Mode: "answer", Model: "m", Title: "paging"})
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= n; i++ {
		seq, err := s.NextSeq(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.AppendMessage(ctx, id, seq, Message{Role: "user", Content: fmt.Sprintf("m%d", i)}); err != nil {
			t.Fatal(err)
		}
		if err := s.RecordAction(ctx, ActionIn{SessionID: id, Seq: i, Tool: "read_file", Kind: "readonly", Decision: "auto"}); err != nil {
			t.Fatal(err)
		}
		if err := s.RecordFileChange(ctx, FileChangeIn{SessionID: id, Seq: i, Path: fmt.Sprintf("f%d.txt", i), Diff: "diff"}); err != nil {
			t.Fatal(err)
		}
	}
	return id
}

// TestLoadMessagesPage covers the database-side message page: newest first
// selection, oldest→newest page order, exclusive beforeSeq cursor, hasMore.
func TestLoadMessagesPage(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	id := seedPagingRows(t, s, 25)

	page, more, err := s.LoadMessagesPage(ctx, id, 10, 0)
	if err != nil || !more || len(page) != 10 {
		t.Fatalf("first page len=%d more=%v err=%v", len(page), more, err)
	}
	if page[0].Seq != 16 || page[len(page)-1].Seq != 25 {
		t.Fatalf("first page seqs %d..%d, want 16..25 oldest→newest", page[0].Seq, page[len(page)-1].Seq)
	}
	page, more, err = s.LoadMessagesPage(ctx, id, 10, 16)
	if err != nil || !more || len(page) != 10 || page[0].Seq != 6 || page[len(page)-1].Seq != 15 {
		t.Fatalf("second page %v more=%v err=%v", seqsOf(page), more, err)
	}
	page, more, err = s.LoadMessagesPage(ctx, id, 10, 6)
	if err != nil || more || len(page) != 5 || page[0].Seq != 1 || page[len(page)-1].Seq != 5 {
		t.Fatalf("last page %v more=%v err=%v", seqsOf(page), more, err)
	}
	// A cursor past the first message yields an empty last page, no error.
	page, more, err = s.LoadMessagesPage(ctx, id, 10, 1)
	if err != nil || more || len(page) != 0 {
		t.Fatalf("empty page %v more=%v err=%v", seqsOf(page), more, err)
	}
}

func seqsOf(msgs []Message) []int {
	out := make([]int, len(msgs))
	for i, m := range msgs {
		out[i] = m.Seq
	}
	return out
}

// TestListPagesTail covers the newest-page loaders for actions and file
// changes: bounded, oldest→newest inside the page, hasMore when older remain.
func TestListPagesTail(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	id := seedPagingRows(t, s, 25)

	acts, more, err := s.ListActionsPage(ctx, id, 10)
	if err != nil || !more || len(acts) != 10 || acts[0].Seq != 16 || acts[9].Seq != 25 {
		t.Fatalf("actions len=%d more=%v err=%v", len(acts), more, err)
	}
	changes, more, err := s.ListFileChangesPage(ctx, id, 10)
	if err != nil || !more || len(changes) != 10 || changes[0].Seq != 16 || changes[9].Seq != 25 {
		t.Fatalf("changes len=%d more=%v err=%v", len(changes), more, err)
	}
	all, more, err := s.ListActionsPage(ctx, id, 100)
	if err != nil || more || len(all) != 25 || all[0].Seq != 1 || all[24].Seq != 25 {
		t.Fatalf("all actions len=%d more=%v err=%v", len(all), more, err)
	}
	if _, _, err := s.LoadMessagesPage(ctx, id, 0, 0); err == nil {
		t.Fatal("zero limit accepted")
	}
	if _, _, err := s.ListActionsPage(ctx, id, 0); err == nil {
		t.Fatal("zero actions limit accepted")
	}
	if _, _, err := s.ListFileChangesPage(ctx, id, 0); err == nil {
		t.Fatal("zero changes limit accepted")
	}
}
