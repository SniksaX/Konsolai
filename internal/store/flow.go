package store

import "slices"

// FlowTool names the action row that says how a turn went: the flow, the
// questions, the time and what became of the changes. No tool has this name.
const FlowTool = "turn_flow"

// StoppedMeta is the meta of a command that was running when its turn was
// stopped. It has no exit code.
const StoppedMeta = "stopped"

// WithoutFlow leaves out the rows that no tool wrote, for a view of what a turn
// did.
func WithoutFlow(rows []ActionRow) []ActionRow {
	return slices.DeleteFunc(slices.Clone(rows), func(r ActionRow) bool { return r.Tool == FlowTool })
}
