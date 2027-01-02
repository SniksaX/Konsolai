package turn

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/redact"
	"github.com/SniksaX/Konsolai/internal/sandbox"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/team"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// The plan of a general lead: it says which team gets which message, the user says yes
// once, and each team then does a normal run, with its own questions and its own limits.

const (
	planParts  = 8
	planAsks   = 3 // plans that the user sees for one message
	planBacks  = 2 // how often one team goes back
	leastMoney = 0.01
)

// TeamOrder is one run of a team that a general lead starts.
type TeamOrder struct {
	TeamID int64
	// SessionID goes on with a conversation. Without it a new one begins.
	SessionID string
	Message   string
	// Money is the most that the run can use, also when the card of the team allows more.
	Money float64
}

// TeamNews is how such a run stands now.
type TeamNews struct {
	SessionID string
	Line      team.Line
}

// TeamDone is how such a run ended.
type TeamDone struct {
	TeamNews
	Turn    int
	EndedAt time.Time
	Report  string
	// Outcome says what became of the files: kept, dropped, stopped, no changes, or "".
	Outcome string
	// Strangers says that its lead read text of a stranger, or that nobody knows.
	Strangers bool
}

// GeneralPlan is a plan at work, as the page shows it.
type GeneralPlan struct {
	Rows []PlanRow `json:"rows"`
	// Money is the most that all teams can use together, and Spent what they used.
	Money float64 `json:"money"`
	Spent float64 `json:"spent"`
}

// PlanRow is one team of the plan.
type PlanRow struct {
	Team    string   `json:"team"`
	TeamID  int64    `json:"team_id"`
	Message string   `json:"message"`
	After   []string `json:"after,omitempty"`
	// SessionID is its conversation, or "" before it started.
	SessionID string   `json:"session_id"`
	State     RowState `json:"state"`
	// Why says what a row that did not end well waits for, or why.
	Why   string  `json:"why,omitempty"`
	Spent float64 `json:"spent"`
	// Backs counts how often it was sent back.
	Backs int `json:"backs,omitempty"`

	most   float64 // the money of its card
	before float64 // what its runs before this one used
	held   float64 // what is put aside for the run that works
}

// RowState is where a team of a plan stands.
type RowState string

const (
	RowWaits  RowState = "waits"  // for the files of another team, or for money
	RowQueued RowState = "queued" // two teams work already
	RowWorks  RowState = "works"
	RowAsks   RowState = "asks"   // the user has to answer in its conversation
	RowKept   RowState = "kept"   // over, and the user kept files
	RowDone   RowState = "done"   // over, without files to keep
	RowNo     RowState = "no"     // over, and the user kept nothing
	RowPaused RowState = "paused" // a limit, a stop, or a model that does not answer
	RowNever  RowState = "never"  // it did not start
)

func (s RowState) over() bool {
	return s != RowWaits && s != RowQueued && s != RowWorks && s != RowAsks
}

// good says that the next team can build on it.
func (s RowState) good() bool { return s == RowKept || s == RowDone }

type planPart struct {
	Team    string   `json:"team"`
	Message string   `json:"message"`
	After   []string `json:"after"`
}

func (g *general) planTools() []tools.Tool {
	return []tools.Tool{
		team.ReadTool("propose_plan", "Show the user a plan for the teams and ask once. After a yes the teams work, and this call ends when all of them ended. Each team asks the user itself whether to keep its files.",
			`{"type":"object","properties":{"teams":{"type":"array","minItems":1,"maxItems":8,"items":{"type":"object","properties":{"team":{"type":"string","description":"The name of the team."},"message":{"type":"string","description":"The whole message for that team. It does not know this talk or the other teams."},"after":{"type":"array","items":{"type":"string"},"description":"Teams of this plan whose files this one needs. It starts after the user kept them."}},"required":["team","message"],"additionalProperties":false}}},"required":["teams"],"additionalProperties":false}`,
			func(ctx context.Context, a struct {
				Teams []planPart `json:"teams"`
			}) (string, error) {
				return g.propose(ctx, a.Teams)
			}),
		team.ReadTool("send_back", "Send a team of the started plan back with a new message, when it is over and did not do what was asked. At most twice for each team, inside the money of the plan. This call ends when the team ended.",
			`{"type":"object","properties":{"team":{"type":"string"},"message":{"type":"string","description":"What is missing or wrong, and what to do."}},"required":["team","message"],"additionalProperties":false}`,
			func(ctx context.Context, a planPart) (string, error) {
				return g.sendBack(ctx, a)
			}),
	}
}

