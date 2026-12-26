package web

// WEB-33 (3)(4): the exact display command and the action outcome fields the
// page's Work rows need. These are unit tests over the JSON builders: the stored
// row carries the decision/error/reason, the API exposes it additively.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/store"
)

func TestDisplayCommandPreservesExactCommand(t *testing.T) {
	workspace := filepath.Join("/tmp", "web33", "project")
	home := filepath.Join("/tmp", "web33", "home")
	t.Setenv("HOME", home)
	cases := []struct {
		name string
		cmd  string
		want string
	}{
		{
			name: "bun inline import keeps quotes and spaces",
			cmd:  `bun -e 'import { x } from "./a.ts"'`,
			want: `bun -e 'import { x } from "./a.ts"'`,
		},
		{
			name: "assignment keeps quotes and the variable",
			cmd:  `TMPROOT="$tmp" bun run build`,
			want: `TMPROOT="$tmp" bun run build`,
		},
		{
			name: "interior spaces are not collapsed",
			cmd:  `printf "a  b"   && echo done`,
			want: `printf "a  b"   && echo done`,
		},
		{
			name: "workspace becomes a dot",
			cmd:  "cd " + workspace + " && cat ./x",
			want: "cd . && cat ./x",
		},
		{
			name: "home becomes a tilde",
			cmd:  "cat " + filepath.Join(home, ".config", "x"),
			want: "cat ~/.config/x",
		},
		{
			name: "empty stays empty",
			cmd:  "   ",
			want: "",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := displayCommand(tc.cmd, workspace); got != tc.want {
				t.Fatalf("displayCommand(%q) = %q, want %q", tc.cmd, got, tc.want)
			}
		})
	}
	// The cap keeps the first 119 runes and appends the ellipsis.
	long := strings.Repeat("x", 140)
	capped := displayCommand(long, workspace)
	if !strings.HasSuffix(capped, "…") || len([]rune(capped)) != 120 {
		t.Fatalf("capped command has %d runes and suffix %q", len([]rune(capped)), capped[len(capped)-1:])
	}
}

// actionFields decodes one action JSON row into a generic map so the test can
// pin the exact wire fields (the frontend types require decision string and
// is_error bool, and the outcome flags are optional booleans).
func actionFields(t *testing.T, row store.ActionRow, workspace string) map[string]any {
	t.Helper()
	rows := pageActionRows([]store.ActionRow{row}, workspace)
	if len(rows) != 1 {
		t.Fatalf("%d action rows, want 1", len(rows))
	}
	raw, err := json.Marshal(rows[0])
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	return fields
}

