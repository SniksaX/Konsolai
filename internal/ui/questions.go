package ui

import (
	"fmt"
	"path"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/SniksaX/Konsolai/internal/diff"
	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/ui/theme"
)

// drawn is a question in the look: what stands above its frame, the frame, and
// the line that takes its place after an answer.
type drawn struct {
	above []block
	frame frame
	after func(Decision) []seg
}

func verdict(d Decision, yes, no string, about string) []seg {
	mark, text := seg{"✓", asSuccess}, yes
	switch d {
	case Reject:
		mark, text = seg{"✗", asWarn}, no
	case Quit:
		mark, text = seg{"✗", asWarn}, "Stopped"
	}
	out := []seg{plain(" "), mark, plain(" " + text)}
	if about = cleanLine(about); about != "" {
		out = append(out, muted("   "+about))
	}
	return out
}

func sentence(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(r)) + s[n:]
}

// keyQuestion draws a question that one key answers. all says that "a" is an
// answer.
func keyQuestion(q interaction.Question, all bool) drawn {
	switch {
	case q.Access != nil:
		return accessQuestion(q)
	case len(q.Undo) > 0:
		return undoQuestion(q)
	case q.App != nil:
		return appQuestion(q)
	}
	if p := shownPlan.Load(); p != nil && p.Summary == q.Title && p.Preview == q.Detail {
		return planQuestion(p)
	}
	out := drawn{frame: frame{tone: asAccent, title: sentence(q.Title)}}
	out.frame.keys = []fkey{{"y", "yes", ""}, {"a", "yes and ask less", ""}, {"n", "no", ""}, {"q", "stop", ""}}
	if !all {
		out.frame.keys = slices.Delete(out.frame.keys, 1, 2)
	}
	switch q.Kind {
	case interaction.OutsidePlan, interaction.RunWrittenFile, interaction.HostCommand:
		out.frame.tone = asWarn
	}
	yes, no := "Approved", "Refused"
	if q.Kind == interaction.PlanApproval {
		yes, no = "Plan approved", "Plan rejected"
	}
	out.after = func(d Decision) []seg { return verdict(d, yes, no, q.Title) }
	if q.Kind == interaction.UndoConfirm {
		out.after = func(Decision) []seg { return nil } // the lines of the command follow
	}
	out.frame.blocks = append(out.frame.blocks, detailBlocks(q, all)...)
	return out
}

// detailBlocks draws the text of a question without facts: diffs with their
// numbers, the content of a file with line numbers, else the text as it is.
func detailBlocks(q interaction.Question, numbered bool) (out []block) {
	if strings.TrimSpace(q.Detail) == "" {
		return nil
	}
	if !isDiffPreview(q.Detail) {
		text := strings.TrimRight(q.Detail, "\n")
		lines := strings.Split(text, "\n")
		if !numbered || q.Plain || alreadyNumbered(lines) {
			return []block{say(nil, text)}
		}
		f := &fileDiff{}
		for i, l := range lines {
			f.lines = append(f.lines, diffLine{i + 1, diff.Context, l})
		}
		return []block{f.body(len(fmt.Sprint(len(lines))))}
	}
	files, rest := readDiff(q.Detail)
	for _, f := range files {
		body := f.body(4)
		if f.name != "" {
			counts := lineCells(f.added, f.removed)
			if f.added+f.removed == 0 {
				counts = nil
			}
			body = join(rows(frow{name: f.name, right: counts}), body)
		}
		out = append(out, body)
	}
	if len(rest) > 0 {
		out = append(out, say(asWarn, strings.Join(rest, "\n")))
	}
	return out
}

// --- a command that gets more than the sandbox gives ------------------------

