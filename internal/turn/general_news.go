package turn

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/team"
)

// What a general lead hears of its teams between two messages of the user.

// GeneralSent is a conversation of a team that the user began or went on with from the
// conversation of the general lead. The general lead hears of the end of each run in it.
type GeneralSent struct {
	Team      string `json:"team"`
	TeamID    int64  `json:"team_id"`
	SessionID string `json:"session_id"`
}

// TeamNow is a team that works at this moment.
type TeamNow struct {
	TeamID    int64
	SessionID string
	Since     time.Time
	// Asks is the title of the question that waits for the user, or "".
	Asks string
}

// TeamsOver is the message that begins a turn of the general lead when teams ended a run.
// It is a quote, so nothing in it counts as words of the user, and it has no text of a
// team: the general lead reads the report as always.
func TeamsOver(names []string) string {
	quoted := make([]string, len(names))
	for i, name := range names {
		quoted[i] = fmt.Sprintf("%q", name)
	}
	return "> <team_news>" + strings.Join(quoted, ", ") + " ended a run.</team_news>"
}

// AddSent puts a conversation of a team into the stored state of a general lead. It is
// false when it is there already.
func AddSent(state []byte, sent GeneralSent) ([]byte, bool, error) {
	var board map[string]json.RawMessage
	if err := json.Unmarshal(state, &board); err != nil {
		return nil, false, err
	}
	all, err := SentOf(state)
	if err != nil {
		return nil, false, err
	}
	for _, one := range all {
		if one.SessionID == sent.SessionID {
			return state, false, nil
		}
	}
	raw, err := json.Marshal(append(all, sent))
	if err != nil {
		return nil, false, err
	}
	board["sent"] = raw
	out, err := json.Marshal(board)
	return out, err == nil, err
}

// SentOf are the conversations that a general lead follows: those that the user sent from
// its choices, and those of its plan.
func SentOf(state []byte) ([]GeneralSent, error) {
	var board struct {
		Sent []GeneralSent `json:"sent"`
	}
	return board.Sent, json.Unmarshal(state, &board)
}

// PlannedOf are the conversations of the plan in the state of a general lead.
func PlannedOf(state []byte) []GeneralSent {
	var board struct {
		Plan *GeneralPlan `json:"plan"`
	}
	if json.Unmarshal(state, &board) != nil || board.Plan == nil {
		return nil
	}
	var out []GeneralSent
	for _, r := range board.Plan.Rows {
		if r.SessionID != "" {
			out = append(out, GeneralSent{Team: r.Team, TeamID: r.TeamID, SessionID: r.SessionID})
		}
	}
	return out
}

// now says which teams work at this moment, so that an old report is not taken for the
// last word.
func (g *general) now(ctx context.Context, only string) []string {
	if g.run.Now == nil {
		return nil
	}
	var out []string
	for _, n := range g.run.Now() {
		t, ok := g.byID(n.TeamID)
		if !ok || !t.ToGeneral || only != "" && t.Name != only {
			continue
		}
		line := fmt.Sprintf("%s works now, since %s. A report of it below is from before.", t.Name, n.Since.Local().Format("15:04"))
		if n.Asks != "" {
			// The lead of the team wrote it, so it is data like a report.
			g.board.Strangers = g.board.Strangers || storedStrangers(ctx, g.svc, n.SessionID)
			line += " It waits for an answer of the user, who sees this question here:\n" + team.Fence(t.Name+", a question to the user", n.Asks)
		}
		out = append(out, line)
	}
	return out
}

func (g *general) byID(id int64) (store.Team, bool) {
	for _, t := range g.teams {
		if t.ID == id {
			return t, true
		}
	}
	return store.Team{}, false
}

// blank is a gap that the user would have to fill in, such as [your features]. A link of
// Markdown is none.
var blank = regexp.MustCompile(`\[[^\[\]\n]*\pL{3,}[^\[\]\n]*\](\(|)`)

// complete refuses a message with gaps: the user sends it with one click.
func complete(text string) error {
	for _, m := range blank.FindAllStringSubmatch(text, -1) {
		if m[1] == "" {
			return errors.New("the message has a gap to fill in: " + m[0] + ". Ask the user for it in your answer, and offer this after the answer")
		}
	}
	return nil
}
