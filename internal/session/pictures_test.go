package session

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/SniksaX/Konsolai/internal/pictures"
	"github.com/SniksaX/Konsolai/internal/store"
)

// A message keeps what describes its pictures, and the files go away with the
// session in every way a session is deleted.
func TestPicturesOfAMessage(t *testing.T) {
	shot := pictures.Info{Hash: "aa11aa11aa11aa11aa11aa11aa11aa11aa11aa11aa11aa11aa11aa11aa11aa11", Type: "image/png", Name: "shot.png", Width: 4, Height: 3}
	for _, f := range serviceFactories(t) {
		t.Run(f.name, func(t *testing.T) {
			t.Setenv("XDG_STATE_HOME", t.TempDir())
			svc := f.open(t)
			ctx := context.Background()
			add := func(cwd string) string {
				id, err := svc.CreateSession(ctx, store.NewSession{Profile: "p", CWD: cwd, Mode: "answer", Title: "t"})
				if err != nil {
					t.Fatal(err)
				}
				if err := pictures.Save(id, shot, []byte("bytes")); err != nil {
					t.Fatal(err)
				}
				return id
			}
			there := func(id string) bool { _, err := pictures.Read(id, shot.Hash); return err == nil }
			first, second, third := add("/one"), add("/one"), add("/two")

			for i, m := range []store.Message{{Role: "user", Content: "look", Attachments: []pictures.Info{shot}}, {Role: "assistant", Content: "a"}} {
				if err := svc.AppendMessage(ctx, first, i+1, m); err != nil {
					t.Fatal(err)
				}
			}
			all, err := svc.LoadMessages(ctx, first)
			if err != nil || len(all) != 2 || !reflect.DeepEqual(all[0].Attachments, []pictures.Info{shot}) || all[1].Attachments != nil {
				t.Fatalf("messages %+v %v", all, err)
			}
			if page, _, err := svc.LoadMessagesPage(ctx, first, 5, 0); err != nil || !reflect.DeepEqual(page, all) {
				t.Fatalf("page %+v %v", page, err)
			}
			hm := svc.(interface {
				RegeneratePoint(context.Context, string, string) (RegeneratePoint, error)
				DeleteSession(context.Context, string, string) (HistoryCounts, error)
				ClearSessions(context.Context, string, string, bool, bool) (HistoryCounts, error)
			})
			if point, err := hm.RegeneratePoint(ctx, "p", first); err != nil || !reflect.DeepEqual(point.LastUserAttachments, []pictures.Info{shot}) {
				t.Fatalf("regenerate %+v %v", point, err)
			}

			if _, err := hm.DeleteSession(ctx, "other", first); err == nil || !there(first) {
				t.Fatal("another profile deleted it")
			}
			if _, err := hm.DeleteSession(ctx, "p", first); err != nil || there(first) || !there(second) {
				t.Fatalf("delete one: %v", err)
			}
			if _, err := hm.ClearSessions(ctx, "p", "/one", false, false); err != nil || there(second) || !there(third) {
				t.Fatalf("clear a folder: %v", err)
			}
			if _, err := hm.ClearSessions(ctx, "p", "", true, false); err != nil || there(third) {
				t.Fatalf("clear all: %v", err)
			}
			if left, _ := filepath.Glob(filepath.Join(os.Getenv("XDG_STATE_HOME"), "konsolai", "pictures", "*")); len(left) != 0 {
				t.Errorf("left %v", left)
			}
		})
	}
}
