package ui

import "fmt"

// ToolHiddenLines is the line printed after the live shell output was capped.
// It keeps the historical bytes, including the palette dimming.
func ToolHiddenLines(hidden int) string {
	return Dim(fmt.Sprintf("    … %d more lines hidden (/output to show all)", hidden))
}
