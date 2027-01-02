package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

type thinkRequest struct {
	Thinking  *thinkingToggle   `json:"thinking"`
	Reasoning *reasoningToggle  `json:"reasoning"`
	Effort    string            `json:"reasoning_effort"`
	MaxTokens int               `json:"max_tokens"`
	Messages  []json.RawMessage `json:"messages"`
	Tools     []json.RawMessage `json:"tools"`
}

func (r thinkRequest) off() bool {
	return r.Thinking != nil && r.Thinking.Type == "disabled" || r.Reasoning != nil && !r.Reasoning.Enabled || r.Effort == "none"
}

// thinkServer answers each request with what reply writes for it.
func thinkServer(t *testing.T, reply func(w http.ResponseWriter, r thinkRequest)) (*Client, *[]thinkRequest) {
	t.Helper()
	var got []thinkRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			_, _ = io.WriteString(w, `{"data":[{"id":"m"}]}`)
			return
		}
		var body thinkRequest
		_ = json.NewDecoder(r.Body).Decode(&body)
		got = append(got, body)
		reply(w, body)
	}))
	t.Cleanup(srv.Close)
	c := New(srv.URL+"/v1", "m")
	c.PinContext(200000)
	return c, &got
}

func sseReply(w http.ResponseWriter, reasoning, content, finish string, reasoningTokens, total int) {
	w.Header().Set("Content-Type", "text/event-stream")
	chunk := func(v any) {
		b, _ := json.Marshal(v)
		fmt.Fprintf(w, "data: %s\n\n", b)
	}
	chunk(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"reasoning_content": reasoning, "content": content}, "finish_reason": finish}}})
	chunk(map[string]any{"choices": []any{}, "usage": map[string]any{"prompt_tokens": 10, "completion_tokens": total, "completion_tokens_details": map[string]any{"reasoning_tokens": reasoningTokens}}})
	_, _ = io.WriteString(w, "data: [DONE]\n\n")
}

// thinker thinks for need tokens unless it is told not to.
func thinker(need int) func(http.ResponseWriter, thinkRequest) {
	return func(w http.ResponseWriter, r thinkRequest) {
		switch {
		case r.off():
			sseReply(w, "", "quick", "stop", 0, 3)
		case r.MaxTokens < need:
			sseReply(w, "hmm", "", "length", r.MaxTokens, r.MaxTokens)
		default:
			sseReply(w, "hmm", "thorough", "stop", need-10, need)
		}
	}
}

func ask(c *Client, opts ChatOptions) (string, error) {
	msg, _, err := c.Complete(context.Background(), []Message{{Role: RoleUser, Content: "go"}}, nil, opts)
	return msg.Content, err
}

func TestNoThinkingIsSentForThatCallOnly(t *testing.T) {
	for style, want := range map[string]string{
		ThinkingOffToggle: `{"thinking":{"type":"disabled"}}`, ThinkingOffReasoning: `{"reasoning":{"enabled":false}}`,
		ThinkingOffEffort: `{"reasoning_effort":"none"}`, "": `{}`,
	} {
		t.Run("style="+style, func(t *testing.T) {
			c, got := thinkServer(t, func(w http.ResponseWriter, r thinkRequest) { sseReply(w, "", "ok", "stop", 0, 2) })
			c.SetThinkingOff(style)
			c.SetReasoningHeadroom(4096, true)
			for _, opts := range []ChatOptions{{MaxTokens: 160}, {MaxTokens: 160, Thinking: true}, {MaxTokens: 160, ModelDecides: true}} {
				if _, err := ask(c.Child(), opts); err != nil {
					t.Fatal(err)
				}
			}
			sent := (*got)[0]
			fields := map[string]any{}
			if sent.Thinking != nil {
				fields["thinking"] = sent.Thinking
			}
			if sent.Reasoning != nil {
				fields["reasoning"] = sent.Reasoning
			}
			if sent.Effort != "" {
				fields["reasoning_effort"] = sent.Effort
			}
			if b, _ := json.Marshal(fields); string(b) != want {
				t.Errorf("sent %s, want %s", b, want)
			}
			if wantMax := map[bool]int{true: 160, false: 160 + 4096}[style != ""]; sent.MaxTokens != wantMax {
				t.Errorf("max_tokens %d, want %d", sent.MaxTokens, wantMax)
			}
			for _, r := range (*got)[1:] {
				if r.off() || r.MaxTokens != 160+4096 {
					t.Errorf("a call that may think sent %+v", r)
				}
			}
		})
	}
}

