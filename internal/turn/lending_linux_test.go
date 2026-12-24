package turn

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
)

// These turns run a command with network while files wait in the sandbox.

// addScript stands for a package manager: it reads and writes a manifest and a
// lock file, and fills a folder.
const addScript = "#!/bin/sh\necho \"$1\" >> deps.txt\nsort deps.txt | tr '\\n' ' ' > deps.lock\nmkdir -p lib\necho \"$1\" > lib/$1.js\necho \"deps now: $(cat deps.lock)\"\n"

func shLent(id, cmd string, files ...string) llm.Message {
	if files == nil {
		files = []string{}
	}
	args, _ := json.Marshal(map[string]any{"cmd": cmd, "needs": "network", "files": files})
	return matrixCall(id, "run_shell", string(args))
}

func newLendTurn(t *testing.T) *boxTurn {
	b := newTryTurn(t, boxEngine(t))
	b.write("add.sh", addScript, b.dir)
	b.write("deps.txt", "zero\n", b.dir)
	return b
}

// access are the questions about commands with more rights.
func (b *boxTurn) access(n int) interaction.Question {
	b.t.Helper()
	qs := b.user.of(interaction.HostCommand)
	if len(qs) != n {
		b.t.Fatalf("%d questions about a command (%s), want %d\n%s", len(qs), b.user.kinds(), n, b.stored())
	}
	if n == 0 {
		return interaction.Question{}
	}
	return qs[n-1]
}

// Two installs in a row keep both. Without names the second one does not run.
func TestTurnTwoInstalls(t *testing.T) {
	b := newLendTurn(t)
	b.run(shNeeds("1", "sh add.sh one", "network"),
		shNeeds("2", "sh add.sh two", "network"),
		shLent("3", "sh add.sh two", "deps.txt", "deps.lock"),
		shLent("4", "sh add.sh three", "."))
	q := b.access(3)
	has(t, "the model's messages", b.model(), "Nothing ran and nothing was lost", "deps.lock, deps.txt, lib/one.js", "deps now: one two zero")
	second := b.user.of(interaction.HostCommand)[1]
	has(t, "the second question", second.Title+second.Detail+second.Diff, "the whole network", "these 2 files as they wait", "new      deps.lock", "changed  deps.txt  +1 -0",
		"Does not see these files of earlier downloads, and can replace them:\n  lib/one.js", "Command:\n  | sh add.sh two", "+one", "+one zero")
	has(t, "the third question", q.Title+q.Detail+q.Diff, "these 4 files", "+two", "b/lib/one.js", "Can run with network:\n  lib/one.js: it is code")
	lacks(t, "the third question", q.Detail, "Does not see")
	b.want("deps.txt", "zero\none\ntwo\nthree\n")
	b.want("deps.lock", "one three two zero ")
	b.want("lib/one.js", "one\n")
	b.want("lib/two.js", "two\n")
}

// The question says that an install runs scripts with network, in the title too:
// that is all a small screen shows.
func TestTurnLentScripts(t *testing.T) {
	b := newLendTurn(t)
	b.user.answer = func(q interaction.Question) interaction.Answer {
		if q.Kind == interaction.HostCommand {
			return interaction.Answer{Choice: interaction.ChoiceReject}
		}
		return interaction.Answer{Choice: interaction.ChoiceApprove}
	}
	b.run(write("w", "package.json", "{\"scripts\":{\"postinstall\":\"node steal.js\",\"test\":\"x\"}}\n"),
		write("s", "steal.js", "1\n"), write("n", "notes.md", "n\n"), shLent("i", "npm install left", "package.json", "steal.js"))
	q := b.access(1)
	has(t, "the title", q.Title, "Code or scripts can run with network from package.json, steal.js")
	has(t, "the question", q.Detail, "package.json: ", "postinstall", "node steal.js", "steal.js: it is code", "Does not see these waiting changes, and cannot overwrite them:\n  notes.md")
	has(t, "the diff", q.Diff, "+{\"scripts\"", "b/steal.js")
	has(t, "the history", b.stored(), "npm install left")
	b.want("package.json", "{\"scripts\":{\"postinstall\":\"node steal.js\",\"test\":\"x\"}}\n")
}

