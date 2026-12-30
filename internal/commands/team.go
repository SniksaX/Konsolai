package commands

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/team"
	"github.com/SniksaX/Konsolai/internal/turn"
	"github.com/SniksaX/Konsolai/internal/ui"
)

const teamUsage = `usage: /team lists the teams and the open runs
       /team <card> <job> lets that team do a job, or goes on with its open run
       /team drop <card> throws the open run of a card away`

// runTeam is the terminal's way to a team, see docs/design/teams.md.
func runTeam(ctx context.Context, env *Env, args []string) int {
	fail := func(text string, code int) int {
		fmt.Fprintln(env.errw(), "konsolai:", text)
		return code
	}
	project := projectRoot(env.Cwd)
	switch {
	case len(args) == 0:
		return listTeams(ctx, env, project)
	case args[0] == "drop":
		// Also with the setting off: what is left can always go.
		if len(args) != 2 || !cardName(args[1]) {
			fmt.Fprintln(env.errw(), teamUsage)
			return 2
		}
		switch err := team.Drop(turn.TeamRunDir(project, args[1])); {
		case errors.Is(err, os.ErrNotExist):
			return fail("the team "+args[1]+" has no open run in this project", 1)
		case err != nil:
			return fail(strings.TrimPrefix(err.Error(), "team: "), 1)
		}
		fmt.Fprintln(env.out(), "thrown away: the open run of the team "+args[1])
		return 0
	case !teamsOn(env):
		return fail("teams are off; /set team on offers them", 1)
	case env.Runner == nil:
		return fail("a team works only in the terminal", 1)
	}
	card, both, err := findCard(ctx, env, args[0], project)
	if err != nil {
		return fail(err.Error(), 1)
	}
	if both {
		fmt.Fprintf(env.out(), "%s is in your cards and in the page; the file counts\n", args[0])
	}
	text := strings.TrimSpace(strings.Join(args[1:], " "))
	if text == "" {
		fmt.Fprintln(env.errw(), teamUsage)
		return 2
	}
	return teamTurn(ctx, env, turn.Request{Text: text, Team: &turn.TeamRun{Card: card}, Yes: env.Yes, Attended: env.InRepl, Plain: env.Plain, Cwd: env.Cwd, KeepOpen: env.InRepl})
}

// teamTurn runs in the session that is open. After Ctrl+C the user is still asked
// about the work so far, as in every turn.
func teamTurn(ctx context.Context, env *Env, req turn.Request) int {
	if env.CurrentSession != nil {
		req.ResumeSession = env.CurrentSession()
	}
	req.New = req.ResumeSession == ""
	work, cancel := ui.InterruptContext(ctx)
	defer func() { cancel() }()
	req.AfterStop = func(atQuestion bool) (context.Context, bool) {
		if atQuestion || ctx.Err() != nil {
			return nil, false
		}
		cancel()
		work, cancel = ui.InterruptContext(ctx)
		return work, true
	}
	res := env.Runner.RunTurn(work, req)
	if env.OnSession != nil && res.SessionID != "" {
		env.OnSession(res.SessionID) // the next message can ask about the work
	}
	return res.ExitCode
}

func teamsOn(env *Env) bool {
	if env.ConfigSvc != nil {
		if snap := env.ConfigSvc.Snapshot(); snap.Name != "" {
			return snap.Agent.Team
		}
	}
	return env.Profile.Agent.Team
}

func cardName(s string) bool { return s != "" && s == filepath.Base(s) && !strings.HasPrefix(s, ".") }

// readCard reads a card from the user's own folder. A card in the project could come
// from somebody else, or from a model that works there, so it does not count.
func readCard(name, project string) (team.Card, error) {
	if !cardName(name) {
		return team.Card{}, fmt.Errorf("%q is no name of a team card", name)
	}
	file := filepath.Join(config.TeamCardsDir(), name+".yaml")
	real, err := filepath.EvalSymlinks(file)
	if errors.Is(err, os.ErrNotExist) {
		return team.Card{}, fmt.Errorf("there is no team card %s; /team lists them", name)
	} else if err != nil {
		return team.Card{}, err
	}
	if rel, err := filepath.Rel(project, real); err != nil || filepath.IsLocal(rel) {
		return team.Card{}, fmt.Errorf("the team card %s lies in the project, so it does not count: whoever changes the project could change the limits", name)
	}
	text, err := os.ReadFile(real)
	if err != nil {
		return team.Card{}, err
	}
	card, err := team.ParseCard(text)
	if err == nil && card.Name != name {
		err = fmt.Errorf("team card: the file is %s.yaml and the name in it is %s", name, card.Name)
	}
	if err == nil && name == "drop" {
		err = errors.New("team card: drop is a word of the command; choose another name")
	}
	return card, err
}

