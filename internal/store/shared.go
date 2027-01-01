package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/SniksaX/Konsolai/internal/redact"
)

// The kinds of a shared file.
const (
	SharedText    = "text"
	SharedPicture = "picture"
)

// The most that one project can hold.
const (
	MaxSharedFiles = 100
	MaxSharedBytes = 50 << 20
	// MaxSharedRules is for all notes together, in characters.
	MaxSharedRules = 8000
)

var (
	ErrNoSharedProject   = errors.New("store: no such project")
	ErrNoSharedFile      = errors.New("store: no such shared file")
	ErrSharedNameTaken   = errors.New("store: another project has this name")
	ErrSharedFolderTaken = errors.New("store: another project has this folder")
	// ErrSharedFull is a file that does not fit under MaxSharedFiles and
	// MaxSharedBytes.
	ErrSharedFull = errors.New("store: the project has no room for this file")
	// ErrSharedNoteChanged is a note that is not what the caller saw any more.
	ErrSharedNoteChanged = errors.New("store: the note was changed meanwhile")
	ErrSharedNotesFull   = errors.New("store: the notes of the project are too long together")
)

// SharedProject is a project: sessions with common files and rules (migration
// 0025). It is not the row of the older table projects, which is a git
// repository.
type SharedProject struct {
	ID      int64
	Profile string
	// Name is "" for a folder that nobody gave a name. Title is always there: the
	// name, the label in the sidebar or the name of the folder.
	Name  string
	Title string
	// Folder is an absolute path, or "" for a project without a folder.
	Folder string
	// Rules is what sessions get: the notes, joined.
	Rules string
	Notes []string
	// RemoteHosts may see the files.
	RemoteHosts []string
	UpdatedAt   time.Time
	// Files, Bytes and Sessions count what belongs to the project. The
	// conversations of its teams are no Sessions.
	Files    int
	Bytes    int64
	Sessions int
}

// SharedProjectChange keeps what is nil. Rules replace all notes with one.
type SharedProjectChange struct {
	Name, Folder, Rules *string
}

// SharedFile is one file of a project. Lists come without Content.
type SharedFile struct {
	ID        int64
	ProjectID int64
	Name      string
	Kind      string
	Size      int
	SHA256    string
	UpdatedAt time.Time
	Content   []byte
}

// FromPDF reports that the content is the text of a PDF. No other text has such
// a name.
func (f SharedFile) FromPDF() bool {
	return f.Kind == SharedText && strings.EqualFold(filepath.Ext(f.Name), ".pdf")
}

// SessionProject says where a session stands.
type SessionProject struct {
	ID int64
	// Home is the project of the session's folder, where it goes back to when it
	// is taken out. 0 for a chat.
	Home int64
}

// folderProject is the project of the folder of session s.
const folderProject = `(
	SELECT f.id FROM shared_projects f
	WHERE s.kind = 'code' AND f.profile = s.profile AND f.folder <> ''
	  AND f.folder = COALESCE((SELECT r.root FROM projects r WHERE r.id = s.project_id), s.cwd))`

// sessionProject is the project of session s: the chosen one, or the one of its
// folder.
const sessionProject = `COALESCE(s.shared_project_id, ` + folderProject + `)`

