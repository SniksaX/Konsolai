package mcp

import (
	"errors"
	"fmt"
	"reflect"
)

// Reconcile makes the manager's servers match specs without a restart. A new
// name is registered, a name that is gone is closed and forgotten, and a server
// whose connection settings changed (transport, command, args, env, URL,
// headers, enabled, timeout) is closed and replaced so the next call connects
// with the new settings. A server whose spec only changed in policy fields
// (trust, private, read-only globs) keeps its open session: the caller applies
// policy from the profile on every request.
//
// Every spec is validated first; one bad spec leaves the manager untouched.
func (m *Manager) Reconcile(specs []Spec) error {
	if m == nil {
		return errors.New("mcp: no manager")
	}
	next := make(map[string]Spec, len(specs))
	for _, raw := range specs {
		spec := raw.normalized()
		if err := spec.validate(); err != nil {
			return err
		}
		if _, dup := next[spec.Name]; dup {
			return fmt.Errorf("mcp: duplicate server name %q", spec.Name)
		}
		next[spec.Name] = spec
	}

	var closing []*serverState
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return errors.New("mcp: manager is closed")
	}
	for name, st := range m.servers {
		if _, keep := next[name]; !keep {
			closing = append(closing, st)
			delete(m.servers, name)
		}
	}
	for name, spec := range next {
		old, exists := m.servers[name]
		switch {
		case !exists:
			m.servers[name] = &serverState{spec: spec}
		case !sameConnection(old.spec, spec):
			closing = append(closing, old)
			m.servers[name] = &serverState{spec: spec}
		}
	}
	m.mu.Unlock()

	for _, st := range closing {
		st.sessionMu.Lock()
		st.closeLocked()
		st.sessionMu.Unlock()
	}
	return nil
}

// sameConnection reports whether two specs open the same connection. Trust,
// Private and ReadOnlyTools are policy the manager never reads.
func sameConnection(a, b Spec) bool {
	a.Trust, a.Private, a.ReadOnlyTools = "", false, nil
	b.Trust, b.Private, b.ReadOnlyTools = "", false, nil
	return reflect.DeepEqual(a, b)
}
