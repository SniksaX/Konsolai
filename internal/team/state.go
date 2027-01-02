package team

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/redact"
)

// Status is where a task stands.
type Status string

const (
	// Waiting: a task it needs is not joined yet, or its worker has another one.
	// Its worker sleeps, without any model call.
	Waiting Status = "waiting"
	Working Status = "working"
	// Paused: the user stopped the turn, or Konsolai was closed. It goes on where
	// it was.
	Paused Status = "paused"
	// Done: the worker is finished, and the lead has not joined it yet.
	Done    Status = "done"
	Joined  Status = "joined"
	Failed  Status = "failed"
	Stopped Status = "stopped"
	// Blocked: a task it needs will never be joined.
	Blocked Status = "blocked"
)

// ended reports a task whose files will not be joined any more.
func (s Status) ended() bool { return s == Failed || s == Stopped || s == Blocked }

// Section is one part of the agreement, such as the API or the names.
type Section struct {
	Name string `json:"name"`
	Text string `json:"text"`
	// For are the workers it is about. None means all.
	For []string `json:"for,omitempty"`
}

// Agreement is what the lead writes before the first task: names, the API, the
// data and who owns which files.
type Agreement struct {
	Version  int       `json:"version"`
	Sections []Section `json:"sections"`
	// Owners says which worker owns a file or a folder.
	Owners map[string]string `json:"owners,omitempty"`
	// Check is the command that must pass after each join, or "".
	Check string `json:"check,omitempty"`
}

// text is the agreement as a worker reads it.
func (a Agreement) text(worker string) string {
	var b strings.Builder
	for _, s := range a.Sections {
		if s.about(worker) {
			fmt.Fprintf(&b, "## %s\n%s\n", s.Name, strings.TrimSpace(s.Text))
		}
	}
	if len(a.Owners) > 0 {
		b.WriteString("## Who owns which files\n")
		paths := make([]string, 0, len(a.Owners))
		for p := range a.Owners {
			paths = append(paths, p)
		}
		slices.Sort(paths)
		for _, p := range paths {
			fmt.Fprintf(&b, "%s: %s\n", p, a.Owners[p])
		}
	}
	if a.Check != "" {
		fmt.Fprintf(&b, "## The check\nAfter each join this must pass: %s\n", a.Check)
	}
	return b.String()
}

func (s Section) about(worker string) bool { return len(s.For) == 0 || slices.Contains(s.For, worker) }

// owner is the worker whose file this is, or "". The longest path counts.
func (a Agreement) owner(rel string) string {
	best, who := -1, ""
	for p, w := range a.Owners {
		p = strings.TrimSuffix(p, "/")
		if (rel == p || strings.HasPrefix(rel, p+"/")) && len(p) > best {
			best, who = len(p), w
		}
	}
	return who
}

// Task is one part of the job.
type Task struct {
	ID     string `json:"id"`
	Worker string `json:"worker"`
	// Title says in a few words what it is, for people.
	Title  string   `json:"title,omitempty"`
	Goal   string   `json:"goal"`
	Needs  []string `json:"needs,omitempty"`
	Status Status   `json:"status"`
	// Tries counts the rounds that failed or came back.
	Tries int `json:"tries,omitempty"`
	// Why is the reason of a task that ended, waits or came back.
	Why string `json:"why,omitempty"`
	// Report is the worker's own summary, Files what it changed, and Left what
	// cannot be joined.
	Report string   `json:"report,omitempty"`
	Files  []string `json:"files,omitempty"`
	// Notes says that its worker changes no files. Its report is all it makes, and
	// nothing is joined. Web says that the worker reads what strangers write.
	Notes bool     `json:"notes,omitempty"`
	Web   bool     `json:"web,omitempty"`
	Left  []string `json:"left,omitempty"`
	// Base is the commit of what was joined when the worker's copy was made.
	// Started says that there is a copy; Base can still be "", when nothing was
	// joined then.
	Base    string `json:"base,omitempty"`
	Started bool   `json:"started,omitempty"`
	// Told says that the worker got the notes that it needs.
	Told bool `json:"told,omitempty"`
	// Next is what the worker is told when its next round starts.
	Next string `json:"next,omitempty"`
	// Said are messages of the user that the worker has not read yet.
	Said []string `json:"said,omitempty"`
	// Conflicts are files that came back with two versions in them, and Aside those that
	// hold the other version of a file that cannot hold both.
	Conflicts []string `json:"conflicts,omitempty"`
	Aside     []string `json:"aside,omitempty"`
	// From is the commit that the next copy of the worker begins with, or "" for the end
	// of its line. It moves there when the round begins, so a crash in between loses
	// nothing.
	From string `json:"from,omitempty"`
	// Added and Removed count the changed lines of Files.
	Added   int `json:"added,omitempty"`
	Removed int `json:"removed,omitempty"`
	// Spans are the times at which its worker worked on it.
	Spans []Span `json:"spans,omitempty"`
	// Caught counts how often a join found that it does not fit the others.
	Caught int `json:"caught,omitempty"`
}

