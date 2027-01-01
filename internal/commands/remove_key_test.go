package commands

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/interaction/fake"
)

func keysEnv(t *testing.T, stored ...string) (*Env, *bytes.Buffer, *bytes.Buffer) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	env, out, errb := testEnv(t)
	env.ConfigPath = filepath.Join(t.TempDir(), "config.yaml")
	body := `defaults:
  roles: {main: alpha}
  models:
    alpha: {endpoint: "http://127.0.0.1:9/v1"}
    beta: {endpoint: "http://127.0.0.1:9/v1"}
    both: {endpoint: "http://127.0.0.1:9/v1"}
profiles:
  work:
    models:
      both: {endpoint: "http://127.0.0.1:9/v1"}
`
	if err := os.WriteFile(env.ConfigPath, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := config.Load(env.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	if env.Profile, err = f.Resolve("default"); err != nil {
		t.Fatal(err)
	}
	for _, name := range stored {
		if err := config.WriteSecret(name, "value-of-"+name); err != nil {
			t.Fatal(err)
		}
	}
	return env, out, errb
}

func TestRemoveModelAsksAboutItsKey(t *testing.T) {
	yes, no := interaction.Answer{Choice: interaction.ChoiceApprove}, interaction.Answer{Choice: interaction.ChoiceReject}
	for _, c := range []struct {
		name, model string
		stored      bool
		yes         bool
		session     bool
		answer      interaction.Answer
		asked       bool
		keyStays    bool
	}{
		{name: "yes", model: "beta", stored: true, answer: yes, asked: true},
		{name: "no", model: "beta", stored: true, answer: no, asked: true, keyStays: true},
		{name: "cancelled", model: "beta", stored: true, answer: interaction.Answer{Cancelled: true}, asked: true, keyStays: true},
		{name: "no key", model: "beta", answer: yes},
		{name: "--yes", model: "beta", stored: true, yes: true, answer: yes, keyStays: true},
		{name: "--session", model: "beta", stored: true, session: true, answer: yes, keyStays: true},
		{name: "in another profile", model: "both", stored: true, answer: yes, keyStays: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			var stored []string
			if c.stored {
				stored = []string{c.model}
			}
			env, out, errb := keysEnv(t, stored...)
			f := fake.New(c.answer)
			env.Interactor, env.Yes = f, c.yes
			if code := removeModel(env, c.model, c.session); code != 0 {
				t.Fatalf("code %d: %s", code, errb)
			}
			q, asked := f.LastQuestion()
			if asked != c.asked || asked && (q.Title != "Delete its key too?" || q.Default != interaction.ChoiceReject) {
				t.Fatalf("asked %v: %+v", asked, q)
			}
			if _, ok := config.ReadSecret(c.model); ok != c.keyStays {
				t.Fatalf("key stored: %v", ok)
			}
			if _, ok := env.Profile.Models[c.model]; ok {
				t.Fatal("the model is still there")
			}
			if strings.Contains(out.String()+errb.String(), "value-of") {
				t.Fatal("a key was printed")
			}
		})
	}
}

func TestRemoveModelWithoutATerminalKeepsTheKey(t *testing.T) {
	in, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	old := os.Stdin
	os.Stdin = in
	defer func() { os.Stdin = old }()
	env, _, errb := keysEnv(t, "beta")
	if code := removeModel(env, "beta", false); code != 0 {
		t.Fatalf("code %d: %s", code, errb)
	}
	if _, ok := config.ReadSecret("beta"); !ok {
		t.Fatal("the key is gone and nobody was asked")
	}
}

func TestSetKeyListsAndRemovesUnusedKeys(t *testing.T) {
	env, out, errb := keysEnv(t, "alpha", "both", "old", config.SearchKeyName)
	set := func(want int, args ...string) {
		t.Helper()
		out.Reset()
		errb.Reset()
		if code := runSet(context.Background(), env, append([]string{"key"}, args...)); code != want {
			t.Fatalf("%q: code %d, %s%s", args, code, out, errb)
		}
		if strings.Contains(out.String()+errb.String(), "value-of") {
			t.Fatal("a key was printed")
		}
	}
	set(0)
	if s := out.String(); !strings.Contains(s, "  old\n") || strings.Contains(s, "alpha") || strings.Contains(s, "both") || strings.Contains(s, config.SearchKeyName) {
		t.Fatalf("list %q", s)
	}
	for _, name := range []string{"alpha", "both", config.SearchKeyName} {
		set(2, "remove", name)
		if _, ok := config.ReadSecret(name); !ok {
			t.Fatalf("the key of %s is gone", name)
		}
	}
	set(2, "remove", "pasted-text")
	if strings.Contains(errb.String(), "pasted-text") {
		t.Fatal("an unknown name was repeated")
	}
	set(0, "remove", "old")
	if _, ok := config.ReadSecret("old"); ok {
		t.Fatal("the key is still stored")
	}
	set(0)
	if !strings.Contains(out.String(), "no stored key without a model") {
		t.Fatalf("list %q", out)
	}
}
