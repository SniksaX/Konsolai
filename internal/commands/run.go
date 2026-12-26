package commands

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/limits"
	"github.com/SniksaX/Konsolai/internal/repo"
	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/tools"
	"github.com/SniksaX/Konsolai/internal/ui"
)

// runNow and runElapsed are the clock seam for the executed-command line.
// They default to the wall clock; tests freeze them so the byte recordings of
// the approval path stay deterministic.
var (
	runNow     = time.Now
	runElapsed = time.Since
)

func runRun(ctx context.Context, env *Env, args []string) int {
	items := loadHistoryFixed(ctx, env, 1)
	if len(items) == 0 {
		fmt.Fprintln(env.errw(), "no answers")
		return 1
	}
	pairs := pairsFromMsgs(items[0].Msgs)
	if len(pairs) == 0 {
		fmt.Fprintln(env.errw(), "no answers")
		return 1
	}
	blocks := fenceBlocks(pairs[len(pairs)-1].Answer, "bash", "sh", "shell", "zsh")
	if len(blocks) == 0 {
		fmt.Fprintln(env.errw(), "no shell blocks")
		return 1
	}
	idx := 0
	if len(blocks) == 1 {
		idx = 0
	} else {
		if len(args) == 0 {
			for i, b := range blocks {
				fmt.Fprintf(env.out(), "%d  %s\n", i+1, clipTitle(b))
			}
			fmt.Fprintln(env.errw(), "usage: /run <k>")
			return 2
		}
		k, errMsg := parseN(args, 0, len(blocks))
		if errMsg != "" || k < 1 || k > len(blocks) {
			fmt.Fprintln(env.errw(), "usage: /run <k>")
			return 2
		}
		idx = k - 1
	}
	cmd := blocks[idx]
	fmt.Fprintln(env.out(), cmd)
	root := repo.Root(env.Cwd)
	g, err := safety.NewAt(root, env.Cwd)
	if err != nil {
		fmt.Fprintln(env.errw(), "konsolai:", err)
		return 1
	}
	outw := env.out()
	if !env.Plain {
		outw = ui.NewGutter(outw)
	}
	limits.Shared().SetMax(env.Profile.MemoryLimit())
	reg := tools.NewRegistry(g, outw, nil, nil, nil, tools.Options{
		ShellDefaultTimeout: env.Profile.ShellDefaultTimeout(),
		ShellMaxTimeout:     env.Profile.ShellMaxTimeout(),
		ShellWaitDelay:      env.Profile.ShellWaitDelay(),
		Busy:                ui.ToolBusy,
		Quiet: func(label string, silence time.Duration) tools.QuietSink {
			return ui.ToolQuiet(label, silence)
		},
		ExtraSensitive: env.Profile.Safety.ExtraSensitivePaths,
		Config:         env.ConfigSvc,
	})
	tool, ok := reg.Get("run_shell")
	if !ok {
		return 1
	}
	raw, _ := json.Marshal(map[string]string{"cmd": cmd})
	act, err := tool.Prepare(string(raw))
	if err != nil {
		fmt.Fprintln(env.errw(), err)
		return 1
	}
	if act.Kind() != tools.ReadOnly && !env.Yes {
		port := confirmPort(env)
		if port == nil {
			port = terminalConfirmPort()
		}
		d, err := askConfirm(context.Background(), port, interaction.RunConfirmQuestion(act.Summary(), act.Preview()))
		if err != nil {
			fmt.Fprintln(env.errw(), err)
			return 1
		}
		if d != interaction.Approve && d != interaction.ApproveAll {
			return 3
		}
	}
	start := runNow()
	res, err := act.Run(ctx)
	elapsed := runElapsed(start)
	if err != nil {
		fmt.Fprintln(env.errw(), err)
		return 1
	}
	if res.HiddenLines > 0 {
		fmt.Fprintln(env.out(), ui.ToolHiddenLines(res.HiddenLines))
	}
	mark := "✓"
	if res.IsError {
		mark = "✗"
	}
	fmt.Fprintf(env.out(), "%s %s · %s\n", mark, res.Meta, elapsed.Round(time.Millisecond))
	if sid := items[0].ID; sid != "" && !items[0].Chat && env.Mem != nil && env.Mem.Store() != nil {
		s := env.Mem.Store()
		seq, err := s.NextSeq(ctx, sid)
		if err == nil {
			_ = s.RecordAction(ctx, store.ActionIn{
				SessionID: sid, Seq: seq, Tool: "run_shell", Args: raw,
				Kind: act.Kind().String(), Decision: "auto", IsError: res.IsError,
				Meta: res.Meta, Duration: elapsed, Output: res.Output, Place: interaction.PlaceHost,
			})
			_ = s.TouchSession(ctx, sid)
		}
	}
	if res.IsError {
		return 1
	}
	return 0
}
