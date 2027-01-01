package llm

import (
	"context"
	"errors"
	"net/http"
	"strings"
)

// Trouble is what keeps a model from answering at all, whatever it is asked. The user
// can do something about it: a connection, a key, money or another model.
type Trouble string

const (
	// Unreachable: nothing answers at the address, or the connection breaks.
	Unreachable Trouble = "unreachable"
	// WrongKey: the provider does not take the key.
	WrongKey Trouble = "key"
	// NoMoney: the account at the provider is empty.
	NoMoney Trouble = "money"
	// UnknownModel: the provider does not have the model.
	UnknownModel Trouble = "unknown"
	// Broken: the provider has a problem of its own.
	Broken Trouble = "broken"
)

// TroubleOf says what is wrong with the model behind an error of a call, or "" for an
// error of another kind.
func TroubleOf(err error) Trouble {
	var he *HTTPError
	var gone *NotServedError
	if err == nil || errors.Is(err, context.Canceled) {
		return ""
	}
	if errors.As(err, &gone) {
		return UnknownModel
	}
	if errors.As(err, &he) {
		body := strings.ToLower(he.Body)
		says := func(words ...string) bool {
			for _, w := range words {
				if strings.Contains(body, w) {
					return true
				}
			}
			return false
		}
		switch {
		case he.Status == http.StatusPaymentRequired, he.Status >= 400 && he.Status < 500 && says("insufficient_quota", "insufficient balance", "insufficient credit", "credit balance is too low", "exceeded your current quota"):
			return NoMoney
		case he.Status == http.StatusUnauthorized:
			return WrongKey
		case (he.Status == http.StatusNotFound || he.Status == http.StatusBadRequest || he.Status == http.StatusForbidden) && strings.Contains(body, "model") && says("not found", "does not exist", "not exist", "model_not_found", "not a valid model", "unknown model", "invalid model"):
			return UnknownModel
		case he.Status == http.StatusForbidden:
			return WrongKey
		case IsUnavailable(err):
			return Broken
		}
		return ""
	}
	if probe, ok := AsProbe(err); ok {
		switch probe.Kind {
		case ProbeAuthFailed:
			return WrongKey
		case ProbeHTTPError:
			return Broken
		}
		return Unreachable
	}
	if ConnectionFailed(err) || strings.Contains(err.Error(), "dial tcp") {
		return Unreachable
	}
	return ""
}

// SetFailHook hears each call that ended with an error, after all tries. It must not
// call the client.
func (c *Client) SetFailHook(fn func(error)) {
	if c == nil {
		return
	}
	c.hookMu.Lock()
	c.onFail = fn
	c.hookMu.Unlock()
}

func (c *Client) failed(err error) {
	if err == nil {
		return
	}
	c.hookMu.RLock()
	fn := c.onFail
	c.hookMu.RUnlock()
	if fn != nil {
		fn(err)
	}
}