func accessQuestion(q interaction.Question) drawn {
	a := q.Access
	out := drawn{frame: frame{tone: asError, title: "Run this command outside the sandbox?",
		keys: []fkey{{"y", "allow once", ""}, {"n", "refuse", ""}, {"q", "stop the turn", "stop"}}}}
	yes, no := "Allowed once outside the sandbox", "Refused outside the sandbox"
	var facts []string
	switch {
	case a.NoSandbox:
		out.frame.title = "Run this command without a sandbox?"
		yes, no = "Allowed once without a sandbox", "Refused"
		facts = append(facts, "No sandbox on this machine: "+a.Why+".")
	case a.Network && !a.Host:
		out.frame.title, out.frame.tone = "Allow the network for one command?", asWarn
		yes, no = "Network allowed once", "Network refused"
		facts = append(facts, "It gets the whole network, including this machine, and can send project files out.")
	default:
		facts = append(facts, sentence(a.Why)+".")
	}
	if a.Host {
		facts = append(facts, "It has your full access to files and network.")
	}
	if a.InstallScripts {
		facts = append(facts, "It can run install scripts of the packages.")
	}
	command := say(asAccent, a.Command)
	if a.Folder != "" {
		command = join(command, say(nil, "It runs in "+a.Folder+"."))
	}
	out.above = diffBlocks(q.Diff, a.Lent)
	out.frame.blocks = append(out.frame.blocks, command, say(nil, facts...))
	if len(a.Lent) > 0 {
		var list []frow
		var scripts []string
		for _, f := range a.Lent {
			list = append(list, fileRow(f))
			if f.Scripts != "" {
				scripts = append(scripts, f.Path+": "+f.Scripts)
			}
		}
		out.frame.blocks = append(out.frame.blocks, join(say(asMuted, "It gets these files as they wait in the sealed copy:"), rows(list...)),
			listed("This can run with network:", asMuted, scripts))
	}
	out.frame.blocks = append(out.frame.blocks,
		listed("It does not see these waiting changes, and cannot overwrite them:", asMuted, a.Unseen),
		listed("It does not see these files of earlier downloads, and can replace them:", asMuted, a.Downloads))
	var notes, warns []string
	for _, n := range a.Notes {
		if n == interaction.InstallWaits {
			notes = append(notes, "What it installs waits in the sealed copy. It is part of the question at the end.")
			continue
		}
		if strings.HasPrefix(n, interaction.NoEnvFiles) {
			notes = append(notes, n)
			continue
		}
		warns = append(warns, n)
	}
	out.frame.blocks = append(out.frame.blocks, say(asWarn, warns...), say(asMuted, notes...))
	out.after = func(d Decision) []seg { return verdict(d, yes, no, a.Command) }
	return out
}

func fileRow(f interaction.ReviewFile) frow {
	r := frow{name: f.Path, text: fileWords(f), warn: f.Matters}
	switch {
	case f.Files > 0:
		r.right = []seg{muted(count(f.Files, "file", "files"))}
	case f.Added+f.Removed > 0:
		r.right = lineCells(f.Added, f.Removed)
	}
	return r
}

// --- a plan -----------------------------------------------------------------

// stillAsks names what a yes for all never answers: the questions for which
// interaction.Question.NeverAutoAnswered is true. TestPlanNamesWhatStillAsks
// holds it to that.
var stillAsks = []struct {
	kind interaction.Kind
	text string
}{
	{interaction.HostCommand, "the network, commands outside the sandbox"},
	{interaction.SensitiveWrite, "files that run code later, files outside the plan or the project"},
	{interaction.RunWrittenFile, "running a file that was just written"},
	{interaction.RemoteConfirm, "a remote model"},
	{interaction.MCPPrivate, "private MCP results"},
	{interaction.StartApp, "starting an app"},
	{interaction.KeepFiles, "what to keep at the end"},
}