// message checks a text that goes to a team.
func (g *general) message(text string) (string, error) {
	text = strings.TrimSpace(redact.String(text))
	switch {
	case text == "" || utf8.RuneCountInString(text) > 4000:
		return "", errors.New("message is missing or longer than 4000 characters")
	case sandbox.Visible(text) != text:
		return "", errors.New("the message has characters that nobody can see; write it in plain text")
	}
	return text, complete(text)
}

// planned makes the rows of a plan.
func (g *general) planned(parts []planPart) ([]PlanRow, error) {
	if len(parts) == 0 || len(parts) > planParts {
		return nil, fmt.Errorf("a plan has 1 to %d teams", planParts)
	}
	rows := make([]PlanRow, len(parts))
	at := map[string]int{}
	for i, p := range parts {
		t, err := g.find(p.Team)
		if err != nil {
			return nil, err
		}
		if _, twice := at[t.Name]; twice {
			return nil, fmt.Errorf("%s stands twice in the plan; give it one message", t.Name)
		}
		if !t.ToGeneral {
			return nil, fmt.Errorf("%s reports to the user only, so it cannot be in a plan; offer a choice instead", t.Name)
		}
		card, err := StoredCard(t)
		if err != nil {
			return nil, err
		}
		text, err := g.message(p.Message)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", t.Name, err)
		}
		at[t.Name] = i
		rows[i] = PlanRow{Team: t.Name, TeamID: t.ID, Message: text, State: RowWaits, most: card.Limits.Money}
	}
	for i, p := range parts {
		for _, name := range p.After {
			t, err := g.find(name)
			if err != nil {
				return nil, err
			}
			if _, ok := at[t.Name]; !ok || t.Name == rows[i].Team {
				return nil, fmt.Errorf("%s waits for %s, which is no other team of this plan", rows[i].Team, t.Name)
			}
			if !slices.Contains(rows[i].After, t.Name) {
				rows[i].After = append(rows[i].After, t.Name)
			}
		}
	}
	// Whoever can start does. When somebody is left, they wait for each other.
	done := map[string]bool{}
	for range rows {
		for _, r := range rows {
			if !slices.ContainsFunc(r.After, func(name string) bool { return !done[name] }) {
				done[r.Team] = true
			}
		}
	}
	if len(done) < len(rows) {
		return nil, errors.New("teams of this plan wait for each other; nobody could start")
	}
	return rows, nil
}

// most is what a run of the rows can use, never more than the plan has left.
func (g *general) most(rows []PlanRow, left float64) float64 {
	sum := 0.0
	for _, r := range rows {
		sum += r.most
	}
	return min(sum, left)
}

const planNo = "The user said no. Nothing was started. Say that in one sentence and ask nothing."

func (g *general) propose(ctx context.Context, parts []planPart) (string, error) {
	if g.board.Plan != nil {
		return "", errors.New("a plan was started for this message already. Answer now, or send a team back with send_back")
	}
	if g.asked >= planAsks {
		return "", errors.New("the user saw enough plans. Answer in words and wait for the next message")
	}
	if g.asker == nil {
		return "", errors.New("nobody can say yes here, so nothing can be started")
	}
	rows, err := g.planned(parts)
	if err != nil {
		return "", err
	}
	all := g.run.Card.Limits.AllTeams
	card := interaction.TeamsPlan{Teams: g.most(rows, all), Lead: g.run.Card.Limits.Money}
	for _, r := range rows {
		card.Parts = append(card.Parts, interaction.TeamsPart{Team: r.Team, Message: r.Message, After: r.After, Money: min(r.most, all)})
	}
	g.asked++
	q := interaction.StartTeamsQuestion(card)
	a, err := g.asker.AskQuestion(ctx, q)
	if err != nil {
		return "", err
	}
	if a.Choice == interaction.ChoiceChange && !a.Cancelled {
		if text, err := q.ValidateText(a.Choice, a.Text); err == nil {
			return "Nothing was started. The user wants the plan changed. Call propose_plan again with the new plan, or answer when it is no plan any more. The user says: " + text, nil
		}
	}
	if a.Decision() != interaction.Approve {
		g.asked = planAsks
		return planNo, nil
	}
	g.board.Plan = &GeneralPlan{Rows: rows, Money: all}
	g.changed(nil)
	return g.work(ctx)
}

