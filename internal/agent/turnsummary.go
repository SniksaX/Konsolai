package agent

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/llm"
)

// When a long turn no longer fits the window, its older steps go. What stands
// for them is written from what really ran, not by the model: it costs no call,
// it cannot fail, and it holds nothing that did not happen.

const (
	turnSummaryMark = "[Summary of this turn by Konsolai. "
	turnSummaryHead = turnSummaryMark + "The window of the model was full, so the older steps are gone and this stands for them. " +
		"All changes are still there. Do not start again, and do not repeat what stands under Tried with the same result. Read a file again when you need its text.]"
	// maxSummaryChars bounds the summary in a large window, and
	// minSummaryChars is what it may use in a small one.
	maxSummaryChars = 24000
	minSummaryChars = 1600
	deedWhatMax     = 200
	deedResultMax   = 220
	saidMax         = 600
	goalMax         = 2000
	keepSaid        = 3
)

// deed is one tool call of the turn, in short.
type deed struct {
	step   int
	tool   string
	what   string // the path or the command
	folder string
	result string
	ok     bool
}

// journal is what a turn did, from its first step on.
type journal struct {
	deeds []deed
	said  []string // the last texts of the model
}

// noting is a recorder that also keeps the journal.
type noting struct {
	Recorder
	j  *journal
	st *Stats
}

func (n noting) Message(ctx context.Context, m llm.Message) error {
	if text := strings.TrimSpace(m.Content); m.Role == llm.RoleAssistant && text != "" {
		if n.j.said = append(n.j.said, inShort(text, saidMax)); len(n.j.said) > keepSaid {
			n.j.said = n.j.said[1:]
		}
	}
	return n.Recorder.Message(ctx, m)
}

func (n noting) Action(ctx context.Context, a ActionRecord) error {
	var args struct {
		Cwd string `json:"cwd"`
	}
	_ = json.Unmarshal(a.Args, &args)
	d := deed{step: n.st.Steps, tool: a.Tool, what: inShort(shortArgSummary(string(a.Args)), deedWhatMax), folder: args.Cwd, ok: !a.IsError}
	switch {
	case a.ExitCode != nil:
		d.ok = *a.ExitCode == 0 && !a.IsError
		d.result = fmt.Sprintf("exit %d", *a.ExitCode)
		if last := lastWords(a.Output, 2); last != "" {
			d.result += ": " + last
		}
	case a.IsError, a.Tool == ClarifyToolName:
		d.result = inShort(strings.TrimPrefix(a.Output, "error: "), deedResultMax)
	}
	n.j.deeds = append(n.j.deeds, d)
	return n.Recorder.Action(ctx, a)
}

// inShort is s on one line, cut in the middle: the end of a command or of an
// error often says the most.
func inShort(s string, limit int) string {
	s = foldSpace(s)
	r := []rune(s)
	if len(r) <= limit {
		return s
	}
	tail := limit / 3
	return string(r[:limit-tail]) + " ... " + string(r[len(r)-tail:])
}

// lastWords are the last lines of an output that say something.
func lastWords(out string, n int) string {
	var last []string
	lines := strings.Split(out, "\n")
	for i := len(lines) - 1; i >= 0 && len(last) < n; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" || strings.HasPrefix(line, "exit_code:") {
			continue
		}
		last = append(last, line)
	}
	slices.Reverse(last)
	return inShort(strings.Join(last, " / "), deedResultMax)
}

// last is the last call of a tool, or an empty one.
func (j *journal) last(tool string) deed {
	for i := len(j.deeds) - 1; i >= 0; i-- {
		if j.deeds[i].tool == tool {
			return j.deeds[i]
		}
	}
	return deed{}
}

// tried is what stands for all equal calls.
type tried struct {
	deed
	times int
}

func (t tried) line() string {
	var b strings.Builder
	if b.WriteString("- "); t.tool != "run_shell" {
		b.WriteString(t.tool + " ")
	}
	if t.what != "" {
		b.WriteString("`" + t.what + "`")
	}
	if t.folder != "" {
		b.WriteString(" in " + t.folder)
	}
	if t.times > 1 {
		fmt.Fprintf(&b, ", %d times, last at step %d", t.times, t.step)
	} else {
		fmt.Fprintf(&b, ", step %d", t.step)
	}
	switch {
	case t.result != "":
		b.WriteString(": " + t.result)
	case t.ok:
		b.WriteString(": done")
	default:
		b.WriteString(": failed")
	}
	return b.String()
}

// gather puts equal calls together, by their last run. Their result is the last
// one.
func (j *journal) gather(want func(deed) bool) []tried {
	at := map[string]int{}
	var list []tried
	for _, d := range j.deeds {
		if !want(d) {
			continue
		}
		key := d.tool + "\x00" + d.what + "\x00" + d.folder
		if i, ok := at[key]; ok {
			list[i] = tried{deed: d, times: list[i].times + 1}
			continue
		}
		at[key] = len(list)
		list = append(list, tried{deed: d, times: 1})
	}
	slices.SortStableFunc(list, func(a, b tried) int { return cmp.Compare(a.step, b.step) })
	return list
}

// newest are the last lines that fit in room, with a line for the rest.
func newest(lines []string, room int) []string {
	from := len(lines)
	for from > 0 && room-len(lines[from-1]) > 0 {
		from--
		room -= len(lines[from]) + 1
	}
	if from == 0 {
		return lines
	}
	return append([]string{fmt.Sprintf("- %d older ones are left out", from)}, lines[from:]...)
}

