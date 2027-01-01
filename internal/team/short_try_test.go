package team

import "testing"

func TestShorten(t *testing.T) {
	for raw, want := range map[string]string{
		`{"cmd":"npx playwright test","timeout_sec":600}`:            `{"cmd":"npx playwright test","timeout_sec":120}`,
		`{"command":"chromium --headless a.html","timeout_sec":300}`: `{"command":"chromium --headless a.html","timeout_sec":120}`,
		`{"cmd":"cd web && npm run dev","timeout_sec":121}`:          `{"cmd":"cd web \u0026\u0026 npm run dev","timeout_sec":120}`,
		`{"cmd":"npx playwright test","timeout_sec":20}`:             `{"cmd":"npx playwright test","timeout_sec":20}`,
		`{"cmd":"npx playwright test"}`:                              `{"cmd":"npx playwright test"}`,
		`{"cmd":"npm run build && go test ./...","timeout_sec":600}`: `{"cmd":"npm run build && go test ./...","timeout_sec":600}`,
		`{"cmd":5,"timeout_sec":600}`:                                `{"cmd":5,"timeout_sec":600}`,
		`no json`:                                                    `no json`,
	} {
		if got := shorten(raw); got != want {
			t.Errorf("%s became %s, want %s", raw, got, want)
		}
	}
}
