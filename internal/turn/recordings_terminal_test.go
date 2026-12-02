package turn

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/intent"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/sysctx"
	"github.com/SniksaX/Konsolai/internal/ui"
	"github.com/creack/pty"
)

// Batch 2 Step 0 terminal recordings: the answer panel on a real PTY with colour,
// the plain / NO_COLOR / non-TTY variants, and a spinner start/stop on a fake
// TTY with a fixed clock. These pin the exact bytes the terminal frontend gets.
var batch2TermRecordings = map[string]batchRecording{}

func batch2FixedTheme(on bool) func() {
	if !on {
		return ui.ForceTheme(ui.Palette{})
	}
	return ui.ForceTheme(ui.Palette{Enabled: true, Truecolor: true, Scheme: "glacier"})
}

func batch2AnswerInto(t *testing.T, client *llm.Client, r *Runner, plain bool) batchRecording {
	t.Helper()
	code, _, _, _, _ := r.runAnswer(context.Background(), client, client, sysctx.Snapshot{}, nil, nil,
		"show me", "", agent.AnswerPrompt, false, Request{Plain: plain},
		intent.Decision{Intent: intent.Answer}, 0)
	return batchRecording{Code: code}
}

// batch2TTYAnswer runs one answer whose Out is a real PTY, as the REPL has.
func batch2TTYAnswer(t *testing.T, content string, plain, panel bool) batchRecording {
	return batch2TTYAnswerColor(t, content, plain, panel, true)
}

func batch2TTYAnswerColor(t *testing.T, content string, plain, panel, colour bool) batchRecording {
	t.Helper()
	client, _ := newBatch2Provider(t, llm.Message{Role: llm.RoleAssistant, Content: content})
	ptmx, tty, err := pty.Open()
	if err != nil {
		t.Skip("no ptmx:", err)
	}
	defer ptmx.Close()
	_ = pty.Setsize(tty, &pty.Winsize{Rows: 24, Cols: 80})
	restore := batch2FixedTheme(colour)
	defer restore()
	t.Setenv("COLUMNS", "80")
	t.Setenv("LINES", "24")

	r := batch2Runner(t, client)
	r.Profile.UI.AnswerPanel = panel
	r.Profile.UI.JSONMaxLines = 40
	r.Out = tty
	var errb bytes.Buffer
	r.Sink = ui.NewEventSink(ui.EventSinkOptions{
		Out: tty, Err: &errb, Plain: plain,
		Panel: panel, JSONMaxLines: 40,
	})
	var mu sync.Mutex
	var got bytes.Buffer
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = io.Copy(&got, ptmx)
	}()
	rec := batch2AnswerInto(t, client, r, plain)
	_ = tty.Close()
	<-done
	mu.Lock()
	rec.Out = got.String()
	rec.Err = errb.String()
	mu.Unlock()
	return rec
}

func batch2BufferAnswer(t *testing.T, content string, plain, color bool) batchRecording {
	t.Helper()
	client, _ := newBatch2Provider(t, llm.Message{Role: llm.RoleAssistant, Content: content})
	restore := batch2FixedTheme(color)
	defer restore()
	r := batch2Runner(t, client)
	var out, errb bytes.Buffer
	r.Out, r.Err = &out, &errb
	r.Sink = ui.NewEventSink(ui.EventSinkOptions{
		Out: &out, Err: &errb, Plain: plain,
		Panel: r.Profile.AnswerPanelOn(), JSONMaxLines: r.Profile.JSONMaxLines(),
	})
	rec := batch2AnswerInto(t, client, r, plain)
	rec.Out, rec.Err = out.String(), errb.String()
	return rec
}

func batch2Spinner(t *testing.T) batchRecording {
	t.Helper()
	var buf bytes.Buffer
	fixed := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	restore := ui.TestHook(&buf, true, time.Hour, func() time.Time { return fixed })
	defer restore()
	themeRestore := ui.ForceTheme(ui.Palette{Enabled: true, Truecolor: true, Scheme: "glacier"})
	defer themeRestore()
	stop := ui.Start("thinking")
	time.Sleep(10 * time.Millisecond)
	stop()
	return batchRecording{Out: buf.String()}
}

func batch2TermCases(t *testing.T) map[string]func() batchRecording {
	return map[string]func() batchRecording{
		"answer-panel-colour-tty": func() batchRecording {
			return batch2TTYAnswer(t, "A short answer with `code` and a list:\n- one\n- two", false, true)
		},
		"answer-plain-tty": func() batchRecording {
			return batch2TTYAnswer(t, "A plain **answer** here.", true, false)
		},
		"answer-no-colour":   func() batchRecording { return batch2BufferAnswer(t, "A NO_COLOR **answer**.", false, false) },
		"answer-non-tty":     func() batchRecording { return batch2BufferAnswer(t, "A non-TTY **answer**.", false, false) },
		"spinner-start-stop": func() batchRecording { return batch2Spinner(t) },
	}
}

func TestBatch2TerminalRecordings(t *testing.T) {
	if len(batch2TermRecordings) == 0 {
		t.Skip("terminal recordings data not present yet")
	}
	cases := batch2TermCases(t)
	names := make([]string, 0, len(cases))
	for name := range cases {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		name := name
		t.Run(name, func(t *testing.T) {
			want, ok := batch2TermRecordings[name]
			if !ok {
				t.Fatalf("no terminal recording for %q", name)
			}
			got := cases[name]()
			if got.Out != want.Out {
				t.Fatalf("Out differs\n got: %q\nwant: %q", got.Out, want.Out)
			}
			if got.Err != want.Err {
				t.Fatalf("Err differs\n got: %q\nwant: %q", got.Err, want.Err)
			}
		})
	}
}

// TestRecordBatch2Terminal regenerates the terminal data file.
func TestRecordBatch2Terminal(t *testing.T) {
	if os.Getenv("KONSOLAI_RECORD") != "1" {
		t.Skip("set KONSOLAI_RECORD=1 to regenerate the recordings")
	}
	cases := batch2TermCases(t)
	names := make([]string, 0, len(cases))
	for name := range cases {
		names = append(names, name)
	}
	sort.Strings(names)
	var b strings.Builder
	b.WriteString("// Code generated by KONSOLAI_RECORD=1 go test ./internal/turn -run TestRecordBatch2Terminal; DO NOT EDIT.\n\n")
	b.WriteString("package turn\n\nfunc init() {\n\tbatch2TermRecordings = map[string]batchRecording{\n")
	for _, name := range names {
		rec := cases[name]()
		fmt.Fprintf(&b, "\t\t%q: {Out: %q, Err: %q},\n", name, rec.Out, rec.Err)
	}
	b.WriteString("\t}\n}\n")
	if err := os.WriteFile("recordings_terminal_data_test.go", []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("gofmt", "-w", "recordings_terminal_data_test.go").CombinedOutput(); err != nil {
		t.Fatalf("gofmt data: %v %s", err, out)
	}
	t.Logf("wrote recordings_terminal_data_test.go with %d recordings", len(names))
}
