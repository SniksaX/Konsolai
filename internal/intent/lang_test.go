package intent

import "testing"

func TestResolveLanguageCases(t *testing.T) {
	langs := []string{"en", "fr"}
	if got := ResolveLanguage("hiiii !", nil, "es", "en", langs); got != "en" {
		t.Fatalf("hiiii: %q", got)
	}
	if got := ResolveLanguage("how are you ?", []string{"hiiii !"}, "es", "en", langs); got != "en" {
		t.Fatalf("how are you after spanish: %q", got)
	}
	if got := ResolveLanguage("salut, ça va ?", nil, "es", "en", langs); got != "fr" {
		t.Fatalf("salut: %q", got)
	}
	if got := ResolveLanguage("ok", []string{"salut, ça va ?"}, "en", "en", langs); got != "fr" {
		t.Fatalf("ok after french: %q", got)
	}
	if got := ResolveLanguage("hiiii !", nil, "es", "en", langs); got != "en" {
		t.Fatalf("router es ignored: %q", got)
	}
	if letterCount("hiiii !") >= 12 {
		t.Fatalf("hiiii should be a short greeting, letters=%d", letterCount("hiiii !"))
	}
}

func TestDetectRestrictedToProfile(t *testing.T) {
	if got := Detect("bonjour ça va bien merci", []string{"en"}); got != "" {
		t.Fatalf("fr not in profile, got %q", got)
	}
	if got := Detect("how are you doing today?", []string{"en", "fr"}); got != "en" {
		t.Fatalf("en %q", got)
	}
}

func TestLanguageName(t *testing.T) {
	if LanguageName("fr") != "French" || LanguageName("en") != "English" || LanguageName("es") != "English" {
		t.Fatalf("%q %q %q", LanguageName("fr"), LanguageName("en"), LanguageName("es"))
	}
}

// The language is the first one the user wrote in, until the user asks for another one.
func TestLanguageStays(t *testing.T) {
	langs := []string{"en", "fr"}
	french := "Fais une page pour télécharger mon application."
	for _, c := range []struct {
		before []string
		text   string
		want   string
	}{
		{[]string{french, "continue", "Continue"}, "continue", "fr"},
		{[]string{french}, "Now make the footer for this page.", "fr"},
		{[]string{"hello"}, french, "fr"},
		{[]string{"hello", french}, "ok", "fr"},
		{[]string{french}, "Parle-moi en anglais maintenant", "en"},
		{[]string{french, "parle moi en anglais", "merci pour la page"}, "continue", "en"},
		{[]string{french, "Answer in English please.", "C'est bien, mais réponds en français."}, "go on", "fr"},
		{[]string{french}, "Je voudrais bien que tu me parles en anglais.", "en"},
		{[]string{french}, "Ok, can you switch to English?", "en"},
		{[]string{french}, "Le bot doit répondre en anglais aux clients.", "fr"},
		{[]string{"Make the page for this shop."}, "The form must reply in French.", "en"},
		{[]string{french}, "Écris la page en anglais.", "fr"},
	} {
		if got := ResolveLanguage(c.text, c.before, "en", "en", langs); got != c.want {
			t.Errorf("%q after %q: %s, want %s", c.text, c.before, got, c.want)
		}
	}
	if got := Asked("Parle-moi en anglais", []string{"fr"}); got != "" {
		t.Errorf("a language that is not in the settings was taken: %s", got)
	}
}
