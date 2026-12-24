package ui

import (
	"errors"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"
	"golang.org/x/term"
)

// KeyReader returns the next user key from the input the REPL already owns.
type KeyReader func() (byte, error)

var (
	keysMu sync.Mutex
	keysFn KeyReader
)

// SetKeyReader installs the reader confirm uses instead of opening /dev/tty.
// Pass nil to restore the default stdin reader. The REPL sets this to
// readline's key reader so typed-ahead bytes are not lost.
func SetKeyReader(fn KeyReader) {
	keysMu.Lock()
	keysFn = fn
	keysMu.Unlock()
}

// ReadKey returns the next user key from the shared reader (REPL leftovers
// first) or stdin /dev/tty.
func ReadKey() (byte, error) {
	if fn := currentKeyReader(); fn != nil {
		return fn()
	}
	return readStdinKey()
}

func currentKeyReader() KeyReader {
	keysMu.Lock()
	fn := keysFn
	keysMu.Unlock()
	return fn
}

// terminalInput is the terminal the user types on: stdin, or the terminal of
// the process when stdin is a pipe. Without one it is nil.
func terminalInput() (f *os.File, done func()) {
	if term.IsTerminal(int(os.Stdin.Fd())) {
		return os.Stdin, func() {}
	}
	f, err := os.OpenFile(ttyPath, os.O_RDONLY, 0)
	if err != nil {
		return nil, func() {}
	}
	return f, func() { _ = f.Close() }
}

// waiting reports input that arrives within d. A terminal rejects
// SetReadDeadline, so this polls.
func waiting(f *os.File, d time.Duration) bool {
	fds := []unix.PollFd{{Fd: int32(f.Fd()), Events: unix.POLLIN}}
	for {
		n, err := unix.Poll(fds, int(d.Milliseconds()))
		if errors.Is(err, unix.EINTR) {
			continue
		}
		return err == nil && n > 0 && fds[0].Revents&unix.POLLIN != 0
	}
}

// drain takes what was typed or pasted and not read yet, also a line without
// its end. It stops after a pause of d.
func drain(f *os.File, d time.Duration) string {
	if f == nil || !term.IsTerminal(int(f.Fd())) {
		return ""
	}
	st, err := term.MakeRaw(int(f.Fd()))
	if err != nil {
		return ""
	}
	defer func() { _ = term.Restore(int(f.Fd()), st) }()
	var out strings.Builder
	buf := make([]byte, 4096)
	for waiting(f, d) {
		n, err := f.Read(buf)
		if err != nil || n == 0 {
			break
		}
		out.Write(buf[:n])
	}
	return out.String()
}

// skipSequence reads the rest of an arrow or another key that sends several
// bytes after Esc. It reports false for the Esc key itself.
func skipSequence(read KeyReader) bool {
	const pause = 40 * time.Millisecond
	f, done := terminalInput()
	defer done()
	if f == nil || !waiting(f, pause) {
		return false
	}
	b, err := read()
	if err != nil || b != '[' && b != 'O' {
		return err == nil
	}
	for waiting(f, pause) {
		c, err := read()
		if err != nil || b == 'O' || c >= 0x40 && c <= 0x7e {
			break
		}
	}
	return true
}

func readStdinKey() (byte, error) {
	r := io.Reader(os.Stdin)
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		f, err := os.OpenFile("/dev/tty", os.O_RDONLY, 0)
		if err != nil {
			var b [1]byte
			n, rerr := os.Stdin.Read(b[:])
			if rerr != nil {
				return 0, rerr
			}
			if n == 0 {
				return 0, io.EOF
			}
			return b[0], nil
		}
		defer f.Close()
		r = f
		fd = int(f.Fd())
	}
	if term.IsTerminal(fd) {
		st, err := term.MakeRaw(fd)
		if err == nil {
			defer func() { _ = term.Restore(fd, st) }()
		}
	}
	var b [1]byte
	n, err := r.Read(b[:])
	if err != nil {
		return 0, err
	}
	if n == 0 {
		return 0, io.EOF
	}
	return b[0], nil
}
