package web

import (
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/redact"
)

// A long text is masked once, and with the same result.
func TestMasked(t *testing.T) {
	for _, text := range []string{"password: hunter2hunter2", strings.Repeat("a word ", 2000) + "password: hunter2hunter2"} {
		for range 2 {
			if got := masked(text); got != redact.String(text) || strings.Contains(got, "hunter2") {
				t.Errorf("%q", got[max(0, len(got)-60):])
			}
		}
	}
	if masks.size == 0 || masks.size > maskKept {
		t.Errorf("%d bytes are kept", masks.size)
	}
}
