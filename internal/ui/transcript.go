package ui

// The transcript is how a color terminal shows a turn. It is on only when
// EventSinkOptions.Transcript is set, which the frontends do only when the
// terminal gets the look (look.go). A pipe, --plain and NO_COLOR keep the bytes
// of eventsink_terminal.go.
//
//   - one line per action: mark, title, command or path, result, time. What went
//     well is short; a failed command also shows the end of its output;
//   - reads, listings and searches in a row fold into one line;
//   - the last line says what happens now, how long it takes and how to stop it.
//     Running steps, the checklist of an approved plan and the agents stand above
//     it. They are printed once, when they are over;
//   - blocks of different kinds have one blank line between them.

import (
	"fmt"
	"io"
	"os"
	"os/signal"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/redact"
	"github.com/SniksaX/Konsolai/internal/ui/theme"
)

const (
	// tailLinesFailed is how many output lines a failed command shows.
	tailLinesFailed = 15
	// todoFoldAbove is the item count above which done items fold.
	todoFoldAbove = 5
	// maxStepOutput caps the output one step keeps for its tail.
	maxStepOutput = 256 * 1024
	// maxRunning is how many running steps the block shows.
	maxRunning = 6
	// middleAt is the column of the command or path of a step.
	middleAt = 25
	// timeWidth is that of the time at the right edge.
	timeWidth = 7
)

// TranscriptEnabled reports whether a terminal frontend should draw the REPL
// transcript: stdout is a terminal, plain output is off and colors are on
// (NO_COLOR unset, TERM not dumb).
func TranscriptEnabled(plain bool) bool {
	if plain || os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb" {
		return false
	}
	return stdoutTTY()
}

// liveCols is the terminal width the transcript cuts to, read again on each
// SIGWINCH.
var (
	liveCols  atomic.Int64
	resizes   atomic.Int64
	widthOnce sync.Once
)

// watchWidth starts the one SIGWINCH watcher of the process.
func watchWidth() {
	widthOnce.Do(func() {
		liveCols.Store(int64(theme.TermWidth()))
		ch := make(chan os.Signal, 4)
		signal.Notify(ch, syscall.SIGWINCH)
		go func() {
			for range ch {
				liveCols.Store(int64(theme.TermWidth()))
				resizes.Add(1)
			}
		}()
	})
}

// transcriptWidth is the current terminal width for the transcript.
func transcriptWidth() int {
	watchWidth()
	if n := int(liveCols.Load()); n > 0 {
		return n
	}
	return 80
}

// trStep is one call.
type trStep struct {
	id    string
	kind  string
	title string
	where string // the command, path or pattern
	bare  bool   // nobody described the call, so the title says little
	note  string // what the approval said about it
	out   strings.Builder
	full  bool
}

// trFold is a clean read, listing or search, or several of one kind in a row. It
// is printed when something else comes.
type trFold struct {
	kind  string
	count int
	dur   time.Duration
	line  string
}

// transcript is the per-sink state of the REPL transcript.
type transcript struct {
	width func() int
	now   func() time.Time
	// ticks is false in tests, which draw when an event comes.
	ticks bool

	// waited is how long the questions of the turn were open, in nanoseconds.
	waited atomic.Int64

	// on is set while the turn runs, and stop ends its ticker.
	on      bool
	stop    chan struct{}
	started time.Time
	// last is the kind of the block that was printed last, or "".
	last string

	steps []*trStep
	fold  *trFold

	// busy are the labels of what runs now, by id.
	busy     map[string]string
	calls    int
	tryFirst bool

	planSteps  []string
	planStatus map[int]string
	planOn     bool
	planDone   bool

	// agents is the turn's agents block (v0.9.0), in start order.
	agents     []*trAgent
	agentsDone bool

	text *Renderer
}

// trAgent is one line of the agents block.
type trAgent struct {
	id, name, status, step string
	tokens                 int
	start                  time.Time
	took                   time.Duration
	ended                  bool
}

func newTranscript(width func() int, now func() time.Time) *transcript {
	t := &transcript{width: width, now: now, ticks: now == nil, busy: map[string]string{}}
	if width == nil {
		t.width = transcriptWidth
	}
	if now == nil {
		t.now = time.Now
	}
	return t
}

// cols is the width of the lines.
func (t *transcript) cols() int { return min(max(t.width(), 20), lookMax) }