func planQuestion(p *event.Plan) drawn {
	var size []string
	add := func(n int, one, many string) {
		if n > 0 {
			size = append(size, count(n, one, many))
		}
	}
	add(len(p.Files), "file", "files")
	add(len(p.Commands), "command", "commands")
	add(len(p.MCPTools), "MCP tool", "MCP tools")
	out := drawn{frame: frame{tone: asAccent, title: "Run this plan?",
		keys: []fkey{{"y", "run it", ""}, {"a", "run it and ask less", ""}, {"n", "reject", ""}, {"q", "stop", ""}}}}
	if len(size) > 0 {
		out.frame.counts = []seg{plain(strings.Join(size, ", "))}
	}
	if summary := strings.TrimSpace(strings.TrimPrefix(p.Summary, planMark)); summary != "" {
		out.above = append(out.above, func(width int) []string { return indented(say(nil, summary)(width - 1)) })
	}
	out.frame.blocks = append(out.frame.blocks, func(width int) (lines []string) {
		digits := len(fmt.Sprint(len(p.Steps)))
		for i, s := range p.Steps {
			lines = append(lines, hang(strings.Repeat(" ", digits+2), []seg{muted(fmt.Sprintf("%*d  ", digits, i+1))}, s, nil, width)...)
		}
		return lines
	})
	var facts []block
	column := func(label string, list []string, style func(string) string, note func(string) string) {
		for i, text := range list {
			label := label
			if i > 0 {
				label = ""
			}
			more := ""
			if note != nil {
				more = note(text)
			}
			facts = append(facts, func(width int) []string {
				pad := strings.Repeat(" ", labelCol)
				first := []seg{muted(label + strings.Repeat(" ", labelCol-len(label)))}
				if more != "" && labelCol+theme.DisplayWidth(reveal(text)+more)+2 <= width {
					return []string{cutSegs(width, append(first, seg{reveal(text), style}, muted("  "+more))...)}
				}
				lines := hang(pad, first, text, style, width)
				if more != "" {
					lines = append(lines, hang(pad+"  ", []seg{plain(pad + "  ")}, more, asMuted, width)...)
				}
				return lines
			})
		}
	}
	column("Files", p.Files, nil, func(f string) string {
		if slices.Contains(p.Later, f) {
			return "runs code later, so it asks again"
		}
		return ""
	})
	column("Commands", p.Commands, asAccent, nil)
	column("MCP tools", p.MCPTools, nil, nil)
	if len(facts) > 0 {
		out.frame.blocks = append(out.frame.blocks, join(facts...))
	}
	for _, l := range strings.Split(p.Preview, "\n") {
		if strings.HasPrefix(l, "write roots named by the request: ") || strings.HasPrefix(l, "⚠") {
			out.frame.blocks = append(out.frame.blocks, say(asWarn, sentence(l)))
		}
	}
	var asks []string
	for _, a := range stillAsks {
		asks = append(asks, a.text)
	}
	tail := []block{say(asMuted, "With a, Konsolai still asks about "+strings.Join(asks[:len(asks)-1], ", ")+" and "+asks[len(asks)-1]+".")}
	if p.Sealed {
		tail = slices.Insert(tail, 0, func(width int) []string {
			text := "Linux keeps every command inside this plan. Any other file it changes stays out\nof your project until you say yes at the end."
			if width < lookMiddle {
				text = strings.ReplaceAll(text, "\n", " ")
			}
			return say(asMuted, text)(width)
		})
	}
	out.frame.blocks = append(out.frame.blocks, tail...)
	out.after = func(d Decision) []seg {
		yes := "Plan approved"
		if d == ApproveAll {
			yes = "Plan approved, and Konsolai asks less"
		}
		return verdict(d, yes, "Plan rejected", "")
	}
	return out
}

// cardFrame draws the plan of an Auto turn.
func cardFrame(q interaction.Question) drawn {
	p := q.Plan
	f := frame{tone: asAccent, title: q.Title, keys: []fkey{{"y", "build it", ""}, {"c", "change something", "change"}, {"q", "stop", ""}}}
	if why := strings.TrimSuffix(p.Reason(), "."); why != "" {
		f.counts = []seg{muted(why)}
	}
	f.blocks = []block{say(theme.Bold, p.Title), func(width int) (out []string) {
		for i, s := range p.Steps {
			first := []seg{muted(fmt.Sprintf("%d  ", i+1))}
			if s.How != "" && 3+theme.DisplayWidth(reveal(s.What)+reveal(s.How))+2 <= width {
				out = append(out, cutSegs(width, append(first, plain(reveal(s.What)+"  "), muted(reveal(s.How)))...))
				continue
			}
			out = append(out, hang("   ", first, s.What, nil, width)...)
			if s.How != "" {
				out = append(out, hang("   ", []seg{plain("   ")}, s.How, asMuted, width)...)
			}
		}
		return out
	}, say(nil, p.Why), say(asMuted, p.NetworkNote())}
	return drawn{frame: f}
}

