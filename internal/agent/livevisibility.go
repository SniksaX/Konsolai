package agent

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/redact"
	"github.com/SniksaX/Konsolai/internal/sandbox"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// reasoningInterval coalesces the reasoning frames of one model call to at
// most about four per second, so a chatty model cannot flood the replay ring.
const reasoningInterval = 250 * time.Millisecond

// TrackReasoning returns the OnReasoning callback and the flush of one model
// call for a sink that opts into live events (v0.8.3). The text is masked as a
// stream, so a secret split between two pieces is still masked, and batched to
// at most one reasoning_delta frame per reasoningInterval. Any other sink gets
// a nil callback and a no-op flush.
func TrackReasoning(sink event.Sink, now func() time.Time) (func(string), func()) {
	if sink == nil || !event.WantsLiveEvents(sink) {
		return nil, func() {}
	}
	if now == nil {
		now = time.Now
	}
	var (
		mu     sync.Mutex
		stream redact.Stream
		buf    strings.Builder
		last   time.Time
	)
	emit := func(text string) {
		if text != "" {
			sink.Emit(event.ReasoningDelta{Delta: text})
		}
	}
	on := func(delta string) {
		mu.Lock()
		defer mu.Unlock()
		buf.WriteString(delta)
		t := now()
		if !last.IsZero() && t.Sub(last) < reasoningInterval {
			return
		}
		last = t
		text := stream.Write(buf.String())
		buf.Reset()
		emit(text)
	}
	flush := func() {
		mu.Lock()
		defer mu.Unlock()
		text := stream.Write(buf.String()) + stream.Flush()
		buf.Reset()
		emit(text)
	}
	return on, flush
}

// The live-visibility emission layer of the v0.8 contract. The agent owns the
// only places where a tool runs and a model call is made from the step loop, so
// the observable stream (model status, live tool output, file changes) is
// emitted here, next to what it reports. The sink is the typed page stream; the
// terminal sink ignores these kinds, so its bytes stay identical.
const (
	// maxFileChangedDiff mirrors the capped diff the page view shows for a
	// stored file change: one oversized diff is cut on a UTF-8 boundary, marked
	// with the truncation note and reported with its original size.
	maxFileChangedDiff = 64 * 1024
)

// nowFunc returns the injectable clock of the live coalescers, or time.Now.
func (cfg *Config) nowFunc() func() time.Time {
	if cfg.Now != nil {
		return cfg.Now
	}
	return time.Now
}

// completeWithModelStatus runs one model call and reports its live status to the
// page sink: waiting_first_token before the call, then the coalesced
// thinking/streaming phases with the streamed token count. With no sink it is
// exactly Client.Complete with the caller's options.
func (cfg *Config) completeWithModelStatus(ctx context.Context, msgs []llm.Message, specs []llm.ToolSpec, opts llm.ChatOptions) (llm.Message, llm.Usage, error) {
	if cfg == nil || cfg.Client == nil {
		return llm.Message{}, llm.Usage{}, fmt.Errorf("agent: no client")
	}
	if cfg.OnToolsOffered != nil {
		cfg.OnToolsOffered(specs)
	}
	if !event.WantsLiveEvents(cfg.Sink) {
		return cfg.Client.Complete(ctx, msgs, specs, opts)
	}
	emitter, progress := TrackModelStatus(cfg.Sink, cfg.nowFunc())
	previous := opts.OnProgress
	opts.OnProgress = func(p llm.Progress) {
		if previous != nil {
			previous(p)
		}
		progress(p)
	}
	onReasoning, flushReasoning := TrackReasoning(cfg.Sink, cfg.nowFunc())
	if onReasoning != nil {
		previousReasoning := opts.OnReasoning
		opts.OnReasoning = func(text string) {
			if previousReasoning != nil {
				previousReasoning(text)
			}
			onReasoning(text)
		}
	}
	if emitter != nil {
		emitter.Start()
	}
	msg, usage, err := cfg.Client.Complete(ctx, msgs, specs, opts)
	flushReasoning()
	if emitter != nil {
		emitter.Stop()
	}
	return msg, usage, err
}