// toolKind classifies a tool name like the web Work card (answerView.ts).
func toolKind(tool string) string {
	name := strings.ToLower(strings.TrimSpace(tool))
	switch name {
	case "read_file", "read_files", "read", "view_file", "cat":
		return "read"
	case "list_dir", "list_files", "list", "glob":
		return "list"
	case "search", "grep", "ripgrep", "find", "find_files":
		return "search"
	case "edit_file", "edit", "apply_patch":
		return "edit"
	case "write_file", "create_file", "mkdir":
		return "create"
	case "run_shell", "shell", "bash", "run_command", "command", "terminal":
		return "run"
	}
	return "other"
}

// toolTitle is the title of a call without a description.
func toolTitle(tool, kind string) string {
	switch kind {
	case "run":
		return "Run"
	case "read":
		return "Read"
	case "list":
		return "List"
	case "search":
		return "Search"
	case "edit":
		return "Edit"
	case "create":
		return "Write"
	}
	return tool
}

// toolVerbs begin the summaries of the tools. The title says the same.
var toolVerbs = regexp.MustCompile(`^(?:⚠ outside plan: )?(?:run:|read|list|search|find|edit|write|create|overwrite) `)

// planTool proposes a plan. Its summary begins with planMark.
const (
	planTool = "propose_plan"
	planMark = "plan: "
	// showPlanTool shows a plan in an Auto turn.
	showPlanTool = "show_plan"
	startAppTool = "start_app"
	agentTool    = "agent_spawn"
)

// newStep is the line of a call, before it has a result.
func newStep(id, tool, description, summary string) *trStep {
	st := &trStep{id: id, kind: toolKind(tool), title: cleanLine(description)}
	summary = cleanLine(summary)
	switch verb := toolVerbs.FindString(summary); {
	case tool == planTool, tool == showPlanTool:
		st.title, st.where = "Plan", strings.TrimPrefix(summary, planMark)
	case tool == startAppTool:
		if st.title == "" {
			st.title = "Start the app"
		}
		st.where = strings.TrimPrefix(summary, "start the app: ")
	case st.kind == "other" && st.title == "":
		st.title, st.where, _ = strings.Cut(summary, " ")
	case st.kind == "other":
		st.where = summary
	default:
		st.where = strings.TrimPrefix(summary, verb)
	}
	if st.title == "" {
		st.title, st.bare = toolTitle(cleanLine(tool), st.kind), true
	}
	return st
}

// cells are the title and the middle column for a width. Without a middle column
// a call that nobody described takes the command or path into its title.
func (st *trStep) cells(width int) (title, where string) {
	where = st.whereNote()
	if st.bare && width < lookMiddle && where != "" {
		return st.title + " " + where, ""
	}
	return st.title, where
}

// foldLabel names a fold like the web groupLabel: "Read 4 files".
func foldLabel(kind string, n int) string {
	switch kind {
	case "list":
		return "Listed " + count(n, "folder", "folders")
	case "search":
		return "Ran " + count(n, "search", "searches")
	}
	return "Read " + count(n, "file", "files")
}

func foldable(kind string) bool {
	return kind == "read" || kind == "list" || kind == "search"
}

// stepLine draws one step. The middle column goes first when the terminal is
// narrow, then the time.
func stepLine(width int, mark seg, title, where string, result []seg, took time.Duration) string {
	left := []seg{plain(" "), mark, plain(" "), plain(title)}
	if where != "" && width >= lookMiddle {
		gap := max(middleAt-segsWidth(left), 2)
		left = append(left, plain(strings.Repeat(" ", gap)), muted(where))
	}
	end := ""
	if took >= 100*time.Millisecond {
		end = shortTime(took)
	}
	if len(result) == 0 && end == "" {
		return cutSegs(width, left...)
	}
	if width < lookMiddle && segsWidth(left)+segsWidth(result)+timeWidth+2 > width {
		return apart(width, left, result)
	}
	right := append(slices.Clone(result), plain(strings.Repeat(" ", max(timeWidth-len(end), 0))))
	if end != "" {
		right = append(right, muted(end))
	}
	return strings.TrimRight(apart(width, left, right), " ")
}

var linesMeta = regexp.MustCompile(`^\+(\d+)(?: -(\d+))?$`)

