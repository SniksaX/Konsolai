package event

// AgentNow is what a member of a team does between two steps (v1.2). Each one says all
// that the one before said, so only the newest of a member counts. An empty phase means
// that no model call runs, and nothing else that can take long.
type AgentNow struct {
	Agent string `json:"agent"`
	// Phase is one of the phases of ModelStatus, NowCommand, NowPage, or "".
	Phase  string `json:"phase"`
	Tokens int    `json:"tokens"`
	// Text is the end of what the member thinks in this call, or its command, masked.
	Text string `json:"text"`
	// Since is when the command or the look began, in milliseconds since 1970.
	Since int64 `json:"since,omitempty"`
}

// A member runs a command, or looks at its page in the browser.
const (
	NowCommand = "command"
	NowPage    = "page"
)

func (AgentNow) eventType() string { return "agent_now" }
