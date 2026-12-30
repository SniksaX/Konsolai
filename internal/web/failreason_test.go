package web

import (
	"bytes"
	"strings"
	"testing"
)

// Words such as session or sql in an error do not make it one of the database.
func TestReasonIsNotGuessedFromWords(t *testing.T) {
	for line, want := range map[string]string{
		"konsolai: the conversation no longer fits the model's context; start a new session with `new`.":                                                                    "the conversation no longer fits the model's context; start a new session with `new`.",
		`konsolai: the model server is not available right now. The work so far stays. Send "continue" to go on. (HTTP 529 at api.example: Overloaded, connection refused)`: "the model server is not available right now",
		"konsolai: cannot read session.sql":            "cannot read session.sql",
		"konsolai: npm run postgres ended with code 1": "npm run postgres ended with code 1",
	} {
		if got := classifyTurnError(line); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}

// The terminal gets the real reason, without secrets and hidden characters.
func TestFailedTurnIsLogged(t *testing.T) {
	var log bytes.Buffer
	s := &Server{opts: Options{LogWriter: &log}}
	secret := "sk-" + strings.Repeat("a1", 16)
	s.logTurnFailure(&liveTurn{id: "t1"}, "the session store failed",
		"one\ntwo\nthree\nfour\nfive\nkonsolai: the session store failed: \x1b[31mpostgres://app:"+"hunter22@db.example/app\u200b said "+secret+"\n")
	got := log.String()
	if !strings.HasPrefix(got, "konsolai web: turn t1 failed: two\n  three\n") || !strings.Contains(got, "the session store failed: postgres://") || !strings.Contains(got, "<U+200B>") {
		t.Errorf("%q", got)
	}
	for _, bad := range []string{"hunter22", secret, "\x1b", "\u200b"} {
		if strings.Contains(got, bad) {
			t.Errorf("%q is in the log: %q", bad, got)
		}
	}
	log.Reset()
	s.logTurnFailure(&liveTurn{id: "t2"}, "internal error", "")
	if log.String() != "konsolai web: turn t2 failed: internal error\n" {
		t.Errorf("%q", log.String())
	}
}
