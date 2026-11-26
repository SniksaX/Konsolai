package turn

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/intent"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/sysctx"
	"github.com/SniksaX/Konsolai/internal/tools"
	"github.com/SniksaX/Konsolai/internal/ui"
)

// Batch 2 Step 0 recordings: the exact bytes the core writes to the frontend
// (Runner.Out/Err), the exit code, the provider requests and the prompts asked,
// for scripted fake providers and fake tools. A refactor must reproduce them
// byte for byte; do not regenerate these to hide a difference.
//
// The scenarios that call Runner.RunTurn control the environment (temp cwd,
// memory off, stats line off) so the recording is stable; the direct answer and
// agent recordings use fixed prompts and an empty snapshot, so they are stable
// and carry no machine-specific text.
type batchRecording struct {
	Out      string
	Err      string
	Code     int
	Provider []string
	Prompts  []string
}

var batch2Recordings = map[string]batchRecording{}

// batch2SinkParity is set by the permanent parity harness: when true the
// recording helpers wire a terminal ui.EventSink into the same buffers so the
// wired path can be byte-compared with the legacy nil-sink path.
var batch2SinkParity bool

// batch2Provider is a scripted OpenAI-compatible provider that records every
// chat request body it receives.
type batch2Provider struct {
	mu      sync.Mutex
	replies []llm.Message
	sent    []string
	seen    int
}

func newBatch2Provider(t *testing.T, replies ...llm.Message) (*llm.Client, *batch2Provider) {
	t.Helper()
	p := &batch2Provider{replies: replies}
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/models", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{{"id": "test", "max_model_len": 16384}},
		})
	})
	mux.HandleFunc("/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var sent struct {
			Messages json.RawMessage `json:"messages"`
		}
		_ = json.Unmarshal(body, &sent)
		p.mu.Lock()
		p.sent = append(p.sent, string(sent.Messages))
		idx := p.seen
		p.seen++
		p.mu.Unlock()
		if idx >= len(p.replies) {
			http.Error(w, "no more replies", 500)
			return
		}
		msg := p.replies[idx]
		if len(msg.ToolCalls) == 0 && msg.Content != "" {
			w.Header().Set("Content-Type", "text/event-stream")
			payload, _ := json.Marshal(map[string]any{
				"choices": []map[string]any{{"delta": map[string]any{"content": msg.Content}}},
			})
			_, _ = io.WriteString(w, "data: "+string(payload)+"\n\n")
			_, _ = io.WriteString(w, "data: [DONE]\n\n")
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": msg}},
			"usage":   map[string]int{"prompt_tokens": 4, "completion_tokens": 2},
		})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return llm.New(srv.URL+"/v1", "test"), p
}

func (p *batch2Provider) requests() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]string, len(p.sent))
	copy(out, p.sent)
	return out
}

// batch2Confirm scripts the confirmer and records every question the core asks.
type batch2Confirm struct {
	decisions []interaction.Decision
	normal    int
	forced    int
	prompts   []string
}

func (c *batch2Confirm) next(summary, preview string) interaction.Decision {
	c.prompts = append(c.prompts, summary+"|"+preview)
	if len(c.decisions) == 0 {
		return interaction.Approve
	}
	d := c.decisions[0]
	c.decisions = c.decisions[1:]
	return d
}

func (c *batch2Confirm) Confirm(summary, preview string) (interaction.Decision, string, error) {
	c.normal++
	return c.next(summary, preview), "", nil
}

func (c *batch2Confirm) ConfirmForced(summary, preview string) (interaction.Decision, string, error) {
	c.forced++
	return c.next(summary, preview), "", nil
}

// batch2Tool is a fixed fake tool, used for the tool-call recordings so the
// bytes never depend on the filesystem.
type batch2Tool struct {
	name    string
	kind    tools.ActionKind
	summary string
	preview string
	output  string
	isErr   bool
}

func (t batch2Tool) Spec() llm.ToolSpec {
	return llm.ToolSpec{Type: "function", Function: llm.FunctionSpec{
		Name:        t.name,
		Description: "fake tool",
		Parameters:  json.RawMessage(`{"type":"object","properties":{}}`),
	}}
}

func (t batch2Tool) Prepare(string) (tools.Action, error) { return batch2Action{t}, nil }

type batch2Action struct{ t batch2Tool }

