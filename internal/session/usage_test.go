package session

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/store"
)

// TestUsageContract runs on both backends: one row per day, session and model,
// only of the profile, with the scouts in their session.
func TestUsageContract(t *testing.T) {
	for _, f := range serviceFactories(t) {
		t.Run(f.name, func(t *testing.T) {
			svc := f.open(t)
			ctx := context.Background()
			session := func(profile, title string) string {
				t.Helper()
				id, err := svc.CreateSession(ctx, store.NewSession{Profile: profile, CWD: "/work/app", Mode: "answer", Model: "main-id", Title: title})
				if err != nil {
					t.Fatal(err)
				}
				return id
			}
			record := func(id string, c store.LLMCall) {
				t.Helper()
				if _, err := svc.RecordLLMCall(ctx, id, c); err != nil {
					t.Fatal(err)
				}
			}
			id, gone, foreign := session("p", "mine"), session("p", "deleted"), session("q", "foreign")
			// 23:30 on the 1st in UTC is 00:30 on the 2nd in Paris.
			late := time.Date(2026, 12, 1, 23, 30, 0, 0, time.UTC)
			record(id, store.LLMCall{Turn: 1, Model: "m", StartedAt: late, PromptTokens: tokPtr(100), CachedTokens: tokPtr(60), CompletionTokens: tokPtr(5)})
			record(id, store.LLMCall{Turn: 1, Model: "m", StartedAt: late.Add(time.Hour), PromptTokens: tokPtr(200), CompletionTokens: tokPtr(5)})
			record(id, store.LLMCall{Turn: 1, Model: "m", StartedAt: late.Add(time.Hour), PromptTokens: tokPtr(10), CachedTokens: tokPtr(50), Agent: "scout-1"})
			record(id, store.LLMCall{Turn: 2, Model: "m", StartedAt: late.Add(2 * time.Hour)})
			record(id, store.LLMCall{Turn: 2, Model: "small", StartedAt: late.Add(2 * time.Hour), PromptTokens: tokPtr(7)})
			record(gone, store.LLMCall{Turn: 1, Model: "m", StartedAt: late, PromptTokens: tokPtr(1)})
			record(foreign, store.LLMCall{Turn: 1, Model: "m", StartedAt: late, PromptTokens: tokPtr(1)})
			if _, err := svc.DeleteSession(ctx, "p", gone); err != nil {
				t.Fatal(err)
			}

			row := func(day, model string, turns, input, cached, output int) store.UsageRow {
				return store.UsageRow{Day: day, SessionID: id, Title: "mine", Kind: store.KindCode, CWD: "/work/app", SessionModel: "main-id",
					Model: model, Turns: turns, InputTokens: input, CachedTokens: cached, OutputTokens: output}
			}
			for zone, want := range map[string][]store.UsageRow{
				"UTC":          {row("2026-12-01", "m", 1, 100, 60, 5), row("2026-12-02", "m", 2, 210, 10, 5), row("2026-12-02", "small", 1, 7, 0, 0)},
				"Europe/Paris": {row("2026-12-02", "m", 2, 310, 70, 10), row("2026-12-02", "small", 1, 7, 0, 0)},
			} {
				loc, err := time.LoadLocation(zone)
				if err != nil {
					t.Fatal(err)
				}
				var days []store.UsageDay
				for d := 1; d <= 2; d++ {
					from := time.Date(2026, 12, d, 0, 0, 0, 0, loc)
					days = append(days, store.UsageDay{Day: from.Format(time.DateOnly), From: from, To: from.AddDate(0, 0, 1)})
				}
				got, err := svc.Usage(ctx, "p", days)
				if err != nil || !reflect.DeepEqual(got, want) {
					t.Errorf("%s:\n got %+v\nwant %+v\nerr %v", zone, got, want, err)
				}
				// The end of a day belongs to the next one.
				if got, err := svc.Usage(ctx, "p", []store.UsageDay{{Day: "x", From: late.Add(-time.Hour), To: late}}); err != nil || len(got) != 0 {
					t.Errorf("%s: a call at the end of the day: %+v %v", zone, got, err)
				}
			}
		})
	}
}
