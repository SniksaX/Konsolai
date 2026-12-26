// Package limits keeps the commands and apps that Konsolai starts from taking
// all memory of the computer. One limit counts for all of them together. When it
// is reached, Konsolai itself stops the one that uses the most, before the
// kernel has to look for memory.
//
// There are two ways. With systemd each command gets a control group: the kernel
// counts, slows a fast program down near the limit, and also limits the number
// of processes. Without it Konsolai adds up the memory of the processes.
package limits

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Kind is what is started.
type Kind int

const (
	// Sandboxed is a command in the sandbox.
	Sandboxed Kind = iota
	// Host is a command on the machine.
	Host
	// App is an app that stays after the turn.
	App
)

const (
	// defaultReserve stays free for the user's other programs.
	defaultReserve = 2 << 30
	// leastRoom is what a command must get, or it does not start.
	leastRoom = 256 << 20
	// LeastMax is the smallest limit that can be set.
	LeastMax = 512 << 20
)

// Options configures New.
type Options struct {
	// Max is the most memory for everything together. 0 is half of the RAM.
	Max int64
	// Reserve is what stays free for other programs. 0 is 2 GB.
	Reserve int64
	// NoSystemd uses the way without systemd.
	NoSystemd bool
}

// Shared is the group of this process. Everything that starts a command or an
// app of the model uses it.
var Shared = sync.OnceValue(func() *Group { return New(Options{}) })

// Limited is an error that says that a limit stopped a command, or that it did
// not start for want of memory. Error is the text for the user.
type Limited interface {
	error
	// Model is the text for the model.
	Model() string
}

// Stop says why Konsolai stopped a command or an app.
type Stop struct {
	// Used is what it had, All what everything of Konsolai had together, and
	// Limit what all may have.
	Used, All, Limit int64
	After            time.Duration
	// Scarce says that other programs left less than the usual limit.
	Scarce bool
}

// shared says that others had a part of the memory that matters.
func (s *Stop) shared() bool { return s.All-s.Used >= s.Limit/8 }

// At is the size that every text names: what it had when others had a part, and
// else the limit, which a measurement misses by a little.
func (s *Stop) At() int64 {
	if s.shared() {
		return s.Used
	}
	return s.Limit
}

func (s *Stop) Error() string {
	text := fmt.Sprintf("Stopped at %s of memory after %s", Size(s.At()), duration(s.After))
	if s.shared() {
		text += fmt.Sprintf(": together with the other commands and apps of Konsolai it reached the limit of %s", Size(s.Limit))
	}
	text += "."
	text += " Your computer was protected."
	if s.Scarce {
		text += " Other programs left no more memory; close some to give it more."
	}
	return text
}

// StoppedMeta starts the short text of a stopped command; the size follows.
const StoppedMeta = "stopped at "

// NotStartedMeta starts that of a command that did not start; the reason follows.
const NotStartedMeta = "not started: "

func (s *Stop) Model() string {
	const look = " Look for an endless loop or a list that keeps growing."
	if s.shared() {
		return fmt.Sprintf("Stopped: all commands and apps of Konsolai together used more than %s of memory, and this one used the most, %s. The same code can do it again.", Size(s.Limit), Size(s.Used)) + look
	}
	return fmt.Sprintf("Stopped: this command used more than %s of memory. The same code will do it again.", Size(s.Limit)) + look
}

// NoRoom says that too little memory is free to start a command.
type NoRoom struct {
	// Room is what the command could have had.
	Room int64
	// Own says that Konsolai's own commands and apps use it. All is what they
	// have, and Limit what they may have.
	Own        bool
	All, Limit int64
	reserve    int64
}

func (n *NoRoom) Error() string {
	if n.Own {
		return fmt.Sprintf("Not started: the running commands and apps of Konsolai already use %s of the %s of memory that they may have. Stop the app or wait for the other command, then try again.", Size(n.All), Size(n.Limit))
	}
	return fmt.Sprintf("Not started: too little memory is free. Konsolai keeps %s for your other programs, which leaves %s for this. Close some programs or browser tabs, then try again.", Size(n.reserve), Size(n.Room))
}

func (n *NoRoom) Model() string {
	if n.Own {
		return fmt.Sprintf("Not started: the running commands and apps of Konsolai already use %s of the %s of memory that they may have. Do not try again now. Tell the user to stop the running app, or wait until the other command ended.", Size(n.All), Size(n.Limit))
	}
	return "Not started: too little memory is free on this computer. This says nothing about the command. Do not try again now. Tell the user to close some programs."
}

// Size is a size for a text.
func Size(n int64) string {
	if n = max(n, 0); n >= 1<<30 {
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	}
	return fmt.Sprintf("%d MB", n>>20)
}

func duration(d time.Duration) string {
	switch {
	case d < 10*time.Second:
		return fmt.Sprintf("%.1f s", d.Seconds())
	case d < 2*time.Minute:
		return fmt.Sprintf("%.0f s", d.Seconds())
	case d < 2*time.Hour:
		return fmt.Sprintf("%.0f min", d.Minutes())
	}
	return fmt.Sprintf("%.0f h", d.Hours())
}

// ParseSize reads a limit such as "4GB" or "1500 MB". "" and "auto" are 0, the
// automatic limit.
func ParseSize(s string) (int64, error) {
	s = strings.ToUpper(strings.TrimSpace(s))
	if s == "" || s == "AUTO" {
		return 0, nil
	}
	bad := errors.New(`must be a size such as 4GB or 1500MB, or auto`)
	number := strings.TrimRight(s, "GMIB ")
	unit := map[string]float64{"GB": 1 << 30, "G": 1 << 30, "GIB": 1 << 30, "MB": 1 << 20, "M": 1 << 20, "MIB": 1 << 20}[strings.TrimSpace(s[len(number):])]
	n, err := strconv.ParseFloat(number, 64)
	if err != nil || unit == 0 || math.IsNaN(n) || n*unit > 1<<50 {
		return 0, bad
	}
	if n*unit < LeastMax {
		return 0, errors.New("must be at least " + Size(LeastMax))
	}
	return int64(n * unit), nil
}
