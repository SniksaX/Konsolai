package repl

import (
	"fmt"
	"strings"

	"github.com/SniksaX/Konsolai/internal/commands"
	"github.com/SniksaX/Konsolai/internal/turn"
	"github.com/SniksaX/Konsolai/internal/ui"
	"github.com/SniksaX/Konsolai/internal/ui/theme"
)

// lookNarrow is the width below which the context leaves the status line, as
// long as it is not filling up.
const lookNarrow = 80

func dotSep() string { return theme.Style(theme.Subtle, " · ") }

// spread puts left and right at the two ends of a row, or is "" without room.
func spread(left, right string, width int) string {
	pad := width - theme.VisibleWidth(left) - theme.VisibleWidth(right)
	if pad < 0 || pad < 2 && left != "" && right != "" {
		return ""
	}
	return left + strings.Repeat(" ", pad) + right
}

// lookModel is the model's name with what a user must know about it.
func lookModel(f footerInfo) string {
	s := clean(shortModel(f.Model))
	if f.Remote {
		s += " " + theme.Style(theme.Warn, "remote")
	}
	return s
}

// lookStatus is the row below the box: where the next request works on the left,
// what answers it on the right. It never wraps. What does not fit goes in this
// order: the meter becomes a number, the path loses its beginning, the context,
// the effort, the path and the branch.
func lookStatus(f footerInfo, width int) string {
	path, branch := clean(shortPath(f.Cwd)), clean(gitBranch(f.Cwd))
	if branch != "" && gitDirtyFor(f.Cwd, f.GitQuery) {
		branch += "*"
	}
	left := func(room int) string {
		if branch != "" {
			room -= theme.DisplayWidth(branch) + 3
		}
		var parts []string
		if room > 0 && path != "" {
			parts = append(parts, theme.Style(theme.Muted, cutHead(path, room)))
		}
		if branch != "" {
			parts = append(parts, theme.Style(theme.Meta, branch))
		}
		return strings.Join(parts, dotSep())
	}
	const (
		noMeter = 1 << iota
		noCtx
		noEffort
		shortLabel
	)
	right := func(drop int) string {
		parts := []string{lookModel(f)}
		if f.Effort != "" && f.Effort != turn.EffortMedium && drop&noEffort == 0 {
			parts = append(parts, theme.Style(theme.Muted, "effort "+f.Effort))
		}
		if f.Sandbox != "" {
			label := f.Sandbox
			if drop&shortLabel != 0 {
				label = "no sandbox"
			}
			parts = append(parts, theme.Style(theme.Warn, label))
		}
		if f.Down {
			parts = append(parts, theme.Style(theme.Error, "●")+" "+theme.Style(theme.Muted, "main down"))
		}
		if f.Role != "" && f.Role != "main" {
			parts = append(parts, theme.Style(theme.Muted, clean(f.Role)))
		}
		if f.ShowCtx && drop&noCtx == 0 {
			m := meterStyle{Warn: f.CtxWarn, Hot: f.CtxHot, Cells: f.CtxCells, Narrow: f.CtxNarrow}.norm()
			w := width
			if drop&noMeter != 0 {
				w = 0
			}
			parts = append(parts, paintMeter(f.CtxPct, w, m))
		}
		return strings.Join(parts, dotSep())
	}
	full := theme.DisplayWidth(path)
	base := 0
	if width < 100 {
		base |= shortLabel
	}
	if width < lookNarrow && f.CtxPct < (meterStyle{Warn: f.CtxWarn}).norm().Warn {
		base |= noCtx
	}
	for _, try := range []struct{ drop, path int }{
		{0, full}, {shortLabel, full}, {shortLabel | noMeter, full}, {shortLabel | noMeter, min(full, 16)},
		{shortLabel | noCtx, min(full, 16)}, {shortLabel | noCtx | noEffort, min(full, 8)}, {shortLabel | noCtx | noEffort, 0},
	} {
		end := right(base | try.drop)
		room := width - theme.VisibleWidth(end) - 2
		need := try.path
		if branch != "" {
			need += theme.DisplayWidth(branch) + 3
		}
		if room < need {
			continue
		}
		if row := spread(left(room), end, width); row != "" {
			return row
		}
	}
	end := right(base | shortLabel | noCtx | noEffort)
	if over := theme.VisibleWidth(end) - width; over > 0 {
		// The words after the model's name say more than its last letters.
		f.Model = cut(clean(shortModel(f.Model)), max(theme.DisplayWidth(clean(shortModel(f.Model)))-over, 1))
		end = right(base | shortLabel | noCtx | noEffort)
	}
	if theme.VisibleWidth(end) > width {
		end = cut(theme.StripANSI(end), width)
	}
	return spread("", end, width)
}

