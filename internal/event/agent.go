package event

// Scout agent statuses carried by AgentEnded.
const (
	AgentDone    = "done"
	AgentPartial = "partial"
	AgentFailed  = "failed"
	AgentStopped = "stopped"
)

// AgentStarted opens one scout run inside a turn. It is a live-visibility
// kind: the page shows a row and a trajectory lane for the scout, and the
// terminal and headless sinks ignore it. The tool, model and question frames
// of the scout carry the same Agent id.
type AgentStarted struct {
	Agent string `json:"agent"`
	// Name is the agent's readable name (v0.9.0); the id stays the key.
	Name string `json:"name,omitempty"`
	// CallID is the main agent's scout tool call that started this scout.
	CallID string `json:"call_id,omitempty"`
	Task   string `json:"task"`
	Model  string `json:"model,omitempty"`
	// Why says for the user why the turn has sub-agents: "On", or "Auto: " and
	// the size of the project.
	Why string `json:"why,omitempty"`
	// Effort is the agent's effort preset (low, medium or max), v0.9.0.
	Effort    string `json:"effort,omitempty"`
	StartedAt string `json:"started_at"`
}

// AgentEnded closes one scout run: its status (done, partial, failed or
// stopped), the masked summary it returned, its tokens and its wall time.
type AgentEnded struct {
	Agent      string `json:"agent"`
	Name       string `json:"name,omitempty"`
	Status     string `json:"status"`
	Summary    string `json:"summary,omitempty"`
	Error      string `json:"error,omitempty"`
	TokensIn   int    `json:"tokens_in"`
	TokensOut  int    `json:"tokens_out"`
	DurationMS int64  `json:"duration_ms"`
}

func (AgentStarted) eventType() string { return "agent_started" }
func (AgentEnded) eventType() string   { return "agent_ended" }
