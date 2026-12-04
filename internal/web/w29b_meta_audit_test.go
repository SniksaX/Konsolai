package web

// WEB-29b: an action carrying the legacy WEB-29 meta marker must never leak
// that marker through any API payload (session detail actions page or the
// extended trajectory), and the legacy marker is stripped from ActionRow.Meta.

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
)

type markerActionService struct {
	session.Service
	acts []store.ActionRow
	page []store.ActionRow
}

func (m markerActionService) ListActions(context.Context, string) ([]store.ActionRow, error) {
	return append([]store.ActionRow(nil), m.acts...), nil
}

func (m markerActionService) ListActionsPage(context.Context, string, int) ([]store.ActionRow, bool, error) {
	return append([]store.ActionRow(nil), m.page...), false, nil
}

func TestW29BActionMetaMarkerNeverAppearsInPayloads(t *testing.T) {
	baseSvc, id := trajectoryFixture(t)
	marker := "__konsolai_started_at=2026-12-03T12:00:00.123456789Z"
	row := store.ActionRow{
		Seq: 5, Tool: "write_file", Args: []byte(`{"path":"a.txt"}`), Kind: "write",
		Output: "wrote a.txt", Meta: "tool-meta\n" + marker + "\n__konsolai_exit_code=1", ToolCallID: "call-1",
	}
	svc := markerActionService{Service: baseSvc, acts: []store.ActionRow{row}, page: []store.ActionRow{row}}
	srv, err := New(Options{Sessions: svc, CWD: "/work/app", Profile: "p", History: "not-saved", Approval: "ask", Port: 0, Token: "exchange-token", Dist: distFS()})
	if err != nil {
		t.Fatal(err)
	}
	client, base := exchange(t, srv.Handler())
	for _, path := range []string{"/api/sessions/" + id, "/api/sessions/" + id + "/trajectory"} {
		resp := do(t, base, client, http.MethodGet, path, nil)
		var body json.RawMessage
		if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
			resp.Body.Close()
			t.Fatalf("%s decode: %v", path, err)
		}
		resp.Body.Close()
		text := string(body)
		if strings.Contains(text, "__konsolai_started_at") || strings.Contains(text, "__konsolai_exit_code") || strings.Contains(text, marker) {
			t.Fatalf("%s leaked the legacy action meta marker: %s", path, text)
		}
	}
}