// addFolders makes a project of every folder with sessions that has none yet,
// for one session only when id is not "".
func addFolders(ctx context.Context, tx pgx.Tx, profile, id string) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO shared_projects (profile, folder)
		SELECT DISTINCT s.profile, COALESCE(p.root, s.cwd)
		FROM sessions s LEFT JOIN projects p ON p.id = s.project_id
		WHERE s.kind = 'code' AND COALESCE(p.root, s.cwd) <> ''
		  AND ($1 = '' OR s.profile = $1) AND ($2 = '' OR s.id::text = $2)
		  AND NOT EXISTS (SELECT 1 FROM shared_projects f WHERE f.profile = s.profile AND f.folder = COALESCE(p.root, s.cwd))
		ON CONFLICT DO NOTHING`, profile, id)
	if err != nil {
		return fmt.Errorf("store: folders as projects: %w", err)
	}
	return nil
}

func (s *Store) sharedTx(ctx context.Context, what string, do func(context.Context, pgx.Tx) error) error {
	if err := s.closedError(); err != nil {
		return err
	}
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("store: %s: %w", what, err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if err := do(ctx, tx); err != nil {
		var taken *pgconn.PgError
		if errors.As(err, &taken) && taken.Code == "23505" {
			switch taken.ConstraintName {
			case "shared_projects_name":
				return ErrSharedNameTaken
			case "shared_projects_folder":
				return ErrSharedFolderTaken
			case "teams_name":
				return ErrTeamNameTaken
			case "teams_general":
				return ErrGeneralTaken
			}
		}
		if errors.As(err, &taken) && taken.Code == "23503" && taken.ConstraintName == "teams_project_id_fkey" {
			return ErrNoSharedProject // it was deleted a moment ago
		}
		return fmt.Errorf("store: %s: %w", what, err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("store: %s: %w", what, err)
	}
	return nil
}

const sharedColumns = `p.id, p.profile, p.name,
	COALESCE(NULLIF(p.name, ''), (SELECT NULLIF(l.label, '') FROM project_prefs l WHERE l.profile = p.profile AND l.path = p.folder),
		NULLIF(regexp_replace(p.folder, '^.*/', ''), ''), p.folder),
	p.folder, p.rules, p.notes, p.remote_hosts, p.updated_at,
	(SELECT count(*) FROM shared_files f WHERE f.project_id = p.id),
	(SELECT COALESCE(sum(f.size), 0) FROM shared_files f WHERE f.project_id = p.id)`

func scanShared(row pgx.Row, more ...any) (SharedProject, error) {
	var p SharedProject
	err := row.Scan(append([]any{&p.ID, &p.Profile, &p.Name, &p.Title, &p.Folder, &p.Rules, &p.Notes, &p.RemoteHosts, &p.UpdatedAt, &p.Files, &p.Bytes}, more...)...)
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrNoSharedProject
	}
	p.Notes = notesOf(p.Notes, p.Rules)
	return p, err
}

// noteGap stands between two notes in the rules.
const noteGap = "\n\n"

// notesOf returns the notes of a project. Rules that are not the joined notes
// were written by an older Konsolai: then they win, as one note.
func notesOf(notes []string, rules string) []string {
	switch {
	case strings.Join(notes, noteGap) == rules:
		return notes
	case rules == "":
		return nil
	}
	return []string{rules}
}

// maskNotes masks each note. Sessions get the notes as one text, so a secret
// that only shows next to the note before it ("password:" and then the word) is
// masked too. A secret that goes over two notes makes one note of them.
func maskNotes(notes []string) []string {
	var out []string
	for _, note := range notes {
		note = redact.String(note)
		if n := len(out) - 1; n >= 0 {
			both := redact.String(out[n] + noteGap + note)
			rest, ok := strings.CutPrefix(both, out[n]+noteGap)
			if !ok || rest == "" {
				out[n] = both
				continue
			}
			note = rest
		}
		out = append(out, note)
	}
	joined := strings.Join(out, noteGap)
	if masked := redact.String(joined); masked != joined {
		return []string{masked}
	}
	return out
}

// SharedProjects lists the projects of a profile, the last used first. A folder
// without sessions, name, rules, files and teams is not one.
func (s *Store) SharedProjects(ctx context.Context, profile string) ([]SharedProject, error) {
	var out []SharedProject
	err := s.sharedTx(ctx, "projects", func(ctx context.Context, tx pgx.Tx) error {
		if err := addFolders(ctx, tx, profile, ""); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `
			WITH used AS (
				SELECT `+sessionProject+` AS id, count(*) FILTER (WHERE s.team_id IS NULL) AS n, max(s.last_activity_at) AS last
				FROM sessions s WHERE s.profile = $1 GROUP BY 1
			)
			SELECT `+sharedColumns+`, COALESCE(u.n, 0), EXISTS (SELECT 1 FROM teams t WHERE t.project_id = p.id)
			FROM shared_projects p LEFT JOIN used u ON u.id = p.id
			WHERE p.profile = $1
			ORDER BY GREATEST(u.last, p.updated_at) DESC, p.id DESC`, profile)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var n int
			var teams bool
			p, err := scanShared(rows, &n, &teams)
			if err != nil {
				return err
			}
			if p.Sessions = n; n > 0 || teams || p.Name != "" || p.Rules != "" || p.Files > 0 {
				out = append(out, p)
			}
		}
		return rows.Err()
	})
	return out, err
}

func sharedByID(ctx context.Context, tx pgx.Tx, profile string, id int64) (SharedProject, error) {
	var n int
	p, err := scanShared(tx.QueryRow(ctx, `
		SELECT `+sharedColumns+`, (SELECT count(*) FROM sessions s WHERE s.profile = $1 AND s.team_id IS NULL AND `+sessionProject+` = p.id)
		FROM shared_projects p WHERE p.profile = $1 AND p.id = $2`, profile, id), &n)
	p.Sessions = n
	return p, err
}

// SharedProject returns one project, or ErrNoSharedProject.
func (s *Store) SharedProject(ctx context.Context, profile string, id int64) (p SharedProject, err error) {
	err = s.sharedTx(ctx, "project", func(ctx context.Context, tx pgx.Tx) error {
		p, err = sharedByID(ctx, tx, profile, id)
		return err
	})
	return p, err
}

// CreateSharedProject makes a project. A folder that is a project without a
// name gets the name.
func (s *Store) CreateSharedProject(ctx context.Context, profile, name, folder string) (p SharedProject, err error) {
	err = s.sharedTx(ctx, "create project", func(ctx context.Context, tx pgx.Tx) error {
		var id int64
		err := tx.QueryRow(ctx, `
			INSERT INTO shared_projects AS p (profile, name, folder) VALUES ($1, $2, $3)
			ON CONFLICT (profile, folder) WHERE folder <> ''
			DO UPDATE SET name = EXCLUDED.name, updated_at = now() WHERE p.name = ''
			RETURNING id`, profile, redact.String(name), folder).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrSharedFolderTaken
		}
		if err != nil {
			return err
		}
		p, err = sharedByID(ctx, tx, profile, id)
		return err
	})
	return p, err
}

// UpdateSharedProject changes a project. A folder that is another project gives
// way when nobody put anything into that one.
func (s *Store) UpdateSharedProject(ctx context.Context, profile string, id int64, c SharedProjectChange) (p SharedProject, err error) {
	if c.Rules != nil {
		*c.Rules = redact.String(*c.Rules)
	}
	if c.Name != nil {
		*c.Name = redact.String(*c.Name)
	}
	err = s.sharedTx(ctx, "change project", func(ctx context.Context, tx pgx.Tx) error {
		if c.Folder != nil && *c.Folder != "" {
			if _, err := tx.Exec(ctx, `
				DELETE FROM shared_projects p
				WHERE p.profile = $1 AND p.folder = $2 AND p.id <> $3 AND p.name = '' AND p.rules = ''
				  AND EXISTS (SELECT 1 FROM shared_projects me WHERE me.profile = $1 AND me.id = $3)
				  AND NOT EXISTS (SELECT 1 FROM shared_files f WHERE f.project_id = p.id)
				  AND NOT EXISTS (SELECT 1 FROM teams t WHERE t.project_id = p.id)
				  AND NOT EXISTS (SELECT 1 FROM sessions s WHERE s.shared_project_id = p.id)`, profile, *c.Folder, id); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `
			UPDATE shared_projects SET name = COALESCE($3, name), folder = COALESCE($4, folder),
				rules = COALESCE($5, rules),
				notes = CASE WHEN $5::text IS NULL THEN notes WHEN $5 = '' THEN '{}' ELSE ARRAY[$5] END,
				updated_at = now()
			WHERE profile = $1 AND id = $2`, profile, id, c.Name, c.Folder, c.Rules); err != nil {
			return err
		}
		p, err = sharedByID(ctx, tx, profile, id)
		return err
	})
	return p, err
}

// AddSharedNote puts a note after the others.
func (s *Store) AddSharedNote(ctx context.Context, profile string, id int64, text string) (SharedProject, error) {
	return s.changeNotes(ctx, profile, id, func(notes []string) ([]string, error) {
		return append(notes, text), nil
	})
}

// ChangeSharedNote replaces the note at a position, counted from 0. was is the
// text that the caller saw there; ErrSharedNoteChanged is another one.
func (s *Store) ChangeSharedNote(ctx context.Context, profile string, id int64, at int, was, text string) (SharedProject, error) {
	return s.changeNotes(ctx, profile, id, func(notes []string) ([]string, error) {
		if at < 0 || at >= len(notes) || notes[at] != was {
			return nil, ErrSharedNoteChanged
		}
		notes[at] = text
		return notes, nil
	})
}

// RemoveSharedNote removes the note at a position, see ChangeSharedNote.
func (s *Store) RemoveSharedNote(ctx context.Context, profile string, id int64, at int, was string) (SharedProject, error) {
	return s.changeNotes(ctx, profile, id, func(notes []string) ([]string, error) {
		if at < 0 || at >= len(notes) || notes[at] != was {
			return nil, ErrSharedNoteChanged
		}
		return append(notes[:at], notes[at+1:]...), nil
	})
}

// changeNotes writes the notes and the rules together. The row is locked, so
// two pages change it one after the other.
func (s *Store) changeNotes(ctx context.Context, profile string, id int64, change func([]string) ([]string, error)) (p SharedProject, err error) {
	err = s.sharedTx(ctx, "change notes", func(ctx context.Context, tx pgx.Tx) error {
		var notes []string
		var was string
		err := tx.QueryRow(ctx, `SELECT notes, rules FROM shared_projects WHERE profile = $1 AND id = $2 FOR UPDATE`, profile, id).Scan(&notes, &was)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNoSharedProject
		}
		if err != nil {
			return err
		}
		if notes, err = change(notesOf(notes, was)); err != nil {
			return err
		}
		notes = append([]string{}, maskNotes(notes)...)
		rules := strings.Join(notes, noteGap)
		// A text that is already too long can still get shorter.
		if n := utf8.RuneCountInString(rules); n > MaxSharedRules && n >= utf8.RuneCountInString(was) {
			return ErrSharedNotesFull
		}
		if _, err := tx.Exec(ctx, `UPDATE shared_projects SET notes = $3, rules = $4, updated_at = now() WHERE profile = $1 AND id = $2`,
			profile, id, notes, rules); err != nil {
			return err
		}
		p, err = sharedByID(ctx, tx, profile, id)
		return err
	})
	return p, err
}

// DeleteSharedProject deletes the files and rules of a project. Its sessions
// stay, and go back to the project of their folder. One with teams is a
// ProjectTeamsError.
func (s *Store) DeleteSharedProject(ctx context.Context, profile string, id int64) error {
	return s.sharedTx(ctx, "delete project", func(ctx context.Context, tx pgx.Tx) error {
		// The lock waits for a team that is being made, and keeps a new one out.
		if _, err := tx.Exec(ctx, `SELECT 1 FROM shared_projects WHERE profile = $1 AND id = $2 FOR UPDATE`, profile, id); err != nil {
			return err
		}
		if names, err := teamsOfProject(ctx, tx, profile, id); err != nil {
			return err
		} else if len(names) > 0 {
			return &ProjectTeamsError{Names: names}
		}
		tag, err := tx.Exec(ctx, `DELETE FROM shared_projects WHERE profile = $1 AND id = $2`, profile, id)
		if err == nil && tag.RowsAffected() == 0 {
			err = ErrNoSharedProject
		}
		return err
	})
}

// AllowSharedHost stores that a remote host may see the files of a project.
func (s *Store) AllowSharedHost(ctx context.Context, id int64, host string) error {
	return s.sharedTx(ctx, "allow host", func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			UPDATE shared_projects SET remote_hosts = array_append(remote_hosts, $2)
			WHERE id = $1 AND NOT $2 = ANY(remote_hosts)`, id, host)
		return err
	})
}

