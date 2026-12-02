package web

import (
	"github.com/SniksaX/Konsolai/internal/event"
)

// The page's live-visibility forwarding (R6/R13). The turn's SSE stream
// publishes every typed core event through webSink.Emit, so the file_changed,
// model_status and tool_output frames reach the page without a per-kind switch
// here. These helpers exist so a future filtered sink (or an S1 streaming
// refactor) has one place to consult instead of silently dropping the live
// kinds, and so the contract set is testable without a listener.
//
// The only wiring a streaming refactor of internal/web/live.go must keep is the
// "publish every event. Marshal-able event type" branch (webSink.Emit's default
// branch today). No route registration is needed for R6/R13: the page stream
// already carries these frames and GET /api/turns/active is S1's.
var liveVisibilityEventTypes = map[string]struct{}{
	"file_changed": {},
	"model_status": {},
	"tool_output":  {},
}

// IsLiveVisibilityEventType reports whether one SSE event type is part of the
// live-visibility contract (the page may rely on it; the terminal ignores it).
func IsLiveVisibilityEventType(typ string) bool {
	_, ok := liveVisibilityEventTypes[typ]
	return ok
}

// ShouldPublishEvent reports whether one core event must reach the page's SSE
// stream. Every typed event is forwarded today; a filtered sink must keep true
// for the live-visibility kinds at least, and this is the single predicate to
// use for that decision.
func ShouldPublishEvent(e event.Event) bool {
	if e == nil {
		return false
	}
	return true
}

// WantsLiveEvents opts the page's per-turn SSE sink into the v0.8
// live-visibility kinds. The terminal and headless sinks do not implement this
// capability, so their frozen byte/event-sequence guards stay unchanged. It
// lives here rather than in live.go so parallel tracks keep disjoint files; an
// S1 refactor that renames or replaces webSink must keep this opt-in.
func (w *webSink) WantsLiveEvents() bool { return true }

// LiveVisibilityEvent is the exported event-set predicate, for tests and future
// adapters that need to tell the live kinds apart from the historical ones.
func LiveVisibilityEvent(e event.Event) bool {
	return event.IsLiveVisibility(e)
}
