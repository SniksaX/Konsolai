package redact

import (
	"strings"
	"testing"
)

func streamPieces(st *Stream, pieces ...string) string {
	var b strings.Builder
	for _, p := range pieces {
		b.WriteString(st.Write(p))
	}
	b.WriteString(st.Flush())
	return b.String()
}

// TestStreamMasksASecretSplitAtEveryPosition: one output with a key, a kv
// password and a database URL password, cut in two at every byte. The
// emitted text never holds a secret and equals masking the whole output.
func TestStreamMasksASecretSplitAtEveryPosition(t *testing.T) {
	key := "sk-" + strings.Repeat("Q7", 20)
	pass := "qaFake" + "Passw0rd"
	out := strings.Repeat("ordinary build output line\n", 5) +
		"using " + key + " now\npassword: " + pass + "\npostgres://u:" + pass + "@db.example.test/app done\n" +
		strings.Repeat("tail line\n", 3)
	want := String(out)
	for i := 0; i <= len(out); i++ {
		got := streamPieces(&Stream{}, out[:i], out[i:])
		if strings.Contains(got, key) || strings.Contains(got, pass) {
			t.Fatalf("split at %d leaked a secret:\n%s", i, got)
		}
		if got != want {
			t.Fatalf("split at %d: got\n%q\nwant\n%q", i, got, want)
		}
	}
}

// TestStreamKeepsNormalOutputInOrder: output with no secret comes out
// unchanged and in order, and all but about the hold before the end of the
// stream.
func TestStreamKeepsNormalOutputInOrder(t *testing.T) {
	var lines []string
	for i := 0; i < 50; i++ {
		lines = append(lines, "line "+strings.Repeat("x", i%7)+" ok\n")
	}
	st := &Stream{}
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(st.Write(l))
	}
	before := b.Len()
	b.WriteString(st.Flush())
	if b.String() != strings.Join(lines, "") {
		t.Fatalf("output changed or reordered:\n%q", b.String())
	}
	// The hold plus the rest of one short line.
	if before == 0 || b.Len()-before > 2*StreamHold {
		t.Fatalf("held back %d bytes until the end, want at most %d", b.Len()-before, 2*StreamHold)
	}
}
