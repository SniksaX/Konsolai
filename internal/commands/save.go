package commands

import (
	"context"
	"fmt"
	"os"
	"strings"
	"unicode"

	"github.com/SniksaX/Konsolai/internal/docrender"
	"github.com/SniksaX/Konsolai/internal/repo"
	"github.com/SniksaX/Konsolai/internal/safety"
)

var renderChrome = docrender.FindChrome

// runSave and runPDF are the compatibility wrappers for the legacy Run fields;
// the data paths live in save_result.go.
func runSave(ctx context.Context, env *Env, args []string) int {
	res, err := saveData(ctx, env, args)
	return renderCommandResult(env, res, err)
}

func runPDF(ctx context.Context, env *Env, args []string) int {
	res, err := pdfData(ctx, env, args)
	return renderCommandResult(env, res, err)
}

func splitForce(args []string) (file string, force bool, errMsg string) {
	var files []string
	for _, a := range args {
		if a == "--force" {
			force = true
			continue
		}
		files = append(files, a)
	}
	if len(files) > 1 {
		return "", false, "usage"
	}
	if len(files) == 1 {
		file = files[0]
	}
	return file, force, ""
}

func latestAnswer(ctx context.Context, env *Env) (title, body string, ok bool) {
	for _, it := range loadHistoryFixed(ctx, env, 5) {
		ps := pairsFromMsgs(it.Msgs)
		if len(ps) == 0 {
			continue
		}
		return it.Title, ps[len(ps)-1].Answer, true
	}
	return "", "", false
}

func answerGuard(env *Env) (*safety.Guard, error) {
	cwd := env.Cwd
	if cwd == "" {
		var err error
		cwd, err = os.Getwd()
		if err != nil {
			return nil, fmt.Errorf("commands: cwd: %w", err)
		}
	}
	return safety.NewAt(repo.Root(cwd), cwd)
}

func slugTitle(title string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(title) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			dash = false
			continue
		}
		if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	name := strings.Trim(b.String(), "-")
	if name == "" {
		name = "answer"
	}
	if len(name) > 60 {
		name = strings.Trim(name[:60], "-")
	}
	if name == "" {
		name = "answer"
	}
	return name
}
