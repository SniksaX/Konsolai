package session

import (
	"context"
	"errors"
	"testing"

	"github.com/SniksaX/Konsolai/internal/store"
)

// TestRegenerateContract runs the R2 regenerate reads and tail delete against
// both backends: the last user message and its file changes are reported, the
// delete keeps that user row and everything before it, and the not-found
// sentinels are the same.
func TestRegenerateContract(t *testing.T) {
	for _, f := range serviceFactories(t) {
		t.Run(f.name, func(t *testing.T) {
			ctx := context.Background()
			svc := f.open(t)
			id, err := svc.CreateSession(ctx, store.NewSession{Profile: "p", CWD: "/work/app", Mode: "answer", Model: "m", Title: "regen"})
			if err != nil {
				t.Fatalf("create session: %v", err)
			}
			add := func(role, content string) int {
				seq, err := svc.NextSeq(ctx, id)
				if err != nil {
					t.Fatalf("next seq: %v", err)
				}
				if err := svc.AppendMessage(ctx, id, seq, store.Message{Role: role, Content: content}); err != nil {
					t.Fatalf("append: %v", err)
				}
				return seq
			}
			add("user", "first question")
			add("assistant", "first answer")
			lastUserSeq := add("user", "second question")
			add("assistant", "second answer")
			fileSeq, err := svc.NextSeq(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			if err := svc.RecordFileChange(ctx, store.FileChangeIn{
				SessionID: id, Seq: fileSeq, Path: "notes.txt", AfterHash: "hash", Diff: "diff",
			}); err != nil {
				t.Fatalf("record file change: %v", err)
			}

			point, err := svc.RegeneratePoint(ctx, "p", id)
			if err != nil {
				t.Fatalf("regenerate point: %v", err)
			}
			if point.LastUserSeq != lastUserSeq || point.LastUserText != "second question" || point.FilesChanged != 1 {
				t.Fatalf("point %+v", point)
			}
			rows, err := svc.RegenerateFileChanges(ctx, "p", id)
			if err != nil || len(rows) != 1 || rows[0].Path != "notes.txt" {
				t.Fatalf("file changes %+v err=%v", rows, err)
			}

			counts, err := svc.DeleteRegenerateTail(ctx, "p", id)
			if err != nil {
				t.Fatalf("delete tail: %v", err)
			}
			if counts.Messages != 1 || counts.FileChanges != 1 {
				t.Fatalf("counts %+v, want one message and one file change", counts)
			}
			msgs, err := svc.LoadMessages(ctx, id)
			if err != nil || len(msgs) != 3 || msgs[2].Content != "second question" {
				t.Fatalf("kept messages %+v err=%v", msgs, err)
			}

			// A session with no user message and an unknown id map to the
			// documented sentinels.
			empty, err := svc.CreateSession(ctx, store.NewSession{Profile: "p", CWD: "/work/app", Mode: "answer", Model: "m", Title: "empty"})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := svc.RegeneratePoint(ctx, "p", empty); !errors.Is(err, ErrNoLastUserMessage) {
				t.Fatalf("empty session err %v, want ErrNoLastUserMessage", err)
			}
			if _, err := svc.RegeneratePoint(ctx, "p", "missing-session"); !errors.Is(err, ErrSessionNotFound) {
				t.Fatalf("unknown session err %v, want ErrSessionNotFound", err)
			}
			// Another profile cannot read or delete the session.
			if _, err := svc.RegeneratePoint(ctx, "other", id); !errors.Is(err, ErrSessionNotFound) {
				t.Fatalf("foreign profile err %v, want ErrSessionNotFound", err)
			}
		})
	}
}

// TestFolderMarkIsNotASensitiveFile: a folder's record holds no content, so
// its name does not block the undo.
func TestFolderMarkIsNotASensitiveFile(t *testing.T) {
	for _, f := range serviceFactories(t) {
		t.Run(f.name, func(t *testing.T) {
			ctx := context.Background()
			svc := f.open(t)
			id, err := svc.CreateSession(ctx, store.NewSession{Profile: "p", CWD: "/work/app", Mode: "act", Model: "m", Title: "folder"})
			if err != nil {
				t.Fatal(err)
			}
			if err := svc.AppendMessage(ctx, id, 1, store.Message{Role: "user", Content: "q"}); err != nil {
				t.Fatal(err)
			}
			for i, hash := range []string{"folder:v1:3:ab", "ab"} {
				if err := svc.RecordFileChange(ctx, store.FileChangeIn{SessionID: id, Seq: i + 2, Path: ".env", AfterHash: hash, Diff: "d"}); err != nil {
					t.Fatal(err)
				}
			}
			rows, err := svc.RegenerateFileChanges(ctx, "p", id)
			if err != nil || len(rows) != 2 {
				t.Fatalf("rows %+v %v", rows, err)
			}
			if rows[1].UndoBlocked != "" || rows[1].AfterHash != "folder:v1:3:ab" || rows[0].UndoBlocked != "sensitive file" {
				t.Errorf("folder: %+v\nfile: %+v", rows[1], rows[0])
			}
		})
	}
}

// TestMarkReverted: a change that was undone is in no list, and the others and
// the other sessions stay.
func TestMarkReverted(t *testing.T) {
	for _, f := range serviceFactories(t) {
		t.Run(f.name, func(t *testing.T) {
			ctx := context.Background()
			svc := f.open(t)
			var ids []string
			for _, title := range []string{"one", "two"} {
				id, err := svc.CreateSession(ctx, store.NewSession{Profile: "p", CWD: "/work/app", Mode: "act", Model: "m", Title: title})
				if err != nil {
					t.Fatal(err)
				}
				if err := svc.AppendMessage(ctx, id, 1, store.Message{Role: "user", Content: "q"}); err != nil {
					t.Fatal(err)
				}
				for i, path := range []string{"a.txt", "b.txt"} {
					if err := svc.RecordFileChange(ctx, store.FileChangeIn{SessionID: id, Seq: i + 2, Path: path, AfterHash: "h", Diff: "d"}); err != nil {
						t.Fatal(err)
					}
				}
				ids = append(ids, id)
			}
			rows, err := svc.ListFileChanges(ctx, ids[0])
			if err != nil || len(rows) != 2 {
				t.Fatalf("%+v %v", rows, err)
			}
			if err := svc.MarkReverted(ctx, rows[0].ID); err != nil {
				t.Fatal(err)
			}
			want := func(what string, rows []store.FileChangeRow, err error, n int) {
				t.Helper()
				if err != nil || len(rows) != n || rows[n-1].Path != "b.txt" {
					t.Errorf("%s: %+v %v", what, rows, err)
				}
			}
			rows, err = svc.ListFileChanges(ctx, ids[0])
			want("all", rows, err, 1)
			rows, _, err = svc.ListFileChangesPage(ctx, ids[0], 10)
			want("page", rows, err, 1)
			rows, err = svc.RegenerateFileChanges(ctx, "p", ids[0])
			want("regenerate", rows, err, 1)
			if point, err := svc.RegeneratePoint(ctx, "p", ids[0]); err != nil || point.FilesChanged != 1 {
				t.Errorf("point %+v %v", point, err)
			}
			rows, err = svc.ListFileChanges(ctx, ids[1])
			want("the other session", rows, err, 2)
			if err := svc.MarkReverted(ctx, 1<<40); err != nil {
				t.Errorf("an unknown row: %v", err)
			}
		})
	}
}
