package mcp

import (
	"context"
	"strings"
	"testing"
)

// TestReconcileRegistersChangesAndRemovesServers: a manager built with no
// servers takes a new one live, keeps an unchanged server's session, replaces a
// changed one and forgets a removed one.
func TestReconcileRegistersChangesAndRemovesServers(t *testing.T) {
	_, ts := newFakeHTTPServer(t)
	m, err := NewManager(nil, Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.CloseAll() })
	ctx := context.Background()

	if _, err := m.Tools(ctx, "billy"); err == nil || !strings.Contains(err.Error(), "not configured") {
		t.Fatalf("before the add: %v", err)
	}
	spec := Spec{Name: "billy", Transport: TransportHTTP, URL: ts.URL, Enabled: true}
	if err := m.Reconcile([]Spec{spec}); err != nil {
		t.Fatalf("add: %v", err)
	}
	tools, err := m.Tools(ctx, "billy")
	if err != nil || len(tools) == 0 {
		t.Fatalf("after the add: %v %v", tools, err)
	}
	if got := m.Known("billy"); got != "connected" {
		t.Fatalf("state %q, want connected", got)
	}

	// The same spec keeps the open session.
	if err := m.Reconcile([]Spec{spec}); err != nil {
		t.Fatal(err)
	}
	if got := m.Known("billy"); got != "connected" {
		t.Fatalf("an unchanged spec dropped the session: %q", got)
	}
	// Policy-only fields (trust, read-only globs) do not touch the connection.
	policy := spec
	policy.Trust = "read_only"
	policy.ReadOnlyTools = []string{"*"}
	if err := m.Reconcile([]Spec{policy}); err != nil {
		t.Fatal(err)
	}
	if got := m.Known("billy"); got != "connected" {
		t.Fatalf("a policy change dropped the session: %q", got)
	}

	// Disabling closes it and the server is refused as disabled.
	off := spec
	off.Enabled = false
	if err := m.Reconcile([]Spec{off}); err != nil {
		t.Fatal(err)
	}
	if got := m.Known("billy"); got != "disabled" {
		t.Fatalf("state %q, want disabled", got)
	}
	if m.ServerEnabled("billy") {
		t.Fatal("a disabled server reports enabled")
	}

	// Removing forgets it.
	if err := m.Reconcile(nil); err != nil {
		t.Fatal(err)
	}
	if names := m.Names(); len(names) != 0 {
		t.Fatalf("names after the remove: %v", names)
	}
	if _, err := m.Tools(ctx, "billy"); err == nil || !strings.Contains(err.Error(), "not configured") {
		t.Fatalf("after the remove: %v", err)
	}
}

// TestReconcileRejectsABadSpecWithoutChangingAnything: one invalid spec leaves
// the current servers as they were.
func TestReconcileRejectsABadSpecWithoutChangingAnything(t *testing.T) {
	_, ts := newFakeHTTPServer(t)
	good := Spec{Name: "billy", Transport: TransportHTTP, URL: ts.URL, Enabled: true}
	m, err := NewManager([]Spec{good}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.CloseAll() })
	bad := Spec{Name: "broken", Transport: TransportStdio}
	if err := m.Reconcile([]Spec{good, bad}); err == nil {
		t.Fatal("want a validation error")
	}
	if names := m.Names(); len(names) != 1 || names[0] != "billy" {
		t.Fatalf("names %v, want only billy", names)
	}
}
