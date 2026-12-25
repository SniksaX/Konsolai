package session

import (
	"context"
	"testing"

	"github.com/SniksaX/Konsolai/internal/store"
)

// The choice of the user is stored with the session on both backends, the
// newest one counts, and another session does not have it.
func TestChoiceContract(t *testing.T) {
	for _, f := range serviceFactories(t) {
		t.Run(f.name, func(t *testing.T) {
			svc, ctx := f.open(t), context.Background()
			var ids [2]string
			for i := range ids {
				id, err := svc.CreateSession(ctx, store.NewSession{Profile: "p", CWD: "/work/app", Mode: "answer", Title: "t"})
				if err != nil {
					t.Fatal(err)
				}
				ids[i] = id
			}
			if c, err := LoadChoice(ctx, svc, ids[0]); err != nil || c != (Choice{}) {
				t.Fatalf("a new session has %+v, %v", c, err)
			}
			want := Choice{Model: "local-qwen", SubAgents: "off"}
			for _, c := range []Choice{{Model: "big"}, want} {
				if err := SaveChoice(ctx, svc, ids[0], c); err != nil {
					t.Fatal(err)
				}
			}
			if c, err := LoadChoice(ctx, svc, ids[0]); err != nil || c != want {
				t.Fatalf("loaded %+v, %v", c, err)
			}
			if c, err := LoadChoice(ctx, svc, ids[1]); err != nil || c != (Choice{}) {
				t.Fatalf("the other session has %+v, %v", c, err)
			}
			rows, err := svc.ListActions(ctx, ids[0])
			if err != nil {
				t.Fatal(err)
			}
			if shown := store.WithoutFlow(rows); len(shown) != 0 {
				t.Errorf("a view shows the choice: %+v", shown)
			}
		})
	}
}
