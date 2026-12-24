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
	keysMu   sync.Mutex
	keysFn   KeyReader
	keysDrop func()
)

// SetKeyReader installs the reader confirm uses instead of opening /dev/tty.
// Pass nil to restore the default stdin reader. The REPL sets this to
// readline's key reader so typed-ahead bytes are not lost.
func SetKeyReader(fn KeyReader) {
	setKeys(fn, nil)
}

// SetTerminalKeys is SetKeyReader for an editor that reads the terminal. drop
// forgets the keys that the editor read and did not use yet.
func SetTerminalKeys(fn KeyReader, drop func()) {
	setKeys(fn, drop)
}

func setKeys(fn KeyReader, drop func()) {
	keysMu.Lock()
	keysFn, keysDrop = fn, drop
	keysMu.Unlock()
}

// forgetTyped drops what was typed before a question: it is no answer to it.
// Keys that do not come from the terminal stay.
func (i *Interactor) forgetTyped() {
	keysMu.Lock()
	fn, drop := keysFn, keysDrop
	keysMu.Unlock()
	if i.opts.In != nil || drop == nil && (fn != nil || i.lineReader() != nil) {
		return
	}
	if drop != nil {
		drop()
	}
	if f, done := terminalInput(); f != nil {
		drain(f, 0)
		done()
	}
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

// keyPause is the longest wait for the second byte of a key, and keyEnd that
// for its other bytes. Tests replace them.
var keyPause, keyEnd = 40 * time.Millisecond, 500 * time.Millisecond

// skipSequence reads the rest of an arrow or another key that sends several
// bytes after Esc. It reports false for the Esc key itself, and for a sequence
// without an end, whose rest must not become an answer.
func skipSequence(read KeyReader) bool {
	f, done := terminalInput()
	defer done()
	if f == nil {
		return false
	}
	// Without raw mode a terminal shows its input only after Enter, and the
	// rest of a slow key would look like no rest at all.
	if st, err := term.MakeRaw(int(f.Fd())); err == nil {
		defer func() { _ = term.Restore(int(f.Fd()), st) }()
	}
	return endOfKey(func(pause time.Duration) (byte, bool) {
		if !waiting(f, pause) {
			return 0, false
		}
		b, err := read()
		return b, err == nil
	})
}

// endOfKey reads up to the last byte of a key and reports whether it came. next
// waits for one byte.
func endOfKey(next func(time.Duration) (byte, bool)) bool {
	b, ok := next(keyPause)
	for ok && b == 0x1b { // Alt and an arrow, in some terminals
		b, ok = next(keyPause)
	}
	if !ok || b != '[' && b != 'O' {
		return ok // Alt and a letter
	}
	c, ok := next(keyEnd)
	if ok && b == '[' && c == '[' { // F1 to F5 of the Linux console
		_, ok = next(keyEnd)
		return ok
	}
	for ok && c >= 0x20 && c <= 0x3f { // such as 1;2 for Shift
		if c == '$' { // the end of a key with Shift in rxvt
			if c, ok = next(keyPause); !ok {
				return true
			}
			continue
		}
		c, ok = next(keyEnd)
	}
	if ok && c == 0x1b {
		return endOfKey(next)
	}
	return ok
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
