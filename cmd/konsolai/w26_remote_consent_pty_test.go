package main

// WEB-26: the remote-model consent must be "interactive" only when the answer
// can actually be read where the question reads it (stdin/editor), and the
// question must not be shown when it cannot be answered. A terminal on
// stdout/stderr alone (the maintainer's `</dev/null | cat` shell) is NOT enough.
// These tests drive the real binary with real PTYs and a fake remote provider
// that counts requests, for every stdin/stdout/stderr terminal combination.

import (
	"bytes"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/creack/pty"
)

// w26Buffer is a goroutine-safe capture target for the PTY readers and the
// prompt poller.
type w26Buffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *w26Buffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *w26Buffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func (b *w26Buffer) Len() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Len()
}

type w26IO struct {
	stdinTTY  bool
	stdoutTTY bool
	stderrTTY bool
	answer    string // written to stdin's PTY when stdinTTY
}

type w26Result struct {
	code   int
	stdout string
	stderr string
}

// w26Run starts the real binary with the requested stream kinds. PTY terminals
// are read in the background and echoed into the captured text; an answer is
// typed only after the [y/N] prompt appears (or after a short deadline so an
// unanswerable case still finishes).
func w26Run(t *testing.T, bin, endpoint string, allowRemoteConfig bool, params w26IO, args ...string) w26Result {
	t.Helper()
	cmd := exec.Command(bin, append([]string{"--plain"}, args...)...)
	cmd.Dir = t.TempDir()
	cmd.Env = allowRemoteChildEnv(t, endpoint, allowRemoteConfig)

	var outBuf, errBuf w26Buffer
	var ptyFiles []*os.File
	openPTY := func() (*os.File, *os.File) {
		m, s, err := pty.Open()
		if err != nil {
			t.Fatalf("pty.Open: %v", err)
		}
		ptyFiles = append(ptyFiles, m, s)
		return m, s
	}
	var stdinMaster *os.File
	if params.stdinTTY {
		m, s := openPTY()
		cmd.Stdin = s
		stdinMaster = m
	} else {
		null, err := os.Open(os.DevNull)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = null.Close() })
		cmd.Stdin = null
	}
	var stdoutMaster, stderrMaster *os.File
	if params.stdoutTTY {
		m, s := openPTY()
		cmd.Stdout = s
		stdoutMaster = m
	} else {
		cmd.Stdout = &outBuf
	}
	if params.stderrTTY {
		m, s := openPTY()
		cmd.Stderr = s
		stderrMaster = m
	} else {
		cmd.Stderr = &errBuf
	}
	var readers sync.WaitGroup
	readPTY := func(m *os.File, dst *w26Buffer) {
		readers.Add(1)
		go func() {
			defer readers.Done()
			buf := make([]byte, 4096)
			for {
				n, err := m.Read(buf)
				if n > 0 {
					dst.Write(buf[:n])
				}
				if err != nil {
					return
				}
			}
		}()
	}
	if stdoutMaster != nil {
		readPTY(stdoutMaster, &outBuf)
	}
	if stderrMaster != nil {
		readPTY(stderrMaster, &errBuf)
	}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start: %v", err)
	}
	// Wait for the prompt before typing the answer, so a test that answers
	// proves the question was actually shown.
	if params.answer != "" && stdinMaster != nil {
		deadline := time.Now().Add(5 * time.Second)
		for {
			text := outBuf.String() + errBuf.String()
			if strings.Contains(text, "[y/N]") {
				break
			}
			if time.Now().After(deadline) {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		if _, err := stdinMaster.WriteString(params.answer); err != nil {
			t.Fatalf("write answer: %v", err)
		}
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case <-done:
	case <-time.After(scaledTestWait(30 * time.Second)):
		_ = cmd.Process.Kill()
		t.Fatal("konsolai did not finish within the deadline")
	}
	// Give the PTY readers a moment to drain the final bytes, then close.
	closeFiles := func() {
		for _, f := range ptyFiles {
			_ = f.Close()
		}
	}
	closeFiles()
	readers.Wait()
	code := cmd.ProcessState.ExitCode()
	return w26Result{code: code, stdout: outBuf.String(), stderr: errBuf.String()}
}

func w26Provider(t *testing.T) (*allowRemoteProvider, string, string) {
	t.Helper()
	provider := &allowRemoteProvider{}
	endpoint, host := w25RemoteEndpoint(t, provider.handler())
	return provider, endpoint, host
}

func w26Args(extra ...string) []string {
	return append([]string{"--intent", "answer"}, append(extra, "say hi in three words")...)
}

func w26AssertRefused(t *testing.T, res w26Result, provider *allowRemoteProvider) {
	t.Helper()
	if res.code != 6 {
		t.Fatalf("refused remote run exit %d, want 6; stdout %q stderr %q", res.code, res.stdout, res.stderr)
	}
	if got := provider.requests.Load(); got != 0 {
		t.Fatalf("the refused run made %d provider requests", got)
	}
	if strings.Contains(res.stderr, "[y/N]") || strings.Contains(res.stdout, "[y/N]") {
		t.Fatalf("an unanswerable run printed a consent question:\nstdout %q\nstderr %q", res.stdout, res.stderr)
	}
}

func TestW26RemoteConsentUsesTheAnswerStream(t *testing.T) {
	if _, err := os.Stat("/dev/ptmx"); err != nil {
		t.Skip("no /dev/ptmx")
	}
	bin := e2eKonsolai(t)
	allTTY := w26IO{stdinTTY: true, stdoutTTY: true, stderrTTY: true}

	t.Run("a all terminals asks y", func(t *testing.T) {
		provider, endpoint, _ := w26Provider(t)
		res := w26Run(t, bin, endpoint, true, w26IO{stdinTTY: true, stdoutTTY: true, stderrTTY: true, answer: "y\n"}, w26Args()...)
		if res.code != 0 {
			t.Fatalf("exit %d; stdout %q stderr %q", res.code, res.stdout, res.stderr)
		}
		if !strings.Contains(res.stdout+res.stderr, "[y/N]") {
			t.Fatalf("no y/N question was shown:\n%q\n%q", res.stdout, res.stderr)
		}
		if provider.requests.Load() == 0 {
			t.Fatal("the consented run made no provider request")
		}
	})
	t.Run("a all terminals asks n", func(t *testing.T) {
		provider, endpoint, _ := w26Provider(t)
		res := w26Run(t, bin, endpoint, true, w26IO{stdinTTY: true, stdoutTTY: true, stderrTTY: true, answer: "n\n"}, w26Args()...)
		if res.code != 6 {
			t.Fatalf("declined run exit %d, want 6; stdout %q stderr %q", res.code, res.stdout, res.stderr)
		}
		if provider.requests.Load() != 0 {
			t.Fatalf("declined run made %d provider requests", provider.requests.Load())
		}
		for _, bad := range []string{"--allow-remote", "/remote allow"} {
			if strings.Contains(res.stderr, bad) {
				t.Fatalf("one-shot decline message names %q: %q", bad, res.stderr)
			}
		}
	})
	t.Run("a flag changes nothing on a terminal", func(t *testing.T) {
		provider, endpoint, _ := w26Provider(t)
		res := w26Run(t, bin, endpoint, true, w26IO{stdinTTY: true, stdoutTTY: true, stderrTTY: true, answer: "n\n"}, w26Args("--allow-remote")...)
		if res.code != 6 {
			t.Fatalf("exit %d with the flag on a terminal, want 6 (it must still ask); stdout %q stderr %q", res.code, res.stdout, res.stderr)
		}
		if provider.requests.Load() != 0 {
			t.Fatal("the flag bypassed the terminal question")
		}
		if !strings.Contains(res.stdout+res.stderr, "[y/N]") {
			t.Fatal("the flag suppressed the terminal question")
		}
	})

	// The maintainer's shell: stdin /dev/null, stderr a terminal, stdout piped.
	maintainer := w26IO{stdinTTY: false, stdoutTTY: false, stderrTTY: true}
	t.Run("b unanswerable stdin refuses before asking", func(t *testing.T) {
		provider, endpoint, host := w26Provider(t)
		res := w26Run(t, bin, endpoint, true, maintainer, w26Args()...)
		w26AssertRefused(t, res, provider)
		for _, want := range []string{"this run cannot read an answer (stdin is not a terminal)", "--allow-remote", host, "privacy.allow_remote"} {
			if !strings.Contains(res.stderr, want) {
				t.Fatalf("refusal misses %q:\n%s", want, res.stderr)
			}
		}
	})
	t.Run("b --allow-remote proceeds", func(t *testing.T) {
		provider, endpoint, _ := w26Provider(t)
		res := w26Run(t, bin, endpoint, true, maintainer, w26Args("--allow-remote")...)
		if res.code != 0 {
			t.Fatalf("exit %d; stdout %q stderr %q", res.code, res.stdout, res.stderr)
		}
		if provider.requests.Load() == 0 {
			t.Fatal("the consented run made no provider request")
		}
		if strings.Contains(res.stderr, "[y/N]") || strings.Contains(res.stdout, "[y/N]") {
			t.Fatal("the unanswerable run printed a consent question")
		}
	})
	t.Run("b stdout terminal stderr pipe refuses before asking", func(t *testing.T) {
		provider, endpoint, _ := w26Provider(t)
		res := w26Run(t, bin, endpoint, true, w26IO{stdinTTY: false, stdoutTTY: true, stderrTTY: false}, w26Args()...)
		w26AssertRefused(t, res, provider)
		if !strings.Contains(res.stderr, "this run cannot read an answer") {
			t.Fatalf("refusal misses the unanswerable wording: %q", res.stderr)
		}
	})
	t.Run("c stdin terminal stdout piped asks and proceeds", func(t *testing.T) {
		provider, endpoint, _ := w26Provider(t)
		res := w26Run(t, bin, endpoint, true, w26IO{stdinTTY: true, stdoutTTY: false, stderrTTY: true, answer: "y\n"}, w26Args()...)
		if res.code != 0 {
			t.Fatalf("exit %d; stdout %q stderr %q", res.code, res.stdout, res.stderr)
		}
		if !strings.Contains(res.stderr, "[y/N]") {
			t.Fatalf("no question was asked when stdin is a terminal: %q", res.stderr)
		}
		if provider.requests.Load() == 0 {
			t.Fatal("the consented run made no provider request")
		}
	})
	t.Run("c stdin terminal stdout piped asks and a no refuses", func(t *testing.T) {
		provider, endpoint, _ := w26Provider(t)
		res := w26Run(t, bin, endpoint, true, w26IO{stdinTTY: true, stdoutTTY: false, stderrTTY: true, answer: "n\n"}, w26Args()...)
		if res.code != 6 {
			t.Fatalf("exit %d, want 6; stdout %q stderr %q", res.code, res.stdout, res.stderr)
		}
		if provider.requests.Load() != 0 {
			t.Fatal("declined run made a provider request")
		}
		if !strings.Contains(res.stderr, "[y/N]") {
			t.Fatalf("no question was asked when stdin is a terminal: %q", res.stderr)
		}
	})
	t.Run("d nothing is a terminal refuses as unanswerable", func(t *testing.T) {
		provider, endpoint, _ := w26Provider(t)
		res := w26Run(t, bin, endpoint, true, w26IO{}, w26Args()...)
		w26AssertRefused(t, res, provider)
		if !strings.Contains(res.stderr, "this run cannot read an answer (stdin is not a terminal)") {
			t.Fatalf("refusal misses the unanswerable wording: %q", res.stderr)
		}
	})
	t.Run("d nothing terminal with the flag proceeds", func(t *testing.T) {
		provider, endpoint, _ := w26Provider(t)
		res := w26Run(t, bin, endpoint, true, w26IO{}, w26Args("--allow-remote")...)
		if res.code != 0 {
			t.Fatalf("exit %d; stdout %q stderr %q", res.code, res.stdout, res.stderr)
		}
		if provider.requests.Load() == 0 {
			t.Fatal("the consented run made no provider request")
		}
	})
	t.Run("e privacy allow_remote false wins over the flag", func(t *testing.T) {
		provider, endpoint, _ := w26Provider(t)
		for _, params := range []w26IO{allTTY, maintainer, {}} {
			res := w26Run(t, bin, endpoint, false, params, w26Args("--allow-remote")...)
			if res.code != 6 {
				t.Fatalf("privacy refusal exit %d, want 6 (%+v); stdout %q stderr %q", res.code, params, res.stdout, res.stderr)
			}
			if !strings.Contains(res.stderr, "privacy.allow_remote") {
				t.Fatalf("privacy refusal misses privacy.allow_remote: %q", res.stderr)
			}
			if provider.requests.Load() != 0 {
				t.Fatalf("privacy refusal made %d provider requests", provider.requests.Load())
			}
		}
	})
	t.Run("e --yes alone never consents", func(t *testing.T) {
		provider, endpoint, host := w26Provider(t)
		res := w26Run(t, bin, endpoint, true, maintainer, w26Args("--yes")...)
		w26AssertRefused(t, res, provider)
		for _, want := range []string{"--allow-remote", host} {
			if !strings.Contains(res.stderr, want) {
				t.Fatalf("--yes refusal misses %q: %q", want, res.stderr)
			}
		}
	})
}
