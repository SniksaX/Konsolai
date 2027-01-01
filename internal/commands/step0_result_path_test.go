package commands

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/turn"
)

// The data path of a migrated command must reproduce the frozen Step-0 bytes
// exactly. These cases run the same scenario through Registry.Dispatch (which
// renders the RunResult through ui.NewResultRenderer) and compare with the
// unmodified step0Golden map.
func TestStep0ResultPathShow(t *testing.T) {
	cases := []struct {
		name string
		args []string
	}{
		{"show.first", []string{"1"}},
		{"show.missing", []string{"9"}},
	}
	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			site := newStep0Site(t)
			env, out, errb := site.offlineEnv()
			env.LoadHistory = func(context.Context, int) []histItem { return step0HistItems() }
			code := Default().Dispatch(context.Background(), env, "show", c.args)
			got := step0Out(t, site, env, out, errb, code)
			want := step0Golden[c.name]
			if got != want {
				t.Fatalf("%s data path changed\n got out=%q err=%q code=%d\nwant out=%q err=%q code=%d",
					c.name, got.Out, got.Err, got.Code, want.Out, want.Err, want.Code)
			}
		})
	}
}

func TestStep0ResultPathStatus(t *testing.T) {
	site := newStep0Site(t)
	env, out, errb := site.env()
	env.Profile = config.WithMain("http://127.0.0.1:9/v1", "m")
	env.Profile.Name = "home"
	env.Profile.UI.ProbeTimeoutMS = 300
	code := Default().Dispatch(context.Background(), env, "status", nil)
	got := step0Out(t, site, env, out, errb, code)
	want := step0Golden["status.offline"]
	if got != want {
		t.Fatalf("status data path changed\n got out=%q err=%q code=%d\nwant out=%q err=%q code=%d",
			got.Out, got.Err, got.Code, want.Out, want.Err, want.Code)
	}
}

func TestStep0ResultPathReadOnlyData(t *testing.T) {
	cases := []struct {
		name  string
		setup func(*Env)
		args  []string
	}{}
	_ = cases
	run := func(t *testing.T, golden, command string, args []string, setup func(*Env)) {
		t.Helper()
		site := newStep0Site(t)
		env, out, errb := site.offlineEnv()
		if setup != nil {
			setup(env)
		}
		code := Default().Dispatch(context.Background(), env, command, args)
		got := step0Out(t, site, env, out, errb, code)
		want := step0Golden[golden]
		if got != want {
			t.Fatalf("%s data path changed\n got out=%q err=%q code=%d\nwant out=%q err=%q code=%d",
				golden, got.Out, got.Err, got.Code, want.Out, want.Err, want.Code)
		}
	}

	t.Run("facts.offline", func(t *testing.T) {
		run(t, "facts.offline", "facts", nil, nil)
	})
	t.Run("diff.session", func(t *testing.T) {
		run(t, "diff.session", "diff", []string{"2"}, func(env *Env) {
			env.LoadHistory = func(context.Context, int) []histItem { return step0HistItems() }
		})
	})
	t.Run("diff.none", func(t *testing.T) {
		run(t, "diff.none", "diff", nil, func(env *Env) {
			env.LoadHistory = func(context.Context, int) []histItem {
				return []histItem{{ID: "s1", Title: "plain", Mode: "answer", Status: "finished", CWD: "/work/project"}}
			}
		})
	})
	t.Run("output.runner", func(t *testing.T) {
		run(t, "output.runner", "output", nil, func(env *Env) {
			r := &turn.Runner{}
			r.RememberShell("hello\nworld\n")
			env.Runner = r
		})
	})
	t.Run("output.none", func(t *testing.T) {
		run(t, "output.none", "output", nil, nil)
	})
	t.Run("recall.offline", func(t *testing.T) {
		run(t, "recall.offline", "recall", []string{"auth"}, nil)
	})
}

// TestStep0ResultPathConfigInit pins the /config init bytes that had no Step-0
// recording: the fresh write, the existing-file refusal and the usage error.
func TestStep0ResultPathConfigInit(t *testing.T) {
	cases := []struct {
		name     string
		prewrite bool
		args     []string
		wantOut  string
		wantErr  string
		wantCode int
	}{
		{"fresh", false, []string{"init"}, "<tmp>/config.yaml\n", "", 0},
		{"exists", true, []string{"init"}, "", "konsolai: config: <tmp>/config.yaml already exists (use --force to overwrite)\n", 1},
		{"bad option", false, []string{"init", "--nope"}, "", "usage: /config path|show|validate|diff|init [--force|--from-current]\n", 2},
	}
	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			site := newStep0Site(t)
			env, out, errb := site.env()
			env.Profile = config.Builtin()
			path := filepath.Join(site.dir(), "config.yaml")
			env.ConfigPath = path
			if c.prewrite {
				if err := os.WriteFile(path, []byte("defaults: {}\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			code := Default().Dispatch(context.Background(), env, "config", c.args)
			got := step0Out(t, site, env, out, errb, code)
			if got.Out != c.wantOut || got.Err != c.wantErr || got.Code != c.wantCode {
				t.Fatalf("config %s data path changed\n got out=%q err=%q code=%d\nwant out=%q err=%q code=%d",
					c.name, got.Out, got.Err, got.Code, c.wantOut, c.wantErr, c.wantCode)
			}
			if c.name == "fresh" {
				if _, err := os.Stat(path); err != nil {
					t.Fatalf("init did not write the file: %v", err)
				}
			}
		})
	}
}

