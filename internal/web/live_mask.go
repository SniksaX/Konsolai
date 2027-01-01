package web

import (
	"strings"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/redact"
)

// maskLiveEvent returns the event with the free text a tool or the model
// produced run through the same redaction the stored messages get, so a key a
// command printed or a call carried never reaches the page. Streamed tool output
// is masked by maskToolOutput, across chunk borders. A diff is masked as the
// store masks it: a shell command can change .env. Other events pass unchanged.
// Model calls are masked where they are built (turn.modelCallEvent), so a stored
// llm_calls row and the live frame agree.
func maskLiveEvent(e event.Event) event.Event {
	switch typed := e.(type) {
	case event.ToolStarted:
		typed.Args = redact.String(typed.Args)
		typed.Summary = redact.String(typed.Summary)
		typed.Description = redact.String(typed.Description)
		return typed
	case event.ToolRejected:
		typed.Args = redact.String(typed.Args)
		typed.Reason = redact.String(typed.Reason)
		return typed
	case event.ToolFinished:
		typed.Summary = redact.String(typed.Summary)
		typed.Meta = redact.String(typed.Meta)
		typed.Error = redact.String(typed.Error)
		return typed
	case event.Busy:
		typed.Label = redact.String(typed.Label)
		return typed
	case event.FileChanged:
		typed.Diff = redact.String(typed.Diff)
		return typed
	case event.PlanProgress:
		typed.Note = redact.String(typed.Note)
		return typed
	case event.AgentStarted:
		typed.Name = redact.String(typed.Name)
		typed.Effort = redact.String(typed.Effort)
		return typed
	case event.AgentNow:
		typed.Text = redact.String(typed.Text)
		return typed
	case event.AgentEnded:
		typed.Name = redact.String(typed.Name)
		return typed
	}
	return e
}

// streamIdleFlush is how long a held stream tail waits for the next chunk
// before it is masked and sent anyway, so a short line followed by a silent
// spell still reaches the page. A secret split across a longer pause may not
// be masked.
var streamIdleFlush = 500 * time.Millisecond

// streamKey names one tool's output stream: the agent and the call id.
func streamKey(agent, id string) string { return agent + "\x00" + id }

// maskToolOutput masks one streamed tool_output chunk across chunk borders: it
// holds back the tail of the stream (redact.Stream) so a secret split between
// two chunks is masked as one. It returns the frames to send now, none when
// the chunk is all held. The Truncated frame closes a stream: the held tail
// goes out first as its own frame, then the Truncated frame as before.
func (w *webSink) maskToolOutput(o event.ToolOutput) []event.ToolOutput {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.streams == nil {
		w.streams = map[string]*redact.Stream{}
	}
	key := streamKey(o.Agent, o.ID)
	st := w.streams[key]
	if st == nil {
		st = &redact.Stream{}
		w.streams[key] = st
	}
	delta := st.Write(o.Delta)
	if !o.Truncated {
		w.armIdleFlush(key, o.Agent, o.ID)
		if delta == "" {
			return nil
		}
		o.Delta = delta
		return []event.ToolOutput{o}
	}
	delete(w.streams, key)
	w.stopIdleFlush(key)
	var out []event.ToolOutput
	if rest := delta + st.Flush(); rest != "" {
		out = append(out, event.ToolOutput{ID: o.ID, Agent: o.Agent, Delta: rest})
	}
	o.Delta = ""
	return append(out, o)
}

// flushToolOutput returns the held tail of one tool's stream as a final frame,
// or false when nothing is held. It runs before that tool's tool_finished.
func (w *webSink) flushToolOutput(agent, id string) (event.ToolOutput, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	key := streamKey(agent, id)
	st := w.streams[key]
	if st == nil {
		return event.ToolOutput{}, false
	}
	delete(w.streams, key)
	w.stopIdleFlush(key)
	rest := st.Flush()
	return event.ToolOutput{ID: id, Agent: agent, Delta: rest}, rest != ""
}

// flushAllToolOutput returns the held tails of every open stream, for the end
// of the turn.
func (w *webSink) flushAllToolOutput() []event.ToolOutput {
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []event.ToolOutput
	for key, st := range w.streams {
		w.stopIdleFlush(key)
		if rest := st.Flush(); rest != "" {
			agent, id, _ := strings.Cut(key, "\x00")
			out = append(out, event.ToolOutput{ID: id, Agent: agent, Delta: rest})
		}
	}
	w.streams = nil
	return out
}

// armIdleFlush (re)starts the quiet-spell timer of one stream. Each chunk bumps
// the stream's generation, so a timer that fires after a newer chunk does
// nothing. The caller holds w.mu.
func (w *webSink) armIdleFlush(key, agent, id string) {
	if w.idle == nil {
		w.idle = map[string]*idleFlush{}
	}
	f := w.idle[key]
	if f == nil {
		f = &idleFlush{}
		w.idle[key] = f
	}
	f.gen++
	gen := f.gen
	if f.timer != nil {
		f.timer.Stop()
	}
	f.timer = time.AfterFunc(streamIdleFlush, func() { w.idleFlushFired(key, agent, id, gen) })
}

// idleFlushFired masks and sends the held tail of a stream that got no chunk
// for streamIdleFlush. It runs under the emit lock, so it never interleaves
// with a frame the turn emits.
func (w *webSink) idleFlushFired(key, agent, id string, gen uint64) {
	w.emitMu.Lock()
	defer w.emitMu.Unlock()
	w.mu.Lock()
	f := w.idle[key]
	st := w.streams[key]
	if f == nil || f.gen != gen || st == nil {
		w.mu.Unlock()
		return
	}
	rest := st.Flush()
	w.mu.Unlock()
	if rest != "" {
		w.emit(event.ToolOutput{ID: id, Agent: agent, Delta: rest})
	}
}

// stopIdleFlush drops the quiet-spell timer of one stream. The caller holds
// w.mu.
func (w *webSink) stopIdleFlush(key string) {
	if f := w.idle[key]; f != nil {
		if f.timer != nil {
			f.timer.Stop()
		}
		delete(w.idle, key)
	}
}

// idleFlush is the quiet-spell timer of one stream.
type idleFlush struct {
	timer *time.Timer
	gen   uint64
}