func (a batch2Action) Summary() string        { return a.t.summary }
func (a batch2Action) Preview() string        { return a.t.preview }
func (a batch2Action) Kind() tools.ActionKind { return a.t.kind }
func (a batch2Action) Run(context.Context) (tools.Result, error) {
	return tools.Result{Output: a.t.output, IsError: a.t.isErr}, nil
}

func batch2Call(id, name, args string) llm.ToolCall {
	return llm.ToolCall{ID: id, Type: "function", Function: llm.FunctionCall{Name: name, Arguments: args}}
}

func batch2Assistant(calls ...llm.ToolCall) llm.Message {
	return llm.Message{Role: llm.RoleAssistant, ToolCalls: calls}
}

func batch2Runner(t *testing.T, client *llm.Client) *Runner {
	t.Helper()
	r := testRunner(t, client, autoConfirm{})
	// Keep the end-of-turn stats off: its timing bytes are not reproducible.
	r.Profile.UI.DisplayLines = 1
	r.Profile.UI.Stats = false
	return r
}

func batch2Answer(t *testing.T, content string) batchRecording {
	t.Helper()
	client, provider := newBatch2Provider(t, llm.Message{Role: llm.RoleAssistant, Content: content})
	r := batch2Runner(t, client)
	var out, errb bytes.Buffer
	r.Out, r.Err = &out, &errb
	if batch2SinkParity {
		r.Sink = ui.NewEventSink(ui.EventSinkOptions{Out: &out, Err: &errb, Plain: true})
	}
	code, _, _, _, esc := r.runAnswer(context.Background(), client, client, sysctx.Snapshot{}, nil, nil,
		"show me", agent.AnswerPrompt, false, Request{Plain: true},
		intent.Decision{Intent: intent.Answer}, 0)
	rec := batchRecording{Out: out.String(), Err: errb.String(), Code: code, Provider: provider.requests()}
	if esc != "" {
		rec.Err += "escalate=" + string(esc) + "\n"
	}
	return rec
}

func batch2Agent(t *testing.T, replies []llm.Message, conf agent.Confirmer, extraConfig func(*agent.Config), extraTools ...tools.Tool) batchRecording {
	t.Helper()
	root := t.TempDir()
	g, err := safety.New(root)
	if err != nil {
		t.Fatal(err)
	}
	client, provider := newBatch2Provider(t, replies...)
	var out, errb bytes.Buffer
	cfg := agent.Config{
		Client:      client,
		Tools:       tools.NewRegistry(g, io.Discard, nil, nil, nil).Add(extraTools...),
		Confirmer:   conf,
		Out:         &out,
		Err:         &errb,
		MaxSteps:    8,
		RequirePlan: true,
		Prompt:      "batch2 fixed prompt",
		Intent:      "act",
	}
	if batch2SinkParity {
		cfg.Sink = ui.NewEventSink(ui.EventSinkOptions{Out: &out, Err: &errb, Plain: false})
	}
	if extraConfig != nil {
		extraConfig(&cfg)
	}
	runErr := agent.Run(context.Background(), cfg, "batch2 fixed system context", "do the task")
	rec := batchRecording{Out: batch2NormalizeElapsed(out.String()), Err: batch2NormalizeElapsed(errb.String()), Code: 0, Provider: provider.requests()}
	if c, ok := conf.(*batch2Confirm); ok {
		rec.Prompts = append(rec.Prompts, c.prompts...)
	}
	if runErr != nil {
		rec.Err += "agent error: " + runErr.Error() + "\n"
	}
	return rec
}

// batch2Elapsed matches the wall-clock durations the core prints (tool lines and
// step summaries). They are normalized because they are not reproducible; every
// other byte is compared exactly.
var batch2Elapsed = regexp.MustCompile(`[0-9]+\.[0-9]s`)

func batch2NormalizeElapsed(s string) string { return batch2Elapsed.ReplaceAllString(s, "<elapsed>") }

func batch2Plan(summary string, files ...string) llm.Message {
	body := map[string]any{"summary": summary, "steps": []string{"step one"}}
	if len(files) > 0 {
		body["files"] = files
	}
	b, _ := json.Marshal(body)
	return batch2Assistant(batch2Call("plan-1", "propose_plan", string(b)))
}

func batch2Finish() llm.Message {
	return batch2Assistant(batch2Call("finish-1", "finish", `{"summary":"done"}`))
}