// keyLine says what the keys do in an open menu, with the model on the right as
// far as there is room.
func (r *rlReader) keyLine(keys []string, width int) string {
	for len(keys) > 1 && theme.DisplayWidth(strings.Join(keys, " · ")) > width {
		keys = keys[:len(keys)-1]
	}
	left := theme.Style(theme.Muted, cut(strings.Join(keys, " · "), width))
	if r.box.status != nil {
		if row := spread(left, lookModel(r.box.status()), width); row != "" {
			return row
		}
	}
	return left
}

// menuRow is one row of a menu: the mark, the name in its column, what it is,
// and on the right what is set now.
func menuRow(name, about, now string, selected bool, column, width int) string {
	column = min(column, max(width/2, 8))
	name = cut(name, width-3)
	pad := max(column-theme.DisplayWidth(name), 2)
	now = cut(now, width/2)
	room := width - 3 - theme.DisplayWidth(name) - pad
	if now != "" {
		room -= theme.DisplayWidth(now) + 2
	}
	about = cut(about, room)
	row := name + strings.Repeat(" ", pad)
	if about == "" && now == "" {
		row = name
	}
	if selected {
		row = " " + theme.Style(theme.Accent, "›") + " " + theme.Bold(row) + about
	} else {
		row = "   " + row + theme.Style(theme.Muted, about)
	}
	if now != "" {
		row += strings.Repeat(" ", max(width-theme.VisibleWidth(row)-theme.DisplayWidth(now), 1)) + theme.Style(theme.Meta, now)
	}
	if theme.VisibleWidth(row) > width {
		return cut(theme.StripANSI(row), width)
	}
	return row
}

// menuFrame joins the rows of a menu with how many there are above and below.
func menuFrame(rows []string, above, below int, more ...string) string {
	var out []string
	if above > 0 {
		out = append(out, "   "+theme.Style(theme.Muted, fmt.Sprintf("↑ %d more", above)))
	}
	out = append(out, rows...)
	if below > 0 {
		out = append(out, "   "+theme.Style(theme.Muted, fmt.Sprintf("%d more, keep typing", below)))
	}
	for _, m := range more {
		if m == "" {
			continue
		}
		for _, l := range strings.Split(m, "\n") {
			out = append(out, "   "+l)
		}
	}
	return strings.Join(out, "\n")
}

// column is the width of the name column with the gap after it.
func column(names []string) int {
	w := 0
	for _, n := range names {
		w = max(w, theme.DisplayWidth(n))
	}
	return w + 3
}