// ForbidSharedHost takes back what AllowSharedHost stored. A host that is not
// there is no error.
func (s *Store) ForbidSharedHost(ctx context.Context, profile string, id int64, host string) (p SharedProject, err error) {
	err = s.sharedTx(ctx, "forbid host", func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `
			UPDATE shared_projects SET remote_hosts = array_remove(remote_hosts, $3)
			WHERE profile = $1 AND id = $2`, profile, id, host); err != nil {
			return err
		}
		p, err = sharedByID(ctx, tx, profile, id)
		return err
	})
	return p, err
}

// SessionSharedProject returns the project of a session. A chat that nobody put
// into one has none.
func (s *Store) SessionSharedProject(ctx context.Context, sessionID string) (p SharedProject, ok bool, err error) {
	err = s.sharedTx(ctx, "project of session", func(ctx context.Context, tx pgx.Tx) error {
		if err := addFolders(ctx, tx, "", sessionID); err != nil {
			return err
		}
		var n int
		p, err = scanShared(tx.QueryRow(ctx, `
			SELECT `+sharedColumns+`, 0 FROM sessions s JOIN shared_projects p ON p.id = `+sessionProject+`
			WHERE s.id::text = $1`, sessionID), &n)
		if errors.Is(err, ErrNoSharedProject) {
			return nil
		}
		ok = err == nil
		return err
	})
	return p, ok, err
}

