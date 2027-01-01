package turn

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/SniksaX/Konsolai/internal/session"
)

// A new run of a conversation gets what was said in the ones before. When the lead read
// text of a stranger there, it has read it now too.

// heardStrangers reports whether the talk before this run can hold text of a stranger. What
// nobody knows counts as a yes.
func (r *Runner) heardStrangers(ctx context.Context, req Request, tt teamTurn) bool {
	if len(tt.history) == 0 {
		return false
	}
	if !req.Team.Stored {
		_, err := os.Stat(strangersNote(tt.sessionID))
		return !errors.Is(err, os.ErrNotExist)
	}
	teams, err := session.Teams(r.mem().Service())
	if err != nil {
		return true
	}
	return storedStrangers(ctx, teams, tt.sessionID)
}

// storedStrangers reports whether a stored conversation can hold text of a stranger.
func storedStrangers(ctx context.Context, teams session.TeamsService, sessionID string) bool {
	runs, err := teams.TeamRuns(ctx, sessionID)
	if err != nil || len(runs) == 0 {
		return true
	}
	for _, run := range runs {
		var board struct {
			Strangers *bool `json:"strangers"`
		}
		if json.Unmarshal(run.State, &board) != nil || board.Strangers == nil || *board.Strangers {
			return true
		}
	}
	return false
}

// strangersNote is an empty file for a session of the terminal, whose runs are not in the
// database. Without a database there is one talk at a time.
func strangersNote(sessionID string) string {
	name := "last"
	if sessionID != "" {
		name = filepath.Base(sessionID)
	}
	return filepath.Join(teamsDir(), "strangers", name)
}

func keepStrangers(sessionID string) error {
	note := strangersNote(sessionID)
	if err := os.MkdirAll(filepath.Dir(note), 0o700); err != nil {
		return err
	}
	return os.WriteFile(note, nil, 0o600)
}
