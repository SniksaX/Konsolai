package ui

import (
	"fmt"
	"io"
	"strings"

	cmdresult "github.com/SniksaX/Konsolai/internal/result"
	"github.com/SniksaX/Konsolai/internal/ui/theme"
)

// ResultOptions configures the terminal result renderer. Out and Err are the
// same writers the historical command code used; Plain matches Env.Plain.
type ResultOptions struct {
	Out   io.Writer
	Err   io.Writer
	Plain bool
}

// ResultRenderer turns neutral command data into the historical terminal
// bytes: the same widths, padding, colours and stream routing.
type ResultRenderer struct {
	out   io.Writer
	errw  io.Writer
	plain bool
}

// NewResultRenderer returns a renderer. Nil writers default to io.Discard.
func NewResultRenderer(opts ResultOptions) *ResultRenderer {
	out, errw := opts.Out, opts.Err
	if out == nil {
		out = io.Discard
	}
	if errw == nil {
		errw = io.Discard
	}
	return &ResultRenderer{out: out, errw: errw, plain: opts.Plain}
}

// Render writes every item of res in order. Item style names map to the
// current theme; no ANSI leaves the data package.
func (r *ResultRenderer) Render(res cmdresult.Result) error {
	if r == nil {
		return nil
	}
	for _, it := range res.Items {
		if err := r.renderItem(it); err != nil {
			return err
		}
	}
	return nil
}

func (r *ResultRenderer) renderItem(it cmdresult.Item) error {
	switch v := it.(type) {
	case cmdresult.Text:
		return r.text(v)
	case cmdresult.Heading:
		_, err := fmt.Fprintln(r.out, Current().Heading(v.Text))
		return err
	case cmdresult.Runs:
		return r.runs(v)
	case cmdresult.Table:
		return r.table(v)
	case cmdresult.KeyValues:
		return r.keyValues(v)
	case cmdresult.List:
		return r.list(v)
	case cmdresult.Diff:
		return r.diff(v)
	case cmdresult.Status:
		return r.status(v)
	case cmdresult.Notice:
		return r.notice(v)
	case cmdresult.Progress:
		return r.progress(v)
	case cmdresult.Error:
		_, err := fmt.Fprintln(r.errw, v.Text)
		return err
	default:
		return nil
	}
}

func (r *ResultRenderer) text(v cmdresult.Text) error {
	if !v.Markdown {
		_, err := fmt.Fprint(r.out, v.Text)
		return err
	}
	rend := NewRenderer(r.out, r.plain)
	if _, err := rend.Write([]byte(v.Text)); err != nil {
		return err
	}
	return rend.Flush()
}

func (r *ResultRenderer) runs(v cmdresult.Runs) error {
	var b strings.Builder
	for _, run := range v.Runs {
		b.WriteString(r.paint(run.Style, run.Text))
	}
	_, err := fmt.Fprint(r.out, b.String())
	return err
}

func (r *ResultRenderer) table(v cmdresult.Table) error {
	widths := make([]int, len(v.Columns))
	header := false
	for i, c := range v.Columns {
		widths[i] = theme.DisplayWidth(c.Header)
		if c.Header != "" {
			header = true
		}
	}
	for _, row := range v.Rows {
		for i, c := range row {
			if i < len(widths) && theme.DisplayWidth(c.Text) > widths[i] {
				widths[i] = theme.DisplayWidth(c.Text)
			}
		}
	}
	if header {
		cells := make([]string, len(v.Columns))
		for i, c := range v.Columns {
			cell := c.Header
			if !(v.NoPad && i == len(v.Columns)-1) {
				cell = padResultCell(cell, widths[i], c.Align == cmdresult.AlignRight)
			}
			cells[i] = r.paint(c.Style, cell)
		}
		if _, err := fmt.Fprintln(r.out, strings.Join(cells, "  ")); err != nil {
			return err
		}
	}
	for _, row := range v.Rows {
		cells := make([]string, len(row))
		for i, c := range row {
			w := 0
			right := false
			if i < len(v.Columns) {
				w = widths[i]
				right = v.Columns[i].Align == cmdresult.AlignRight
			}
			cell := c.Text
			if !(v.NoPad && i == len(row)-1) {
				cell = padResultCell(cell, w, right)
			}
			cells[i] = r.paint(c.Style, cell)
		}
		if _, err := fmt.Fprintln(r.out, strings.Join(cells, "  ")); err != nil {
			return err
		}
	}
	return nil
}

