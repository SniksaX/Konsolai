package turn

import (
	"sort"
	"strings"
	"testing"
)

// TestBatch2SinkParity is the permanent Batch 2 parity harness: every Step 0
// scenario runs twice, once through the legacy nil-sink writers and once with a
// terminal event sink wired into the same buffers, and the bytes, exit code,
// provider requests and prompts must match exactly. The Step 0 recording data is
// not touched.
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
			batch2SinkParity = false
			legacy := cases[name]()
			batch2SinkParity = true
			wired := cases[name]()
			batch2SinkParity = false
			if wired.Out != legacy.Out {
				t.Fatalf("Out differs with a wired sink\nlegacy: %q\n wired: %q", legacy.Out, wired.Out)
			}
			if wired.Err != legacy.Err {
				t.Fatalf("Err differs with a wired sink\nlegacy: %q\n wired: %q", legacy.Err, wired.Err)
			}
			if wired.Code != legacy.Code {
				t.Fatalf("exit code %d, want %d", wired.Code, legacy.Code)
			}
			if strings.Join(wired.Provider, "\n") != strings.Join(legacy.Provider, "\n") {
				t.Fatalf("provider requests differ with a wired sink")
			}
			if strings.Join(wired.Prompts, "\n") != strings.Join(legacy.Prompts, "\n") {
				t.Fatalf("prompts differ with a wired sink")
			}
		})
	}
}
