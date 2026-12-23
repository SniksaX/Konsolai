package welcome

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/ui/theme"
)

func TestRenderSandboxWarning(t *testing.T) {
	d := allUp()
	for _, layout := range []string{"split", "frame"} {
		for _, width := range []int{120, 70, 50} {
			paint := func(d Data) string {
				var b bytes.Buffer
				Render(&b, d, layout, width, 40)
				return theme.StripANSI(b.String())
			}
			d.Sandbox = ""
			if got := paint(d); strings.Contains(got, "sandbox") {
				t.Errorf("%s %d shows a sandbox line:\n%s", layout, width, got)
			}
			d.Sandbox = "no sandbox"
			if got := paint(d); !strings.Contains(got, "no sandbox") {
				t.Errorf("%s %d misses the warning:\n%s", layout, width, got)
			}
		}
	}
}

// TestGatherDoesNotWaitForTheSandbox: a slow check repaints the screen later.
func TestGatherDoesNotWaitForTheSandbox(t *testing.T) {
	ready := make(chan struct{})
	late := make(chan string, 8)
	in := Input{ProbeBudget: 50 * time.Millisecond, CWD: t.TempDir(),
		Sandbox:  func(context.Context) string { <-ready; return "no sandbox" },
		OnUpdate: func(d Data) { late <- d.Sandbox }}
	d, err := Gather(context.Background(), in)
	if err != nil || d.Sandbox != "" {
		t.Fatalf("%q %v", d.Sandbox, err)
	}
	close(ready)
	timeout := time.After(30 * time.Second)
	for {
		select {
		case got := <-late:
			if got == "no sandbox" {
				return
			}
		case <-timeout:
			t.Fatal("the late answer did not repaint")
		}
	}
}
