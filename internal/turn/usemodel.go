package turn

import (
	"errors"
	"fmt"
	"strings"

	"github.com/SniksaX/Konsolai/internal/llm"
)

// UseModel is the model id that would have served a turn: the saved one is not
// on the server, and the server offers exactly one.
type UseModel struct {
	// Entry is the model's name in the settings.
	Entry string `json:"entry"`
	Model string `json:"model"`
	// Wrong is the saved id.
	Wrong string `json:"wrong"`
}

func useModelFrom(err error) *UseModel {
	var e *llm.NotServedError
	if !errors.As(err, &e) {
		return nil
	}
	id := e.Only()
	if id == "" {
		return nil
	}
	return &UseModel{Entry: e.Entry, Model: id, Wrong: e.Model}
}

// line is what the terminal says, with the command that saves the id.
func (u UseModel) line(host string) string {
	id := u.Model
	switch {
	case strings.Contains(id, `"`):
		id = ""
	case strings.Contains(id, " "):
		id = `"` + id + `"`
	}
	text := fmt.Sprintf("konsolai: the model id %q is not served at %s. The server offers one model: %s", u.Wrong, host, u.Model)
	if id == "" {
		return text
	}
	return text + "\nTo use it: /set model id " + u.Entry + " " + id
}

// mayGoOn reports an error after which the same work can go on: the connection or
// the server failed, or the model only thought and wrote nothing.
func mayGoOn(err error) bool {
	return llm.ConnectionFailed(err) || errors.Is(err, llm.ErrReasoningTruncated)
}

// modelFailed shows a model error. The result of the turn names the model that
// would help.
func (r *Runner) modelFailed(endpoint string, err error, trace bool) {
	if r.storeFailed(err) {
		return // the model has no part in it
	}
	fmt.Fprintln(r.errw(), ModelErrorLine(endpoint, err, trace))
	r.useModel, r.goOn = useModelFrom(err), mayGoOn(err)
}
