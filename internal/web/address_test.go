package web

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"
)

// Every address of the page is the same document, and anything else is still not there.
func TestPageAddresses(t *testing.T) {
	s := &Server{dist: fstest.MapFS{"index.html": {Data: []byte("<!doctype html>")}}}
	for path, want := range map[string]int{
		"/": http.StatusOK, "/code": http.StatusOK, "/chat/s1": http.StatusOK, "/teams/s1/work/ada": http.StatusOK,
		"/team/new": http.StatusOK, "/project/4": http.StatusOK, "/usage": http.StatusOK,
		"/else": http.StatusNotFound, "/codex": http.StatusNotFound, "/code/": http.StatusNotFound, "/code/a/b/c/d": http.StatusNotFound, "/favicon.ico": http.StatusNotFound,
	} {
		w := httptest.NewRecorder()
		s.index(w, httptest.NewRequest(http.MethodGet, path, http.NoBody))
		if w.Code != want {
			t.Errorf("%s: %d, want %d", path, w.Code, want)
		}
	}
}

// The document has no data, so it needs no key. All that has data still does.
func TestPageAddressesNeedNoKey(t *testing.T) {
	for _, c := range []struct {
		method, path string
		want         bool
	}{
		{http.MethodGet, "/teams/s1/work", true}, {http.MethodHead, "/usage", true},
		{http.MethodPost, "/teams/s1", false}, {http.MethodDelete, "/project/4", false},
		{http.MethodGet, "/api/sessions", false}, {http.MethodGet, "/events", false}, {http.MethodGet, "/code/a/b/c/api", false}, {http.MethodGet, "/project", true},
	} {
		if got := open(httptest.NewRequest(c.method, c.path, http.NoBody)); got != c.want {
			t.Errorf("%s %s without a key: %v, want %v", c.method, c.path, got, c.want)
		}
	}
}
