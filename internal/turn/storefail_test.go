package turn

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/SniksaX/Konsolai/internal/agent"
)

// Only a real error of the database is one, and the terminal gets what it was.
func TestReasonOfAFailedTurnGoesByType(t *testing.T) {
	refused := &pgconn.PgError{Severity: "FATAL", Code: "53300", Message: "too many clients for postgres://app:" + "hunter22@db.example/app"}
	for _, c := range []struct {
		err          error
		reason, said string
	}{
		{fmt.Errorf("store: append message: %w", refused), "the session store failed", "konsolai: the session store failed: store: append message: FATAL: too many clients"},
		{agent.ErrContextOverflow, "the conversation no longer fits the model's context; start a new session", "no longer fits"},
		{errors.New("the session sql is odd"), "", "the session sql is odd"},
	} {
		r := testRunner(t, nil, autoConfirm{})
		var out bytes.Buffer
		r.Err = &out
		code, _, _, _ := r.afterRun(context.Background(), agent.Config{}, c.err, r.Mem, "", "", false)
		if code != 1 || r.lastReason != c.reason || !strings.Contains(out.String(), c.said) || strings.Contains(out.String(), "hunter22") {
			t.Errorf("%v: code %d, reason %q\n%s", c.err, code, r.lastReason, out.String())
		}
	}
}

// The page shows why a team did not start: no words of the database and no home folder.
func TestReasonOfATeamThatDidNotStart(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip(err)
	}
	for _, c := range []struct {
		err    error
		reason string
	}{
		{fmt.Errorf("store: teams: %w", &pgconn.PgError{Severity: "FATAL", Code: "53300", Message: "too many clients"}), "the session store failed"},
		{fmt.Errorf("team: open %s/.local/state/lock: no space left on device", home), "open ~/.local/state/lock: no space left on device"},
	} {
		r := testRunner(t, nil, autoConfirm{})
		r.Err = &bytes.Buffer{}
		if code := r.teamFailed(c.err); code != 1 || r.lastReason != c.reason {
			t.Errorf("%v: code %d, reason %q", c.err, code, r.lastReason)
		}
	}
}
