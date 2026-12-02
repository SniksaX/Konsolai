package session

import (
	"context"
	"errors"
	"testing"

	"github.com/SniksaX/Konsolai/internal/store"
)

// TestSessionApprovalModeContract runs the R3 approval-mode contract against
// both backends: a new session defaults to ask, the read paths (SessionByID and
// the listed rows) carry the stored mode, a mode write changes no other column,
// and invalid/unknown writes are refused without touching the row.
func TestSessionApprovalModeContract(t *testing.T) {
	for _, f := range serviceFactories(t) {
		t.Run(f.name, func(t *testing.T) {
			ctx := context.Background()
			svc := f.open(t)
			id, err := svc.CreateSession(ctx, store.NewSession{
				Profile: "p", CWD: "/work/app", Mode: "answer", Model: "m", Title: "mode",
			})
			if err != nil {
				t.Fatalf("create session: %v", err)
			}

			sess, err := svc.SessionByID(ctx, id)
			if err != nil {
				t.Fatalf("session by id: %v", err)
			}
			if sess.ApprovalMode != ApprovalModeAsk {
				t.Fatalf("new session approval_mode %q, want %q", sess.ApprovalMode, ApprovalModeAsk)
			}

			listedMode := func() string {
				rows, err := svc.NumberedSessions(ctx, "p", nil, "/work/app", 10, false)
				if err != nil {
					t.Fatalf("numbered sessions: %v", err)
				}
				for _, row := range rows {
					if row.ID == id {
						return row.ApprovalMode
					}
				}
				t.Fatalf("session %s missing from the listed rows", id)
				return ""
			}
			if got := listedMode(); got != ApprovalModeAsk {
				t.Fatalf("listed approval_mode %q, want %q", got, ApprovalModeAsk)
			}

			if err := svc.SetSessionApprovalMode(ctx, id, ApprovalModeAllSafe); err != nil {
				t.Fatalf("set all_safe: %v", err)
			}
			if sess, _ := svc.SessionByID(ctx, id); sess.ApprovalMode != ApprovalModeAllSafe {
				t.Fatalf("stored approval_mode %q, want %q", sess.ApprovalMode, ApprovalModeAllSafe)
			}
			if got := listedMode(); got != ApprovalModeAllSafe {
				t.Fatalf("listed approval_mode %q, want %q", got, ApprovalModeAllSafe)
			}

			// A rename changes only the title: the stored mode survives.
			stored, err := svc.RenameSession(ctx, "p", id, "renamed")
			if err != nil || stored != "renamed" {
				t.Fatalf("rename %q err=%v", stored, err)
			}
			sess, err = svc.SessionByID(ctx, id)
			if err != nil || sess.Title != "renamed" || sess.ApprovalMode != ApprovalModeAllSafe {
				t.Fatalf("after rename %+v err=%v", sess, err)
			}

			// Set it back through the same write path.
			if err := svc.SetSessionApprovalMode(ctx, id, ApprovalModeAsk); err != nil {
				t.Fatalf("set ask: %v", err)
			}
			if sess, _ := svc.SessionByID(ctx, id); sess.ApprovalMode != ApprovalModeAsk {
				t.Fatalf("stored approval_mode %q, want %q", sess.ApprovalMode, ApprovalModeAsk)
			}

			// A creation-time mode (the web process default) is stored as
			// given; an empty one keeps the ask default checked above.
			allSafeID, err := svc.CreateSession(ctx, store.NewSession{
				Profile: "p", CWD: "/work/app", Mode: "answer", Model: "m", Title: "inherited",
				ApprovalMode: ApprovalModeAllSafe,
			})
			if err != nil {
				t.Fatalf("create all_safe session: %v", err)
			}
			if created, err := svc.SessionByID(ctx, allSafeID); err != nil || created.ApprovalMode != ApprovalModeAllSafe {
				t.Fatalf("creation-time approval_mode %q err=%v, want %q", created.ApprovalMode, err, ApprovalModeAllSafe)
			}

			// Invalid and unknown writes never change the stored row.
			if err := svc.SetSessionApprovalMode(ctx, id, "never"); !errors.Is(err, ErrInvalidApprovalMode) {
				t.Fatalf("invalid mode err %v, want ErrInvalidApprovalMode", err)
			}
			if sess, _ := svc.SessionByID(ctx, id); sess.ApprovalMode != ApprovalModeAsk {
				t.Fatalf("invalid mode changed the row to %q", sess.ApprovalMode)
			}
			if err := svc.SetSessionApprovalMode(ctx, "missing-session", ApprovalModeAllSafe); !errors.Is(err, ErrSessionNotFound) {
				t.Fatalf("unknown session err %v, want ErrSessionNotFound", err)
			}
		})
	}
}