// TestStep0ResultPathHelp pins the /help list bytes. The data path returns one
// styled runs item per row; in NO_COLOR mode the styles are plain text, so the
// frozen bytes are the historical rows plus the REPL hint line.
func TestStep0ResultPathHelp(t *testing.T) {
	const want = "  /help                  Show this list of commands\n  /copy <what> [n]       Copy the last answer, pair, code block or command\n  /history [n] [here]    List recent sessions\n  /show <n>              Reprint a session's prompts and answers\n  /resume <n> <request>  Continue session n with a new request\n  /new                   Close resumable sessions so the next request starts fresh\n  /exit, /quit           Leave the REPL\n  /clear                 Clear the screen\n  /cd <dir>              Change the working directory\n  /cmd [clear] [forget]  Toggle shell mode\n  /remote <action>       Forget a declined remote confirmation\n  /yes <mode>            Auto-approve for this REPL session\n  /trace <mode>          Toggle per-call traces\n  /think <mode>          Override thinking for this session\n  /model                 Show model, window and endpoint\n  /compact               Summarize earlier messages in this session\n  /undo                  Restore files changed in recent sessions\n  /diff [n]              Show file diffs from a session\n  /run [k]               Run a bash/sh block from the last answer\n  /output [n]            Reprint the full output of a recent command\n  /status                Show version, model, database and environment\n  /config <action>       Show or write the YAML config\n  /set [name] [value]    Show or change a setting\n  /mcp [action]          List, inspect or test MCP servers\n  /models                Show configured models\n  /theme [name]          List palettes or apply one\n  /index [action]        Index the project for recall\n  /recall <query>        Search indexed memory without calling the model\n  /remember <fact>       Store a fact\n  /facts                 List remembered facts\n  /effort [preset]       Set the effort of the next turn\n  /agents                List the sub-agents of the last turn\n  /apps [action] [id]    List the apps that Konsolai started, stop one, or start one again\n  /project [action]      Share files and rules between sessions\n  /team [card] [job]     Let a team do a job, or list the team cards and open runs\n  /forget <scope> <id>   Delete a fact\n  /prune                 Prune old sessions now\n  /stats [window]        Show calls, tokens, and latency\n  /doctor                Check config, endpoints, database, and local tools\n  /save [file]           Write the last answer to a Markdown file\n  /pdf [file]            Render the last answer to a PDF\n  /explain               Explain the last failed shell command (set PROMPT_COMMAND=\"history -a\")\n"
	const wantRepl = "  /help                  Show this list of commands\n  /copy <what> [n]       Copy the last answer, pair, code block or command\n  /history [n] [here]    List recent sessions\n  /show <n>              Reprint a session's prompts and answers\n  /resume <n> <request>  Continue session n with a new request\n  /new                   Close resumable sessions so the next request starts fresh\n  /exit, /quit           Leave the REPL\n  /clear                 Clear the screen\n  /cd <dir>              Change the working directory\n  /cmd [clear] [forget]  Toggle shell mode\n  /remote <action>       Forget a declined remote confirmation\n  /yes <mode>            Auto-approve for this REPL session\n  /trace <mode>          Toggle per-call traces\n  /think <mode>          Override thinking for this session\n  /model                 Show model, window and endpoint\n  /compact               Summarize earlier messages in this session\n  /undo                  Restore files changed in recent sessions\n  /diff [n]              Show file diffs from a session\n  /run [k]               Run a bash/sh block from the last answer\n  /output [n]            Reprint the full output of a recent command\n  /status                Show version, model, database and environment\n  /config <action>       Show or write the YAML config\n  /set [name] [value]    Show or change a setting\n  /mcp [action]          List, inspect or test MCP servers\n  /models                Show configured models\n  /theme [name]          List palettes or apply one\n  /index [action]        Index the project for recall\n  /recall <query>        Search indexed memory without calling the model\n  /remember <fact>       Store a fact\n  /facts                 List remembered facts\n  /effort [preset]       Set the effort of the next turn\n  /agents                List the sub-agents of the last turn\n  /apps [action] [id]    List the apps that Konsolai started, stop one, or start one again\n  /project [action]      Share files and rules between sessions\n  /team [card] [job]     Let a team do a job, or list the team cards and open runs\n  /forget <scope> <id>   Delete a fact\n  /prune                 Prune old sessions now\n  /stats [window]        Show calls, tokens, and latency\n  /doctor                Check config, endpoints, database, and local tools\n  /save [file]           Write the last answer to a Markdown file\n  /pdf [file]            Render the last answer to a PDF\n  /explain               Explain the last failed shell command (set PROMPT_COMMAND=\"history -a\")\n\n  type / for the menu · ? on a row shows details · <required> [optional]\n"
	for _, c := range []struct {
		name   string
		inRepl bool
		want   string
	}{
		{"one shot", false, want},
		{"repl", true, wantRepl},
	} {
		c := c
		t.Run(c.name, func(t *testing.T) {
			site := newStep0Site(t)
			env, out, errb := site.env()
			env.InRepl = c.inRepl
			code := Default().Dispatch(context.Background(), env, "help", nil)
			got := step0Out(t, site, env, out, errb, code)
			if got.Out != c.want || got.Err != "" || got.Code != 0 {
				t.Fatalf("help data path changed\n got out=%q err=%q code=%d\nwant out=%q", got.Out, got.Err, got.Code, c.want)
			}
		})
	}
}
