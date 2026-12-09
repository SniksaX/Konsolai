package config

import (
	"bytes"
	"strings"
	"sync"
	"testing"

	"github.com/SniksaX/Konsolai/internal/trace"
)

type lockedBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuf) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// TestEndpointParallel: agents.max_parallel wins; without it the smallest
// models.<name>.max_concurrent among the endpoint's models is the limit (0
// leaves it to the server slots or the host default), and using it logs one
// deprecation line per process.
func TestEndpointParallel(t *testing.T) {
	var buf lockedBuf
	logger, err := trace.Open(t.TempDir(), &buf)
	if err != nil {
		t.Fatal(err)
	}
	trace.Install(logger)
	t.Cleanup(func() {
		logger.Close()
		trace.Install(nil)
	})
	maxConcurrentNoted.Store(false)
	c := Config{Models: map[string]Model{
		"big":   {Endpoint: "http://10.0.0.5:8080/v1", MaxConcurrent: 5},
		"small": {Endpoint: "http://10.0.0.5:8080/v1/", MaxConcurrent: 2},
		"unset": {Endpoint: "http://10.0.0.5:8080/v1"},
		"other": {Endpoint: "http://10.0.0.9:8080/v1", MaxConcurrent: 1},
		"none":  {Endpoint: "http://10.0.0.7:8080/v1"},
	}}
	if got := c.EndpointParallel("http://10.0.0.5:8080/v1"); got != 2 {
		t.Fatalf("smallest max_concurrent = %d, want 2", got)
	}
	if got := c.EndpointParallel("http://10.0.0.7:8080/v1"); got != 0 {
		t.Fatalf("no max_concurrent = %d, want 0", got)
	}
	_ = c.EndpointParallel("http://10.0.0.9:8080/v1")
	if n := strings.Count(buf.String(), "max_concurrent is deprecated"); n != 1 {
		t.Fatalf("%d deprecation lines, want 1:\n%s", n, buf.String())
	}
	c.Agents.MaxParallel = 7
	if got := c.EndpointParallel("http://10.0.0.5:8080/v1"); got != 7 {
		t.Fatalf("agents.max_parallel = %d, want 7", got)
	}
}
