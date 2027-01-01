package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/tools"
)

func jsonArgs(t *testing.T, args map[string]any) string {
	t.Helper()
	b, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// A turn of 150 steps that fills the window several times still knows its goal,
// what it wrote and what it tried, and every request is one a provider accepts.
func TestLongTurnDoesNotForget(t *testing.T) {
	const steps, window = 150, 16384
	const task = "Build the signup page of the garden shop. Never touch orders.sql."
	var replies []llm.Message
	for i := range steps {
		say := fmt.Sprintf("Step %d. ", i) + strings.Repeat("I look at what came back and think about the next part. ", 14)
		c := call(fmt.Sprintf("w%d", i), "write_file", jsonArgs(t, map[string]any{
			"path": fmt.Sprintf("src/part%d.txt", i%12), "content": strings.Repeat(fmt.Sprintf("line of step %d\n", i), 250)}))
		if i%5 == 4 {
			// Nine ways to start the shop, and none works.
			n := i / 5 % 9
			c = call(fmt.Sprintf("r%d", i), "run_shell", jsonArgs(t, map[string]any{
				"cmd": fmt.Sprintf("echo way %d of the garden; echo 'reason %d: port is taken' ; exit %d", n, n, n+1)}))
		}
		m := assistant(c)
		m.Content = say
		replies = append(replies, m)
	}
	replies = append(replies, assistant(call("fin", "finish", `{"summary":"The page is there, the shop does not start."}`)))

	g, err := safety.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	client, rep := newReplay(t, replies)
	rep.modelLen, rep.promptTokens = window, []int{}
	var trace strings.Builder
	err = testRun(context.Background(), Config{
		Client: client, Tools: tools.NewRegistry(g, io.Discard, nil, nil, nil), Guard: g,
		Confirmer: stubConfirm{d: interaction.Approve}, Out: io.Discard, Err: &trace, Trace: true, MaxSteps: steps + 10, Intent: "act",
	}, "sys", task)
	if err != nil {
		t.Fatal(err)
	}
	if full := strings.Count(trace.String(), "the window was full"); full < 3 {
		t.Fatalf("the window was full %d times, want 3 or more", full)
	}
	if len(rep.reqs) != steps+1 {
		t.Fatalf("%d requests", len(rep.reqs))
	}
	for i, req := range rep.reqs {
		goal, sums := 0, 0
		for _, m := range req {
			if m.Role == llm.RoleUser && m.Content == task {
				goal++
			}
			if strings.HasPrefix(m.Content, turnSummaryMark) {
				sums++
			}
			for _, c := range m.ToolCalls {
				if !json.Valid([]byte(c.Function.Arguments)) {
					t.Fatalf("request %d has broken arguments: %s", i, c.Function.Arguments)
				}
			}
		}
		if goal != 1 || sums > 1 || !toolProtocolValid(req) {
			t.Fatalf("request %d: the goal %d times, %d summaries, valid %v", i, goal, sums, toolProtocolValid(req))
		}
	}
	last := ""
	for _, m := range rep.reqs[steps] {
		if strings.HasPrefix(m.Content, turnSummaryMark) {
			last = m.Content
		}
	}
	for n := range 9 {
		if want := fmt.Sprintf("exit %d: way %d of the garden / reason %d: port is taken", n+1, n, n); !strings.Contains(last, want) {
			t.Errorf("the last summary does not know way %d", n)
		}
	}
	for _, want := range []string{"Goal: the request above.", "\nDone:\n", "`src/part3.txt`, ", "times, last at step", "\nTried:\n", "\nOpen:\n", "failed the last time it was called", ", you said: Step "} {
		if !strings.Contains(last, want) {
			t.Errorf("the last summary misses %q:\n%s", want, last)
		}
	}
}

// Without its request in the messages, the summary holds the goal itself. What
// the user wrote meanwhile stays, and an older summary goes.
func TestCompactKeepsWhatTheUserSaid(t *testing.T) {
	client, _ := newReplay(t, nil)
	client.PinContext(32768)
	msgs := []llm.Message{{Role: llm.RoleSystem, Content: "sys"}, {Role: llm.RoleUser, Content: "make a shop"},
		{Role: llm.RoleSystem, Content: turnSummaryMark + "old"}, {Role: llm.RoleUser, Content: "and make it blue"}}
	for i := range 6 {
		msgs = append(msgs, toolPair(fmt.Sprint(i), "read_file", "text")...)
	}
	state := newRunState(Config{})
	state.seenRead["x"] = struct{}{}
	out, at := Config{Client: client}.compact(msgs, 1, "make a shop", state)
	if at != 1 || out[1].Content != "make a shop" || !strings.Contains(out[2].Content, "Goal: the request above.") || out[3].Content != "and make it blue" {
		t.Fatalf("at %d: %+v", at, out)
	}
	if len(out) >= len(msgs) || strings.Contains(fmt.Sprint(out), turnSummaryMark+"old") || len(state.seenRead) != 0 {
		t.Fatalf("%d messages, seen %v: %+v", len(out), state.seenRead, out)
	}
	out, at = Config{Client: client}.compact(msgs, -1, "make a shop", state)
	if at != 1 && !strings.Contains(out[1].Content, "Goal: make a shop") {
		t.Fatalf("at %d: %+v", at, out)
	}
}

func TestOldArgumentsAreShortened(t *testing.T) {
	long := strings.Repeat("é line\n", 200)
	for name, c := range map[string]struct {
		tool string
		args map[string]any
		want map[string]string // the start of each text
	}{
		"write":   {"write_file", map[string]any{"path": "a/b.ts", "content": long}, map[string]string{"path": "a/b.ts", "content": argElided + "1600 bytes, 200 lines were written here"}},
		"edit":    {"edit_file", map[string]any{"path": "a.go", "old_str": "short", "new_str": long, "replace_all": true}, map[string]string{"path": "a.go", "old_str": "short", "new_str": argElided + "1600 bytes, 200 lines]"}},
		"command": {"run_shell", map[string]any{"cmd": "cat > x.ts <<'E'\n" + long, "cwd": "web"}, map[string]string{"cwd": "web", "cmd": "cat > x.ts <<'E'\n"}},
	} {
		t.Run(name, func(t *testing.T) {
			raw := jsonArgs(t, c.args)
			call := llm.ToolCall{ID: "1", Function: llm.FunctionCall{Name: c.tool, Arguments: raw}}
			before := []llm.ToolCall{call}
			m := llm.Message{Role: llm.RoleAssistant, ToolCalls: before}
			if !elideCalls(&m) || before[0].Function.Arguments != raw {
				t.Fatal("not shortened, or the recorded call changed")
			}
			short := m.ToolCalls[0].Function.Arguments
			var got map[string]any
			if err := json.Unmarshal([]byte(short), &got); err != nil || len(got) != len(c.args) {
				t.Fatalf("%v: %s", err, short)
			}
			for key, want := range c.want {
				if text, _ := got[key].(string); !strings.HasPrefix(text, want) {
					t.Errorf("%s: %q", key, text)
				}
			}
			if len(short) > 500 || elideCalls(&m) {
				t.Errorf("%d bytes, or shortened twice: %s", len(short), short)
			}
			if !copiesElided(c.tool, short) || copiesElided(c.tool, raw) {
				t.Error("a copy of the mark is not found, or found in a real call")
			}
		})
	}
	for _, m := range []llm.ToolCall{
		{Function: llm.FunctionCall{Name: "write_file", Arguments: `{"path":"a","content":"short"}`}},
		{Function: llm.FunctionCall{Name: "propose_plan", Arguments: jsonArgs(t, map[string]any{"steps": long})}},
	} {
		if elideCalls(&llm.Message{ToolCalls: []llm.ToolCall{m}}) {
			t.Errorf("%s was shortened", m.Function.Name)
		}
	}
}

// A call that copies the mark writes nothing.
func TestCopiedMarkIsRefused(t *testing.T) {
	g, err := safety.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	args, _ := elideArguments("write_file", jsonArgs(t, map[string]any{"path": "a.txt", "content": strings.Repeat("x\n", 400)}))
	client, rep := newReplay(t, []llm.Message{
		assistant(call("1", "write_file", args)),
		assistant(call("2", "finish", `{"summary":"done"}`)),
	})
	if err := testRun(context.Background(), Config{Client: client, Tools: tools.NewRegistry(g, io.Discard, nil, nil, nil), Guard: g,
		Confirmer: stubConfirm{d: interaction.Approve}, Out: io.Discard, MaxSteps: 5, Intent: "act"}, "sys", "task"); err != nil {
		t.Fatal(err)
	}
	if got := rep.toolContent("1"); !strings.Contains(got, "send the whole text yourself") {
		t.Fatalf("%q", got)
	}
}

// After a summary the texts of the files are gone. A model that only reads them
// again would fill the window until the steps run out, so the summary says it.
func TestSummarySaysWhatWasReadAgain(t *testing.T) {
	s, st := &runState{}, &Stats{}
	n := noting{Recorder: NopRecorder{}, j: &s.did, st: st}
	act := func(tool, path string) {
		t.Helper()
		st.Steps++
		if err := n.Action(context.Background(), ActionRecord{Tool: tool, Args: json.RawMessage(jsonArgs(t, map[string]any{"path": path}))}); err != nil {
			t.Fatal(err)
		}
	}
	say := func(text, thought string) {
		t.Helper()
		if err := n.Message(context.Background(), llm.Message{Role: llm.RoleAssistant, Content: text, ReasoningContent: thought}); err != nil {
			t.Fatal(err)
		}
	}
	for range 4 {
		act("read_file", "a.go")
	}
	act("edit_file", "a.go")
	act("read_file", "a.go")
	act("read_file", "b.go")
	act("read_file", "a.go")
	say("", "First "+strings.Repeat("long ", 100)+"thought: b.go has no test.")
	got := s.turnSummary("goal", 8000)
	if strings.Contains(got, "read the same files") {
		t.Errorf("one file read again after a change is no circle:\n%s", got)
	}
	if !strings.Contains(got, "Read: b.go, a.go (6 times)") || !strings.Contains(got, "- step 8, you thought: ... long ") || !strings.Contains(got, "b.go has no test.") || strings.Contains(got, "First") {
		t.Errorf("what it read or thought is not there:\n%s", got)
	}
	act("read_file", "b.go")
	act("read_file", "a.go")
	say("Now I read a.go.", "not this")
	got = s.turnSummary("goal", 8000)
	if !strings.Contains(got, "the same files 3 times again since step 5 and changed nothing") || !strings.Contains(got, "- step 10, you said: Now I read a.go.") || strings.Contains(got, "not this") {
		t.Errorf("it does not say that nothing changed:\n%s", got)
	}
	act("write_file", "c.go")
	if got = s.turnSummary("goal", 8000); strings.Contains(got, "read the same files") {
		t.Errorf("after a change it starts again:\n%s", got)
	}
}
