package web

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"unicode/utf8"
)

// Adversarial hardening tests for the R5 file browser. They try to get past the
// name/path/body limits, the sensitive-prefix refusal and the no-overwrite rule.
// A gap found here is fixed in internal/web/fs.go; the tests below pin the
// contract behaviour.
func TestFSHardeningBadHiddenFlag(t *testing.T) {
	home := r5Home(t)
	r5MustMkdir(t, filepath.Join(home, "dir"))
	site := r5Start(t, Options{})
	for _, raw := range []string{"hidden=2", "hidden=yes", "hidden=-1", "hidden=true", "hidden=01"} {
		resp, body := site.r5List(raw)
		r5WantError(t, resp.StatusCode, body, http.StatusBadRequest, "bad_request")
	}
	// The documented values keep working.
	site.r5ListOK("hidden=0")
	site.r5ListOK("hidden=1")
}

func TestFSHardeningMkdirBodySizeCap(t *testing.T) {
	home := r5Home(t)
	parent := r5MustMkdir(t, filepath.Join(home, "parent"))
	site := r5Start(t, Options{})

	// More than the 1 MiB body cap: the middleware never lets the oversized
	// body reach the handler, and the answer is a client error, never a 500.
	huge := strings.Repeat("x", 2<<20)
	body, err := json.Marshal(map[string]any{"path": parent, "name": huge})
	if err != nil {
		t.Fatal(err)
	}
	resp, raw := site.r5Do(http.MethodPost, "/api/fs/mkdir", body, true)
	if resp.StatusCode != http.StatusBadRequest && resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversize mkdir body: %d %s, want 400/413", resp.StatusCode, raw)
	}
	entries, err := os.ReadDir(parent)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("oversize mkdir created %d entries", len(entries))
	}

	// A long-but-legal request that is still under the cap is answered by the
	// handler (the 64-rune name limit), not by a 500.
	legal, err := json.Marshal(map[string]any{"path": parent, "name": strings.Repeat("x", 200)})
	if err != nil {
		t.Fatal(err)
	}
	resp, raw = site.r5Do(http.MethodPost, "/api/fs/mkdir", legal, true)
	r5WantError(t, resp.StatusCode, raw, http.StatusBadRequest, "bad_request")
}

func TestFSHardeningMkdirNames(t *testing.T) {
	home := r5Home(t)
	parent := r5MustMkdir(t, filepath.Join(home, "parent"))
	site := r5Start(t, Options{})

	for _, tc := range []struct {
		name string
		want int
	}{
		{name: "", want: http.StatusBadRequest},
		{name: "   ", want: http.StatusBadRequest},
		{name: ".", want: http.StatusBadRequest},
		{name: "..", want: http.StatusBadRequest},
		{name: "../escape", want: http.StatusBadRequest},
		{name: "a/b", want: http.StatusBadRequest},
		{name: `a\b`, want: http.StatusBadRequest},
		{name: "a\x00b", want: http.StatusBadRequest},
		{name: "a\nb", want: http.StatusBadRequest},
		{name: "a\x7fb", want: http.StatusBadRequest},
		{name: strings.Repeat("é", 65), want: http.StatusBadRequest},
		// "..." is a legal plain segment (only "." and ".." are reserved by the
		// contract); it can never traverse and is hidden from default listings.
		{name: "...", want: http.StatusCreated},
		{name: "..a", want: http.StatusCreated},
		{name: "a..", want: http.StatusCreated},
	} {
		resp, raw := site.r5Mkdir(parent, tc.name, true)
		if resp.StatusCode != tc.want {
			t.Fatalf("mkdir name %q: %d %s, want %d", tc.name, resp.StatusCode, raw, tc.want)
		}
	}
	// The rune limit is 64, but a filesystem name is byte-limited too: 64
	// four-byte runes (256 bytes) is a client error, never a 500.
	resp, raw := site.r5Mkdir(parent, strings.Repeat("😀", 64), true)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("byte-long mkdir name: %d %s, want 400", resp.StatusCode, raw)
	}
	// A symlink loop is an invalid path, not a crash.
	if err := os.Symlink(filepath.Join(home, "loop-b"), filepath.Join(home, "loop-a")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(home, "loop-a"), filepath.Join(home, "loop-b")); err != nil {
		t.Fatal(err)
	}
	resp, raw = site.r5List("path=" + pathQuery(filepath.Join(home, "loop-a")))
	r5WantError(t, resp.StatusCode, raw, http.StatusBadRequest, "bad_request")

	// The default listing hides the dot-prefixed directories it created.
	body := site.r5ListOK("path=" + pathQuery(parent))
	for _, entry := range body.Entries {
		if strings.HasPrefix(entry.Name, ".") {
			t.Fatalf("default listing leaked hidden entry %q", entry.Name)
		}
	}
	hidden := site.r5ListOK("path=" + pathQuery(parent) + "&hidden=1")
	found := false
	for _, entry := range hidden.Entries {
		if entry.Name == "..." {
			found = true
		}
	}
	if !found {
		t.Fatalf("hidden listing %+v misses the ... directory", hidden.Entries)
	}
}

