package turn

import (
	"strconv"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/llm"
)

// Tokens writes a number of tokens with commas.
func Tokens(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// sayWindowGuess says once in a session that nobody knows the context window of
// the model.
func (r *Runner) sayWindowGuess(c *llm.Client, sessionID string) {
	n, from := c.Window()
	if from != llm.WindowGuessed || r.Sink == nil {
		return
	}
	name := r.Profile.Roles.Main
	key := "window\x00" + sessionID + "\x00" + name
	fresh := false
	r.Runtime.LLM().Shared(key, func() any { fresh = true; return true }) // each turn of the page has its own runner
	if !fresh || r.windowSaid == key {
		return
	}
	r.windowSaid = key
	r.Sink.Emit(event.Notice{Level: event.LevelWarn, Text: "The context window of the model " + name + " is not known: its server does not say it. Konsolai works with " +
		Tokens(n) + " tokens, and long work can stop there. To set it: /set model context " + name + " <tokens>"})
}