// Span is a stretch of work. To is zero while it lasts.
type Span struct {
	What string `json:"what,omitempty"`
	Task string `json:"task,omitempty"`
	// Red is a check that failed.
	Red  bool      `json:"red,omitempty"`
	From time.Time `json:"from"`
	To   time.Time `json:"to,omitzero"`
}

// News is something the lead has to know.
type News struct {
	Task string `json:"task,omitempty"`
	Text string `json:"text"`
}

// Tokens is what the model of a member read and wrote.
type Tokens struct {
	In  int `json:"in"`
	Out int `json:"out"`
}

// State is all that a run has to remember. Together with the private repository
// and the talks it is enough to go on after a restart. It is one file here; what of
// it belongs into the database is in docs/design/teams.md.
type State struct {
	Project string `json:"project"`
	Card    Card   `json:"card"`
	// File is the card as the user wrote it, see GoOn.
	File      Card               `json:"file"`
	Approved  []string           `json:"approved_providers,omitempty"`
	Agreement Agreement          `json:"agreement"`
	Tasks     []*Task            `json:"tasks,omitempty"`
	News      []News             `json:"news,omitempty"`
	Spent     map[string]float64 `json:"spent,omitempty"`
	Used      map[string]Tokens  `json:"used,omitempty"`
	// Strangers are the members that saw text of a stranger, also through a report
	// or a file of another member. StrangeFiles says so of the joined files.
	Strangers    map[string]bool `json:"strangers,omitempty"`
	StrangeFiles bool            `json:"strange_files,omitempty"`
	// Packages names the copy of the packages that the lead installed, or is "".
	Packages string `json:"packages,omitempty"`
	// Seen is the version of the agreement that a worker was last given.
	Seen map[string]int `json:"seen,omitempty"`
	// Outside are the calls that the user allowed to act outside. Each is written
	// before it runs.
	Outside []string `json:"outside,omitempty"`
	// Aside are files in the copy of the lead that hold the other version of a file that
	// cannot hold both. It must decide before the end.
	Aside []string `json:"aside,omitempty"`
	// Checked says that the check ran once on what was there before the first join.
	Checked bool `json:"checked,omitempty"`
	// Green says that the check passed once on the joined files. From then on it
	// must pass after every join.
	Green bool `json:"green,omitempty"`
	// Closed is set when the run is over.
	Closed bool `json:"closed,omitempty"`
	// Halted says which limit paused the whole run, or is "".
	Halted string `json:"halted,omitempty"`
	// Limit says which money paused it: LimitTeam, LimitLead, LimitDay, or "".
	Limit string `json:"limit,omitempty"`
	// Asked is what the user wrote in this run, the oldest first.
	Asked []string `json:"asked,omitempty"`
	// UserStop says that the user stopped the run, which waits for an answer now.
	UserStop bool `json:"user_stop,omitempty"`
	// Trouble says that a model does not answer, and Details is the error of the program.
	Trouble bool   `json:"trouble,omitempty"`
	Details string `json:"details,omitempty"`
	// Gone are the workers that this run began with or got, and that left.
	Gone []Gone `json:"gone,omitempty"`
	// Pages are how the page of each designer looked last.
	Pages map[string]*Page `json:"pages,omitempty"`
	// NewCard is what the lead still has to hear about a card that the user changed.
	NewCard []string `json:"new_card,omitempty"`
	// Skip is how many messages at the start of a member's talk its model does not get.
	Skip map[string]int `json:"skip,omitempty"`
	// Look is what became of the look at the page at the end, or "".
	Look string `json:"look,omitempty"`
	// Report is the last answer of the lead.
	Report string `json:"report,omitempty"`
	// Began is the start of the run, and Lead are the steps of the lead: the
	// agreement, the checks and the end.
	Began time.Time `json:"began,omitzero"`
	Lead  []Span    `json:"lead_spans,omitempty"`
	// Waits are the times when the run waited for the user. What is the member that asked,
	// or "" for a run that stood still until the user let it go on.
	Waits []Span `json:"waits,omitempty"`
}

func (k *Task) endSpan() {
	if n := len(k.Spans); n > 0 && k.Spans[n-1].To.IsZero() {
		k.Spans[n-1].To = time.Now()
	}
}

// stoodSince books the time from the last word of a run until it goes on.
func (s *State) stoodSince(dir string) {
	info, err := os.Stat(filepath.Join(dir, "state.json"))
	if err != nil || s.Closed || s.Began.IsZero() {
		return
	}
	// What was open when Konsolai was closed ended then. A check without an end has no result.
	closed := func(list []Span) {
		for i := range list {
			if list[i].To.IsZero() {
				list[i].To = info.ModTime()
			}
		}
	}
	closed(s.Waits)
	for _, k := range s.Tasks {
		closed(k.Spans)
	}
	s.Lead = slices.DeleteFunc(s.Lead, func(one Span) bool { return one.To.IsZero() })
	now := time.Now()
	if now.After(info.ModTime()) {
		s.Waits = append(s.Waits, Span{From: info.ModTime(), To: now})
	}
}

