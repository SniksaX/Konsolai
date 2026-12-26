// Package design shows a running app of the project inside the page of Konsolai
// and finds the line of a file that an element comes from. It is a proof: see
// docs/design/app-picker.md.
//
// The app is never shown from its own address. A View is a server of its own on
// another port and another host name than the page of Konsolai, so the browser
// keeps the two apart, and it takes Konsolai's cookie out of every request.
package design

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed pick.js
var pickScript []byte

const (
	pickPath  = "/__konsolai/pick.js"
	mostPage  = 5 << 20
	mostPages = 50
)

// Options say what a View shows.
type Options struct {
	// App is the address of the app, such as http://localhost:5173.
	App string
	// Root is the project, and Folder where the app was started.
	Root, Folder string
	// Page is the origin of Konsolai's page. Only it can ask the script.
	Page string
	// Cookie is the name that the app must never get.
	Cookie string
}

// View is one app that is shown.
type View struct {
	opts         Options
	app          *url.URL
	root, folder string
	host         string
	port         int
	client       *http.Client
	servers      []*http.Server

	mu sync.Mutex
	// pages are the start tags of the pages that were served, by path.
	pages map[string][]tag
}

// Open starts to serve the app. The caller closes the View.
func Open(o Options) (*View, error) {
	app, err := url.Parse(o.App)
	if err != nil || app.Scheme != "http" || app.Hostname() != "localhost" && app.Hostname() != "127.0.0.1" {
		return nil, errors.New("only an app on http://localhost can be shown")
	}
	page, err := url.Parse(o.Page)
	if err != nil || page.Host == "" {
		return nil, errors.New("the address of the page is missing")
	}
	// Cookies belong to a host name, whatever the port. So the app never has the
	// name that the page of Konsolai was opened with.
	host := "localhost"
	if page.Hostname() == "localhost" {
		host = "127.0.0.1"
	}
	root, err := filepath.EvalSymlinks(o.Root)
	if err != nil {
		return nil, err
	}
	v := &View{opts: o, app: app, root: root, folder: filepath.Join(root, o.Folder), host: host, pages: map[string][]tag{},
		client: &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	first, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	v.port = first.Addr().(*net.TCPAddr).Port
	listeners := []net.Listener{first}
	if host == "localhost" {
		// "localhost" can also be ::1. Nobody else may answer there.
		second, err := net.Listen("tcp6", net.JoinHostPort("::1", strconv.Itoa(v.port)))
		if err != nil && !noIPv6(err) {
			first.Close()
			return nil, err
		}
		if err == nil {
			listeners = append(listeners, second)
		}
	}
	for _, l := range listeners {
		s := &http.Server{Handler: v, ReadHeaderTimeout: 5 * time.Second}
		v.servers = append(v.servers, s)
		go func() { _ = s.Serve(l) }()
	}
	return v, nil
}

func noIPv6(err error) bool {
	return strings.Contains(err.Error(), "cannot assign requested address") || strings.Contains(err.Error(), "address family not supported")
}

// Close ends the servers.
func (v *View) Close() {
	for _, s := range v.servers {
		_ = s.Close()
	}
}

// Origin is where the page finds the app.
func (v *View) Origin() string { return fmt.Sprintf("http://%s:%d", v.host, v.port) }

func (v *View) isView(u *url.URL) bool { return u.Scheme+"://"+u.Host == v.Origin() }

func (v *View) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Another name can belong to a foreign page that points it here.
	if "http://"+r.Host != v.Origin() {
		http.Error(w, "host is not allowed", http.StatusForbidden)
		return
	}
	if r.URL.Path == pickPath {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(bytes.ReplaceAll(pickScript, []byte("KONSOLAI_PAGE"), []byte(v.opts.Page)))
		return
	}
	proxy := &httputil.ReverseProxy{Rewrite: v.toApp, ModifyResponse: v.fromApp, ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
		http.Error(w, "The app does not answer.", http.StatusBadGateway)
	}}
	proxy.ServeHTTP(w, r)
}

