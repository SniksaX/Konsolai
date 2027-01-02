package store

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/SniksaX/Konsolai/internal/redact"
)

var (
	ErrNoTeam        = errors.New("store: no such team")
	ErrTeamNameTaken = errors.New("store: another team of the project has this name")
	ErrGeneralTaken  = errors.New("store: the project has a general lead")
	// ErrTeamChanged is a team that is not what the caller saw any more.
	ErrTeamChanged = errors.New("store: the team was changed meanwhile")
	// ErrTeamStarted is a team that has conversations, so it stays in its project.
	ErrTeamStarted = errors.New("store: the team has conversations")
)

// ProjectTeamsError refuses to delete a project that has teams.
type ProjectTeamsError struct{ Names []string }

func (e *ProjectTeamsError) Error() string {
	return "store: the project has teams: " + strings.Join(e.Names, ", ")
}

// Team is a stored team card (migration 0027).
type Team struct {
	ID      int64
	Profile string
	// ProjectID is 0 for a team without a project.
	ProjectID int64
	// General marks the general lead of a project, which has no workers.
	General bool
	// ToGeneral says that its reports go to the general lead too.
	ToGeneral bool
	Name      string
	// Card is a team.Card as JSON.
	Card      []byte
	UpdatedAt time.Time
	// Sessions counts its conversations.
	Sessions int
}

// TeamRun is what a team did in one turn of a session.
type TeamRun struct {
	SessionID string
	// Turn counts the messages of the user in the session, from 1.
	Turn   int
	Status string
	// State is a team.Board as JSON, without file contents.
	State     []byte
	Report    string
	StartedAt time.Time
	EndedAt   *time.Time
}

// TeamSession is a conversation of a team with the short line about its last
// run.
type TeamSession struct {
	Session
	// Run has no State, only Line.
	Run TeamRun
	// Line is the field "line" of the state, or nil without a run.
	Line []byte
}

// TeamReport is the report of one run and where it comes from.
type TeamReport struct {
	Team      string
	SessionID string
	Title     string
	Turn      int
	Report    string
	EndedAt   time.Time
}

const teamColumns = `t.id, t.profile, COALESCE(t.project_id, 0), t.general, t.to_general, t.name, t.card, t.updated_at,
	(SELECT count(*) FROM sessions s WHERE s.team_id = t.id)`

func scanTeam(row pgx.Row) (Team, error) {
	var t Team
	err := row.Scan(&t.ID, &t.Profile, &t.ProjectID, &t.General, &t.ToGeneral, &t.Name, &t.Card, &t.UpdatedAt, &t.Sessions)
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrNoTeam
	}
	return t, err
}

// Teams lists the teams of a profile over all projects: the general leads
// first, then by name.
func (s *Store) Teams(ctx context.Context, profile string) ([]Team, error) {
	var out []Team
	err := s.sharedTx(ctx, "teams", func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT `+teamColumns+` FROM teams t WHERE t.profile = $1
			ORDER BY t.general DESC, lower(t.name), t.id`, profile)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			t, err := scanTeam(rows)
			if err != nil {
				return err
			}
			out = append(out, t)
		}
		return rows.Err()
	})
	return out, err
}

func teamByID(ctx context.Context, tx pgx.Tx, profile string, id int64) (Team, error) {
	return scanTeam(tx.QueryRow(ctx, `SELECT `+teamColumns+` FROM teams t WHERE t.profile = $1 AND t.id = $2`, profile, id))
}

// Team returns one team, or ErrNoTeam.
func (s *Store) Team(ctx context.Context, profile string, id int64) (t Team, err error) {
	err = s.sharedTx(ctx, "team", func(ctx context.Context, tx pgx.Tx) error {
		t, err = teamByID(ctx, tx, profile, id)
		return err
	})
	return t, err
}

// CreateTeam stores a new team.
func (s *Store) CreateTeam(ctx context.Context, t Team) (out Team, err error) {
	err = s.sharedTx(ctx, "create team", func(ctx context.Context, tx pgx.Tx) error {
		if t.ProjectID != 0 {
			if _, err := sharedByID(ctx, tx, t.Profile, t.ProjectID); err != nil {
				return err
			}
		}
		var id int64
		if err := tx.QueryRow(ctx, `
			INSERT INTO teams (profile, project_id, general, to_general, name, card)
			VALUES ($1, NULLIF($2::bigint, 0), $3, $4, $5, $6::jsonb) RETURNING id`,
			t.Profile, t.ProjectID, t.General, t.ToGeneral, redact.String(t.Name), string(redact.JSON(t.Card))).Scan(&id); err != nil {
			return err
		}
		out, err = teamByID(ctx, tx, t.Profile, id)
		return err
	})
	return out, err
}

// UpdateTeam writes the name, the card, ToGeneral and the project of a team. Only one
// without a conversation can go to another project, or it is ErrTeamStarted. saw is the
// UpdatedAt that the caller saw; ErrTeamChanged is another one.
func (s *Store) UpdateTeam(ctx context.Context, t Team, saw time.Time) (out Team, err error) {
	err = s.sharedTx(ctx, "change team", func(ctx context.Context, tx pgx.Tx) error {
		// The lock keeps a new conversation out.
		var at int64
		var started bool
		err := tx.QueryRow(ctx, `SELECT COALESCE(project_id, 0) FROM teams WHERE profile = $1 AND id = $2 FOR UPDATE`, t.Profile, t.ID).Scan(&at)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNoTeam
		}
		if err == nil && at != t.ProjectID {
			if err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM sessions WHERE team_id = $1)`, t.ID).Scan(&started); err == nil && started {
				err = ErrTeamStarted
			}
			if err == nil && t.ProjectID != 0 {
				_, err = sharedByID(ctx, tx, t.Profile, t.ProjectID)
			}
		}
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `
			UPDATE teams SET name = $4, card = $5::jsonb, to_general = $6, project_id = NULLIF($7::bigint, 0), updated_at = clock_timestamp()
			WHERE profile = $1 AND id = $2 AND updated_at = $3`,
			t.Profile, t.ID, saw, redact.String(t.Name), string(redact.JSON(t.Card)), t.ToGeneral, t.ProjectID)
		if err != nil {
			return err
		}
		out, err = teamByID(ctx, tx, t.Profile, t.ID)
		if err == nil && tag.RowsAffected() == 0 {
			err = ErrTeamChanged
		}
		return err
	})
	return out, err
}

