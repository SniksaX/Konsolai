package web

import (
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/turn"
)

// usageRowJSON is what one session used of one model on one day. Cost is null
// when no price is known.
type usageRowJSON struct {
	Day       string `json:"day"`
	SessionID string `json:"session_id"`
	Title     string `json:"title"`
	Project   string `json:"project"`
	// Team is who did the session, absent for a normal one.
	Team         string   `json:"team,omitempty"`
	Model        string   `json:"model"`
	Turns        int      `json:"turns"`
	InputTokens  int      `json:"input_tokens"`
	CachedTokens int      `json:"cached_tokens"`
	OutputTokens int      `json:"output_tokens"`
	Cost         *float64 `json:"cost"`
	Local        bool     `json:"local"`
	// SharedTokens is the part of InputTokens that the shared files of a project
	// took, estimated. SharedCost is its part of Cost.
	SharedTokens int      `json:"shared_tokens"`
	SharedCost   *float64 `json:"shared_cost"`
}

func init() {
	extraRoutes = append(extraRoutes, func(s *Server, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/usage", s.usage)
		mux.HandleFunc("/api/usage", fsMethodNotAllowed)
	})
}

// usage answers GET /api/usage?days=7|30&tz=Europe/Paris with the stored model
// calls of the profile, one row per day, session and model, at today's prices.
func (s *Server) usage(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	count := 7
	if query.Has("days") {
		switch query.Get("days") {
		case "7":
		case "30":
			count = 30
		default:
			writeError(w, http.StatusBadRequest, "bad_request", "days must be 7 or 30")
			return
		}
	}
	zone := time.UTC
	if query.Has("tz") {
		var ok bool
		if zone, ok = usageZone(query.Get("tz")); !ok {
			writeError(w, http.StatusBadRequest, "bad_request", "unknown time zone")
			return
		}
	}
	days := usageDays(time.Now(), count, zone)
	rows := []usageRowJSON{}
	if s.opts.Sessions != nil {
		used, err := s.opts.Sessions.Usage(r.Context(), s.opts.Profile, days)
		if err != nil {
			s.logHistoryError("usage", err)
			writeError(w, http.StatusInternalServerError, "internal", "could not read the usage")
			return
		}
		cfg, _, err := s.loadConfig()
		if err != nil {
			writeError(w, http.StatusInternalServerError, "internal", "could not load the configuration")
			return
		}
		labels, named := s.projectLabels(r), s.projectNames(r)
		for _, u := range used {
			cost, local := usageCost(cfg, u)
			path := filepath.Clean(u.CWD)
			project := labels[path]
			if u.Kind == store.KindChat {
				project = chatsProject
			} else if project == "" {
				project = filepath.Base(path)
			}
			if name := named[u.ProjectID]; name != "" {
				project = name
			}
			rows = append(rows, usageRowJSON{Day: u.Day, SessionID: u.SessionID, Title: u.Title, Project: project, Team: u.Team,
				Model: u.Model, Turns: u.Turns, InputTokens: u.InputTokens, CachedTokens: u.CachedTokens,
				OutputTokens: u.OutputTokens, Cost: cost, Local: local, SharedTokens: u.SharedTokens, SharedCost: sharedCost(cfg, u)})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"days": count, "tz": zone.String(),
		"from": days[0].Day, "to": days[count-1].Day, "rows": rows})
}

// usageZone loads an IANA time zone. The names that mean the zone of the server
// are refused.
func usageZone(name string) (*time.Location, bool) {
	if name == "" || strings.EqualFold(name, "local") || strings.EqualFold(name, "localtime") {
		return nil, false
	}
	zone, err := time.LoadLocation(name)
	return zone, err == nil
}

// usageDays are the last count calendar days in zone, today included.
func usageDays(now time.Time, count int, zone *time.Location) []store.UsageDay {
	year, month, today := now.In(zone).Date()
	days := make([]store.UsageDay, count)
	for i := range days {
		day := today - count + 1 + i
		days[i] = store.UsageDay{
			Day:  time.Date(year, month, day, 0, 0, 0, 0, time.UTC).Format(time.DateOnly),
			From: dayStart(year, month, day, zone),
			To:   dayStart(year, month, day+1, zone),
		}
	}
	return days
}

// dayStart is the first instant of a day. Where the clock changes at midnight,
// 00:00 does not exist or comes twice.
func dayStart(year int, month time.Month, day int, zone *time.Location) time.Time {
	start := time.Date(year, month, day, 0, 0, 0, 0, zone)
	if want := time.Date(year, month, day, 0, 0, 0, 0, time.UTC).Day(); start.Day() != want {
		_, start = start.ZoneBounds()
	} else if first := start.Add(-time.Hour); first.Day() == want {
		start = first
	}
	return start
}

// usageCost prices one row with the config of today. A model that the config
// does not have any more has no price.
func usageCost(cfg config.Config, u store.UsageRow) (cost *float64, local bool) {
	m, ok := cfg.ModelFor(u.Model, u.Endpoint)
	if !ok && u.Endpoint == "" && u.SessionModel == "" {
		// No address is known, and the session ran on a model without an id.
		m, ok = cfg.ModelFor("", "")
	}
	if !ok {
		return nil, false
	}
	if !m.Remote() {
		return new(float64), true
	}
	if usd, priced := turn.ModelPricing(m).Cost(u.InputTokens, u.CachedTokens, u.OutputTokens); priced {
		return &usd, false
	}
	return nil, false
}

// sharedCost is what the shared files took of the price of the input, or nil
// without a price.
func sharedCost(cfg config.Config, u store.UsageRow) *float64 {
	u.OutputTokens = 0
	cost, _ := usageCost(cfg, u)
	if cost != nil && u.InputTokens > 0 {
		*cost *= float64(u.SharedTokens) / float64(u.InputTokens)
	}
	return cost
}

// projectNames are the projects that the user gave a name.
func (s *Server) projectNames(r *http.Request) map[int64]string {
	names := map[int64]string{}
	svc, err := session.Projects(s.opts.Sessions)
	if err != nil {
		return names
	}
	list, err := svc.SharedProjects(r.Context(), s.opts.Profile)
	if err != nil {
		s.logHistoryError("usage project names", err)
	}
	for _, p := range list {
		names[p.ID] = p.Name
	}
	return names
}

// projectLabels are the names the user gave to folders in the sidebar.
func (s *Server) projectLabels(r *http.Request) map[string]string {
	labels := map[string]string{}
	svc, ok := s.opts.Sessions.(session.ProjectPrefsService)
	if !ok {
		return labels
	}
	prefs, err := svc.ProjectPrefs(r.Context(), s.opts.Profile)
	if err != nil {
		s.logHistoryError("usage project names", err)
	}
	for _, p := range prefs {
		labels[p.Path] = strings.TrimSpace(p.Label)
	}
	return labels
}