// resultCells is the result column: what an edit changed, where a command ran,
// how it ended.
func resultCells(st *trStep, ev event.ToolFinished) []seg {
	meta := cleanLine(ev.Meta)
	if m := linesMeta.FindStringSubmatch(meta); m != nil && ev.OK {
		return linesCells(m[1], m[2], "%5s")
	}
	var out []seg
	add := func(s seg) {
		if len(out) > 0 {
			out = append(out, plain("  "))
		}
		out = append(out, s)
	}
	switch ev.Place {
	case interaction.PlaceNetwork:
		add(seg{"network", asWarn})
	case interaction.PlaceHost:
		add(seg{"outside the sandbox", asWarn})
	}
	switch {
	case !ev.OK && theme.DisplayWidth(meta) <= 40 && (st.kind == "run" || meta != ""):
		add(seg{meta, asError})
	case !ev.OK:
	case st.kind == "run" && ev.Place != "" && ev.Place != interaction.PlaceSealed && meta == "exit 0":
	case st.kind == "run":
		add(seg{meta, asSuccess})
	case meta != "":
		add(muted(meta))
	}
	return out
}

// linesCells is "+4   -1", so that the numbers of several lines stand below each
// other. Without removed lines the second column stays empty.
func linesCells(added, removed, format string) []seg {
	minus := strings.Repeat(" ", len(fmt.Sprintf(format, "")))
	if removed != "" && removed != "0" {
		minus = fmt.Sprintf(format, "-"+removed)
	}
	plus := "+" + added
	if added == "0" && removed != "" && removed != "0" {
		plus = "  "
	}
	return []seg{{plus, asSuccess}, {minus, asError}}
}

// --- sink side ------------------------------------------------------------

// trBefore runs before the sink prints a block of kind: the drawn block is
// erased, a finished fold is printed, and another kind gets a blank line.
func (s *EventSink) trBefore(kind string) {
	stickyErase()
	if s.tr.fold != nil {
		f := s.tr.fold
		s.tr.fold = nil
		s.trGap("step")
		fmt.Fprintln(s.out, s.foldLine(f))
	}
	s.trGap(kind)
}

func (s *EventSink) trGap(kind string) {
	sticky.mu.Lock()
	partial := sticky.partial
	sticky.partial = false
	sticky.mu.Unlock()
	if partial {
		fmt.Fprintln(s.out)
	}
	if s.tr.last != "" && s.tr.last != kind {
		fmt.Fprintln(s.out)
	}
	s.tr.last = kind
}

func (s *EventSink) foldLine(f *trFold) string {
	if f.count == 1 {
		return f.line
	}
	return stepLine(s.tr.cols(), seg{"✓", asSuccess}, foldLabel(f.kind, f.count), "", nil, f.dur)
}

// trAfter redraws the block below the printed lines.
func (s *EventSink) trAfter() {
	if s.tr.on {
		stickyDraw(s.out, s.blockLines())
	}
}

func spinFrame(now time.Time) string {
	return braille[int(now.UnixNano()/int64(100*time.Millisecond))%len(braille)]
}

// blockLines is all that stands below the printed lines now.
func (s *EventSink) blockLines() []string {
	t := s.tr
	width := t.cols()
	spin := seg{spinFrame(t.now()), asAccent}
	var steps []string
	if t.fold != nil {
		steps = append(steps, s.foldLine(t.fold))
	}
	for i, st := range t.steps {
		if i == maxRunning {
			steps = append(steps, cutSegs(width, muted(fmt.Sprintf("   and %d more", len(t.steps)-i))))
			break
		}
		title, where := st.cells(width)
		steps = append(steps, stepLine(width, spin, title, where, nil, 0))
	}
	command := checking.Load()
	if command != nil {
		steps = append(steps, stepLine(width, spin, "Check again", *command, nil, 0))
		if width < lookMiddle {
			steps = append(steps, cutSegs(width, plain("   "), muted(*command)))
		}
	}
	var out []string
	last := t.last
	block := func(kind string, lines []string) {
		if len(lines) == 0 {
			return
		}
		if last != "" && last != kind {
			out = append(out, "")
		}
		out, last = append(out, lines...), kind
	}
	block("step", steps)
	if t.planOn && !t.planDone {
		block("plan", s.todoLines(false))
	}
	if len(t.agents) > 0 && !t.agentsDone {
		block("agents", s.agentLines(false))
	}
	block("live", []string{s.liveLine(command != nil)})
	return out
}

// worked is the time of the turn so far without the time that its questions
// waited for the user.
func (t *transcript) worked() time.Duration {
	return max(0, t.now().Sub(t.started)-time.Duration(t.waited.Load()))
}

