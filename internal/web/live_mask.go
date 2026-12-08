package web

import (
	"strings"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/redact"
)

// maskLiveEvent returns the event with the free text a tool or the model
// produced run through the same redaction the stored messages get, so a key a
// command printed or a call carried never reaches the page. Streamed tool output
// is masked by maskToolOutput, across chunk borders. File diffs are not
// masked: they show the user's own file. Other events pass unchanged. Model calls are masked where they are built
// (turn.modelCallEvent), so a stored llm_calls row and the live frame agree.
func maskLiveEvent(e event.Event) event.Event {
	switch typed := e.(type) {
	case event.ToolStarted:
		typed.Args = redact.String(typed.Args)
		typed.Summary = redact.String(typed.Summary)
		return typed
	case event.ToolRejected:
		typed.Args = redact.String(typed.Args)
		return typed
	}
	return e
}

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
		if delta == "" {
			return nil
		}
		o.Delta = delta
		return []event.ToolOutput{o}
	}
	delete(w.streams, key)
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
		if rest := st.Flush(); rest != "" {
			agent, id, _ := strings.Cut(key, "\x00")
			out = append(out, event.ToolOutput{ID: id, Agent: agent, Delta: rest})
		}
	}
	w.streams = nil
	return out
}
