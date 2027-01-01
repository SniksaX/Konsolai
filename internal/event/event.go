// Package event is the typed stream between the core turn pipeline and any
// frontend. It carries data only: no ANSI, no markdown, no terminal or network
// imports. Events are version-stamped when encoded to JSON so a frontend can
// reject a stream it does not understand.
package event

import (
	"time"

	"github.com/SniksaX/Konsolai/internal/interaction"
)

// Version is the JSON wire version of every encoded event.
const Version = 1

// Answer kinds.
const (
	AnswerStream = "stream" // streamed answer (panel may replace it)
	AnswerFinal  = "final"  // completed answer rendered after the turn
)

// Notice levels.
const (
	LevelInfo  = "info"
	LevelWarn  = "warn"
	LevelError = "error"
	LevelMuted = "muted"
)

// Turn statuses.
const (
	StatusFinished = "finished"
	StatusAborted  = "aborted"
	StatusFailed   = "failed"
	// StatusDoneWithWarnings: the turn stopped (stall rule or step limit) after
	// its most recent check passed, or it stopped early and the user kept the
	// changes. It is stored as finished with a reason.
	StatusDoneWithWarnings = "done_with_warnings"
)

// Event is one typed stream item. The method is unexported so the set stays
// closed; every value type below is exported and usable by frontends.
type Event interface {
	eventType() string
}

// Type returns the stable JSON type name of an event.
func Type(e Event) string {
	if e == nil {
		return ""
	}
	return e.eventType()
}

// Model describes the model that served a call.
type Model struct {
	Name   string `json:"name,omitempty"`
	ID     string `json:"id,omitempty"`
	Role   string `json:"role,omitempty"`
	Remote bool   `json:"remote,omitempty"`
}

// Pricing is the price per million tokens for a remote model. A nil PriceCached
// means that cached input tokens cost PriceIn.
type Pricing struct {
	Remote      bool     `json:"remote,omitempty"`
	PriceIn     float64  `json:"price_in,omitempty"`
	PriceOut    float64  `json:"price_out,omitempty"`
	PriceCached *float64 `json:"price_cached,omitempty"`
}

// Stats is the data behind the end-of-turn stats line and summary block.
type Stats struct {
	Steps            int           `json:"steps"`
	Rejects          int           `json:"rejects"`
	OutsidePlan      int           `json:"outside_plan"`
	MCPCalls         int           `json:"mcp_calls,omitempty"`
	ReasoningTokens  int           `json:"reasoning_tokens,omitempty"`
	MaxStep          time.Duration `json:"max_step_ns"`
	PromptTokens     int           `json:"prompt_tokens,omitempty"`
	CachedTokens     int           `json:"cached_tokens,omitempty"`
	CompletionTokens int           `json:"completion_tokens,omitempty"`
	ModelTime        time.Duration `json:"model_time_ns,omitempty"`
	ToolTime         time.Duration `json:"tool_time_ns,omitempty"`
	Intent           string        `json:"intent,omitempty"`
	Serving          Model         `json:"serving"`
	Pricing          Pricing       `json:"pricing"`
}

// Plan is the data behind the plan block: the heading and preview plus the
// structured fields a non-terminal frontend needs. AbsolutePaths carries the
// write roots the request named, as shown in the forced-plan preview.
type Plan struct {
	Summary       string   `json:"summary"`
	Preview       string   `json:"preview,omitempty"`
	Steps         []string `json:"steps,omitempty"`
	Files         []string `json:"files,omitempty"`
	Commands      []string `json:"commands,omitempty"`
	MCPTools      []string `json:"mcp_tools,omitempty"`
	AbsolutePaths []string `json:"absolute_paths,omitempty"`
	// Later are those of Files that run code later, so that each asks again.
	// Sealed says that commands run in the sandbox.
	Later  []string `json:"later,omitempty"`
	Sealed bool     `json:"sealed,omitempty"`
}

// TurnStarted opens one turn.
type TurnStarted struct {
	Session string `json:"session,omitempty"`
	Intent  string `json:"intent,omitempty"`
	Model   string `json:"model,omitempty"`
	Role    string `json:"role,omitempty"`
	Remote  bool   `json:"remote,omitempty"`
}

// Busy toggles a labelled busy indicator (spinner) for one frontend id.
type Busy struct {
	ID    string `json:"id"`
	Label string `json:"label,omitempty"`
	On    bool   `json:"on"`
}

// TextDelta is one streamed chunk of answer text.
type TextDelta struct {
	Text string `json:"text"`
}

// AnswerEnded closes the answer text. Kind is AnswerStream or AnswerFinal.
type AnswerEnded struct {
	Text string `json:"text"`
	Kind string `json:"kind"`
}

// ToolStarted announces a tool call.
type ToolStarted struct {
	ID      string `json:"id"`
	Tool    string `json:"tool"`
	Summary string `json:"summary,omitempty"`
	// Mode is the tool's action mode: readonly, mutating, plan or final.
	Mode string `json:"mode,omitempty"`
	// Args is the short argument summary used by the trace (run_shell: the
	// command); the trace truncates and redacts it.
	Args        string `json:"args,omitempty"`
	InPlan      bool   `json:"in_plan,omitempty"`
	OutsidePlan bool   `json:"outside_plan,omitempty"`
	// ApprovedAll marks a mutating call outside the plan that approve-all
	// accepted; the terminal frontend appends its muted note.
	ApprovedAll bool `json:"approved_all,omitempty"`
	// Skipped is duplicate or already shown when the call did not run; the
	// terminal frontend appends the matching historical note.
	Skipped string `json:"skipped,omitempty"`
	// Notes asks the frontend to append the plan/skip notes from the flags.
	// A core that still formats them itself leaves it false.
	Notes bool `json:"notes,omitempty"`
	// Agent is the scout id when a child agent made the call; empty for the
	// main agent.
	Agent string `json:"agent,omitempty"`
	// Description is the model's optional short description of the call
	// (v0.8.3), cleaned and masked; frontends show it instead of Summary.
	Description string `json:"description,omitempty"`
}