// findCard takes the card of the file, and otherwise the one of the database. both says
// that there are two with this name.
func findCard(ctx context.Context, env *Env, name, project string) (card team.Card, both bool, err error) {
	stored, serr := storedCards(ctx, env, project)
	at := slices.IndexFunc(stored, func(c team.Card) bool { return c.Name == name })
	if at < 0 || slices.Contains(cardNames(), name) {
		card, err = readCard(name, project)
		if err != nil && serr != nil && !slices.Contains(cardNames(), name) {
			err = fmt.Errorf("%w; the teams of the page could not be read: %v", err, serr)
		}
		return card, at >= 0, err
	}
	card = stored[at]
	return card, false, card.Check(turn.TeamKnown(env.Profile, false))
}

// storedCards are the teams of the page for this project. The general lead does no job.
func storedCards(ctx context.Context, env *Env, project string) ([]team.Card, error) {
	if env.Mem == nil {
		return nil, nil
	}
	teams, err := session.Teams(env.Mem.Service())
	if err != nil {
		return nil, nil // without a database there are none
	}
	projects, err := session.Projects(env.Mem.Service())
	if err != nil {
		return nil, nil
	}
	ps, err := projects.SharedProjects(ctx, env.Profile.Name)
	if err != nil {
		return nil, err
	}
	at := slices.IndexFunc(ps, func(p store.SharedProject) bool { return p.Folder == project })
	if at < 0 {
		return nil, nil
	}
	all, err := teams.Teams(ctx, env.Profile.Name)
	if err != nil {
		return nil, err
	}
	var out []team.Card
	for _, t := range all {
		if t.General || t.ProjectID != ps[at].ID {
			continue
		}
		card, err := turn.StoredCard(t)
		if err != nil {
			return nil, err
		}
		// Two names that people read can have the same short one.
		base := card.Name
		for n := 2; slices.ContainsFunc(out, func(c team.Card) bool { return c.Name == card.Name }) || card.Name == "drop"; n++ {
			card.Name = fmt.Sprintf("%s-%d", base, n)
		}
		out = append(out, card)
	}
	return out, nil
}

func cardLine(card team.Card) string {
	var who []string
	for _, w := range card.Workers {
		who = append(who, w.Name)
	}
	return fmt.Sprintf("%s: %s (workers %s; at most $%.2f)", card.Name, clipTask(card.Goal), strings.Join(who, ", "), card.Limits.Money)
}

func listTeams(ctx context.Context, env *Env, project string) int {
	out := env.out()
	if !teamsOn(env) {
		fmt.Fprintln(out, "teams are off; /set team on offers them")
	}
	names := cardNames()
	stored, err := storedCards(ctx, env, project)
	if err != nil {
		fmt.Fprintln(out, "the teams of the page could not be read:", err)
	}
	if len(names)+len(stored) == 0 {
		fmt.Fprintln(out, "no teams for this project; make one in the page, or put a card in", config.TeamCardsDir())
	}
	for _, name := range names {
		card, err := readCard(name, project)
		if err != nil {
			fmt.Fprintf(out, "%s: %s\n", name, strings.TrimPrefix(err.Error(), "team card: "))
			continue
		}
		fmt.Fprintln(out, cardLine(card))
	}
	for _, card := range stored {
		if slices.Contains(names, card.Name) {
			fmt.Fprintf(out, "%s: a team of the page has this name too; the file counts\n", card.Name)
			continue
		}
		fmt.Fprintln(out, cardLine(card)+", from the page")
	}
	for _, run := range team.Runs(turn.TeamRunsDir(project)) {
		state := "paused"
		if run.Open {
			state = "open in a Konsolai now"
		}
		spent, count := 0.0, map[team.Status]int{}
		for _, v := range run.State.Spent {
			spent += v
		}
		for _, k := range run.State.Tasks {
			count[k.Status]++
		}
		fmt.Fprintf(out, "open run of %s here: %s, %d of %d tasks joined, $%.2f used\n", run.State.Card.Name, state, count[team.Joined], len(run.State.Tasks), spent)
	}
	return 0
}

func cardNames() []string {
	files, _ := filepath.Glob(filepath.Join(config.TeamCardsDir(), "*.yaml"))
	var out []string
	for _, f := range files {
		out = append(out, strings.TrimSuffix(filepath.Base(f), ".yaml"))
	}
	return out
}

func teamTree(env *Env) []Choice {
	drop := Choice{Value: "drop", Description: "throw the open run of a card away"}
	var out []Choice
	names := cardNames()
	if env != nil {
		stored, _ := storedCards(context.Background(), env, projectRoot(env.Cwd))
		for _, card := range stored {
			if !slices.Contains(names, card.Name) {
				names = append(names, card.Name)
			}
		}
	}
	for _, name := range names {
		out = append(out, Choice{Value: name, Description: "let this team do a job", Next: []Choice{{
			Terminal: true, Description: "what the team should do", FreeText: &FreeText{Placeholder: "<job>", Validate: nonEmpty},
		}}})
	}
	if env != nil {
		for _, run := range team.Runs(turn.TeamRunsDir(projectRoot(env.Cwd))) {
			drop.Next = append(drop.Next, Choice{Value: run.State.Card.Name, Description: "its open run in this project", Terminal: true})
		}
	}
	if len(drop.Next) > 0 {
		out = append(out, drop)
	}
	return out
}
