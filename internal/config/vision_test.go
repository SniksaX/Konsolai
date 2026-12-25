package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadsPictures(t *testing.T) {
	yes, no := true, false
	c := Config{Models: map[string]Model{
		"plain":          {Model: "m"},
		"deepseek-flash": {Model: "x"},
		"byid":           {Model: "DeepSeek-Flash"},
		"off":            {Model: "deepseek-flash", Vision: &no},
		"on":             {Model: "m", Vision: &yes},
	}}
	for name, want := range map[string]bool{"plain": false, "deepseek-flash": true, "byid": true, "off": false, "on": true, "unknown": false} {
		if got := c.ReadsPictures(name); got != want {
			t.Errorf("%s: %v", name, got)
		}
	}
	c.Roles.Main, c.Roles.Fast = "plain", "on"
	if got := c.PictureModel(); got != "on" {
		t.Errorf("picture model %q", got)
	}
}

func TestVisionKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	const body = "defaults:\n  models:\n    main:\n      endpoint: http://127.0.0.1:1/v1\n      model: m\n      vision: true\n  roles:\n    main: main\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	load := func() (Config, error) {
		f, err := Load(path)
		if err != nil {
			return Config{}, err
		}
		return f.Resolve("")
	}
	c, err := load()
	if err != nil || !c.ReadsPictures("main") {
		t.Fatalf("%v %+v", err, c.Models["main"])
	}
	m := c.Models["main"]
	for _, want := range []*bool{new(bool), nil} {
		m.Vision = want
		if err := UpsertModel(path, "main", m, false); err != nil {
			t.Fatal(err)
		}
		if c, err = load(); err != nil || (c.Models["main"].Vision == nil) != (want == nil) || c.ReadsPictures("main") {
			t.Fatalf("%v %+v", err, c.Models["main"])
		}
	}
}