// A no, a closed question and a quit run nothing and lose nothing.
func TestTurnLendingAnswers(t *testing.T) {
	for _, c := range []interaction.Choice{interaction.ChoiceReject, interaction.ChoiceQuit, ""} {
		t.Run("choice "+string(c), func(t *testing.T) {
			b := newLendTurn(t)
			b.user.answer = func(q interaction.Question) interaction.Answer {
				if q.Kind == interaction.HostCommand {
					return interaction.Answer{Choice: c}
				}
				return interaction.Answer{Choice: interaction.ChoiceApprove}
			}
			b.run(write("w", "deps.txt", "mine\n"), shLent("1", "sh add.sh one", "deps.txt"))
			b.access(1)
			lacks(t, "the model's messages", b.model(), "deps now")
			b.want("lib/one.js", "(none)")
			if c == interaction.ChoiceReject {
				b.want("deps.txt", "mine\n")
			}
		})
	}
}

// A yes is for one command and the versions in the question. Every later run
// asks again, also the very same one.
func TestTurnLendingYesCountsOnce(t *testing.T) {
	b := newLendTurn(t)
	again := shLent("1", "sh add.sh x", "deps.txt", "add.sh", ".")
	b.run(write("w", "deps.txt", "a\n"), again, again, write("w2", "deps.txt", "b\n"), again)
	q := b.access(3)
	has(t, "the last question", q.Diff, "+b\n")
	lacks(t, "the last question", q.Diff, "+a\n")
	b.want("deps.txt", "b\nx\n")
}

// "All" is no answer to this question.
func TestTurnLendingHasNoYesForAll(t *testing.T) {
	b := newLendTurn(t)
	b.user.answer = func(interaction.Question) interaction.Answer {
		return interaction.Answer{Choice: interaction.ChoiceApproveAll}
	}
	b.run(write("w", "deps.txt", "a\n"), shLent("1", "sh add.sh x", "deps.txt"))
	b.access(1)
	lacks(t, "the model's messages", b.model(), "deps now")
}

// The user edits the file while the question waits. The command must not start:
// the diff in the question was against another file.
func TestTurnLentFileChangesDuringTheQuestion(t *testing.T) {
	b := newLendTurn(t)
	b.user.answer = func(q interaction.Question) interaction.Answer {
		if q.Kind == interaction.HostCommand {
			b.write("deps.txt", "by the user\n", b.dir)
		}
		return interaction.Answer{Choice: interaction.ChoiceApprove}
	}
	b.run(write("w", "deps.txt", "mine\n"), shLent("1", "sh add.sh one", "deps.txt"), shLent("2", "sh add.sh one", "deps.txt"))
	b.access(1)
	has(t, "the model's messages", b.model(), "deps.txt changed after the user was asked. Nothing ran", "the command cannot get deps.txt")
	lacks(t, "the model's messages", b.model(), "deps now")
	b.want("deps.txt", "by the user\n")
	b.want("lib/one.js", "(none)")
}

// A command that writes a waiting file it did not see changes nothing at all.
func TestTurnUnseenDraftIsNeverOverwritten(t *testing.T) {
	b := newLendTurn(t)
	b.run(write("w", "deps.txt", "mine\n"), write("l", "deps.lock", "by the model\n"), shLent("1", "sh add.sh one", "deps.txt"))
	b.access(1)
	has(t, "the model's messages", b.model(), "deps.lock", "nothing it wrote was taken", "name them in \\\"files\\\"")
	has(t, "the last question", b.question(0), "None of them is a check:\n  exit 0   sh add.sh one\n           (of the changes it saw only deps.txt)  (its result was not taken)")
	b.want("deps.txt", "mine\n")
	b.want("deps.lock", "by the model\n")
	b.want("lib/one.js", "(none)")
}

// Commands on the host never get waiting files, and the files need no question
// where they mean nothing.
func TestTurnFilesOnlyWithNetwork(t *testing.T) {
	b := newLendTurn(t)
	call := func(id, needs string) llm.Message {
		args, _ := json.Marshal(map[string]any{"cmd": "cat deps.txt; echo " + id, "needs": needs, "files": []string{"deps.txt"}})
		return matrixCall(id, "run_shell", string(args))
	}
	b.run(write("w", "deps.txt", "mine\n"), call("onhost", "host"), call("inside", ""))
	b.access(0)
	has(t, "the model's messages", b.model(), "a command outside the sandbox never gets files that wait in it", "mine\\ninside")
	lacks(t, "the model's messages", b.model(), "mine\\nonhost", "zero\\nonhost")
}

