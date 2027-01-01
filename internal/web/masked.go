package web

import (
	"crypto/sha256"
	"sync"

	"github.com/SniksaX/Konsolai/internal/redact"
)

// The secret mask reads about one megabyte in a second or two, and a web page that a worker
// read can be that long. A stored text never changes, so a long one is masked once.

const (
	maskLong = 4 << 10
	maskKept = 32 << 20
)

var masks = struct {
	sync.Mutex
	size int
	of   map[[sha256.Size]byte]string
}{of: map[[sha256.Size]byte]string{}}

// masked is redact.String, and remembers long texts. Only the masked text is kept.
func masked(text string) string {
	if len(text) < maskLong {
		return redact.String(text)
	}
	key := sha256.Sum256([]byte(text))
	masks.Lock()
	out, ok := masks.of[key]
	masks.Unlock()
	if ok {
		return out
	}
	out = redact.String(text)
	masks.Lock()
	defer masks.Unlock()
	if masks.size += len(out); masks.size > maskKept {
		clear(masks.of)
		masks.size = len(out)
	}
	masks.of[key] = out
	return out
}
