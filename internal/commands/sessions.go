package commands

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/result"
	"github.com/SniksaX/Konsolai/internal/turn"
)

func runHistory(ctx context.Context, env *Env, args []string) int {
	res, err := historyData(ctx, env, args)
	return renderCommandResult(env, res, err)
}

// historyData is the typed data path for /history: one no-pad table keeps the
// historical column widths and the frozen unpadded working-directory column.
func historyData(ctx context.Context, env *Env, args []string) (result.Result, error) {
	n, here, errMsg := parseHistoryArgs(args)
	if errMsg != "" {
		return result.Result{Items: []result.Item{result.Error{Text: errMsg}}, ExitCode: 2}, nil
	}
	items := loadHistory(ctx, env, n, here)
	if len(items) == 0 {
		return result.Result{Items: []result.Item{result.Notice{Level: result.LevelInfo, Text: "no sessions"}}}, nil
	}
	rows := make([][]result.Cell, len(items))
	for i, it := range items {
		cwdStyle := result.StyleNone
		if it.Other {
			cwdStyle = result.StyleMuted
		}
		rows[i] = []result.Cell{
			{Text: strconv.Itoa(i + 1)},
			{Text: ageLabel(it.Age), Style: result.StyleMuted},
			{Text: orDash(it.Mode), Style: result.StyleAccent},
			{Text: orDash(it.Status), Style: historyStatusStyle(it.Status)},
			{Text: clipTitle(it.Title)},
			{Text: orDash(it.CWD), Style: cwdStyle},
		}
	}
	columns := []result.Column{{Align: result.AlignRight}, {}, {}, {}, {}, {}}
	return result.Result{Items: []result.Item{
		result.Table{Columns: columns, Rows: rows, NoPad: true},
	}}, nil
}

// historyStatusStyle names the outcome colour of a session row.
func historyStatusStyle(status string) string {
	switch status {
	case "failed":
		return result.StyleError
	case "aborted":
		return result.StyleWarn
	case "finished":
		return result.StyleMuted
	}
	return result.StyleNone
}

func parseHistoryArgs(args []string) (int, bool, string) {
	n := 10
	here := false
	seenN := false
	for _, a := range args {
		if a == "--here" || a == "here" {
			here = true
			continue
		}
		if seenN {
			return 0, false, "usage: /history [n] [--here]"
		}
		v, errMsg := parseN([]string{a}, 10, 50)
		if errMsg != "" {
			return 0, false, errMsg
		}
		n = v
		seenN = true
	}
	return n, here, ""
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func runShow(ctx context.Context, env *Env, args []string) int {
	res, err := showData(ctx, env, args)
	return renderCommandResult(env, res, err)
}

// showData is the typed data path for /show: the committed markdown replays the
// session pairs and the renderer keeps the historical bytes.
func showData(ctx context.Context, env *Env, args []string) (result.Result, error) {
	n, errMsg := parseN(args, 0, 50)
	if errMsg != "" || n < 1 {
		return result.Result{Items: []result.Item{result.Error{Text: "usage: /show <n>"}}, ExitCode: 2}, nil
	}
	items := loadHistory(ctx, env, 50, false)
	if n > len(items) {
		return result.Result{Items: []result.Item{result.Error{Text: "no such session"}}, ExitCode: 1}, nil
	}
	pairs := pairsFromMsgs(items[n-1].Msgs)
	var b strings.Builder
	for _, p := range pairs {
		b.WriteString("### Prompt\n\n" + p.Prompt + "\n\n### Answer\n\n" + p.Answer + "\n\n")
	}
	return result.Result{Items: []result.Item{result.Text{Text: b.String(), Markdown: true}}}, nil
}

func runResume(ctx context.Context, env *Env, args []string) int {
	if len(args) < 2 {
		fmt.Fprintln(env.errw(), "usage: /resume <n> \"<request>\"")
		return 2
	}
	n, errMsg := parseN(args[:1], 0, 50)
	if errMsg != "" || n < 1 {
		fmt.Fprintln(env.errw(), "usage: /resume <n> \"<request>\"")
		return 2
	}
	req := strings.TrimSpace(args[1])
	if req == "" {
		fmt.Fprintln(env.errw(), "usage: /resume <n> \"<request>\"")
		return 2
	}
	items := loadHistory(ctx, env, 50, false)
	if n > len(items) {
		fmt.Fprintln(env.errw(), "no such session")
		return 1
	}
	it := items[n-1]
	tReq := turn.Request{
		Text: req, Yes: env.Yes, Cwd: env.Cwd, ResumeSession: it.ID, Plain: env.Plain,
	}
	if env.RunTurn != nil {
		return env.RunTurn(ctx, tReq).ExitCode
	}
	if env.Runner == nil {
		fmt.Fprintln(env.errw(), "konsolai: runner not available")
		return 1
	}
	res := env.Runner.RunTurn(ctx, tReq)
	return res.ExitCode
}

func runNew(ctx context.Context, env *Env, _ []string) int {
	if env.InRepl {
		if env.OnNewSession != nil {
			env.OnNewSession()
		}
		fmt.Fprintln(env.out(), "next request starts a new session")
		return 0
	}
	if env.CloseAll != nil {
		if err := env.CloseAll(ctx); err != nil {
			fmt.Fprintln(env.errw(), "konsolai:", err)
			return 1
		}
	} else if env.Mem != nil {
		if s := env.Mem.Store(); s != nil {
			pid := projectIDOf(ctx, env)
			if _, err := s.CloseSessions(ctx, env.Profile.Name, pid, env.Cwd); err != nil {
				fmt.Fprintln(env.errw(), "konsolai:", err)
				return 1
			}
		}
	}
	_ = memory.ClearLast()
	fmt.Fprintln(env.out(), "next request starts a new session")
	return 0
}

func runDiff(ctx context.Context, env *Env, args []string) int {
	res, err := diffData(ctx, env, args)
	return renderCommandResult(env, res, err)
}

// diffData is the typed data path for /diff: one Diff item with the session's
// file diffs, the historical no-change notice and error items.
func diffData(ctx context.Context, env *Env, args []string) (result.Result, error) {
	n := 1
	if len(args) > 0 {
		var errMsg string
		n, errMsg = parseN(args, 1, 50)
		if errMsg != "" {
			return result.Result{Items: []result.Item{result.Error{Text: errMsg}}, ExitCode: 2}, nil
		}
	}
	items := loadHistory(ctx, env, 50, false)
	if n > len(items) || len(items) == 0 {
		return result.Result{Items: []result.Item{result.Error{Text: "no such session"}}, ExitCode: 1}, nil
	}
	it := items[n-1]
	chs := it.Changes
	if len(chs) == 0 && it.ID != "" && env.Mem != nil && env.Mem.Store() != nil {
		rows, err := env.Mem.Store().ListFileChanges(ctx, it.ID)
		if err != nil {
			return result.Result{Items: []result.Item{result.Error{Text: "konsolai: " + err.Error()}}, ExitCode: 1}, nil
		}
		for _, c := range rows {
			chs = append(chs, fileChange{Path: c.Path, Diff: c.Diff})
		}
	}
	if len(chs) == 0 {
		return result.Result{Items: []result.Item{result.Notice{Level: result.LevelInfo, Text: "no file changes"}}}, nil
	}
	files := make([]result.FileDiff, 0, len(chs))
	for _, c := range chs {
		files = append(files, result.FileDiff{Path: c.Path, Diff: c.Diff})
	}
	return result.Result{Items: []result.Item{result.Diff{Files: files}}}, nil
}
