package tools

import (
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/configsvc"
)

// configPort routes config protection through the process ConfigService when
// one is installed. A nil service keeps the historical internal/config
// behaviour for tests and frontends that do not pass a service.
type configPort struct{ svc *configsvc.Service }

// protect classifies a path as the active config, a backup or the secrets file.
func (p configPort) protect(path string) (string, bool) {
	if p.svc != nil {
		return p.svc.Protect(path)
	}
	return config.ProtectedKindOf(path)
}

// writeProtected reports whether a resolved write target is protected.
func (p configPort) writeProtected(path string) bool {
	if p.svc != nil {
		_, ok := p.svc.Protect(path)
		return ok
	}
	return config.IsProtectedWritePath(path)
}

// maskedRead returns the model-facing view of a protected read. The kind is
// one of config.Protected* and protected reports whether the path matched.
func (p configPort) maskedRead(path, content string) (kind, view string, protected bool) {
	if p.svc != nil {
		kind, ok := p.svc.Protect(path)
		if !ok {
			return "", content, false
		}
		if kind == config.ProtectedSecrets {
			return kind, "error: " + config.ProtectedReadHint, true
		}
		view, _ := p.svc.MaskedView(path, content)
		return kind, view, true
	}
	kind, ok := config.ProtectedKindOf(path)
	if !ok {
		return "", content, false
	}
	if kind == config.ProtectedSecrets {
		return kind, "error: " + config.ProtectedReadHint, true
	}
	return kind, config.MaskConfigContent(content), true
}

// maskContent returns the masked view of protected config content.
func (p configPort) maskContent(path, content string) string {
	if p.svc != nil {
		view, ok := p.svc.MaskedView(path, content)
		if ok && view != content {
			return view
		}
		return content
	}
	return config.MaskConfigContent(content)
}

// shellProtected delegates the shell route to the historical textual check; the
// service must never narrow it.
func (p configPort) shellProtected(cmd string) (string, bool) {
	if p.svc != nil {
		return p.svc.ShellProtected(cmd)
	}
	return config.ShellProtected(cmd)
}

// classifierExtra is the profile's safety.extra_sensitive_paths from the
// service snapshot, or the caller's historical fallback when no service is
// installed. The built-in patterns stay inside safety; the service returns them
// through ClassifierInputs for the equivalence checks.
func (p configPort) classifierExtra(fallback []string) []string {
	if p.svc != nil {
		_, extra := p.svc.ClassifierInputs()
		return append([]string(nil), extra...)
	}
	return fallback
}
