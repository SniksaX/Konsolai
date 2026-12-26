package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestPriceCachedRoundTrip: not set, 0 and a value survive parse, write, load,
// and the config that /config init --from-current writes.
func TestPriceCachedRoundTrip(t *testing.T) {
	free, cheap := 0.0, 0.07
	path := filepath.Join(t.TempDir(), "config.yaml")
	load := func(body string) Model {
		t.Helper()
		f, err := Parse([]byte(body), "test.yaml")
		if err != nil {
			t.Fatal(err)
		}
		c, err := f.Resolve("")
		if err != nil {
			t.Fatal(err)
		}
		return c.Models["api"]
	}
	// The steps share one file, so each value also replaces the one before.
	for _, want := range []*float64{&cheap, nil, &free, &cheap, nil} {
		same := func(where string, got *float64) {
			t.Helper()
			if (got == nil) != (want == nil) || got != nil && *got != *want {
				t.Fatalf("%s: price_cached %v, want %v", where, got, want)
			}
		}
		if err := UpsertModel(path, "api", Model{Endpoint: "https://api.example.invalid/v1", Model: "m", PriceIn: 1, PriceCached: want}, false); err != nil {
			t.Fatal(err)
		}
		if err := SetFileKey(path, "roles.main", "api", false); err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), "price_cached") != (want != nil) {
			t.Fatalf("written file:\n%s", raw)
		}
		same("load", load(string(raw)).PriceCached)

		c := Builtin()
		c.Models["api"] = Model{Endpoint: "https://api.example.invalid/v1", Model: "m", PriceCached: want}
		c.Roles.Main = "api"
		same("from current", load(renderCurrentYAML(c)).PriceCached)
		if strings.Contains(renderShow(c), "price_cached:") != (want != nil) {
			t.Fatalf("show:\n%s", renderShow(c))
		}
	}
}

func TestPriceCachedRefusesNoPrice(t *testing.T) {
	for _, bad := range []string{"-1", "cheap", "NaN", "Inf", "[1]"} {
		body := "defaults:\n  models:\n    api:\n      endpoint: https://api.example.invalid/v1\n      price_cached: " + bad + "\n  roles:\n    main: api\n"
		if _, err := Parse([]byte(body), "test.yaml"); err == nil || !strings.Contains(err.Error(), "price_cached") {
			t.Errorf("%s: err %v", bad, err)
		}
	}
	c := Builtin()
	negative := -0.1
	c.Models["default"] = Model{Endpoint: "http://localhost:8000/v1", PriceCached: &negative}
	if err := Validate(c); err == nil {
		t.Error("a negative price is valid")
	}
}

func TestModelFor(t *testing.T) {
	c := Builtin()
	c.Models = map[string]Model{
		"cheap": {Endpoint: "https://cheap.example.invalid/v1", Model: "shared", Notes: "cheap"},
		"dear":  {Endpoint: "https://dear.example.invalid/v1/", Model: "shared", Notes: "dear"},
		"home":  {Endpoint: "http://127.0.0.1:8000/v1", Notes: "home"},
	}
	c.Roles = Roles{Main: "dear"}
	for _, tc := range []struct{ id, endpoint, want string }{
		{"shared", "https://cheap.example.invalid/v1", "cheap"},
		{"shared", "https://dear.example.invalid/v1", "dear"},
		{"shared", "", "dear"},
		{"shared", "https://gone.example.invalid/v1", "dear"},
		{"offered", "http://127.0.0.1:8000/v1", "home"},
		{"offered", "", ""},
		{"home", "", ""},
	} {
		m, ok := c.ModelFor(tc.id, tc.endpoint)
		if m.Notes != tc.want || ok != (tc.want != "") {
			t.Errorf("%s at %q: %q %v, want %q", tc.id, tc.endpoint, m.Notes, ok, tc.want)
		}
	}
}
