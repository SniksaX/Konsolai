package web

import (
	"net/http"

	"github.com/SniksaX/Konsolai/internal/config"
)

// The hosts that the user allowed with "Always for this host". The page lists
// them and takes them back. Only the question itself can add one.
func init() {
	extraRoutes = append(extraRoutes, func(s *Server, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/remote-hosts", s.listRemoteHosts)
		mux.HandleFunc("/api/remote-hosts", fileMethodNotAllowed)
		mux.HandleFunc("DELETE /api/remote-hosts/{host}", s.takeBackRemoteHost)
		mux.HandleFunc("/api/remote-hosts/{host}", fileMethodNotAllowed)
	})
}

func (s *Server) listRemoteHosts(w http.ResponseWriter, _ *http.Request) {
	hosts := config.AlwaysHosts(s.opts.Profile)
	if hosts == nil {
		hosts = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"hosts": hosts})
}

func (s *Server) takeBackRemoteHost(w http.ResponseWriter, r *http.Request) {
	if err := config.TakeBackAlways(s.opts.Profile, r.PathValue("host")); err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "the host could not be taken back: "+err.Error())
		return
	}
	s.listRemoteHosts(w, r)
}