func batch2Chat(content string) llm.Message {
	return llm.Message{Role: llm.RoleAssistant, Content: content}
}

// batch2Cases returns every Step 0 scenario. The names are the recording keys.
func batch2Cases(t *testing.T) map[string]func() batchRecording {
	return map[string]func() batchRecording{
		"answer-short": func() batchRecording { return batch2Answer(t, "Hello there.") },
		"answer-tall": func() batchRecording {
			return batch2Answer(t, "line one\nline two\nline three\nline four\nline five\nline six\nline seven\nline eight")
		},
		"answer-fenced": func() batchRecording {
			return batch2Answer(t, "Here is the shape:\n```go\nx := 1\n```\nThat is all.")
		},
		"answer-json": func() batchRecording {
			return batch2Answer(t, `{"a": 1, "b": [2, 3]}`)
		},
		"lookup-tools": func() batchRecording {
			conf := &batch2Confirm{}
			return batch2Agent(t, []llm.Message{
				batch2Assistant(
					batch2Call("t1", "lookup_search", `{"query":"alpha"}`),
					batch2Call("t2", "lookup_read", `{"path":"a.txt"}`)),
				batch2Finish(),
			}, conf, func(*agent.Config) {},
				batch2Tool{name: "lookup_search", kind: tools.ReadOnly, summary: "lookup_search alpha", output: "3 hits"},
				batch2Tool{name: "lookup_read", kind: tools.ReadOnly, summary: "lookup_read a.txt", output: "alpha text"},
			)
		},
		"act-plan-approved": func() batchRecording {
			conf := &batch2Confirm{decisions: []interaction.Decision{interaction.Approve}}
			return batch2Agent(t, []llm.Message{
				batch2Plan("write a file", "a.txt"),
				batch2Assistant(batch2Call("w1", "write_file", `{"path":"a.txt","content":"hi"}`)),
				batch2Finish(),
			}, conf, func(*agent.Config) {})
		},
		"outside-plan-prompt": func() batchRecording {
			conf := &batch2Confirm{decisions: []interaction.Decision{interaction.Approve, interaction.Approve}}
			return batch2Agent(t, []llm.Message{
				batch2Plan("write a file", "a.txt"),
				batch2Assistant(batch2Call("w1", "write_file", `{"path":"b.txt","content":"x"}`)),
				batch2Finish(),
			}, conf, func(*agent.Config) {})
		},
		"outside-plan-rejected": func() batchRecording {
			conf := &batch2Confirm{decisions: []interaction.Decision{interaction.Approve, interaction.Reject}}
			return batch2Agent(t, []llm.Message{
				batch2Plan("write a file", "a.txt"),
				batch2Assistant(batch2Call("w1", "write_file", `{"path":"b.txt","content":"x"}`)),
				batch2Finish(),
			}, conf, func(*agent.Config) {})
		},
		"build-file-change": func() batchRecording {
			conf := &batch2Confirm{decisions: []interaction.Decision{interaction.Approve}}
			return batch2Agent(t, []llm.Message{
				batch2Plan("write a file", "a.txt"),
				batch2Assistant(batch2Call("w1", "write_file", `{"path":"a.txt","content":"hi"}`)),
				batch2Finish(),
			}, conf, func(c *agent.Config) { c.Intent = "build" })
		},
		"stopped-max-steps": func() batchRecording {
			conf := &batch2Confirm{decisions: []interaction.Decision{interaction.Approve}}
			return batch2Agent(t, []llm.Message{
				batch2Assistant(batch2Call("r1", "loop_search", `{"query":"loop"}`)),
				batch2Assistant(batch2Call("r2", "loop_search", `{"query":"loop"}`)),
				batch2Assistant(batch2Call("r3", "loop_search", `{"query":"loop"}`)),
			}, conf, func(c *agent.Config) { c.MaxSteps = 2 },
				batch2Tool{name: "loop_search", kind: tools.ReadOnly, summary: "loop_search loop", output: "loop"},
			)
		},
		"mcp-tool-call": func() batchRecording {
			conf := &batch2Confirm{}
			return batch2Agent(t, []llm.Message{
				batch2Assistant(batch2Call("m1", "files__read", `{"path":"x"}`)),
				batch2Finish(),
			}, conf, func(c *agent.Config) { c.RequirePlan = false },
				batch2Tool{name: "files__read", kind: tools.ReadOnly, summary: "files__read x", output: "mcp text"},
			)
		},
		"mcp-tool-rejected": func() batchRecording {
			conf := &batch2Confirm{decisions: []interaction.Decision{interaction.Approve, interaction.Reject}}
			return batch2Agent(t, []llm.Message{
				batch2Plan("run a tool", "a.txt"),
				batch2Assistant(batch2Call("m1", "files__read", `{"path":"x"}`)),
				batch2Finish(),
			}, conf, func(c *agent.Config) {},
				batch2Tool{name: "files__read", kind: tools.Mutating, summary: "files__write x", output: "mcp text"},
			)
		},
		"stats-local": func() batchRecording {
			s := agent.Stats{Steps: 3, Rejects: 1, OutsidePlan: 2, ReasoningTokens: 40, ModelTime: 1200 * 1000 * 1000}
			return batchRecording{Out: agent.FormatSummary("act", s) + "\n" + agent.FormatStatsLine(s)}
		},
		"stats-remote-priced": func() batchRecording {
			s := agent.Stats{Steps: 2, PromptTokens: 2000, CompletionTokens: 1000,
				Pricing: agent.Pricing{Remote: true, PriceIn: 2.5, PriceOut: 10}}
			return batchRecording{Out: agent.FormatSummary("answer", s) + "\n" + agent.FormatStatsLine(s)}
		},
	}
}

