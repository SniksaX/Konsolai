package config

import "testing"

// TestExploreBudgetDefaults pins the read-only step budgets an unset config
// uses; v0.9.0 removed the hard-coded copy in internal/agent, so this is the
// one source.
func TestExploreBudgetDefaults(t *testing.T) {
	var c Config
	for _, tc := range []struct {
		intent, task string
		want         int
	}{
		{"lookup", "other", 6}, {"lookup", "analysis", 10}, {"act", "other", 6},
		{"build", "other", 8}, {"build", "analysis", 12}, {"build", "docs", 16},
	} {
		if got := c.ExploreBudgetFor(tc.intent, tc.task); got != tc.want {
			t.Fatalf("ExploreBudgetFor(%s, %s) = %d, want %d", tc.intent, tc.task, got, tc.want)
		}
	}
}