// liveLine says what happens now.
func (s *EventSink) liveLine(check bool) string {
	t := s.tr
	after := wholeTime(t.worked())
	if t.calls > 0 {
		after = count(t.calls, "step", "steps") + " · " + after
	}
	label, hint := "Working", "ctrl+c stops"
	if t.tryFirst {
		label = "Working in the sealed copy"
	}
	tokens := ""
	thinking := len(t.steps) == 0 && len(t.busy) > 0
	for _, l := range t.busy {
		if verb, n, ok := strings.Cut(l, " · "); ok && strings.HasSuffix(n, " tok") {
			tokens = " · " + strings.TrimSuffix(n, "tok") + "tokens"
			thinking = thinking && verb != "writing"
		}
	}
	done, total := t.planCounts()
	switch {
	case check:
		label, hint = "Checking the result again", "ctrl+c skips the check"
	case t.planOn && !t.planDone && total > 0:
		label, after = "Running the plan", fmt.Sprintf("%d of %d · %s", done, total, wholeTime(t.worked()))
	case thinking:
		label = "Thinking"
	}
	return apart(t.cols(), []seg{plain(" "), {label, asAccent}, muted("   " + after + tokens)}, []seg{muted(hint)})
}

func (st *trStep) whereNote() string {
	if st.note == "" {
		return st.where
	}
	return strings.TrimSpace(st.where + " (" + st.note + ")")
}

// trBegin starts the live line of a turn.
func (s *EventSink) trBegin() {
	t := s.tr
	if t.on {
		return
	}
	t.on, t.started = true, t.now()
	t.waited.Store(0)
	liveOwned.Store(true)
	turnSink.Store(s)
	if t.ticks {
		t.stop = make(chan struct{})
		go s.tick(t.stop)
	}
}

// trEnd prints what is still open and takes the live line away.
func (s *EventSink) trEnd() {
	t := s.tr
	s.endText()
	s.trCommitPlan()
	s.trCommitAgents()
	stickyErase()
	if t.fold != nil {
		s.trBefore("step")
	}
	if t.stop != nil {
		close(t.stop)
		t.stop = nil
	}
	t.on = false
	liveOwned.Store(false)
	turnSink.CompareAndSwap(s, nil)
}

// transcriptEmit handles one event in transcript mode and reports whether it
// did; an unhandled event takes the historical path.
func (s *EventSink) transcriptEmit(e event.Event) bool {
	t := s.tr
	if s.trAgentEvent(e) {
		return true
	}
	switch ev := e.(type) {
	case event.TurnStarted:
		s.trBegin()
	case event.Busy:
		if ev.On {
			s.trBegin()
			t.busy[ev.ID] = ev.Label
		} else {
			delete(t.busy, ev.ID)
		}
	case event.ToolStarted:
		s.trBegin()
		s.endText()
		s.trToolStarted(ev)
	case event.ToolFinished:
		s.trToolFinished(ev)
	case event.ToolRejected:
		s.endText()
		if ev.Refused && t.last == "answer" {
			break // the line of the question says it
		}
		st := newStep(ev.ID, ev.Tool, "", ev.Args)
		if st.kind == "other" {
			st.title, st.where = cleanLine(ev.Tool), cleanLine(ev.Args)
		}
		title, where := st.cells(t.cols())
		s.trBefore("step")
		mark, word := seg{"✗", asError}, seg{"rejected", asWarn}
		if ev.Repeated {
			mark, word = seg{"·", asMuted}, seg{"not repeated", asMuted}
		}
		fmt.Fprintln(s.out, stepLine(t.cols(), mark, title, where, []seg{word}, 0))
		s.printTail(strings.TrimSpace(ev.Reason), tailLinesFailed)
	case event.ToolOutput:
		for _, st := range t.steps {
			if st.id == ev.ID && !st.full {
				st.out.WriteString(ev.Delta)
				st.full = st.out.Len() > maxStepOutput
			}
		}
		return true
	case event.ReasoningDelta, event.ModelStatus:
		return true // the live line already says that the model thinks
	case event.ModelCall:
		t.calls++
	case event.PlanShown:
		t.planSteps = append([]string(nil), ev.Plan.Steps...)
		t.planStatus = map[int]string{}
		t.planOn, t.planDone = false, false
		setShownPlan(&ev.Plan)
	case event.PlanProgress:
		if len(t.planSteps) > 0 && !t.planDone {
			t.planStatus[ev.Step] = ev.Status
			t.planOn = true
		}
	case event.TextDelta:
		s.trCommitPlan()
		s.trCommitAgents()
		_, _ = s.answerText().Write([]byte(ev.Text))
		s.print = true
	case event.ModelRetry:
		if ev.Agent != "" {
			return true
		}
		line := retryLine(ev, s.print)
		s.endText()
		s.trBefore("notice")
		s.wrapped(line, asWarn)
	case event.AnswerEnded:
		s.trCommitPlan()
		s.trCommitAgents()
		if !s.print && ev.Text != "" {
			_, _ = s.answerText().Write([]byte(ev.Text))
		}
		s.endText()
	case event.Notice:
		s.endText()
		if ev.Kept != nil {
			s.keptLines(ev.Kept)
			break
		}
		if ev.Once != "" {
			if s.told[ev.Once] {
				break
			}
			if s.told == nil {
				s.told = map[string]bool{}
			}
			s.told[ev.Once], ev.Level = true, event.LevelMuted
		}
		s.trBefore("notice")
		s.notice(ev)
	case event.DiffStat:
		if t.tryFirst {
			return true // the last question said it
		}
		s.trBefore("diffstat")
		s.diffStat(ev)
	case event.StatsReady:
		s.trStats(ev)
		return true
	case event.TurnEnded:
		s.trEnd()
		s.trReset()
		return true
	case event.ConfirmRequired, event.FileChanged, event.AgentStarted, event.AgentEnded:
		// Data for other frontends.
		return true
	default:
		return false
	}
	s.trAfter()
	return true
}