// SharedProjectSessions lists the sessions of a project, chats and code
// together, the last used first, without the conversations of its teams.
func (s *Store) SharedProjectSessions(ctx context.Context, profile string, id int64, limit int) ([]Session, error) {
	var out []Session
	err := s.sharedTx(ctx, "sessions of project", func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT s.id::text, s.kind, s.profile, s.project_id, s.cwd, s.mode, s.model, s.title, s.status, s.started_at,
				s.last_activity_at, s.ended_at, COALESCE(s.approval_mode, 'ask'), COALESCE(s.last_reason, '')
			FROM sessions s WHERE s.profile = $1 AND s.team_id IS NULL AND `+sessionProject+` = $2
			ORDER BY s.last_activity_at DESC, s.id LIMIT $3`, profile, id, limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var one Session
			if err := rows.Scan(&one.ID, &one.Kind, &one.Profile, &one.ProjectID, &one.CWD, &one.Mode, &one.Model, &one.Title, &one.Status, &one.StartedAt,
				&one.LastActivity, &one.EndedAt, &one.ApprovalMode, &one.LastReason); err != nil {
				return err
			}
			out = append(out, one)
		}
		return rows.Err()
	})
	return out, err
}

// SharedProjectsOfSessions gives the project of each session that has one.
func (s *Store) SharedProjectsOfSessions(ctx context.Context, profile string, sessionIDs []string) (map[string]SessionProject, error) {
	out := map[string]SessionProject{}
	err := s.sharedTx(ctx, "projects of sessions", func(ctx context.Context, tx pgx.Tx) error {
		if err := addFolders(ctx, tx, profile, ""); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `
			SELECT s.id::text, `+sessionProject+`, COALESCE(`+folderProject+`, 0) FROM sessions s
			WHERE s.profile = $1 AND s.id::text = ANY($2)`, profile, sessionIDs)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			var project *int64
			var home int64
			if err := rows.Scan(&id, &project, &home); err != nil {
				return err
			}
			if project != nil {
				out[id] = SessionProject{ID: *project, Home: home}
			}
		}
		return rows.Err()
	})
	return out, err
}

// SetSessionSharedProject puts a session into a project. nil takes it out: it
// goes back to the project of its folder.
func (s *Store) SetSessionSharedProject(ctx context.Context, profile, sessionID string, id *int64) error {
	return s.sharedTx(ctx, "move session", func(ctx context.Context, tx pgx.Tx) error {
		if id != nil {
			if _, err := sharedByID(ctx, tx, profile, *id); err != nil {
				return err
			}
		}
		tag, err := tx.Exec(ctx, `UPDATE sessions SET shared_project_id = $3 WHERE profile = $1 AND id::text = $2`, profile, sessionID, id)
		if err == nil && tag.RowsAffected() == 0 {
			err = ErrSessionNotFound
		}
		return err
	})
}

const fileColumns = `id, project_id, name, kind, size, sha256, updated_at`

func scanFile(row pgx.Row, more ...any) (SharedFile, error) {
	var f SharedFile
	err := row.Scan(append([]any{&f.ID, &f.ProjectID, &f.Name, &f.Kind, &f.Size, &f.SHA256, &f.UpdatedAt}, more...)...)
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrNoSharedFile
	}
	return f, err
}

// SharedFiles lists the files of a project by name, without their content.
func (s *Store) SharedFiles(ctx context.Context, projectID int64) ([]SharedFile, error) {
	var out []SharedFile
	err := s.sharedTx(ctx, "shared files", func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+fileColumns+` FROM shared_files WHERE project_id = $1 ORDER BY lower(name), name`, projectID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			f, err := scanFile(rows)
			if err != nil {
				return err
			}
			out = append(out, f)
		}
		return rows.Err()
	})
	return out, err
}

// SharedFile returns one file with its content, or ErrNoSharedFile.
func (s *Store) SharedFile(ctx context.Context, projectID, id int64) (f SharedFile, err error) {
	err = s.sharedTx(ctx, "shared file", func(ctx context.Context, tx pgx.Tx) error {
		var content []byte
		f, err = scanFile(tx.QueryRow(ctx, `SELECT `+fileColumns+`, content FROM shared_files WHERE project_id = $1 AND id = $2`, projectID, id), &content)
		f.Content = content
		return err
	})
	return f, err
}

// SaveSharedFile stores a file. One with the same name is replaced.
func (s *Store) SaveSharedFile(ctx context.Context, projectID int64, name, kind string, content []byte) (f SharedFile, err error) {
	sum := sha256.Sum256(content)
	err = s.sharedTx(ctx, "save shared file", func(ctx context.Context, tx pgx.Tx) error {
		var locked int64
		err := tx.QueryRow(ctx, `SELECT id FROM shared_projects WHERE id = $1 FOR UPDATE`, projectID).Scan(&locked)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNoSharedProject
		}
		if err != nil {
			return err
		}
		var n, size int
		if err := tx.QueryRow(ctx, `
			SELECT count(*), COALESCE(sum(size), 0) FROM shared_files WHERE project_id = $1 AND name <> $2`, projectID, name).Scan(&n, &size); err != nil {
			return err
		}
		if n+1 > MaxSharedFiles || size+len(content) > MaxSharedBytes {
			return ErrSharedFull
		}
		f, err = scanFile(tx.QueryRow(ctx, `
			INSERT INTO shared_files (project_id, name, kind, content, size, sha256) VALUES ($1, $2, $3, $4, $5, $6)
			ON CONFLICT (project_id, name) DO UPDATE SET
				kind = EXCLUDED.kind, content = EXCLUDED.content, size = EXCLUDED.size, sha256 = EXCLUDED.sha256, updated_at = now()
			RETURNING `+fileColumns, projectID, name, kind, content, len(content), hex.EncodeToString(sum[:])))
		return err
	})
	return f, err
}

// DeleteSharedFile deletes one file, or returns ErrNoSharedFile.
func (s *Store) DeleteSharedFile(ctx context.Context, projectID, id int64) error {
	return s.sharedTx(ctx, "delete shared file", func(ctx context.Context, tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM shared_files WHERE project_id = $1 AND id = $2`, projectID, id)
		if err == nil && tag.RowsAffected() == 0 {
			err = ErrNoSharedFile
		}
		return err
	})
}
