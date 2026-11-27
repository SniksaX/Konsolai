package turn

import (
	"sort"
	"strings"
	"testing"
)

// TestBatch2SinkParity is the permanent Batch 2 parity harness after the
// recording helpers started wiring a terminal ui.EventSink: the frozen Step 0
// recordings are the oracle, and every scenario must reproduce them exactly
// through the typed sink path. Provider requests and prompts are compared too.
func TestBatch2SinkParity(t *testing.T) {
	cases := batch2Cases(t)
	names := make([]string, 0, len(cases))
	for name := range cases {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		name := name
		t.Run(name, func(t *testing.T) {
			want, ok := batch2Recordings[name]
			if !ok {
				t.Fatalf("no recording for %q", name)
			}
			got := cases[name]()
			if got.Out != want.Out {
				t.Fatalf("Out differs from the recording\n got: %q\nwant: %q", got.Out, want.Out)
			}
			if got.Err != want.Err {
				t.Fatalf("Err differs from the recording\n got: %q\nwant: %q", got.Err, want.Err)
			}
			if got.Code != want.Code {
				t.Fatalf("exit code %d, want %d", got.Code, want.Code)
			}
			if strings.Join(got.Provider, "\n---\n") != strings.Join(want.Provider, "\n---\n") {
				t.Fatalf("provider requests differ from the recording")
			}
			if strings.Join(got.Prompts, "\n---\n") != strings.Join(want.Prompts, "\n---\n") {
				t.Fatalf("prompts differ from the recording")
			}
		})
	}
}
