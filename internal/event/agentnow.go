package event

// AgentNow is what a worker of a team does between two steps (v1.2). Each one says all
// that the one before said, so only the newest of a worker counts. An empty phase means
// that no model call runs.
type AgentNow struct {
	Agent string `json:"agent"`
	// Phase is one of the phases of ModelStatus, or "".
	Phase  string `json:"phase"`
	Tokens int    `json:"tokens"`
	// Text is the end of what the worker thinks in this call, masked.
	Text string `json:"text"`
}

func (AgentNow) eventType() string { return "agent_now" }