func (r *ResultRenderer) keyValues(v cmdresult.KeyValues) error {
	width := 0
	for _, kv := range v.Rows {
		if n := theme.DisplayWidth(kv.Key); n > width {
			width = n
		}
	}
	for _, kv := range v.Rows {
		pad := strings.Repeat(" ", width-theme.DisplayWidth(kv.Key)+1)
		if _, err := fmt.Fprintf(r.out, "%s%s%s\n", kv.Key, pad, r.paint(kv.Style, kv.Value)); err != nil {
			return err
		}
	}
	return nil
}

func (r *ResultRenderer) list(v cmdresult.List) error {
	for i, item := range v.Items {
		bullet := "- "
		if v.Ordered {
			bullet = fmt.Sprintf("%d. ", i+1)
		}
		if _, err := fmt.Fprintln(r.out, bullet+item); err != nil {
			return err
		}
	}
	return nil
}

func (r *ResultRenderer) diff(v cmdresult.Diff) error {
	for _, f := range v.Files {
		if _, err := fmt.Fprintln(r.out, f.Path); err != nil {
			return err
		}
		if f.Diff != "" {
			if _, err := fmt.Fprintln(r.out, ColorDiff(f.Diff)); err != nil {
				return err
			}
		}
	}
	return nil
}

func (r *ResultRenderer) status(v cmdresult.Status) error {
	p := Current()
	for _, c := range v.Checks {
		mark := "✓"
		switch c.Level {
		case cmdresult.LevelOK:
			mark = p.Success("✓")
		case cmdresult.LevelWarn:
			mark = p.Warn("!")
		case cmdresult.LevelFail, cmdresult.LevelFailed:
			mark = p.Error("✗")
		}
		if _, err := fmt.Fprintf(r.out, "%s  %s  %s\n", mark, p.Muted(padResultCell(c.Label, 16, false)), c.Detail); err != nil {
			return err
		}
		if c.Level != cmdresult.LevelOK && c.Fix != "" {
			if _, err := fmt.Fprintf(r.out, "   %s\n", p.Muted("fix: "+c.Fix)); err != nil {
				return err
			}
		}
	}
	return nil
}

func (r *ResultRenderer) notice(v cmdresult.Notice) error {
	p := Current()
	text := v.Text
	switch v.Level {
	case cmdresult.LevelMuted:
		text = p.Muted(text)
	case cmdresult.LevelWarn:
		text = p.Warn(text)
	case cmdresult.LevelError:
		_, err := fmt.Fprintln(r.errw, p.Error(text))
		return err
	}
	_, err := fmt.Fprintln(r.out, text)
	return err
}

func (r *ResultRenderer) progress(v cmdresult.Progress) error {
	if v.Total > 0 {
		_, err := fmt.Fprintf(r.out, "%s %d/%d\n", v.Label, v.Current, v.Total)
		return err
	}
	_, err := fmt.Fprintln(r.out, v.Label)
	return err
}

func (r *ResultRenderer) paint(style, text string) string {
	p := Current()
	switch style {
	case cmdresult.StyleMuted:
		return p.Muted(text)
	case cmdresult.StyleAccent:
		return p.Accent(text)
	case cmdresult.StyleSuccess:
		return p.Success(text)
	case cmdresult.StyleWarn:
		return p.Warn(text)
	case cmdresult.StyleError:
		return p.Error(text)
	case cmdresult.StyleHeading:
		return p.Heading(text)
	case cmdresult.StyleMeta:
		return p.Meta(text)
	default:
		return text
	}
}

func padResultCell(s string, w int, right bool) string {
	n := theme.DisplayWidth(s)
	if n >= w {
		return s
	}
	pad := strings.Repeat(" ", w-n)
	if right {
		return pad + s
	}
	return s + pad
}