func TestNoThinkingLeavesOutTheConfiguredEffort(t *testing.T) {
	c, got := thinkServer(t, func(w http.ResponseWriter, r thinkRequest) { sseReply(w, "", "ok", "stop", 0, 2) })
	c.SetThinkingOff(ThinkingOffToggle)
	c.SetThinkingMode("enabled")
	c.SetReasoningEffort("high")
	c.SetReasoningHeadroom(0, true)
	for _, think := range []bool{false, true} {
		if _, err := ask(c, ChatOptions{MaxTokens: 100, Thinking: think}); err != nil {
			t.Fatal(err)
		}
	}
	if first := (*got)[0]; !first.off() || first.Effort != "" {
		t.Errorf("without thinking: %+v", first)
	}
	if second := (*got)[1]; second.Thinking == nil || second.Thinking.Type != "enabled" || second.Effort != "high" {
		t.Errorf("with thinking: %+v", second)
	}
}

// A model that is not known to think is sent nothing extra. Once it has thought
// away a small call, that call and the next ones say not to.
func TestThinkingOffIsLearned(t *testing.T) {
	c, got := thinkServer(t, thinker(2000))
	c.SetThinkingOff(ThinkingOffEffort)
	for i := 0; i < 2; i++ {
		if text, err := ask(c, ChatOptions{MaxTokens: 160}); err != nil || text != "quick" {
			t.Fatalf("%q %v", text, err)
		}
	}
	if r := *got; len(r) != 3 || r[0].off() || !r[1].off() || !r[2].off() || r[1].MaxTokens != 160 {
		t.Fatalf("requests %+v", r)
	}
}

func TestRefusedThinkingOffIsRemembered(t *testing.T) {
	c, got := thinkServer(t, func(w http.ResponseWriter, r thinkRequest) {
		if r.off() {
			http.Error(w, `{"error":{"message":"Reasoning is mandatory for this endpoint and cannot be disabled."}}`, http.StatusBadRequest)
			return
		}
		thinker(1000)(w, r)
	})
	c.SetThinkingOff(ThinkingOffReasoning)
	c.SetReasoningHeadroom(4096, true)
	for i := 0; i < 2; i++ {
		if text, err := ask(c, ChatOptions{MaxTokens: 160}); err != nil || text != "thorough" {
			t.Fatalf("%q %v", text, err)
		}
	}
	if r := *got; len(r) != 3 || !r[0].off() || r[1].off() || r[2].off() || r[1].MaxTokens != 160+4096 {
		t.Fatalf("requests %+v", r)
	}
}

func TestCutReasoningGetsMoreRoomThenNoThinking(t *testing.T) {
	for _, tt := range []struct {
		need  int
		want  string
		calls int
	}{{4000, "thorough", 1}, {20000, "thorough", 2}, {1 << 30, "quick", 3}} {
		t.Run(fmt.Sprint(tt.need), func(t *testing.T) {
			c, got := thinkServer(t, thinker(tt.need))
			c.SetThinkingOff(ThinkingOffToggle)
			c.SetReasoningHeadroom(4096, true)
			var seen []Retry
			text, err := ask(c, ChatOptions{MaxTokens: 1000, ModelDecides: true, OnRetry: func(r Retry) { seen = append(seen, r) }})
			if err != nil || text != tt.want || len(*got) != tt.calls || len(seen) != tt.calls-1 {
				t.Fatalf("%q %v after %+v, retries %+v", text, err, *got, seen)
			}
			for i, want := range []thinkRequest{{MaxTokens: 1000 + 4096}, {MaxTokens: 1000 + 32768}, {MaxTokens: 1000, Thinking: &thinkingToggle{Type: "disabled"}}}[:tt.calls] {
				if r := (*got)[i]; r.MaxTokens != want.MaxTokens || r.off() != want.off() {
					t.Errorf("call %d sent %+v, want %+v", i+1, r, want)
				}
			}
			for i, r := range seen {
				if r.Attempt != i+1 || r.Of != 2 || r.Wait != 0 || !strings.Contains(r.Why(), "reasoning left no room") {
					t.Errorf("retry %+v: %s", r, r.Why())
				}
			}
		})
	}
}

