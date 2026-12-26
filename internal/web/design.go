package web

import (
	"errors"
	"net"
	"net/http"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/SniksaX/Konsolai/internal/apps"
	"github.com/SniksaX/Konsolai/internal/design"
	"github.com/SniksaX/Konsolai/internal/repo"
)

// The running app beside the chat, see docs/design/app-picker.md.
//
// The policy of the page is fixed when the page loads, and it names every
// address that a frame may show. So Serve opens a few ports of its own first,
// and an app gets one of them when the user wants to see it.

// mostShown is how many apps can be shown at once.
const mostShown = 4

func init() {
	extraRoutes = append(extraRoutes, func(s *Server, mux *http.ServeMux) {
		mux.HandleFunc("POST /api/apps/{id}/view", s.showApp)
		mux.HandleFunc("/api/apps/{id}/view", fileMethodNotAllowed)
		mux.HandleFunc("POST /api/apps/{id}/pick", s.pickElement)
		mux.HandleFunc("/api/apps/{id}/pick", fileMethodNotAllowed)
	})
}

// appPort is one address for an app.
type appPort struct {
	port    int
	servers []*http.Server

	mu   sync.Mutex
	app  apps.App
	view *design.View
}

// openAppPorts starts to serve the addresses. They answer nothing until an app
// has one.
func (s *Server) openAppPorts() error {
	for range mostShown {
		listeners, port, err := listenLocal()
		if err != nil {
			s.closeAppPorts()
			return err
		}
		p := &appPort{port: port}
		for _, l := range listeners {
			server := &http.Server{Handler: s.appHandler(p), ReadHeaderTimeout: 5 * time.Second}
			p.servers = append(p.servers, server)
			go func() { _ = server.Serve(l) }()
		}
		s.appPorts = append(s.appPorts, p)
	}
	return nil
}

func (s *Server) closeAppPorts() {
	for _, p := range s.appPorts {
		for _, server := range p.servers {
			_ = server.Close()
		}
	}
}

// listenLocal takes a free port at 127.0.0.1, and the same one at ::1, which
// "localhost" can also mean: nobody else may answer there.
func listenLocal() ([]net.Listener, int, error) {
	var err error
	for range 10 {
		var first, second net.Listener
		if first, err = net.Listen("tcp4", "127.0.0.1:0"); err != nil {
			return nil, 0, err
		}
		port := first.Addr().(*net.TCPAddr).Port
		if second, err = net.Listen("tcp6", net.JoinHostPort("::1", strconv.Itoa(port))); err == nil {
			return []net.Listener{first, second}, port, nil
		}
		if !hasIPv6() {
			return []net.Listener{first}, port, nil
		}
		first.Close()
	}
	return nil, 0, err
}

func hasIPv6() bool {
	l, err := net.Listen("tcp6", "[::1]:0")
	if err != nil {
		return false
	}
	l.Close()
	return true
}

// framePolicy is the rule of the page about frames: nothing but the addresses
// for apps, at the host name of the page.
func (s *Server) framePolicy(r *http.Request) string {
	if len(s.appPorts) == 0 {
		return ""
	}
	name, _, _ := net.SplitHostPort(r.Host)
	rule := "; frame-src"
	for _, p := range s.appPorts {
		rule += " " + design.Origin(name, p.port)
	}
	return rule
}

// running is the app as it is now, if it runs and answers.
func (s *Server) running(id string) (apps.App, bool) {
	for _, app := range s.opts.Apps.List() {
		if app.ID == id && app.State == apps.Running && app.URL != "" {
			return app, true
		}
	}
	return apps.App{}, false
}

// current is the view of the port while its app runs. After that another program
// can have the port of the app, so nothing is passed on any more.
func (s *Server) current(p *appPort) (apps.App, *design.View) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.view == nil {
		return apps.App{}, nil
	}
	if app, ok := s.running(p.app.ID); !ok || app.URL != p.app.URL {
		p.app, p.view = apps.App{}, nil
	}
	return p.app, p.view
}