// --- an app that keeps running ----------------------------------------------

func appQuestion(q interaction.Question) drawn {
	a := q.App
	command := say(asAccent, a.Command)
	if a.Folder != "." {
		command = join(command, say(nil, "It runs in "+a.Folder+"."))
	}
	f := frame{tone: asWarn, title: q.Title, keys: []fkey{{"y", "start it", ""}, {"n", "do not start", ""}},
		blocks: []block{command, say(nil, "It runs outside the sandbox, with your access to files and network, until you stop it or Konsolai ends.")}}
	if a.Port > 0 {
		f.counts = []seg{muted(fmt.Sprintf("port %d", a.Port))}
	}
	if a.Replaces != "" {
		f.blocks = append(f.blocks, join(say(asWarn, "It stops the app that runs now:"), say(asAccent, a.Replaces)))
	}
	return drawn{frame: f, after: func(d Decision) []seg {
		return verdict(d, "Start the app", "Not started", a.Command)
	}}
}

// --- undo -------------------------------------------------------------------

func undoQuestion(q interaction.Question) drawn {
	var list []frow
	for _, u := range q.Undo {
		list = append(list, frow{name: u.Path, text: u.Text})
	}
	return drawn{
		above: diffBlocks(q.Diff, nil),
		frame: frame{tone: asAccent, title: q.Title, blocks: []block{rows(list...)}, keys: []fkey{{"y", "undo", ""}, {"n", "leave it", ""}}},
		after: func(d Decision) []seg {
			if d == Approve || d == ApproveAll {
				return nil // the lines of the command follow
			}
			return verdict(Reject, "", "Left as it is", "")
		},
	}
}

// --- the question at the end of a try-first turn ----------------------------

// reviewFrame draws the last question from its facts.
func reviewFrame(q interaction.Question) drawn {
	r := q.Review
	f := frame{tone: asAccent, title: "Keep these changes?"}
	failed := r.Check != nil && r.Check.Result == interaction.CheckFailed
	canKeep := q.ChoiceAllowed(interaction.ChoiceApprove)
	last := false // keeping comes last
	switch {
	case len(r.Conflicts) > 0:
		f.tone, f.title = asError, "Your project changed too, so nothing can be copied. Change something, or drop the changes?"
	case !canKeep:
		f.tone, f.title = asWarn, "No file is left to keep. Change something, or drop the changes?"
		if len(r.Extras) > 0 {
			f.title = "Only build output or what tests left is there. Keep any of it?"
		}
	case r.ByUser:
		f.tone, f.title = asWarn, "You stopped it. What about the work so far?"
	case r.Stopped != "":
		f.tone, f.title, last = asError, "Stopped: "+r.Stopped+". Keep the changes so far?", true
	case failed:
		f.tone, last = asError, true
	case r.Check == nil || r.Check.Result != interaction.CheckOK:
		f.tone = asWarn
	}
	keep := fkey{"y", "keep all", ""}
	if last || r.ByUser {
		keep.label = "keep anyway"
	}
	list := []struct {
		choice interaction.Choice
		key    fkey
	}{
		{interaction.ChoiceApprove, keep},
		{interaction.ChoiceContinue, fkey{"g", "go on", ""}},
		{interaction.ChoiceChange, fkey{"c", "change something", "change"}},
		{interaction.ChoiceReject, fkey{"n", "keep nothing", "nothing"}},
	}
	switch {
	case r.ByUser:
		list[0], list[1] = list[1], list[0]
	case r.SameAgain:
		list = append(list[2:], list[1], list[0]) // going on brought the same
	case last:
		list = append(list[1:], list[0])
	}
	for _, k := range list {
		if q.ChoiceAllowed(k.choice) {
			f.keys = append(f.keys, k.key)
		}
	}
	if q.ChoiceAllowed(interaction.ChoiceKeepSome) {
		f.keys = append(f.keys, fkey{extraNumbers(q), keepTooLabel(q), "keep too"})
	}
	f.counts = reviewCounts(r)

	if r.Problem != "" {
		f.blocks = append(f.blocks, say(asError, "Nothing was copied: "+r.Problem))
	}
	if r.Stopped != "" && (len(r.Conflicts) > 0 || !canKeep) {
		f.blocks = append(f.blocks, say(asError, "Stopped: "+r.Stopped+"."))
	}
	if r.ByUser && (len(r.Conflicts) > 0 || !canKeep) {
		f.blocks = append(f.blocks, say(asWarn, "You stopped it."))
	}
	switch {
	case r.Check != nil:
		f.blocks = append(f.blocks, checkBlock(r.Check, r.ByUser))
	case r.NotTested != "":
		f.blocks = append(f.blocks, func(width int) []string {
			return hang("  ", []seg{{"!", asWarn}, plain(" ")}, strings.TrimSpace(r.NotTested), nil, width)
		})
	}
	if r.NotWhole != "" {
		f.blocks = append(f.blocks, say(asWarn, r.NotWhole))
	}
	if r.Look != nil {
		f.blocks = append(f.blocks, lookBlock(r.Look))
	}
	f.blocks = append(f.blocks, filesBlock(r), extrasBlock(r))
	f.blocks = append(f.blocks, listed("Other parts of the installed packages, not shown, you approved them:", asMuted, partLines(r.Parts)))
	if len(r.Locks) > 0 {
		var locks []frow
		for _, l := range r.Locks {
			locks = append(locks, lockRow(l))
		}
		f.blocks = append(f.blocks, join(say(asMuted, "Left by another command with network, without the diff:"), rows(locks...)))
	}
	f.blocks = append(f.blocks, staysBlock(r.Stays))
	var caches, links []interaction.ReviewItem
	for _, l := range r.LeftOut {
		if l.Text == "tool cache" {
			caches = append(caches, l)
			continue
		}
		links = append(links, l)
	}
	f.blocks = append(f.blocks,
		listed("Links to other packages in node_modules that are left out:", asMuted, itemLines(links)),
		listed("Not kept in any case:", asMuted, append(partLines(r.RefusedParts), itemLines(r.Refused)...)))
	if len(r.Conflicts) > 0 {
		f.blocks = append(f.blocks, listed("These also changed in your project:", asError, r.Conflicts))
	}
	f.blocks = append(f.blocks, join(commandsBlock(r.Commands), cachesBlock(caches)))
	return drawn{above: diffBlocks(q.Diff, r.Files), frame: f}
}

