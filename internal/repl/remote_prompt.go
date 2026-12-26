package repl

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/turn"
	"github.com/SniksaX/Konsolai/internal/ui"
)

// remotePromptText is the remote gate question. It mirrors the one-shot
// prompt in config so both paths read the same.
func remotePromptText(host string) string {
	return fmt.Sprintf("this sends your prompts and file contents to %s [y/N]: ", host)
}

// remoteReply classifies one prompt line: yes, no, or invalid (the prompt is
// asked again once, never treated as a decline).
func remoteReply(line string) (yes, valid bool) {
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes":
		return true, true
	case "n", "no":
		return false, true
	}
	return false, false
}

// remoteAnswer is the historical helper: true only for an explicit yes.
func remoteAnswer(line string) bool {
	yes, valid := remoteReply(line)
	return yes && valid
}

// remotePromptFromInteractor answers the remote gate through the typed seam.
// A cancelled question is a decline with no error, exactly like Ctrl+C or EOF
// on the old editor prompt; a prompt failure is returned as an error.
func remotePromptFromInteractor(ctx context.Context, i interaction.Interactor, host string) (bool, error) {
	ans, err := i.Ask(ctx, interaction.RemoteQuestion(host, config.Runtime().Remote().Pictures(host)))
	if err != nil {
		return false, err
	}
	return ans.Decision() == interaction.Approve, nil
}

// promptLineFromEditor adapts the REPL editor to ui.PromptLineReader. The REPL
// editor reports Ctrl+C and Ctrl+D as its own errors; the terminal interactor
// only needs to know that the user cancelled.
func promptLineFromEditor(read func(ctx context.Context, prompt string) (string, error)) ui.PromptLineReader {
	return func(ctx context.Context, prompt string) (string, error) {
		line, err := read(ctx, prompt)
		if err != nil {
			if errors.Is(err, ErrInterrupt) || errors.Is(err, ErrEOF) || errors.Is(err, io.EOF) {
				return "", context.Canceled
			}
			return "", err
		}
		return line, nil
	}
}

// wireRemotePrompt routes the remote y/n question through the interactor. The
// returned func puts the one-shot prompt back when the REPL exits.
func wireRemotePrompt(i interaction.Interactor) (restore func()) {
	if i == nil {
		return func() {}
	}
	config.SetRemotePrompt(func(host string) (bool, error) {
		return remotePromptFromInteractor(context.Background(), i, host)
	})
	return func() { config.SetRemotePrompt(nil) }
}

// notePrivatePrompt reports the question about a private MCP server, which has a
// prompt of its own here, with the other questions of the turn.
func notePrivatePrompt(r *turn.Runner, i *ui.Interactor) {
	ask := r.MCPPrivateConfirm
	if ask == nil {
		return
	}
	r.MCPPrivateConfirm = func(server string) (bool, error) {
		start := time.Now()
		ok, err := ask(server)
		a := interaction.Answer{Choice: interaction.ChoiceNo}
		if ok {
			a.Choice = interaction.ChoiceYes
		}
		i.Note(interaction.MCPPrivateQuestion(server), start, a, err)
		return ok, err
	}
}

// answerReader reads the answer to a question through the editor. A folded paste
// comes back as its text.
func answerReader(rd LineReader, pastes *PasteStore) func(ctx context.Context, prompt string) (string, error) {
	read := rd.ReadLine
	if a, ok := rd.(interface {
		ReadAnswer(ctx context.Context, prompt string) (string, error)
	}); ok {
		read = a.ReadAnswer
	}
	return func(ctx context.Context, prompt string) (string, error) {
		line, err := read(ctx, prompt)
		return pastes.Expand(line), err
	}
}

// installEditorPromptReader lets the terminal interactor use the REPL editor
// for its line questions. The returned func removes the hook on exit.
func installEditorPromptReader(read func(ctx context.Context, prompt string) (string, error)) (restore func()) {
	ui.SetPromptLineReader(promptLineFromEditor(read))
	return func() { ui.SetPromptLineReader(nil) }
}
