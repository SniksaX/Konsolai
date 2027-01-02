package web

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"net/http"
	"strings"
)

// The page proves who it is with a key in a header. A cookie cannot do that: the
// browser sends it to every program on the same host name, whatever its port, so
// a started app or any other local server would get it.
//
// The printed link carries a token behind "#", which a browser never sends. The
// page swaps it for a key with POST /api/key. A token works once, so a link left
// in the history of the browser opens nothing. A key lives as long as the server.

const (
	keyHeader = "X-Konsolai-Key"
	keyPath   = "/api/key"
)

func newSecret() string {
	var b [32]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// Token is the token of the next link (never logged by the server).
func (s *Server) Token() string {
	s.keyMu.Lock()
	defer s.keyMu.Unlock()
	return s.token
}

// link is the address that signs a page in once.
func link(host, token string) string { return "http://" + host + "/#token=" + token }

// giveKey swaps the token of the link for a new key, and makes the next token.
func (s *Server) giveKey(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "bad_request", "method not allowed")
		return
	}
	var body struct {
		Token string `json:"token"`
	}
	if err := decodeJSONBody(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid body")
		return
	}
	s.keyMu.Lock()
	if subtle.ConstantTimeCompare([]byte(body.Token), []byte(s.token)) != 1 {
		s.keyMu.Unlock()
		writeError(w, http.StatusUnauthorized, "unauthorized", "this link was used before or is not from this server")
		return
	}
	key, next := newSecret(), newSecret()
	s.keys[key] = struct{}{}
	s.token = next
	s.keyMu.Unlock()
	if s.opts.LinkUsed != nil {
		s.opts.LinkUsed(next)
	}
	writeJSON(w, http.StatusOK, map[string]string{"key": key})
}

func (s *Server) authorized(r *http.Request) bool {
	key := r.Header.Get(keyHeader)
	if key == "" {
		return false
	}
	s.keyMu.Lock()
	defer s.keyMu.Unlock()
	_, ok := s.keys[key]
	return ok
}

// open are the requests that need no key: the page itself, which holds no data
// and is what signs in, and the swap.
func open(r *http.Request) bool {
	if r.Method == http.MethodPost {
		return r.URL.Path == keyPath
	}
	if !isSafeMethod(r.Method) {
		return false
	}
	p := r.URL.Path
	return pageAddress.MatchString(p) || p == "/favicon.ico" || p == "/favicon.svg" || strings.HasPrefix(p, "/assets/")
}
