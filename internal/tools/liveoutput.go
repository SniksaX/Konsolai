package tools

import (
	"context"
	"io"
)

// LiveOutputFunc receives the live output deltas of one running tool call as
// they arrive (stdout and stderr in arrival order). It is a frontend seam: the
// terminal path attaches none, the web page attaches one to stream the output of
// a running shell command.
type LiveOutputFunc func(delta string)

// liveOutputKey is the context key of the live-output callback.
type liveOutputKey struct{}

// WithOutput attaches a live-output callback to ctx. A running tool that
// supports live output (run_shell today) forwards the raw process bytes through
// it; the captured Result.Output stays exactly what it was without a callback.
// A nil callback returns ctx unchanged.
func WithOutput(ctx context.Context, emit LiveOutputFunc) context.Context {
	if emit == nil {
		return ctx
	}
	return context.WithValue(ctx, liveOutputKey{}, emit)
}

// OutputFromContext returns the live-output callback attached to ctx, or nil.
func OutputFromContext(ctx context.Context) LiveOutputFunc {
	if ctx == nil {
		return nil
	}
	emit, _ := ctx.Value(liveOutputKey{}).(LiveOutputFunc)
	return emit
}

// liveOutputWriter adapts a LiveOutputFunc to an io.Writer. It never fails and
// never buffers: multi-writer ordering keeps it behind the historical capture so
// the frozen output bytes cannot change.
type liveOutputWriter struct{ emit LiveOutputFunc }

// Write forwards one delta. The byte slice belongs to the caller, so it is
// copied into the string before it can be reused.
func (w liveOutputWriter) Write(p []byte) (int, error) {
	if w.emit != nil && len(p) > 0 {
		w.emit(string(append([]byte(nil), p...)))
	}
	return len(p), nil
}

// liveOutputWriters returns the historical captured writers plus the live one
// when the context carries a callback. The captured bytes stay identical: the
// extra writer sits after the capture and cannot fail.
func liveOutputWriters(ctx context.Context, captured []io.Writer) []io.Writer {
	writers := append([]io.Writer(nil), captured...)
	if emit := OutputFromContext(ctx); emit != nil {
		writers = append(writers, liveOutputWriter{emit: emit})
	}
	return writers
}
