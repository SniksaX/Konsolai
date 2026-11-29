package interaction_test

import (
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/interaction"
)

func TestRunWrittenFileQuestionIsNeverAutoAnswered(t *testing.T) {
	q := interaction.RunWrittenFileQuestion("scripts/run.sh", "./scripts/run.sh")
	if q.Kind != interaction.RunWrittenFile {
		t.Fatalf("kind %v", q.Kind)
	}
	if !strings.Contains(q.Title, "scripts/run.sh") || !strings.Contains(q.Title, "written earlier in this turn") {
		t.Fatalf("title %q", q.Title)
	}
	if !q.NeverAutoAnswered() {
		t.Fatal("RunWrittenFile must be never-auto-answerable")
	}
	if !interaction.SensitiveWriteQuestion("x", "y").NeverAutoAnswered() {
		t.Fatal("SensitiveWrite must stay never-auto-answerable")
	}
	if interaction.PlanApprovalQuestion("p", "").NeverAutoAnswered() {
		t.Fatal("plan must stay auto-answerable")
	}
}