// ToolFinished reports a completed tool call.
type ToolFinished struct {
	ID      string `json:"id"`
	Name    string `json:"name,omitempty"`
	OK      bool   `json:"ok"`
	Summary string `json:"summary,omitempty"`
	Meta    string `json:"meta,omitempty"`
	// ExitCode is the process exit status when the tool ran one (nil when the
	// tool has no process or the code was not recorded).
	ExitCode *int `json:"exit_code,omitempty"`
	// Error is the first meaningful failure line (empty on success).
	Error    string        `json:"error,omitempty"`
	Duration time.Duration `json:"duration_ns"`
	// Agent is the scout id when a child agent made the call.
	Agent string `json:"agent,omitempty"`
	// Place is where a shell command ran: sealed, network or host, see
	// interaction.PlaceSealed. It is empty for every other tool.
	Place string `json:"place,omitempty"`
	// Added and Removed are the lines of exactly this edit, for write_file and
	// edit_file. They are nil when that is not known.
	Added   *int `json:"added,omitempty"`
	Removed *int `json:"removed,omitempty"`
}

// ToolRejected reports a refused tool call.
type ToolRejected struct {
	ID     string `json:"id"`
	Tool   string `json:"tool"`
	Reason string `json:"reason"`
	// Args is the short argument summary the historical call line showed.
	Args string `json:"args,omitempty"`
	// Agent is the scout id when a child agent made the call.
	Agent string `json:"agent,omitempty"`
	// Refused marks a call the user refused at the approval prompt. The
	// historical terminal output already shows that prompt and prints nothing.
	Refused bool `json:"refused,omitempty"`
	// Repeated marks a command that already succeeded and was not repeated.
	Repeated bool `json:"repeated,omitempty"`
}

// PlanShown carries the plan block to display.
type PlanShown struct {
	Plan Plan `json:"plan"`
}

// ConfirmRequired carries the neutral question for a plan that needs an answer.
// Its Detail is the same preview the matching PlanShown carries.
type ConfirmRequired struct {
	Question interaction.Question `json:"question"`
}

// DiffStat carries the plain lines of a diff stat (one line per file/row).
type DiffStat struct {
	Files []string `json:"files"`
}

// FileChanged reports one changed file. The v0.8 live contract carries the
// path relative to the session cwd, whether the file is new or deleted, the
// line deltas, and the server-capped unified diff with the truncation flags, so
// a page can show the change the moment it happens.
//
// Kind/Additions/Deletions are the historical fields; they stay for existing
// constructors and are never emitted (both are empty on the frames the core
// publishes), so a page sees only the contract keys.
type FileChanged struct {
	Path          string `json:"path"`
	IsNew         bool   `json:"is_new"`
	IsDeleted     bool   `json:"is_deleted"`
	LinesAdded    int    `json:"lines_added"`
	LinesRemoved  int    `json:"lines_removed"`
	Diff          string `json:"diff"`
	Truncated     bool   `json:"truncated"`
	OriginalBytes int    `json:"original_bytes"`
	// FileCount is above zero when Path is a new folder kept as one change.
	FileCount int `json:"file_count,omitempty"`
	// Historical fields, kept for existing constructors; never set by the core.
	Kind      string `json:"kind,omitempty"`
	Additions int    `json:"additions,omitempty"`
	Deletions int    `json:"deletions,omitempty"`
}

// StatsReady carries the turn statistics.
type StatsReady struct {
	Stats Stats `json:"stats"`
}

// Notice is one short line of feedback.
type Notice struct {
	Level string `json:"level"`
	Text  string `json:"text"`
	// Kept is set when Text says what a try-first turn kept. A color terminal
	// and the page draw it instead of Text.
	Kept *Kept `json:"kept,omitempty"`
	// Once names a notice that a color terminal shows once per start, muted.
	Once string `json:"-"`
}

// Kept is what the user said yes to at the end of a turn.
type Kept struct {
	// Size names it, such as "3 files" and "35 packages".
	Size []string `json:"size"`
	// Commit says that the project is a git repository. Undo says that /undo can
	// take it back.
	Commit bool `json:"commit"`
	Undo   bool `json:"undo"`
}

// TurnEnded closes one turn.
type TurnEnded struct {
	Status   string `json:"status"`
	ExitCode int    `json:"exit_code"`
}

func (TurnStarted) eventType() string     { return "turn_started" }
func (Busy) eventType() string            { return "busy" }
func (TextDelta) eventType() string       { return "text_delta" }
func (AnswerEnded) eventType() string     { return "answer_ended" }
func (ToolStarted) eventType() string     { return "tool_started" }
func (ToolFinished) eventType() string    { return "tool_finished" }
func (ToolRejected) eventType() string    { return "tool_rejected" }
func (PlanShown) eventType() string       { return "plan_shown" }
func (ConfirmRequired) eventType() string { return "confirm_required" }
func (DiffStat) eventType() string        { return "diff_stat" }
func (FileChanged) eventType() string     { return "file_changed" }
func (StatsReady) eventType() string      { return "stats_ready" }
func (Notice) eventType() string          { return "notice" }
func (TurnEnded) eventType() string       { return "turn_ended" }
