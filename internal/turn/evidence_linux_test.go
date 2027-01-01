package turn

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/sandbox"
)

// These turns test what the last question and the exit code say about a check.

// untilTheLimit only reads after calls, until the step limit.
func untilTheLimit(calls ...llm.Message) []llm.Message {
	for i := range 200 {
		calls = append(calls, sh(fmt.Sprint("r", i), fmt.Sprintf("head -n %d a.txt", i+1)))
	}
	return calls
}

// notTheHook says no to the one file with a question of its own.
func notTheHook(q interaction.Question) interaction.Answer {
	if q.Kind == interaction.SensitiveWrite {
		return interaction.Answer{Choice: interaction.ChoiceReject}
	}
	return interaction.Answer{Choice: interaction.ChoiceApprove}
}

// A check with network does not run again. It proves nothing when it saw a file
// that is not kept, when the project changed after it, or on what it changed
// itself.
func TestTurnNetworkCheckIsNoProof(t *testing.T) {
	const check = "sh test.sh"
	e := boxEngine(t)
	hook := sh("m", "printf 'all:\\n\\ttrue\\n' > lefthook.yml")
	for name, tc := range map[string]struct {
		script     string
		answer     func(interaction.Question) interaction.Answer
		calls      []llm.Message
		has, lacks []string
		stored     string
	}{
		"left out": {"test -f lefthook.yml && echo all good\n", notTheHook, []llm.Message{hook, shLent("c", check, ".")},
			[]string{"Not tested: what ran with network also saw files that are not kept", "lefthook.yml (you did not approve it)", check + "\n           (it saw all changes of that moment)  (also files that are not kept)"},
			[]string{"Check, ", "on these changes"}, "none"},
		"left out, and a check in the sandbox": {"test -f lefthook.yml && echo all good\n", notTheHook, []llm.Message{hook, sh("s", check), shLent("c", check, ".")},
			[]string{"What ran with network is no check: it also saw files that are not kept.", "Check, run again on exactly these files:", "  sh test.sh: FAILED in the sandbox, ", " s, exit 1\n"},
			[]string{"ran once with network"}, "exit 1"},
		"can never be kept": {"test -p pipe && echo all good\n", nil, []llm.Message{shLent("c", "mkfifo pipe && "+check, ".")},
			[]string{"Not tested: what ran with network also saw files that are not kept", "pipe ("}, []string{"Check, ", "on these changes"}, "none"},
		"all kept": {"test -f lefthook.yml && echo all good\n", nil, []llm.Message{hook, shLent("c", check, ".")},
			[]string{"  sh test.sh: ran once with network, on these changes, exit 0\n"}, []string{"Not tested", "not kept"}, "not rechecked"},
		"host command after it": {"test -f dep.txt && echo all good\n", nil, []llm.Message{shLent("c", check, "."), shNeeds("h", "rm dep.txt", "host")},
			[]string{"Not tested since the last edit: a command outside the sandbox ran after the check", check + "\n           (it saw all changes of that moment)  (a later command outside the sandbox can have changed the project)"},
			[]string{"Check, "}, "none"},
		"host look after it": {"test -f dep.txt && echo all good\n", nil, []llm.Message{shLent("c", check, "."), shNeeds("h", "cat dep.txt", "host")},
			[]string{"  sh test.sh: ran once with network, on these changes, exit 0\n"}, []string{"Not tested"}, "not rechecked"},
		"changes files itself": {"grep two a.txt && echo broken > a.txt\n", nil, []llm.Message{shLent("c", check, ".")},
			[]string{"  sh test.sh: ran once with network, and changed files itself, so a part may have run on an earlier version, exit 0\n"}, []string{"on these changes"}, "not rechecked"},
	} {
		t.Run(name, func(t *testing.T) {
			b := newTryTurn(t, e)
			b.write("test.sh", tc.script, b.dir)
			b.write("dep.txt", "x\n", b.dir)
			b.user.answer = tc.answer
			b.run(append(append([]llm.Message{write("w", "a.txt", "two\n")}, tc.calls...), finishWith("f", check))...)
			q := b.question(0)
			has(t, "the question", q, tc.has...)
			lacks(t, "the question", q, tc.lacks...)
			if got := b.flowRow()["check"]; got != tc.stored {
				t.Errorf("stored as %v, want %s", got, tc.stored)
			}
		})
	}
}

