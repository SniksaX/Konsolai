package commands

import "testing"

// A port is no password: an address with a user and a port was always refused.
func TestDatabaseAddressPassword(t *testing.T) {
	for raw, want := range map[string]bool{
		"postgres://postgres@127.0.0.1:55434/konsolai?sslmode=disable": false,
		"postgres://postgres@localhost/konsolai":                       false,
		"postgres://127.0.0.1:55434/konsolai?user=postgres":            false,
		"postgres://postgres@[::1]:5432/konsolai":                      false,
		"postgres://postgres:pw@127.0.0.1:55434/konsolai":              true,
		"postgres://postgres:@127.0.0.1/konsolai":                      true,
		"postgres://postgres:pw@localhost/konsolai":                    true,
		"postgres://postgres:p/w@localhost/konsolai":                   true,
		"postgres://postgres:12/w@localhost/konsolai":                  true,
		"postgres://postgres@h:1/konsolai?password=pw":                 true,
		"postgres://postgres:%zz@localhost/konsolai":                   true,
	} {
		if got := configURLPassword(raw); got != want {
			t.Errorf("%s: %v, want %v", raw, got, want)
		}
	}
}
