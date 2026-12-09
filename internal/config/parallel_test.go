package config

import "testing"

// TestParallelDefaultFor: 3 for a loopback or private host, 15 for a public
// one; agents.max_parallel is the explicit per-endpoint value.
func TestParallelDefaultFor(t *testing.T) {
	for endpoint, want := range map[string]int{
		"http://localhost:8000/v1":   3,
		"http://192.168.1.20:8080":   3,
		"https://api.example.com/v1": 15,
	} {
		if got := ParallelDefaultFor(endpoint); got != want {
			t.Errorf("%s: %d, want %d", endpoint, got, want)
		}
	}
	var c Config
	if c.AgentsMaxParallel() != 0 {
		t.Fatal("max_parallel is set by default")
	}
	c.Agents.MaxParallel = 6
	if c.AgentsMaxParallel() != 6 {
		t.Fatal("max_parallel ignored")
	}
}