// trReset forgets the turn.
func (s *EventSink) trReset() {
	s.tr = &transcript{width: s.tr.width, now: s.tr.now, ticks: s.tr.ticks, busy: map[string]string{}}
	setShownPlan(nil)
}

// blockWriter prints whole lines as one block of a kind, above the live line.
type blockWriter struct {
	s    *EventSink
	kind string
	pad  bool
}

func (b blockWriter) Write(p []byte) (int, error) {
	b.s.trBefore(b.kind)
	text := string(p)
	if b.pad {
		text = Indent(text, 1)
	}
	if _, err := io.WriteString(b.s.out, text); err != nil {
		return 0, err
	}
	return len(p), nil
}

// answerText renders the model's answer: no box, and its first sentence stands
// out.
func (s *EventSink) answerText() *Renderer {
	if s.tr.text == nil {
		s.tr.text = NewRenderer(blockWriter{s, "text", true}, false)
		s.tr.text.width, s.tr.text.lead = s.tr.cols()-1, true
	}
	return s.tr.text
}

func (s *EventSink) endText() {
	if s.tr.text != nil {
		_ = s.tr.text.Flush()
		s.tr.text = nil
	}
	s.print = false
}

// TryFirst is called when a turn knows whether its changes wait for the user.
func (s *EventSink) TryFirst(on bool) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.tr == nil || s.tr.tryFirst == on {
		return
	}
	s.tr.tryFirst = on
	if on {
		s.trBefore("notice")
		s.wrapped("Trying it in a sealed copy. Your project stays as it is until you say yes.", asMuted)
		s.trAfter()
	}
}

// wrapped prints text at the left with one space, broken at the width.
func (s *EventSink) wrapped(text string, style func(string) string) {
	for _, para := range strings.Split(strings.TrimRight(text, "\n"), "\n") {
		for _, l := range wrapCells(clean(para), s.tr.cols()-1) {
			if l != "" {
				l = " " + styled(seg{l, style})
			}
			fmt.Fprintln(s.out, l)
		}
	}
}

// trToolStarted adds a running step.
func (s *EventSink) trToolStarted(ev event.ToolStarted) {
	st := newStep(ev.ID, ev.Tool, ev.Description, ev.Summary)
	var notes []string
	if ev.Notes && ev.InPlan {
		notes = append(notes, "in plan")
	}
	if ev.ApprovedAll {
		notes = append(notes, "outside plan, approved by a")
	}
	if ev.Skipped != "" {
		notes = append(notes, cleanLine(ev.Skipped)+", skipped")
	}
	st.note = strings.Join(notes, "; ")
	s.tr.steps = append(s.tr.steps, st)
}

