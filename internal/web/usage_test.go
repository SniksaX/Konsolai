package web

import (
	"context"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/configsvc"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
)

type usageAnswer struct {
	Days int            `json:"days"`
	TZ   string         `json:"tz"`
	From string         `json:"from"`
	To   string         `json:"to"`
	Rows []usageRowJSON `json:"rows"`
}

const usageConfig = `defaults:
  models:
    local:
      endpoint: http://127.0.0.1:8000/v1
    cloud:
      endpoint: https://203.0.113.9/v1
      model: cloud-id
      price_in: 2
      price_cached: 0.2
      price_out: 10
    unpriced:
      endpoint: https://203.0.113.10/v1
      model: unpriced-id
  roles:
    main: local
`

func usageCall(t *testing.T, svc session.Service, id string, c store.LLMCall) {
	t.Helper()
	if _, err := svc.RecordLLMCall(context.Background(), id, c); err != nil {
		t.Fatal(err)
	}
}

func usageSession(t *testing.T, svc session.Service, profile, cwd, model, title string) string {
	t.Helper()
	id, err := svc.CreateSession(context.Background(), store.NewSession{Profile: profile, CWD: cwd, Mode: "answer", Model: model, Title: title})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func count(n int) *int { return &n }

// TestUsagePrices: today's config prices the rows. A model without a price and a
// model that is gone have no cost, and one on this machine costs 0.
func TestUsagePrices(t *testing.T) {
	ss := newSettingsServer(t, usageConfig)
	svc := ss.srv.opts.Sessions
	now := time.Now()
	call := func(model string) store.LLMCall {
		return store.LLMCall{Turn: 1, Model: model, StartedAt: now, PromptTokens: count(1000), CachedTokens: count(900), CompletionTokens: count(100)}
	}
	id := usageSession(t, svc, "default", "/work/app", "", "first")
	named := usageSession(t, svc, "default", "/work/app", "cloud-id", "second")
	foreign := usageSession(t, svc, "other", "/work/app", "", "foreign")
	for _, model := range []string{"cloud-id", "unpriced-id", "offered-by-the-server"} {
		usageCall(t, svc, id, call(model))
	}
	usageCall(t, svc, named, call("gone-id"))
	chat, err := svc.CreateSession(context.Background(), store.NewSession{Kind: store.KindChat, Profile: "default", Mode: "answer", Title: "chat"})
	if err != nil {
		t.Fatal(err)
	}
	usageCall(t, svc, chat, call("cloud-id"))
	usageCall(t, svc, foreign, call("cloud-id"))
	if _, err := svc.(session.ProjectPrefsService).UpsertProjectPref(context.Background(), "default", session.ProjectPrefUpdate{Path: "/work/app", Label: ptr("My app")}); err != nil {
		t.Fatal(err)
	}

	resp, raw := ss.do(t, http.MethodGet, "/api/usage", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("usage: %d %s", resp.StatusCode, raw)
	}
	got := decode[usageAnswer](t, raw)
	if got.Days != 7 || got.TZ != "UTC" || got.To != now.UTC().Format(time.DateOnly) || got.From != now.UTC().AddDate(0, 0, -6).Format(time.DateOnly) {
		t.Errorf("window %+v", got)
	}
	free, cloud := 0.0, 0.00138
	want := map[string]struct {
		cost  *float64
		local bool
	}{"cloud-id": {&cloud, false}, "unpriced-id": {nil, false}, "offered-by-the-server": {&free, true}, "gone-id": {nil, false}}
	if len(got.Rows) != len(want)+1 {
		t.Fatalf("rows %s", raw)
	}
	for _, r := range got.Rows {
		w, project := want[r.Model], "My app"
		if r.SessionID == chat {
			project = "Chats"
		}
		if r.Local != w.local || (r.Cost == nil) != (w.cost == nil) || r.Cost != nil && math.Abs(*r.Cost-*w.cost) > 1e-12 {
			t.Errorf("%s: %+v", r.Model, r)
		}
		if r.Project != project || r.Turns != 1 || r.InputTokens != 1000 || r.CachedTokens != 900 || r.OutputTokens != 100 {
			t.Errorf("%s: %+v", r.Model, r)
		}
	}
}

func ptr[T any](v T) *T { return &v }

func TestUsageRefusesOtherWindowsAndZones(t *testing.T) {
	ss := newSettingsServer(t, "")
	for _, query := range []string{"days=8", "days=", "days=07", "days=-7", "tz=", "tz=Local", "tz=local", "tz=localtime", "tz=Mars/Base", "tz=../UTC", "tz=/etc/localtime"} {
		if resp, raw := ss.do(t, http.MethodGet, "/api/usage?"+query, ""); resp.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: %d %s", query, resp.StatusCode, raw)
		}
	}
	resp, raw := ss.do(t, http.MethodGet, "/api/usage?days=30&tz=Europe/Paris", "")
	if got := decode[usageAnswer](t, raw); resp.StatusCode != http.StatusOK || got.Days != 30 || got.TZ != "Europe/Paris" || got.Rows == nil {
		t.Errorf("30 days: %d %s", resp.StatusCode, raw)
	}
	if resp, _ := ss.do(t, http.MethodPost, "/api/usage", "{}"); resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("POST: %d", resp.StatusCode)
	}
}

