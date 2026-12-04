package mcp

// WEB-32b: long fixed test waits scale with KONSOLAI_TEST_TIMEOUT_SCALE, the
// same knob the other package-level tests use, so a slow CI host does not flake.

import (
	"os"
	"strconv"
	"strings"
	"time"
)

func mcpTimeoutScale() float64 {
	raw := strings.TrimSpace(os.Getenv("KONSOLAI_TEST_TIMEOUT_SCALE"))
	if raw == "" {
		return 1
	}
	value, err := strconv.ParseFloat(raw, 64)
	if err != nil || value <= 0 {
		return 1
	}
	return value
}

func scaledMCPWait(wait time.Duration) time.Duration {
	return time.Duration(float64(wait) * mcpTimeoutScale())
}
