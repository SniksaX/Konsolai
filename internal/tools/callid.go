package tools

import "context"

type callIDKey struct{}

// WithCallID attaches the model's tool-call id to the context of one tool run,
// so a tool that starts sub-work (the scout tool) can name the call it serves.
// An empty id returns ctx unchanged.
func WithCallID(ctx context.Context, id string) context.Context {
	if id == "" {
		return ctx
	}
	return context.WithValue(ctx, callIDKey{}, id)
}

// CallIDFrom returns the tool-call id attached to ctx, or "".
func CallIDFrom(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	id, _ := ctx.Value(callIDKey{}).(string)
	return id
}
