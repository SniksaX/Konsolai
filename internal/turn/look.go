package turn

import (
	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/docrender"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/look"
)

// LookOff is why nobody looks at a page when agent.look is off.
const LookOff = "it is turned off (agent.look)"

// FindLook returns what a look at a page needs on this machine. why says why
// nobody can look, or is "".
func FindLook(cfg config.Config) (t look.Tools, why string) {
	if !cfg.Looks() {
		return t, LookOff
	}
	return look.Find(docrender.FindChrome)
}

// lookOptions says how a try-first turn looks at the page that it changed.
func (r *Runner) lookOptions(client *llm.Client) *agent.LookOptions {
	o := &agent.LookOptions{NoPicture: func() string { return r.noPicture(client) }, Keys: r.keysToHide}
	o.Tools, o.Why = FindLook(r.Profile)
	if m := r.Profile.Main(); m.Remote() {
		o.To = config.URLHost(m.Endpoint)
	}
	return o
}

// noPicture says why the main model gets no picture of a page, or is "". A no
// after the first request of the turn counts too, so it is asked before each.
func (r *Runner) noPicture(client *llm.Client) string {
	if !client.ReadsPictures() {
		return "it cannot read pictures"
	}
	m := r.Profile.Main()
	if !m.Remote() {
		return ""
	}
	if host := config.URLHost(m.Endpoint); !r.Profile.HostAllowed(r.chat(), host) {
		return host + " is not allowed in this chat"
	}
	return ""
}

func (r *Runner) keysToHide() (out []look.Secret) {
	keys, ok := r.Profile.StoredKeys()
	for _, k := range keys {
		out = append(out, look.Secret{Name: k.Name, Value: k.Value})
	}
	if !ok {
		out = append(out, look.Secret{Name: "the file with the stored keys, which could not be read"})
	}
	return out
}