// In the middle of long work the second try gets no more room, but the word to take one
// small step. The word is for these tries only.
func TestCutReasoningOfASmallStep(t *testing.T) {
	tool := ToolSpec{Type: "function", Function: FunctionSpec{Name: "write_file", Parameters: json.RawMessage(`{"type":"object"}`)}}
	for name, tt := range map[string]struct {
		listens bool
		tools   []ToolSpec
		caps    []int
		want    string
	}{
		"listens":  {true, []ToolSpec{tool}, []int{5096, 5096}, "thorough"},
		"goes on":  {false, []ToolSpec{tool}, []int{5096, 5096, 1000}, "quick"},
		"no tools": {true, nil, []int{5096, 1000 + 32768, 1000}, "quick"},
	} {
		t.Run(name, func(t *testing.T) {
			c, got := thinkServer(t, func(w http.ResponseWriter, r thinkRequest) {
				if tt.listens && strings.Contains(string(r.Messages[len(r.Messages)-1]), "Take one small step now") {
					thinker(100)(w, r)
					return
				}
				thinker(1<<30)(w, r)
			})
			c.SetThinkingOff(ThinkingOffToggle)
			c.SetReasoningHeadroom(4096, true)
			msgs := []Message{{Role: RoleUser, Content: "go"}}
			msg, _, err := c.Complete(context.Background(), msgs, tt.tools, ChatOptions{MaxTokens: 1000, ModelDecides: true, SmallSteps: true})
			var caps []int
			for _, r := range *got {
				caps = append(caps, r.MaxTokens)
			}
			if err != nil || msg.Content != tt.want || !slices.Equal(caps, tt.caps) || len(msgs) != 1 {
				t.Fatalf("%q %v, caps %v, want %v", msg.Content, err, caps, tt.caps)
			}
		})
	}
}

// Thoughts that go on and on in a small step are ended before they used the whole room, and
// what they cost is counted. Thoughts that end, and a first word, are left alone.
func TestLongThoughtOfASmallStepIsEndedEarly(t *testing.T) {
	tool := ToolSpec{Type: "function", Function: FunctionSpec{Name: "write_file", Parameters: json.RawMessage(`{"type":"object"}`)}}
	for name, tt := range map[string]struct {
		pieces int // of 1000 tokens
		word   string
		small  bool
		calls  int
		want   string
	}{
		"on and on":        {14, "", true, 2, "small"},
		"it ends":          {8, "", true, 1, "done"},
		"a word came":      {14, "Look. ", true, 1, "Look. done"},
		"not a small step": {14, "", false, 1, "done"},
	} {
		t.Run(name, func(t *testing.T) {
			c, got := thinkServer(t, func(w http.ResponseWriter, r thinkRequest) {
				if strings.Contains(string(r.Messages[len(r.Messages)-1]), "Take one small step now") {
					sseReply(w, "", "small", "stop", 0, 3)
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q}}]}\n\n", tt.word)
				for range tt.pieces {
					fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"reasoning_content\":%q}}]}\n\n", strings.Repeat("hmm ", 1000))
				}
				sseReply(w, "", "done", "stop", 1000*tt.pieces, 1000*tt.pieces+1)
			})
			c.SetReasoningHeadroom(4096, true)
			var used []Usage
			c.SetUsageHook(func(u Usage) { used = append(used, u) })
			msg, _, err := c.StreamTools(context.Background(), []Message{{Role: RoleUser, Content: "go"}}, []ToolSpec{tool}, ChatOptions{MaxTokens: 12288, ModelDecides: true, SmallSteps: tt.small}, func(string) error { return nil })
			if err != nil || msg.Content != tt.want || len(*got) != tt.calls || len(used) != tt.calls {
				t.Fatalf("%q %v after %d calls, used %+v", msg.Content, err, len(*got), used)
			}
			if first := used[0]; tt.calls == 2 && (first.CompletionTokens <= 10240 || first.CompletionTokens > 12000 || first.PromptTokens == 0) {
				t.Errorf("the ended try counts as %+v", first)
			}
		})
	}
}

// A model that cannot be told not to think is asked to answer now.
func TestLastTryWithoutASwitch(t *testing.T) {
	c, got := thinkServer(t, func(w http.ResponseWriter, r thinkRequest) {
		if strings.Contains(string(r.Messages[len(r.Messages)-1]), answerNow) {
			sseReply(w, "", "now", "stop", 0, 1)
			return
		}
		sseReply(w, "hmm", "", "length", 50, 50)
	})
	c.SetReasoningEffort("high")
	text, err := ask(c, ChatOptions{MaxTokens: 1000, Thinking: true})
	if r := *got; err != nil || text != "now" || len(r) != 3 || r[1].Effort != "high" || r[2].Effort != "low" || r[2].MaxTokens != 1000+32768 {
		t.Fatalf("%q %v after %+v", text, err, r)
	}
}

