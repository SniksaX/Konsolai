package turn

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/SniksaX/Konsolai/internal/configsvc"
	"github.com/SniksaX/Konsolai/internal/quote"
	"github.com/SniksaX/Konsolai/internal/redact"
	"github.com/SniksaX/Konsolai/internal/repo"
	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/tools"
)

const attachCap = 32 * 1024

type Attachment struct {
	Path    string
	Display string
	Size    int
	Body    string
}

func ExpandMentions(ctx context.Context, cwd, text string) (string, []Attachment) {
	return ExpandMentionsWithConfig(ctx, cwd, text, nil, nil)
}

// ExpandMentionsWithExtra is ExpandMentions with the profile's extra sensitive
// globs, so an attached outline registry classifies writes the same way.
func ExpandMentionsWithExtra(ctx context.Context, cwd, text string, extra []string) (string, []Attachment) {
	return ExpandMentionsWithConfig(ctx, cwd, text, extra, nil)
}

// ExpandMentionsWithConfig is ExpandMentionsWithExtra with the process config
// service, so an attached outline registry reads protection from the service.
func ExpandMentionsWithConfig(ctx context.Context, cwd, text string, extra []string, svc *configsvc.Service) (string, []Attachment) {
	if strings.TrimSpace(text) == "" {
		return text, nil
	}
	g, err := safety.NewAt(repo.Root(cwd), cwd)
	if err != nil {
		return text, nil
	}
	var atts []Attachment
	rest := replaceMentions(text, func(tok string) (string, bool) {
		att, ok := loadAttach(ctx, g, cwd, tok, extra, svc)
		if ok {
			atts = append(atts, att)
		}
		return "", ok
	})
	if len(atts) == 0 {
		return text, nil
	}
	quoted, rest := quote.Split(rest)
	out := quoted + strings.TrimRightFunc(strings.ReplaceAll(rest, `\@`, "@"), unicode.IsSpace)
	if quoted == "" {
		out = strings.TrimSpace(out)
	}
	var blocks strings.Builder
	blocks.WriteString(out)
	for _, a := range atts {
		blocks.WriteString("\n\n<attached path=\"")
		blocks.WriteString(a.Display)
		blocks.WriteString("\">\n")
		blocks.WriteString(a.Body)
		blocks.WriteString("\n</attached>")
	}
	return blocks.String(), atts
}

// replaceMentions puts another text in the place of each @name that replace
// takes. A \@ is no mention and stays as it is, and so does everything in the
// quote at the start of a message.
func replaceMentions(text string, replace func(tok string) (string, bool)) string {
	var b strings.Builder
	quoted, text := quote.Split(text)
	b.WriteString(quoted)
	i := 0
	for i < len(text) {
		if strings.HasPrefix(text[i:], `\@`) {
			b.WriteString(`\@`)
			i += 2
			continue
		}
		if text[i] == '@' && (i == 0 || isWordBoundary(rune(text[i-1]))) {
			j := i + 1
			for j < len(text) && !isTokenEnd(rune(text[j])) {
				j++
			}
			if tok := text[i+1 : j]; tok != "" {
				if with, ok := replace(tok); ok {
					b.WriteString(with)
					i = j
					continue
				}
			}
		}
		b.WriteByte(text[i])
		i++
	}
	return b.String()
}

func isWordBoundary(r rune) bool {
	return unicode.IsSpace(r) || r == '(' || r == '[' || r == '{' || r == '"' || r == '\''
}

func isTokenEnd(r rune) bool {
	return unicode.IsSpace(r) || r == ',' || r == ';' || r == ')' || r == ']' || r == '}'
}

func loadAttach(ctx context.Context, g *safety.Guard, cwd, tok string, extra []string, svc *configsvc.Service) (Attachment, bool) {
	abs, err := g.ResolvePath(tok)
	if err != nil {
		return Attachment{}, false
	}
	if _, err := os.Stat(abs); err != nil {
		return Attachment{}, false
	}
	rel := tok
	if r, err := filepath.Rel(cwd, abs); err == nil {
		rel = filepath.ToSlash(r)
	}
	body, n := attachBody(ctx, g, cwd, abs, extra, svc)
	return Attachment{Path: abs, Display: rel, Size: n, Body: body}, true
}

func attachBody(ctx context.Context, g *safety.Guard, cwd, abs string, extra []string, svc *configsvc.Service) (string, int) {
	fi, err := os.Stat(abs)
	if err != nil {
		return "", 0
	}
	if fi.IsDir() {
		rel, err := filepath.Rel(cwd, abs)
		if err != nil {
			rel = abs
		}
		lister := func(context.Context) ([]string, error) { return repo.Files(ctx, repo.Root(cwd)) }
		reg := tools.NewRegistry(g, io.Discard, lister, nil, nil, tools.Options{ExtraSensitive: extra, Config: svc})
		t, ok := reg.Get("outline")
		if !ok {
			return "", 0
		}
		act, err := t.Prepare(`{"path":` + quoteJSON(filepath.ToSlash(rel)) + `}`)
		if err != nil {
			return err.Error(), 0
		}
		res, err := act.Run(ctx)
		if err != nil {
			return err.Error(), 0
		}
		return res.Output, len(res.Output)
	}
	b, err := os.ReadFile(abs)
	if err != nil {
		return err.Error(), 0
	}
	b, _ = safety.ModelView(abs, b)
	n := len(b)
	text := string(b)
	if n > attachCap {
		text = string(b[:attachCap]) + "\n[truncated]"
	}
	if redact.SensitivePath(abs) {
		text, _ = redact.MaskValues(text)
	}
	return text, n
}

func quoteJSON(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '\\', '"':
			b.WriteByte('\\')
			b.WriteRune(r)
		case '\n':
			b.WriteString(`\n`)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}