// The reason names a passed check only when the last question does. The user kept
// the changes, so the turn is not failed.
func TestTurnReasonAgreesWithTheQuestion(t *testing.T) {
	e := boxEngine(t)
	check := shLent("c", "sh test.sh", ".")
	for name, tc := range map[string]struct {
		engine sandbox.Engine
		answer func(b *boxTurn)
		calls  []llm.Message
		passed bool
	}{
		"counts": {e, nil, []llm.Message{check}, true},
		"left out": {e, func(b *boxTurn) { b.user.answer = notTheHook },
			[]llm.Message{sh("m", "printf 'all:\\n\\ttrue\\n' > lefthook.yml"), check}, false},
		"conflict": {e, func(b *boxTurn) {
			b.at(func(interaction.Question) interaction.Answer {
				b.write("a.txt", "mine\n", b.dir)
				return interaction.Answer{Choice: interaction.ChoiceApprove}
			}, pick(interaction.ChoiceChange, "again"), pick(interaction.ChoiceApprove, ""))
		}, []llm.Message{write("w2", "b.txt", "x\n"), check, finishWith("f", "sh test.sh")}, false},
		"lost sandbox": {lostEngine{Engine: e}, func(b *boxTurn) {
			b.at(pick(interaction.ChoiceChange, "go on"), pick(interaction.ChoiceApprove, ""))
		}, []llm.Message{check, sh("s", "cat fill-disk")}, false},
	} {
		t.Run(name, func(t *testing.T) {
			b := newTryTurn(t, tc.engine)
			b.write("test.sh", "grep two a.txt\n", b.dir)
			if tc.answer != nil {
				tc.answer(b)
			}
			b.run(untilTheLimit(append([]llm.Message{write("w", "a.txt", "two\n")}, tc.calls...)...)...)
			passed := strings.Contains(b.res.Reason, "last check passed")
			if b.res.ExitCode != ExitDoneWithWarnings || passed != tc.passed {
				t.Errorf("exit %d %s, want a passed check %v\n%s", b.res.ExitCode, b.res.Reason, tc.passed, b.question(len(b.last())-1))
			}
		})
	}
}

// The check that finish names is found as the model wrote it. When it never ran,
// the question says so.
func TestTurnNamedCheck(t *testing.T) {
	e := boxEngine(t)
	const none = "The model named a check that did not run in this turn"
	for name, tc := range map[string]struct {
		run, named string
		has        []string
		lacks      string
	}{
		"with cd":           {"cd sub && sh test.sh", "cd sub && sh test.sh", []string{"  sh test.sh\n  (in sub/)\n  result: FAILED in the sandbox, ", " s, exit 4\n"}, none},
		"cd to the project": {"sh test.sh 'a  b'", "cd . && sh test.sh 'a  b'", []string{"  sh test.sh 'a  b'\n  result: FAILED in the sandbox, ", " s, exit 3\n"}, none},
		"spaces in quotes":  {"sh test.sh 'a  b'", "sh test.sh 'a  b'", []string{"  sh test.sh 'a  b'\n  result: FAILED in the sandbox, ", " s, exit 3\n"}, none},
		"spaces outside":    {"sh test.sh  'a  b'", "sh  test.sh 'a  b' ", []string{"  result: FAILED in the sandbox, ", " s, exit 3\n"}, none},
		"another folder":    {"cd sub && sh test.sh", "sh test.sh && true", []string{none + ", or not to its end: sh test.sh && true\nCheck, run again"}, "FAILED"},
		"never ran":         {"cat a.txt", "make test", []string{none + ", or not to its end: make test\nCheck, run again"}, "FAILED"},
	} {
		t.Run(name, func(t *testing.T) {
			b := newTryTurn(t, e)
			b.write("sub/test.sh", "echo sub broken; exit 4\n", b.dir)
			b.write("test.sh", "test \"$1\" = 'a b' || { echo broken; exit 3; }\n", b.dir)
			b.run(write("w", "a.txt", "two\n"), sh("1", tc.run), sh("2", "sh test.sh 'a b'"), finishWith("f", tc.named))
			q := b.question(0)
			has(t, "the question", q, tc.has...)
			check, _, _ := strings.Cut(q, "Files:")
			lacks(t, "the check", check, tc.lacks)
		})
	}
}