// trToolFinished prints the line of a step, or adds a clean read, listing or
// search to the fold.
func (s *EventSink) trToolFinished(ev event.ToolFinished) {
	t := s.tr
	i := slices.IndexFunc(t.steps, func(st *trStep) bool { return st.id == ev.ID })
	st := newStep(ev.ID, ev.Name, "", ev.Summary)
	if i >= 0 {
		st = t.steps[i]
		t.steps = slices.Delete(t.steps, i, i+1)
	}
	if (ev.Name == planTool && ev.OK || ev.Name == showPlanTool) && t.last == "answer" {
		return // the line of the question says it
	}
	if ev.Name == planTool && ev.OK {
		ev.Meta = ""
	}
	mark := seg{"✓", asSuccess}
	if !ev.OK {
		mark = seg{"✗", asError}
	}
	title, where := st.cells(t.cols())
	if ev.Name == agentTool && theme.DisplayWidth(title+ev.Meta)+timeWidth+7 > t.cols() {
		ev.Meta, _, _ = strings.Cut(ev.Meta, " (") // no room to say why there are sub-agents
	}
	line := stepLine(t.cols(), mark, title, where, resultCells(st, ev), ev.Duration)
	if foldable(st.kind) && ev.OK {
		if t.fold != nil && t.fold.kind == st.kind {
			t.fold.count++
			t.fold.dur += ev.Duration
			return
		}
		if t.fold != nil {
			s.trBefore("step")
		}
		t.fold = &trFold{kind: st.kind, count: 1, dur: ev.Duration, line: line}
		return
	}
	s.trBefore("step")
	fmt.Fprintln(s.out, line)
	if ev.OK {
		return
	}
	out := st.out.String()
	switch meta := cleanLine(ev.Meta); {
	case ev.ExitCode == nil && strings.TrimSpace(ev.Error) != "":
		out = ev.Error // refused before it ran, or an error of the tool
	case st.kind != "run" && theme.DisplayWidth(meta) > 40:
		out = ev.Meta
	}
	s.printTail(out, tailLinesFailed)
}

// printTail prints the last n lines of out, and how many more there are.
func (s *EventSink) printTail(out string, n int) {
	for _, l := range tailOf(out, n, s.tr.cols()) {
		fmt.Fprintln(s.out, l)
	}
}

func tailOf(out string, n, width int) []string {
	out = strings.TrimRight(strings.ReplaceAll(out, "\r\n", "\n"), "\n")
	if strings.TrimSpace(out) == "" {
		return nil
	}
	lines := strings.Split(out, "\n")
	hidden := max(len(lines)-n, 0)
	res := make([]string, 0, n+1)
	for _, line := range lines[hidden:] {
		if i := strings.LastIndexByte(line, '\r'); i >= 0 {
			line = line[i+1:] // a progress line that was written over
		}
		res = append(res, cutSegs(width, plain("   "), seg{"│ ", asSubtle}, muted(clean(line))))
	}
	if hidden > 0 {
		res = append(res, cutSegs(width, plain("   "), muted(fmt.Sprintf("+%d lines", hidden))))
	}
	return res
}

// keptLines says what the user kept and what can follow.
func (s *EventSink) keptLines(k *event.Kept) {
	width := s.tr.cols()
	left := []seg{plain(" "), {"✓", asSuccess}, plain(" "), {"Kept " + strings.Join(k.Size, " and ") + " in your project", theme.Bold}}
	s.trBefore("kept")
	if right := []seg{muted("your answer: keep all")}; segsWidth(left)+segsWidth(right)+2 <= width {
		fmt.Fprintln(s.out, apart(width, left, right))
	} else {
		fmt.Fprintln(s.out, cutSegs(width, left...))
	}
	var next []seg
	if k.Undo {
		next = append(next, muted("Take it all back with "), seg{"/undo", asAccent}, muted("."))
	}
	if k.Commit {
		commit := []seg{muted("To commit, send "), {"commit these changes", asAccent}, muted(".")}
		if len(next) > 0 && 3+segsWidth(next)+1+segsWidth(commit) > width {
			fmt.Fprintln(s.out, cutSegs(width, append([]seg{plain("   ")}, next...)...))
			next = nil
		}
		if len(next) > 0 {
			next = append(next, muted(" "))
		}
		next = append(next, commit...)
	}
	if len(next) > 0 {
		fmt.Fprintln(s.out, cutSegs(width, append([]seg{plain("   ")}, next...)...))
	}
}

