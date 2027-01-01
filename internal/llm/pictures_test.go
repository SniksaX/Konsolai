package llm

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/pictures"
)

func shot() Picture {
	return Picture{Info: pictures.Info{Hash: "ab", Type: "image/png", Name: "shot.png", Width: 4, Height: 3}, Data: []byte("the bytes")}
}

func messagesOf(t *testing.T, msgs []Message, vision bool) string {
	t.Helper()
	b, err := json.Marshal(wireMessages(msgs, vision, false))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestRequestWithoutPicturesKeepsItsBytes(t *testing.T) {
	msgs := []Message{{Role: RoleSystem, Content: "s"}, {Role: RoleUser, Content: "a <b>"}, {Role: RoleAssistant, ToolCalls: []ToolCall{{ID: "1", Type: "function"}}}, {Role: RoleTool, ToolCallID: "1"}}
	const want = `[{"role":"system","content":"s"},{"role":"user","content":"a \u003cb\u003e"},{"role":"assistant","content":"","tool_calls":[{"id":"1","type":"function","function":{"name":"","arguments":""}}]},{"role":"tool","content":"","tool_call_id":"1"}]`
	for _, vision := range []bool{true, false} {
		if got := messagesOf(t, msgs, vision); got != want {
			t.Errorf("vision %v:\n%s\nwant\n%s", vision, got, want)
		}
	}
}

func TestRequestWithPictures(t *testing.T) {
	gone := shot()
	gone.Data = nil
	msgs := []Message{{Role: RoleSystem, Content: "s"}, {Role: RoleUser, Content: "look", Pictures: []Picture{shot()}}}
	data := base64.StdEncoding.EncodeToString(shot().Data)
	if got, want := messagesOf(t, msgs, true), `[{"role":"system","content":"s"},{"role":"user","content":[{"type":"text","text":"look"},{"type":"image_url","image_url":{"url":"data:image/png;base64,`+data+`"}}]}]`; got != want {
		t.Errorf("%s\nwant\n%s", got, want)
	}
	if got, want := messagesOf(t, msgs, false), `[{"role":"system","content":"s"},{"role":"user","content":"look\n[picture: shot.png, 4x3; this model cannot read pictures]"}]`; got != want {
		t.Errorf("%s\nwant\n%s", got, want)
	}
	msgs[1].Pictures = []Picture{gone}
	if got, want := messagesOf(t, msgs, true), `[{"role":"system","content":"s"},{"role":"user","content":"look\n[picture: shot.png, 4x3; no longer attached]"}]`; got != want {
		t.Errorf("%s\nwant\n%s", got, want)
	}
	if stored, _ := json.Marshal(Message{Role: RoleUser, Pictures: []Picture{shot()}}); strings.Contains(string(stored), data) {
		t.Errorf("a stored message has the bytes: %s", stored)
	}
	if got := (Message{Content: "look", Pictures: []Picture{shot(), shot()}}).Text(); got != "look\n[2 pictures]" {
		t.Error(got)
	}
}

func TestPictureEstimateAndServerError(t *testing.T) {
	var body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write(b)
	}))
	defer srv.Close()
	c := New(srv.URL+"/v1", "m")
	p := shot()
	p.Data = make([]byte, 1<<20)
	plain := []Message{{Role: RoleUser, Content: "look"}}
	with := []Message{{Role: RoleUser, Content: "look", Pictures: []Picture{p, p}}}
	base := c.EstimatePromptTokens(plain, nil)
	if got := c.EstimatePromptTokens(with, nil); got != base {
		t.Errorf("without vision %d, want %d", got, base)
	}
	c.SetVision(true)
	if got := c.EstimatePromptTokens(with, nil); got != base+2*1024 {
		t.Errorf("estimate %d, want %d", got, base+2*1024)
	}
	_, _, err := c.Complete(context.Background(), with, nil, ChatOptions{})
	if err == nil || !strings.Contains(body, "data:image/png;base64,AAAA") {
		t.Fatalf("err %v, sent %.80s", err, body)
	}
	if strings.Contains(err.Error(), "AAAA") {
		t.Errorf("the error repeats the picture: %.200s", err)
	}
	if !c.Child().ReadsPictures() {
		t.Error("an agent's client lost the setting")
	}
}

func TestMergedMessagesKeepTheirPictures(t *testing.T) {
	first := []Picture{shot()}
	out := Normalize([]Message{{Role: RoleUser, Content: "a", Pictures: first}, {Role: RoleUser, Content: "b", Pictures: []Picture{shot()}}})
	if len(out) != 1 || len(out[0].Pictures) != 2 || len(first) != 1 {
		t.Fatalf("%+v", out)
	}
}
