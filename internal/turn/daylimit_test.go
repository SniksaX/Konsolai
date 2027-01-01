package turn

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
)

const limitedAt = "https://api.example.invalid/v1"

// usedToday is a history that has these rows, or an error.
type usedToday struct {
	session.Service
	rows []store.UsageRow
	err  error
	asks []store.UsageDay
}

func (u *usedToday) Usage(_ context.Context, _ string, days []store.UsageDay) ([]store.UsageRow, error) {
	u.asks = append(u.asks, days...)
	return u.rows, u.err
}

// limitedRunner has one model at $1 for a million tokens and limit USD a day.
func limitedRunner(t *testing.T, s *reasoningServer, limit float64, svc session.Service) (*Runner, *strings.Builder, string) {
	t.Helper()
	r, _, _, dir := reasoningRunner(t, s, "")
	name := r.Profile.Roles.Main
	r.Profile.Models = map[string]config.Model{name: {Endpoint: limitedAt, Model: "test", PriceIn: 1, PriceOut: 1, DayLimit: limit}}
	r.Mem = memory.NewGuardService(svc, nil)
	errs := &strings.Builder{}
	r.Err = errs
	return r, errs, dir
}

func TestDayLimitCountsTheStoredCallsOfTheModel(t *testing.T) {
	row := func(model, endpoint string, tokens int) store.UsageRow {
		return store.UsageRow{Model: model, Endpoint: endpoint, InputTokens: tokens}
	}
	for name, tt := range map[string]struct {
		rows  []store.UsageRow
		err   error
		sends bool
	}{
		"nothing used":            {sends: true},
		"room for the call":       {rows: []store.UsageRow{row("test", limitedAt+"/", 500_000)}, sends: true},
		"the call could pass it":  {rows: []store.UsageRow{row("test", limitedAt, 999_000)}},
		"several sessions add up": {rows: []store.UsageRow{row("test", limitedAt, 600_000), row("test", "", 399_000)}},
		"other models":            {rows: []store.UsageRow{row("other", limitedAt, 5_000_000), row("test", "https://elsewhere.invalid/v1", 5_000_000)}, sends: true},
		"it cannot be read":       {err: errors.New("down")},
	} {
		t.Run(name, func(t *testing.T) {
			s := newReasoningServer(t, 0, 131072)
			svc := &usedToday{rows: tt.rows, err: tt.err}
			r, _, _ := limitedRunner(t, s, 1, svc)
			r.limitSpending(r.Client, r.Profile.Roles.Main)
			_, _, err := r.Client.Child().Complete(context.Background(), []llm.Message{{Role: llm.RoleUser, Content: "go"}}, nil, llm.ChatOptions{MaxTokens: 2000})
			var limit *llm.DayLimitError
			if sent := len(s.take()) == 1; sent != tt.sends || (err == nil) != tt.sends || !tt.sends && !errors.As(err, &limit) {
				t.Fatalf("sent %v, error %v", sent, err)
			}
			now := time.Now()
			if day := svc.asks[0]; now.Before(day.From) || !now.Before(day.To) || day.From.Hour() != 0 && day.From.Hour() != 1 {
				t.Errorf("asked for %+v", day)
			}
			if len(underway.usd) != 0 {
				t.Errorf("still under way: %v", underway.usd)
			}
		})
	}
}

// Calls that run at the same time cannot pass the limit together.
func TestDayLimitCountsRunningCalls(t *testing.T) {
	r, _, _ := limitedRunner(t, newReasoningServer(t, 0, 131072), 1, &usedToday{})
	guard := r.dayLimitGuard(r.Profile.Roles.Main)
	first, err := guard("test", 600_000, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := guard("test", 600_000, 0); err == nil {
		t.Fatal("two calls of $0.60 fit into $1")
	}
	first()
	done, err := guard("test", 600_000, 0)
	if err != nil {
		t.Fatal(err)
	}
	done()
}

// A turn over the limit sends nothing and says why. Without the limit the same
// turn answers.
func TestTurnStopsAtTheDayLimit(t *testing.T) {
	for _, limit := range []float64{0.0001, 0} {
		s := newReasoningServer(t, 0, 131072)
		r, errs, dir := limitedRunner(t, s, limit, session.NewMemory(session.MemoryOptions{}))
		r.Profile.Privacy.AllowRemote = true
		r.AllowRemote = true
		res := r.RunTurn(context.Background(), Request{Text: "apres impot ?", Plain: true, Cwd: dir})
		calls := s.take()
		if limit == 0 {
			if res.ExitCode != 0 || len(calls) == 0 {
				t.Fatalf("no limit: exit %d, %d calls, %s", res.ExitCode, len(calls), errs)
			}
			continue
		}
		if res.ExitCode != 1 || len(calls) != 0 || !strings.Contains(errs.String(), "the daily limit of "+r.Profile.Roles.Main+" would be passed") || !strings.Contains(errs.String(), "/set model day_limit") {
			t.Fatalf("exit %d, %d calls, %s", res.ExitCode, len(calls), errs)
		}
	}
}

// The page hears before a run what is left of a limit.
func TestDayLimitsForThePage(t *testing.T) {
	cfg := config.Config{Models: map[string]config.Model{
		"small": {Endpoint: limitedAt, Model: "test", PriceIn: 1, PriceOut: 1, DayLimit: 0.5},
		"free":  {Endpoint: limitedAt, Model: "other"},
	}}
	svc := &usedToday{rows: []store.UsageRow{{Model: "test", Endpoint: limitedAt, InputTokens: 400_000}, {Model: "other", InputTokens: 9_000_000}}}
	days, err := DayLimits(t.Context(), svc, cfg, "home")
	if err != nil || len(days) != 1 || days["small"].Limit != 0.5 || days["small"].Spent < 0.399 || days["small"].Spent > 0.401 {
		t.Errorf("%+v, %v", days, err)
	}
	svc.err = errors.New("down")
	if _, err := DayLimits(t.Context(), svc, cfg, "home"); err == nil {
		t.Error("no error without the history")
	}
	delete(cfg.Models, "small")
	if days, err := DayLimits(t.Context(), svc, cfg, "home"); err != nil || len(days) != 0 {
		t.Errorf("without a limit it asks: %+v, %v", days, err)
	}
}
