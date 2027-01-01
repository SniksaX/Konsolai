package web

import (
	"context"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/SniksaX/Konsolai/internal/llm"
)

const (
	// statusWindow is how long one cached row stays fresh. GET /api/status
	// starts at most one probe per model outside it.
	statusWindow = 30 * time.Second
	// statusBudget bounds one background probe so an endpoint that never
	// answers cannot pin a model in flight forever.
	statusBudget = 10 * time.Second
)

// StatusProbe probes one configured model the way the terminal welcome does:
// name is the configured role name ("main", "fast", …) and model its id. The
// entry wires it to llm.Client.Probe for the endpoint behind that name. A nil
// seam keeps every model checking and is the only case with no probe at all.
type StatusProbe func(ctx context.Context, name, model string) llm.ProbeResult

// statusRow is one model in the GET /api/status response. It carries no
// endpoint URL, key or raw probe error.
type statusRow struct {
	Name  string `json:"name"`
	Entry string `json:"entry,omitempty"`
	Model string `json:"model"`
	// Served is what the server offers when the settings have no model id.
	Served    string `json:"served,omitempty"`
	Remote    bool   `json:"remote"`
	Status    string `json:"status"`
	CheckedAt string `json:"checked_at"`
	Vision    bool   `json:"vision"`
}

// statusSource is the server-owned cache behind GET /api/status: one entry per
// configured model name. A request returns the cached row at once and, when
// that row is stale, starts at most one background probe for it.
type statusSource struct {
	probe   StatusProbe
	window  time.Duration
	budget  time.Duration
	now     func() time.Time
	mu      sync.Mutex
	entries map[string]*statusEntry
}

type statusEntry struct {
	row       statusRow
	fetchedAt time.Time // last completed probe
	startedAt time.Time // last started probe
	inFlight  bool
}

func newStatusSource(probe StatusProbe, window time.Duration) *statusSource {
	if window <= 0 {
		window = statusWindow
	}
	return &statusSource{
		probe:   probe,
		window:  window,
		budget:  statusBudget,
		now:     time.Now,
		entries: map[string]*statusEntry{},
	}
}

// serveHTTP answers GET /api/status. The security middleware runs first, so
// the key, Host and Origin checks have already passed. Any method
// other than GET is 405.
func (src *statusSource) serveHTTP(w http.ResponseWriter, r *http.Request, models []Model, add func(body map[string]any)) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "bad_request", "method not allowed")
		return
	}
	rows := make([]statusRow, 0, len(models))
	for _, m := range models {
		row := src.view(m)
		row.Vision = m.Vision
		rows = append(rows, row)
	}
	body := map[string]any{"models": rows}
	add(body)
	writeJSON(w, http.StatusOK, body)
}

// view returns the cached row for one model and starts one background probe
// when that row is stale. It never waits for the probe.
func (src *statusSource) view(m Model) statusRow {
	name, model, remote := m.Name, m.Model, m.Remote
	if src == nil {
		return statusRow{Name: name, Entry: m.Entry, Model: model, Remote: remote, Status: "checking",
			CheckedAt: time.Now().UTC().Format(time.RFC3339)}
	}
	now := src.now()
	src.mu.Lock()
	e := src.entries[name]
	if e == nil {
		e = &statusEntry{row: statusRow{Name: name, Model: model, Remote: remote, Status: "checking",
			CheckedAt: now.UTC().Format(time.RFC3339)}}
		src.entries[name] = e
	}
	if e.row.Entry != m.Entry || e.row.Model != model || e.row.Remote != remote {
		// Another model has this name now: what is known is about the old one.
		e.row.Status, e.row.Served, e.fetchedAt, e.startedAt = "checking", "", time.Time{}, time.Time{}
	}
	// Identity comes from the configured list, never from a probe.
	e.row.Name, e.row.Entry, e.row.Model, e.row.Remote = name, m.Entry, model, remote
	stale := e.fetchedAt.IsZero() || now.Sub(e.fetchedAt) >= src.window
	start := stale && !e.inFlight && src.probe != nil &&
		(e.startedAt.IsZero() || now.Sub(e.startedAt) >= src.window)
	if start {
		e.inFlight = true
		e.startedAt = now
	}
	row := e.row
	src.mu.Unlock()
	if start {
		go src.probeOne(row)
	}
	return row
}

// probeOne runs one background probe and folds its coarse result into the
// cache, unless the name belongs to another model by now. Its context is never the request's, so a finished GET cannot cancel
// a probe that is still useful to the next request.
func (src *statusSource) probeOne(asked statusRow) {
	var (
		res      llm.ProbeResult
		panicked bool
	)
	func() {
		defer func() {
			if recover() != nil {
				panicked = true
			}
		}()
		ctx, cancel := context.WithTimeout(context.Background(), src.budget)
		defer cancel()
		res = src.probe(ctx, asked.Name, asked.Model)
	}()
	now := src.now()
	src.mu.Lock()
	if e := src.entries[asked.Name]; e != nil {
		e.inFlight = false
		same := e.row.Entry == asked.Entry && e.row.Model == asked.Model && e.row.Remote == asked.Remote
		if !panicked && same {
			e.row.Status = statusLabel(res)
			if asked.Model == "" && len(res.IDs) > 0 {
				e.row.Served = res.IDs[0]
			}
			e.row.CheckedAt = now.UTC().Format(time.RFC3339)
			e.fetchedAt = now
		}
	}
	src.mu.Unlock()
}

// statusLabel maps one probe result to the live-ui status. It mirrors the
// terminal welcome labels: an answer is online, a probe that ran out of budget
// or was refused for auth is degraded, and a failed HTTP answer or an
// unreachable host is offline. A slow success stays online because the
// endpoint did answer; the welcome adds its latency-based "slow" on top.
func statusLabel(res llm.ProbeResult) string {
	switch res.Kind {
	case llm.ProbeOK:
		return "online"
	case llm.ProbeSlow, llm.ProbeAuthFailed:
		return "degraded"
	case llm.ProbeHTTPError, llm.ProbeUnreachable:
		return "offline"
	default:
		return "offline"
	}
}

// offline are the settings names of the models that did not answer the last probe. It
// asks nobody: a model that was never probed is not in it.
func (src *statusSource) offline() []string {
	if src == nil {
		return nil
	}
	src.mu.Lock()
	defer src.mu.Unlock()
	var names []string
	for _, e := range src.entries {
		if e.row.Status == "offline" && e.row.Entry != "" {
			names = append(names, e.row.Entry)
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// offlineModels are the models that a new team should not get.
func (s *Server) offlineModels() []string {
	s.mu.Lock()
	src := s.statusSrc
	s.mu.Unlock()
	return src.offline()
}