// todoLines is the to-do block: one line per plan step, or "K done" for the
// done items when the plan has more than todoFoldAbove steps.
func (s *EventSink) todoLines(final bool) []string {
	t := s.tr
	width := t.cols()
	var lines []string
	fold := len(t.planSteps) > todoFoldAbove
	done, _ := t.planCounts()
	if fold && done > 0 {
		lines = append(lines, cutSegs(width, plain(" "), seg{"✓", asSuccess}, muted(fmt.Sprintf(" %d done", done))))
	}
	for i, step := range t.planSteps {
		status := t.planStatus[i+1]
		if fold && status == event.StepDone {
			continue
		}
		mark, text := plain(" "), muted(fmt.Sprintf("%d  %s", i+1, cleanLine(step)))
		switch status {
		case event.StepInProgress:
			text.style = nil
			if mark = (seg{spinFrame(t.now()), asAccent}); final {
				mark = muted("·")
			}
		case event.StepDone:
			mark, text.style = seg{"✓", asSuccess}, nil
		case event.StepFailed:
			mark, text.style = seg{"✗", asError}, nil
		case event.StepSkipped:
			mark = muted("–")
		}
		lines = append(lines, cutSegs(width, plain(" "), mark, plain(" "), text))
	}
	return lines
}

// trCommitPlan prints the to-do block once in its final state and stops
// redrawing it.
func (s *EventSink) trCommitPlan() {
	t := s.tr
	if !t.planOn || t.planDone {
		return
	}
	s.trBefore("plan")
	for _, line := range s.todoLines(true) {
		fmt.Fprintln(s.out, line)
	}
	t.planDone = true
}

// planCounts is the done and total count of the turn's plan.
func (t *transcript) planCounts() (done, total int) {
	for i := range t.planSteps {
		if t.planStatus[i+1] == event.StepDone {
			done++
		}
	}
	return done, len(t.planSteps)
}

// trStats prints the last line of a turn: model, steps, time, tokens, and the
// cost of a model with a price. It wraps where it does not fit.
func (s *EventSink) trStats(ev event.StatsReady) {
	if s.opts.Trace {
		stickyErase()
		fmt.Fprintln(s.errw, formatEventStatsLine(ev.Stats))
	}
	s.trEnd()
	st := ev.Stats
	if !s.opts.ShowSummary || s.opts.HideSummary {
		return
	}
	var parts []string
	if eventModelValid(st.Serving) {
		name := cleanLine(eventModelDisplay(st.Serving))
		if r := strings.TrimSpace(st.Serving.Role); r != "" && r != "main" {
			name += " (" + r + ")"
		}
		parts = append(parts, name)
	}
	if st.Intent != "answer" && st.Intent != "lookup" && st.Steps > 0 {
		parts = append(parts, count(st.Steps, "step", "steps"))
	}
	if done, total := s.tr.planCounts(); done < total && s.tr.planDone {
		parts = append(parts, fmt.Sprintf("plan %d of %d", done, total))
	}
	if took := st.ModelTime + st.ToolTime; took > 0 {
		parts = append(parts, shortTime(took))
	}
	if n := st.PromptTokens + st.CompletionTokens; n > 0 {
		parts = append(parts, shortCount(n)+" tokens")
	}
	if cost, ok := st.Cost(); ok {
		parts = append(parts, event.FormatUSD(cost))
	}
	if len(parts) == 0 {
		return
	}
	s.trBefore("stats")
	s.wrapped(strings.Join(parts, " · "), asMuted)
}

// trAround brackets a write from a sink helper outside Emit (narration,
// warnings) in transcript mode; the returned func ends it.
func (s *EventSink) trAround(kind string) func() {
	s.mu.Lock()
	if s.tr == nil {
		// The lock alone: the lead's direct calls never interleave with an
		// agent's frame mid-line.
		return s.mu.Unlock
	}
	s.endText()
	s.trBefore(kind)
	return func() {
		s.trAfter()
		s.mu.Unlock()
	}
}

// GuardWriter wraps w so a write from outside the sink (the turn's own exit
// lines) goes above the live line. Without the transcript it returns w.
func (s *EventSink) GuardWriter(w io.Writer) io.Writer {
	if s == nil || s.tr == nil {
		return w
	}
	return guardWriter{s: s, w: w}
}

type guardWriter struct {
	s *EventSink
	w io.Writer
}

func (g guardWriter) Write(p []byte) (int, error) {
	g.s.mu.Lock()
	defer g.s.mu.Unlock()
	if g.s.tr.on || g.s.tr.fold != nil {
		sticky.mu.Lock()
		partial := sticky.partial
		sticky.mu.Unlock()
		if !partial {
			if g.s.tr.on && strings.Trim(string(p), "\n") == "" {
				return len(p), nil // the transcript separates its blocks by itself
			}
			g.s.trBefore("other")
		}
	}
	wrote(p)
	return g.w.Write(p)
}

