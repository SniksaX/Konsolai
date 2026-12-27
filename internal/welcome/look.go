package welcome

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"

	"github.com/SniksaX/Konsolai/internal/ui"
	"github.com/SniksaX/Konsolai/internal/ui/theme"
)

// The start screen of the look: the wordmark, one line per fact, only what does
// not work, and the last sessions.

const (
	lookMax   = 100 // widest content
	lookName  = 18  // the name column; its fact begins after two more columns
	lookRest  = 6   // rows kept free for the input box
	lookWraps = 3   // most rows of one fact
	lookSide  = 80  // narrowest screen with a folder beside a title
)

// seg is a piece of text in one color role.
type seg struct {
	role theme.Role
	text string
}

// fact is one line: a name, what is true about it, and rows below in muted.
type fact struct {
	name  seg
	text  []seg
	below []string
}

func lookLines(pal ui.Palette, d Data, width, height int) []string {
	lim := ResolveLimits(d.Limits)
	width = min(width, lookMax)
	low := height < lim.TinyHeight
	big := !low && width >= lim.TinyWidth
	sessions := 0
	if !low && height >= lim.RecentHeight {
		sessions = max(len(d.Recent), 1)
	}
	hint := !low
	for {
		lines := lookScreen(pal, d, width, big, low, hint, sessions)
		// What does not fit goes in this order. A fact always stays.
		switch {
		case len(lines) <= height-lookRest:
			return lines
		case sessions > 0:
			sessions--
		case big:
			big = false
		case hint:
			hint = false
		default:
			return lines
		}
	}
}

func lookScreen(pal ui.Palette, d Data, width int, big, low, hint bool, sessions int) []string {
	lines := []string{""}
	if big {
		lines = append(lines, wordmarkMin(width, ResolveLimits(d.Limits).TinyWidth)...)
	} else {
		lines = append(lines, cutLine("  "+pal.Accent("›")+" "+pal.Heading("KONSOLAI"), width))
	}
	if !low {
		lines = append(lines, "")
	}
	for _, f := range lookFacts(d) {
		lines = append(lines, f.lines(width)...)
	}
	if sessions > 0 {
		if rows := lookRecent(pal, d, width, sessions); len(rows) > 0 {
			lines = append(lines, "", "  "+pal.AccentDim("Recent"))
			lines = append(lines, rows...)
		}
	}
	if hint {
		lines = append(lines, "", lookHint(pal, d, width))
	}
	return append(lines, "")
}

func lookFacts(d Data) []fact {
	facts := []fact{projectFact(d.Session), mainFact(d)}
	if f, ok := sandboxFact(d); ok {
		facts = append(facts, f)
	}
	facts = append(facts, modelTrouble(d)...)
	if d.MemoryOff != "" {
		facts = append(facts, mutedFact("Memory offline", d.MemoryOff))
	}
	for _, m := range d.MCPTrouble {
		var what []string
		if m.Down {
			what = append(what, "down, /mcp list shows its state")
		}
		if m.Outside {
			what = append(what, "rooted outside this project")
		}
		if len(what) > 0 {
			facts = append(facts, mutedFact("MCP "+m.Name, strings.Join(what, "; ")))
		}
	}
	return facts
}

func mutedFact(name, text string) fact {
	return fact{name: seg{theme.Muted, name}, text: []seg{{theme.Muted, text}}}
}

func projectFact(s Session) fact {
	name := "this folder"
	if dir := oneLine(s.Dir); dir != "" {
		name = filepath.Base(dir)
	}
	f := fact{name: seg{theme.Primary, name}}
	var parts []string
	switch s.Branch {
	case "not a git repo":
		parts = append(parts, "not a git repository")
	case "":
	case "(detached)":
		parts = append(parts, "detached HEAD")
	default:
		parts = append(parts, s.Branch)
	}
	if s.GitKnown {
		switch {
		case s.Changed == 1:
			parts = append(parts, "1 file changed")
		case s.Changed > 1:
			parts = append(parts, fmt.Sprintf("%d files changed", s.Changed))
		default:
			parts = append(parts, "clean")
		}
		if s.Ahead > 0 {
			parts = append(parts, fmt.Sprintf("%d ahead", s.Ahead))
		}
		if s.Behind > 0 {
			parts = append(parts, fmt.Sprintf("%d behind", s.Behind))
		}
	}
	f.text = []seg{{theme.Muted, strings.Join(parts, ", ")}}
	return f
}

