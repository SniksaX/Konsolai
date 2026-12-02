package web

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/turn"
)

func TestWebAnswerErrorsAreBadRequest(t *testing.T) {
	block := make(chan struct{})
	start := func(ctx context.Context, _ TurnRequest, _ event.Sink, _ interaction.Interactor) turn.Result {
		<-block
		return turn.Result{}
	}
	srv, err := New(Options{Sessions: session.NewMemory(session.MemoryOptions{}), CWD: "/tmp/project", Profile: "p", Port: 0, Token: "exchange-token", StartTurn: start})
	if err != nil {
		t.Fatal(err)
	}
	c, base := exchange(t, srv.Handler())
	out := doJSON(t, c, http.MethodPost, base+"/api/turns", `{"text":"x"}`, 201)
	turnID, _ := out["turn_id"].(string)
	body := `{"question_id":"missing","decision":"approve"}`
	doJSON(t, c, http.MethodPost, base+"/api/turns/"+turnID+"/answer", body, 400)
	doJSON(t, c, http.MethodPost, base+"/api/turns/other/answer", body, 400)
	close(block)
	deadline := time.After(2 * time.Second)
	for {
		srv.turnMu.Lock()
		active := len(srv.turns) > 0
		srv.turnMu.Unlock()
		if !active {
			break
		}
		select {
		case <-deadline:
			t.Fatal("turn did not end")
		case <-time.After(10 * time.Millisecond):
		}
	}
	doJSON(t, c, http.MethodPost, base+"/api/turns/"+turnID+"/answer", body, 400)
}
