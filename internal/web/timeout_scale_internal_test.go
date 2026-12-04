package web

import (
	"os"
	"strconv"
	"time"
)

// testTimeoutScaleInternal mirrors the web_test helper for the few internal
// (package web) tests: KONSOLAI_TEST_TIMEOUT_SCALE multiplies long fixed waits.
func testTimeoutScaleInternal() int {
	s := os.Getenv("KONSOLAI_TEST_TIMEOUT_SCALE")
	if s == "" {
		return 1
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 {
		return 1
	}
	return n
}

// scaledTestTimeoutInternal multiplies one fixed wall-clock test timeout.
func scaledTestTimeoutInternal(d time.Duration) time.Duration {
	return d * time.Duration(testTimeoutScaleInternal())
}