func reviewCounts(r *interaction.Review) (out []seg) {
	for i, part := range r.Size {
		if i > 0 {
			out = append(out, muted(" · "))
		}
		out = append(out, plain(part))
		if i == 0 && r.Added+r.Removed > 0 {
			out = append(out, plain(" "), seg{fmt.Sprintf("+%d", r.Added), asSuccess}, plain(" "), seg{fmt.Sprintf("-%d", r.Removed), asError})
		}
	}
	return out
}

// checkBlock says how the check ended, and on what it ran. After a stop by the
// user it did not run on the work.
func checkBlock(c *interaction.ReviewCheck, byUser bool) block {
	mark, style := seg{"!", asWarn}, (func(string) string)(nil)
	switch {
	case byUser && !c.Again:
	case c.Result == interaction.CheckOK:
		mark = seg{"✓", asSuccess}
	case c.Result == interaction.CheckFailed:
		mark, style = seg{"✗", asError}, asError
	}
	name := c.Command
	// A command can look like a result. Then it stands on a line of its own.
	odd := strings.ContainsAny(name, "#\"'\n") || strings.Contains(name, ": ") || len(name) > 120
	if odd {
		name = "The check"
	}
	if c.Folder != "" {
		name += " in " + c.Folder
	}
	how, _, _ := strings.Cut(c.Text, " in the sandbox")
	head, result := "", ""
	switch {
	case !c.Again && byUser:
		head, result = name+" did not run on this work yet", c.Text
	case !c.Again:
		head, result = name+" was not run again: "+c.Why, c.Text
	case c.Result == interaction.CheckOK, how == "FAILED":
		head = name + " " + strings.ToLower(how) + " on exactly these files"
		if c.FailedBefore {
			head += "; " + interaction.CheckFailedBefore
		}
	default:
		head = name + " ran on exactly these files: " + strings.TrimSuffix(how, ";")
	}
	var right []seg
	if c.Exit != 0 && c.Again {
		right = append(right, seg{fmt.Sprintf("exit %d", c.Exit), asError})
	}
	if c.Again && c.Millis > 0 {
		if len(right) > 0 {
			right = append(right, plain("   "))
		}
		right = append(right, muted(shortTime(time.Duration(c.Millis)*time.Millisecond)))
	}
	return func(width int) (out []string) {
		room := width
		if len(right) > 0 {
			room -= segsWidth(right) + 2
		}
		out = hang("  ", []seg{mark, plain(" ")}, head, style, room)
		if len(right) > 0 {
			out[0] += strings.Repeat(" ", max(width-segsWidth(right)-theme.VisibleWidth(out[0]), 2)) + cutSegs(width, right...)
		}
		below := func(text string, style func(string) string) {
			out = append(out, hang("  ", []seg{plain("  ")}, text, style, width)...)
		}
		if odd {
			for _, l := range strings.Split(c.Command, "\n") {
				below(l, asAccent)
			}
		}
		if result != "" {
			if byUser {
				result = "Its last result, on earlier work: " + result
			} else {
				result = "Result: " + result
			}
			below(result, nil)
		}
		if c.Output != "" {
			for _, l := range strings.Split(strings.TrimRight(c.Output, "\n"), "\n") {
				bar := asSubtle("│ ")
				out = append(out, hang("  "+bar, []seg{plain("  "), {"│ ", asSubtle}}, l, asMuted, width)...)
			}
		}
		for _, n := range c.Notes {
			below(n, asWarn)
		}
		return out
	}
}

