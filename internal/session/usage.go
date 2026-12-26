package session

import (
	"cmp"
	"context"
	"slices"

	"github.com/SniksaX/Konsolai/internal/store"
)

// Usage delegates to the store.
func (p *Postgres) Usage(ctx context.Context, profile string, days []store.UsageDay) ([]store.UsageRow, error) {
	s, err := p.store()
	if err != nil {
		return nil, err
	}
	return s.Usage(ctx, profile, days)
}

// Usage sums the model calls that are still in memory. The endpoint of a call is
// not kept here, so it stays empty.
func (m *Memory) Usage(_ context.Context, profile string, days []store.UsageDay) ([]store.UsageRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.check(); err != nil {
		return nil, err
	}
	var out []store.UsageRow
	for id, s := range m.sessions {
		if s.Profile != profile {
			continue
		}
		type key struct{ day, model string }
		rows := map[key]*store.UsageRow{}
		turns := map[key]map[int]bool{}
		for _, c := range m.llmCalls[id] {
			i := slices.IndexFunc(days, func(d store.UsageDay) bool { return !c.StartedAt.Before(d.From) && c.StartedAt.Before(d.To) })
			if i < 0 {
				continue
			}
			k := key{days[i].Day, c.Model}
			if rows[k] == nil {
				rows[k] = &store.UsageRow{Day: k.day, SessionID: id, Title: s.Title, Kind: s.Kind, CWD: s.CWD, SessionModel: s.Model, Model: c.Model}
				turns[k] = map[int]bool{}
			}
			turns[k][c.Turn] = true
			row, input := rows[k], number(c.PromptTokens)
			row.Turns = len(turns[k])
			row.InputTokens += input
			row.CachedTokens += max(0, min(number(c.CachedTokens), input))
			row.OutputTokens += number(c.CompletionTokens)
		}
		for _, row := range rows {
			out = append(out, *row)
		}
	}
	slices.SortFunc(out, func(a, b store.UsageRow) int {
		return cmp.Or(cmp.Compare(a.Day, b.Day), cmp.Compare(a.SessionID, b.SessionID), cmp.Compare(a.Model, b.Model))
	})
	return out, nil
}

// number is a stored count, 0 when the provider did not say.
func number(n *int) int {
	if n == nil {
		return 0
	}
	return *n
}
