package web_test

import (
	"testing"
	"time"
)

// TestTimeoutScaleHonoursEnv pins B1: KONSOLAI_TEST_TIMEOUT_SCALE multiplies the
// long fixed test deadlines, so a slow machine or the race detector can run the
// same assertions without raising or weakening any of them.
func TestTimeoutScaleHonoursEnv(t *testing.T) {
	t.Setenv("KONSOLAI_TEST_TIMEOUT_SCALE", "4")
	if got := scaledTestTimeout(20 * time.Second); got != 80*time.Second {
		t.Fatalf("scaled deadline %v, want 80s", got)
	}
	t.Setenv("KONSOLAI_TEST_TIMEOUT_SCALE", "0")
	if got := scaledTestTimeout(20 * time.Second); got != 20*time.Second {
		t.Fatalf("invalid scale changed the deadline to %v", got)
	}
}