func TestReasoningThatNeverEndsIsAnError(t *testing.T) {
	c, got := thinkServer(t, func(w http.ResponseWriter, r thinkRequest) { sseReply(w, "hmm", "", "length", 50, 50) })
	c.SetThinkingOff(ThinkingOffToggle)
	c.SetReasoningHeadroom(4096, true)
	if _, err := ask(c, ChatOptions{MaxTokens: 1000, Thinking: true}); !errors.Is(err, ErrReasoningTruncated) || len(*got) != 3 {
		t.Fatalf("%v after %d calls", err, len(*got))
	}
}

func TestNoRoomForMoreGoesOnWithoutThinking(t *testing.T) {
	refuse := func(w http.ResponseWriter, r thinkRequest) {
		if r.MaxTokens > 8192 {
			http.Error(w, `{"error":{"message":"max_tokens must be at most 8192"}}`, http.StatusBadRequest)
			return
		}
		thinker(1<<30)(w, r)
	}
	for name, window := range map[string]int{"the provider refuses": 200000, "a small window": 7200} {
		t.Run(name, func(t *testing.T) {
			c, got := thinkServer(t, refuse)
			c.PinContext(window)
			c.SetThinkingOff(ThinkingOffToggle)
			c.SetReasoningHeadroom(4096, true)
			text, err := ask(c, ChatOptions{MaxTokens: 1000, Thinking: true})
			if err != nil || text != "quick" {
				t.Fatalf("%q %v after %+v", text, err, *got)
			}
		})
	}
}

// An answer that the reasoning left too little room for starts again; shown
// text only when the caller can take it back.
func TestHalfAnswerAfterMuchReasoning(t *testing.T) {
	reply := func(w http.ResponseWriter, r thinkRequest) {
		if r.MaxTokens < 10000 {
			sseReply(w, "hmm", "half an ans", "length", 900, 1000)
			return
		}
		sseReply(w, "hmm", "the whole answer", "stop", 900, 1100)
	}
	for _, takesBack := range []bool{true, false} {
		for _, think := range []bool{true, false} {
			c, got := thinkServer(t, reply)
			opts := ChatOptions{MaxTokens: 1000, Thinking: think}
			if takesBack {
				opts.OnRetry = func(Retry) {}
			}
			msg, _, err := c.StreamTools(context.Background(), []Message{{Role: RoleUser, Content: "go"}}, nil, opts, func(string) error { return nil })
			switch {
			case takesBack && (err != nil || msg.Content != "the whole answer" || len(*got) != 2):
				t.Errorf("think %v: %q %v after %d calls", think, msg.Content, err, len(*got))
			case !takesBack && (msg.Content != "half an ans" || len(*got) != 1 || think != (err == nil) || !think && !errors.Is(err, ErrTruncated)):
				t.Errorf("think %v, cannot take back: %q %v after %d calls", think, msg.Content, err, len(*got))
			}
		}
	}
}

func TestReasoningWithoutAnAnswerIsAskedAgain(t *testing.T) {
	for _, stubborn := range []bool{false, true} {
		c, got := thinkServer(t, func(w http.ResponseWriter, r thinkRequest) {
			if r.off() && !stubborn {
				sseReply(w, "", "quick", "stop", 0, 3)
				return
			}
			sseReply(w, "hmm", "", "stop", 40, 40)
		})
		c.SetThinkingOff(ThinkingOffToggle)
		traces := 0
		text, err := ask(c, ChatOptions{Thinking: true, Trace: func(CallTrace) { traces++ }})
		if want := map[bool]string{false: "quick", true: ""}[stubborn]; err != nil || text != want || len(*got) != 2 || traces != 1 {
			t.Errorf("stubborn %v: %q %v after %d calls, %d traces", stubborn, text, err, len(*got), traces)
		}
	}
}

// DeepSeek asks for the reasoning of earlier tool calls. Calls that were made
// without thinking have none, so the conversation goes on without it.
func TestMissingReasoningOfEarlierCalls(t *testing.T) {
	c, got := thinkServer(t, func(w http.ResponseWriter, r thinkRequest) {
		if !r.off() {
			http.Error(w, `{"error":{"message":"The reasoning_content in the thinking mode must be passed back to the API."}}`, http.StatusBadRequest)
			return
		}
		sseReply(w, "", "quick", "stop", 0, 3)
	})
	c.SetThinkingOff(ThinkingOffToggle)
	c.SetReasoningHeadroom(4096, true)
	if text, err := ask(c, ChatOptions{MaxTokens: 100, ModelDecides: true}); err != nil || text != "quick" || len(*got) != 2 {
		t.Fatalf("%q %v after %d calls", text, err, len(*got))
	}
}

