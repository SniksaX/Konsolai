package interaction_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/interaction/fake"
	"github.com/SniksaX/Konsolai/internal/ui"
	"github.com/SniksaX/Konsolai/internal/web"
)

// keys installs a byte stream as the process key reader and counts reads.
func keys(t *testing.T, s string) (reads *int) {
	t.Helper()
	n := 0
	r := strings.NewReader(s)
	ui.SetKeyReader(func() (byte, error) {
		n++
		b, err := r.ReadByte()
		if err != nil {
			return 0, io.EOF
		}
		return b, nil
	})
	t.Cleanup(func() { ui.SetKeyReader(nil) })
	return &n
}

// TestSensitiveWriteQuestionIsNeverAutoAnswered is the conformance sweep: every
// frontend implementation must ask the code-running write and none may answer
// it from approve-all or auto-approve state.
func TestSensitiveWriteQuestionIsNeverAutoAnswered(t *testing.T) {
	q := interaction.SensitiveWriteQuestion("runs code later: write scripts/x.sh (2 B, new)", "this file runs code later: scripts/ at the project root")
	if !q.NeverAutoAnswered() {
		t.Fatal("SensitiveWriteQuestion must be never-auto-answerable")
	}
	if interaction.PlanApprovalQuestion("plan", "").NeverAutoAnswered() {
		t.Fatal("plan approval must stay auto-answerable")
	}

	t.Run("non-interactive with yes refuses", func(t *testing.T) {
		ans, err := interaction.NewNonInteractive(true).Ask(context.Background(), q)
		if err != nil || ans.Decision() != interaction.Reject {
			t.Fatalf("non-interactive --yes answered %v %v", ans.Decision(), err)
		}
	})
	t.Run("non-interactive without yes refuses", func(t *testing.T) {
		ans, err := interaction.NewNonInteractive(false).Ask(context.Background(), q)
		if err != nil || ans.Decision() != interaction.Reject {
			t.Fatalf("non-interactive answered %v %v", ans.Decision(), err)
		}
	})
	t.Run("scripted fake is asked", func(t *testing.T) {
		f := fake.New()
		if _, err := f.Ask(context.Background(), q); !errors.Is(err, fake.ErrExhausted) {
			t.Fatalf("unscripted fake answered without a question: %v", err)
		}
		if last, ok := f.LastQuestion(); !ok || last.Kind != interaction.SensitiveWrite {
			t.Fatalf("fake question %v %v", last.Kind, ok)
		}
		f2 := fake.New(interaction.Answer{Choice: interaction.ChoiceApprove})
		if _, err := f2.Ask(context.Background(), q); err != nil {
			t.Fatal(err)
		}
		if last, ok := f2.LastQuestion(); !ok || last.Kind != interaction.SensitiveWrite {
			t.Fatalf("fake question %v %v", last.Kind, ok)
		}
	})
	t.Run("prompter auto-approve still asks", func(t *testing.T) {
		reads := keys(t, "n")
		var out bytes.Buffer
		p := ui.NewPrompter(&out, true)
		d, _, err := p.ConfirmSensitive(q.Title, q.Detail)
		if err != nil || d != ui.Reject {
			t.Fatalf("prompter auto answered %v %v", d, err)
		}
		if *reads == 0 {
			t.Fatal("prompter auto-approve skipped the key read")
		}
	})
	t.Run("prompter approve-all still asks", func(t *testing.T) {
		var out bytes.Buffer
		p := ui.NewPrompter(&out, false)
		keys(t, "an")
		if d, _, err := p.Confirm("plan", ""); err != nil || d != ui.ApproveAll {
			t.Fatalf("approve-all prompt %v %v", d, err)
		}
		if d, _, err := p.ConfirmSensitive(q.Title, q.Detail); err != nil || d != ui.Reject {
			t.Fatalf("prompter approve-all answered sensitive %v %v", d, err)
		}
		if !strings.Contains(out.String(), "runs code later") {
			t.Fatalf("sensitive prompt missing: %q", out.String())
		}
	})
	t.Run("interactor auto-approve still asks", func(t *testing.T) {
		reads := keys(t, "n")
		var out bytes.Buffer
		in := ui.NewInteractor(ui.InteractorOptions{Out: &out, AutoApprove: func() bool { return true }})
		ans, err := in.Ask(context.Background(), q)
		if err != nil || ans.Decision() != interaction.Reject {
			t.Fatalf("interactor auto answered %v %v", ans.Decision(), err)
		}
		if *reads == 0 {
			t.Fatal("interactor auto-approve skipped the key read")
		}
	})
	t.Run("interactor approve-all still asks", func(t *testing.T) {
		var out bytes.Buffer
		in := ui.NewInteractor(ui.InteractorOptions{Out: &out})
		keys(t, "an")
		plan, err := in.Ask(context.Background(), interaction.PlanApprovalQuestion("plan", ""))
		if err != nil || plan.Decision() != interaction.ApproveAll {
			t.Fatalf("approve-all %v %v", plan.Decision(), err)
		}
		ans, err := in.Ask(context.Background(), q)
		if err != nil || ans.Decision() != interaction.Reject {
			t.Fatalf("interactor approve-all answered sensitive %v %v", ans.Decision(), err)
		}
		if !strings.Contains(out.String(), "runs code later") {
			t.Fatalf("sensitive prompt missing: %q", out.String())
		}
	})
	t.Run("interactor sensitive confirmer", func(t *testing.T) {
		keys(t, "y")
		var out bytes.Buffer
		in := ui.NewInteractor(ui.InteractorOptions{Out: &out})
		d, _, err := in.ConfirmSensitive(q.Title, q.Detail)
		if err != nil || d != interaction.Approve {
			t.Fatalf("sensitive confirmer %v %v", d, err)
		}
	})
	t.Run("web interactor auto-approve still asks", func(t *testing.T) {
		f := fake.New(interaction.Answer{Choice: interaction.ChoiceReject})
		ask := web.NewInteractor(func() bool { return true }, f)
		if ans, err := ask.Ask(context.Background(), interaction.PlanApprovalQuestion("plan", "")); err != nil || ans.Decision() != interaction.Approve {
			t.Fatalf("web auto-approve plan answer %v %v", ans.Decision(), err)
		}
		if len(f.Questions()) != 0 {
			t.Fatalf("web interactor asked an auto-approved plan question: %v", f.Questions())
		}
		ans, err := ask.Ask(context.Background(), q)
		if err != nil || ans.Decision() != interaction.Reject {
			t.Fatalf("web interactor auto-answered sensitive %v %v", ans.Decision(), err)
		}
		if last, ok := f.LastQuestion(); !ok || last.Kind != interaction.SensitiveWrite {
			t.Fatalf("web interactor skipped the sensitive question: %v %v", last.Kind, ok)
		}
	})
	t.Run("web interactor approve-all still asks", func(t *testing.T) {
		f := fake.New(
			interaction.Answer{Choice: interaction.ChoiceApproveAll},
			interaction.Answer{Choice: interaction.ChoiceReject},
		)
		ask := web.NewInteractor(nil, f)
		if _, err := ask.Ask(context.Background(), interaction.PlanApprovalQuestion("plan", "")); err != nil {
			t.Fatal(err)
		}
		ans, err := ask.Ask(context.Background(), q)
		if err != nil || ans.Decision() != interaction.Reject {
			t.Fatalf("web interactor approve-all answered sensitive %v %v", ans.Decision(), err)
		}
		asked := f.Questions()
		if len(asked) != 2 || asked[1].Kind != interaction.SensitiveWrite {
			t.Fatalf("web interactor questions %v", asked)
		}
	})
}
