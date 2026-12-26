package commands

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/config"
)

func agentsEnv(t *testing.T) (*Env, string, func() string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	body := "defaults:\n  models:\n    main:\n      endpoint: https://203.0.113.5/v1\n      model: m\n  roles:\n    main: main\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	env, _, errb := testEnv(t)
	env.ConfigPath = path
	env.Profile.Models = map[string]config.Model{
		"main":  {Endpoint: "https://203.0.113.5/v1", Model: "m"},
		"other": {Endpoint: "https://198.51.100.7/v1", Model: "o"},
		"lan":   {Endpoint: "http://10.0.0.5:8000/v1"},
	}
	env.Profile.Roles.Main = "main"
	return env, path, errb.String
}

func TestSetModelAddStoresMaxConcurrent(t *testing.T) {
	env, path, errs := agentsEnv(t)
	if code := runSet(context.Background(), env, []string{"model", "add", "box", "http://127.0.0.1:8000/v1"}); code != 0 {
		t.Fatalf("add local: code %d, err %q", code, errs())
	}
	if code := runSet(context.Background(), env, []string{"model", "add", "cloud", "https://203.0.113.9/v1", "c1"}); code != 0 {
		t.Fatalf("add public: code %d, err %q", code, errs())
	}
	if got := env.Profile.Models["box"].MaxConcurrent; got != 3 {
		t.Fatalf("local max_concurrent %d, want 3", got)
	}
	if got := env.Profile.Models["cloud"].MaxConcurrent; got != 20 {
		t.Fatalf("public max_concurrent %d, want 20", got)
	}
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(saved), "max_concurrent: \"3\"") && !strings.Contains(string(saved), "max_concurrent: 3") {
		t.Fatalf("max_concurrent not written:\n%s", saved)
	}
	if code := runSet(context.Background(), env, []string{"model", "concurrency", "box", "5"}); code != 0 {
		t.Fatalf("concurrency: code %d, err %q", code, errs())
	}
	if got := env.Profile.MaxConcurrentFor("box"); got != 5 {
		t.Fatalf("max_concurrent after /set %d", got)
	}
	if code := runSet(context.Background(), env, []string{"model", "concurrency", "box", "0"}); code != 2 {
		t.Fatalf("zero accepted: code %d", code)
	}
	if code := runSet(context.Background(), env, []string{"model", "concurrency", "nope", "2"}); code != 2 {
		t.Fatalf("unknown model accepted: code %d", code)
	}
}

func TestSetAgentsKeysValidate(t *testing.T) {
	env, _, errs := agentsEnv(t)
	if code := runSet(context.Background(), env, []string{"agents.enabled", "true", "--session"}); code != 0 {
		t.Fatalf("enable: code %d, err %q", code, errs())
	}
	if env.Profile.AgentsMode() != config.AgentsOn {
		t.Fatal("agents.enabled not applied")
	}
	if code := runSet(context.Background(), env, []string{"agents.depth", "2", "--session"}); code == 0 {
		t.Fatal("agents.depth 2 accepted")
	}
	if env.Profile.AgentsDepth() != 1 {
		t.Fatalf("depth changed to %d", env.Profile.AgentsDepth())
	}
	if code := runSet(context.Background(), env, []string{"agents.model", "other", "--session"}); code == 0 {
		t.Fatal("a scout model on another public host was accepted")
	}
	if !strings.Contains(errs(), "198.51.100.7") {
		t.Fatalf("host rule error %q", errs())
	}
	if code := runSet(context.Background(), env, []string{"agents.model", "lan", "--session"}); code != 0 {
		t.Fatalf("private host refused: code %d, err %q", code, errs())
	}
	if env.Profile.AgentsModel() != "lan" {
		t.Fatalf("agents.model = %q", env.Profile.AgentsModel())
	}
}

// TestSetModelPrices: "off" unsets the price of cached tokens, 0 makes them free.
func TestSetModelPrices(t *testing.T) {
	env, path, errs := agentsEnv(t)
	saved := func() config.Model {
		t.Helper()
		f, err := config.Load(path)
		if err != nil {
			t.Fatal(err)
		}
		c, err := f.Resolve("")
		if err != nil {
			t.Fatal(err)
		}
		return c.Models["main"]
	}
	set := func(want int, args ...string) {
		t.Helper()
		if code := runSet(context.Background(), env, append([]string{"model"}, args...)); code != want {
			t.Fatalf("%v: code %d, err %q", args, code, errs())
		}
	}
	set(0, "price_in", "main", "1.5")
	set(0, "price_out", "main", "6")
	set(0, "price_cached", "main", "0.15")
	if m := saved(); m.PriceIn != 1.5 || m.PriceOut != 6 || m.PriceCached == nil || *m.PriceCached != 0.15 {
		t.Fatalf("saved %+v", m)
	}
	set(0, "price_cached", "main", "0")
	if m := saved(); m.PriceCached == nil || *m.PriceCached != 0 {
		t.Fatalf("free %+v", m)
	}
	set(0, "price_cached", "main", "off")
	if m := saved(); m.PriceCached != nil || env.Profile.Models["main"].PriceCached != nil {
		t.Fatalf("unset %+v", m)
	}
	set(2, "price_cached", "main", "-1")
	set(2, "price_cached", "main", "NaN")
	set(2, "price_in", "main", "off")
	set(2, "price_in", "nope", "1")
	set(2, "price_in", "main")
}

