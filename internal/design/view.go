// Package design shows a running app of the project inside the page of Konsolai
// and finds the line of a file that an element comes from. See
// docs/design/app-picker.md.
//
// The page never shows the app from its own address. A View stands between them
// on a port of its own: it adds the script that answers which element is at a
// point, and it keeps what belongs to Konsolai away from the app.
package design

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"errors"
	"io"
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

	// oldCookie gave access to Konsolai up to v0.9.0, which can still run beside
	// this one, and keyHeader does today.
	oldCookie = "konsolai_web"
	keyHeader = "X-Konsolai-Key"
)

// Options say what a View shows.
type Options struct {
	// App is the address of the app, such as http://localhost:5173.
	App string
	// Root is the project, and Folder where the app was started.
	Root, Folder string
	// Port is where the View is served, and Page the port of Konsolai's page.
	// Only that page, at the same host name, can ask the script.
	Port, Page int
	// Refused says that a file is never shown, besides hidden ones.
	Refused func(path string) bool
}

// View is one app that is shown. It serves nothing by itself.
type View struct {
	opts   Options
	app    *url.URL
	files  Project
	folder string
	client *http.Client

	mu sync.Mutex
	// pages are the start tags of the pages that were served, by path.
	pages map[string][]tag
}

// New makes the View of an app.
func New(o Options) (*View, error) {
	app, err := url.Parse(o.App)
	if err != nil || app.Scheme != "http" || app.Hostname() != "localhost" && app.Hostname() != "127.0.0.1" {
		return nil, errors.New("only an app on http://localhost can be shown")
	}
	files, err := NewProject(o.Root, o.Refused)
	if err != nil {
		return nil, err
	}
	return &View{opts: o, app: app, files: files, folder: filepath.Join(files.Root, o.Folder), pages: map[string][]tag{},
		client: &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

// Origin is the address of a port at one of the two names of this machine, or
// "" for another name.
func Origin(name string, port int) string {
	if name != "127.0.0.1" && name != "localhost" {
		return ""
	}
	return "http://" + name + ":" + strconv.Itoa(port)
}

func (v *View) isView(u *url.URL) bool {
	at := Origin(u.Hostname(), v.opts.Port)
	return at != "" && u.Scheme+"://"+u.Host == at
}

func (v *View) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Another name can belong to a foreign page that points it here.
	here := &url.URL{Scheme: "http", Host: r.Host}
	if !v.isView(here) {
		http.Error(w, "host is not allowed", http.StatusForbidden)
		return
	}
	// A service worker would outlive the app, and the next one gets this address.
	if r.Header.Get("Service-Worker") != "" {
		http.Error(w, "a service worker is not allowed here", http.StatusForbidden)
		return
	}
	page := Origin(here.Hostname(), v.opts.Page)
	if r.URL.Path == pickPath {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(bytes.ReplaceAll(pickScript, []byte("KONSOLAI_PAGE"), []byte(page)))
		return
	}
	proxy := &httputil.ReverseProxy{
		Rewrite:        func(p *httputil.ProxyRequest) { v.toApp(p, here) },
		ModifyResponse: func(resp *http.Response) error { return v.fromApp(resp, here.String(), page) },
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
			http.Error(w, "The app does not answer.", http.StatusBadGateway)
		},
	}
	proxy.ServeHTTP(w, r)
}

func (v *View) toApp(r *httputil.ProxyRequest, here *url.URL) {
	r.SetURL(v.app)
	r.Out.Host = v.app.Host
	h := r.Out.Header
	h.Del(keyHeader)
	cookies := r.In.Cookies()
	h.Del("Cookie")
	for _, c := range cookies {
		if c.Name != oldCookie {
			r.Out.AddCookie(c)
		}
	}
	if h.Get("Origin") == here.String() {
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

func (v *View) fromApp(r *http.Response, here, shownBy string) error {
	h := r.Header
	h.Del("X-Frame-Options")
	for i, policy := range h.Values("Content-Security-Policy") {
		h["Content-Security-Policy"][i] = policyWith(policy, here+pickPath)
	}
	// Nobody else may show the app in a frame, whatever its own rule was.
	h.Add("Content-Security-Policy", "frame-ancestors 'self' "+shownBy)
	if to, err := r.Location(); err == nil && to.Host == v.app.Host {
		to.Scheme, to.Host = "http", strings.TrimPrefix(here, "http://")
		h.Set("Location", to.String())
	}
	// An app must not write over the cookie of an older Konsolai either.
	if set := h.Values("Set-Cookie"); len(set) > 0 {
		h.Del("Set-Cookie")
		for _, c := range set {
			if name, _, _ := strings.Cut(c, "="); strings.TrimSpace(name) != oldCookie {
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

// policyWith lets Konsolai's page show the app and the script run. The rest of
// the app's own rules stay.
func policyWith(text, script string) string {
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
			f = append(f, script)
		}
		out = append(out, strings.Join(f, " "))
	}
	if base != nil && !scripts {
		if len(base) == 1 && base[0] == "'none'" {
			base = nil
		}
		out = append(out, strings.Join(append([]string{"script-src"}, append(base, script)...), " "))
	}
	return strings.Join(out, "; ")
}
