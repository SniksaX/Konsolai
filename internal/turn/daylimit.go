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

// spentToday is what the calls of one model cost since midnight, as the
// Consumption page counts them. The stored calls know the id of the model and
// its address, not its name in the config.
func (r *Runner) spentToday(profile, id string, m config.Model) (float64, error) {
	svc := r.mem().Service()
	if svc == nil {
		return 0, errors.New("the history is not available")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	year, month, day := time.Now().Date()
	rows, err := svc.Usage(ctx, profile, []store.UsageDay{{
		Day: "today", From: time.Date(year, month, day, 0, 0, 0, 0, time.Local), To: time.Date(year, month, day+1, 0, 0, 0, 0, time.Local),
	}})
	if err != nil {
		return 0, errors.New("the history could not be read")
	}
	usd := 0.0
	for _, row := range rows {
		// The address is stored with the end of a turn, so a new session has none.
		if row.Model == id && (row.Endpoint == "" || address(row.Endpoint) == address(m.Endpoint)) {
			cost, _ := ModelPricing(m).Cost(row.InputTokens, row.CachedTokens, row.OutputTokens)
			usd += cost
		}
	}
	return usd, nil
}