func (s *Server) appHandler(p *appPort) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, view := s.current(p); view != nil {
			view.ServeHTTP(w, r)
			return
		}
		http.Error(w, "No app is shown here.", http.StatusNotFound)
	})
}

// showApp gives a running app its address in the page. With it goes the command
// of its dev version, when it has one.
func (s *Server) showApp(w http.ResponseWriter, r *http.Request) {
	app, ok := s.running(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "this app does not run")
		return
	}
	if len(s.appPorts) == 0 {
		writeError(w, http.StatusNotImplemented, "internal", "this server cannot show an app")
		return
	}
	name, _, _ := net.SplitHostPort(r.Host)
	say := func(port int) {
		answer := map[string]any{"url": design.Origin(name, port)}
		if dev, ok := s.opts.Apps.Dev(app.ID); ok {
			answer["dev"] = dev.Command
		}
		writeJSON(w, http.StatusOK, answer)
	}
	s.showMu.Lock()
	defer s.showMu.Unlock()
	var free *appPort
	for _, p := range s.appPorts {
		at, view := s.current(p)
		if view != nil && at.ID == app.ID {
			say(p.port)
			return
		}
		if view == nil && free == nil {
			free = p
		}
	}
	if free == nil {
		writeError(w, http.StatusConflict, "conflict", "four apps are shown already; stop one of them first")
		return
	}
	view, err := design.New(design.Options{App: app.URL, Root: app.Project, Folder: app.Folder, Port: free.port, Page: s.opts.Port, Refused: s.filePathRefused})
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	free.mu.Lock()
	free.app, free.view = app, view
	free.mu.Unlock()
	say(free.port)
}

// pickElement finds the line of the element that the user clicked. It stores
// nothing and sends nothing.
func (s *Server) pickElement(w http.ResponseWriter, r *http.Request) {
	var p design.Pick
	if err := decodeJSONBody(r, &p); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid body")
		return
	}
	for _, port := range s.appPorts {
		if app, view := s.current(port); view != nil && app.ID == r.PathValue("id") {
			writeJSON(w, http.StatusOK, view.Find(r.Context(), p))
			return
		}
	}
	writeError(w, http.StatusNotFound, "not_found", "this app is not shown")
}

// said is a message without the picked element.
func said(message string) string {
	text, _, _ := design.Split(message)
	return text
}

// fromFolder is a file of the project as seen from a folder in it.
func fromFolder(root, folder, file string) (string, error) {
	real, err := filepath.EvalSymlinks(folder)
	if err != nil {
		return "", err
	}
	short, err := filepath.Rel(real, filepath.Join(root, filepath.FromSlash(file)))
	return filepath.ToSlash(short), err
}

// takePick adds the picked element to the message, after it read the line
// again. It reports false when it wrote the answer.
func (s *Server) takePick(w http.ResponseWriter, r *http.Request, req *TurnRequest) bool {
	if req.Pick == nil {
		return true
	}
	folder := s.turnFolder(r.Context(), *req)
	if folder == "" {
		writeError(w, http.StatusBadRequest, "bad_request", "a chat has no app to pick from")
		return false
	}
	files, err := design.NewProject(repo.Root(folder), s.filePathRefused)
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "the folder of the project is gone")
		return false
	}
	picked, err := files.Check(*req.Pick)
	if errors.Is(err, design.ErrChanged) {
		writeError(w, http.StatusConflict, "pick_changed", "The picked line changed, or its file is gone. Pick the element again.")
		return false
	}
	if picked.File != "" {
		// The model works in the folder of the session, which can be below the root.
		if picked.File, err = fromFolder(files.Root, folder, picked.File); err != nil {
			writeError(w, http.StatusBadRequest, "bad_request", "the folder of the project is gone")
			return false
		}
	}
	req.Text += picked.Block()
	return true
}