func TestFSHardeningMkdirNULPath(t *testing.T) {
	home := r5Home(t)
	parent := r5MustMkdir(t, filepath.Join(home, "parent"))
	site := r5Start(t, Options{})
	for _, path := range []string{parent + "\x00", parent + "/sub\x00dir"} {
		resp, raw := site.r5Mkdir(path, "child", true)
		if resp.StatusCode != http.StatusBadRequest && resp.StatusCode != http.StatusForbidden {
			t.Fatalf("NUL path: %d %s, want 400/403", resp.StatusCode, raw)
		}
	}
	entries, err := os.ReadDir(parent)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("NUL-path mkdir created entries: %v", entries)
	}
}

func TestFSHardeningDeepTree(t *testing.T) {
	home := r5Home(t)
	deep := filepath.Join(home, "deep")
	parts := []string{"d0"}
	for i := 1; i < 120; i++ {
		parts = append(parts, "d1")
	}
	deep = filepath.Join(append([]string{deep}, parts...)...)
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatalf("create deep tree: %v", err)
	}
	site := r5Start(t, Options{})
	// The deepest directory lists fine, and the path is reported resolved.
	body := site.r5ListOK("path=" + pathQuery(deep))
	if body.Path != deep {
		t.Fatalf("deep listing path %q, want %q", body.Path, deep)
	}
	// The top of the chain is reachable through the default home listing.
	homeListing := site.r5ListOK("")
	found := false
	for _, entry := range homeListing.Entries {
		if entry.Name == "deep" {
			found = true
		}
	}
	if !found {
		t.Fatalf("home listing %+v misses deep", homeListing.Entries)
	}
	if !utf8.ValidString(body.Path) {
		t.Fatalf("deep path is not valid UTF-8")
	}
}

func TestFSHardeningUnicodeNamesAreNotNormalized(t *testing.T) {
	home := r5Home(t)
	parent := r5MustMkdir(t, filepath.Join(home, "unicode"))
	site := r5Start(t, Options{})
	nfd := "e\u0301" // e + combining acute
	nfc := "\u00e9"  // precomposed é
	if nfd == nfc {
		t.Fatal("test bug: NFC and NFD must differ")
	}
	if err := os.Mkdir(filepath.Join(parent, nfd), 0o755); err != nil {
		t.Fatal(err)
	}
	body := site.r5ListOK("path=" + pathQuery(parent))
	if len(body.Entries) != 1 || body.Entries[0].Name != nfd {
		t.Fatalf("NFD listing %+v, want the exact stored name", body.Entries)
	}
	// The filesystem is byte-exact: asking for the NFC spelling is not the same
	// directory and is refused as invalid (no normalization is applied).
	resp, raw := site.r5List("path=" + pathQuery(filepath.Join(parent, nfc)))
	r5WantError(t, resp.StatusCode, raw, http.StatusBadRequest, "bad_request")
	// Creating the NFC name succeeds and is a distinct directory.
	resp, raw = site.r5Mkdir(parent, nfc, true)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("NFC mkdir: %d %s", resp.StatusCode, raw)
	}
	if body := site.r5ListOK("path=" + pathQuery(parent)); len(body.Entries) != 2 {
		t.Fatalf("distinct NFC/NFD listing %+v", body.Entries)
	}
}

