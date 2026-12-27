package commands

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
)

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
		"postgres://postgres@h:1/konsolai?sslpassword=pw":              true,
		"postgres://postgres@h:1/konsolai?%70assword=pw":               true,
		"host=127.0.0.1 port=55434 user=postgres dbname=konsolai":      false,
		"host=127.0.0.1 passfile=/opt/konsolai/pgpass":                 false,
		"host=127.0.0.1 user=postgres password=pw":                     true,
		"password='p w' host=127.0.0.1":                                true,
		"host=127.0.0.1 password = pw":                                 true,
		"host=127.0.0.1 PASSWORD=pw":                                   true,
		"host=127.0.0.1 password=a://b":                                true,
		"host=127.0.0.1 sslpassword=pw":                                true,
	} {
		if got := configURLPassword(raw); got != want {
			t.Errorf("%s: %v, want %v", raw, got, want)
		}
	}
}

// Neither the terminal nor the page writes a password into the config file.
func TestSetDatabaseKeepsThePasswordOut(t *testing.T) {
	const address = "host=127.0.0.1 port=55434 user=postgres password=hunter2 dbname=konsolai"
	for name, set := range map[string]func(env *Env, args []string) (int, string){
		"terminal": func(env *Env, args []string) (int, string) {
			var errb bytes.Buffer
			env.Err = &errb
			return runSet(context.Background(), env, args), errb.String()
		},
		"page": func(env *Env, args []string) (int, string) {
			r, err := setDatabaseData(env, args[1:], false)
			return r.ExitCode, fmt.Sprint(r.Items, err)
		},
	} {
		for _, args := range [][]string{{"database", address}, append([]string{"database"}, strings.Fields(address)...)} {
			env, _, _ := setEnv(t)
			code, said := set(env, args)
			if code != 2 || !strings.Contains(said, "~/.pgpass or KONSOLAI_DATABASE_URL") || strings.Contains(said, "hunter2") {
				t.Errorf("%s: code %d, said %q", name, code, said)
			}
			if b, _ := os.ReadFile(env.ConfigPath); strings.Contains(string(b), "hunter2") || env.Profile.Database.URL != "" {
				t.Errorf("%s: the password was kept: %s", name, b)
			}
		}
	}
}
