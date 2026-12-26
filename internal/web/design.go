package web

import (
	_ "embed"
	"errors"
	"html/template"
	"net/http"
	"strings"
	"sync"

	"github.com/SniksaX/Konsolai/internal/apps"
	"github.com/SniksaX/Konsolai/internal/design"
)

// A proof, see docs/design/app-picker.md: GET /design/{app} shows a running app
// in a frame, and POST /api/design/{app}/pick finds the line of the element
// that the user clicked.

//go:embed design.js
var designScript []byte

//go:embed design.css
var designStyle []byte

var designPage = template.Must(template.New("").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><title>Konsolai: your app</title><link rel="stylesheet" href="/design.css"></head>
<body data-app="{{.ID}}" data-view="{{.Origin}}">
<header><button id="pick" type="button" aria-pressed="false">Pick an element</button><output id="result">Press the button, then click something in your app.</output></header>
<main><iframe id="view" title="Your app" src="{{.Origin}}/" sandbox="allow-scripts allow-same-origin allow-forms" referrerpolicy="no-referrer"></iframe><div id="glass" hidden><div id="box" hidden></div></div></main>
<script src="/design.js"></script></body></html>
`))

type designViews struct {
	mu   sync.Mutex
	list map[string]*design.View
}

// ShowDesignProof adds the routes of the proof to the servers made after it.
// Only cmd/designproof calls it, so "konsolai web" does not have them.
func ShowDesignProof() {
	extraRoutes = append(extraRoutes, func(s *Server, mux *http.ServeMux) {
		views := &designViews{list: map[string]*design.View{}}
		mux.HandleFunc("GET /design/{app}", func(w http.ResponseWriter, r *http.Request) { views.page(s, w, r) })
		mux.HandleFunc("POST /api/design/{app}/pick", views.pick)
		asset := func(kind string, body []byte) http.HandlerFunc {
			return func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", kind)
				_, _ = w.Write(body)
			}
		}
		mux.HandleFunc("GET /design.js", asset("text/javascript; charset=utf-8", designScript))
		mux.HandleFunc("GET /design.css", asset("text/css; charset=utf-8", designStyle))
	})
}

func (d *designViews) page(s *Server, w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("app")
	var app apps.App
	for _, a := range s.opts.Apps.List() {
		if a.ID == id && a.State == apps.Running {
			app = a
		}
	}
	if app.URL == "" {
		writeError(w, http.StatusNotFound, "not_found", "app not found")
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if old := d.list[id]; old != nil {
		old.Close()
	}
	view, err := design.Open(design.Options{App: app.URL, Root: app.Project, Folder: app.Folder, Page: "http://" + r.Host, Cookie: cookieName})
	if err != nil {
		writeError(w, http.StatusBadGateway, "app", err.Error())
		return
	}
	d.list[id] = view
	// The frame can go nowhere else, also not by itself.
	w.Header().Set("Content-Security-Policy", headerPolicy+"; frame-src "+view.Origin())
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = designPage.Execute(w, struct{ ID, Origin string }{id, view.Origin()})
}

func (d *designViews) pick(w http.ResponseWriter, r *http.Request) {
	d.mu.Lock()
	view := d.list[r.PathValue("app")]
	d.mu.Unlock()
	if view == nil {
		writeError(w, http.StatusNotFound, "not_found", "app not found")
		return
	}
	var p design.Pick
	if err := decodeJSONBody(r, &p); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid body")
		return
	}
	place, err := view.Find(r.Context(), p)
	if errors.Is(err, design.ErrNoPlace) {
		writeJSON(w, http.StatusOK, map[string]any{"tag": p.Tag, "text": p.Text, "selector": p.Selector, "place": nil, "why": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tag": p.Tag, "text": p.Text, "selector": p.Selector, "components": strings.Join(p.Components, " < "), "place": place})
}