func TestBatch2Recordings(t *testing.T) {
	if len(batch2Recordings) == 0 {
		t.Skip("recordings data not present yet")
	}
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
				t.Fatalf("no recording for %q; regenerate with KONSOLAI_RECORD=1", name)
			}
			got := cases[name]()
			if got.Out != want.Out {
				t.Fatalf("Out differs\n got: %q\nwant: %q", got.Out, want.Out)
			}
			if got.Err != want.Err {
				t.Fatalf("Err differs\n got: %q\nwant: %q", got.Err, want.Err)
			}
			if got.Code != want.Code {
				t.Fatalf("exit code %d, want %d", got.Code, want.Code)
			}
			if strings.Join(got.Provider, "\n---\n") != strings.Join(want.Provider, "\n---\n") {
				t.Fatalf("provider requests differ\n got: %q\nwant: %q", got.Provider, want.Provider)
			}
			if strings.Join(got.Prompts, "\n---\n") != strings.Join(want.Prompts, "\n---\n") {
				t.Fatalf("prompts differ\n got: %q\nwant: %q", got.Prompts, want.Prompts)
			}
		})
	}
}

// TestRecordBatch2 regenerates the data file. It never runs unless requested.
func TestRecordBatch2(t *testing.T) {
	if os.Getenv("KONSOLAI_RECORD") != "1" {
		t.Skip("set KONSOLAI_RECORD=1 to regenerate the recordings")
	}
	cases := batch2Cases(t)
	names := make([]string, 0, len(cases))
	for name := range cases {
		names = append(names, name)
	}
	sort.Strings(names)
	var b strings.Builder
	b.WriteString("// Code generated by KONSOLAI_RECORD=1 go test ./internal/turn -run TestRecordBatch2; DO NOT EDIT.\n\n")
	b.WriteString("package turn\n\nfunc init() {\n\tbatch2Recordings = map[string]batchRecording{\n")
	for _, name := range names {
		rec := cases[name]()
		fmt.Fprintf(&b, "\t\t%q: {Out: %q, Err: %q, Code: %d, Provider: %s, Prompts: %s},\n",
			name, rec.Out, rec.Err, rec.Code, batch2StringSlice(rec.Provider), batch2StringSlice(rec.Prompts))
	}
	b.WriteString("\t}\n}\n")
	path := "recordings_data_test.go"
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("gofmt", "-w", path).CombinedOutput(); err != nil {
		t.Fatalf("gofmt %s: %v %s", path, err, out)
	}
	t.Logf("wrote %s with %d recordings", path, len(names))
}

func batch2StringSlice(in []string) string {
	if len(in) == 0 {
		return "nil"
	}
	parts := make([]string, len(in))
	for i, s := range in {
		parts[i] = fmt.Sprintf("%q", s)
	}
	return "[]string{" + strings.Join(parts, ", ") + "}"
}

// keep config imported for scenario profiles that may need it later.
var _ = config.Builtin
