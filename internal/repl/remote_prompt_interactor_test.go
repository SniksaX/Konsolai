package repl

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/interaction/fake"
	"github.com/SniksaX/Konsolai/internal/ui"
)

// TestRemotePromptFromInteractor pins the mapping from the typed answer to the
// config gate's bool: yes approves, no and a cancelled question decline, and a
// prompt failure stays an error.
func TestRemotePromptFromInteractor(t *testing.T) {
	cases := []struct {
		name    string
		step    fake.Step
		want    bool
		wantErr error
	}{
		{"yes", fake.Step{Answer: interaction.Answer{Choice: interaction.ChoiceYes}}, true, nil},
		{"approve", fake.Step{Answer: interaction.Answer{Choice: interaction.ChoiceApprove}}, true, nil},
		{"no", fake.Step{Answer: interaction.Answer{Choice: interaction.ChoiceNo}}, false, nil},
		{"reject", fake.Step{Answer: interaction.Answer{Choice: interaction.ChoiceReject}}, false, nil},
		{"cancelled", fake.Step{Answer: interaction.Answer{Cancelled: true}}, false, nil},
		{"error", fake.Step{Error: errors.New("boom")}, false, errors.New("boom")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := fake.NewSteps(tc.step)
			ok, err := remotePromptFromInteractor(context.Background(), f, "example.test")
			if ok != tc.want {
				t.Fatalf("ok %v want %v", ok, tc.want)
			}
			if tc.wantErr != nil {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr.Error()) {
					t.Fatalf("error %v", err)
				}
			} else if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			q, asked := f.LastQuestion()
			if !asked || q.Kind != interaction.RemoteConfirm || q.Subject() != "example.test" {
				t.Fatalf("question %+v", q)
			}
		})
	}
}

// TestPromptLineFromEditorMapsCancellation keeps Ctrl+C and Ctrl+D a cancelled
// prompt for the terminal interactor, not a prompt failure.
func TestPromptLineFromEditorMapsCancellation(t *testing.T) {
	cases := []struct {
		name     string
		line     string
		err      error
		wantLine string
		wantErr  error
	}{
		{"line", "y", nil, "y", nil},
		{"interrupt", "", ErrInterrupt, "", context.Canceled},
		{"eof", "", ErrEOF, "", context.Canceled},
		{"io-eof", "", io.EOF, "", context.Canceled},
		{"failure", "", errors.New("boom"), "", errors.New("boom")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			read := promptLineFromEditor(func(context.Context, string) (string, error) {
				return tc.line, tc.err
			})
			line, err := read(context.Background(), "prompt")
			if line != tc.wantLine {
				t.Fatalf("line %q want %q", line, tc.wantLine)
			}
			if tc.wantErr == nil && err != nil {
				t.Fatalf("error %v", err)
			}
			if tc.wantErr != nil {
				if err == nil {
					t.Fatalf("want error %v", tc.wantErr)
				}
				if errors.Is(tc.wantErr, context.Canceled) {
					if !errors.Is(err, context.Canceled) {
						t.Fatalf("error %v want context.Canceled", err)
					}
					return
				}
				if !strings.Contains(err.Error(), tc.wantErr.Error()) {
					t.Fatalf("error %v", err)
				}
			}
		})
	}
}

// TestInstallEditorPromptReaderInstallsAndRestores keeps the ui hook scoped to
// the REPL run.
func TestInstallEditorPromptReaderInstallsAndRestores(t *testing.T) {
	ui.SetPromptLineReader(nil)
	t.Cleanup(func() { ui.SetPromptLineReader(nil) })
	read := func(context.Context, string) (string, error) { return "line", nil }
	restore := installEditorPromptReader(read)
	if ui.PromptLineFromEditor() == nil {
		t.Fatal("hook not installed")
	}
	if line, err := ui.PromptLineFromEditor()(context.Background(), "p"); err != nil || line != "line" {
		t.Fatalf("%q %v", line, err)
	}
	restore()
	if ui.PromptLineFromEditor() != nil {
		t.Fatal("hook not restored")
	}
}

// TestWireRemotePromptUsesInteractor drives the real config remote gate through
// the typed prompt, and checks yes/no/cancel/error mapping end to end.
func TestWireRemotePromptUsesInteractor(t *testing.T) {
	prof := config.Builtin()
	prof.Models["rm"] = config.Model{Endpoint: "http://192.0.2.1:1/v1", Model: "rm"}
	cleanup := func() {
		config.ResetRemoteState()
		config.SetRemotePrompt(nil)
		config.SetRemoteInteractive(nil)
		config.SetRemoteGateHooks(nil, nil)
	}
	cleanup()
	t.Cleanup(cleanup)

	cases := []struct {
		name    string
		step    fake.Step
		wantErr string
	}{
		{"yes", fake.Step{Answer: interaction.Answer{Choice: interaction.ChoiceYes}}, ""},
		{"no", fake.Step{Answer: interaction.Answer{Choice: interaction.ChoiceNo}}, "declined"},
		{"cancelled", fake.Step{Answer: interaction.Answer{Cancelled: true}}, "declined"},
		{"error", fake.Step{Error: errors.New("boom")}, "remote confirmation: boom"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cleanup()
			config.SetRemoteInteractive(func() bool { return true })
			f := fake.NewSteps(tc.step)
			restore := wireRemotePrompt(f)
			defer restore()
			err := prof.RemoteCallPolicy("main", "rm", false)()
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("error %v", err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error %v, want %q", err, tc.wantErr)
			}
			q, asked := f.LastQuestion()
			if !asked || q.Kind != interaction.RemoteConfirm {
				t.Fatalf("gate did not ask the typed question: %+v", q)
			}
		})
	}
}
