package ui

import (
	"fmt"
	"strings"

	"github.com/SniksaX/Konsolai/internal/diff"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/ui/theme"
)

// fileDiff is the diff of one file as it is drawn: a line with its name and its
// counts, then each line with its number.
type fileDiff struct {
	name           string
	notes          []string // such as a new file mode, above the lines
	lines          []diffLine
	added, removed int
}

type diffLine struct {
	number int // 0 for a gap between two parts of the file
	kind   diff.LineKind
	text   string
}

// readDiff reads unified diffs, one file after the other. rest are the lines
// after a diff that do not belong to it.
func readDiff(text string) (files []*fileDiff, rest []string) {
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	kinds := diff.Kinds(lines)
	var f *fileDiff
	open := func(name string) {
		f = &fileDiff{name: name}
		files = append(files, f)
	}
	left, right, named, hunk := 0, 0, false, false
	for i, l := range lines {
		if strings.HasPrefix(l, "diff --git ") { // never a line of a file: those have a sign
			kinds[i] = diff.Header
		}
		switch kinds[i] {
		case diff.Header:
			hunk = hunk && strings.HasPrefix(l, `\`)
			switch {
			case strings.HasPrefix(l, "diff "):
				l = strings.TrimPrefix(l, "diff --git a/")
				open(l[:max((len(l)-len(" b/"))/2, 0)]) // both names are the same
				named = true
			case strings.HasPrefix(l, "--- "):
				if f == nil || !named || len(f.lines) > 0 {
					open(strings.TrimPrefix(l[4:], "a/"))
				}
				named = true
			case strings.HasPrefix(l, "+++ "):
				if name := strings.TrimPrefix(l[4:], "b/"); f != nil && name != "/dev/null" && f.name == "/dev/null" {
					f.name = name
				}
			case f != nil:
				f.lines = append(f.lines, diffLine{kind: diff.Header, text: strings.TrimPrefix(l, `\ `)})
			}
			continue
		case diff.Hunk:
			if f == nil {
				open("")
			}
			hunk = true
			if len(f.lines) > 0 {
				f.lines = append(f.lines, diffLine{})
			}
			_, _ = fmt.Sscanf(l, "@@ -%d", &left)
			if _, after, ok := strings.Cut(l, " +"); ok {
				_, _ = fmt.Sscanf(after, "%d", &right)
			}
			continue
		case diff.Added:
			if f != nil {
				f.added++
				f.lines = append(f.lines, diffLine{right, diff.Added, l[1:]})
				right++
				continue
			}
		case diff.Removed:
			if f != nil {
				f.removed++
				f.lines = append(f.lines, diffLine{left, diff.Removed, l[1:]})
				left++
				continue
			}
		case diff.Context:
			if f != nil && hunk && (strings.HasPrefix(l, " ") || l == "" && i+1 < len(lines) && strings.IndexAny(lines[i+1], " +-") == 0) {
				f.lines = append(f.lines, diffLine{right, diff.Context, strings.TrimPrefix(l, " ")})
				left, right = left+1, right+1
				continue
			}
			if f != nil && len(f.lines) == 0 && l != "" {
				f.notes = append(f.notes, l)
				continue
			}
		}
		if strings.TrimSpace(l) != "" || len(rest) > 0 {
			rest = append(rest, l)
		}
	}
	return files, rest
}

// body draws the lines. The numbers take pad columns.
func (f *fileDiff) body(pad int) block {
	return func(width int) (out []string) {
		space := strings.Repeat(" ", pad)
		for _, n := range f.notes {
			out = append(out, hang(space+"  ", []seg{plain(space + "  ")}, n, asMuted, width)...)
		}
		for _, l := range f.lines {
			switch {
			case l.kind == diff.Header:
				out = append(out, hang(space+"  ", []seg{plain(space + "  ")}, l.text, asMuted, width)...)
				continue
			case l.number == 0 && l.kind == 0:
				out = append(out, space[:max(pad-1, 0)]+asSubtle("⋮"))
				continue
			}
			var style func(string) string
			switch l.kind {
			case diff.Added:
				style = asSuccess
			case diff.Removed:
				style = asError
			}
			number := fmt.Sprintf("%*d", pad, l.number)
			for i, part := range wrapCells(reveal(l.text), width-len(number)-4) {
				head := asMuted(number) + "  "
				sign := string(rune(l.kind)) + " "
				if i > 0 {
					head, sign = strings.Repeat(" ", len(number)+2), "  "
				}
				if text := strings.TrimRight(sign+part, " "); text != "" {
					out = append(out, head+styled(seg{text, style}))
				} else {
					out = append(out, strings.TrimRight(head, " "))
				}
			}
		}
		return out
	}
}

// diffBlocks draws the diffs above a question. files says what kind of change
// each one is.
func diffBlocks(text string, files []interaction.ReviewFile) (out []block) {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	list, rest := readDiff(text)
	for _, f := range list {
		what, first := "", ""
		for _, r := range files {
			if r.Path == f.name || strings.Trim(r.Path, `"`) == f.name {
				what, first = fileWords(r), r.Matters
			}
		}
		out = append(out, func(width int) []string {
			left := []seg{plain(" "), {reveal(f.name), theme.Bold}}
			if first != "" {
				left = append(left, plain("  "), seg{first, asWarn})
			}
			if what != "" {
				left = append(left, plain("  "), muted(what))
			}
			var head []string
			right := lineCells(f.added, f.removed)
			switch {
			case f.added+f.removed == 0:
				right = nil
			case f.removed == 0:
				right = right[:1]
			default: // the columns of a diff stand closer
				right = append(right[:1:1], seg{fmt.Sprintf("%4s", fmt.Sprintf("-%d", f.removed)), asError})
			}
			if segsWidth(left)+segsWidth(right)+2 <= width {
				head = []string{apart(width, left, right)}
			} else {
				for _, l := range wrapCells(reveal(f.name), width-1) {
					head = append(head, " "+theme.Bold(l))
				}
				if first != "" {
					head = append(head, hang("   ", []seg{plain("   ")}, first, asWarn, width)...)
				}
				text := strings.TrimPrefix(what+fmt.Sprintf(", +%d -%d", f.added, f.removed), ", ")
				head = append(head, hang("   ", []seg{plain("   ")}, text, asMuted, width)...)
			}
			return append(head, f.body(6)(width)...)
		})
	}
	if len(rest) > 0 {
		out = append(out, func(width int) []string { return indented(say(nil, rest...)(width - 1)) })
	}
	return out
}

func indented(lines []string) []string {
	for i, l := range lines {
		if l != "" {
			lines[i] = " " + l
		}
	}
	return lines
}

// fileWords says what kind of change a file of a question is, and what the user
// must know about it, without its Matters.
func fileWords(f interaction.ReviewFile) string {
	words := []string{f.Kind}
	if f.Test {
		words = append(words, "test file")
	}
	switch {
	case f.Files > 0 && f.Hidden == "":
		words[0] = f.Kind + " folder"
		words = append(words, "not shown")
	case f.Hidden != "" && !f.Approved:
		words = append(words, "not shown: "+f.Hidden)
	case f.Hidden != "":
		words = append(words, f.Hidden)
	}
	switch {
	case f.Approved && f.Hidden == "":
		words = append(words, "you approved it")
	case f.Why != "" && !f.Approved:
		words = append(words, f.Why, "it needs a yes of its own")
	}
	if f.RunsLater && f.Why == "" && f.Files == 0 && !strings.HasPrefix(f.Matters, "can run code later") {
		words = append(words, "runs or steers something later")
	}
	if f.Deleted > 0 {
		words = append(words, fmt.Sprintf("%d deleted", f.Deleted))
	}
	return strings.Join(words, ", ")
}