func TestFSHardeningSymlinkedSensitiveTargets(t *testing.T) {
	home := r5Home(t)
	ssh := r5MustMkdir(t, filepath.Join(home, ".ssh"))
	r5MustMkdir(t, filepath.Join(ssh, "inside"))
	denied := r5MustMkdir(t, filepath.Join(home, "denied-zone"))
	r5MustMkdir(t, filepath.Join(denied, "inside"))
	cfgDir := filepath.Join(home, ".config", "konsolai")
	if err := os.MkdirAll(cfgDir, 0o700); err != nil {
		t.Fatal(err)
	}
	cfg := "defaults:\n  safety:\n    extra_read_deny:\n      - " + denied + "\n"
	if err := os.WriteFile(filepath.Join(cfgDir, "config.yaml"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(ssh, filepath.Join(home, "link-ssh")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(denied, filepath.Join(home, "link-denied")); err != nil {
		t.Fatal(err)
	}
	site := r5Start(t, Options{})

	for _, link := range []string{filepath.Join(home, "link-ssh"), filepath.Join(home, "link-denied")} {
		resp, raw := site.r5List("path=" + pathQuery(link))
		r5WantError(t, resp.StatusCode, raw, http.StatusForbidden, "forbidden")
		resp, raw = site.r5Mkdir(link, "child", true)
		r5WantError(t, resp.StatusCode, raw, http.StatusForbidden, "forbidden")
		// Entering the sensitive target through the resolved child path is
		// refused too.
		resp, raw = site.r5List("path=" + pathQuery(filepath.Join(link, "inside")))
		r5WantError(t, resp.StatusCode, raw, http.StatusForbidden, "forbidden")
	}
	if _, err := os.Stat(filepath.Join(ssh, "child")); !os.IsNotExist(err) {
		t.Fatalf("mkdir through the sensitive symlink created a directory")
	}
	if _, err := os.Stat(filepath.Join(denied, "child")); !os.IsNotExist(err) {
		t.Fatalf("mkdir through the denied symlink created a directory")
	}
}

func TestFSHardeningMkdirRace(t *testing.T) {
	home := r5Home(t)
	parent := r5MustMkdir(t, filepath.Join(home, "race"))
	site := r5Start(t, Options{})
	body, err := json.Marshal(map[string]any{"path": parent, "name": "contended"})
	if err != nil {
		t.Fatal(err)
	}
	origin := "http://" + strings.TrimPrefix(site.base, "http://")

	type result struct {
		status int
		err    error
	}
	const racers = 2
	results := make(chan result, racers)
	start := make(chan struct{})
	for i := 0; i < racers; i++ {
		go func() {
			<-start
			req, err := http.NewRequest(http.MethodPost, site.base+"/api/fs/mkdir", strings.NewReader(string(body)))
			if err != nil {
				results <- result{err: err}
				return
			}
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Origin", origin)
			resp, err := site.browser.Do(req)
			if err != nil {
				results <- result{err: err}
				return
			}
			resp.Body.Close()
			results <- result{status: resp.StatusCode}
		}()
	}
	close(start)
	statuses := make([]int, 0, racers)
	for i := 0; i < racers; i++ {
		got := <-results
		if got.err != nil {
			t.Fatalf("race request: %v", got.err)
		}
		statuses = append(statuses, got.status)
	}
	sort.Ints(statuses)
	want := []int{http.StatusCreated, http.StatusConflict}
	if len(statuses) != len(want) || statuses[0] != want[0] || statuses[1] != want[1] {
		t.Fatalf("race statuses %v, want one 201 and one 409", statuses)
	}
	entries, err := os.ReadDir(parent)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "contended" || !entries[0].IsDir() {
		t.Fatalf("race directory state %v", entries)
	}
}

// pathQuery URL-escapes one absolute path for a "path=" query value.
func pathQuery(path string) string {
	return url.QueryEscape(path)
}
