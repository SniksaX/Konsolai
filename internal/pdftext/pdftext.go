// Package pdftext reads the text of a PDF. A PDF can be made to attack its
// reader, so pdftotext runs only in the sandbox: without network, with little
// memory and for a short time.
package pdftext

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"

	"github.com/SniksaX/Konsolai/internal/limits"
	"github.com/SniksaX/Konsolai/internal/sandbox"
)

const (
	// MaxBytes is the largest PDF.
	MaxBytes = 32 << 20
	// MaxText is the most text that a PDF can give, in bytes.
	MaxText = 4 << 20

	maxTime   = 30 * time.Second
	maxMemory = 1 << 30
)

// The texts are for the user.
var (
	ErrNoTool   = errors.New("Konsolai reads a PDF with pdftotext, which is not installed. Install the package poppler-utils (on Arch Linux: poppler) and add the file again.")
	ErrSize     = fmt.Errorf("A PDF can have at most %d MB.", MaxBytes>>20)
	ErrTooLong  = fmt.Errorf("This PDF has more than %d MB of text. Share the part that you need.", MaxText>>20)
	ErrNoText   = errors.New("This PDF has no text, only pictures of its pages, as from a scanner. Konsolai cannot read it.")
	ErrBroken   = errors.New("This PDF cannot be read. It is broken, or it needs a password.")
	ErrLocked   = errors.New("This PDF does not allow to copy its text.")
	ErrTime     = fmt.Errorf("Reading this PDF took more than %d seconds, so Konsolai stopped it. Share the part that you need.", maxTime/time.Second)
	ErrNoMemory = errors.New("Too little memory is free to read a PDF now. Close some programs and add the file again.")
)

// NoSandboxError says why a PDF cannot be read here.
type NoSandboxError struct{ Status sandbox.Status }

func (e *NoSandboxError) Error() string {
	text := "Konsolai reads a PDF only in the sandbox, because a PDF can attack the program that reads it"
	if e.Status.State == sandbox.Unsupported {
		return text + ". This system has no sandbox."
	}
	text += ", and the sandbox does not work here: " + e.Status.Reason + "."
	if e.Status.Fix != "" {
		text += " To fix it, " + e.Status.Fix + "."
	}
	return text
}

// Is reports whether a file is a PDF.
func Is(data []byte) bool {
	// Some programs write a few bytes before the header, and readers accept it.
	return bytes.Contains(data[:min(len(data), 1024)], []byte("%PDF-"))
}

// Reader reads PDFs, one at a time.
type Reader struct {
	engine sandbox.Engine
	tool   func() string
	dir    string
	one    chan struct{}
	time   time.Duration
}

// Shared is the reader of this process.
var Shared = sync.OnceValue(func() *Reader {
	dir := ""
	if cache, err := os.UserCacheDir(); err == nil {
		dir = filepath.Join(cache, "konsolai", "pdf")
	}
	return newReader(sandbox.New(sandbox.Options{}), func() string { return sandbox.SystemTool("pdftotext") }, dir)
})

func newReader(engine sandbox.Engine, tool func() string, dir string) *Reader {
	return &Reader{engine: engine, tool: tool, dir: dir, one: make(chan struct{}, 1), time: maxTime}
}

// Text returns the text of a PDF, or one of the errors above.
func (r *Reader) Text(ctx context.Context, pdf []byte) ([]byte, error) {
	if len(pdf) > MaxBytes {
		return nil, ErrSize
	}
	select {
	case r.one <- struct{}{}:
		defer func() { <-r.one }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if s := r.engine.Status(ctx); s.State != sandbox.Active {
		return nil, &NoSandboxError{Status: s}
	}
	tool := r.tool()
	if tool == "" {
		return nil, ErrNoTool
	}
	// The box needs a folder. This one is always empty.
	if err := os.MkdirAll(r.dir, 0o700); err != nil {
		return nil, err
	}
	layer, err := r.engine.Open(ctx, sandbox.Turn{Project: r.dir, Throwaway: true, Shared: func(context.Context) ([]sandbox.SharedFile, error) {
		return []sandbox.SharedFile{{Name: "in.pdf", Data: pdf}}, nil
	}})
	if err != nil {
		return nil, err
	}
	defer layer.Close()
	run, stop := context.WithTimeout(ctx, r.time)
	defer stop()
	out := &output{stop: stop}
	line := fmt.Sprintf("ulimit -c 0; ulimit -t %d; ulimit -v %d; exec %s -enc UTF-8 -nopgbrk %s/in.pdf - 2>/dev/null",
		maxTime/time.Second, maxMemory>>10, tool, sandbox.SharedDir)
	done, err := layer.Run(run, sandbox.Command{Line: line, ReadOnly: true, Out: out})
	var short limits.Limited
	switch {
	case out.full:
		return nil, ErrTooLong
	case ctx.Err() != nil:
		return nil, ctx.Err()
	case errors.Is(err, context.DeadlineExceeded):
		return nil, ErrTime
	case errors.As(err, &short):
		return nil, ErrNoMemory
	case err != nil:
		return nil, err
	case done.ExitCode == 128+int(syscall.SIGXCPU), done.ExitCode == 128+int(syscall.SIGKILL):
		return nil, ErrTime
	case done.ExitCode == 3:
		return nil, ErrLocked
	case done.ExitCode != 0 || done.OutputCut:
		return nil, ErrBroken
	}
	text := clean(out.Bytes())
	if bytes.IndexFunc(text, func(c rune) bool { return unicode.IsLetter(c) || unicode.IsDigit(c) }) < 0 {
		return nil, ErrNoText
	}
	return text, nil
}

// clean takes out what a text file of a project may not have.
func clean(text []byte) []byte {
	return []byte(strings.TrimSpace(strings.Map(func(c rune) rune {
		if c == '\n' || c == '\t' || !unicode.IsControl(c) {
			return c
		}
		return -1
	}, strings.ToValidUTF8(string(text), ""))) + "\n")
}

// output keeps the text and ends the program when there is too much of it.
type output struct {
	bytes.Buffer
	stop context.CancelFunc
	full bool
}

func (o *output) Write(p []byte) (int, error) {
	if o.full || o.Len()+len(p) > MaxText {
		o.full = true
		o.stop()
		return len(p), nil
	}
	return o.Buffer.Write(p)
}