type planNews struct {
	row  int
	news TeamNews
	done *TeamDone
	err  error
}

// work starts every row that can start until nobody is left. The teams work at the same
// time; only this loop touches the board.
func (g *general) work(ctx context.Context) (string, error) {
	plan := g.board.Plan
	events := make(chan planNews)
	var last []int // the rows that ended here, in their order
	for {
		busy := 0
		for i := range plan.Rows {
			if r := &plan.Rows[i]; !r.State.over() && r.held > 0 {
				busy++
			}
		}
		for i := range plan.Rows {
			r := &plan.Rows[i]
			if r.State != RowWaits || r.held > 0 {
				continue
			}
			ready, never := g.ready(r)
			switch {
			case ctx.Err() != nil:
				r.State, r.Why = RowNever, "You stopped the plan."
			case never != "":
				r.State, r.Why = RowNever, never
			case !ready:
			default:
				left := plan.Money - g.used()
				if left < min(r.most, plan.Money) && busy > 0 {
					r.Why = "Waits until it is clear how much money is left."
					continue
				}
				if left < leastMoney {
					r.State, r.Why = RowNever, "The money for all teams is used up."
					break
				}
				busy++
				r.State, r.Why, r.held = RowWorks, "", min(r.most, left)
				g.start(ctx, i, events)
			}
			if r.State == RowNever {
				last = append(last, i)
			}
		}
		g.changed(nil)
		if busy == 0 {
			if !slices.ContainsFunc(plan.Rows, func(r PlanRow) bool { return !r.State.over() }) {
				break
			}
			continue // a row that did not start can be what another one waits for
		}
		if i, over := g.hears(<-events); over {
			last = append(last, i)
		}
	}
	return g.ended(last), ctx.Err()
}

// ready says whether the teams before this one did what it needs, or why it never can start.
func (g *general) ready(r *PlanRow) (ready bool, never string) {
	ready = true
	for _, name := range r.After {
		for _, before := range g.board.Plan.Rows {
			switch {
			case before.Team != name:
			case before.State.good():
			case !before.State.over():
				ready = false
			case before.State == RowNo:
				return false, "The files of " + name + " were not kept."
			default:
				return false, name + " did not finish."
			}
		}
	}
	return ready, ""
}

// used is what the teams used, and what is put aside for those at work.
func (g *general) used() float64 {
	sum := 0.0
	for _, r := range g.board.Plan.Rows {
		sum += max(r.Spent, r.before+r.held)
	}
	return sum
}

func (g *general) start(ctx context.Context, i int, events chan<- planNews) {
	r := g.board.Plan.Rows[i]
	order := TeamOrder{TeamID: r.TeamID, SessionID: r.SessionID, Message: r.Message, Money: r.held}
	go func() {
		done, err := g.run.Start(ctx, order, func(n TeamNews) { events <- planNews{row: i, news: n} })
		events <- planNews{row: i, done: &done, err: err}
	}()
}

// hears books what a team did, and reports the end of its run.
func (g *general) hears(n planNews) (row int, over bool) {
	plan := g.board.Plan
	r := &plan.Rows[n.row]
	if n.done != nil {
		n.news = n.done.TeamNews
	}
	if n.news.SessionID != "" {
		r.SessionID = n.news.SessionID
	}
	line := n.news.Line
	r.Spent = r.before + line.Spent
	switch {
	case n.done == nil && line.Asks != "":
		r.State = RowAsks
	case n.done == nil && line.State == team.RunQueued:
		r.State = RowQueued
	case n.done == nil:
		r.State = RowWorks
	case n.err != nil:
		r.State, r.Why = RowPaused, redact.String(n.err.Error())
		if r.SessionID == "" {
			r.State = RowNever
		}
	case line.State != team.RunOver:
		r.State, r.Why = RowPaused, line.Why
	case n.done.Outcome == "kept":
		r.State = RowKept
	case n.done.Outcome == "dropped" || n.done.Outcome == "stopped":
		r.State = RowNo
	default:
		r.State = RowDone
	}
	if n.done != nil {
		r.before, r.held = r.Spent, 0
		if n.done.Report != "" {
			g.read(GeneralReport{Team: r.Team, SessionID: r.SessionID, Turn: n.done.Turn, Title: session.AutoTitle(r.Message), EndedAt: n.done.EndedAt}, n.done.Strangers)
			g.told(r.Team, team.Fence(r.Team+", "+n.done.EndedAt.Format("2006-01-02 15:04"), n.done.Report))
		}
	}
	plan.Spent, g.board.Line.Working = 0, 0
	for _, one := range plan.Rows {
		plan.Spent += one.Spent
		if one.held > 0 {
			g.board.Line.Working++
		}
	}
	return n.row, n.done != nil
}

