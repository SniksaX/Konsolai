package turn

import (
	"context"
	"fmt"
	"slices"
	"sync"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/repo"
	"github.com/SniksaX/Konsolai/internal/scout"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/trace"
)

// maxOneModel is the most code, in tokens, that agents.mode auto leaves to one
// model, however large its context window is.
const maxOneModel = 100000

// agentsMode is the turn's own choice, else agents.mode.
func (r *Runner) agentsMode(req Request) string {
	if mode, ok := config.ParseAgentsMode(req.SubAgents); ok {
		return mode
	}
	return r.Profile.AgentsMode()
}

// offerScouts reports whether the turn has scouts, and why in words for the
// user. With auto the project must be too big for one model, so in any other
// one the turn is the same as with off.
func (r *Runner) offerScouts(ctx context.Context, client *llm.Client, req Request, plan effortPlan, sessionID, cwd, root string) (why string, offer bool) {
	mode := r.agentsMode(req)
	if mode == config.AgentsOff || !plan.agents {
		return "", false
	}
	if mode == config.AgentsAuto && !req.BringBack {
		// The main model may not have been asked yet, and then its window is not known.
		_, _ = client.ResolveModel(ctx)
	}
	window := client.ContextWindow()
	if window < minScoutWindow {
		return "", false
	}
	if mode == config.AgentsOn {
		return "On", true
	}
	limit := min(window/2, maxOneModel)
	if !bigProject(ctx, heldKey(sessionID, cwd), root, limit) {
		return "", false
	}
	r.agentsActive = true
	r.limitRequests(client, r.Profile.MainEndpoint())
	// Rounded down, so it stays true.
	return "Auto: this project has more than " + thousands(limit/1000) + " tokens of code", true
}

// thousands writes n thousand like 100,000.
func thousands(n int) string { return fmt.Sprintf("%d,000", n) }

type projectSize struct {
	session, root string
	limit         int
}

var (
	sizesMu sync.Mutex
	sizes   = map[projectSize]bool{}
)

// bigProject reports whether the project has more code than limit tokens. The
// answer stays the same for the session.
func bigProject(ctx context.Context, session, root string, limit int) bool {
	key := projectSize{session, root, limit}
	sizesMu.Lock()
	big, known := sizes[key]
	sizesMu.Unlock()
	if known {
		return big
	}
	big, err := repo.BigCode(ctx, root, 4*int64(limit))
	if err != nil {
		trace.Warn("agents", "the size of the project is not known", "error", err.Error())
		return false
	}
	sizesMu.Lock()
	defer sizesMu.Unlock()
	if len(sizes) >= 1000 {
		clear(sizes)
	}
	sizes[key] = big
	return big
}

// limitRequests makes a client share the request limit of its endpoint, as every
// client does in a turn with scouts.
func (r *Runner) limitRequests(c *llm.Client, endpoint string) {
	c.SetConcurrency(config.ParallelDefaultFor(endpoint))
	c.SetMaxParallel(r.Profile.EndpointParallel(endpoint))
	c.SetStickySlots(r.Profile.StickySlotsMode())
}

// AgentWhys says for each stored run why its turn had scouts, "" when that was
// not stored. It reads it from the call that started the run: its id, or the
// last call before the run that names the agent.
func AgentWhys(runs []store.AgentRun, acts []store.ActionRow) []string {
	out := make([]string, len(runs))
	for i, run := range runs {
		for _, a := range slices.Backward(acts) {
			agent, why := scout.WhyOf(a.Tool, a.Meta)
			if why == "" {
				continue
			}
			if run.ToolCallID != "" && a.ToolCallID == run.ToolCallID ||
				agent == run.Agent && a.StartedAt != nil && !a.StartedAt.After(run.StartedAt) {
				out[i] = why
				break
			}
		}
	}
	return out
}
