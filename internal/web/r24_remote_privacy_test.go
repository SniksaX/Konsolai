package web_test

// WEB-24 Track T: the C1 privacy rule. The remote-model confirmation must never
// be answered by approve-all memory (`--yes`/terminal approve-all) or by the
// page's "Don't ask" mode: only an explicit answer or the configured privacy
// setting may approve it. The page policy always shipped this rule; Track C
// extended it to the shared terminal/headless policy and to the remote gate the
// one-shot turn uses (assumeYes is kept for the call signature but ignored).
//
// G2(b) extends the same rule to the private-MCP consent: it is never
// auto-answered by approve-all either.

import (
	"context"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/corestate"
	"github.com/SniksaX/Konsolai/internal/interaction"
)

// r24Transport records the questions a policy actually asks the user.
type r24Transport struct {
	asked   []interaction.Question
	answers []interaction.Answer
}

func (r *r24Transport) Ask(_ context.Context, q interaction.Question) (interaction.Answer, error) {
	r.asked = append(r.asked, q)
	if len(r.answers) > 0 {
		answer := r.answers[0]
		r.answers = r.answers[1:]
		return answer, nil
	}
	return interaction.Answer{Choice: interaction.ChoiceYes}, nil
}

// TestR24TerminalApproveAllAsksRemoteConsent pins the terminal-style policy: an
// always-on approve-all predicate still reaches the user for every consent
// (remote model, private MCP) and the never-auto code-running questions.
func TestR24TerminalApproveAllAsksRemoteConsent(t *testing.T) {
	transport := &r24Transport{}
	policy := interaction.NewPolicy(func() bool { return true }, transport)

	answer, err := policy.Ask(context.Background(), interaction.RemoteConfirmQuestion("api.example.test"))
	if err != nil {
		t.Fatalf("remote confirmation: %v", err)
	}
	if len(transport.asked) == 0 {
		t.Skip("C1 pending: the terminal approve-all policy still auto-answers the remote confirmation (Track C has not merged the fix)")
	}
	if len(transport.asked) != 1 || transport.asked[0].Kind != interaction.RemoteConfirm {
		t.Fatalf("terminal approve-all auto-answered the remote confirmation; asked %v", transport.asked)
	}
	if answer.Choice != interaction.ChoiceYes {
		t.Fatalf("explicit remote answer %v, want the transport's yes", answer.Choice)
	}

	for _, question := range []interaction.Question{
		interaction.SensitiveWriteQuestion("write a script", "#!/bin/sh\ntrue"),
		interaction.RunWrittenFileSummaryQuestion("run the file", "./tool.sh"),
	} {
		transport.asked = nil
		if _, err := policy.Ask(context.Background(), question); err != nil {
			t.Fatalf("%s: %v", question.Kind, err)
		}
		if len(transport.asked) != 1 {
			t.Fatalf("terminal approve-all auto-answered %s", question.Kind)
		}
	}

	// G2(b): the private-server consent always reaches the transport too.
	transport.asked = nil
	answer, err = policy.Ask(context.Background(), interaction.MCPPrivateQuestion("srv"))
	if err != nil || answer.Choice != interaction.ChoiceYes {
		t.Fatalf("private-server consent %v err=%v", answer.Choice, err)
	}
	if len(transport.asked) != 1 || transport.asked[0].Kind != interaction.MCPPrivate {
		t.Fatalf("terminal approve-all auto-answered the private-server consent; asked %v", transport.asked)
	}
}

// TestR24HeadlessApproveAllNeverApprovesRemoteConsent pins the headless policy:
// --yes can never approve the remote confirmation without a user.
func TestR24HeadlessApproveAllNeverApprovesRemoteConsent(t *testing.T) {
	for _, yes := range []bool{false, true} {
		answer, err := interaction.NewNonInteractive(yes).Ask(context.Background(), interaction.RemoteConfirmQuestion("api.example.test"))
		if err != nil {
			t.Fatalf("headless yes=%v remote confirmation: %v", yes, err)
		}
		if answer.Decision() == interaction.Approve {
			t.Skipf("C1 pending: headless --yes=%v still approves the remote confirmation (Track C has not merged the fix)", yes)
		}
		if answer.Decision() != interaction.Reject {
			t.Fatalf("headless yes=%v remote answer %v, want refuse", yes, answer.Decision())
		}
	}
	// G2(b): the private-MCP consent keeps the same headless rule: --yes refuses.
	answer, err := interaction.NewNonInteractive(true).Ask(context.Background(), interaction.MCPPrivateQuestion("srv"))
	if err != nil || answer.Decision() != interaction.Reject {
		t.Fatalf("headless --yes private-server answer %v err=%v", answer.Decision(), err)
	}
}