// told keeps the newest report of a team for the answer of the tool.
func (g *general) told(name, report string) {
	if g.said == nil {
		g.said = map[string]string{}
	}
	g.said[name] = report
}

// ended tells the general lead what became of the rows.
func (g *general) ended(rows []int) string {
	plan := g.board.Plan
	var out []string
	for _, i := range rows {
		r := plan.Rows[i]
		what := map[RowState]string{
			RowKept: "is over, and the user kept its files", RowDone: "is over, with nothing to keep", RowNo: "is over, and the user did not keep its files",
			RowPaused: "did not finish, and the user can go on with it in its conversation", RowNever: "was not started",
		}[r.State]
		line := fmt.Sprintf("%s %s. It used $%.2f.", r.Team, what, r.Spent)
		if r.Why != "" {
			line += " Why: " + r.Why
		}
		out = append(out, line)
		if said := g.said[r.Team]; said != "" {
			out = append(out, said)
		}
	}
	return strings.Join(append(out, fmt.Sprintf("All teams used $%.2f of $%.2f.", plan.Spent, plan.Money)), "\n")
}

// sendBack gives a team that is over one more run in the same conversation.
func (g *general) sendBack(ctx context.Context, a planPart) (string, error) {
	plan := g.board.Plan
	if plan == nil {
		return "", errors.New("no plan was started for this message. Use propose_plan")
	}
	t, err := g.find(a.Team)
	if err != nil {
		return "", err
	}
	i := slices.IndexFunc(plan.Rows, func(r PlanRow) bool { return r.TeamID == t.ID })
	if i < 0 {
		return "", fmt.Errorf("%s is not in the plan that the user agreed to. The user can send it a message", t.Name)
	}
	r := &plan.Rows[i]
	text, err := g.message(a.Message)
	switch {
	case err != nil:
		return "", err
	case r.State == RowNo:
		return "", fmt.Errorf("the user did not keep the files of %s. Do not try again, and say what the user can do", t.Name)
	case !r.State.good():
		return "", fmt.Errorf("%s did not finish. The user can go on with it in its conversation", t.Name)
	case r.Backs >= planBacks:
		return "", fmt.Errorf("%s was sent back %d times. Say what is still missing", t.Name, planBacks)
	}
	left := plan.Money - g.used()
	if left < leastMoney {
		return "", errors.New("the money for all teams is used up. Say what is still missing")
	}
	money := min(r.most, left)
	// A report can carry words of a stranger. Then a message that the user did not see
	// could bring them to a team that can reach the outside.
	if g.board.Strangers {
		ans, err := g.asker.AskQuestion(ctx, interaction.StartTeamsQuestion(interaction.TeamsPlan{Back: true, Teams: money, Lead: g.run.Card.Limits.Money,
			Parts: []interaction.TeamsPart{{Team: r.Team, Message: text, Money: money}}}))
		if err != nil {
			return "", err
		}
		if ans.Decision() != interaction.Approve {
			return "The user said no. " + r.Team + " was not sent back. Answer now.", nil
		}
	}
	r.Message, r.After, r.State, r.held = text, nil, RowWorks, money
	r.Backs++
	delete(g.said, r.Team)
	events := make(chan planNews)
	g.start(ctx, i, events)
	g.changed(nil)
	for {
		_, over := g.hears(<-events)
		g.changed(nil)
		if over {
			return g.ended([]int{i}), ctx.Err()
		}
	}
}
