package session

import "github.com/SniksaX/Konsolai/internal/store"

// The page's per-session approval modes (R3). They mirror the
// sessions.approval_mode CHECK constraint added by migration 0013: "ask" asks
// every plan and per-action confirmation; "all_safe" only changes the
// interaction.Policy auto predicate, so the never-auto kinds still ask.
const (
	ApprovalModeAsk     = store.ApprovalModeAsk
	ApprovalModeAllSafe = store.ApprovalModeAllSafe
)

// ErrInvalidApprovalMode is the page's 400 for an unknown mode; the store and
// every backend return it before writing.
var ErrInvalidApprovalMode = store.ErrInvalidApprovalMode

// ValidApprovalMode reports whether mode is one the session table stores.
func ValidApprovalMode(mode string) bool { return store.ValidApprovalMode(mode) }