func (v *View) toApp(r *httputil.ProxyRequest) {
	r.SetURL(v.app)
	r.Out.Host = v.app.Host
	h := r.Out.Header
	cookies := r.In.Cookies()
	h.Del("Cookie")
	for _, c := range cookies {
		if c.Name != v.opts.Cookie {
			r.Out.AddCookie(c)
		}
	}
	if h.Get("Origin") == v.Origin() {
		h.Set("Origin", v.app.Scheme+"://"+v.app.Host)
	}
	if from, err := url.Parse(h.Get("Referer")); err == nil && v.isView(from) {
		from.Host = v.app.Host
		h.Set("Referer", from.String())
	} else {
		h.Del("Referer")
	}
	h.Set("Accept-Encoding", "gzip")
}

func (v *View) fromApp(r *http.Response) error {
	h := r.Header
	h.Del("X-Frame-Options")
	for i, policy := range h.Values("Content-Security-Policy") {
		h["Content-Security-Policy"][i] = v.policy(policy)
	}
	if to, err := r.Location(); err == nil && to.Host == v.app.Host {
		to.Scheme, to.Host = "http", fmt.Sprintf("%s:%d", v.host, v.port)
		h.Set("Location", to.String())
	}
	// An app must not write over Konsolai's cookie either.
	if set := h.Values("Set-Cookie"); len(set) > 0 {
		h.Del("Set-Cookie")
		for _, c := range set {
			if name, _, _ := strings.Cut(c, "="); strings.TrimSpace(name) != v.opts.Cookie {
				h.Add("Set-Cookie", c)
			}
		}
	}
	if !strings.HasPrefix(strings.ToLower(h.Get("Content-Type")), "text/html") || r.StatusCode == http.StatusNotModified || r.Request.Method == http.MethodHead {
		return nil
	}
	body := io.Reader(r.Body)
	if h.Get("Content-Encoding") == "gzip" {
		z, err := gzip.NewReader(r.Body)
		if err != nil {
			return err
		}
		body = z
	} else if h.Get("Content-Encoding") != "" {
		return nil
	}
	page, err := io.ReadAll(io.LimitReader(body, mostPage+1))
	if err != nil {
		return err
	}
	if len(page) > mostPage {
		return errors.New("design: the page is too large")
	}
	r.Body.Close()
	tags := startTags(page)
	v.mu.Lock()
	if len(v.pages) >= mostPages {
		clear(v.pages)
	}
	v.pages[r.Request.URL.Path] = tags
	v.mu.Unlock()
	page = markTags(page, tags, `<script src="`+pickPath+`"></script>`)
	r.Body = io.NopCloser(bytes.NewReader(page))
	r.ContentLength = int64(len(page))
	for _, name := range []string{"Content-Encoding", "Etag", "Last-Modified"} {
		h.Del(name)
	}
	h.Set("Content-Length", strconv.Itoa(len(page)))
	h.Set("Cache-Control", "no-store")
	return nil
}

// policy lets Konsolai's page show the app and its script run. The rest of the
// app's own rules stay.
func (v *View) policy(text string) string {
	var out, base []string
	scripts := false
	for _, rule := range strings.Split(text, ";") {
		f := strings.Fields(rule)
		if len(f) == 0 || strings.EqualFold(f[0], "frame-ancestors") {
			continue
		}
		if name := strings.ToLower(f[0]); name == "default-src" {
			base = f[1:]
		} else if name == "script-src" || name == "script-src-elem" {
			scripts = true
			if len(f) == 2 && f[1] == "'none'" {
				f = f[:1]
			}
			f = append(f, v.Origin()+pickPath)
		}
		out = append(out, strings.Join(f, " "))
	}
	if base != nil && !scripts {
		if len(base) == 1 && base[0] == "'none'" {
			base = nil
		}
		out = append(out, strings.Join(append([]string{"script-src"}, append(base, v.Origin()+pickPath)...), " "))
	}
	return strings.Join(out, "; ")
}
