package web

import (
	"net/http"
	"testing"

	"github.com/SniksaX/Konsolai/internal/session"
)

// TestProjectPrefsLabelOnlyKeepsOtherFields is the WEB-28 Q2 server-side proof:
// a label-only PUT label update returns 200 and preserves the stored hidden,
// parent and position fields (the page's rename path only sends the label).
func TestProjectPrefsLabelOnlyKeepsOtherFields(t *testing.T) {
	svc := session.NewMemory(session.MemoryOptions{})
	site := ePrefsSite(t, svc, "default")

	status, raw := ePrefsDo(t, site, http.MethodPut, "/api/project-prefs", []byte(`{"path":"/work/shop","hidden":true,"parent":"/work/root"}`))
	if status != http.StatusOK {
		t.Fatalf("create pref: %d %s", status, raw)
	}
	before := decodeProjectPrefsRow(t, raw)
	if !before.Hidden || before.Parent != "/work/root" {
		t.Fatalf("setup row %+v", before)
	}

	status, raw = ePrefsDo(t, site, http.MethodPut, "/api/project-prefs", []byte(`{"path":"/work/shop","label":"Renamed"}`))
	if status != http.StatusOK {
		t.Fatalf("label-only PUT: %d %s", status, raw)
	}
	after := decodeProjectPrefsRow(t, raw)
	if after.Label != "Renamed" || !after.Hidden || after.Parent != "/work/root" || after.Position != before.Position {
		t.Fatalf("label-only PUT changed unrelated fields: before %+v after %+v", before, after)
	}
}