// DeleteTeam deletes a team and its conversations, as DeleteSessionHistory
// does, and returns their ids.
func (s *Store) DeleteTeam(ctx context.Context, profile string, id int64) (sessions []string, err error) {
	err = s.sharedTx(ctx, "delete team", func(ctx context.Context, tx pgx.Tx) error {
		// The lock keeps a new conversation out until the team is gone.
		var locked int64
		err := tx.QueryRow(ctx, `SELECT id FROM teams WHERE profile = $1 AND id = $2 FOR UPDATE`, profile, id).Scan(&locked)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNoTeam
		}
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT id::text FROM sessions WHERE team_id = $1 FOR UPDATE`, id)
		if err != nil {
			return err
		}
		if sessions, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
			return err
		}
		if err := deleteSessionChunks(ctx, tx, sessions); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM sessions WHERE team_id = $1`, id); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `DELETE FROM teams WHERE id = $1`, id)
		return err
	})
	if err != nil {
		return nil, err
	}
	deletePictures(sessions...)
	return sessions, nil
}

// TeamSessions lists the conversations of the teams of a profile, the last used
// first.
func (s *Store) TeamSessions(ctx context.Context, profile string, limit int) ([]TeamSession, error) {
	var out []TeamSession
	err := s.sharedTx(ctx, "conversations of teams", func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT s.id::text, s.kind, s.profile, s.project_id, s.cwd, s.mode, s.model, s.title, s.status, s.started_at,
				s.last_activity_at, s.ended_at, COALESCE(s.approval_mode, 'ask'), COALESCE(s.last_reason, ''), s.team_id,
				COALESCE(r.turn_id, 0), COALESCE(r.status, ''), COALESCE(r.started_at, s.started_at), r.ended_at, r.line
			FROM sessions s LEFT JOIN LATERAL (
				SELECT turn_id, status, started_at, ended_at, state->'line' AS line FROM team_runs
				WHERE session_id = s.id ORDER BY turn_id DESC LIMIT 1
			) r ON true
			WHERE s.profile = $1 AND s.team_id IS NOT NULL
			ORDER BY s.last_activity_at DESC, s.id LIMIT $2`, profile, limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var one TeamSession
			if err := rows.Scan(&one.ID, &one.Kind, &one.Profile, &one.ProjectID, &one.CWD, &one.Mode, &one.Model, &one.Title, &one.Status, &one.StartedAt,
				&one.LastActivity, &one.EndedAt, &one.ApprovalMode, &one.LastReason, &one.TeamID,
				&one.Run.Turn, &one.Run.Status, &one.Run.StartedAt, &one.Run.EndedAt, &one.Line); err != nil {
				return err
			}
			one.Run.SessionID = one.ID
			out = append(out, one)
		}
		return rows.Err()
	})
	return out, err
}

// SetTeamRun stores what a team did in one turn so far. StartedAt counts only
// for the first write.
func (s *Store) SetTeamRun(ctx context.Context, run TeamRun) error {
	return s.sharedTx(ctx, "team run", func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO team_runs (session_id, turn_id, status, state, report, started_at, ended_at)
			VALUES ($1::uuid, $2, $3, $4::jsonb, $5, $6, $7)
			ON CONFLICT (session_id, turn_id) DO UPDATE SET
				status = EXCLUDED.status, state = EXCLUDED.state, report = EXCLUDED.report, ended_at = EXCLUDED.ended_at`,
			run.SessionID, run.Turn, run.Status, string(redact.JSON(storableJSON(run.State))), redact.String(storable(run.Report)), run.StartedAt, run.EndedAt)
		return err
	})
}

