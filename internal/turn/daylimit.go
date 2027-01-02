package turn

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/store"
)

// underway is what the running calls of this process can still cost, by model
// and address. They are not stored yet.
var underway = struct {
	sync.Mutex
	usd map[string]float64
}{usd: map[string]float64{}}

// limitSpending keeps the model called name inside its day_limit: before each
// request the stored calls of today, the running ones and the most that this one
// can cost must fit.
func (r *Runner) limitSpending(c *llm.Client, name string) {
	if c == nil {
		return
	}
	if r.Profile.Models[name].DayLimit <= 0 {
		c.SetSpendGuard(nil)
		return
	}
	c.SetSpendGuard(r.dayLimitGuard(name))
}

func (r *Runner) dayLimitGuard(name string) func(id string, input, output int) (func(), error) {
	m, profile := r.Profile.Models[name], r.Profile.Name
	price := ModelPricing(m)
	return func(id string, input, output int) (func(), error) {
		next, priced := price.Cost(input, 0, output)
		if !priced {
			return nil, &llm.DayLimitError{Name: name, Limit: m.DayLimit, Err: errors.New("the model has no price")}
		}
		key := id + "\x00" + address(m.Endpoint)
		underway.Lock()
		defer underway.Unlock()
		spent, err := r.spentToday(profile, id, m)
		if err != nil {
			return nil, &llm.DayLimitError{Name: name, Limit: m.DayLimit, Err: err}
		}
		if spent+underway.usd[key]+next > m.DayLimit {
			return nil, &llm.DayLimitError{Name: name, Limit: m.DayLimit, Spent: spent}
		}
		underway.usd[key] += next
		return func() {
			underway.Lock()
			defer underway.Unlock()
			if underway.usd[key] -= next; underway.usd[key] < 1e-9 {
				delete(underway.usd, key)
			}
		}, nil
	}
}

func address(raw string) string { return strings.TrimRight(strings.TrimSpace(raw), "/") }

// usageReader gives the stored calls, see session.Service.
type usageReader interface {
	Usage(ctx context.Context, profile string, days []store.UsageDay) ([]store.UsageRow, error)
}

// callsToday are the calls of a profile since midnight, as the Consumption page counts them.
func callsToday(ctx context.Context, svc usageReader, profile string) ([]store.UsageRow, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	year, month, day := time.Now().Date()
	return svc.Usage(ctx, profile, []store.UsageDay{{
		Day: "today", From: time.Date(year, month, day, 0, 0, 0, 0, time.Local), To: time.Date(year, month, day+1, 0, 0, 0, 0, time.Local),
	}})
}

// costOf is what these calls of one model cost. The stored calls know the id of the model
// and its address, not its name in the config.
func costOf(rows []store.UsageRow, id string, m config.Model) (usd float64) {
	for _, row := range rows {
		// The address is stored with the end of a turn, so a new session has none.
		if row.Model == id && (row.Endpoint == "" || address(row.Endpoint) == address(m.Endpoint)) {
			cost, _ := ModelPricing(m).Cost(row.InputTokens, row.CachedTokens, row.OutputTokens)
			usd += cost
		}
	}
	return usd
}

func (r *Runner) spentToday(profile, id string, m config.Model) (float64, error) {
	svc := r.mem().Service()
	if svc == nil {
		return 0, errors.New("the history is not available")
	}
	rows, err := callsToday(context.Background(), svc, profile)
	if err != nil {
		return 0, errors.New("the history could not be read")
	}
	return costOf(rows, id, m), nil
}

// DayLimit is the daily limit of a model and what it used of it. It only tells: the guard of
// each call decides.
type DayLimit struct {
	Limit float64 `json:"limit"`
	Spent float64 `json:"spent"`
}

// DayLimits are those of the models that have one, by their name in the config.
func DayLimits(ctx context.Context, svc usageReader, cfg config.Config, profile string) (map[string]DayLimit, error) {
	out := map[string]DayLimit{}
	for name, m := range cfg.Models {
		if m.DayLimit > 0 {
			out[name] = DayLimit{Limit: m.DayLimit}
		}
	}
	if len(out) == 0 {
		return out, nil
	}
	rows, err := callsToday(ctx, svc, profile)
	if err != nil {
		return nil, err
	}
	for name, one := range out {
		one.Spent = costOf(rows, cfg.Models[name].Model, cfg.Models[name])
		out[name] = one
	}
	return out, nil
}
