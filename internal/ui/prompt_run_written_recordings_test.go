package ui

import (
	"bytes"
	"io"
	"testing"
)

// runWrittenPromptRecording is the new prompt recording for the never-auto
// "runs a file written earlier in this turn" question. It is deliberately
// separate from the plan prompt recordings so no existing recording changes.
const runWrittenPromptRecording = "\n" +
	"this runs a file written earlier in this turn: scripts/run.sh\n" +
	"    1 ./scripts/run.sh\n" +
	"[y]es [n]o [a]ll [q]uit  ✗ rejected\n\n"

func TestRunWrittenPromptRecording(t *testing.T) {
	restore := ForceTheme(Palette{})
	defer restore()
	i := 0
	keys := []byte("n")
	SetKeyReader(func() (byte, error) {
		if i >= len(keys) {
			return 0, io.EOF
		}
		b := keys[i]
		i++
		return b, nil
	})
	defer SetKeyReader(nil)
	var out bytes.Buffer
	p := NewPrompter(&out, true)
	d, _, err := p.ConfirmRunWritten("this runs a file written earlier in this turn: scripts/run.sh", "./scripts/run.sh")
	if err != nil {
		t.Fatal(err)
	}
	if d != Reject {
		t.Fatalf("decision %v", d)
	}
	if got := out.String(); got != runWrittenPromptRecording {
		t.Fatalf("recording changed\n got: %q\nwant: %q", got, runWrittenPromptRecording)
	}
}