func mainFact(d Data) fact {
	for _, m := range d.Models {
		if m.Role != "main" {
			continue
		}
		name := "Main model"
		if strings.TrimSpace(m.Name) != "" {
			name = m.Name
		}
		f := fact{name: seg{theme.Primary, name}}
		if m.Remote {
			f.text = append(f.text, seg{theme.Warn, "remote"}, seg{theme.Muted, ", "})
		}
		f.text = append(f.text, modelState(m, d.Host))
		return f
	}
	return fact{name: seg{theme.Warn, "No main model"}, text: []seg{{theme.Muted, "no endpoint is configured, /set model"}}}
}

func modelState(m Model, host string) seg {
	if host == "" {
		host = "the endpoint"
	}
	switch m.Status {
	case StatusUp:
		return seg{theme.Muted, "online"}
	case StatusSlow:
		return seg{theme.Warn, "slow"}
	case StatusAuth:
		return seg{theme.Error, "auth failed, set the key with /set key"}
	case StatusDown:
		if m.Code > 0 {
			return seg{theme.Error, "down, " + host + " answered http " + strconv.Itoa(m.Code)}
		}
		return seg{theme.Error, "down, " + host + " does not answer"}
	case StatusTimeout:
		return seg{theme.Error, "no answer in time"}
	default:
		return seg{theme.Muted, "checking"}
	}
}

// maxFix is the longest fix that the start screen shows. A command that wraps
// over lines cannot be copied; /doctor prints it on one line.
const maxFix = 70

// noSandboxAsks says what asks without a sandbox. "may": on Linux without a
// working bubblewrap every command asks.
var noSandboxAsks = []string{
	"unless you skip the questions, nothing changes without your yes, to the plan or to the command",
	"commands that only look may run without asking",
}

func sandboxFact(d Data) (fact, bool) {
	switch d.SandboxState {
	case SandboxChecking:
		return fact{name: seg{theme.Primary, "Sandbox"}, text: []seg{{theme.Muted, "checking"}}}, true
	case SandboxOn:
		text := "asks for a plan first, commands run in the sandbox"
		if d.TryFirst {
			text = "tries first in a sealed copy, asks you at the end"
		}
		return fact{name: seg{theme.Primary, "Sandbox on"}, text: []seg{{theme.Muted, text}}}, true
	case SandboxNone:
	default:
		return fact{}, false
	}
	text := "commands run on your machine"
	if strings.HasPrefix(d.Sandbox, "container") {
		text = "commands run in this container, it has no inner sandbox"
	}
	f := fact{name: seg{theme.Warn, "No sandbox"}, text: []seg{{theme.Warn, text}}}
	if d.SandboxWhy != "" {
		f.below = append(f.below, d.SandboxWhy)
	}
	switch {
	case len(d.SandboxFix) > maxFix:
		f.below = append(f.below, "fix: /doctor shows the command")
	case d.SandboxFix != "":
		f.below = append(f.below, "fix: "+d.SandboxFix)
	}
	f.below = append(f.below, noSandboxAsks...)
	return f, true
}

// modelTrouble is one line for each helper model that does not work.
func modelTrouble(d Data) []fact {
	var out []fact
	for _, m := range d.Models {
		name := ""
		switch m.Role {
		case "fast":
			name = "Fast model"
		case "embed":
			name = "Embed model"
		case "rerank":
			name = "Rerank model"
		default:
			continue
		}
		endpoint := "the " + m.Role + " endpoint "
		switch m.Status {
		case StatusAuth:
			out = append(out, mutedFact(name, "auth failed, set the key with /set key"))
		case StatusDown:
			name = strings.TrimSuffix(name, " model") + " down"
			// Without the embed model nothing new is stored for the search.
			if m.Role == "embed" && d.MemoryOff == "" && !d.SearchOff {
				name = "Memory paused"
			}
			text := endpoint + "does not answer"
			if m.Code > 0 {
				text = endpoint + "answered http " + strconv.Itoa(m.Code)
			}
			out = append(out, mutedFact(name, text))
		case StatusTimeout:
			out = append(out, mutedFact(name, endpoint+"did not answer in time"))
		}
	}
	return out
}

