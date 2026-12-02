package web_test

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// WEB-24 F3: a POST /api/turns workspace uses the same open-safety rule as
// GET /api/fs/workspace, so system and protected folders are refused with the
// plain reason before any turn or session row is created.

// r24TurnHome installs a throwaway HOME (and config path) before the server is
// built, so the sensitive-tree list is deterministic and nothing real is read.
func r24TurnHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("KONSOLAI_CONFIG", filepath.Join(home, ".config", "konsolai", "config.yaml"))
	return home
}

// r24TurnError decodes one error body (code, message).
func r24TurnError(t *testing.T, raw []byte) (string, string) {
	t.Helper()
	var body struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatalf("decode error body %s: %v", raw, err)
	}
	return body.Error.Code, body.Error.Message
}

// r24WaitIdle waits until the cancelled turn frees its session slot.
func r24WaitIdle(t *testing.T, server *approvalServer) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if len(server.getActiveTurns()) == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("turn did not stop")
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// r24StartTurnServer starts the real web chain with one scripted act turn.
func r24StartTurnServer(t *testing.T) *approvalServer {
	t.Helper()
	r24TurnHome(t)
	return startApprovalServer(t, actWriteTurn()...)
}

// TestR24TurnWorkspaceSafeRule covers the turn-workspace half of F3.
func TestR24TurnWorkspaceSafeRule(t *testing.T) {
	const (
		systemMessage    = "That folder is a system location; the agent could not safely write there. Pick a folder under your home or a project directory."
		sensitiveMessage = "That folder is protected: it holds credentials or private data, so the agent cannot use it as a workspace."
	)

	t.Run("home and tmp workspaces still start", func(t *testing.T) {
		server := r24StartTurnServer(t)
		homeWorkspace := filepath.Join(os.Getenv("HOME"), "project")
		if err := os.MkdirAll(homeWorkspace, 0o755); err != nil {
			t.Fatal(err)
		}
		status, raw, turnID, _ := postTurnBody(t, server, map[string]any{"text": "write", "workspace": homeWorkspace})
		if status != http.StatusCreated {
			t.Fatalf("home workspace turn: %d %s", status, raw)
		}
		if active := server.activeTurnFor(turnID); active == nil || filepath.Clean(active.Workspace) != filepath.Clean(homeWorkspace) {
			t.Fatalf("active turn %+v, want workspace %q", active, homeWorkspace)
		}
		server.cancelTurn(turnID)

		tmpWorkspace := t.TempDir()
		status, raw, turnID, _ = postTurnBody(t, server, map[string]any{"text": "write", "workspace": tmpWorkspace})
		if status != http.StatusCreated {
			t.Fatalf("tmp workspace turn: %d %s", status, raw)
		}
		server.cancelTurn(turnID)
	})

	t.Run("system locations are refused with the plain reason", func(t *testing.T) {
		server := r24StartTurnServer(t)
		for _, target := range []string{"/", "/etc", "/usr", "/var"} {
			if _, err := os.Lstat(target); err != nil {
				continue
			}
			status, raw, _, _ := postTurnBody(t, server, map[string]any{"text": "x", "workspace": target})
			if status != http.StatusForbidden {
				t.Fatalf("workspace %q: status %d body %s", target, status, raw)
			}
			code, message := r24TurnError(t, raw)
			if code != "forbidden" || message != systemMessage {
				t.Fatalf("workspace %q: code %q message %q", target, code, message)
			}
			if strings.Contains(message, "/") || strings.Contains(string(raw), target) {
				t.Fatalf("workspace %q refusal leaks a path: %s", target, raw)
			}
		}
		if turns := server.getActiveTurns(); len(turns) != 0 {
			t.Fatalf("refused workspaces started turns: %+v", turns)
		}
	})

	t.Run("sensitive locations are refused with the sensitive reason", func(t *testing.T) {
		server := r24StartTurnServer(t)
		home := os.Getenv("HOME")
		sensitive := filepath.Join(home, ".ssh")
		if err := os.MkdirAll(filepath.Join(sensitive, "child"), 0o700); err != nil {
			t.Fatal(err)
		}
		for _, target := range []string{sensitive, filepath.Join(sensitive, "child")} {
			status, raw, _, _ := postTurnBody(t, server, map[string]any{"text": "x", "workspace": target})
			if status != http.StatusForbidden {
				t.Fatalf("workspace %q: status %d body %s", target, status, raw)
			}
			code, message := r24TurnError(t, raw)
			if code != "forbidden" || message != sensitiveMessage {
				t.Fatalf("workspace %q: code %q message %q", target, code, message)
			}
		}
	})

	t.Run("invalid workspaces are 400 invalid path", func(t *testing.T) {
		server := r24StartTurnServer(t)
		home := os.Getenv("HOME")
		file := filepath.Join(home, "plain.txt")
		if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		for _, target := range []string{"relative/dir", filepath.Join(home, "absent"), file} {
			status, raw, _, _ := postTurnBody(t, server, map[string]any{"text": "x", "workspace": target})
			if status != http.StatusBadRequest {
				t.Fatalf("workspace %q: status %d body %s", target, status, raw)
			}
			code, message := r24TurnError(t, raw)
			if code != "bad_request" || message != "invalid path" {
				t.Fatalf("workspace %q: code %q message %q", target, code, message)
			}
		}
	})

	t.Run("a mismatched session workspace stays 400", func(t *testing.T) {
		server := r24StartTurnServer(t)
		home := os.Getenv("HOME")
		workspace := filepath.Join(home, "project")
		if err := os.MkdirAll(workspace, 0o755); err != nil {
			t.Fatal(err)
		}
		status, raw, turnID, sessionID := postTurnBody(t, server, map[string]any{"text": "write", "workspace": workspace})
		if status != http.StatusCreated {
			t.Fatalf("first workspace turn: %d %s", status, raw)
		}
		server.cancelTurn(turnID)
		r24WaitIdle(t, server)
		status, raw, _, _ = postTurnBody(t, server, map[string]any{
			"text": "continue", "session_id": sessionID, "workspace": t.TempDir(),
		})
		if status != http.StatusBadRequest || !strings.Contains(string(raw), "workspace does not match the session") {
			t.Fatalf("mismatched workspace: status %d body %s", status, raw)
		}
	})
}
