package team

import (
	"sync"
	"testing"

	"github.com/SniksaX/Konsolai/internal/event"
)

// watcher is a page that looks live, and counts the model calls it sees begin.
type watcher struct {
	mu    *sync.Mutex
	seen  map[string]int
	who   string
	quiet bool
}

func (w watcher) WantsLiveEvents() bool { return !w.quiet }

func (w watcher) Emit(e event.Event) {
	if s, ok := e.(event.ModelStatus); ok && s.Phase == event.ModelWaitingFirstToken {
		w.mu.Lock()
		w.seen[w.who]++
		w.mu.Unlock()
	}
}

// A page sees the lead and the workers between their steps. The terminal does not ask for it.
func TestThePageSeesEachMember(t *testing.T) {
	for _, quiet := range []bool{false, true} {
		b := newBench(t, sample, map[string][]step{
			leadName: {agree("", nil), give(order{"id": "one", "worker": "a", "goal": "Write."}), joins("true")},
			"a":      {write("a.txt", "blue\n"), done("Done.")},
		})
		mu, seen := &sync.Mutex{}, map[string]int{}
		b.opts.Sink = func(who string) event.Sink { return watcher{mu, seen, who, quiet} }
		b.run(card("a"))
		mu.Lock()
		if lead, a := seen[leadName] > 0, seen["a"] > 0; lead == quiet || a == quiet {
			t.Errorf("quiet %v: %v", quiet, seen)
		}
		mu.Unlock()
	}
}
