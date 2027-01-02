package team

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

func pageCard(workers ...Member) Card {
	return Card{Title: "Weekly numbers", Goal: "Write the weekly numbers.", Lead: Member{Model: "test"}, Workers: workers, Limits: DefaultLimits}.Named()
}

// The names that people read are free text. The internal ones come from them and are
// unique, also when nothing of the text can stand in one.
func TestNamed(t *testing.T) {
	c := pageCard(Member{Title: "Shop API", Model: "test"}, Member{Title: "shop api!", Model: "test"}, Member{Title: "Lead", Model: "test"},
		Member{Title: "2nd reader of the very long list of names", Model: "test"}, Member{Title: "数据", Model: "test"}, Member{Title: "資料", Model: "test"})
	var got []string
	for _, w := range c.Workers {
		got = append(got, w.Name)
		if !simpleName.MatchString(w.Name) {
			t.Errorf("%q is no internal name", w.Name)
		}
	}
	if want := []string{"shop-api", "shop-api-2", "lead-2", "worker-2nd-reader-of-the-ve", "worker", "worker-2"}; c.Name != "weekly-numbers" || !slices.Equal(got, want) {
		t.Errorf("%s %q", c.Name, got)
	}
	if c.Workers[0].Shown() != "Shop API" || c.Shown() != "Weekly numbers" || (Member{Name: "api"}).Shown() != "api" {
		t.Error("the names for people")
	}
}

// A card of the page goes through the same check as a file, and both formats hold the
// same content.
func TestPageCard(t *testing.T) {
	servers := map[string]bool{"testdb": false, "mail": true}
	reader := Member{Title: "Reader", May: MayRead, Model: "test", MCP: []string{"testdb"}}
	web := Member{Title: "Web", May: MayWeb, Model: "test", MCP: []string{"mail"}}
	maker := Member{Title: "Maker", May: MayChange, Model: "test"}
	good := pageCard(reader, web, maker)
	if err := good.Check(Known{Servers: servers}); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(good)
	file, _ := yaml.Marshal(good)
	var back Card
	if err := json.Unmarshal(raw, &back); err != nil || !reflect.DeepEqual(back, good) {
		t.Errorf("JSON: %+v %v", back, err)
	}
	if back, err := ParseCard(file); err != nil || !reflect.DeepEqual(back, good) {
		t.Errorf("YAML: %+v %v", back, err)
	}
	old := strings.NewReplacer(`"may":"changes"`, `"may":"designs"`, "may: changes", "may: designs")
	if err := json.Unmarshal([]byte(old.Replace(string(raw))), &back); err != nil || !reflect.DeepEqual(back, good) {
		t.Errorf("the older word in JSON: %+v %v", back, err)
	}
	if back, err := ParseCard([]byte(old.Replace(string(file)))); err != nil || !reflect.DeepEqual(back, good) {
		t.Errorf("the older word in YAML: %+v %v", back, err)
	}
	with := func(edit func(c *Card)) Card {
		c := pageCard(reader, web, maker)
		edit(&c)
		return c.Named()
	}
	for want, c := range map[string]Card{
		"at most 40 characters": with(func(c *Card) { c.Title = strings.Repeat("a", 41) }),
		"one line":              with(func(c *Card) { c.Workers[0].Title = "a\nb" }),
		"may of Reader":         with(func(c *Card) { c.Workers[0].May = "all" }),
		"has may and tools":     with(func(c *Card) { c.Workers[0].Tools = []string{"read_file"} }),
		"people you don't know can write what mail shows": with(func(c *Card) { c.Workers[0].MCP = []string{"mail"} }),
		"testdb shows data of yours":                      with(func(c *Card) { c.Workers[1].MCP = []string{"testdb"} }),
		"not in the settings":                             with(func(c *Card) { c.Workers[0].MCP = []string{"gone"} }),
		"twice":                                           with(func(c *Card) { c.Workers[0].MCP = []string{"testdb", "testdb"} }),
		"the lead has the tools":                          with(func(c *Card) { c.Lead.MCP = []string{"testdb"} }),
	} {
		if err := c.Check(Known{Servers: servers}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
	if err := good.Check(Known{Servers: servers, NoFolder: true}); err == nil || !strings.Contains(err.Error(), "Maker changes files, and this team has no folder") {
		t.Errorf("without a folder: %v", err)
	}
	if err := pageCard(reader, web).Check(Known{Servers: servers, NoFolder: true}); err != nil {
		t.Errorf("without a folder: %v", err)
	}
}

// A server is access like a tool, so the lead cannot give one to somebody by itself.
func TestServerIsAccess(t *testing.T) {
	c := pageCard(Member{Title: "A", May: MayRead, Model: "test"}, Member{Title: "B", May: MayRead, Model: "test", MCP: []string{"testdb"}})
	next := pageCard(c.Workers...)
	next.Workers[0].MCP = []string{"testdb"}
	got := c.asks(next, func(string) string { return "" }, nil)
	if len(got) != 1 || !strings.Contains(got[0], "more access for a: server testdb") {
		t.Errorf("%q", got)
	}
}
