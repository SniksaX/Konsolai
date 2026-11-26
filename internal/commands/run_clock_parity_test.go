package commands

import (
	"context"
	"reflect"
	"regexp"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/interaction/fake"
	"github.com/SniksaX/Konsolai/internal/llm"
)

// TestRunClockSeamParity proves the /run clock seam is behaviour-frozen: the
// default wall clock and a frozen clock produce byte-identical output once the
// measured duration is normalized, which is exactly what the pre-seam version
// wrote.
func TestRunClockSeamParity(t *testing.T) {
	if reflect.ValueOf(runNow).Pointer() != reflect.ValueOf(time.Now).Pointer() ||
		reflect.ValueOf(runElapsed).Pointer() != reflect.ValueOf(time.Since).Pointer() {
		t.Fatalf("run clock seam defaults are not the wall clock")
	}
	var ms = regexp.MustCompile(`[0-9]+(\.[0-9]+)?(ms|s)`)
	normalize := func(s string) string { return ms.ReplaceAllString(s, "<elapsed>") }
	for _, c := range []struct {
		name string
		code string
		port func() *fake.Interactor
	}{
		{"echo", "echo hi", nil},
		{"approve", "touch sample.txt", func() *fake.Interactor { return fake.New(interaction.Answer{Choice: interaction.ChoiceApprove}) }},
		{"fail", "exit 1", func() *fake.Interactor { return fake.New(interaction.Answer{Choice: interaction.ChoiceApprove}) }},
	} {
		c := c
		t.Run(c.name, func(t *testing.T) {
			run := func(frozen bool) (string, string, int) {
				env, out, errb := b2RecordingEnv(t)
				env.Cwd = t.TempDir()
				env.LoadHistory = func(context.Context, int) []histItem {
					return []histItem{{ID: "s1", Msgs: []llm.Message{{
						Role: llm.RoleAssistant, Content: "```bash\n" + c.code + "\n```\n",
					}}}}
				}
				if c.port != nil {
					env.Interactor = c.port()
				}
				if frozen {
					frozenRunClock(t)
				}
				code := runRun(context.Background(), env, nil)
				return out.String(), errb.String(), code
			}
			realOut, realErr, realCode := run(false)
			frozenOut, frozenErr, frozenCode := run(true)
			if normalize(realOut) != normalize(frozenOut) {
				t.Fatalf("clock seam changed Out\nreal:   %q\nfrozen: %q", realOut, frozenOut)
			}
			if normalize(realErr) != normalize(frozenErr) {
				t.Fatalf("clock seam changed Err\nreal:   %q\nfrozen: %q", realErr, frozenErr)
			}
			if realCode != frozenCode {
				t.Fatalf("clock seam changed exit code %d -> %d", realCode, frozenCode)
			}
		})
	}
}
