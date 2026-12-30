package commands

import (
	"context"
	"errors"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/interaction/fake"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/turn"
	"os"
	"testing"
)

// TestRecordingB2ReplIndexHelpTheme pins the exact stdout, stderr and exit code of
// these commands before they move to typed results.
func TestRecordingB2ReplIndexHelpTheme(t *testing.T) {
	cases := []struct {
		name             string
		run              func(t *testing.T) (string, string, int)
		wantOut, wantErr string
		wantCode         int
	}{
		{
			name: "remote-usage",
			run: func(t *testing.T) (string, string, int) {
				env, out, errb := b2RecordingEnv(t)
				code := runRemote(context.Background(), env, []string{"x"})
				return out.String(), errb.String(), code
			},
			wantOut:  "",
			wantErr:  "usage: /remote allow\n",
			wantCode: 2,
		},
		{
			name: "remote-allow",
			run: func(t *testing.T) (string, string, int) {
				env, out, errb := b2RecordingEnv(t)
				code := runRemote(context.Background(), env, []string{"allow"})
				return out.String(), errb.String(), code
			},
			wantOut:  "remote prompts are enabled again for this process\n",
			wantErr:  "",
			wantCode: 0,
		},
		{
			name: "yes-usage",
			run: func(t *testing.T) (string, string, int) {
				env, out, errb := b2RecordingEnv(t)
				code := runYes(context.Background(), env, nil)
				return out.String(), errb.String(), code
			},
			wantOut:  "",
			wantErr:  "usage: /yes on|off\n",
			wantCode: 2,
		},
		{
			name: "yes-on",
			run: func(t *testing.T) (string, string, int) {
				env, out, errb := b2RecordingEnv(t)
				seen := false
				env.OnYes = func(on bool) { seen = on }
				code := runYes(context.Background(), env, []string{"on"})
				if !seen {
					t.Fatal("OnYes not called")
				}
				return out.String(), errb.String(), code
			},
			wantOut:  "now: /set approve all_safe --session\nauto-approve on\n",
			wantErr:  "",
			wantCode: 0,
		},
		{
			name: "yes-off",
			run: func(t *testing.T) (string, string, int) {
				env, out, errb := b2RecordingEnv(t)
				code := runYes(context.Background(), env, []string{"off"})
				return out.String(), errb.String(), code
			},
			wantOut:  "now: /set approve ask --session\nauto-approve off\n",
			wantErr:  "",
			wantCode: 0,
		},
		{
			name: "yes-invalid",
			run: func(t *testing.T) (string, string, int) {
				env, out, errb := b2RecordingEnv(t)
				code := runYes(context.Background(), env, []string{"maybe"})
				return out.String(), errb.String(), code
			},
			wantOut:  "",
			wantErr:  "usage: /yes on|off\n",
			wantCode: 2,
		},
		{
			name: "trace-usage",
			run: func(t *testing.T) (string, string, int) {
				env, out, errb := b2RecordingEnv(t)
				code := runTrace(context.Background(), env, nil)
				return out.String(), errb.String(), code
			},
			wantOut:  "now: /set trace --session\n",
			wantErr:  "usage: /trace on|off\n",
			wantCode: 2,
		},
		{
			name: "trace-on",
			run: func(t *testing.T) (string, string, int) {
				env, out, errb := b2RecordingEnv(t)
				seen := false
				env.OnTrace = func(on bool) { seen = on }
				code := runTrace(context.Background(), env, []string{"on"})
				if !seen {
					t.Fatal("OnTrace not called")
				}
				return out.String(), errb.String(), code
			},
			wantOut:  "now: /set trace --session\ntrace on\n",
			wantErr:  "",
			wantCode: 0,
		},
		{
			name: "trace-off",
			run: func(t *testing.T) (string, string, int) {
				env, out, errb := b2RecordingEnv(t)
				code := runTrace(context.Background(), env, []string{"off"})
				return out.String(), errb.String(), code
			},
			wantOut:  "now: /set trace --session\ntrace off\n",
			wantErr:  "",
			wantCode: 0,
		},
		{
			name: "think-usage",
			run: func(t *testing.T) (string, string, int) {
				env, out, errb := b2RecordingEnv(t)
				code := runThink(context.Background(), env, nil)
				return out.String(), errb.String(), code
			},
			wantOut:  "now: /set think --session\n",
			wantErr:  "usage: /think on|off|auto\n",
			wantCode: 2,
		},
		{
			name: "think-on",
			run: func(t *testing.T) (string, string, int) {
				env, out, errb := b2RecordingEnv(t)
				env.Runner = &turn.Runner{}
				code := runThink(context.Background(), env, []string{"on"})
				return out.String(), errb.String(), code
			},
			wantOut:  "now: /set think --session\nthink on\n",
			wantErr:  "",
			wantCode: 0,
		},
		{
			name: "think-auto",
			run: func(t *testing.T) (string, string, int) {
				env, out, errb := b2RecordingEnv(t)
				env.Runner = &turn.Runner{}
				code := runThink(context.Background(), env, []string{"auto"})
				return out.String(), errb.String(), code
			},
			wantOut:  "now: /set think --session\nthink auto\n",
			wantErr:  "",
			wantCode: 0,
		},
		{
			name: "model-default",
			run: func(t *testing.T) (string, string, int) {
				env, out, errb := b2RecordingEnv(t)
				code := runModel(context.Background(), env, nil)
				return out.String(), errb.String(), code
			},
			wantOut:  "model    m\nendpoint 127.0.0.1:9\n",
			wantErr:  "",
			wantCode: 0,
		},
		{
			name: "index-usage",
			run: func(t *testing.T) (string, string, int) {
				env, out, errb := b2RecordingEnv(t)
				code := runIndex(context.Background(), env, []string{"a", "b"})
				return out.String(), errb.String(), code
			},
			wantOut:  "",
			wantErr:  "usage: /index [path] | /index status | /index clear\n",
			wantCode: 2,
		},
		{
			name: "index-offline",
			run: func(t *testing.T) (string, string, int) {
				env, out, errb := b2RecordingEnv(t)
				code := runIndex(context.Background(), env, nil)
				return out.String(), errb.String(), code
			},
			wantOut:  "",
			wantErr:  "memory is not configured (see ~/.config/konsolai/config.yaml)\n",
			wantCode: 1,
		},
		{
			name: "index-status-offline",
			run: func(t *testing.T) (string, string, int) {
				env, out, errb := b2RecordingEnv(t)
				code := runIndex(context.Background(), env, []string{"status"})
				return out.String(), errb.String(), code
			},
			wantOut:  "",
			wantErr:  "memory is not configured (see ~/.config/konsolai/config.yaml)\n",
			wantCode: 1,
		},
		{
			name: "index-clear-offline",
			run: func(t *testing.T) (string, string, int) {
				env, out, errb := b2RecordingEnv(t)
				code := runIndex(context.Background(), env, []string{"clear"})
				return out.String(), errb.String(), code
			},
			wantOut:  "",
			wantErr:  "memory is not configured (see ~/.config/konsolai/config.yaml)\n",
			wantCode: 1,
		},
		{
			name: "run-no-answers",
			run: func(t *testing.T) (string, string, int) {
				env, out, errb := b2RecordingEnv(t)
				code := runRun(context.Background(), env, nil)
				return out.String(), errb.String(), code
			},
			wantOut:  "",
			wantErr:  "no answers\n",
			wantCode: 1,
		},
		{
			name: "run-no-blocks",
			run: func(t *testing.T) (string, string, int) {
				env, out, errb := b2RecordingEnv(t)
				env.LoadHistory = func(context.Context, int) []histItem {
					return []histItem{{ID: "s1", Msgs: []llm.Message{{Role: llm.RoleAssistant, Content: "plain"}}}}
				}
				code := runRun(context.Background(), env, nil)
				return out.String(), errb.String(), code
			},
			wantOut:  "",
			wantErr:  "no shell blocks\n",
			wantCode: 1,
		},
		{
			name: "run-multi-usage",
			run: func(t *testing.T) (string, string, int) {
				env, out, errb := b2RecordingEnv(t)
				env.LoadHistory = func(context.Context, int) []histItem {
					return []histItem{{ID: "s1", Msgs: []llm.Message{{Role: llm.RoleAssistant, Content: "```bash\necho one\n```\n```sh\necho two\n```\n"}}}}
				}
				code := runRun(context.Background(), env, nil)
				return out.String(), errb.String(), code
			},
			wantOut:  "1  echo one\n2  echo two\n",
			wantErr:  "usage: /run <k>\n",
			wantCode: 2,
		},
		{
			name: "run-reject",
			run: func(t *testing.T) (string, string, int) {
				env, out, errb := b2RecordingEnv(t)
				env.LoadHistory = func(context.Context, int) []histItem {
					return []histItem{{ID: "s1", Msgs: []llm.Message{{Role: llm.RoleAssistant, Content: "```bash\ntouch sample.txt\n```\n"}}}}
				}
				env.Interactor = fake.New(interaction.Answer{Choice: interaction.ChoiceReject})
				code := runRun(context.Background(), env, nil)
				return out.String(), errb.String(), code
			},
			wantOut:  "touch sample.txt\n",
			wantErr:  "",
			wantCode: 3,
		},
		{
			name: "run-confirm-error",
			run: func(t *testing.T) (string, string, int) {
				env, out, errb := b2RecordingEnv(t)
				env.LoadHistory = func(context.Context, int) []histItem {
					return []histItem{{ID: "s1", Msgs: []llm.Message{{Role: llm.RoleAssistant, Content: "```bash\ntouch sample.txt\n```\n"}}}}
				}
				env.Interactor = fake.NewSteps(fake.Step{Error: errors.New("boom")})
				code := runRun(context.Background(), env, nil)
				return out.String(), errb.String(), code
			},
			wantOut:  "touch sample.txt\n",
			wantErr:  "boom\n",
			wantCode: 1,
		},
		{
			name: "run-privileged",
			run: func(t *testing.T) (string, string, int) {
				env, out, errb := b2RecordingEnv(t)
				env.LoadHistory = func(context.Context, int) []histItem {
					return []histItem{{ID: "s1", Msgs: []llm.Message{{Role: llm.RoleAssistant, Content: "```bash\nsudo ls\n```\n"}}}}
				}
				code := runRun(context.Background(), env, nil)
				return out.String(), errb.String(), code
			},
			wantOut:  "sudo ls\n",
			wantErr:  "denied by rule privilege: sudo ls\n",
			wantCode: 1,
		},
		{
			name: "help-plain",
			run: func(t *testing.T) (string, string, int) {
				env, out, errb := b2RecordingEnv(t)
				code := runHelp(context.Background(), env, nil)
				return out.String(), errb.String(), code
			},
			wantOut:  "  /help                  Show this list of commands\n  /copy <what> [n]       Copy the last answer, pair, code block or command\n  /history [n] [here]    List recent sessions\n  /show <n>              Reprint a session's prompts and answers\n  /resume <n> <request>  Continue session n with a new request\n  /new                   Close resumable sessions so the next request starts fresh\n  /exit, /quit           Leave the REPL\n  /clear                 Clear the screen\n  /cd <dir>              Change the working directory\n  /cmd [clear] [forget]  Toggle shell mode\n  /remote <action>       Forget a declined remote confirmation\n  /yes <mode>            Auto-approve for this REPL session\n  /trace <mode>          Toggle per-call traces\n  /think <mode>          Override thinking for this session\n  /model                 Show model, window and endpoint\n  /compact               Summarize earlier messages in this session\n  /undo                  Restore files changed in recent sessions\n  /diff [n]              Show file diffs from a session\n  /run [k]               Run a bash/sh block from the last answer\n  /output [n]            Reprint the full output of a recent command\n  /status                Show version, model, database and environment\n  /config <action>       Show or write the YAML config\n  /set [name] [value]    Show or change a setting\n  /mcp [action]          List, inspect or test MCP servers\n  /models                Show configured models\n  /theme [name]          List palettes or apply one\n  /index [action]        Index the project for recall\n  /recall <query>        Search indexed memory without calling the model\n  /remember <fact>       Store a fact\n  /facts                 List remembered facts\n  /effort [preset]       Set the effort of the next turn\n  /agents                List the sub-agents of the last turn\n  /apps [action] [id]    List the apps that Konsolai started, stop one, or start one again\n  /project [action]      Share files and rules between sessions\n  /team [card] [job]     Let a team do a job, or list the team cards and open runs\n  /forget <scope> <id>   Delete a fact\n  /prune                 Prune old sessions now\n  /stats [window]        Show calls, tokens, and latency\n  /doctor                Check config, endpoints, database, and local tools\n  /save [file]           Write the last answer to a Markdown file\n  /pdf [file]            Render the last answer to a PDF\n  /explain               Explain the last failed shell command (set PROMPT_COMMAND=\"history -a\")\n",
			wantErr:  "",
			wantCode: 0,
		},
		{
			name: "help-repl",
			run: func(t *testing.T) (string, string, int) {
				env, out, errb := b2RecordingEnv(t)
				env.InRepl = true
				code := runHelp(context.Background(), env, nil)
				return out.String(), errb.String(), code
			},
			wantOut:  "  /help                  Show this list of commands\n  /copy <what> [n]       Copy the last answer, pair, code block or command\n  /history [n] [here]    List recent sessions\n  /show <n>              Reprint a session's prompts and answers\n  /resume <n> <request>  Continue session n with a new request\n  /new                   Close resumable sessions so the next request starts fresh\n  /exit, /quit           Leave the REPL\n  /clear                 Clear the screen\n  /cd <dir>              Change the working directory\n  /cmd [clear] [forget]  Toggle shell mode\n  /remote <action>       Forget a declined remote confirmation\n  /yes <mode>            Auto-approve for this REPL session\n  /trace <mode>          Toggle per-call traces\n  /think <mode>          Override thinking for this session\n  /model                 Show model, window and endpoint\n  /compact               Summarize earlier messages in this session\n  /undo                  Restore files changed in recent sessions\n  /diff [n]              Show file diffs from a session\n  /run [k]               Run a bash/sh block from the last answer\n  /output [n]            Reprint the full output of a recent command\n  /status                Show version, model, database and environment\n  /config <action>       Show or write the YAML config\n  /set [name] [value]    Show or change a setting\n  /mcp [action]          List, inspect or test MCP servers\n  /models                Show configured models\n  /theme [name]          List palettes or apply one\n  /index [action]        Index the project for recall\n  /recall <query>        Search indexed memory without calling the model\n  /remember <fact>       Store a fact\n  /facts                 List remembered facts\n  /effort [preset]       Set the effort of the next turn\n  /agents                List the sub-agents of the last turn\n  /apps [action] [id]    List the apps that Konsolai started, stop one, or start one again\n  /project [action]      Share files and rules between sessions\n  /team [card] [job]     Let a team do a job, or list the team cards and open runs\n  /forget <scope> <id>   Delete a fact\n  /prune                 Prune old sessions now\n  /stats [window]        Show calls, tokens, and latency\n  /doctor                Check config, endpoints, database, and local tools\n  /save [file]           Write the last answer to a Markdown file\n  /pdf [file]            Render the last answer to a PDF\n  /explain               Explain the last failed shell command (set PROMPT_COMMAND=\"history -a\")\n\n  type / for the menu · ? on a row shows details · <required> [optional]\n",
			wantErr:  "",
			wantCode: 0,
		},
		{
			name: "theme-list",
			run: func(t *testing.T) (string, string, int) {
				env, out, errb := b2RecordingEnv(t)
				if err := os.WriteFile(env.ConfigPath, []byte("defaults:\n  ui:\n    theme: amber\n"), 0600); err != nil {
					t.Fatal(err)
				}
				code := runTheme(context.Background(), env, nil)
				return out.String(), errb.String(), code
			},
			wantOut:  "now: /set theme\nui.theme\nvalue    amber\nsource   default\ndefault  amber\nallowed  amber, glacier, nebula, jade, rose, mono\ndoc      amber | glacier | nebula | jade | rose | mono\n",
			wantErr:  "",
			wantCode: 0,
		},
		{
			name: "theme-unknown",
			run: func(t *testing.T) (string, string, int) {
				env, out, errb := b2RecordingEnv(t)
				code := runTheme(context.Background(), env, []string{"neon"})
				return out.String(), errb.String(), code
			},
			wantOut:  "now: /set theme\n",
			wantErr:  "theme is an enum; allowed: amber, glacier, nebula, jade, rose, mono\n",
			wantCode: 2,
		},
		{
			name: "theme-apply",
			run: func(t *testing.T) (string, string, int) {
				env, out, errb := b2RecordingEnv(t)
				if err := os.WriteFile(env.ConfigPath, []byte("defaults:\n  ui:\n    theme: amber\n"), 0600); err != nil {
					t.Fatal(err)
				}
				code := runTheme(context.Background(), env, []string{"rose"})
				return out.String(), errb.String(), code
			},
			wantOut:  "now: /set theme\napplied now\n",
			wantErr:  "",
			wantCode: 0,
		},
	}
	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			out, errs, code := c.run(t)
			checkB2Recording(t, c.name, out, errs, code, c.wantCode, c.wantOut, c.wantErr)
		})
	}
}
