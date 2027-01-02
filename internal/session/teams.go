package session

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/SniksaX/Konsolai/internal/store"
)

// ErrNoTeams is for the user.
var ErrNoTeams = errors.New("Teams need a database. Set one in a terminal with konsolai /set database, then start Konsolai again. docs/install.md shows how, under Keep your sessions.")

// TeamsService is the optional extension for teams. Only a database keeps them,
// so Memory does not have it.
type TeamsService interface {
	Teams(ctx context.Context, profile string) ([]store.Team, error)
	Team(ctx context.Context, profile string, id int64) (store.Team, error)
	// CreateTeam and UpdateTeam store a card that the caller has checked.
	CreateTeam(ctx context.Context, t store.Team) (store.Team, error)
	UpdateTeam(ctx context.Context, t store.Team, saw time.Time) (store.Team, error)
	// DeleteTeam returns the ids of the conversations that went with it.
	DeleteTeam(ctx context.Context, profile string, id int64) ([]string, error)
	TeamSessions(ctx context.Context, profile string, limit int) ([]store.TeamSession, error)
	SetTeamRun(ctx context.Context, run store.TeamRun) error
	TeamRuns(ctx context.Context, sessionID string) ([]store.TeamRun, error)
	TeamReports(ctx context.Context, profile string, projectID int64, name string, limit int) ([]store.TeamReport, error)
	// GeneralOf is the conversation of the general lead that follows this one, or "".
	GeneralOf(ctx context.Context, profile, sessionID string) (string, error)
}

// Teams returns the teams of a service, or ErrNoTeams.
func Teams(svc Service) (TeamsService, error) {
	if t, ok := svc.(TeamsService); ok && t != nil {
		return t, nil
	}
	return nil, ErrNoTeams
}

// TeamErrorText is an error of TeamsService in words for the user, or "" for one
// that is not the user's.
func TeamErrorText(err error) string {
	switch {
	case errors.Is(err, ErrNoTeams):
		return ErrNoTeams.Error()
	case errors.Is(err, store.ErrNoTeam):
		return "There is no such team."
	case errors.Is(err, store.ErrTeamNameTaken):
		return "Another team of this project has this name."
	case errors.Is(err, store.ErrGeneralTaken):
		return "This project has a general lead already."
	case errors.Is(err, store.ErrTeamStarted):
		return "This team has conversations, so it stays in its project. Copy it to another project."
	case errors.Is(err, store.ErrTeamChanged):
		return "This team was changed somewhere else meanwhile."
	}
	return ProjectErrorText(err)
}

// projectTeams says which teams keep a project from being deleted.
func projectTeams(e *store.ProjectTeamsError) string {
	if len(e.Names) == 1 {
		return "This project has a team. Delete it first: " + e.Names[0] + "."
	}
	return "This project has teams. Delete them first: " + strings.Join(e.Names, ", ") + "."
}

func (p *Postgres) Teams(ctx context.Context, profile string) ([]store.Team, error) {
	s, err := p.store()
	if err != nil {
		return nil, err
	}
	return s.Teams(ctx, profile)
}

func (p *Postgres) Team(ctx context.Context, profile string, id int64) (store.Team, error) {
	s, err := p.store()
	if err != nil {
		return store.Team{}, err
	}
	return s.Team(ctx, profile, id)
}

func (p *Postgres) CreateTeam(ctx context.Context, t store.Team) (store.Team, error) {
	s, err := p.store()
	if err != nil {
		return store.Team{}, err
	}
	return s.CreateTeam(ctx, t)
}

func (p *Postgres) UpdateTeam(ctx context.Context, t store.Team, saw time.Time) (store.Team, error) {
	s, err := p.store()
	if err != nil {
		return store.Team{}, err
	}
	return s.UpdateTeam(ctx, t, saw)
}

func (p *Postgres) DeleteTeam(ctx context.Context, profile string, id int64) ([]string, error) {
	s, err := p.store()
	if err != nil {
		return nil, err
	}
	return s.DeleteTeam(ctx, profile, id)
}

func (p *Postgres) TeamSessions(ctx context.Context, profile string, limit int) ([]store.TeamSession, error) {
	s, err := p.store()
	if err != nil {
		return nil, err
	}
	return s.TeamSessions(ctx, profile, limit)
}

func (p *Postgres) SetTeamRun(ctx context.Context, run store.TeamRun) error {
	s, err := p.store()
	if err != nil {
		return err
	}
	return s.SetTeamRun(ctx, run)
}

func (p *Postgres) TeamRuns(ctx context.Context, sessionID string) ([]store.TeamRun, error) {
	s, err := p.store()
	if err != nil {
		return nil, err
	}
	return s.TeamRuns(ctx, sessionID)
}

func (p *Postgres) TeamReports(ctx context.Context, profile string, projectID int64, name string, limit int) ([]store.TeamReport, error) {
	s, err := p.store()
	if err != nil {
		return nil, err
	}
	return s.TeamReports(ctx, profile, projectID, name, limit)
}

func (p *Postgres) GeneralOf(ctx context.Context, profile, sessionID string) (string, error) {
	s, err := p.store()
	if err != nil {
		return "", err
	}
	return s.GeneralOf(ctx, profile, sessionID)
}