func TestActionJSONExposesBlockedDeniedTimeoutAndCommand(t *testing.T) {
	workspace := filepath.Join("/tmp", "web33", "project")
	blocked := store.ActionRow{
		Seq: 1, Tool: "run_shell", Args: []byte(`{"cmd":"bun -e 'import { x } from \"./a.ts\"'"}`),
		Kind: "mutating", Decision: "gate_blocked", IsError: true,
		Meta:   "",
		Output: "error: run_shell is locked until a plan is approved; call propose_plan",
	}
	fields := actionFields(t, blocked, workspace)
	if fields["decision"] != "gate_blocked" || fields["is_error"] != true {
		t.Fatalf("blocked decision/is_error = %v/%v: %v", fields["decision"], fields["is_error"], fields)
	}
	// 0.7.1 A16: a plan-gate refusal is not a safety block; the call runs
	// once a plan is approved, so the row is "waiting", never "blocked".
	if fields["waiting"] != true || fields["blocked"] == true {
		t.Fatalf("plan-gate row must be waiting, not blocked: %v", fields)
	}
	if fields["denied"] == true || fields["timeout"] == true {
		t.Fatalf("blocked row has a wrong outcome flag: %v", fields)
	}
	if got, _ := fields["reason"].(string); !strings.Contains(got, "locked until a plan is approved") {
		t.Fatalf("blocked reason %q", got)
	}
	if got, _ := fields["command"].(string); got != `bun -e 'import { x } from "./a.ts"'` {
		t.Fatalf("blocked command %q", got)
	}

	denied := store.ActionRow{
		Seq: 2, Tool: "run_shell", Args: []byte(`{"cmd":"TMPROOT=\"$tmp\" bun run build"}`),
		Kind: "mutating", Decision: "rejected", RejectReason: "user said no", IsError: true,
		Output: "error: user rejected: user said no",
	}
	fields = actionFields(t, denied, workspace)
	if fields["decision"] != "rejected" || fields["is_error"] != true || fields["denied"] != true {
		t.Fatalf("denied row fields: %v", fields)
	}
	if got, _ := fields["reason"].(string); got != "user said no" {
		t.Fatalf("denied reason %q", got)
	}
	if got, _ := fields["command"].(string); got != `TMPROOT="$tmp" bun run build` {
		t.Fatalf("denied command %q", got)
	}

	timeout := store.ActionRow{
		Seq: 3, Tool: "run_shell", Args: []byte(`{"cmd":"sleep 60"}`), Kind: "mutating",
		Decision: "auto", IsError: true, Meta: "timed out 60s", ExitCode: fallbackInt(124),
	}
	fields = actionFields(t, timeout, workspace)
	if fields["timeout"] != true || fields["timed_out"] != true {
		t.Fatalf("timeout flags missing: %v", fields)
	}
	if fields["exit_code"] != float64(124) {
		t.Fatalf("timeout exit_code %v, want 124", fields["exit_code"])
	}
	if got, _ := fields["reason"].(string); !strings.Contains(got, "timed out 60s") {
		t.Fatalf("timeout reason %q", got)
	}

	for _, meta := range []string{"stopped at 7.0 GB", "not started: too little free memory"} {
		row := store.ActionRow{Seq: 3, Tool: "run_shell", Args: []byte(`{"cmd":"python3 a.py"}`), Kind: "mutating", Decision: "auto", IsError: true, Meta: meta}
		if fields = actionFields(t, row, workspace); fields["reason"] != meta || fields["timeout"] == true {
			t.Fatalf("%s: %v", meta, fields)
		}
	}

	ok := store.ActionRow{
		Seq: 4, Tool: "run_shell", Args: []byte(`{"cmd":"go test ./..."}`), Kind: "mutating",
		Decision: "auto", ExitCode: fallbackInt(0),
	}
	fields = actionFields(t, ok, workspace)
	if fields["decision"] != "auto" || fields["is_error"] != false {
		t.Fatalf("ok row fields: %v", fields)
	}
	if fields["blocked"] == true || fields["denied"] == true || fields["timeout"] == true {
		t.Fatalf("ok row has an outcome flag: %v", fields)
	}
	if got, _ := fields["command"].(string); got != "go test ./..." {
		t.Fatalf("ok command %q", got)
	}
	if fields["exit_code"] != float64(0) {
		t.Fatalf("ok exit_code %v", fields["exit_code"])
	}
}

func TestActionJSONReadsTheStoredDecisionNotGuesses(t *testing.T) {
	// The action row must come from the stored columns (decision/reject_reason/
	// is_error), not from parsing the output text.
	workspace := filepath.Join("/tmp", "web33", "project")
	row := store.ActionRow{Seq: 5, Tool: "read_file", Kind: "readonly", Decision: "auto",
		Args: []byte(`{"path":"notes.txt"}`), Output: "notes"}
	fields := actionFields(t, row, workspace)
	if fields["decision"] != "auto" || fields["is_error"] != false {
		t.Fatalf("read_file fields: %v", fields)
	}
	if fields["command"] != nil && fields["command"] != "" {
		t.Fatalf("non-shell action has a command: %v", fields)
	}
}

// TestSessionDetailTurnStatsIsWallTimeAndSummedTokens is intentionally in the
// turn-stats test file; this one keeps the unit outputs above self-contained.
var _ = os.Getenv
