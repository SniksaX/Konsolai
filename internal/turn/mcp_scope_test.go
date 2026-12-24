package turn

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/trace"
)

func mcpScopeProfile(roots ...string) config.Config {
	profile := config.Builtin()
	profile.MCP.Servers = map[string]config.MCPServer{
		"fs": {Transport: "stdio", Command: "npx", Enabled: true, Args: append([]string{"-y", "@modelcontextprotocol/server-filesystem"}, roots...)},
	}
	return profile
}

// TestMCPRootsOutsideWorkspace pins which configured servers differ from the
// session workspace: a declared root inside the workspace is fine, a server
// without declared roots is unknown (no warning), a disabled one is ignored.
func TestMCPRootsOutsideWorkspace(t *testing.T) {
	workspace := t.TempDir()
	inside := workspace + "/project"
	outside := t.TempDir()

	if got := MCPRootsOutsideWorkspace(mcpScopeProfile(workspace), workspace); len(got) != 0 {
		t.Fatalf("a server rooted at the workspace warned: %v", got)
	}
	if got := MCPRootsOutsideWorkspace(mcpScopeProfile(inside), workspace); len(got) != 0 {
		t.Fatalf("a server rooted below the workspace warned: %v", got)
	}
	if got := MCPRootsOutsideWorkspace(mcpScopeProfile(outside), workspace); len(got) != 1 || got[0] != "fs" {
		t.Fatalf("outside-rooted servers %v, want [fs]", got)
	}
	noRoots := mcpScopeProfile()
	if got := MCPRootsOutsideWorkspace(noRoots, workspace); len(got) != 0 {
		t.Fatalf("a server without declared roots warned: %v", got)
	}
	disabled := mcpScopeProfile(outside)
	server := disabled.MCP.Servers["fs"]
	server.Enabled = false
	disabled.MCP.Servers["fs"] = server
	if got := MCPRootsOutsideWorkspace(disabled, workspace); len(got) != 0 {
		t.Fatalf("a disabled server warned: %v", got)
	}
}

// TestWarnMCPRootsOutsideEmitsOnce proves the turn-start warning: one muted
// Work notice with the exact text and one trace line, no duplicates.
func TestWarnMCPRootsOutsideEmitsOnce(t *testing.T) {
	var buf bytes.Buffer
	logger, err := trace.Open(t.TempDir(), &buf)
	if err != nil {
		t.Fatal(err)
	}
	trace.Install(logger)
	t.Cleanup(func() {
		logger.Close()
		trace.Install(nil)
	})
	workspace := t.TempDir()
	profile := mcpScopeProfile(t.TempDir())
	sink := &event.Recorder{}
	r := &Runner{Profile: profile, Sink: sink}
	r.warnMCPRootsOutside(workspace)

	notices := 0
	for _, e := range sink.Events() {
		if notice, ok := e.(event.Notice); ok {
			if notice.Text != "MCP server fs is rooted outside this project" || notice.Level != event.LevelMuted {
				t.Fatalf("notice %+v", notice)
			}
			notices++
		}
	}
	if notices != 1 {
		t.Fatalf("%d muted notices, want exactly one", notices)
	}
	if got := strings.Count(buf.String(), "root outside project"); got != 1 {
		t.Fatalf("%d trace lines, want one:\n%s", got, buf.String())
	}
	if !strings.Contains(buf.String(), "server=fs") {
		t.Fatalf("trace does not name the server:\n%s", buf.String())
	}
}

// TestWarnMCPRootsAtTurnStart proves the wiring: a real RunTurn emits the
// warning once at the start, before any model call.
func TestWarnMCPRootsAtTurnStart(t *testing.T) {
	workspace := t.TempDir()
	profile := mcpScopeProfile(t.TempDir())
	sink := &event.Recorder{}
	r := testRunner(t, llm.New("http://127.0.0.1:9/v1", "unused"), autoConfirm{})
	r.Profile = profile
	r.Sink = sink
	_ = r.RunTurn(context.Background(), Request{
		Text: "what model are you", Cwd: workspace, New: true, Intent: "answer",
	})
	notices := 0
	for _, e := range sink.Events() {
		if notice, ok := e.(event.Notice); ok && strings.Contains(notice.Text, "rooted outside this project") {
			notices++
		}
	}
	if notices != 1 {
		t.Fatalf("%d turn-start root warnings, want exactly one; events %v", notices, sink.Events())
	}
}

func resetRootsShown(t *testing.T) {
	t.Helper()
	reset := func() {
		rootsShown.mu.Lock()
		rootsShown.seen = nil
		rootsShown.mu.Unlock()
	}
	reset()
	t.Cleanup(reset)
}

// TestMCPRootNoticeAfterTheStartScreen: what the start screen has shown is not
// said again in a turn. What is new since then is said once. The trace always
// has it.
func TestMCPRootNoticeAfterTheStartScreen(t *testing.T) {
	resetRootsShown(t)
	var buf bytes.Buffer
	logger, err := trace.Open(t.TempDir(), &buf)
	if err != nil {
		t.Fatal(err)
	}
	trace.Install(logger)
	t.Cleanup(func() {
		logger.Close()
		trace.Install(nil)
	})
	workspace, other, root := t.TempDir(), t.TempDir(), t.TempDir()
	sink := &event.Recorder{}
	r := &Runner{Profile: mcpScopeProfile(root), Sink: sink}
	turnSays := func(workspace string) int {
		before := len(sink.Events())
		r.warnMCPRootsOutside(workspace)
		return len(sink.Events()) - before
	}

	// No start screen, as in a one-shot run: every turn says it.
	if a, b := turnSays(workspace), turnSays(workspace); a != 1 || b != 1 {
		t.Fatalf("without a start screen: %d and %d notices", a, b)
	}

	MarkMCPRootsShown(r.Profile, workspace, []string{"fs"})
	traced := strings.Count(buf.String(), "root outside project")
	if n := turnSays(workspace); n != 0 {
		t.Errorf("%d notices for a server that the start screen showed", n)
	}
	if got := strings.Count(buf.String(), "root outside project"); got != traced+1 {
		t.Errorf("%d trace lines, want %d", got, traced+1)
	}
	if a, b := turnSays(other), turnSays(other); a != 1 || b != 0 {
		t.Errorf("another folder: %d, then %d notices, want 1, then 0", a, b)
	}
	servers := mcpScopeProfile(root)
	servers.MCP.Servers["late"] = servers.MCP.Servers["fs"]
	r.Profile = servers
	if a, b := turnSays(workspace), turnSays(workspace); a != 1 || b != 0 {
		t.Errorf("a new server: %d, then %d notices, want 1, then 0", a, b)
	}
	r.Profile = mcpScopeProfile(t.TempDir())
	if n := turnSays(workspace); n != 1 {
		t.Errorf("a new root: %d notices, want 1", n)
	}
}