// TeamRuns lists the runs of one session, the oldest first.
func (s *Store) TeamRuns(ctx context.Context, sessionID string) ([]TeamRun, error) {
	var out []TeamRun
	err := s.sharedTx(ctx, "team runs", func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT session_id::text, turn_id, status, state, report, started_at, ended_at
			FROM team_runs WHERE session_id::text = $1 ORDER BY turn_id`, sessionID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r TeamRun
			if err := rows.Scan(&r.SessionID, &r.Turn, &r.Status, &r.State, &r.Report, &r.StartedAt, &r.EndedAt); err != nil {
				return err
			}
			out = append(out, r)
		}
		return rows.Err()
	})
	return out, err
}

// TeamReports lists the reports that go to the general lead of a project (0 is
// no project), the newest first: of every team the last one, or with a name the
// last ones of that team.
func (s *Store) TeamReports(ctx context.Context, profile string, projectID int64, name string, limit int) ([]TeamReport, error) {
	var out []TeamReport
	err := s.sharedTx(ctx, "reports of teams", func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT name, id, title, turn_id, report, ended_at FROM (
				SELECT t.name, s.id::text, s.title, r.turn_id, r.report, r.ended_at,
					row_number() OVER (PARTITION BY t.id ORDER BY r.ended_at DESC, r.id DESC) AS nth
				FROM teams t JOIN sessions s ON s.team_id = t.id JOIN team_runs r ON r.session_id = s.id
				WHERE t.profile = $1 AND COALESCE(t.project_id, 0) = $2 AND t.to_general AND NOT t.general
					AND r.report <> '' AND r.ended_at IS NOT NULL AND ($3 = '' OR lower(t.name) = lower($3))
			) one WHERE $3 <> '' OR nth = 1
			ORDER BY ended_at DESC LIMIT $4`, profile, projectID, name, limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r TeamReport
			if err := rows.Scan(&r.Team, &r.SessionID, &r.Title, &r.Turn, &r.Report, &r.EndedAt); err != nil {
				return err
			}
			out = append(out, r)
		}
		return rows.Err()
	})
	return out, err
}

// GeneralOf is the conversation of a general lead that follows this conversation of a team:
// the one from which the user or a plan began it, or else the last used one of the general
// lead to which the team reports. It is "" without one.
func (s *Store) GeneralOf(ctx context.Context, profile, sessionID string) (id string, err error) {
	err = s.sharedTx(ctx, "general lead of a conversation", func(ctx context.Context, tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `
			SELECT s.id::text FROM team_runs r JOIN sessions s ON s.id = r.session_id JOIN teams t ON t.id = s.team_id
				CROSS JOIN LATERAL (SELECT jsonb_build_array(jsonb_build_object('session_id', $2::text)) AS one) w
			WHERE t.profile = $1 AND t.general AND (r.state->'sent' @> w.one OR r.state->'plan'->'rows' @> w.one)
			ORDER BY r.id DESC LIMIT 1`, profile, sessionID).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			err = tx.QueryRow(ctx, `
				SELECT g.id::text FROM sessions s JOIN teams t ON t.id = s.team_id
					JOIN teams l ON l.profile = t.profile AND l.general AND COALESCE(l.project_id, 0) = COALESCE(t.project_id, 0)
					JOIN sessions g ON g.team_id = l.id
				WHERE s.id::text = $2 AND t.profile = $1 AND t.to_general AND NOT t.general
				ORDER BY g.last_activity_at DESC, g.id LIMIT 1`, profile, sessionID).Scan(&id)
		}
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	})
	return id, err
}

// teamsOfProject lists the names of the teams of a project, the general lead
// included.
func teamsOfProject(ctx context.Context, tx pgx.Tx, profile string, id int64) ([]string, error) {
	rows, err := tx.Query(ctx, `SELECT name FROM teams WHERE profile = $1 AND project_id = $2 ORDER BY general DESC, lower(name)`, profile, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}