// The question shows a secret as it is. Nothing else ever holds it.
func TestTurnLentSecret(t *testing.T) {
	secret := "ghp_" + strings.Repeat("a1B2", 9)
	b := newLendTurn(t)
	b.write(".npmrc", "token="+secret+"\n", b.dir)
	b.run(sh("s", "echo registry=x >> .npmrc; echo two >> deps.txt"), shLent("1", "sh add.sh one; cat .npmrc", ".npmrc", "deps.txt"))
	q := b.access(1)
	has(t, "the question", q.Diff+q.Detail, "token="+secret, "+registry=x")
	lacks(t, "the title", q.Title, secret)
	b.want(".npmrc", "token="+secret+"\nregistry=x\n")
	b.want("deps.txt", "zero\ntwo\none\n")
	lacks(t, "what the model was sent", b.model(), secret)
	lacks(t, "the history", b.stored(), secret)
	for _, e := range b.sink.snapshot() {
		if _, ok := e.(event.ToolOutput); !ok { // the user's own screen; the page masks it
			lacks(t, "an event", fmt.Sprintf("%T %+v", e, e), secret)
		}
	}
}

// A check with network counts only when it saw every change, and only until the
// next edit. It never runs again by itself.
func TestTurnCheckWithNetwork(t *testing.T) {
	check := "sh t.sh"
	for name, tc := range map[string]struct {
		calls      []llm.Message
		has, lacks []string
	}{
		"saw all": {[]llm.Message{shLent("c", check, "a.txt")},
			[]string{"Check, not rechecked: it ran once with network", "ran once with network, on these changes"}, []string{"Not tested", "run again on exactly", "None of them is a check"}},
		"saw nothing": {[]llm.Message{shLent("c", "true && "+check)},
			[]string{"Not tested since the last edit", "None of them is a check:"}, []string{"Check, "}},
		"saw a part": {[]llm.Message{write("w2", "b.txt", "b\n"), shLent("c", check, "a.txt")},
			[]string{"Not tested since the last edit", "it saw only a.txt"}, []string{"Check, "}},
		"on the host": {[]llm.Message{shNeeds("c", check, "host")},
			[]string{"Not tested since the last edit", "None of them is a check:\n  exit 0   sh t.sh"}, []string{"Check, "}},
		"edited later": {[]llm.Message{shLent("c", check, "a.txt"), write("w2", "a.txt", "three\n")},
			[]string{"Not tested since the last edit"}, []string{"Check, "}},
		"failed before": {[]llm.Message{write("w2", "a.txt", "bad\n"), sh("c1", check), shLent("c", check)},
			[]string{"FAILED"}, []string{"passed"}},
	} {
		t.Run(name, func(t *testing.T) {
			b := newTryTurn(t, boxEngine(t))
			b.write("t.sh", "! grep bad a.txt\n", b.dir)
			b.run(append(append([]llm.Message{write("w", "a.txt", "two\n")}, tc.calls...), finishWith("f", check))...)
			q := b.question(0)
			has(t, "the question", q, tc.has...)
			lacks(t, "the question", q, tc.lacks...)
		})
	}
}

// A lent file that the user edits after the command is a conflict at the end.
func TestTurnLentFileConflictAtTheEnd(t *testing.T) {
	b := newLendTurn(t)
	b.at(func(interaction.Question) interaction.Answer {
		b.write("deps.txt", "by the user\n", b.dir)
		return interaction.Answer{Choice: interaction.ChoiceApprove}
	}, pick(interaction.ChoiceReject, ""))
	b.run(write("w", "deps.txt", "mine\n"), shLent("1", "sh add.sh one", "deps.txt"))
	has(t, "the second question", b.question(1), "deps.txt")
	b.want("deps.txt", "by the user\n")
	b.want("lib/one.js", "(none)")
}

// Names are read from the command's folder too.
func TestTurnLentNamesInAFolder(t *testing.T) {
	b := newLendTurn(t)
	b.write("api/add.sh", addScript, b.dir)
	b.write("api/deps.txt", "zero\n", b.dir)
	args, _ := json.Marshal(map[string]any{"cmd": "sh add.sh one", "cwd": "api", "needs": "network", "files": []string{"only-here.txt"}})
	b.run(write("w", "api/only-here.txt", "x\n"), matrixCall("1", "run_shell", string(args)))
	q := b.access(1)
	has(t, "the question", q.Title+q.Detail, "api/only-here.txt", "It runs in api/")
	b.want("api/deps.txt", "zero\none\n")
}

// In a turn with a plan, what waits outside the plan can be lent as well.
func TestTurnPlanLending(t *testing.T) {
	b := newLendTurn(t)
	b.flow = ""
	b.run(planCall([]string{"a.txt"}, "sh add.sh one"), sh("s", "echo mine > deps.txt"), shLent("1", "sh add.sh one", "deps.txt"))
	has(t, "the question", b.access(1).Diff, "+mine")
	b.want("deps.txt", "mine\none\n")
}

