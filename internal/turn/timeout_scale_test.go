package turn

import (
	"os"
	"strconv"
	"time"
)

// testTimeoutScale reads KONSOLAI_TEST_TIMEOUT_SCALE for the long fixed waits in
// this package's tests (1 when unset or invalid).
func testTimeoutScale() int {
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

// scaledTestWait multiplies one fixed wall-clock test wait.
func scaledTestWait(d time.Duration) time.Duration {
	return d * time.Duration(testTimeoutScale())
}
