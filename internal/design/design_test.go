package design

import (
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStartTags(t *testing.T) {
	page := `<!doctype html><!-- <p>no</p> --><head><style>a > b{}</style></head>
<p>1</p><p title="a > b">2</p><P>3</P><p>4</p><script>"<i>"</script><br/> a < b <b`
	var got []string
	for _, x := range startTags([]byte(page)) {
		got = append(got, x.text)
		if page[x.at:x.at+len(x.text)] != x.text {
			t.Errorf("%q is not at %d", x.text, x.at)
		}
	}
	if want := `<head>|<style>|<p>|<p title="a > b">|<P>|<p>|<script>|<br/>`; strings.Join(got, "|") != want {
		t.Errorf("got %s", strings.Join(got, "|"))
	}
	if list := startTags([]byte("<p><p>")); list[1].nth != 1 {
		t.Errorf("the second of the same tags has number %d", list[1].nth)
	}
}

func TestMarkTags(t *testing.T) {
	page := `<!doctype html><html lang="en"><head><title>x</title></head><body><br/></body></html>`
	got := string(markTags([]byte(page), startTags([]byte(page)), "<S>"))
	want := `<!doctype html><html data-konsolai-tag="0" lang="en"><head data-konsolai-tag="1"><S><title data-konsolai-tag="2">x</title></head><body data-konsolai-tag="3"><br data-konsolai-tag="4"/></body></html>`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if got := string(markTags([]byte("text"), nil, "<S>")); got != "<S>text" {
		t.Errorf("a page without tags: %s", got)
	}
}

func TestSourceMap(t *testing.T) {
	// Line 2 of the script, column 1 is a.ts 3:1, and column 5 is a.ts 3:9.
	m := []byte(`{"version":3,"sources":["a.ts"],"mappings":";AAEA,IAAQ"}`)
	for _, c := range []struct{ column, want int }{{1, 1}, {4, 1}, {5, 9}, {99, 9}} {
		p, err := original(m, 2, c.column)
		if err != nil || p != (position{"a.ts", 3, c.want}) {
			t.Errorf("column %d: %+v, %v", c.column, p, err)
		}
	}
	for name, bad := range map[string]string{"line": string(m), "text": "no", "version": `{"version":2}`, "digits": `{"version":3,"sources":["a"],"mappings":"!"}`} {
		if _, err := original([]byte(bad), 1, 1); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if got := mapURL([]byte("a\n//# sourceMappingURL=one\nb\n//# sourceMappingURL=two\n")); got != "two" {
		t.Errorf("mapURL: %q", got)
	}
}

// project is an app with files, and a View of it.
func project(t *testing.T, page string, app http.HandlerFunc) (*View, string) {
	t.Helper()
	root := t.TempDir()
	for name, text := range map[string]string{
		"index.html": "<html>\n<p>one</p>\n<p>two</p>\n</html>", "app.js": "one\n  two\n", "src/a.ts": "a\nb\nc\n",
		"node_modules/lib/a.js": "x", ".env": "x"} {
		file := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	server := httptest.NewServer(app)
	t.Cleanup(server.Close)
	v, err := Open(Options{App: server.URL, Root: root, Folder: ".", Page: page, Cookie: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(v.Close)
	return v, v.root
}

func get(t *testing.T, address string, header http.Header) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, address, nil)
	if err != nil {
		t.Fatal(err)
	}
	if header != nil {
		req.Header = header
	}
	if host := header.Get("Host"); host != "" {
		req.Host = host
	}
	resp, err := (&http.Transport{}).RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp, string(b)
}

func TestViewKeepsTheCookieAway(t *testing.T) {
	for page, name := range map[string]string{"http://127.0.0.1:1": "http://localhost:", "http://localhost:1": "http://127.0.0.1:"} {
		var seen http.Header
		v, _ := project(t, page, func(w http.ResponseWriter, r *http.Request) {
			seen = r.Header.Clone()
			w.Header().Add("Set-Cookie", "secret=stolen; Path=/")
			w.Header().Add("Set-Cookie", "mine=1; Path=/")
			w.Header().Set("Location", "http://"+r.Host+"/next")
			w.WriteHeader(http.StatusFound)
		})
		if !strings.HasPrefix(v.Origin(), name) {
			t.Errorf("a page at %s has the app at %s", page, v.Origin())
		}
		resp, _ := get(t, v.Origin()+"/", http.Header{"Cookie": {"a=1; secret=key; b=2"}, "Origin": {v.Origin()}, "Referer": {page + "/?token=key"}})
		if got := seen.Get("Cookie"); got != "a=1; b=2" {
			t.Errorf("the app got the cookies %q", got)
		}
		if seen.Get("Referer") != "" || seen.Get("Origin") != v.app.String() {
			t.Errorf("the app got the referrer %q and the origin %q", seen.Get("Referer"), seen.Get("Origin"))
		}
		if got := resp.Header.Values("Set-Cookie"); len(got) != 1 || got[0] != "mine=1; Path=/" {
			t.Errorf("the browser gets the cookies %q", got)
		}
		if got := resp.Header.Get("Location"); got != v.Origin()+"/next" {
			t.Errorf("the redirect goes to %q", got)
		}
		if resp, _ := get(t, v.Origin()+"/", http.Header{"Host": {"evil.example"}}); resp.StatusCode != http.StatusForbidden {
			t.Errorf("another host name: %d", resp.StatusCode)
		}
	}
}

func TestViewPreparesThePage(t *testing.T) {
	v, _ := project(t, "http://127.0.0.1:1", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'")
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<p>one</p>"))
	})
	resp, body := get(t, v.Origin()+"/", nil)
	if want := `<script src="/__konsolai/pick.js"></script><p data-konsolai-tag="0">one</p>`; body != want {
		t.Errorf("the page is %s", body)
	}
	if got, want := resp.Header.Get("Content-Security-Policy"), "default-src 'self'; script-src 'self' "+v.Origin()+pickPath; got != want || resp.Header.Get("X-Frame-Options") != "" {
		t.Errorf("the policy is %q", got)
	}
	if _, script := get(t, v.Origin()+pickPath, nil); !strings.Contains(script, `const PAGE = "http://127.0.0.1:1"`) {
		t.Error("the script does not know the page")
	}
}

func TestPolicy(t *testing.T) {
	v := &View{host: "localhost", port: 1}
	pick := " http://localhost:1" + pickPath
	for in, want := range map[string]string{
		"script-src 'none'; img-src *":          "script-src" + pick + "; img-src *",
		"default-src 'none'":                    "default-src 'none'; script-src" + pick,
		"default-src 'self'; script-src a.test": "default-src 'self'; script-src a.test" + pick,
		"frame-ancestors 'none'":                "",
	} {
		if got := v.policy(in); got != want {
			t.Errorf("%s: %s", in, got)
		}
	}
}

func TestFind(t *testing.T) {
	inline := "x\n//# sourceMappingURL=data:application/json;base64," + base64.StdEncoding.EncodeToString([]byte(`{"version":3,"sources":["a.ts"],"mappings":"AAEA"}`))
	v, root := project(t, "http://127.0.0.1:1", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte("<html>\n<p>one</p>\n<p>two</p>\n</html>"))
		case "/app.js":
			_, _ = w.Write([]byte("one\n  two\n"))
		case "/src/a.ts":
			_, _ = w.Write([]byte(inline))
		case "/src/b.ts": // not the file, and it does not say so
			_, _ = w.Write([]byte("built"))
		default:
			http.NotFound(w, r)
		}
	})
	get(t, v.Origin()+"/", nil)
	outside := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(outside, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	number := func(n int) *int { return &n }
	for name, c := range map[string]struct {
		clue Clue
		want string
	}{
		"tag":                {Clue{URL: v.Origin() + "/", Tag: number(2)}, "index.html:3 <p>two</p>"},
		"script":             {Clue{URL: v.Origin() + "/app.js", Line: 2, Column: 3}, "app.js:2 two"},
		"source map":         {Clue{URL: v.Origin() + "/src/a.ts?t=1", Line: 1, Column: 1}, "src/a.ts:3 c"},
		"file":               {Clue{File: filepath.Join(root, "app.js"), Line: 1}, "app.js:1 one"},
		"unknown tag":        {Clue{URL: v.Origin() + "/", Tag: number(99)}, ""},
		"negative tag":       {Clue{URL: v.Origin() + "/", Tag: number(-1)}, ""},
		"built script":       {Clue{URL: v.Origin() + "/src/b.ts", Line: 1, Column: 1}, ""},
		"other address":      {Clue{URL: "http://127.0.0.1:1/app.js", Line: 1, Column: 1}, ""},
		"outside":            {Clue{File: outside, Line: 1}, ""},
		"dots":               {Clue{File: root + "/../../etc/passwd", Line: 1}, ""},
		"link to outside":    {Clue{File: filepath.Join(root, "link"), Line: 1}, ""},
		"files of Vite":      {Clue{URL: v.Origin() + "/@fs" + outside, Line: 1, Column: 1}, ""},
		"installed package":  {Clue{File: filepath.Join(root, "node_modules/lib/a.js"), Line: 1}, ""},
		"hidden file":        {Clue{File: filepath.Join(root, ".env"), Line: 1}, ""},
		"relative path":      {Clue{File: "app.js", Line: 1}, ""},
		"line after the end": {Clue{File: filepath.Join(root, "app.js"), Line: 9}, ""},
	} {
		p, err := v.Find(t.Context(), Pick{Clues: []Clue{c.clue}})
		if c.want == "" {
			if !errors.Is(err, ErrNoPlace) {
				t.Errorf("%s: %+v, %v", name, p, err)
			}
			continue
		}
		if got := p.File + ":" + string(rune('0'+p.Line)) + " " + p.Code; err != nil || got != c.want {
			t.Errorf("%s: %s, %v", name, got, err)
		}
	}
}
