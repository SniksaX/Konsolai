package event

// The live-visibility events of the v0.8 contract: a frontend that shows a turn
// while it runs receives these between the historical frames. They are data
// only; a frontend that does not understand them may ignore them, and the
// terminal sink renders nothing for them, so frozen terminal recordings stay
// byte-identical.

// Model status phases of one running model call.
const (
	// ModelWaitingFirstToken is the time before the model produced its first
	// streamed delta.
	ModelWaitingFirstToken = "waiting_first_token"
	// ModelThinking is a reasoning model producing reasoning tokens.
	ModelThinking = "thinking"
	// ModelStreaming is the model producing visible content tokens.
	ModelStreaming = "streaming"
)

// ModelStatus reports what the model call that is running right now is doing.
// Tokens is the streamed delta count of the current phase (0 before the first
// delta); ElapsedMS is the time since the call started. A live frontend
// coalesces the frames to at most one per 250 ms.
type ModelStatus struct {
	Phase     string `json:"phase"`
	Tokens    int    `json:"tokens"`
	ElapsedMS int64  `json:"elapsed_ms"`
}

// ToolOutput is one live chunk of a running tool's output. ID is the tool-call
// id of the running call, Delta the text bytes observed since the previous
// frame (stdout and stderr in arrival order). Truncated is true on the single
// frame that closes a tool whose live output reached the 256 KiB cap; no later
// frame for that tool follows.
type ToolOutput struct {
	ID        string `json:"id"`
	Delta     string `json:"delta"`
	Truncated bool   `json:"truncated"`
	// Agent is the scout id when a child agent runs the tool.
	Agent string `json:"agent,omitempty"`
}

// ReasoningDelta is one coalesced, masked piece of the model's reasoning text
// while a call runs (v0.8.3). The page shows it as a collapsed Thinking block;
// the terminal ignores it.
type ReasoningDelta struct {
	Delta string `json:"delta"`
	// Agent is the scout id when a child agent reasons; empty for the main
	// agent.
	Agent string `json:"agent,omitempty"`
}

// ModelRetry says that a model call failed on its way and is made again. What the
// page and the terminal showed of that call counts for nothing (v1.0).
type ModelRetry struct {
	// Reason says in plain words what happened.
	Reason string `json:"reason"`
	// Attempt is the number of this extra try, from 1, and Of how many there are.
	Attempt int   `json:"attempt"`
	Of      int   `json:"of"`
	WaitMS  int64 `json:"wait_ms"`
	// Offline says that the call waits until the connection is back, at most WaitMS.
	Offline bool `json:"offline,omitempty"`
	// Agent is the scout id when a child agent makes the call.
	Agent string `json:"agent,omitempty"`
}

// Plan step statuses a PlanProgress carries (v0.8.3).
const (
	StepInProgress = "in_progress"
	StepDone       = "done"
	StepFailed     = "failed"
	StepSkipped    = "skipped"
)

// PlanProgress reports the status of one step of the approved plan (v0.8.3).
// Step is the step's id: its 1-based index in the plan's steps, the same list
// the plan_shown event and the stored propose_plan arguments hold, so no new
// storage is needed. Konsolai marks step 1 in progress on approval; the model
// reports the rest with plan_progress. The page shows it in the to-do panel;
// the terminal ignores it.
type PlanProgress struct {
	Step   int    `json:"step"`
	Status string `json:"status"`
	// Note is the call's short description, masked; empty when none.
	Note string `json:"note,omitempty"`
	// Agent and TaskID are additive (group 4): the agent/task that did the
	// step, when the plan step references one.
	Agent  string `json:"agent,omitempty"`
	TaskID string `json:"task_id,omitempty"`
}

func (ModelStatus) eventType() string    { return "model_status" }
func (ToolOutput) eventType() string     { return "tool_output" }
func (ReasoningDelta) eventType() string { return "reasoning_delta" }
func (ModelRetry) eventType() string     { return "model_retry" }
func (PlanProgress) eventType() string   { return "plan_progress" }

// LiveEventSink is the optional capability of a frontend that renders the live
// visibility stream (model status, live tool output, live file changes). The
// terminal sink and the headless event recorder do not opt in: their bytes and
// event sequences stay exactly as recorded. A sink that opts in receives the
// new kinds between the historical ones.
type LiveEventSink interface {
	WantsLiveEvents() bool
}

// WantsLiveEvents reports whether s opted into the live-visibility stream.
func WantsLiveEvents(s Sink) bool {
	if s == nil {
		return false
	}
	if c, ok := s.(LiveEventSink); ok {
		return c.WantsLiveEvents()
	}
	return false
}

// IsLiveVisibility reports whether e is one of the live-visibility events of
// the v0.8 stream (file changes, model status, live tool output). The terminal
// sink ignores exactly these kinds where the historical sink printed nothing.
func IsLiveVisibility(e Event) bool {
	switch e.(type) {
	case FileChanged, ModelStatus, ToolOutput, ModelCall, AgentStarted, AgentEnded:
		return true
	}
	return false
}