func (m *slashMenu) lookRows(width int) string {
	if m == nil || !m.open || m.count() == 0 {
		return ""
	}
	from, to := m.window()
	// The column is that of the whole list, so it does not move while scrolling.
	names := make([]string, m.count())
	for i := range names {
		if m.arg {
			names[i], _ = choiceName(m.rows[i], m.partial)
		} else {
			names[i] = commandName(m.items[i], width >= lookNarrow)
		}
		names[i] = clean(names[i])
	}
	col := column(names)
	var rows []string
	for i := from; i < to; i++ {
		about, now, selected := "", "", i == m.sel
		if m.arg {
			ch := m.rows[i]
			about = ch.Description
			if ch.Current != nil {
				now = ch.Current()
			}
		} else {
			about = m.items[i].Summary
		}
		rows = append(rows, menuRow(names[i], clean(about), clean(now), selected, col, width))
	}
	fault, detail := "", ""
	if m.errText != "" {
		fault = ui.Current().Error(cut(clean(m.errText), width-3))
	}
	if m.detail && m.sel >= 0 {
		detail = noteText(m.renderDetail())
	}
	return menuFrame(rows, from, m.count()-to, fault, detail)
}

// commandName is a command with its other names, and with its arguments when
// there is room.
func commandName(c commands.Command, args bool) string {
	s := c.DisplayNames()
	if !args {
		return s
	}
	for _, a := range c.Args {
		if a.Required {
			s += " <" + a.Name + ">"
		} else {
			s += " [" + a.Name + "]"
		}
	}
	return s
}

// choiceName is what stands for a choice in the menu. typed is false for the
// placeholder of a value that the user still has to type.
func choiceName(ch commands.Choice, partial string) (name string, typed bool) {
	switch {
	case ch.FreeText == nil:
		return ch.Value, true
	case partial != "":
		return partial, true
	case ch.FreeText.Placeholder != "":
		return ch.FreeText.Placeholder, false
	}
	return ch.Value, true
}

// lookKeys says what the keys do now.
func (m *slashMenu) lookKeys() []string {
	enter := "enter runs it"
	if m.arg {
		ch, ok := commands.Choice{}, true
		switch {
		case m.sel >= 0 && m.sel < len(m.rows):
			ch = m.rows[m.sel]
		case len(m.rows) == 1 && m.rows[0].FreeText != nil:
			ch = m.rows[0]
		default:
			if ch, ok = m.exact(m.partial); !ok && m.partial == "" && m.canSubmit(strings.TrimRight(m.base, " ")) {
				ch, ok = commands.Choice{}, true
			}
		}
		switch {
		case !ok:
			enter = "↑↓ select"
		case !ch.Terminal && choiceHasNext(ch):
			enter = "enter opens it"
		}
	} else if m.sel >= 0 && m.sel < len(m.items) {
		c := m.items[m.sel]
		if c.HasRequiredArgs() && !providerOwns("/"+c.Name) {
			return []string{"enter or tab fills it in", "esc closes", "? details"}
		}
	}
	return []string{enter, "tab fills it in", "esc closes", "? details"}
}

func (m *atMenu) lookRows(width int) string {
	if !m.Open() {
		return ""
	}
	capped := ""
	if m.capped {
		capped = theme.Style(theme.Muted, "refine the path")
	}
	names := make([]string, len(m.rows))
	for i := range names {
		names[i] = clean(m.rows[i].rel)
	}
	col := column(names)
	from, to := m.window()
	var rows []string
	for i := from; i < to; i++ {
		rows = append(rows, menuRow(names[i], clean(m.rows[i].right()), "", i == m.sel, col, width))
	}
	detail := ""
	if m.detail && m.sel >= 0 && m.sel < len(m.rows) {
		lines := strings.Split(atDetail(&m.rows[m.sel]), "\n")
		for i, l := range lines {
			lines[i] = theme.Style(theme.Muted, cut(clean(l), width-3))
		}
		detail = strings.Join(lines, "\n")
	}
	return menuFrame(rows, from, len(m.rows)-to, capped, detail)
}

func (m *atMenu) lookKeys() []string {
	if len(m.rows) == 0 {
		return []string{"esc closes"}
	}
	verb := "attaches it"
	if m.rows[max(m.sel, 0)].dir {
		verb = "opens it"
	}
	return []string{"enter or tab " + verb, "esc closes", "? details"}
}
