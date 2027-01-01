package config

import (
	"net/url"
	"strings"
)

// ProviderPreset is the endpoint and request quirks for one API-key provider.
// The endpoints come from each provider's OpenAI-compatible docs and are not
// exercised against the live services here.
type ProviderPreset struct {
	Name            string
	Endpoint        string
	APIKeyEnv       string
	Context         int
	MaxTokensField  string
	SendTemperature bool
	Note            string
	// ToolChoiceMode is the provider's forced-tool mode; empty keeps named.
	ToolChoiceMode string
	// ThinkingOff is how a request says that the model must not think:
	// "thinking" is thinking.type disabled, "reasoning" is reasoning.enabled
	// false, "effort" is reasoning_effort none. Empty: there is no known way.
	ThinkingOff string
	// Thinks marks a provider whose models think unless told not to.
	Thinks bool
	// Prices are those of its models that are known, by the id of the model.
	Prices map[string]ModelPrice
}

// ModelPrice is what a model costs, in USD per million tokens. Of a provider whose price
// changes with the hour it is the highest one, so a money limit never counts too little.
type ModelPrice struct{ In, Out, Cached float64 }

var providerPresets = []ProviderPreset{
	{Name: "openai", ThinkingOff: "effort", Endpoint: "https://api.openai.com/v1", APIKeyEnv: "OPENAI_API_KEY", Context: 128000, MaxTokensField: "max_completion_tokens", SendTemperature: false},
	{Name: "openrouter", ThinkingOff: "reasoning", Endpoint: "https://openrouter.ai/api/v1", APIKeyEnv: "OPENROUTER_API_KEY", Context: 128000, MaxTokensField: "max_tokens", SendTemperature: true},
	{Name: "groq", ThinkingOff: "effort", Endpoint: "https://api.groq.com/openai/v1", APIKeyEnv: "GROQ_API_KEY", Context: 131072, MaxTokensField: "max_tokens", SendTemperature: true},
	{Name: "together", ThinkingOff: "reasoning", Endpoint: "https://api.together.xyz/v1", APIKeyEnv: "TOGETHER_API_KEY", Context: 131072, MaxTokensField: "max_tokens", SendTemperature: true},
	{Name: "mistral", ThinkingOff: "effort", Endpoint: "https://api.mistral.ai/v1", APIKeyEnv: "MISTRAL_API_KEY", Context: 128000, MaxTokensField: "max_tokens", SendTemperature: true},
	{Name: "deepseek", Endpoint: "https://api.deepseek.com/v1", APIKeyEnv: "DEEPSEEK_API_KEY", Context: 400000, MaxTokensField: "max_tokens", SendTemperature: false, Note: "the reasoner may reject temperature", ToolChoiceMode: "auto", ThinkingOff: "thinking", Thinks: true,
		Prices: map[string]ModelPrice{"deepseek-flash": {In: 0.30, Out: 1.20, Cached: 0.006}}},
	{Name: "gemini", ThinkingOff: "effort", Endpoint: "https://generativelanguage.googleapis.com/v1beta/openai", APIKeyEnv: "GEMINI_API_KEY", Context: 1048576, MaxTokensField: "max_tokens", SendTemperature: true},
	{Name: "anthropic", Endpoint: "https://api.anthropic.com/v1", APIKeyEnv: "ANTHROPIC_API_KEY", Context: 200000, MaxTokensField: "max_tokens", SendTemperature: true, Note: "OpenAI-compatible endpoint; auth header not verified"},
}

// ProviderNames lists the presets in table order.
func ProviderNames() []string {
	out := make([]string, 0, len(providerPresets))
	for _, p := range providerPresets {
		out = append(out, p.Name)
	}
	return out
}

// Provider looks up one provider by name.
func Provider(name string) (ProviderPreset, bool) {
	name = strings.ToLower(strings.TrimSpace(name))
	for _, p := range providerPresets {
		if p.Name == name {
			return p, true
		}
	}
	return ProviderPreset{}, false
}

// MinContext is the smallest context window that can be set: with less, no work
// fits next to an answer.
const MinContext = 4096

// ValidContext reports a window that can be set. 0 leaves it to the server.
func ValidContext(n int) bool { return n == 0 || n >= MinContext }

// ProviderAt looks up the provider that an endpoint belongs to by its host.
func ProviderAt(endpoint string) (ProviderPreset, bool) {
	host := func(raw string) string {
		u, err := url.Parse(strings.TrimSpace(raw))
		if err != nil {
			return ""
		}
		return strings.ToLower(u.Hostname())
	}
	at := host(endpoint)
	for _, p := range providerPresets {
		if at != "" && host(p.Endpoint) == at {
			return p, true
		}
	}
	return ProviderPreset{}, false
}

// ProviderWindow is the context window of the provider that serves this model,
// or 0 when the provider is unknown.
func (m Model) ProviderWindow() int {
	p, _ := ProviderAt(m.Endpoint)
	return p.Context
}

// FillPrices gives a model without any price the known one of its provider. It reports
// whether it did. A price of the user is never changed.
func FillPrices(m *Model) bool {
	p, _ := ProviderAt(m.Endpoint)
	price, known := p.Prices[m.Model]
	if !known || m.PriceIn != 0 || m.PriceOut != 0 || m.PriceCached != nil {
		return false
	}
	m.PriceIn, m.PriceOut, m.PriceCached = price.In, price.Out, &price.Cached
	return true
}

// ApplyProvider folds a preset into a model entry.
func ApplyProvider(m *Model, p ProviderPreset) {
	if m == nil {
		return
	}
	m.Endpoint = p.Endpoint
	m.APIKeyEnv = p.APIKeyEnv
	m.Context = p.Context
	m.MaxTokensField = p.MaxTokensField
	send := p.SendTemperature
	m.SendTemperature = &send
	m.ToolChoiceMode = p.ToolChoiceMode
}
