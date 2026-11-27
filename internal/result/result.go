// Package result is the neutral data a command returns to a frontend. It holds
// no terminal, ANSI, network or HTTP dependency: styles are enum names and
// tables are unaligned cells, so any frontend renders them itself.
package result

// Version is the JSON wire version of every encoded value.
const Version = 1

// Align and style names. A frontend maps them to its own presentation.
const (
	AlignLeft  = "left"
	AlignRight = "right"

	StyleNone    = ""
	StyleMuted   = "muted"
	StyleAccent  = "accent"
	StyleSuccess = "success"
	StyleWarn    = "warn"
	StyleError   = "error"
	StyleHeading = "heading"
	StyleMeta    = "meta"
)

// Notice and check levels.
const (
	LevelInfo   = "info"
	LevelMuted  = "muted"
	LevelWarn   = "warn"
	LevelError  = "error"
	LevelOK     = "ok"
	LevelFail   = "fail"
	LevelFailed = "failed"
)

// Item is one piece of command output. The method is unexported so the set
// stays closed; every value type below is exported.
type Item interface {
	itemType() string
}

// Type returns the stable JSON type name of an item.
func Type(it Item) string {
	if it == nil {
		return ""
	}
	return it.itemType()
}

// Result is a command's complete answer. ExitCode is the process exit code the
// frontend returns after rendering.
type Result struct {
	Items       []Item       `json:"items,omitempty"`
	ExitCode    int          `json:"exit_code,omitempty"`
	SideEffects []SideEffect `json:"side_effects,omitempty"`
}

// Side-effect kinds. A data command reports them; the frontend executes them.
const (
	// SideEffectCursorColor asks the terminal frontend to apply the configured
	// cursor colour. Detail is "on" when the effect writes bytes.
	SideEffectCursorColor = "cursor_color"
)

// SideEffect is one change the command made outside the result stream (a file
// write, a session change), so a frontend can show or undo it.
type SideEffect struct {
	Kind   string `json:"kind"`
	Path   string `json:"path,omitempty"`
	Detail string `json:"detail,omitempty"`
}

// Text is ordinary output. Markdown asks the frontend to render it.
type Text struct {
	Text     string `json:"text"`
	Markdown bool   `json:"markdown,omitempty"`
}

// Column describes one table column. Header may be empty.
type Column struct {
	Header string `json:"header,omitempty"`
	Align  string `json:"align,omitempty"`
	Style  string `json:"style,omitempty"`
}

// Cell is one table cell with an optional style name.
type Cell struct {
	Text  string `json:"text"`
	Style string `json:"style,omitempty"`
}

// Run is one styled segment of inline text. Style is one of the Style names;
// the frontend paints it and writes no separator of its own.
type Run struct {
	Text  string `json:"text"`
	Style string `json:"style,omitempty"`
}

// Runs is one or more styled segments written back to back.
type Runs struct {
	Runs []Run `json:"runs"`
}

// Table is unaligned data; the frontend computes widths and padding. NoPad
// keeps the last cell of each row unpadded, for a frozen trailing column.
type Table struct {
	Columns []Column `json:"columns,omitempty"`
	Rows    [][]Cell `json:"rows"`
	NoPad   bool     `json:"no_pad,omitempty"`
}

// KeyValue is one aligned label/value row.
type KeyValue struct {
	Key   string `json:"key"`
	Value string `json:"value"`
	Style string `json:"style,omitempty"`
}

// KeyValues is a label/value block aligned by the frontend.
type KeyValues struct {
	Rows []KeyValue `json:"rows"`
}

// Heading is one standalone heading line.
type Heading struct {
	Text string `json:"text"`
}

// List is a simple list; Ordered numbers the items.
type List struct {
	Items   []string `json:"items"`
	Ordered bool     `json:"ordered,omitempty"`
}

// FileDiff is one file's unified diff.
type FileDiff struct {
	Path string `json:"path"`
	Diff string `json:"diff,omitempty"`
}

// Diff is a set of file diffs.
type Diff struct {
	Files []FileDiff `json:"files"`
}

// Check is one status line.
type Check struct {
	Level  string `json:"level"`
	Label  string `json:"label"`
	Detail string `json:"detail,omitempty"`
	Fix    string `json:"fix,omitempty"`
}

// Status is a set of checks.
type Status struct {
	Checks []Check `json:"checks"`
}

// Notice is one short feedback line.
type Notice struct {
	Level string `json:"level"`
	Text  string `json:"text"`
}

// Progress is one progress report.
type Progress struct {
	Label   string `json:"label"`
	Current int    `json:"current"`
	Total   int    `json:"total,omitempty"`
}

// Error is one error line.
type Error struct {
	Text string `json:"text"`
}

func (Text) itemType() string      { return "text" }
func (Table) itemType() string     { return "table" }
func (Heading) itemType() string   { return "heading" }
func (Runs) itemType() string      { return "runs" }
func (KeyValues) itemType() string { return "key_values" }
func (List) itemType() string      { return "list" }
func (Diff) itemType() string      { return "diff" }
func (Status) itemType() string    { return "status" }
func (Notice) itemType() string    { return "notice" }
func (Progress) itemType() string  { return "progress" }
func (Error) itemType() string     { return "error" }
