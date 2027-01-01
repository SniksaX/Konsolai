package web

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/store"
)

// The page shows when a message was sent. Without a stored time the field is absent.
func TestMessageRowsCarryTheirTime(t *testing.T) {
	at := time.Date(2026, 12, 28, 15, 32, 10, 0, time.FixedZone("x", 3600))
	rows := pageMessageRows([]store.Message{{Seq: 1, Role: "user", Content: "hi", CreatedAt: at}, {Seq: 2, Role: "assistant", Content: "hello"}})
	if rows[0].CreatedAt != "2026-12-28T14:32:10Z" {
		t.Errorf("%q", rows[0].CreatedAt)
	}
	if b, err := json.Marshal(rows[1]); err != nil || strings.Contains(string(b), "created_at") {
		t.Errorf("%s %v", b, err)
	}
}
