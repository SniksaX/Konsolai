package snapshot

import (
	"os"
	"syscall"
	"time"
)

// changeTime is when the file or its settings changed last. No program can set it.
func changeTime(fi os.FileInfo) time.Time {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return time.Unix(st.Ctim.Unix())
	}
	return time.Time{}
}
