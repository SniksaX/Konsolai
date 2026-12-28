//go:build !linux

package look

import "io"

// Inside runs in the box, and there is none on this system.
func Inside(string, io.Writer) int { return 2 }
