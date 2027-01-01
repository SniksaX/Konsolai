package llm

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"syscall"
	"time"
)

// DroppedError is a connection that broke before the answer was complete. What
// had come of the answer counts for nothing.
type DroppedError struct{ Err error }

func (e *DroppedError) Error() string { return e.Err.Error() }
func (e *DroppedError) Unwrap() error { return e.Err }

// errNoEnd is an answer whose stream ended without saying that it is complete.
var errNoEnd = errors.New("llm: read stream: the answer ended in the middle")

// IsDropped reports a connection that broke.
func IsDropped(err error) bool {
	var d *DroppedError
	return errors.As(err, &d)
}

// ConnectionFailed reports a call that failed because of the connection or the
// server and not because of what was asked, so that the same work can go on later.
func ConnectionFailed(err error) bool {
	return IsDropped(err) || errors.Is(err, ErrIdleTimeout) || isDeadHostError(err) || IsUnavailable(err)
}

// statusOverloaded is what some providers answer when they have too much to do.
const statusOverloaded = 529

// IsUnavailable reports an answer that says that the server has a problem now.
func IsUnavailable(err error) bool {
	var he *HTTPError
	if !errors.As(err, &he) {
		return false
	}
	switch he.Status {
	case http.StatusInternalServerError, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout, statusOverloaded:
		return true
	}
	return false
}

// dropped marks an error of the transport. A refused connection, a stop and a
// silence have rules of their own.
func dropped(err error) error {
	if err == nil || IsDropped(err) || !brokenConnection(err) {
		return err
	}
	return &DroppedError{Err: err}
}

func brokenConnection(err error) bool {
	if isDeadHostError(err) || errors.Is(err, ErrIdleTimeout) || errors.Is(err, context.Canceled) {
		return false
	}
	for _, broken := range []error{io.EOF, io.ErrUnexpectedEOF, syscall.ECONNRESET, syscall.ECONNABORTED, syscall.EPIPE,
		syscall.ENETUNREACH, syscall.EHOSTUNREACH, syscall.ENETDOWN, net.ErrClosed} {
		if errors.Is(err, broken) {
			return true
		}
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return true
	}
	// net/http has no exported errors for these.
	s := err.Error()
	for _, broken := range []string{"connection reset", "broken pipe", "server closed idle connection", "client connection lost",
		"GOAWAY", "stream error", "connection broken"} {
		if strings.Contains(s, broken) {
			return true
		}
	}
	return false
}

// Retry says that a call failed on its way and is made again after Wait. What
// the failed call had written counts for nothing.
type Retry struct {
	// Attempt is the number of this extra try, from 1, and Of how many there are.
	Attempt, Of int
	Wait        time.Duration
	Err         error
	// Offline says that there is no connection. The call goes on as soon as it is back,
	// at the latest after Wait.
	Offline bool
}

// Why is the reason in plain words.
func (r Retry) Why() string {
	var he *HTTPError
	switch {
	case r.Offline:
		return "there is no connection to the provider"
	case IsDropped(r.Err):
		return "the connection to the provider dropped"
	case errors.Is(r.Err, ErrIdleTimeout):
		return "the model server stopped responding"
	case errors.Is(r.Err, ErrReasoningTruncated):
		var cut *cutError
		if errors.As(r.Err, &cut) && cut.empty {
			return "the model thought but wrote no answer"
		}
		return "the model's reasoning left no room for its answer"
	case errors.As(r.Err, &he):
		return "the model server is not available right now"
	}
	return "the model call failed"
}

// retriesFor is how many extra tries an error gets. A silence has lasted the
// whole idle timeout already, so it gets one. A fast model with an error of its
// own gets none: the main model takes over at once.
func (c *Client) retriesFor(err error) int {
	n := max(c.retries, 0)
	var he *HTTPError
	switch {
	case errors.As(err, &he):
		if !IsUnavailable(err) || c.fast && (he.Status == http.StatusInternalServerError || he.Status == statusOverloaded) {
			return 0
		}
		return n
	case IsDropped(err):
		return n
	case errors.Is(err, ErrIdleTimeout):
		return min(n, 1)
	}
	return 0
}

// retryPause is the wait before the k-th extra try, from 1. With the default
// wait of 2 seconds it is 2, 5 and 15 seconds, and it does not grow further.
func (c *Client) retryPause(k int) time.Duration {
	wait := c.retryWait
	if wait <= 0 {
		wait = defaultRetryWait
	}
	switch {
	case k <= 1:
		return wait
	case k == 2:
		return wait * 5 / 2
	}
	return wait * 15 / 2
}

// pause waits, or ends early with the error of the context.
func pause(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
