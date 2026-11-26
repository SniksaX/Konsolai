package agent

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
)

// charConfirm replays scripted decisions and records how the agent asks. It
// pins the Confirmer seam before the interaction refactor: which calls are
// normal, which are forced, and what the summary/preview carry.
type charConfirm struct {
	decisions []interaction.Decision
	normal    int
	forced    int
	lastNote  string
	lastPrev  string
}

func (c *charConfirm) next(note, preview string) interaction.Decision {
	c.lastNote, c.lastPrev = note, preview
	if len(c.decisions) == 0 {
		return interaction.Reject
	}
	d := c.decisions[0]
	c.decisions = c.decisions[1:]
	return d
}

func (c *charConfirm) Confirm(note, preview string) (interaction.Decision, string, error) {
	c.normal++
	return c.next(note, preview), "", nil
}

func (c *charConfirm) ConfirmForced(note, preview string) (interaction.Decision, string, error) {
	c.forced++
	return c.next(note, preview), "", nil
}

func TestIntegratorConfirmerApprovesPlan(t *testing.T) {
	conf := &charConfirm{decisions: []interaction.Decision{interaction.Approve}}
	root, _, err := setupCfg(t, []llm.Message{
		assistant(call("1", "propose_plan", `{"summary":"write a","steps":["write a.txt"],"files":["a.txt"]}`)),
		assistant(call("2", "write_file", `{"path":"a.txt","content":"hi"}`)),
		assistant(call("3", "finish", `{"summary":"done"}`)),
	}, conf, Config{RequirePlan: true})
	if err != nil {
		t.Fatal(err)
	}
	if conf.normal != 1 || conf.forced != 0 {
		t.Fatalf("normal=%d forced=%d", conf.normal, conf.forced)
	}
	if !strings.HasPrefix(conf.lastNote, "plan: ") {
		t.Fatalf("plan summary %q", conf.lastNote)
	}
	if strings.TrimSpace(conf.lastPrev) == "" {
		t.Fatal("plan preview is empty")
	}
	if b, err := os.ReadFile(filepath.Join(root, "a.txt")); err != nil || string(b) != "hi" {
		t.Fatalf("approved write: %q %v", b, err)
	}
}

func TestIntegratorConfirmerRejectsPlan(t *testing.T) {
	conf := &charConfirm{decisions: []interaction.Decision{interaction.Reject}}
	root, rep, err := setupCfg(t, []llm.Message{
		assistant(call("1", "propose_plan", `{"summary":"write a","steps":["write a.txt"],"files":["a.txt"]}`)),
		{Role: llm.RoleAssistant, Content: "ok"},
	}, conf, Config{RequirePlan: true})
	if err != nil {
		t.Fatal(err)
	}
	if conf.normal != 1 || conf.forced != 0 {
		t.Fatalf("normal=%d forced=%d", conf.normal, conf.forced)
	}
	if !strings.Contains(rep.lastTool().Content, "user rejected") {
		t.Fatalf("rejection result %q", rep.lastTool().Content)
	}
	if _, err := os.Stat(filepath.Join(root, "a.txt")); err == nil {
		t.Fatal("rejected plan still wrote a.txt")
	}
}

func TestIntegratorConfirmerQuitAborts(t *testing.T) {
	conf := &charConfirm{decisions: []interaction.Decision{interaction.Quit}}
	_, _, err := setupCfg(t, []llm.Message{
		assistant(call("1", "propose_plan", `{"summary":"write a","steps":["write a.txt"],"files":["a.txt"]}`)),
	}, conf, Config{RequirePlan: true})
	if !errors.Is(err, ErrAborted) {
		t.Fatalf("want ErrAborted, got %v", err)
	}
	if conf.normal != 1 {
		t.Fatalf("normal=%d", conf.normal)
	}
}

func TestIntegratorConfirmerApproveAllCoversOutsideCommand(t *testing.T) {
	var out bytes.Buffer
	conf := &charConfirm{decisions: []interaction.Decision{interaction.ApproveAll}}
	_, _, err := setupCfg(t, []llm.Message{
		assistant(call("1", "propose_plan", `{"summary":"write a","steps":["write a.txt"],"files":["a.txt"]}`)),
		assistant(call("2", "write_file", `{"path":"a.txt","content":"hi"}`)),
		assistant(call("3", "run_shell", `{"cmd":"touch outside.txt"}`)),
		assistant(call("4", "finish", `{"summary":"done"}`)),
	}, conf, Config{RequirePlan: true, Out: &out})
	if err != nil {
		t.Fatal(err)
	}
	if conf.normal != 1 || conf.forced != 0 {
		t.Fatalf("approve-all should cover the later command: normal=%d forced=%d", conf.normal, conf.forced)
	}
	if !strings.Contains(out.String(), "(outside plan, approved by a)") {
		t.Fatalf("outside-plan approval note missing: %q", out.String())
	}
}

func TestIntegratorConfirmerOutsideFileStillForced(t *testing.T) {
	conf := &charConfirm{decisions: []interaction.Decision{interaction.ApproveAll, interaction.Approve}}
	_, _, err := setupCfg(t, []llm.Message{
		assistant(call("1", "propose_plan", `{"summary":"write a","steps":["write a.txt"],"files":["a.txt"]}`)),
		assistant(call("2", "write_file", `{"path":"b.txt","content":"x"}`)),
		assistant(call("3", "finish", `{"summary":"done"}`)),
	}, conf, Config{RequirePlan: true})
	if err != nil {
		t.Fatal(err)
	}
	if conf.normal != 1 || conf.forced != 1 {
		t.Fatalf("outside plan file must use the forced ask: normal=%d forced=%d", conf.normal, conf.forced)
	}
}
