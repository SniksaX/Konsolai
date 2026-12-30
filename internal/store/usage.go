package store

import (
	"context"
	"fmt"
	"time"
)

// UsageDay is one calendar day of the usage report: its name and its first and
// last instant (To is not part of it). The caller knows the time zone.
type UsageDay struct {
	Day      string // YYYY-MM-DD
	From, To time.Time
}

// UsageRow sums the model calls of one session with one model on one day.
type UsageRow struct {
	Day       string
	SessionID string
	Title     string
	Kind      string
	CWD       string
	// SessionModel is the id the config gave for the main role of the session,
	// "" when the server chose the model.
	SessionModel string
	Model        string
	// Endpoint is the last address that served this model in the session, ""
	// when it is not known.
	Endpoint     string
	Turns        int
	InputTokens  int
	CachedTokens int // part of InputTokens; a call that does not say counts as 0
	OutputTokens int
	// SharedTokens is the estimated part of InputTokens that shared files took.
	SharedTokens int
	// ProjectID is the project of the session now, or 0.
	ProjectID int64
	// Team is the name of the team of the session, or "".
	Team string
}

// Usage returns the rows of one profile in these days, ordered by day, session
// and model. Calls of scouts belong to their session.
func (s *Store) Usage(ctx context.Context, profile string, days []UsageDay) ([]UsageRow, error) {
	if s == nil || s.pool == nil {
		return nil, fmt.Errorf("store: usage: no pool")
	}
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()
	names := make([]string, len(days))
	from, to := make([]time.Time, len(days)), make([]time.Time, len(days))
	for i, d := range days {
		names[i], from[i], to[i] = d.Day, d.From, d.To
	}
	rows, err := s.pool.Query(ctx, `
		WITH used AS (
			SELECT d.day, c.session_id, c.model,
				count(DISTINCT c.turn) AS turns,
				SUM(COALESCE(c.prompt_tokens, 0)) AS input,
				SUM(GREATEST(LEAST(COALESCE(c.cached_tokens, 0), COALESCE(c.prompt_tokens, 0)), 0)) AS cached,
				SUM(COALESCE(c.completion_tokens, 0)) AS output,
				SUM(LEAST(COALESCE(c.shared_tokens, 0), COALESCE(c.prompt_tokens, 0))) AS shared
			FROM unnest($2::text[], $3::timestamptz[], $4::timestamptz[]) AS d(day, first, next)
			JOIN llm_calls c ON c.started_at >= d.first AND c.started_at < d.next
			JOIN sessions s ON s.id = c.session_id AND s.profile = $1
			GROUP BY d.day, c.session_id, c.model
		),
		served AS (
			SELECT DISTINCT ON (session_id, model) session_id, model, endpoint
			FROM turn_stats
			WHERE session_id IN (SELECT session_id FROM used)
			ORDER BY session_id, model, created_at DESC, id DESC
		)
		SELECT u.day, u.session_id::text, s.title, s.kind, s.cwd, s.model, u.model, COALESCE(e.endpoint, ''),
			u.turns, u.input, u.cached, u.output, u.shared, COALESCE(`+sessionProject+`, 0), COALESCE((SELECT name FROM teams WHERE id = s.team_id), '')
		FROM used u
		JOIN sessions s ON s.id = u.session_id
		LEFT JOIN served e ON e.session_id = u.session_id AND e.model = u.model
		ORDER BY u.day, u.session_id, u.model`, profile, names, from, to)
	if err != nil {
		return nil, fmt.Errorf("store: usage: %w", err)
	}
	defer rows.Close()
	var out []UsageRow
	for rows.Next() {
		var r UsageRow
		if err := rows.Scan(&r.Day, &r.SessionID, &r.Title, &r.Kind, &r.CWD, &r.SessionModel, &r.Model, &r.Endpoint,
			&r.Turns, &r.InputTokens, &r.CachedTokens, &r.OutputTokens, &r.SharedTokens, &r.ProjectID, &r.Team); err != nil {
			return nil, fmt.Errorf("store: scan usage: %w", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: usage: %w", err)
	}
	return out, nil
}
