package config

import "testing"

func TestProviderWindowByAddress(t *testing.T) {
	for endpoint, want := range map[string]int{
		"https://api.deepseek.com/v1":             128000,
		"https://api.deepseek.com":                128000,
		"https://API.DeepSeek.com:443/":           128000,
		"https://api.anthropic.com/v1":            200000,
		"https://example.com/v1":                  0,
		"https://api.deepseek.com.example.com/v1": 0,
		"http://localhost:8080/v1":                0,
		"":                                        0,
		"://":                                     0,
	} {
		if got := (Model{Endpoint: endpoint}).ProviderWindow(); got != want {
			t.Errorf("%q: %d, want %d", endpoint, got, want)
		}
	}
}