// lines paints the fact. Text that does not fit goes on under itself.
func (f fact) lines(width int) []string {
	at := 2 + lookName
	name := cutEnd(oneLine(f.name.text), width-2)
	used := 2 + theme.DisplayWidth(name)
	head := "  " + theme.Style(f.name.role, name)
	first := max(at, used+2)
	if first > at && first+theme.DisplayWidth(joinWord(f.text)) > width {
		first = width // a long name has its row alone, rather than a broken fact
	}
	rows := wrapSegs(f.text, width-first, width-at)
	var out []string
	if len(rows) == 0 || len(rows[0]) == 0 {
		out = append(out, head)
	} else {
		out = append(out, head+spaces(first-used)+paintSegs(rows[0]))
	}
	for i := 1; i < len(rows); i++ {
		out = append(out, spaces(at)+paintSegs(rows[i]))
	}
	for _, b := range f.below {
		for _, row := range wrapSegs([]seg{{theme.Muted, b}}, width-at, width-at) {
			out = append(out, spaces(at)+paintSegs(row))
		}
	}
	return out
}

func paintSegs(row []seg) string {
	var b strings.Builder
	for i := 0; i < len(row); {
		text, j := "", i
		for ; j < len(row) && row[j].role == row[i].role; j++ {
			text += row[j].text
		}
		b.WriteString(theme.Style(row[i].role, text))
		i = j
	}
	return b.String()
}

// wrapSegs breaks text at its spaces: first columns in the first row, rest in
// the others. The first row stays empty when not even one word fits in it.
func wrapSegs(text []seg, first, rest int) [][]seg {
	var words [][]seg
	open := false
	for _, s := range text {
		for i, part := range strings.Split(clean(s.text), " ") {
			if i > 0 {
				open = false
			}
			if part == "" {
				continue
			}
			if !open {
				words = append(words, nil)
				open = true
			}
			words[len(words)-1] = append(words[len(words)-1], seg{s.role, part})
		}
	}
	rows := [][]seg{nil}
	used, room := 0, first
	for i, word := range words {
		w := 0
		for _, p := range word {
			w += theme.DisplayWidth(p.text)
		}
		gap := min(used, 1)
		if used+gap+w > room {
			if len(rows) == lookWraps {
				rest := joinWord(rows[len(rows)-1])
				for _, w := range words[i:] {
					rest += " " + joinWord(w)
				}
				rows[len(rows)-1] = []seg{{word[0].role, cutEnd(rest, room)}}
				return rows
			}
			if used > 0 || room < rest {
				rows, used, room, gap = append(rows, nil), 0, rest, 0
			}
		}
		last := &rows[len(rows)-1]
		if gap > 0 {
			word[0].text = " " + word[0].text
		}
		if w > room { // one word that is wider than a row
			word = []seg{{word[0].role, cutEnd(joinWord(word), room)}}
			w = room
		}
		*last = append(*last, word...)
		used += gap + w
	}
	return rows
}

func joinWord(word []seg) string {
	var b strings.Builder
	for _, p := range word {
		b.WriteString(p.text)
	}
	return b.String()
}

