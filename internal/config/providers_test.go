package config

import (
	"net/url"
	"testing"
)

func TestProviderPresets(t *testing.T) {
	names := ProviderNames()
	if len(names) != 8 {
		t.Fatalf("providers %v", names)
	}
	seen := map[string]bool{}
	for _, name := range names {
		p, ok := Provider(name)
		if !ok || p.Endpoint == "" || p.APIKeyEnv == "" || p.Context <= 0 {
			t.Fatalf("%s: %+v", name, p)
		}
		u, err := url.Parse(p.Endpoint)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			t.Fatalf("%s endpoint %q", name, p.Endpoint)
		}
		if p.MaxTokensField != "max_tokens" && p.MaxTokensField != "max_completion_tokens" {
			t.Fatalf("%s field %q", name, p.MaxTokensField)
		}
		if seen[name] {
			t.Fatalf("duplicate %s", name)
		}
		seen[name] = true
	}
	if _, ok := Provider("nope"); ok {
		t.Fatal("unknown provider accepted")
	}

	var m Model
	p, _ := Provider("openai")
	ApplyProvider(&m, p)
	if m.Endpoint != p.Endpoint || m.APIKeyEnv != p.APIKeyEnv || m.Context != p.Context || m.MaxTokensField != "max_completion_tokens" || m.SendsTemperature() {
		t.Fatalf("applied %+v", m)
	}
}

// A model of a provider with a known price gets it, and a price of the user stays.
func TestFillPrices(t *testing.T) {
	m := Model{Endpoint: "https://api.deepseek.com/v1", Model: "deepseek-flash"}
	if !FillPrices(&m) || m.PriceIn != 0.30 || m.PriceOut != 1.20 || m.PriceCached == nil || *m.PriceCached != 0.006 {
		t.Errorf("%+v", m)
	}
	for _, other := range []Model{
		{Endpoint: "https://api.deepseek.com/v1", Model: "deepseek-flash", PriceIn: 1},
		{Endpoint: "https://api.deepseek.com/v1", Model: "another"},
		{Endpoint: "https://models.example/v1", Model: "deepseek-flash"},
	} {
		if was := other; FillPrices(&other) || other != was {
			t.Errorf("%+v became %+v", was, other)
		}
	}
}