func TestSetModelDayLimit(t *testing.T) {
	env, path, errs := agentsEnv(t)
	m := env.Profile.Models["main"]
	m.Endpoint, m.PriceIn, m.PriceOut = "https://203.0.113.9/v1", 0, 0
	env.Profile.Models["main"] = m
	for _, step := range []struct {
		key, value string
		code       int
		want       float64
	}{
		{"day_limit", "2", 2, 0}, // no price yet
		{"price_out", "6", 0, 0}, {"day_limit", "2.5", 0, 2.5}, {"day_limit", "-1", 2, 2.5}, {"day_limit", "much", 2, 2.5},
		{"price_out", "0", 2, 2.5}, // the limit counts with it
		{"day_limit", "off", 0, 0}, {"price_out", "0", 0, 0},
	} {
		if code := runSet(context.Background(), env, []string{"model", step.key, "main", step.value}); code != step.code {
			t.Fatalf("%s %s: code %d, err %q", step.key, step.value, code, errs())
		}
		if got := env.Profile.Models["main"].DayLimit; got != step.want {
			t.Errorf("%s %s: limit %v, want %v", step.key, step.value, got, step.want)
		}
	}
	runSet(context.Background(), env, []string{"model", "price_in", "main", "1"})
	runSet(context.Background(), env, []string{"model", "day_limit", "main", "2.5"})
	f, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if c, err := f.Resolve(""); err != nil || c.Models["main"].DayLimit != 2.5 {
		t.Errorf("saved %+v %v", c.Models["main"], err)
	}
	if code := runSet(context.Background(), env, []string{"model", "day_limit", "main"}); code != 2 {
		t.Errorf("without a value: code %d", code)
	}
}

func TestSetModelVision(t *testing.T) {
	env, path, errs := agentsEnv(t)
	for _, step := range []struct {
		value string
		code  int
		want  string
	}{{"on", 0, `vision: "true"`}, {"off", 0, `vision: "false"`}, {"maybe", 2, `vision: "false"`}, {"default", 0, ""}} {
		if code := runSet(context.Background(), env, []string{"model", "vision", "main", step.value}); code != step.code {
			t.Fatalf("%s: code %d, err %q", step.value, code, errs())
		}
		raw, err := os.ReadFile(path)
		if err != nil || !strings.Contains(string(raw), step.want) || step.want == "" && strings.Contains(string(raw), "vision") {
			t.Fatalf("%s: %v\n%s", step.value, err, raw)
		}
	}
	if code := runSet(context.Background(), env, []string{"model", "vision", "nope", "on"}); code != 2 {
		t.Fatalf("unknown model: code %d", code)
	}
}

func TestSetModelContext(t *testing.T) {
	env, path, errs := agentsEnv(t)
	for _, step := range []struct {
		value string
		code  int
		want  int
	}{{"128000", 0, 128000}, {"64,000", 0, 64000}, {"100", 2, 64000}, {"-1", 2, 64000}, {"big", 2, 64000}, {"default", 0, 0}} {
		if code := runSet(context.Background(), env, []string{"model", "context", "main", step.value}); code != step.code {
			t.Fatalf("%s: code %d, err %q", step.value, code, errs())
		}
		f, err := config.Load(path)
		if err != nil {
			t.Fatal(err)
		}
		c, err := f.Resolve("")
		if err != nil {
			t.Fatal(err)
		}
		if got := c.Models["main"].Context; got != step.want || env.Profile.Models["main"].Context != step.want {
			t.Fatalf("%s: saved %d, now %d", step.value, got, env.Profile.Models["main"].Context)
		}
	}
	for _, args := range [][]string{{"model", "context", "nope", "8192"}, {"model", "context", "main"}} {
		if code := runSet(context.Background(), env, args); code != 2 {
			t.Fatalf("%v: code %d", args, code)
		}
	}
}