// lookBlock says what was looked at and what was found, or why nobody looked. It
// has no mark for a good result: a look proves nothing.
func lookBlock(l *interaction.ReviewLook) block {
	mark, head := seg{"·", asMuted}, ""
	switch {
	case l.Why != "":
		mark, head = seg{"!", asWarn}, "Nobody looked at the page: "+l.Why
	default:
		var on []string
		for _, v := range l.Views {
			on = append(on, fmt.Sprintf("%s (%d wide)", v.Name, v.Width))
		}
		head = "Looked at the page " + l.Page + " in a browser, on " + strings.Join(on, " and ") + ", " + shortTime(time.Duration(l.Millis)*time.Millisecond)
	}
	if len(l.Found) > 0 {
		mark = seg{"!", asWarn}
	}
	return func(width int) []string {
		out := hang("  ", []seg{mark, plain(" ")}, head, nil, width)
		below := func(text string, style func(string) string) {
			out = append(out, hang("    ", []seg{plain("  ")}, text, style, width)...)
		}
		if l.Output != "" {
			for _, line := range strings.Split(strings.TrimRight(l.Output, "\n"), "\n") {
				bar := asSubtle("│ ")
				out = append(out, hang("  "+bar, []seg{plain("  "), {"│ ", asSubtle}}, line, asMuted, width)...)
			}
		}
		for _, f := range l.Found {
			below(f, asWarn)
		}
		for _, n := range l.Notes {
			below(n, asMuted)
		}
		return out
	}
}

// filesBlock lists the files and what the installs brought.
func filesBlock(r *interaction.Review) block {
	var list []frow
	for _, f := range r.Files {
		list = append(list, fileRow(f))
	}
	for _, in := range r.Installs {
		var folders []frow
		for _, f := range in.Folders {
			row := frow{name: f.Path, text: count(f.Packages, "package", "packages"), right: []seg{muted(count(f.Files, "file", "files"))}}
			if f.Programs > 0 {
				row.text += ", " + count(f.Programs, "program", "programs")
			}
			if f.Old > 0 {
				row.below = count(f.Old, "package was", "packages were") + " there before"
				var what []string
				if f.Replaced > 0 {
					what = append(what, count(f.Replaced, "file", "files")+" replaced")
				}
				if f.Deleted > 0 {
					what = append(what, fmt.Sprintf("%d deleted", f.Deleted))
				}
				if len(what) > 0 {
					row.below += ": " + strings.Join(what, ", ")
				}
				row.below += "\n"
			}
			folders = append(folders, row)
		}
		from := in.Command + ", which you approved"
		for _, l := range in.Lock {
			if l.Added+l.Removed > 0 {
				from += fmt.Sprintf("; %s +%d -%d", l.Path, l.Added, l.Removed)
			}
		}
		if n := len(folders); n > 0 {
			folders[n-1].below += from
		} else if len(in.Lock) > 0 {
			folders = append(folders, frow{name: in.Lock[0].Path, text: lockText(in.Lock[0]), below: from})
			in.Lock = in.Lock[1:]
		}
		list = append(list, folders...)
		for _, l := range in.Lock {
			list = append(list, frow{name: l.Path, text: lockText(l)})
		}
	}
	files := rows(list...)
	if r.Links == "" {
		return files
	}
	return join(files, say(asMuted, "Among them: "+r.Links+"."))
}

