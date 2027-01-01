package commands

import (
	"context"
	"errors"
	"fmt"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/result"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/trace"
	"github.com/SniksaX/Konsolai/internal/turn"
)

// historyManageData parses the /history management forms:
//
//	/history delete <n>                     delete one session of the list
//	/history clear --project|--all [--facts] clear the project's or the
//	                                         profile's session history
//
// handled is false for the listing forms, which historyData keeps. Every
// destructive form asks through Env.Interactor first (SetConfirm question, the
// same typed confirmation /set reset and /run use); a rejection is a cancelled
// action, never a side effect.
func historyManageData(ctx context.Context, env *Env, args []string) (res result.Result, handled bool, err error) {
	if len(args) == 0 {
		return result.Result{}, false, nil
	}
	switch args[0] {
	case "delete":
		return historyDeleteData(ctx, env, args[1:]), true, nil
	case "clear":
		return historyClearData(ctx, env, args[1:]), true, nil
	}
	return result.Result{}, false, nil
}

// historyDeleteData performs /history delete <n>.
func historyDeleteData(ctx context.Context, env *Env, args []string) result.Result {
	if len(args) != 1 {
		return historyUsage("usage: /history delete <n>")
	}
	n, errMsg := parseN(args, 0, 50)
	if errMsg != "" || n < 1 {
		return historyUsage("usage: /history delete <n>")
	}
	hm, res, ok := historyManageServiceOf(env)
	if !ok {
		return res
	}
	items := loadHistory(ctx, env, 50, false)
	if n > len(items) || items[n-1].ID == "" {
		return result.Result{Items: []result.Item{result.Error{Text: "no such session"}}, ExitCode: 1}
	}
	item := items[n-1]
	question := interaction.SetConfirmQuestion(fmt.Sprintf(
		"delete session %d: %s? this cannot be undone", n, clipTitle(item.Title)))
	decision, err := askHistoryConfirm(ctx, env, question)
	if err != nil {
		return result.Result{Items: []result.Item{result.Error{Text: "konsolai: " + err.Error()}}, ExitCode: 1}
	}
	if decision != interaction.Approve && decision != interaction.ApproveAll {
		return result.Result{Items: []result.Item{result.Notice{Level: result.LevelWarn, Text: "canceled"}}, ExitCode: 3}
	}
	counts, err := hm.DeleteSession(ctx, env.Profile.Name, item.ID)
	if errors.Is(err, session.ErrSessionNotFound) {
		return result.Result{Items: []result.Item{result.Error{Text: "no such session"}}, ExitCode: 1}
	}
	if err != nil {
		return result.Result{Items: []result.Item{result.Error{Text: "konsolai: delete session: " + err.Error()}}, ExitCode: 1}
	}
	// The local last-session copy must not survive the deleted session.
	_ = memory.ClearLast()
	return result.Result{Items: []result.Item{result.Notice{Level: result.LevelInfo, Text: fmt.Sprintf(
		"deleted session %d (%d messages, %d actions, %d file changes)",
		n, counts.Messages, counts.Actions, counts.FileChanges)}}}
}

