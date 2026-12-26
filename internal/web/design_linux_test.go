package web

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/apps"
	"github.com/SniksaX/Konsolai/internal/design"
)

// startPlainApp serves a folder with python3, as an app of a project.
func startPlainApp(t *testing.T, m *apps.Manager, page string) apps.App {
	t.Helper()
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("no python3 here")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte(page), 0o600); err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	app, err := m.Start(t.Context(), apps.Spec{SessionID: "s", Project: dir, Folder: ".", Port: port, Env: os.Environ(),
		Command: fmt.Sprintf("python3 -m http.server %d --bind 127.0.0.1", port)})
	if err != nil || app.State != apps.Running {
		t.Fatalf("%+v, %v", app, err)
	}
	return app
}

func read(t *testing.T, resp *http.Response, err error) (int, string) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func TestAppIsShownBesideTheChat(t *testing.T) {
	m := apps.New()
	first := startPlainApp(t, m, "<html>\n<p>one</p>\n<p>two</p>\n</html>\n")
	ctx, cancel := context.WithCancel(t.Context())
	lines, done := make(chan string, 9), make(chan error, 1)
	go func() {
		_, err := Serve(ctx, RunOptions{NoOpen: true, Options: Options{CWD: t.TempDir(), Version: "test", Apps: m}}, func(line string) { lines <- line })
		done <- err
	}()
	link, err := url.Parse(<-lines)
	if err != nil {
		t.Fatal(err)
	}
	// The other name of this machine: the app gets the name that the page has.
	base := "http://localhost:" + link.Port()
	c := signedIn(t, base, strings.TrimPrefix(link.Fragment, "token="))

	resp, err := http.Get(base + "/")
	if status, _ := read(t, resp, err); status != http.StatusOK {
		t.Fatalf("page: %d", status)
	}
	rule, frames, _ := strings.Cut(resp.Header.Get("Content-Security-Policy"), "; frame-src ")
	places := strings.Fields(frames)
	if rule != headerPolicy || len(places) != mostShown || resp.Header.Get("Origin-Agent-Cluster") != "?1" {
		t.Fatalf("policy %q, frames %q", rule, frames)
	}
	for _, place := range places {
		if u, err := url.Parse(place); err != nil || u.Hostname() != "localhost" || u.Port() == link.Port() || strings.Contains(place, "*") {
			t.Errorf("a frame may show %s", place)
		}
		resp, err := http.Get(place + "/")
		if status, body := read(t, resp, err); status != http.StatusNotFound || !strings.Contains(body, "No app") {
			t.Errorf("before any app: %d %s", status, body)
		}
	}

	post := func(path, body string) (int, string) {
		t.Helper()
		resp := do(t, base, c, http.MethodPost, path, strings.NewReader(body))
		return read(t, resp, nil)
	}
	show := func(app apps.App) string {
		t.Helper()
		status, body := post("/api/apps/"+app.ID+"/view", "")
		var out struct{ URL string }
		if err := json.Unmarshal([]byte(body), &out); err != nil || status != http.StatusOK || !strings.Contains(" "+frames+" ", " "+out.URL+" ") {
			t.Fatalf("show: %d %s", status, body)
		}
		return out.URL
	}
	req, _ := http.NewRequest(http.MethodPost, base+"/api/apps/"+first.ID+"/view", nil)
	req.Header.Set("Origin", base)
	resp, err = http.DefaultClient.Do(req)
	if status, _ := read(t, resp, err); status != http.StatusUnauthorized {
		t.Errorf("without the key: %d", status)
	}
	if status, _ := post("/api/apps/unknown/view", ""); status != http.StatusNotFound {
		t.Errorf("unknown app: %d", status)
	}
	if status, _ := post("/api/apps/"+first.ID+"/pick", `{"tag":"p"}`); status != http.StatusNotFound {
		t.Errorf("a pick in an app that is not shown: %d", status)
	}
	if _, body := post("/api/apps/"+first.ID+"/view", ""); strings.Contains(body, "dev") {
		t.Errorf("an app without a script has a dev version: %s", body)
	}
	if err := os.WriteFile(filepath.Join(first.Project, "package.json"), []byte(`{"scripts":{"dev":"vite"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, body := post("/api/apps/"+first.ID+"/view", ""); !strings.Contains(body, `"dev":"npm run dev"`) {
		t.Errorf("the dev version is not named: %s", body)
	}
	at := show(first)
	if again := show(first); again != at {
		t.Errorf("the second time at %s, not %s", again, at)
	}
	resp, err = http.Get(at + "/")
	if status, body := read(t, resp, err); status != http.StatusOK || !strings.Contains(body, "/__konsolai/pick.js") || !strings.Contains(body, ">two</p>") {
		t.Errorf("the app: %d %s", status, body)
	}
	status, body := post("/api/apps/"+first.ID+"/pick", `{"tag":"p","text":"two","clues":[{"file":"/etc/passwd","line":1},{"url":"`+at+`/","tag":2}]}`)
	var picked design.Picked
	if err := json.Unmarshal([]byte(body), &picked); err != nil || status != http.StatusOK || picked.File != "index.html" || picked.Line != 3 || picked.Code != "<p>two</p>" {
		t.Errorf("pick: %d %s", status, body)
	}

	// Each running app has an address of its own, and there is a last one.
	seen, last := map[string]bool{at: true}, first
	for range mostShown - 1 {
		last = startPlainApp(t, m, "x")
		seen[show(last)] = true
	}
	if len(seen) != mostShown {
		t.Errorf("%d addresses for %d apps", len(seen), mostShown)
	}
	more := startPlainApp(t, m, "x")
	if status, body := post("/api/apps/"+more.ID+"/view", ""); status != http.StatusConflict {
		t.Errorf("one too many: %d %s", status, body)
	}
	// With the app its address ends, and the next app can have it.
	m.Stop(first.ID)
	resp, err = http.Get(at + "/")
	if status, body := read(t, resp, err); status != http.StatusNotFound || !strings.Contains(body, "No app") {
		t.Errorf("after the stop: %d %s", status, body)
	}
	if status, _ := post("/api/apps/"+first.ID+"/pick", `{"tag":"p"}`); status != http.StatusNotFound {
		t.Errorf("a pick after the stop: %d", status)
	}
	if got := show(more); got != at {
		t.Errorf("the free address is %s, not %s", at, got)
	}

	cancel()
	if err := <-done; err != nil {
		t.Error(err)
	}
	for _, place := range places {
		if conn, err := net.DialTimeout("tcp", strings.TrimPrefix(place, "http://"), time.Second); err == nil {
			conn.Close()
			t.Errorf("%s is still open after the end", place)
		}
	}
}
