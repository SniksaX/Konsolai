package turn

import (
	"cmp"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/intent"
	"github.com/SniksaX/Konsolai/internal/staging"
)

// HeldFor is how long the work of a "Keep nothing" can come back. Tests make it
// short.
var HeldFor = time.Hour

// heldTurn is a try-first turn whose changes the user did not keep. Its sandbox
// stays open until the next turn of the session, or until the time is over.
type heldTurn struct {
	key  string
	box  *staging.Box
	work *agent.Held
	dec  intent.Decision
	// text is the request that the work is for.
	text  string
	cwd   string
	until time.Time
	timer *time.Timer
	// used says that a turn took over the box.
	used bool
}

// held belongs to the process: on the web page every turn has a runner of its
// own. There is one entry for each session at most.
var held = struct {
	mu    sync.Mutex
	bySes map[string]*heldTurn
}{bySes: map[string]*heldTurn{}}

// heldKey names the session. Without a stored one it is the folder.
func heldKey(sessionID, cwd string) string { return cmp.Or(sessionID, "folder:"+cwd) }

// hold keeps the work until its time is over.
func (h *heldTurn) hold() {
	held.mu.Lock()
	old := held.bySes[h.key]
	held.bySes[h.key] = h
	h.used = false
	h.timer = time.AfterFunc(time.Until(h.until), func() {
		held.mu.Lock()
		mine := held.bySes[h.key] == h
		if mine {
			delete(held.bySes, h.key)
		}
		held.mu.Unlock()
		if mine {
			h.box.Close()
		}
	})
	held.mu.Unlock()
	if old != nil && old != h {
		old.timer.Stop()
		old.box.Close()
	}
}

// takeHeld hands over the work of a session. The caller ends it with release.
func takeHeld(key string) *heldTurn {
	held.mu.Lock()
	defer held.mu.Unlock()
	h := held.bySes[key]
	if h != nil {
		h.timer.Stop()
		delete(held.bySes, key)
	}
	return h
}

// release ends the work that no turn took over. A turn that wanted it and failed
// before leaves it for the next one.
func (h *heldTurn) release(wanted bool) {
	switch {
	case h == nil || h.used:
	case wanted:
		h.hold()
	default:
		h.box.Close()
	}
}

// HasHeld reports work of this session that can come back.
func HasHeld(sessionID string) bool {
	held.mu.Lock()
	defer held.mu.Unlock()
	return sessionID != "" && held.bySes[sessionID] != nil
}

// HeldSessions lists the sessions with such work.
func HeldSessions() []string {
	held.mu.Lock()
	defer held.mu.Unlock()
	return slices.Collect(maps.Keys(held.bySes))
}

// DropHeld ends the work of one session, such as one that is deleted.
func DropHeld(sessionID string) {
	if sessionID != "" {
		takeHeld(sessionID).release(false)
	}
}

// DropAllHeld ends all of it, at the end of the process.
func DropAllHeld() {
	for _, key := range HeldSessions() {
		DropHeld(key)
	}
}
