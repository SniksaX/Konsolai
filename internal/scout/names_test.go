package scout

import (
	"strings"
	"testing"
)

func TestDefaultNamesFromTask(t *testing.T) {
	n := NewAgentNames()
	cases := []struct{ id, task, want string }{
		{"a1", "Find where the config loader reads YAML files", "config-loader-reads"},
		{"a2", "find where the config loader reads yaml", "config-loader-reads-2"},
		{"a3", "List the HTTP routes", "http-routes"},
		{"a4", "README", "a4"},
		{"a5", "", "a5"},
		{"a6", "Où est le parseur de dates?", "parseur-dates"},
	}
	for _, c := range cases {
		if got := n.Assign(c.id, c.task); got != c.want {
			t.Errorf("Assign(%s, %q) = %q, want %q", c.id, c.task, got, c.want)
		}
		if got := n.Name(c.id); got != c.want {
			t.Errorf("Name(%s) = %q, want %q", c.id, got, c.want)
		}
	}
	// Assigning again keeps the first name.
	if got := n.Assign("a1", "something else entirely"); got != "config-loader-reads" {
		t.Errorf("re-assign = %q", got)
	}
}

func TestDefaultNameIsMasked(t *testing.T) {
	n := NewAgentNames()
	key := "sk-" + strings.Repeat("Q7", 20)
	got := n.Assign("a1", "check token "+key+" usage")
	if strings.Contains(got, "q7q7") || strings.Contains(got, "Q7Q7") {
		t.Fatalf("name carries the secret: %q", got)
	}
}

func TestRenameNames(t *testing.T) {
	n := NewAgentNames()
	n.Assign("a1", "read the config loader")
	n.Assign("a2", "list http routes")
	got, err := n.Rename("a1", "  Config Reader ")
	if err != nil || got != "config-reader" || n.Name("a1") != "config-reader" {
		t.Fatalf("rename = %q %v, name %q", got, err, n.Name("a1"))
	}
	// The old name is free again; a taken name is refused.
	if _, err := n.Rename("a2", "config-reader"); err == nil {
		t.Fatal("duplicate name accepted")
	}
	if _, err := n.Rename("a2", "config-loader"); err != nil {
		t.Fatalf("freed name refused: %v", err)
	}
	if _, err := n.Rename("a9", "x"); err == nil {
		t.Fatal("unknown id accepted")
	}
	if _, err := n.Rename("a1", " !! "); err == nil {
		t.Fatal("empty name accepted")
	}
	// Another agent's id is not a name.
	if _, err := n.Rename("a1", "a2"); err == nil {
		t.Fatal("id-shaped name accepted")
	}
	if got, _ := n.Rename("a1", strings.Repeat("x", 80)); len(got) > MaxNameLen {
		t.Fatalf("long name kept %d bytes", len(got))
	}
	var nilNames *AgentNames
	if nilNames.Name("a1") != "" || nilNames.Assign("a1", "x y") != "" {
		t.Fatal("nil AgentNames must be inert")
	}
}