// lookRecent paints up to limit sessions. The number for /resume stands in the
// free column before the mark, so the titles stay in line with the page.
func lookRecent(pal ui.Palette, d Data, width, limit int) []string {
	if len(d.Recent) == 0 {
		switch {
		case d.MemoryOff != "":
			return nil // the memory line says why
		case !d.RecentKnown:
			return []string{"  " + pal.Muted("checking")}
		}
		return []string{"  " + pal.Muted("no sessions yet")}
	}
	kindW := 0
	for _, r := range d.Recent {
		kindW = max(kindW, theme.DisplayWidth(oneLine(r.Intent)))
	}
	const titleAt, ageW = 4, 6
	side := width - ageW - kindW // where the kind column begins
	var out []string
	for _, r := range d.Recent[:min(limit, len(d.Recent))] {
		num := " "
		if r.N > 0 && r.N < 10 {
			num = pal.Muted(strconv.Itoa(r.N))
		}
		title := oneLine(r.Long)
		if title == "" {
			title = oneLine(r.Title)
		}
		if title == "" {
			title = "session"
		}
		dir := oneLine(shortDir(r.Dir))
		beside := ""
		if dir != "" && width >= lookSide {
			beside = cutStart(dir, width/4)
		}
		room := side - titleAt - 2
		if beside != "" {
			room -= theme.DisplayWidth(beside) + 2
		}
		title = cutEnd(title, room)
		line := num + " " + pal.Accent("›") + " " + title
		line += spaces(room + 2 - theme.DisplayWidth(title))
		if beside != "" {
			line += pal.Muted(beside) + "  "
		}
		kind, age := oneLine(r.Intent), cutEnd(oneLine(r.Age), ageW-1)
		line += spaces(kindW-theme.DisplayWidth(kind)) + pal.Muted(kind)
		line += spaces(ageW-theme.DisplayWidth(age)) + pal.Muted(age)
		out = append(out, line)
		if dir != "" && beside == "" {
			out = append(out, spaces(titleAt)+pal.Muted(cutStart(dir, width-titleAt)))
		}
	}
	return out
}

// lookHint names the four keys. The tip of the day is for somebody who has no
// session yet.
func lookHint(pal ui.Palette, d Data, width int) string {
	parts := make([]string, 0, 4)
	for _, k := range [][2]string{{"/", "commands"}, {"@", "files"}, {"!", "shell"}, {"?", "help"}} {
		parts = append(parts, pal.Accent(k[0])+" "+pal.Muted(k[1]))
	}
	line := "  " + strings.Join(parts, "     ")
	if d.RecentKnown && len(d.Recent) == 0 && d.Tip != "" {
		tip := pal.AccentDim("tip") + " " + pal.Muted(oneLine(d.Tip))
		if gap := width - theme.DisplayWidth(line) - theme.DisplayWidth(tip); gap >= 5 {
			return line + spaces(gap) + tip
		}
	}
	return cutLine(line, width)
}

// clean drops what could move the cursor or hide text: control characters and
// the marks that change the writing direction.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case unicode.IsControl(r), unicode.Is(unicode.Bidi_Control, r), r == unicode.ReplacementChar:
			return -1
		}
		return r
	}, theme.StripANSI(s))
}

func oneLine(s string) string { return strings.Join(strings.Fields(clean(s)), " ") }

// cutEnd keeps the start of s in width columns.
func cutEnd(s string, width int) string {
	if width <= 0 {
		return ""
	}
	if theme.DisplayWidth(s) <= width {
		return s
	}
	rs := []rune(s)
	rs = rs[:min(len(rs), 4*width)]
	for len(rs) > 0 && theme.DisplayWidth(string(rs))+1 > width {
		rs = rs[:len(rs)-1]
	}
	return strings.TrimRight(string(rs), " ") + "…"
}

// cutStart keeps the end of s, for a path.
func cutStart(s string, width int) string {
	if width <= 0 {
		return ""
	}
	if theme.DisplayWidth(s) <= width {
		return s
	}
	rs := []rune(s)
	rs = rs[max(0, len(rs)-4*width):]
	for len(rs) > 0 && theme.DisplayWidth(string(rs))+1 > width {
		rs = rs[1:]
	}
	return "…" + string(rs)
}

// cutLine cuts a painted line. It loses its colors only when it is too wide.
func cutLine(s string, width int) string {
	if theme.DisplayWidth(s) <= width {
		return s
	}
	return cutEnd(theme.StripANSI(s), width)
}
