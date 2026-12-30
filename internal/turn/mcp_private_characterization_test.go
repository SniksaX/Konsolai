package turn

import (
	"errors"
	"testing"
)

// The private-server confirmation is a per-process map on the MCP runtime. It
// will move behind the runtime seam; these tests pin the hook contract.
func charPrivateHook(calls *int, hosts *[]string, allow bool) func(string) (bool, error) {
	return func(server string) (bool, error) {
		*calls++
		*hosts = append(*hosts, server)
		return allow, nil
	}
}

func TestIntegratorMCPPrivateHookOnceAndRemembered(t *testing.T) {
	rt := &MCPRuntime{}
	calls := 0
	var hosts []string
	if !rt.privateAllowed("", "web", true, false, charPrivateHook(&calls, &hosts, true)) {
		t.Fatal("first ask should allow")
	}
	if !rt.privateAllowed("", "web", true, false, charPrivateHook(&calls, &hosts, true)) {
		t.Fatal("remembered allow should allow")
	}
	if calls != 1 || len(hosts) != 1 || hosts[0] != "web" {
		t.Fatalf("calls=%d hosts=%v", calls, hosts)
	}
}

func TestIntegratorMCPPrivateRefusalRemembered(t *testing.T) {
	rt := &MCPRuntime{}
	calls := 0
	var hosts []string
	if rt.privateAllowed("", "web", true, false, charPrivateHook(&calls, &hosts, false)) {
		t.Fatal("refusal should hide the server")
	}
	if rt.privateAllowed("", "web", true, false, charPrivateHook(&calls, &hosts, true)) {
		t.Fatal("remembered refusal must not become an allow")
	}
	if calls != 1 {
		t.Fatalf("calls %d", calls)
	}
}

func TestIntegratorMCPPrivateYesSkipsHook(t *testing.T) {
	rt := &MCPRuntime{}
	calls := 0
	var hosts []string
	if !rt.privateAllowed("", "web", true, true, charPrivateHook(&calls, &hosts, false)) {
		t.Fatal("--yes should allow without asking")
	}
	if calls != 0 {
		t.Fatalf("--yes asked %d times", calls)
	}
}

func TestIntegratorMCPPrivateNilHookRefuses(t *testing.T) {
	rt := &MCPRuntime{}
	if rt.privateAllowed("", "web", true, false, nil) {
		t.Fatal("a nil hook must refuse")
	}
	if rt.privateAllowed("", "web", true, false, nil) {
		t.Fatal("the refusal must be remembered")
	}
}

func TestIntegratorMCPPrivateHookErrorRefuses(t *testing.T) {
	rt := &MCPRuntime{}
	calls := 0
	fail := func(string) (bool, error) { calls++; return false, errors.New("no tty") }
	if rt.privateAllowed("", "web", true, false, fail) {
		t.Fatal("a hook error must refuse")
	}
	if rt.privateAllowed("", "web", true, false, fail) {
		t.Fatal("the error refusal must be remembered")
	}
	if calls != 1 {
		t.Fatalf("calls %d", calls)
	}
}

func TestIntegratorMCPPrivateLocalMainNeverAsks(t *testing.T) {
	rt := &MCPRuntime{}
	calls := 0
	var hosts []string
	if !rt.privateAllowed("", "web", false, false, charPrivateHook(&calls, &hosts, false)) {
		t.Fatal("a local main model needs no confirmation")
	}
	if calls != 0 {
		t.Fatalf("local main asked %d times", calls)
	}
}
