package store

import (
	"context"
	"errors"
	"io"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

// startingUp is what Postgres answers while it starts or recovers.
const startingUp = "57P03"

// NotReady reports a failed connection that can pass by itself, because the
// database is still starting: nobody listens yet, somebody closes the connection
// at once (Docker does that), or Postgres says so. A wrong password, a name that
// is not known and a server that never answers are something else.
func NotReady(err error) bool {
	var refused *pgconn.PgError
	if errors.As(err, &refused) {
		return refused.Code == startingUp
	}
	var unreachable *pgconn.ConnectError
	if !errors.As(err, &unreachable) {
		return false
	}
	for _, passing := range []error{syscall.ECONNREFUSED, syscall.ECONNRESET, syscall.ENOENT, io.EOF, io.ErrUnexpectedEOF} {
		if errors.Is(err, passing) {
			return true
		}
	}
	return false
}

// OpenWhenReady is Open for a database that may still be starting. It tries again
// for about as long as most, calls waits once before it does, and ends with ctx.
func OpenWhenReady(ctx context.Context, databaseURL string, most time.Duration, waits func()) (*Store, error) {
	end := time.Now().Add(most)
	for said := false; ; said = true {
		s, err := Open(ctx, databaseURL)
		if err == nil || !NotReady(err) || !time.Now().Before(end) {
			return s, err
		}
		if !said {
			waits()
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
}