// TrackModelStatus is the frontend seam for one streaming model call outside the
// agent step loop (the turn's answer stream). The returned progress callback
// reports one llm.Progress value to the coalesced model-status frames; Start and
// Stop bracket the call. A nil sink returns a nil emitter and a no-op callback,
// so the caller can wire it unconditionally.
//
// The turn's streamAnswer wires it in three lines:
//
//	emitter, progress := agent.TrackModelStatus(sink, nil)
//	if emitter != nil { emitter.Start(); defer emitter.Stop() }
//	... OnProgress: func(p llm.Progress) { busySet(...); progress(p) },
func TrackModelStatus(sink event.Sink, now func() time.Time) (*event.ModelStatusEmitter, func(llm.Progress)) {
	if sink == nil {
		return nil, func(llm.Progress) {}
	}
	emitter := event.NewModelStatusEmitter(sink, now)
	progress := func(p llm.Progress) {
		switch {
		case p.ContentTokens > 0:
			emitter.Update(event.ModelStreaming, p.ContentTokens)
		case p.ReasoningTokens > 0:
			emitter.Update(event.ModelThinking, p.ReasoningTokens)
		}
	}
	return emitter, progress
}

// toolLiveOutput installs the live output hook for one tool call: the shell tool
// forwards stdout/stderr deltas through the tools.WithOutput context seam, the
// coalescer batches them, and the returned flush publishes the tail after the
// action returns. It returns the unchanged context and a nil flush when the sink
// is absent or the tool has no live output.
func (cfg *Config) toolLiveOutput(ctx context.Context, call llm.ToolCall) (context.Context, func()) {
	if cfg == nil || !event.WantsLiveEvents(cfg.Sink) || call.Function.Name != "run_shell" {
		return ctx, nil
	}
	coalescer := event.NewToolOutputCoalescer(call.ID, cfg.nowFunc())
	sink := cfg.Sink
	liveCtx := tools.WithOutput(ctx, func(delta string) {
		for _, frame := range coalescer.Add(delta) {
			sink.Emit(frame)
		}
	})
	return liveCtx, func() {
		for _, frame := range coalescer.Flush() {
			sink.Emit(frame)
		}
	}
}

// emitFileChanged forwards one completed file change to the live page stream.
func (cfg *Config) emitFileChanged(change tools.FileChange) {
	if cfg == nil || !event.WantsLiveEvents(cfg.Sink) {
		return
	}
	cfg.Sink.Emit(fileChangedEvent(change))
}

// fileChangedEvent builds the live file_changed frame: cwd-relative path, the
// new-file marker, the line deltas and the capped unified diff with its
// truncation flags.
func fileChangedEvent(change tools.FileChange) event.FileChanged {
	// Masked before the cut: half of a private key no longer looks like one.
	diffText := redact.String(change.Diff)
	original := len(diffText)
	truncated := false
	if original > maxFileChangedDiff {
		cut := maxFileChangedDiff
		for cut > 0 && !utf8.ValidString(diffText[:cut]) {
			cut--
		}
		diffText = diffText[:cut] + fmt.Sprintf("\n\n[diff truncated: showing the first %d of %d bytes]", cut, original)
		truncated = true
	}
	added, removed := unifiedDiffStat(change.Diff)
	files, _ := sandbox.FolderFiles(change.AfterHash)
	return event.FileChanged{
		Path:          change.Path,
		IsNew:         !change.ExistedBefore,
		IsDeleted:     change.ExistedBefore && change.AfterHash == "",
		LinesAdded:    added,
		LinesRemoved:  removed,
		Diff:          diffText,
		Truncated:     truncated,
		OriginalBytes: original,
		FileCount:     files,
	}
}

// unifiedDiffStat counts the added and removed lines of one unified diff. The
// header lines (---/+++) are not counted.
func unifiedDiffStat(diffText string) (added, removed int) {
	for _, line := range strings.Split(diffText, "\n") {
		switch {
		case strings.HasPrefix(line, "+++"), strings.HasPrefix(line, "---"):
			continue
		case strings.HasPrefix(line, "+"):
			added++
		case strings.HasPrefix(line, "-"):
			removed++
		}
	}
	return added, removed
}