// --- agents block (v0.9.0) -------------------------------------------------
// trAgentEvent updates the agents block from one agent frame and reports
// whether the frame was an agent's: those never print in the transcript.
func (s *EventSink) trAgentEvent(e event.Event) bool {
	t := s.tr
	switch ev := e.(type) {
	case event.AgentStarted:
		if ev.Agent == "" {
			return false
		}
		if t.agentsDone {
			// A new batch after the block was committed starts a new block.
			t.agents, t.agentsDone = nil, false
		}
		a := t.agent(ev.Agent)
		a.name, a.status, a.ended = redact.String(ev.Name), "running", false
		a.start = t.now()
		if at, err := time.Parse(time.RFC3339Nano, ev.StartedAt); err == nil {
			a.start = at
		}
	case event.AgentEnded:
		if ev.Agent == "" {
			return false
		}
		a := t.agent(ev.Agent)
		if name := redact.String(ev.Name); name != "" {
			a.name = name
		}
		a.status, a.ended = ev.Status, true
		if n := ev.TokensIn + ev.TokensOut; n > 0 {
			a.tokens = n
		}
		a.took = time.Duration(ev.DurationMS) * time.Millisecond
	case event.ModelCall:
		if ev.Agent == "" {
			return false
		}
		a := t.agent(ev.Agent)
		if !a.ended {
			if ev.PromptTokens != nil {
				a.tokens += *ev.PromptTokens
			}
			if ev.CompletionTokens != nil {
				a.tokens += *ev.CompletionTokens
			}
		}
	case event.ToolStarted:
		if ev.Agent == "" {
			return false
		}
		step := strings.TrimSpace(ev.Description)
		if step == "" {
			step = strings.TrimSpace(ev.Summary)
		}
		if step == "" {
			step = ev.Tool
		}
		t.agent(ev.Agent).step = redact.String(step)
	case event.ToolFinished:
		return ev.Agent != ""
	case event.ToolRejected:
		return ev.Agent != ""
	case event.ToolOutput:
		return ev.Agent != ""
	case event.ReasoningDelta:
		if ev.Agent == "" {
			return false
		}
		if a := t.agent(ev.Agent); a.step == "" {
			a.step = "thinking"
		}
	default:
		return false
	}
	s.trAfter()
	return true
}

// agent is the block line of one agent, added when first seen.
func (t *transcript) agent(id string) *trAgent {
	for _, a := range t.agents {
		if a.id == id {
			return a
		}
	}
	a := &trAgent{id: id, status: "running", start: t.now()}
	t.agents = append(t.agents, a)
	return a
}

// agentTokens is the short token count of an agent line.
func agentTokens(n int) string {
	return formatEventTok(n) + " tok"
}

// agentLines is the agents block: one line per agent, its step description
// cut so the name, status, tokens and time always fit the terminal width.
func (s *EventSink) agentLines(final bool) []string {
	t := s.tr
	width := t.cols()
	lines := make([]string, 0, len(t.agents))
	for _, a := range t.agents {
		var mark seg
		switch a.status {
		case "running":
			if mark = (seg{spinFrame(t.now()), asAccent}); final {
				mark = muted("·")
			}
		case event.AgentDone:
			mark = seg{"✓", asSuccess}
		case event.AgentFailed:
			mark = seg{"✗", asError}
		case event.AgentStopped:
			mark = muted("–")
		default:
			mark = seg{"!", asWarn}
		}
		name := a.name
		if name == "" {
			name = a.id
		}
		took := a.took
		if !a.ended {
			took = max(t.now().Sub(a.start), 0)
		}
		left := []seg{plain(" "), mark, plain(" "), plain(cleanLine(name)), muted("  " + a.status)}
		end := shortTime(took)
		right := muted(strings.Repeat(" ", max(timeWidth-len(end), 1)) + end)
		if a.tokens > 0 {
			right.text = agentTokens(a.tokens) + right.text
		}
		if step := cleanLine(a.step); step != "" && width >= lookMiddle {
			left = append(left, muted("  "+step))
		}
		lines = append(lines, apart(width, left, []seg{right}))
	}
	return lines
}

// trCommitAgents prints the agents block once in its final state and stops
// redrawing it.
func (s *EventSink) trCommitAgents() {
	t := s.tr
	if len(t.agents) == 0 || t.agentsDone {
		return
	}
	s.trBefore("agents")
	for _, line := range s.agentLines(true) {
		fmt.Fprintln(s.out, line)
	}
	t.agentsDone = true
}
