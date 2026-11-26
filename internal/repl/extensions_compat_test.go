package repl_test

// Compile-time guard for the optional extension hooks. A core or frontend
// extension compiles against these exported signatures, so Batch 1 must not
// change them. This is an external test package: it sees only the exported
// surface of internal/commands and internal/repl.

import (
	"context"
	"errors"
	"testing"

	"github.com/SniksaX/Konsolai/internal/commands"
	"github.com/SniksaX/Konsolai/internal/repl"
)

// fakeMode stands in for every optional input-mode capability.
type fakeMode struct{}

func (fakeMode) Label() string                                       { return "compat" }
func (fakeMode) Active() bool                                        { return false }
func (fakeMode) Handle(context.Context, *commands.Env, string) error { return nil }
func (fakeMode) Claim(string) (bool, error)                          { return false, nil }
func (fakeMode) Mentions(string) []commands.Choice                   { return nil }
func (fakeMode) Commands() []commands.Choice                         { return nil }

// fakeEditor is the editor a frontend supplies to the line-reader hook.
type fakeEditor struct{}

func (fakeEditor) ReadLine(context.Context, string) (string, error) { return "", nil }
func (fakeEditor) Close() error                                     { return nil }

var (
	// Extra command registration.
	_ func(commands.Command) = commands.RegisterExtra

	// Input mode registration and lookup.
	_ func(string, commands.InputMode)                                       = commands.RegisterInputMode
	_ func() (string, commands.InputMode)                                    = commands.ActiveInputMode
	_ commands.InputMode                                                     = fakeMode{}
	_ func(commands.InputMode) string                                        = commands.InputMode.Label
	_ func(commands.InputMode) bool                                          = commands.InputMode.Active
	_ func(commands.InputMode, context.Context, *commands.Env, string) error = commands.InputMode.Handle

	// Optional input-mode capabilities.
	_ commands.Claimer                                         = fakeMode{}
	_ func(commands.Claimer, string) (bool, error)             = commands.Claimer.Claim
	_ commands.MentionProvider                                 = fakeMode{}
	_ func(commands.MentionProvider, string) []commands.Choice = commands.MentionProvider.Mentions
	_ commands.CommandProvider                                 = fakeMode{}
	_ func(commands.CommandProvider) []commands.Choice         = commands.CommandProvider.Commands

	// Editor line reader installed by the terminal frontend.
	_ commands.LineReader                           = func(context.Context, string) (string, error) { return "", nil }
	_ func(commands.LineReader)                     = commands.SetEditorLineReader
	_ func(context.Context, string) (string, error) = commands.ReadLineFromEditor
	_ error                                         = commands.ErrNoEditor

	// The editor a frontend implements and the REPL config field it fills.
	_ repl.LineReader                                                = fakeEditor{}
	_ func(repl.LineReader, context.Context, string) (string, error) = repl.LineReader.ReadLine
	_ func(repl.LineReader) error                                    = repl.LineReader.Close
	_ repl.Config                                                    = repl.Config{Reader: fakeEditor{}}
)

// fakeCommand fills every field of the extra-command hook.
func fakeCommand() commands.Command {
	return commands.Command{
		Name:    "compat-probe",
		Aliases: []string{"compat-probe-alias"},
		Usage:   "compat-probe",
		Summary: "pin the extension hook surface",
		Example: "/compat-probe",
		Args:    []commands.Arg{{Name: "arg", Help: "an argument", Required: false}},
		Tree: func(*commands.Env) []commands.Choice {
			return []commands.Choice{{Value: "value", Description: "a row", Terminal: true}}
		},
		ReplOnly: false,
		Run:      func(context.Context, *commands.Env, []string) int { return 0 },
	}
}

func TestExtensionHooks(t *testing.T) {
	cmd := fakeCommand()
	if cmd.Name != "compat-probe" || cmd.Tree == nil || cmd.Run == nil {
		t.Fatal("the extra-command hook lost a field")
	}
	if rows := cmd.Tree(nil); len(rows) != 1 || rows[0].Value != "value" || !rows[0].Terminal {
		t.Fatalf("the command tree lost a field: %+v", rows)
	}

	var mode commands.InputMode = fakeMode{}
	if mode.Label() != "compat" || mode.Active() {
		t.Fatalf("mode label %q active %v", mode.Label(), mode.Active())
	}
	if err := mode.Handle(context.Background(), nil, "line"); err != nil {
		t.Fatalf("handle: %v", err)
	}
	if handled, err := mode.(commands.Claimer).Claim("line"); handled || err != nil {
		t.Fatalf("claim handled=%v err=%v", handled, err)
	}
	if rows := mode.(commands.MentionProvider).Mentions("prefix"); rows != nil {
		t.Fatalf("mentions must be empty: %+v", rows)
	}
	if rows := mode.(commands.CommandProvider).Commands(); rows != nil {
		t.Fatalf("commands must be empty: %+v", rows)
	}

	reader := commands.LineReader(func(context.Context, string) (string, error) {
		return "", commands.ErrNoEditor
	})
	if _, err := reader(context.Background(), "prompt"); !errors.Is(err, commands.ErrNoEditor) {
		t.Fatalf("editor reader: %v", err)
	}

	var editor repl.LineReader = fakeEditor{}
	if line, err := editor.ReadLine(context.Background(), "prompt"); line != "" || err != nil {
		t.Fatalf("frontend editor read %q %v", line, err)
	}
	if err := editor.Close(); err != nil {
		t.Fatalf("frontend editor close: %v", err)
	}
}
