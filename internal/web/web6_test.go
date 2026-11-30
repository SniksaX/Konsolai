package web

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/turn"
)

type eventSink = event.Sink
type interactionInteractor = interaction.Interactor
type turnResult = turn.Result

func TestEventsWithoutActiveTurnIsNoContent(t *testing.T) {
	mem := session.NewMemory(session.MemoryOptions{})
	id, _ := mem.CreateSession(context.Background(), store.NewSession{Profile: "p", Title: "done", CWD: "/tmp/project"})
	srv, err := New(Options{Sessions: mem, CWD: "/tmp/project", Profile: "p", Port: 0, Token: "exchange-token",
		StartTurn: func(context.Context, TurnRequest, eventSink, interactionInteractor) turnResult {
			return turnResult{}
		}})
	if err != nil {
		t.Fatal(err)
	}
	c, base := exchange(t, srv.Handler())
	resp := do(t, base, c, http.MethodGet, "/events?session="+id, nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("events %d", resp.StatusCode)
	}
}

func TestTrajectoryReadsStoredMessages(t *testing.T) {
	mem := session.NewMemory(session.MemoryOptions{})
	ctx := context.Background()
	id, _ := mem.CreateSession(ctx, store.NewSession{Profile: "p", Title: "t", CWD: "/tmp/project"})
	seq, _ := mem.NextSeq(ctx, id)
	_ = mem.AppendMessage(ctx, id, seq, store.Message{Role: "user", Content: "hello"})
	srv, err := New(Options{Sessions: mem, CWD: "/tmp/project", Profile: "p", Port: 0, Token: "exchange-token"})
	if err != nil {
		t.Fatal(err)
	}
	c, base := exchange(t, srv.Handler())
	resp := do(t, base, c, http.MethodGet, "/api/sessions/"+id+"/trajectory", nil)
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	body := string(raw)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("trajectory %d %s", resp.StatusCode, body)
	}
	var out struct {
		Events []struct {
			Kind   string `json:"kind"`
			Lane   string `json:"lane"`
			Detail string `json:"detail"`
		} `json:"events"`
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Events) != 1 || out.Events[0].Kind != "USER" || out.Events[0].Lane != "input" || out.Events[0].Detail != "hello" {
		t.Fatalf("events %+v", out.Events)
	}
}
