package team

import (
	"context"
	"strings"
	"testing"
)

func TestTwice(t *testing.T) {
	for raw, want := range map[string]string{
		`{}`: "", `[1,{"a":1},{"a":2}]`: "", `{"a":{"b":1},"b":[{"a":1}],"c":"a"}`: "",
		`{"tasks":[{"id":"x","goal":"All of it."}],"tasks":[{"id":"x"}]}`: "tasks",
		`{"a":[{"b":{"c":[],"d":{},"c":1}}]}`:                             "c",
		`{"a":"b","b":"a","a":null}`:                                      "a",
	} {
		if got := twice(raw); got != want {
			t.Errorf("%s: %q, want %q", raw, got, want)
		}
	}
	ran := false
	give := tool("team_give", "", `{}`, func(context.Context, struct{}) (string, error) { ran = true; return "", nil })
	if _, err := give.Prepare(`{"tasks":[],"tasks":[]}`); err == nil || !strings.Contains(err.Error(), `"tasks" is there twice`) || ran {
		t.Errorf("the call was taken: %v", err)
	}
}
