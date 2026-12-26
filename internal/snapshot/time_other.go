//go:build !linux

package snapshot

import (
	"os"
	"time"
)

// changeTime is not known here, so every text is compared.
func changeTime(os.FileInfo) time.Time { return time.Time{} }
