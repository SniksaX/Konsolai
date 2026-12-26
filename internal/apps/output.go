package apps

import (
	"strings"
	"sync"

	"github.com/SniksaX/Konsolai/internal/redact"
	"github.com/SniksaX/Konsolai/internal/sandbox"
)

// maxOutput is how much of the output an app keeps.
const maxOutput = 64 << 10

// ring keeps the end of an output. It holds more than it shows, so that the
// place where it was cut lies outside of what is masked and shown.
type ring struct {
	mu   sync.Mutex
	b    []byte
	lost bool
}

func (r *ring) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.b = append(r.b, p...); len(r.b) > 4*maxOutput {
		r.b, r.lost = append([]byte(nil), r.b[len(r.b)-2*maxOutput:]...), true
	}
	return len(p), nil
}

func (r *ring) text() (text string, truncated bool) {
	r.mu.Lock()
	text, truncated = string(r.b), r.lost
	r.mu.Unlock()
	if truncated {
		_, text, _ = strings.Cut(text, "\n") // it can start in the middle of a key
	}
	text = redact.String(sandbox.NoColors(strings.ToValidUTF8(text, "?")))
	text = sandbox.Visible(strings.ReplaceAll(text, "\r\n", "\n"))
	if len(text) > maxOutput {
		text, truncated = text[len(text)-maxOutput:], true
		if _, rest, ok := strings.Cut(text, "\n"); ok {
			text = rest
		}
	}
	return strings.ToValidUTF8(text, ""), truncated
}

// LastLines is the end of an output for a message.
func LastLines(text string) string {
	const most = 15
	lines := strings.Split(strings.TrimSpace(text), "\n")
	if len(lines) > most {
		lines = lines[len(lines)-most:]
	}
	for i, l := range lines {
		if r := []rune(l); len(r) > 300 {
			lines[i] = string(r[:300]) + "..."
		}
	}
	return strings.Join(lines, "\n")
}