// historyClearData performs /history clear --project|--all [--facts].
func historyClearData(ctx context.Context, env *Env, args []string) result.Result {
	all, includeFacts, errMsg := parseHistoryClearArgs(args)
	if errMsg != "" {
		return historyUsage(errMsg)
	}
	hm, res, ok := historyManageServiceOf(env)
	if !ok {
		return res
	}
	var title string
	if all {
		title = "clear all of this profile's session history, also the conversations of teams and their open runs?"
	} else {
		title = "clear this project's session history?"
	}
	title += " messages, actions and file changes are deleted; facts are kept"
	if includeFacts {
		if all {
			title += " except this profile's user facts and the cleared projects' facts"
		} else {
			title += " except this project's facts"
		}
	}
	title += "."
	decision, err := askHistoryConfirm(ctx, env, interaction.SetConfirmQuestion(title))
	if err != nil {
		return result.Result{Items: []result.Item{result.Error{Text: "konsolai: " + err.Error()}}, ExitCode: 1}
	}
	if decision != interaction.Approve && decision != interaction.ApproveAll {
		return result.Result{Items: []result.Item{result.Notice{Level: result.LevelWarn, Text: "canceled"}}, ExitCode: 3}
	}
	if all {
		busy, err := turn.TeamsKeepHistory(ctx, hm, env.Profile.Name)
		if err != nil {
			return result.Result{Items: []result.Item{result.Error{Text: "konsolai: clear history: " + err.Error()}}, ExitCode: 1}
		}
		if busy {
			return result.Result{Items: []result.Item{result.Error{Text: "a team works in another Konsolai; stop it before clearing history"}}, ExitCode: 1}
		}
	}
	dropRuns := turn.ClearTeamRuns(ctx, hm)
	counts, err := hm.ClearSessions(ctx, env.Profile.Name, env.Cwd, all, includeFacts)
	if err != nil {
		return result.Result{Items: []result.Item{result.Error{Text: "konsolai: clear history: " + err.Error()}}, ExitCode: 1}
	}
	_ = memory.ClearLast()
	if err := dropRuns(ctx); err != nil {
		trace.Error("team", "the files of a cleared history", "error", err)
	}
	items := []result.Item{result.Notice{Level: result.LevelInfo, Text: fmt.Sprintf(
		"cleared %d sessions (%d messages, %d actions, %d file changes, %d turn stats)",
		counts.Sessions, counts.Messages, counts.Actions, counts.FileChanges, counts.TurnStats)}}
	if includeFacts {
		items = append(items, result.Notice{Level: result.LevelInfo, Text: fmt.Sprintf(
			"removed %d user facts and %d project facts", counts.UserFacts, counts.ProjectFacts)})
	}
	return result.Result{Items: items}
}

// parseHistoryClearArgs parses exactly one scope flag and the optional fact
// flag. The error text is the usage line the caller renders.
func parseHistoryClearArgs(args []string) (all, includeFacts bool, errMsg string) {
	const usage = "usage: /history clear --project|--all [--facts]"
	scope := ""
	for _, arg := range args {
		switch arg {
		case "--project":
			if scope != "" {
				return false, false, usage
			}
			scope = "project"
		case "--all":
			if scope != "" {
				return false, false, usage
			}
			scope = "all"
		case "--facts":
			includeFacts = true
		default:
			return false, false, usage
		}
	}
	if scope == "" {
		return false, false, usage
	}
	return scope == "all", includeFacts, ""
}

// historyManageServiceOf resolves the session service and the error result to
// return when it is unavailable.
func historyManageServiceOf(env *Env) (session.Service, result.Result, bool) {
	if env == nil || env.Mem == nil {
		return nil, result.Result{Items: []result.Item{result.Error{Text: historyNoStore}}, ExitCode: 1}, false
	}
	svc := env.Mem.Service()
	if svc == nil {
		return nil, result.Result{Items: []result.Item{result.Error{Text: historyNoStore}}, ExitCode: 1}, false
	}
	return svc, result.Result{}, true
}

// historyNoStore is the historical memory-disabled message.
const historyNoStore = "memory is not configured (see ~/.config/konsolai/config.yaml)"

// historyUsage renders one usage error with exit code 2.
func historyUsage(msg string) result.Result {
	return result.Result{Items: []result.Item{result.Error{Text: msg}}, ExitCode: 2}
}

// askHistoryConfirm asks one destructive-history question through the typed
// interaction port, with the same fresh terminal fallback the other commands
// use when no interactor is installed.
func askHistoryConfirm(ctx context.Context, env *Env, q interaction.Question) (interaction.Decision, error) {
	port := confirmPort(env)
	if port == nil {
		port = terminalConfirmPort()
	}
	return askConfirm(ctx, port, q)
}