func isFileWrite(tool string) bool {
	return tool == "write_file" || tool == "edit_file" || tool == "export_doc"
}

func isLook(tool string) bool {
	switch tool {
	case "read_file", "list_dir", "outline", "search", "find_files":
		return true
	}
	return false
}

// turnSummary is the text for what the emergency trim drops: the goal, what is
// done, what was tried with its result, and what is open. room is in characters.
func (s *runState) turnSummary(goal string, room int) string {
	room = min(max(room, minSummaryChars), maxSummaryChars)
	parts := []string{turnSummaryHead, "Goal: " + goal}
	section := func(title string, lines []string, share int) {
		if len(lines) > 0 {
			parts = append(parts, title+"\n"+strings.Join(newest(lines, share), "\n"))
		}
	}
	texts := func(list []tried) (out []string) {
		for _, t := range list {
			out = append(out, t.line())
		}
		return out
	}

	var done []string
	for _, t := range s.did.gather(func(d deed) bool { return isFileWrite(d.tool) && d.ok }) {
		done = append(done, t.line())
	}
	for i, step := range s.planSteps {
		if s.planStatus[i+1] == event.StepDone {
			done = append(done, fmt.Sprintf("- step %d of the plan: %s", i+1, inShort(step, deedWhatMax)))
		}
	}
	section("Done:", done, room/4)

	var seen []string
	for _, t := range s.did.gather(func(d deed) bool { return isLook(d.tool) && d.ok && d.what != "" }) {
		seen = append(seen, t.what)
	}
	if n := len(seen); n > 0 {
		seen = seen[max(0, n-40):]
		parts = append(parts, "Read: "+inShort(strings.Join(seen, ", "), room/8))
	}

	attempts := s.did.gather(func(d deed) bool {
		return d.tool != "finish" && d.tool != "propose_plan" && (!d.ok || !isFileWrite(d.tool) && !isLook(d.tool))
	})
	section("Tried:", texts(attempts), room*2/5)

	var open []string
	for i, step := range s.planSteps {
		if st := s.planStatus[i+1]; st != event.StepDone && st != event.StepSkipped {
			open = append(open, fmt.Sprintf("- step %d of the plan (%s): %s", i+1, cmp.Or(st, "not started"), inShort(step, deedWhatMax)))
		}
	}
	for _, t := range attempts {
		if t.tool == "run_shell" && !t.ok {
			open = append(open, "- `"+t.what+"` failed the last time it was called")
		}
	}
	for _, text := range s.did.said {
		open = append(open, "- you said: "+text)
	}
	if len(open) == 0 {
		open = []string{"- check what is missing for the goal"}
	}
	section("Open:", open, room/4)
	return strings.Join(parts, "\n\n")
}

// compact is the emergency trim: the newest messages stay, and one summary
// stands for all the others.
func (cfg Config) compact(msgs []llm.Message, userIdx int, task string, state *runState) ([]llm.Message, int) {
	before := len(msgs)
	msgs, userIdx = withoutSummary(msgs, userIdx)
	out := aggressiveTrim(msgs, userIdx)
	at := lastUserTask(out, task+cfg.Pick)
	goal := "the request above."
	if at < 0 {
		goal = inShort(task, goalMax)
	}
	perChar := 0.30
	if cfg.Client != nil && cfg.Client.TokensPerChar() > 0 {
		perChar = cfg.Client.TokensPerChar()
	}
	note := llm.Message{Role: llm.RoleSystem, Content: state.turnSummary(goal, int(float64(cfg.Client.ContextWindow())/6/perChar))}
	pos := at + 1
	if at < 0 && len(out) > 0 && out[0].Role == llm.RoleSystem {
		pos = 1
	}
	out = slices.Insert(out, pos, note)
	// What these say about earlier results is not true any more.
	clear(state.seenRead)
	state.readSpans = nil
	if cfg.Trace && cfg.Err != nil {
		fmt.Fprintf(cfg.Err, "  the window was full: %d messages -> %d, with a summary of the turn\n", before, len(out))
	}
	return out, at
}

// withoutSummary takes the summary before this one away: the new one covers it.
func withoutSummary(msgs []llm.Message, userIdx int) ([]llm.Message, int) {
	out := make([]llm.Message, 0, len(msgs))
	at := userIdx
	for i, m := range msgs {
		if m.Role == llm.RoleSystem && strings.HasPrefix(m.Content, turnSummaryMark) {
			if i < userIdx {
				at--
			}
			continue
		}
		out = append(out, m)
	}
	return out, at
}

// prepFit prepares a call. When shortening is not enough, it makes room with a
// summary, once.
func (cfg Config) prepFit(msgs []llm.Message, specs []llm.ToolSpec, userIdx int, task string, state *runState) ([]llm.Message, int, int, error) {
	_, maxTok, elide, err := cfg.prepCall(msgs, specs, &state.readSpans, state.seenRead)
	if errors.Is(err, ErrContextOverflow) {
		msgs, userIdx = cfg.compact(msgs, userIdx, task, state)
		_, maxTok, elide, err = cfg.prepCall(msgs, specs, &state.readSpans, state.seenRead)
	}
	if err != nil {
		return msgs, userIdx, 0, err
	}
	if cfg.Trace && elide.Count > 0 {
		fmt.Fprintln(cfg.Err, FormatElide(elide, cfg.Client.ContextWindow()))
	}
	return msgs, userIdx, maxTok, nil
}