func TestUsageDays(t *testing.T) {
	now := time.Date(2026, 3, 31, 23, 30, 0, 0, time.UTC)
	for _, tc := range []struct {
		zone, from, to string
		hours          []float64
	}{
		{"UTC", "2026-03-25", "2026-03-31", []float64{24, 24, 24, 24, 24, 24, 24}},
		// Already the next day, and one day has 23 hours.
		{"Europe/Paris", "2026-03-26", "2026-04-01", []float64{24, 24, 24, 23, 24, 24, 24}},
	} {
		zone, ok := usageZone(tc.zone)
		if !ok {
			t.Fatal(tc.zone)
		}
		days := usageDays(now, 7, zone)
		if days[0].Day != tc.from || days[6].Day != tc.to || now.Before(days[6].From) || !now.Before(days[6].To) {
			t.Errorf("%s: %+v", tc.zone, days)
		}
		for i, d := range days {
			if d.To.Sub(d.From).Hours() != tc.hours[i] || i > 0 && !d.From.Equal(days[i-1].To) {
				t.Errorf("%s %s: %v to %v", tc.zone, d.Day, d.From, d.To)
			}
		}
	}
}

// TestUsageDayStartAtAMidnightChange: in Santiago 00:00 does not exist on one
// day, and in Havana it comes twice.
func TestUsageDayStartAtAMidnightChange(t *testing.T) {
	for _, tc := range []struct {
		zone, want string
		month      time.Month
		day        int
	}{
		{"America/Santiago", "2025-09-07T04:00:00Z", time.September, 7},
		{"America/Havana", "2025-11-02T04:00:00Z", time.November, 2},
	} {
		zone, ok := usageZone(tc.zone)
		if !ok {
			t.Fatal(tc.zone)
		}
		if got := dayStart(2025, tc.month, tc.day, zone).UTC().Format(time.RFC3339); got != tc.want {
			t.Errorf("%s: %s, want %s", tc.zone, got, tc.want)
		}
	}
}

// TestUsagePostgres: the recorded address tells two entries with one model id
// apart, and finds the entry whose model the server chose.
func TestUsagePostgres(t *testing.T) {
	st := histOpenPostgres(t)
	svc := session.NewPostgres(st)
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(usageConfig), 0o600); err != nil {
		t.Fatal(err)
	}
	ConfigureConfig(ConfigWiring{Service: configsvc.New(configsvc.Options{Path: path})})
	t.Cleanup(ResetConfigWiring)
	site := histStartSite(t, svc, nil, t.TempDir(), "p1")

	now := time.Now()
	id := usageSession(t, svc, "p1", "/work/app", "cloud-id", "first")
	for model, endpoint := range map[string]string{"cloud-id": "https://203.0.113.9/v1", "offered-by-the-server": "http://127.0.0.1:8000/v1"} {
		if err := st.RecordTurnStat(context.Background(), store.TurnStat{SessionID: id, Intent: "answer", Model: model, Endpoint: endpoint, PromptTokens: 1}); err != nil {
			t.Fatal(err)
		}
		usageCall(t, svc, id, store.LLMCall{Turn: 1, Model: model, StartedAt: now, PromptTokens: count(1000), CompletionTokens: count(100)})
	}
	usageCall(t, svc, id, store.LLMCall{Turn: 1, Model: "cloud-id", StartedAt: now, PromptTokens: count(1000), CachedTokens: count(1000), Agent: "scout-1"})

	resp, raw := site.do(site.real, http.MethodGet, "/api/usage?days=30&tz=Asia/Tokyo", nil)
	got := decode[usageAnswer](t, raw)
	if resp.StatusCode != http.StatusOK || len(got.Rows) != 2 {
		t.Fatalf("usage: %d %s", resp.StatusCode, raw)
	}
	cloud, local := got.Rows[0], got.Rows[1]
	if cloud.Model != "cloud-id" || cloud.Cost == nil || math.Abs(*cloud.Cost-0.0032) > 1e-12 || cloud.Turns != 1 || cloud.Project != "app" {
		t.Errorf("cloud %s", raw)
	}
	if !local.Local || local.Cost == nil || *local.Cost != 0 {
		t.Errorf("local %s", raw)
	}
	if status, _ := site.deleteSession(id); status != http.StatusNoContent {
		t.Fatalf("delete: %d", status)
	}
	if _, raw := site.do(site.real, http.MethodGet, "/api/usage", nil); len(decode[usageAnswer](t, raw).Rows) != 0 {
		t.Errorf("rows of a deleted session: %s", raw)
	}
}
