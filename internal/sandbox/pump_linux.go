package sandbox

import (
	"io"
	"os"
	"sync/atomic"
	"time"
)

// output passes the pipe on to the caller's writer. A slow writer slows the
// command down while it runs; once the box is dead the rest is kept in memory
// (at most one pipe buffer) and the writer gets a bounded time.
type output struct {
	dead, done chan struct{}
	detached   atomic.Bool
}

func pump(r *os.File, w io.Writer) *output {
	o := &output{dead: make(chan struct{}), done: make(chan struct{})}
	ch := make(chan []byte)
	var rest []byte
	go func() {
		defer close(ch)
		buf := make([]byte, 32<<10)
		for {
			n, err := r.Read(buf)
			if n > 0 {
				p := append([]byte(nil), buf[:n]...)
				if rest != nil {
					rest = append(rest, p...)
				} else {
					select {
					case ch <- p:
					case <-o.dead:
						rest = p
					}
				}
			}
			if err != nil {
				return
			}
		}
	}()
	go func() {
		defer close(o.done)
		for p := range ch {
			if o.detached.Load() {
				return
			}
			_, _ = w.Write(p)
		}
		if len(rest) > 0 && !o.detached.Load() {
			_, _ = w.Write(rest)
		}
	}()
	return o
}

// finish is called when the box is dead. It reports whether output was lost. A
// Write that still hangs then is left behind.
func (o *output) finish(limit time.Duration) (cut bool) {
	close(o.dead)
	select {
	case <-o.done:
		return false
	case <-time.After(limit):
		o.detached.Store(true)
		return true
	}
}