// After one call without thinking the next ones think again: an answer without reasoning
// goes back with an empty field. The provider says it once, and the next call knows it.
func TestThinkingGoesOnAfterACallWithoutIt(t *testing.T) {
	for _, picky := range []bool{false, true} {
		c, got := thinkServer(t, func(w http.ResponseWriter, r thinkRequest) {
			for _, raw := range r.Messages {
				var m map[string]any
				_ = json.Unmarshal(raw, &m)
				field, has := m["reasoning_content"]
				if m["role"] == "user" && has {
					t.Errorf("a message of the user has the field: %s", raw)
				}
				if !r.off() && m["role"] == "assistant" && (!has || picky && field == "") {
					http.Error(w, `{"error":{"message":"The `+"`reasoning_content`"+` in the thinking mode must be passed back to the API."}}`, http.StatusBadRequest)
					return
				}
			}
			if r.off() {
				sseReply(w, "", "quick", "stop", 0, 3)
				return
			}
			sseReply(w, "hmm", "thorough", "stop", 5, 9)
		})
		c.SetThinkingOff(ThinkingOffToggle)
		c.SetReasoningHeadroom(4096, true)
		msgs := []Message{{Role: RoleUser, Content: "go"},
			{Role: RoleAssistant, ReasoningContent: "why", ToolCalls: []ToolCall{testCall("a")}}, {Role: RoleTool, ToolCallID: "a", Content: "1"},
			{Role: RoleAssistant, ToolCalls: []ToolCall{testCall("b")}}, {Role: RoleTool, ToolCallID: "b", Content: "2"}}
		tools := []ToolSpec{{Type: "function", Function: FunctionSpec{Name: "x", Parameters: json.RawMessage(`{}`)}}}
		want, calls := "thorough", 3
		if picky {
			want, calls = "quick", 5 // it thinks no more, as before
		}
		for range 2 {
			if msg, _, err := c.Complete(context.Background(), msgs, tools, ChatOptions{Thinking: true}); err != nil || msg.Content != want {
				t.Errorf("picky %v: %q %v", picky, msg.Content, err)
			}
		}
		if len(*got) != calls {
			t.Errorf("picky %v: %d calls, want %d", picky, len(*got), calls)
		}
		if last := (*got)[1].Messages; !strings.Contains(string(last[1]), `"reasoning_content":"why"`) || !strings.Contains(string(last[3]), `"reasoning_content":""`) {
			t.Errorf("picky %v: sent %s", picky, last)
		}
	}
}

// A provider that takes less output than asked for gets what it takes, once: the
// next calls know it.
func TestRefusedOutputCapIsLowered(t *testing.T) {
	for name, tc := range map[string]struct {
		message string
		most    int
	}{
		"a range":    {`Invalid max_tokens value, the valid range of max_tokens is [1, 393216] (request_id: c938d889-f3eb-46d4-b9f1-ec177d089558)`, 393216},
		"a sentence": {`max_tokens is too large: 900000. This model supports at most 16000 completion tokens, whereas you provided 900000.`, 16000},
		"no number":  {`max_completion_tokens is too large`, saferMaxOutput},
	} {
		t.Run(name, func(t *testing.T) {
			c, got := thinkServer(t, func(w http.ResponseWriter, r thinkRequest) {
				if r.MaxTokens > tc.most {
					w.WriteHeader(http.StatusBadRequest)
					_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"message": tc.message}})
					return
				}
				sseReply(w, "", "done", "stop", 0, 3)
			})
			c.PinContext(1000000)
			for range 2 {
				if text, err := ask(c, ChatOptions{MaxTokens: 900000}); err != nil || text != "done" {
					t.Fatalf("%q %v", text, err)
				}
			}
			if len(*got) != 3 || (*got)[1].MaxTokens != tc.most || (*got)[2].MaxTokens != tc.most {
				t.Fatalf("%+v", *got)
			}
		})
	}
}

func TestOtherRefusalsDoNotLowerTheOutputCap(t *testing.T) {
	for _, message := range []string{
		"max_tokens: this model's maximum context length is 32768 tokens and your messages have 31000",
		"unknown model, see page 4000",
	} {
		c, got := thinkServer(t, func(w http.ResponseWriter, _ thinkRequest) { http.Error(w, message, http.StatusBadRequest) })
		if _, err := ask(c, ChatOptions{MaxTokens: 40000}); err == nil || len(*got) != 1 {
			t.Fatalf("%q: %v after %d calls", message, err, len(*got))
		}
	}
}
