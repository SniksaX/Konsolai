package commands

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/SniksaX/Konsolai/internal/docrender"
	"github.com/SniksaX/Konsolai/internal/result"
)

// saveData and pdfData are the neutral data paths for /save and /pdf. The
// file write and the PDF render stay inside the data function (a command side
// effect); only the feedback and error lines become items.
func saveData(ctx context.Context, env *Env, args []string) (result.Result, error) {
	return writeAnswerFileData(ctx, env, args, "md")
}

func pdfData(ctx context.Context, env *Env, args []string) (result.Result, error) {
	return writeAnswerFileData(ctx, env, args, "pdf")
}

func writeAnswerFileData(ctx context.Context, env *Env, args []string, format string) (result.Result, error) {
	file, force, errMsg := splitForce(args)
	usage := "usage: /save [file]"
	if format == "pdf" {
		usage = "usage: /pdf [file]"
	}
	if errMsg != "" {
		return result.Result{Items: []result.Item{result.Error{Text: usage}}, ExitCode: 2}, nil
	}
	title, body, ok := latestAnswer(ctx, env)
	if !ok || strings.TrimSpace(body) == "" {
		return result.Result{Items: []result.Item{result.Error{Text: "no answers"}}, ExitCode: 1}, nil
	}
	if file == "" {
		ext := ".md"
		if format == "pdf" {
			ext = ".pdf"
		}
		file = slugTitle(title) + ext
	}
	g, err := answerGuard(env)
	if err != nil {
		return result.Result{Items: []result.Item{result.Error{Text: err.Error()}}, ExitCode: 1}, nil
	}
	resolved, err := g.ResolvePath(file)
	if err != nil {
		return result.Result{Items: []result.Item{result.Error{Text: err.Error()}}, ExitCode: 1}, nil
	}
	if _, err := os.Stat(resolved); err == nil && !force {
		return result.Result{Items: []result.Item{result.Error{Text: "refusing to overwrite " + file + " (pass --force)"}}, ExitCode: 1}, nil
	} else if err != nil && !os.IsNotExist(err) {
		return result.Result{Items: []result.Item{result.Error{Text: err.Error()}}, ExitCode: 1}, nil
	}
	var data []byte
	if format == "pdf" {
		if _, err := renderChrome(); err != nil {
			return result.Result{Items: []result.Item{result.Error{Text: "pdf skipped: " + err.Error()}}, ExitCode: 1}, nil
		}
		rendered, err := docrender.Render(ctx, "pdf", file, body)
		if err != nil {
			return result.Result{Items: []result.Item{result.Error{Text: err.Error()}}, ExitCode: 1}, nil
		}
		data = rendered.Bytes
	} else {
		data = []byte(body)
		if !strings.HasSuffix(body, "\n") {
			data = append(data, '\n')
		}
	}
	if err := os.MkdirAll(filepath.Dir(resolved), 0755); err != nil {
		return result.Result{Items: []result.Item{result.Error{Text: err.Error()}}, ExitCode: 1}, nil
	}
	if err := os.WriteFile(resolved, data, 0644); err != nil {
		return result.Result{Items: []result.Item{result.Error{Text: err.Error()}}, ExitCode: 1}, nil
	}
	return result.Result{
		Items:       []result.Item{result.Text{Text: "saved " + file + " (" + formatSize(len(data)) + ")\n"}},
		SideEffects: []result.SideEffect{{Kind: "file_write", Path: resolved}},
	}, nil
}
