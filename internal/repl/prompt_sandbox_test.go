package repl

import (
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/ui/theme"
)

func TestFooterWarnsWithoutSandbox(t *testing.T) {
	info := footerInfo{Cwd: "/tmp/x", Model: "a-model", Routing: "main", GitQuery: time.Millisecond}
	if got := theme.StripANSI(formatFooter(info)); strings.Contains(got, "sandbox") {
		t.Fatalf("footer with a sandbox: %q", got)
	}
	info.Sandbox = "container, no inner sandbox"
	for width, want := range map[string]string{"40": "no sandbox · main", "80": "no sandbox · main", "120": "container, no inner sandbox · main"} {
		t.Setenv("COLUMNS", width)
		got := theme.StripANSI(formatFooter(info))
		if !strings.Contains(got, want) || width != "120" && strings.Contains(got, "container") {
			t.Errorf("width %s: %q, want %q", width, got, want)
		}
	}
}