func (s *State) task(id string) *Task {
	for _, t := range s.Tasks {
		if t.ID == id {
			return t
		}
	}
	return nil
}

// circle returns the tasks that wait for each other, or nil.
func circle(tasks []*Task) []string {
	needs := map[string][]string{}
	for _, t := range tasks {
		needs[t.ID] = t.Needs
	}
	state := map[string]int{} // 1 on the way, 2 done
	var way []string
	var walk func(id string) []string
	walk = func(id string) []string {
		switch state[id] {
		case 1:
			return append(slices.Clone(way[slices.Index(way, id):]), id)
		case 2:
			return nil
		}
		state[id] = 1
		way = append(way, id)
		for _, n := range needs[id] {
			if c := walk(n); c != nil {
				return c
			}
		}
		way = way[:len(way)-1]
		state[id] = 2
		return nil
	}
	for _, t := range tasks {
		if c := walk(t.ID); c != nil {
			return c
		}
	}
	return nil
}

// writeState replaces the file in one step, so a crash leaves the old or the new
// one.
func writeState(dir string, s *State) error {
	b, err := json.MarshalIndent(s, "", " ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "state-")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(b)
	err = errors.Join(err, tmp.Sync(), tmp.Close())
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(dir, "state.json"))
}

func readState(dir string) (*State, error) {
	b, err := os.ReadFile(filepath.Join(dir, "state.json"))
	if err != nil {
		return nil, err
	}
	s := &State{}
	return s, json.Unmarshal(b, s)
}

// talk is the conversation of one member on disk, one message a line. A cut last
// line, after a crash, is left out.
func talkFile(dir, member string) string { return filepath.Join(dir, "talk-"+member+".jsonl") }

func addTalk(dir, member string, m llm.Message) error {
	if m.Role == llm.RoleSystem {
		return nil // the loop makes it again
	}
	// Masked like every stored conversation.
	m.Content, m.ReasoningContent = redact.String(m.Content), ""
	m.ToolCalls = slices.Clone(m.ToolCalls)
	for i := range m.ToolCalls {
		m.ToolCalls[i].Function.Arguments = redact.Arguments(m.ToolCalls[i].Function.Arguments)
	}
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(talkFile(dir, member), os.O_APPEND|os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	last := []byte{'\n'}
	if fi, err := f.Stat(); err == nil && fi.Size() > 0 {
		_, _ = f.ReadAt(last, fi.Size()-1)
	}
	if last[0] != '\n' {
		b = append([]byte{'\n'}, b...) // a crash cut the line before
	}
	_, err = f.Write(append(b, '\n'))
	return errors.Join(err, f.Close())
}

func readTalk(dir, member string) []llm.Message {
	out := talkLines(dir, member)
	// A call without its answer is no valid conversation.
	return append(out, llm.MissingToolReplies(out)...)
}

func talkLines(dir, member string) []llm.Message {
	f, err := os.Open(talkFile(dir, member))
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []llm.Message
	in := bufio.NewReader(f)
	for {
		line, err := in.ReadBytes('\n')
		if err != nil {
			break // the end, or a line that was not written to its end
		}
		var m llm.Message
		if json.Unmarshal(line, &m) == nil {
			out = append(out, m)
		}
	}
	return out
}

// history is the talk of a member as its model gets it.
func (t *Team) history(member string) []llm.Message {
	t.mu.Lock()
	skip := t.st.Skip[member]
	t.mu.Unlock()
	out := talkLines(t.o.Dir, member)
	out = out[min(skip, len(out)):]
	return append(out, llm.MissingToolReplies(out)...)
}

func dollars(v float64) string { return fmt.Sprintf("$%.2f", v) }

// Left is a run on disk that is not over.
type Left struct {
	Dir   string
	State *State
	// Open says that a Konsolai works on it now.
	Open bool
}

// Runs lists the runs in the folders below dir that are not over.
func Runs(dir string) []Left {
	list, _ := os.ReadDir(dir)
	var out []Left
	for _, d := range list {
		run := filepath.Join(dir, d.Name())
		s, err := readState(run)
		if err != nil || s.Closed {
			continue
		}
		lock, err := lockRun(run)
		if err == nil {
			lock.Close()
		}
		out = append(out, Left{Dir: run, State: s, Open: errors.Is(err, ErrInUse)})
	}
	return out
}

// Drop throws a run away, unless a Konsolai works on it.
func Drop(dir string) error {
	if _, err := os.Stat(dir); err != nil {
		return err
	}
	lock, err := lockRun(dir)
	if err != nil {
		return err
	}
	defer lock.Close()
	letGo(dir, true)
	takeShots(dir)
	return removeAll(dir)
}