// extrasBlock lists what is kept only when the user types its number.
func extrasBlock(r *interaction.Review) block {
	var built, tests []frow
	for i, x := range r.Extras {
		text := count(x.Files, "file", "files") + ", made by " + x.Command
		if x.Network {
			text += " with network"
		}
		if x.Ignored {
			text += ", git ignores it"
		}
		switch {
		case x.NoDiff == x.Files && x.Files == 1:
			text += ", no diff can show it"
		case x.NoDiff > 0:
			text += fmt.Sprintf(", no diff can show %d of them", x.NoDiff)
		}
		if x.Left > 0 {
			text += fmt.Sprintf(", %d more cannot be copied", x.Left)
		}
		row := frow{name: fmt.Sprintf("%d  %s", i+1, x.Folder), text: text}
		if x.Tests {
			row.below = strings.Join(x.Names, ", ")
			tests = append(tests, row)
		} else {
			built = append(built, row)
		}
	}
	var out []block
	if len(built) > 0 {
		out = append(out, say(asMuted, "Not kept, because a build makes it again. Type its number to keep it too:"), rows(built...))
	}
	if len(tests) > 0 {
		out = append(out, say(asMuted, "Left by test commands, not kept. Type its number to keep it too:"), rows(tests...))
	}
	return join(out...)
}

func lockText(l interaction.ReviewItem) string {
	parts := []string{}
	if l.Text != "" {
		parts = append(parts, l.Text)
	}
	if l.Approved {
		parts = append(parts, "you approved it")
	}
	return strings.Join(parts, ", ")
}

func lockRow(l interaction.ReviewItem) frow {
	r := frow{name: l.Path, text: lockText(l)}
	if l.Added+l.Removed > 0 {
		r.right = lineCells(l.Added, l.Removed)
	}
	return r
}

// maxNames is how many names of one kind a frame lists, as the text does.
const maxNames = 30

func upTo(names []string, most int) []string {
	if len(names) <= most {
		return names
	}
	return append(slices.Clone(names[:most]), fmt.Sprintf("and %d more", len(names)-most))
}

func partLines(parts []interaction.ReviewParts) (lines []string) {
	for _, p := range parts {
		if len(p.Names) == 1 {
			lines = append(lines, fmt.Sprintf("%s, %s (%s)", p.Names[0], p.What, p.Why))
			continue
		}
		lines = append(lines, fmt.Sprintf("%s (%s)", p.What, p.Why))
		if len(p.Names) > 0 {
			lines[len(lines)-1] += ": " + strings.Join(upTo(p.Names, maxNames), ", ")
		}
	}
	return lines
}

func itemLines(items []interaction.ReviewItem) (lines []string) {
	for _, it := range items {
		lines = append(lines, it.Path+" ("+it.Text+")")
	}
	return upTo(lines, maxNames)
}

func staysBlock(stays []interaction.ReviewStay) block {
	if len(stays) == 0 {
		return join()
	}
	var texts, run []string
	for _, s := range stays {
		texts = append(texts, s.Text)
		if !slices.Contains(run, s.Command) {
			run = append(run, s.Command)
		}
	}
	return join(say(asWarn, texts...), say(nil, "To get the new packages, run this in the project after you keep the changes:"), say(asAccent, strings.Join(run, " && ")))
}

// maxCommands is how many commands a frame names, of those with these changes
// and of those without.
const maxCommands = 12

