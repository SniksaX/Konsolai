package session

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/store"
)

func sortedJSON(t *testing.T, raw []byte) []byte {
	t.Helper()
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	out, _ := json.Marshal(v)
	return out
}

func put(t *testing.T, svc Service, id, role, content string) {
	t.Helper()
	ctx := context.Background()
	seq, err := svc.NextSeq(ctx, id)
	if err == nil {
		err = svc.AppendMessage(ctx, id, seq, store.Message{Role: role, Content: content})
	}
	if err != nil {
		t.Fatal(err)
	}
}

func open(t *testing.T, svc Service, title string) string {
	t.Helper()
	id, err := svc.CreateSession(context.Background(), store.NewSession{Profile: "p", CWD: "/w", Mode: "answer", Model: "m", Title: title})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// TestBackendsKeepTheSameMaskedRows records the same tool activity in both
// backends: what they give back must match, with every secret masked.
func TestBackendsKeepTheSameMaskedRows(t *testing.T) {
	key := "sk-" + strings.Repeat("Q7", 20)
	type kept struct {
		Messages []store.Message
		Actions  []store.ActionRow
		Shell    []string
		Changes  []store.FileChangeRow
		Runs     []store.AgentRun
	}
	got := map[string]kept{}
	for _, f := range serviceFactories(t) {
		t.Run(f.name, func(t *testing.T) {
			svc, ctx := f.open(t), context.Background()
			id := open(t, svc, "title "+key)
			started, code := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), 3
			if err := svc.AppendMessage(ctx, id, 1, store.Message{Role: "assistant", Content: "use " + key,
				ToolCalls: []byte(`[{"id":"c1","function":{"name":"run_shell","arguments":"{\"cmd\":\"echo ` + key + `\"}"}}]`)}); err != nil {
				t.Fatal(err)
			}
			for i, a := range []store.ActionIn{
				{Tool: "run_shell", Args: []byte(`{"cmd":"echo ` + key + `"}`), Output: strings.Repeat("a", 9000) + key, ExitCode: &code, Meta: "m " + key, StartedAt: started, Duration: time.Second, ToolCallID: "c1"},
				{Tool: "write_file", Args: []byte("not json " + key), RejectReason: "no " + key, Decision: "rejected"},
				{Tool: "run_shell", IsError: true, Meta: "timed out after 2s", Decision: "auto"},
				{Tool: "run_shell", IsError: true, Decision: "auto"},
			} {
				a.SessionID, a.Seq, a.Kind = id, i+2, "read"
				if a.Decision == "" {
					a.Decision = "auto"
				}
				if err := svc.RecordAction(ctx, a); err != nil {
					t.Fatal(err)
				}
			}
			for i, c := range []store.FileChangeIn{
				{Path: "a.go", ExistedBefore: true, Before: []byte("old"), AfterHash: "h", Diff: "+k " + key},
				{Path: ".env", ExistedBefore: true, Before: []byte("X=1"), Diff: "+x"},
				{Path: "b.go", ExistedBefore: true, Before: []byte(key), Diff: "+y"},
				{Path: "c.bin", ExistedBefore: true, Before: make([]byte, 1<<20+1), Diff: "+z"},
			} {
				c.SessionID, c.Seq = id, i+6
				if err := svc.RecordFileChange(ctx, c); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := svc.RecordAgentRun(ctx, id, store.AgentRun{Turn: 1, Agent: "a1", Task: "t " + key, Summary: "s " + key,
				Error: "e " + key, Name: "n", Status: "done", StartedAt: started}); err != nil {
				t.Fatal(err)
			}
			var k kept
			var err error
			if k.Messages, err = svc.LoadMessages(ctx, id); err != nil {
				t.Fatal(err)
			}
			if k.Actions, _, err = svc.ListActionsPage(ctx, id, 10); err != nil {
				t.Fatal(err)
			}
			if k.Shell, err = svc.RecentShellOutputs(ctx, "p", 5); err != nil {
				t.Fatal(err)
			}
			if k.Changes, err = svc.ListFileChanges(ctx, id); err != nil {
				t.Fatal(err)
			}
			if k.Runs, err = svc.ListAgentRuns(ctx, id); err != nil {
				t.Fatal(err)
			}
			sess, err := svc.SessionByID(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			// Row ids, times and jsonb key order differ between backends.
			for i := range k.Messages {
				k.Messages[i].CreatedAt = time.Time{}
				k.Messages[i].ToolCalls = sortedJSON(t, k.Messages[i].ToolCalls)
				k.Messages[i].TokenEstimate = 0
			}
			for i := range k.Actions {
				k.Actions[i].Args = sortedJSON(t, k.Actions[i].Args)
				if at := k.Actions[i].StartedAt; at != nil {
					utc := at.UTC()
					k.Actions[i].StartedAt = &utc
				}
			}
			for i := range k.Changes {
				k.Changes[i].ID, k.Changes[i].SessionID = 0, ""
				k.Changes[i].BeforeContent = append([]byte{}, k.Changes[i].BeforeContent...)
			}
			for i := range k.Runs {
				k.Runs[i].ID, k.Runs[i].ParentActionID, k.Runs[i].StartedAt, k.Runs[i].Transcript = 0, nil, time.Time{}, nil
			}
			if len(k.Actions) != 4 || len(k.Changes) != 4 || len(k.Shell) != 3 || len(k.Runs) != 1 {
				t.Fatalf("kept %d actions, %d changes, %d outputs, %d runs", len(k.Actions), len(k.Changes), len(k.Shell), len(k.Runs))
			}
			dump := fmt.Sprintf("%s %+v %s %s", sess.Title, k.Runs, k.Shell, k.Messages[0].Content+string(k.Messages[0].ToolCalls))
			for _, a := range k.Actions {
				dump += string(a.Args) + a.Output + a.Meta + a.RejectReason
			}
			for _, c := range k.Changes {
				dump += c.Diff + string(c.BeforeContent)
			}
			if strings.Contains(dump, key) {
				t.Fatal("a kept row shows a secret")
			}
			got[f.name] = k
		})
	}
	if mem, ok := got["memory"]; ok {
		if pg, ok := got["postgres"]; ok && !reflect.DeepEqual(mem, pg) {
			a, b := fmt.Sprintf("%+v", mem), fmt.Sprintf("%+v", pg)
			at := 0
			for at < min(len(a), len(b)) && a[at] == b[at] {
				at++
			}
			t.Fatalf("the backends differ\nmemory   %.300s\npostgres %.300s", a[at:], b[at:])
		}
	}
}

func TestMemoryDropsOldestTurnsAtTheSessionLimit(t *testing.T) {
	ctx := context.Background()
	m := NewMemory(MemoryOptions{MaxSessionBytes: 40 << 10})
	id := open(t, m, "long")
	for turn := 1; turn <= 10; turn++ {
		put(t, m, id, "user", fmt.Sprintf("question %d", turn))
		msgs, _ := m.LoadMessages(ctx, id)
		number := 0
		for _, msg := range msgs {
			if msg.Role == "user" {
				number++
			}
		}
		seq, _ := m.NextSeq(ctx, id)
		put(t, m, id, "tool", strings.Repeat("r", 1500))
		if err := m.RecordAction(ctx, store.ActionIn{SessionID: id, Seq: seq, Tool: "read_file", Output: strings.Repeat("o", 2000)}); err != nil {
			t.Fatal(err)
		}
		if _, err := m.RecordLLMCall(ctx, id, store.LLMCall{Turn: number, Model: fmt.Sprintf("m%d", turn)}); err != nil {
			t.Fatal(err)
		}
		put(t, m, id, "assistant", fmt.Sprintf("answer %d", turn))
	}
	msgs, _ := m.LoadMessages(ctx, id)
	acts, _ := m.ListActions(ctx, id)
	calls, _ := m.ListLLMCalls(ctx, id)
	if last := msgs[len(msgs)-1]; last.Content != "answer 10" {
		t.Fatalf("the newest answer is gone: %+v", last)
	}
	if msgs[0].Role != "user" || len(msgs)%3 != 0 || len(msgs) < 9 || len(msgs) == 30 {
		t.Fatalf("kept %d messages from %q", len(msgs), msgs[0].Content)
	}
	if acts[0].Seq < msgs[0].Seq {
		t.Fatal("actions of a dropped turn stayed")
	}
	// A call still belongs to its turn after the older ones were dropped.
	users := []string{}
	for _, msg := range msgs {
		if msg.Role == "user" {
			users = append(users, strings.TrimPrefix(msg.Content, "question "))
		}
	}
	for _, c := range calls {
		if c.Turn < 1 || c.Turn > len(users) || "m"+users[c.Turn-1] != c.Model {
			t.Fatalf("call %s has turn %d, users %q", c.Model, c.Turn, users)
		}
	}
	if size := m.sessionBytes(id); size > 40<<10 {
		t.Fatalf("the session holds %d bytes", size)
	}
}

func TestMemoryBoundsOneHugeTurn(t *testing.T) {
	ctx := context.Background()
	m := NewMemory(MemoryOptions{MaxSessionBytes: 1 << 20, MaxMessagesPerSession: 50})
	id := open(t, m, "huge")
	put(t, m, id, "user", "the question")
	for i := 0; i < 80; i++ {
		put(t, m, id, "tool", strings.Repeat("t", 1000))
		seq, _ := m.NextSeq(ctx, id)
		if err := m.RecordFileChange(ctx, store.FileChangeIn{SessionID: id, Seq: seq, Path: "f", Diff: strings.Repeat("+ d\n", 5000)}); err != nil {
			t.Fatal(err)
		}
	}
	put(t, m, id, "assistant", "the answer")
	msgs, _ := m.LoadMessages(ctx, id)
	if len(msgs) != 50 || msgs[0].Content != "the question" || msgs[49].Content != "the answer" {
		t.Fatalf("%d messages, first %.20q, last %.20q", len(msgs), msgs[0].Content, msgs[len(msgs)-1].Content)
	}
	if size := m.sessionBytes(id); size > 1<<20 {
		t.Fatalf("the session holds %d bytes", size)
	}
	if got := clipText("aéé", 4); got != "aé" {
		t.Fatalf("clip %q", got)
	}
}

func TestMemoryDropsTheIdlestSessionAtTheTotalLimit(t *testing.T) {
	ctx := context.Background()
	m := NewMemory(MemoryOptions{MaxTotalBytes: 100 << 10})
	running := open(t, m, "running")
	put(t, m, running, "user", strings.Repeat("r", 30<<10))
	var done []string
	for i := 0; i < 4; i++ {
		id := open(t, m, "done")
		put(t, m, id, "user", strings.Repeat("d", 30<<10))
		if err := m.RecordAction(ctx, store.ActionIn{SessionID: id, Seq: 2, Tool: "read_file"}); err != nil {
			t.Fatal(err)
		}
		if _, err := m.RecordAgentTask(ctx, id, store.AgentTask{Turn: 1, Key: "k"}); err != nil {
			t.Fatal(err)
		}
		if err := m.EndSession(ctx, id, "finished"); err != nil {
			t.Fatal(err)
		}
		done = append(done, id)
	}
	for id, want := range map[string]bool{running: true, done[0]: false, done[1]: false, done[2]: true, done[3]: true} {
		if _, err := m.SessionByID(ctx, id); (err == nil) != want {
			t.Fatalf("session %s kept=%v, want %v", id, err == nil, want)
		}
	}
	for name, n := range map[string]int{"order": len(m.order), "actions": len(m.actions) + 1, "tasks": len(m.agentTasks) + 1} {
		if n != 3 {
			t.Fatalf("%s still holds rows of dropped sessions (%d)", name, n)
		}
	}
}

// A clear must keep the other sessions under the limits.
func TestMemoryClearKeepsTheOrderOfTheRest(t *testing.T) {
	ctx := context.Background()
	m := NewMemory(MemoryOptions{MaxSessions: 2})
	open(t, m, "here")
	other, err := m.CreateSession(ctx, store.NewSession{Profile: "p", CWD: "/other", Title: "other"})
	if err != nil {
		t.Fatal(err)
	}
	if n, err := m.ClearSessions(ctx, "p", "/w", false, false); err != nil || n.Sessions != 1 {
		t.Fatalf("clear %+v %v", n, err)
	}
	if len(m.order) != 1 || m.order[0] != other {
		t.Fatalf("order %q", m.order)
	}
	for i := 0; i < 5; i++ {
		open(t, m, "more")
	}
	if len(m.sessions) != 2 {
		t.Fatalf("%d sessions, limit 2", len(m.sessions))
	}
}

func TestMemoryWebCacheHasAByteLimit(t *testing.T) {
	ctx := context.Background()
	m := NewMemory(MemoryOptions{})
	for i := 0; i < 8; i++ {
		m.web[fmt.Sprint(i)] = memWeb{text: strings.Repeat("w", 1<<20), expires: time.Now().Add(time.Minute)}
	}
	if err := m.PutWebCache(ctx, "9", "t", strings.Repeat("web\n", 1000), time.Hour); err != nil {
		t.Fatal(err)
	}
	used := 0
	for _, w := range m.web {
		used += len(w.title) + len(w.text)
	}
	if _, _, ok, _ := m.GetWebCache(ctx, "9"); !ok || used > maxWebCacheBytes || len(m.web) != 8 {
		t.Fatalf("newest kept %v, %d bytes", ok, used)
	}
}

// The reason of the last turn names a command, so both backends mask it.
func TestBackendsMaskTheLastReason(t *testing.T) {
	key := "ghp_" + strings.Repeat("z9Q8", 9)
	for _, f := range serviceFactories(t) {
		t.Run(f.name, func(t *testing.T) {
			svc, ctx := f.open(t), context.Background()
			id, err := svc.CreateSession(ctx, store.NewSession{Profile: "p", CWD: "/w", Mode: "act", Title: "t"})
			if err != nil {
				t.Fatal(err)
			}
			w := svc.(interface {
				SetSessionLastReason(ctx context.Context, id, reason string) error
			})
			if err := w.SetSessionLastReason(ctx, id, "last check passed: MYVAR="+key+" sh t.sh"); err != nil {
				t.Fatal(err)
			}
			s, err := svc.SessionByID(ctx, id)
			if err != nil || strings.Contains(s.LastReason, key) || !strings.Contains(s.LastReason, "sh t.sh") {
				t.Errorf("last reason %q, %v", s.LastReason, err)
			}
		})
	}
}
