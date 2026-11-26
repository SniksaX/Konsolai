package commands

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/interaction/fake"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/ui"
)

// loadRunBlock makes /run see one fenced block that creates newfile.
func loadRunBlock(env *Env) {
	env.LoadHistory = func(context.Context, int) []histItem {
		return []histItem{{
			Msgs: []llm.Message{
				{Role: llm.RoleUser, Content: "q"},
				{Role: llm.RoleAssistant, Content: "```bash\ntouch newfile\n```\n"},
			},
		}}
	}
}

func TestRunConfirmsThroughInteractor(t *testing.T) {
	cases := []struct {
		name string
		answ interaction.Answer
		want int
	}{
		{"approve", interaction.Answer{Choice: interaction.ChoiceApprove}, 0},
		{"approve-all", interaction.Answer{Choice: interaction.ChoiceApproveAll}, 0},
		{"reject", interaction.Answer{Choice: interaction.ChoiceReject}, 3},
		{"quit", interaction.Answer{Choice: interaction.ChoiceQuit}, 3},
		{"cancelled", interaction.Answer{Cancelled: true}, 3},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env, out, errb := testEnv(t)
			loadRunBlock(env)
			port := fake.New(tc.answ)
			env.Interactor = port
			if code := runRun(context.Background(), env, nil); code != tc.want {
				t.Fatalf("exit %d, want %d; out=%q err=%q", code, tc.want, out.String(), errb.String())
			}
			q, asked := port.LastQuestion()
			if !asked {
				t.Fatal("the typed interactor was not asked")
			}
			if q.Kind != interaction.RunConfirm || q.Title == "" {
				t.Fatalf("question %+v", q)
			}
			_, statErr := os.Stat(filepath.Join(env.Cwd, "newfile"))
			if approved := tc.want == 0; approved && statErr != nil {
				t.Fatalf("an approved block did not run: %v", statErr)
			}
			if approved := tc.want == 0; !approved && statErr == nil {
				t.Fatal("a rejected block ran anyway")
			}
			if port.Resets() != 1 {
				t.Fatalf("resets %d, want one per invocation", port.Resets())
			}
		})
	}
}

func TestRunKeepsTheLegacyConfirmerFallback(t *testing.T) {
	env, _, _ := testEnv(t)
	loadRunBlock(env)
	env.Confirm = &scriptedLegacyConf{d: ui.Reject}
	if code := runRun(context.Background(), env, nil); code != 3 {
		t.Fatalf("legacy reject exit %d", code)
	}
}
