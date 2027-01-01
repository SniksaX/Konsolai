package trace

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

const oneSession = "0b6f2c1e-1111-4222-8333-444455556666"

// keeping turns the trace of whole calls on for one test, with a logger that knows secrets.
func keeping(t *testing.T, secrets ...string) {
	t.Helper()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	logger, err := Open(t.TempDir(), &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	Install(logger)
	AddSecret(secrets...)
	KeepCalls(true)
	t.Cleanup(func() {
		KeepCalls(false)
		Install(nil)
		logger.Close()
	})
}

func kept(t *testing.T, session string) (string, []Call) {
	t.Helper()
	data, err := os.ReadFile(callsPath(session))
	if err != nil {
		t.Fatal(err)
	}
	var out []Call
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var one Call
		if err := json.Unmarshal([]byte(line), &one); err != nil {
			t.Fatalf("%v in %q", err, line)
		}
		out = append(out, one)
	}
	return string(data), out
}

func raw(texts ...string) []json.RawMessage {
	out := make([]json.RawMessage, 0, len(texts))
	for _, text := range texts {
		b, _ := json.Marshal(map[string]string{"role": "user", "content": text})
		out = append(out, b)
	}
	return out
}

func TestKeepCallMasksEveryPart(t *testing.T) {
	own := `my "own" key/value+1`
	hub := "ghp_" + strings.Repeat("a1B2", 9)
	keeping(t, own)
	args, _ := json.Marshal(map[string]string{"cmd": "echo " + own, "password": "hunter2hunter2", "token": hub})
	call, _ := json.Marshal([]map[string]any{{"id": "c1", "function": map[string]string{"name": "run", "arguments": string(args)}}})
	KeepCall(ByCaller(context.Background(), oneSession, "builder"), Call{
		Messages: raw("read "+own, "and "+hub), Content: "it is " + own, Reasoning: "so " + hub,
		ToolCalls: call, Error: "401 for " + own,
	})
	// The arguments of a cut answer are no whole JSON.
	half, _ := json.Marshal([]map[string]any{{"id": "c2", "function": map[string]string{"name": "run", "arguments": string(args[:len(args)-5])}}})
	KeepCall(ByCaller(context.Background(), oneSession, "builder"), Call{ToolCalls: half})
	text, calls := kept(t, oneSession)
	for _, no := range []string{"own", hub, "hunter2"} {
		if strings.Contains(text, no) {
			t.Errorf("the file holds %q: %s", no, text)
		}
	}
	if one := calls[0]; one.Who != "builder" || len(one.Messages) != 2 || one.Content != "it is ***" || !strings.Contains(string(one.ToolCalls), "echo ***") {
		t.Errorf("kept %+v", one)
	}
	for path, want := range map[string]os.FileMode{CallsDir(): 0o700, callsPath(oneSession): 0o600} {
		if info, err := os.Stat(path); err != nil || info.Mode().Perm() != want {
			t.Errorf("%s: %v %v", path, info.Mode(), err)
		}
	}
}

func TestKeepCallWritesOnlyNewMessages(t *testing.T) {
	keeping(t)
	lead, worker := ByCaller(context.Background(), oneSession, ""), ByCaller(context.Background(), oneSession, "writer")
	KeepCall(lead, Call{Messages: raw("a", "b")})
	KeepCall(worker, Call{Messages: raw("x")})
	KeepCall(lead, Call{Messages: raw("a", "b", "c")})
	KeepCall(lead, Call{Messages: raw("a", "changed")})
	_, calls := kept(t, oneSession)
	for i, want := range []struct {
		who       string
		same, new int
	}{{"main", 0, 2}, {"writer", 0, 1}, {"main", 2, 1}, {"main", 1, 1}} {
		if got := calls[i]; got.Who != want.who || got.Same != want.same || len(got.Messages) != want.new {
			t.Errorf("call %d: %+v, want %+v", i, got, want)
		}
	}
}

func TestCallsAreKeptOnlyOnRequestAndGoWithTheSession(t *testing.T) {
	keeping(t)
	ctx := ByCaller(context.Background(), oneSession, "")
	for _, none := range []string{"", "mem-3", "../" + oneSession} {
		if KeepsCall(ByCaller(context.Background(), none, "")) {
			t.Errorf("keeps a call of %q", none)
		}
	}
	KeepCall(ctx, Call{Messages: raw("a")})
	if err := DeleteCalls(oneSession); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(callsPath(oneSession)); !os.IsNotExist(err) {
		t.Fatalf("the file is still there: %v", err)
	}
	KeepCall(ctx, Call{Messages: raw("a")})
	if _, calls := kept(t, oneSession); calls[0].Same != 0 {
		t.Errorf("refers to a deleted call: %+v", calls[0])
	}
	KeepCalls(false)
	if KeepsCall(ctx) {
		t.Error("keeps a call after it was turned off")
	}
	if err := DeleteCalls(oneSession); err != nil {
		t.Errorf("without the trace: %v", err)
	}
	if _, err := os.Stat(callsPath(oneSession)); !os.IsNotExist(err) {
		t.Errorf("an old file stays when the trace is off: %v", err)
	}
}

func TestFullFromEnv(t *testing.T) {
	for value, want := range map[string]bool{"full": true, "FULL": true, "1": false, "": false} {
		t.Setenv("KONSOLAI_TRACE", value)
		if got := FullFromEnv(); got != want {
			t.Errorf("KONSOLAI_TRACE=%q: %v", value, got)
		}
	}
}
