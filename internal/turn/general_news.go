package turn

import (
	"cmp"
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
	// Spent and Money are dollars. Stands says who does what, see team.Board.Standing, and
	// Strangers that somebody in the run read text of a stranger.
	Spent, Money float64
	Stands       string
	Strangers    bool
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

// now says where each team stands at this moment: who does what, what is done and what
// waits. A team that paused is in it too, because its last report is from before.
func (g *general) now(ctx context.Context, only string) []string {
	wanted := func(id int64) (store.Team, bool) {
		t, ok := g.byID(id)
		return t, ok && t.ToGeneral && (only == "" || t.Name == only)
	}
	var out []string
	live := map[string]bool{}
	if g.run.Now != nil {
		for _, n := range g.run.Now() {
			live[n.SessionID] = true
			t, ok := wanted(n.TeamID)
			if !ok {
				continue
			}
			line := fmt.Sprintf("%s works now, since %s, and used $%.2f of $%.2f. A report of it below is from before.", t.Name, n.Since.Local().Format("15:04"), n.Spent, n.Money)
			if n.Asks != "" {
				line += " It waits for an answer of the user, who sees its question here."
			}
			// Its lead and its workers wrote much of this, so it is data like a report.
			if text := strings.TrimSpace(n.Stands + "\n" + asked(n.Asks)); text != "" {
				g.board.Strangers = g.board.Strangers || n.Strangers || storedStrangers(ctx, g.svc, n.SessionID)
				line += "\n" + team.Fence(t.Name+", where it stands now", text)
			}
			out = append(out, line)
		}
	}
	rows, err := g.svc.TeamSessions(ctx, g.r.Profile.Name, pausedLooked)
	if err != nil {
		return out
	}
	seen := map[int64]bool{}
	for _, row := range rows { // the last used first
		if row.TeamID == nil || seen[*row.TeamID] {
			continue
		}
		t, ok := wanted(*row.TeamID)
		seen[*row.TeamID] = true
		if !ok || live[row.ID] || row.Run.Turn == 0 || row.Run.Status == string(team.RunOver) {
			continue
		}
		runs, err := g.svc.TeamRuns(ctx, row.ID)
		if err != nil || len(runs) == 0 {
			continue
		}
		var b team.Board
		last := runs[len(runs)-1]
		if json.Unmarshal(last.State, &b) != nil {
			continue
		}
		b.Line.State = team.RunPaused
		line := fmt.Sprintf("%s is paused and does nothing now. It used $%.2f of $%.2f. The user opens its conversation and presses \"Go on\". A report of it below is from before.", t.Name, b.Line.Spent, b.Line.Money)
		text := b.Standing(cmp.Or(deref(last.EndedAt), time.Now()), nil, nil)
		if b.Line.Why != "" {
			text = "Why it paused: " + b.Line.Why + "\n" + text
		}
		g.board.Strangers = g.board.Strangers || storedStrangers(ctx, g.svc, row.ID)
		out = append(out, line+"\n"+team.Fence(t.Name+", where it stands", text))
	}
	return out
}

// pausedLooked is how many conversations are looked at for teams that paused.
const pausedLooked = 200

func asked(question string) string {
	if question == "" {
		return ""
	}
	return "Its question to the user: " + question
}

func deref(at *time.Time) time.Time {
	if at == nil {
		return time.Time{}
	}
	return *at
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
