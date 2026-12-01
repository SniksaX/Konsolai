package interaction_test

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/interaction/fake"
	"github.com/SniksaX/Konsolai/internal/ui"
	"github.com/SniksaX/Konsolai/internal/web"
)

// TestRunWrittenFileQuestionNeverAutoAnswered is the conformance sweep for the
// second never-auto-answerable question: every implementation must ask it.
func TestRunWrittenFileQuestionNeverAutoAnswered(t *testing.T) {
	q := interaction.RunWrittenFileQuestion("scripts/run.sh", "./scripts/run.sh")
	t.Run("non-interactive yes refuses", func(t *testing.T) {
		ans, err := interaction.NewNonInteractive(true).Ask(context.Background(), q)
		if err != nil || ans.Decision() != interaction.Reject {
			t.Fatalf("non-interactive --yes answered %v %v", ans.Decision(), err)
		}
	})
	t.Run("fake is asked", func(t *testing.T) {
		f := fake.New()
		if _, err := f.Ask(context.Background(), q); !errors.Is(err, fake.ErrExhausted) {
			t.Fatalf("unscripted fake answered: %v", err)
		}
		if last, ok := f.LastQuestion(); !ok || last.Kind != interaction.RunWrittenFile {
			t.Fatalf("fake question %v %v", last.Kind, ok)
		}
	})
	t.Run("prompter auto-approve still asks", func(t *testing.T) {
		reads := keys(t, "n")
		var out bytes.Buffer
		p := ui.NewPrompter(&out, true)
		d, _, err := p.ConfirmRunWritten(q.Title, q.Detail)
		if err != nil || d != ui.Reject {
			t.Fatalf("prompter auto answered %v %v", d, err)
		}
		if *reads == 0 {
			t.Fatal("prompter auto-approve skipped the key read")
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
		if !bytes.Contains(out.Bytes(), []byte("written earlier in this turn")) {
			t.Fatalf("interactor prompt missing: %q", out.String())
		}
	})
	t.Run("interactor approve-all still asks", func(t *testing.T) {
		var out bytes.Buffer
		in := ui.NewInteractor(ui.InteractorOptions{Out: &out})
		keys(t, "an")
		if _, err := in.Ask(context.Background(), interaction.PlanApprovalQuestion("plan", "")); err != nil {
			t.Fatal(err)
		}
		ans, err := in.Ask(context.Background(), q)
		if err != nil || ans.Decision() != interaction.Reject {
			t.Fatalf("interactor approve-all answered %v %v", ans.Decision(), err)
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
			t.Fatalf("web interactor auto-answered run-written %v %v", ans.Decision(), err)
		}
		if last, ok := f.LastQuestion(); !ok || last.Kind != interaction.RunWrittenFile {
			t.Fatalf("web interactor skipped the run-written question: %v %v", last.Kind, ok)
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
			t.Fatalf("web interactor approve-all answered run-written %v %v", ans.Decision(), err)
		}
		asked := f.Questions()
		if len(asked) != 2 || asked[1].Kind != interaction.RunWrittenFile {
			t.Fatalf("web interactor questions %v", asked)
		}
	})
}
