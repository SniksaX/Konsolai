package commands

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/team"
	"github.com/SniksaX/Konsolai/internal/turn"
	"github.com/SniksaX/Konsolai/internal/ui"
)

const teamUsage = `usage: /team lists the cards and the open runs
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
		return listTeams(env, project)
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
	card, err := readCard(args[0], project)
	if err != nil {
		return fail(err.Error(), 1)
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

func listTeams(env *Env, project string) int {
	out := env.out()
	if !teamsOn(env) {
		fmt.Fprintln(out, "teams are off; /set team on offers them")
	}
	names := cardNames()
	if len(names) == 0 {
		fmt.Fprintln(out, "no team cards; put them in", config.TeamCardsDir())
	}
	for _, name := range names {
		card, err := readCard(name, project)
		if err != nil {
			fmt.Fprintf(out, "%s: %s\n", name, strings.TrimPrefix(err.Error(), "team card: "))
			continue
		}
		var who []string
		for _, w := range card.Workers {
			who = append(who, w.Name)
		}
		fmt.Fprintf(out, "%s: %s (workers %s; at most $%.2f)\n", name, clipTask(card.Goal), strings.Join(who, ", "), card.Limits.Money)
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
	for _, name := range cardNames() {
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