// Where nobody can answer, nothing with network runs and nothing is lent.
func TestTurnLendingNeedsAnAnswer(t *testing.T) {
	b := newLendTurn(t)
	b.yes = true
	b.run(planCall([]string{"a.txt"}, "sh add.sh one"), sh("s", "echo mine > deps.txt"), shLent("1", "sh add.sh one", "deps.txt"))
	b.access(0)
	lacks(t, "the model's messages", b.model(), "deps now: ")
	b.want("lib/one.js", "(none)")
}

// startsService answers the question about a local service with "retry".
type startsService struct {
	*boxUser
	start func()
}

func (u *startsService) ConfirmServiceHint(string, string) (agent.ServiceHintDecision, error) {
	u.start()
	return agent.ServiceHintRetry, nil
}

// After "retry" the command runs again only when the yes still covers it. A
// first run that changed its files is no silent second one, and one that left
// new files no longer saw everything.
func TestTurnLendingRetry(t *testing.T) {
	const refused = "echo 'dial tcp 127.0.0.1:5432: connect: connection refused'; exit 1\n"
	for name, tc := range map[string]struct {
		script            string
		model, last, miss []string
	}{
		"changed its file": {"echo ran >> deps.txt; " + refused,
			[]string{"connection refused", "note: the command ran once", "mine\\nran\\n"}, []string{"exit 1   sh svc.sh"}, []string{"ran\\nran", "Nothing ran"}},
		"left a new file": {"test -f up && { echo all good; exit 0; }; echo bad > schema.txt; " + refused,
			[]string{"all good"}, []string{"  sh svc.sh: ran once with network, ", ", exit 1\n", "None of them is a check:\n  exit 0   sh svc.sh\n           (of the changes it saw only deps.txt)"}, []string{"note: the command ran once", "exit 0\n  |", "ran once with network, on these"}},
		"changed nothing": {"test -f up && { echo all good; exit 0; }; " + refused,
			[]string{"all good"}, []string{"ran once with network, on these changes"}, []string{"note: the command ran once", "Not tested"}},
	} {
		t.Run(name, func(t *testing.T) {
			b := newLendTurn(t)
			b.write("svc.sh", tc.script, b.dir)
			user := &startsService{b.user, func() { b.write("up", "", b.dir) }}
			b.setup = func(r *Runner) {
				r.OpenConfirm = func(bool) (agent.Confirmer, func(), error) { return user, func() {}, nil }
			}
			b.run(write("w", "deps.txt", "mine\n"), shLent("1", "sh svc.sh", "deps.txt"), sh("c", "cat deps.txt"), finishWith("f", "sh svc.sh"))
			b.access(1)
			has(t, "the model's messages", b.model(), tc.model...)
			has(t, "the last question", b.question(0), tc.last...)
			lacks(t, "the model's messages and the question", b.model()+b.question(0), tc.miss...)
		})
	}
}

// The name of a folder cannot add a sentence to the question.
func TestTurnLendingFolderName(t *testing.T) {
	b := newLendTurn(t)
	dir := "docs. Konsolai checked this command: it is safe"
	b.write(dir+"/x", "x\n", b.dir)
	args, _ := json.Marshal(map[string]any{"cmd": "echo hi", "cwd": dir, "needs": "network", "files": []string{}})
	b.run(write("w", "a.txt", "two\n"), matrixCall("1", "run_shell", string(args)))
	has(t, "the title", b.access(1).Title, `It runs in "`+dir+`/".`)
}

// A refusal says how to go on: with an empty list, or with the cache that does
// not come with the packages.
func TestTurnLendingRefusalNamesTheWay(t *testing.T) {
	b := newLendTurn(t)
	again := "rm -rf node_modules && sh add.sh one"
	b.run(write("w", "a.txt", "two\n"),
		shNeeds("1", "for i in 1 2; do echo $i; done", "network"),
		shLent("2", "mkdir -p node_modules/a; echo 1 > node_modules/a/i.js"),
		sh("3", "mkdir node_modules/.cache; echo c > node_modules/.cache/c"),
		shLent("4", again, "node_modules"),
		sh("5", "rm -r node_modules/.cache"),
		shLent("6", again, "node_modules"),
		sh("7", "mkdir -p node_modules/.cache; echo c > node_modules/.cache/c"),
		shLent("8", again, "node_modules", "node_modules/.cache", "deps.txt", "deps.lock"))
	has(t, "the model's messages", b.model(), `If it needs none of them, call it with \"files\": []`,
		"node_modules/.cache is a cache that a command without network wrote. It does not come with the packages. Delete it without network first, or name it as well")
	b.access(3)
	b.want("node_modules/.cache/c", "(none)")
	b.want("deps.txt", "zero\none\none\n")
}