// commandsBlock counts the commands of the turn. It names one when the user must
// know more than that it passed in the sealed copy: that line is above already.
func commandsBlock(list []interaction.ReviewCommand) block {
	if len(list) == 0 {
		return join()
	}
	at := map[string]int{}
	var with, without []interaction.ReviewCommand
	for _, c := range list {
		at[c.Place]++
		switch {
		case c.Partly:
			without = append(without, c)
		case c.Exit != 0 || c.NoExit || c.Note != "" || c.Place != interaction.PlaceSealed:
			with = append(with, c)
		}
	}
	var counts []string
	for _, p := range []struct{ place, text string }{
		{interaction.PlaceSealed, "%d in the sealed copy"}, {interaction.PlaceNetwork, "%d with network that you allowed"}, {interaction.PlaceHost, "%d outside the sandbox"},
	} {
		if n := at[p.place]; n > 0 {
			counts = append(counts, fmt.Sprintf(p.text, n))
		}
	}
	parts := []block{labelled("Commands", strings.Join(counts, ", ")), commandLines(with)}
	if len(without) > 0 {
		parts = append(parts, labelled("", "These ran without these changes or some of them, so none of them is a check:"), commandLines(without))
	}
	return join(parts...)
}

func commandLines(list []interaction.ReviewCommand) block {
	return func(width int) (out []string) {
		pad := strings.Repeat(" ", min(labelCol, max(width-40, 2)))
		for i, c := range list {
			if i == maxCommands {
				out = append(out, pad+asMuted(fmt.Sprintf("and %d more", len(list)-i)))
				break
			}
			end := seg{fmt.Sprintf("exit %-3d ", c.Exit), asSuccess}
			switch {
			case c.NoExit:
				end = seg{"exit ?   ", asWarn}
			case c.Exit != 0:
				end.style = asError
			}
			first := []seg{plain(pad), end}
			switch c.Place {
			case interaction.PlaceNetwork:
				first = append(first, seg{"network  ", asWarn})
			case interaction.PlaceHost:
				first = append(first, seg{"outside the sandbox  ", asWarn})
			}
			in := pad + strings.Repeat(" ", len(end.text))
			out = append(out, hang(in, first, c.Command, asAccent, width)...)
			// On a line of its own, because a comment in the command can look the same.
			if c.Note != "" {
				out = append(out, hang(in, []seg{plain(in)}, strings.Join(strings.Fields(c.Note), " "), asMuted, width)...)
			}
		}
		return out
	}
}

func cachesBlock(caches []interaction.ReviewItem) block {
	if len(caches) == 0 {
		return join()
	}
	var dirs []string
	in := map[string][]string{}
	for _, c := range caches {
		dir, name := path.Split(strings.TrimSuffix(c.Path, "/"))
		if in[dir] == nil {
			dirs = append(dirs, dir)
		}
		in[dir] = append(in[dir], name)
	}
	var parts []string
	for _, d := range dirs {
		text := count(len(in[d]), "tool cache", "tool caches")
		if d != "" {
			text += " in " + strings.TrimSuffix(d, "/")
		}
		parts = append(parts, text+" ("+strings.Join(in[d], ", ")+")")
	}
	return labelled("Left out", strings.Join(parts, ", "))
}

// ResultLine is a line of the look for something that a command did: its mark, a
// title and muted text. It wraps where it does not fit.
func ResultLine(ok bool, title, text string) string {
	mark := seg{"✓", asSuccess}
	if !ok {
		mark = seg{"!", asWarn}
	}
	segs := []seg{plain(" "), mark, plain(" " + reveal(title))}
	if text != "" {
		segs = append(segs, muted("   "+reveal(text)))
	}
	width := LookWidth()
	if segsWidth(segs) <= width {
		return cutSegs(width, segs...)
	}
	lines := hang("   ", []seg{plain(" "), mark, plain(" ")}, title, nil, width)
	if text != "" {
		lines = append(lines, hang("   ", []seg{plain("   ")}, text, asMuted, width)...)
	}
	return strings.Join(lines, "\n")
}

// MutedText is a muted paragraph of the look.
func MutedText(text string) string {
	return strings.Join(hang("   ", []seg{plain("   ")}, text, asMuted, LookWidth()), "\n")
}