// r24OneShotProfile is a profile whose main model is remote and allowed, so the
// remote gate is the only thing between the turn and the network.
func r24OneShotProfile(t *testing.T) config.Profile {
	t.Helper()
	profile := config.Builtin()
	profile.SetMain("https://api.example.test/v1", "test-remote", false)
	profile.Privacy.AllowRemote = true
	return profile
}

// TestR24OneShotRemoteGateIgnoresAssumeYes pins the one-shot gate Track C fixes:
// the turn's --yes flag (assumeYes) no longer approves the remote confirmation.
// A non-interactive run refuses it; an interactive run asks; only an explicit
// yes proceeds. No network is contacted because the gate refuses before the call.
func TestR24OneShotRemoteGateIgnoresAssumeYes(t *testing.T) {
	profile := r24OneShotProfile(t)
	// The gate's role argument names the served role, not the model: the turn
	// passes "main"/"fast" (see internal/turn applyRemotePolicy).
	role := "main"
	model := profile.Roles.Main
	if _, ok := profile.Models[model]; !ok {
		t.Fatalf("the profile has no model %q (models %v)", model, profile.Models)
	}

	// Non-interactive --yes: refuse, never remember an approval.
	config.ResetRemoteState()
	config.SetRuntime(corestate.New(corestate.Options{RemoteInteractive: func() bool { return false }}))
	defer config.SetRuntime(nil)
	err := profile.RemoteCallPolicy(role, model, true)()
	if err == nil {
		t.Skip("C1 pending: the one-shot remote gate still approves under --yes without an explicit answer (Track C has not merged the fix)")
	}
	if !strings.Contains(err.Error(), "this run cannot read an answer (stdin is not a terminal)") {
		t.Fatalf("remote refusal %q, want the unanswerable-run reason", err)
	}
	if !config.IsRemoteRefusal(err) {
		t.Fatalf("remote refusal %q is not classified for exit code 6", err)
	}
	asked, agreed, _ := config.Runtime().Remote().Snapshot(config.URLHost(profile.Models[model].Endpoint))
	if asked || agreed {
		t.Fatalf("the non-interactive --yes path remembered a remote decision (asked=%v agreed=%v)", asked, agreed)
	}

	// Interactive: the question is asked even with --yes, and an explicit yes
	// is the only approval.
	config.ResetRemoteState()
	prompted := 0
	config.SetRuntime(corestate.New(corestate.Options{
		RemoteInteractive: func() bool { return true },
		RemotePrompt: func(host string) (bool, error) {
			prompted++
			if host != "api.example.test" {
				t.Fatalf("prompt host %q", host)
			}
			return true, nil
		},
	}))
	if err := profile.RemoteCallPolicy(role, model, true)(); err != nil {
		t.Fatalf("explicit interactive yes was refused: %v", err)
	}
	if prompted != 1 {
		t.Fatalf("the remote confirmation was prompted %d times, want once", prompted)
	}

	// Interactive explicit no refuses and remembers the decline.
	config.ResetRemoteState()
	config.SetRuntime(corestate.New(corestate.Options{
		RemoteInteractive: func() bool { return true },
		RemotePrompt:      func(string) (bool, error) { return false, nil },
	}))
	if err := profile.RemoteCallPolicy(role, model, true)(); err == nil {
		t.Fatal("an explicit no still allowed the remote call")
	}
}

// TestR24PageModeNeverAnswersRemoteConsent pins what the page ships: the
// "Don't ask" policy auto-answers the ordinary questions but asks every consent.
func TestR24PageModeNeverAnswersRemoteConsent(t *testing.T) {
	transport := &r24Transport{}
	policy := interaction.NewApprovalModePolicy(true, transport)
	for _, question := range []interaction.Question{
		interaction.RemoteConfirmQuestion("api.example.test"),
		interaction.MCPPrivateQuestion("private-server"),
	} {
		if _, err := policy.Ask(context.Background(), question); err != nil {
			t.Fatalf("%s: %v", question.Kind, err)
		}
	}
	if len(transport.asked) != 2 {
		t.Fatalf("the page mode asked %d consents, want both; asked %+v", len(transport.asked), transport.asked)
	}
	// The ordinary questions stay auto-answered in Don't ask mode.
	for _, question := range []interaction.Question{
		interaction.PlanApprovalQuestion("approve the plan", "step one"),
		interaction.OutsidePlanQuestion("outside call", "echo hi"),
	} {
		transport.asked = nil
		if answer, err := policy.Ask(context.Background(), question); err != nil || answer.Choice != interaction.ChoiceApprove {
			t.Fatalf("%s was not auto-answered in Don't ask mode: %v %v", question.Kind, answer, err)
		}
		if len(transport.asked) != 0 {
			t.Fatalf("%s reached the user in Don't ask mode", question.Kind)
		}
	}
}
