package ui

import (
	"bytes"
	"io"
	"strings"
	"testing"
)

// These pin the Prompter decision seam the interaction refactor will move:
// key to decision mapping, Ctrl+C/Esc, EOF, approve-all scope and auto-approve.
func TestIntegratorPromptCtrlCQuits(t *testing.T) {
	p, w, out := testPrompter(t)
	if _, err := w.Write([]byte{0x03}); err != nil {
		t.Fatal(err)
	}
	d, _, err := p.Confirm("do it", "")
	if err != nil ||
		d != Quit {
		t.Fatalf("%v %v", d, err)
	}
	if !strings.Contains(out.String(), "quit") {
		t.Fatalf("no quit echo: %q", out.String())
	}
}

func TestIntegratorPromptEscapeQuits(t *testing.T) {
	p, w, _ := testPrompter(t)
	if _, err := w.Write([]byte{0x1b}); err != nil {
		t.Fatal(err)
	}
	d, _, err := p.Confirm("do it", "")
	if err != nil || d != Quit {
		t.Fatalf("%v %v", d, err)
	}
}

func TestIntegratorPromptEOFIsAnError(t *testing.T) {
	var out bytes.Buffer
	p := &Prompter{out: &out, read: func() (byte, error) { return 0, io.EOF }}
	_, _, err := p.Confirm("do it", "")
	if err == nil || !strings.Contains(err.Error(), "ui: read prompt") {
		t.Fatalf("want wrapped read error, got %v", err)
	}
}

func TestIntegratorPromptApproveAllSkipsNormalButNotForced(t *testing.T) {
	p, w, out := testPrompter(t)
	if _, err := w.Write([]byte("a")); err != nil {
		t.Fatal(err)
	}
	d, _, err := p.Confirm("first", "")
	if err != nil || d != ApproveAll {
		t.Fatalf("%v %v", d, err)
	}
	d, _, err = p.Confirm("second", "")
	if err != nil || d != Approve {
		t.Fatalf("approve-all should answer the next normal ask: %v %v", d, err)
	}
	if strings.Contains(out.String(), "second") {
		t.Fatalf("approve-all still painted the second prompt: %q", out.String())
	}
	if _, err := w.Write([]byte("n")); err != nil {
		t.Fatal(err)
	}
	d, _, err = p.ConfirmForced("forced", "")
	if err != nil || d != Reject {
		t.Fatalf("forced ask must ignore approve-all: %v %v", d, err)
	}
	if !strings.Contains(out.String(), "forced") {
		t.Fatalf("forced ask was not painted: %q", out.String())
	}
}

func TestIntegratorPromptAutoApproveNeverAsks(t *testing.T) {
	var out bytes.Buffer
	p := &Prompter{autoApprove: true, out: &out}
	if d, _, err := p.Confirm("x", ""); err != nil || d != Approve {
		t.Fatalf("%v %v", d, err)
	}
	if d, _, err := p.ConfirmForced("y", ""); err != nil || d != Approve {
		t.Fatalf("%v %v", d, err)
	}
	if out.Len() != 0 {
		t.Fatalf("auto-approve wrote %q", out.String())
	}
}

func TestIntegratorPromptRejectEcho(t *testing.T) {
	p, w, out := testPrompter(t)
	if _, err := w.Write([]byte("n")); err != nil {
		t.Fatal(err)
	}
	if d, _, err := p.Confirm("do it", ""); err != nil || d != Reject {
		t.Fatalf("%v %v", d, err)
	}
	if !strings.Contains(out.String(), "✗ rejected") {
		t.Fatalf("missing reject echo: %q", out.String())
	}
}
