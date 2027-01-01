package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/trace"
)

// TestEveryTryIsKept: a refused try, one whose connection broke and a cut answer are in
// the file with what arrived, and the key is not.
func TestEveryTryIsKept(t *testing.T) {
	const session = "0b6f2c1e-1111-4222-8333-444455556666"
	const key = "plain-looking-key-77"
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	logger, err := trace.Open(t.TempDir(), &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	trace.Install(logger)
	trace.KeepCalls(true)
	t.Cleanup(func() { trace.KeepCalls(false); trace.Install(nil); logger.Close() })

	try := 0
	c, _ := thinkServer(t, func(w http.ResponseWriter, r thinkRequest) {
		switch try++; try {
		case 1:
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = io.WriteString(w, `{"error":"busy, `+key+`"}`)
		case 2:
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, `data: {"choices":[{"delta":{"reasoning_content":"I think ","content":"half an"}}]}`+"\n\n")
		default:
			sseReply(w, "", "cut in the mid "+key, "length", 0, 50)
		}
	})
	c.SetRetry(3, 1)
	c.apiKey = func() (string, error) { return key, nil }
	ctx := trace.ByCaller(context.Background(), session, "researcher")
	_, _, err = c.Complete(ctx, []Message{{Role: RoleUser, Content: "go"}}, nil, ChatOptions{MaxTokens: 50})
	if err == nil {
		t.Fatal("the cut answer is no error")
	}
	data, err := os.ReadFile(filepath.Join(trace.CallsDir(), session+".jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), key) {
		t.Errorf("the key is in the file: %s", data)
	}
	var calls []trace.Call
	for _, line := range bytes.Split(bytes.TrimSpace(data), []byte("\n")) {
		var one trace.Call
		if err := json.Unmarshal(line, &one); err != nil {
			t.Fatal(err)
		}
		calls = append(calls, one)
	}
	if len(calls) != 3 {
		t.Fatalf("%d calls: %s", len(calls), data)
	}
	if one := calls[0]; !strings.Contains(one.Error, "503") || !strings.Contains(one.Error, "busy") || one.Who != "researcher" {
		t.Errorf("the refused try: %+v", one)
	}
	if one := calls[1]; one.Content != "half an" || one.Reasoning != "I think " || one.Error == "" || one.Finish != "" {
		t.Errorf("the broken try: %+v", one)
	}
	if one := calls[2]; !strings.HasPrefix(one.Content, "cut in the mid") || one.Finish != "length" || one.MaxTokens == 0 || one.Written != 50 || one.Error == "" {
		t.Errorf("the cut try: %+v", one)
	}
}