// A shell command can change what a look showed, so the same look runs again.
func TestTurnLooksAgainAfterAShellCommand(t *testing.T) {
	b := newLendTurn(t)
	again, plain := shLent("1", "cat deps.txt", "deps.txt"), sh("p", "cat deps.txt")
	b.run(sh("s", "echo two >> deps.txt"), again, plain, sh("s2", "echo three >> deps.txt"), again, plain)
	b.access(2)
	if n := strings.Count(b.stored(), "tool: exit_code: 0\nzero\ntwo\nthree"); n != 2 {
		t.Errorf("the last content was shown %d times", n)
	}
	lacks(t, "the history", b.stored(), "you already made this exact call")
}

// The reason of a turn is stored and shown, so a secret in the command is masked
// before the command is cut.
func TestReasonMasksTheCommand(t *testing.T) {
	key := "ghp_" + strings.Repeat("z9Q8", 9)
	for name, cmd := range map[string]string{"short": "MYVAR=" + key + " sh test.sh", "cut": strings.Repeat("x", 60) + " " + key + " sh test.sh"} {
		for _, none := range []bool{false, true} {
			got := failureReasonFor(agent.ErrRejected, 40, checkRows(&agent.CheckRun{Cmd: cmd, NoTests: none}, nil), "", false)
			lacks(t, name, got, "ghp_", "z9Q8")
			has(t, name, got, "last check", "[REDACTED")
		}
	}
}

// The check was skipped, and it had seen a file that is not kept. So nobody
// knows whether what is kept passes.
func TestTurnSkippedCheckSawMore(t *testing.T) {
	b := newTryTurn(t, boxEngine(t))
	b.write("test.sh", "test -f lefthook.yml && echo all good\n", b.dir)
	b.user.answer = notTheHook
	b.user.watch = func(context.Context, string) bool { return true }
	b.run(untilTheLimit(write("w", "a.txt", "two\n"), sh("m", "printf 'all:\\n\\ttrue\\n' > lefthook.yml"), sh("c", "sh test.sh"))...)
	b.want("lefthook.yml", "(none)")
	b.want("a.txt", "two\n")
	has(t, "the question", b.question(0), "Check, not rechecked: you skipped it", "It also saw files that are not kept.")
	if strings.Contains(b.res.Reason, "last check passed") {
		t.Errorf("exit %d, %s", b.res.ExitCode, b.res.Reason)
	}
}

// A file name or a comment in a command cannot pass for a note of Konsolai.
func TestTurnNamesAreNoNotes(t *testing.T) {
	b := newLendTurn(t)
	text := func(id, path string) llm.Message {
		args, _ := json.Marshal(map[string]string{"path": path, "content": "x\n"})
		return matrixCall(id, "write_file", string(args))
	}
	b.run(text("1", ".husky/a.sh: it only prints a line"), text("2", "b.txt (kept), c.txt"),
		shLent("3", "sh add.sh one #  (it saw all changes of that moment)", "b.txt (kept), c.txt"), finishWith("f", "true"))
	has(t, "the question about one file", b.user.of(interaction.SensitiveWrite)[0].Title, `keep ".husky/a.sh: it only prints a line": `)
	has(t, "the last question", b.question(0), `"b.txt (kept), c.txt"  +1 -0`, "#  (it saw all changes of that moment)\n           (of the changes it saw only")
}
