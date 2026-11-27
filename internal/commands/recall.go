package commands

import (
	"context"
	"strings"

	"github.com/SniksaX/Konsolai/internal/rag"
	"github.com/SniksaX/Konsolai/internal/result"
)

func runRecall(ctx context.Context, env *Env, args []string) int {
	res, err := recallData(ctx, env, args)
	return renderCommandResult(env, res, err)
}

// recallData is the typed data path for /recall: the formatted hits as one
// Text item and the historical refusals as Error items.
func recallData(ctx context.Context, env *Env, args []string) (result.Result, error) {
	query, scope, ok := parseRecallArgs(args)
	if !ok {
		return result.Result{Items: []result.Item{result.Error{Text: `usage: /recall "<query>" [--scope sessions|code|web|all]`}}, ExitCode: 2}, nil
	}
	if env.Mem == nil || env.Mem.Store() == nil || env.Embed == nil {
		return result.Result{Items: []result.Item{result.Error{Text: "rag is not configured"}}, ExitCode: 1}, nil
	}
	st := env.Mem.Store()
	if !st.RAGAvailable(ctx) {
		return result.Result{Items: []result.Item{result.Error{Text: "rag unavailable"}}, ExitCode: 1}, nil
	}
	hits, err := rag.SearchTune(ctx, st, env.Embed, env.Embed, env.Profile.Name, env.ProjectID, query, scope, 6, rag.TuneFrom(env.Profile))
	if err != nil {
		return result.Result{Items: []result.Item{result.Error{Text: "konsolai: " + err.Error()}}, ExitCode: 1}, nil
	}
	out := rag.FormatHits(hits)
	if !strings.HasSuffix(out, "\n") {
		out += "\n"
	}
	return result.Result{Items: []result.Item{result.Text{Text: out}}}, nil
}

func parseRecallArgs(args []string) (query, scope string, ok bool) {
	scope = "all"
	var parts []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--scope" {
			if i+1 >= len(args) {
				return "", "", false
			}
			i++
			scope = strings.ToLower(args[i])
			continue
		}
		if strings.HasPrefix(a, "--scope=") {
			scope = strings.ToLower(strings.TrimPrefix(a, "--scope="))
			continue
		}
		parts = append(parts, a)
	}
	query = strings.TrimSpace(strings.Join(parts, " "))
	if query == "" {
		return "", "", false
	}
	switch scope {
	case "sessions", "code", "web", "all":
		return query, scope, true
	default:
		return "", "", false
	}
}
