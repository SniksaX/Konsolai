package store

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestFailed(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, unreachable := pgx.Connect(ctx, "postgres://nobody@127.0.0.1:1/none?sslmode=disable")
	for name, tc := range map[string]struct {
		err  error
		want bool
	}{
		"refused":     {fmt.Errorf("store: append message: %w", &pgconn.PgError{Code: "53300", Message: "too many clients"}), true},
		"unreachable": {fmt.Errorf("store: open: %w", unreachable), true},
		"rolled back": {fmt.Errorf("store: commit: %w", pgx.ErrTxCommitRollback), true},
		"words":       {errors.New("start a new session; the sql of postgres failed"), false},
		"not found":   {ErrSessionNotFound, false},
		"no row":      {pgx.ErrNoRows, false},
		"none":        {nil, false},
	} {
		if got := Failed(tc.err); got != tc.want {
			t.Errorf("%s: %v for %v", name, got, tc.err)
		}
	}
}
