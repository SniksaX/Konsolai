package team

import (
	"path/filepath"
	"slices"
	"time"

	"github.com/SniksaX/Konsolai/internal/llm"
)

// Board is a run as the page shows it, and as it is stored: who does what, who waits
// for what, and what it costs. It never holds the content of a file.
type Board struct {
	// Line is the run in a few numbers, for the lists.
	Line  Line   `json:"line"`
	Team  string `json:"team"`
	Goal  string `json:"goal"`
	Paper bool   `json:"no_folder,omitempty"`
	// Members begins with the lead.
	Members []BoardMember `json:"members"`
	Tasks   []BoardTask   `json:"tasks"`
	// Lead are the steps of the lead: the agreement and the checks.
	Lead []Span `json:"lead"`
	// Waits are the times when the run waited for the user.
	Waits  []Span `json:"waits,omitempty"`
	Check  string `json:"check,omitempty"`
	Limits Limits `json:"limits"`
	// Outside counts the calls that acted outside.
	Outside int `json:"outside,omitempty"`
	// Look says whether somebody looked at the page at the end, or why not.
	Look string `json:"look,omitempty"`
	// NewCard says that the run goes on with a card that the user changed.
	NewCard bool `json:"new_card,omitempty"`
	// Strangers says that the lead read text of a stranger. The next run of the
	// conversation has its talk, so it needs to know.
	Strangers bool      `json:"strangers"`
	Began     time.Time `json:"began"`
}

// Line is the state of a run in one line.
type Line struct {
	State   RunState `json:"state"`
	Working int      `json:"working"`
	Workers int      `json:"workers"`
	Spent   float64  `json:"spent"`
	Money   float64  `json:"money"`
	// Why says which limit paused the run, or is "".
	Why string `json:"why,omitempty"`
	// Limit says which money that was, so the page can lead to it.
	Limit string `json:"limit,omitempty"`
	// Trouble says that a model does not answer, so another one can help. Details is the
	// error of the program.
	Trouble bool   `json:"trouble,omitempty"`
	Details string `json:"details,omitempty"`
	// Asks is the kind of the question that is open, or "".
	Asks string `json:"asks,omitempty"`
	// Teams are the names in the choices of a general lead.
	Teams []string `json:"teams,omitempty"`
	// TeamIDs are the same teams. A team can get another name later.
	TeamIDs []int64 `json:"team_ids,omitempty"`
}

// What can pause a run is the money of the run, that of the lead, or the daily limit of a
// model, which stands in the settings.
const (
	LimitTeam = "team"
	LimitLead = "lead"
	LimitDay  = "day"
)

// RunState is where a run stands.
type RunState string

const (
	// RunQueued waits for another team to end.
	RunQueued RunState = "queued"
	RunWorks  RunState = "works"
	// RunPaused can go on: a limit was reached, the user stopped it, or Konsolai was
	// closed.
	RunPaused RunState = "paused"
	RunOver   RunState = "over"
)

// BoardMember is the lead or a worker.
type BoardMember struct {
	Name   string  `json:"name"`
	Title  string  `json:"title"`
	Role   string  `json:"role,omitempty"`
	Model  string  `json:"model"`
	Effort string  `json:"effort,omitempty"`
	Spent  float64 `json:"spent"`
	// State is working, waiting, done, failed, stopped, paused, idle, or gone for a worker
	// that is not in the team any more. Why says the reason of the lead then.
	State string `json:"state"`
	Why   string `json:"why,omitempty"`
	// Task is the one it has now, or had last.
	Task string `json:"task,omitempty"`
	// Files are the names of what it changed, and Notes says that it changes none.
	Files   []string `json:"files,omitempty"`
	Added   int      `json:"added,omitempty"`
	Removed int      `json:"removed,omitempty"`
	Notes   bool     `json:"notes,omitempty"`
	// Page is how the page of a designer looked last.
	Page *Page `json:"page,omitempty"`
}

// BoardTask is one task.
type BoardTask struct {
	ID     string   `json:"id"`
	Title  string   `json:"title"`
	Worker string   `json:"worker"`
	Status Status   `json:"status"`
	Needs  []string `json:"needs,omitempty"`
	Why    string   `json:"why,omitempty"`
	// Memory says that it could start and waits for free memory.
	Memory bool   `json:"memory,omitempty"`
	Tries  int    `json:"tries,omitempty"`
	Caught int    `json:"caught,omitempty"`
	Notes  bool   `json:"notes,omitempty"`
	Spans  []Span `json:"spans"`
}

const (
	boardFiles = 200
	boardText  = 300
)

// Board is the run now.
func (t *Team) Board() Board {
	t.mu.Lock()
	defer t.mu.Unlock()
	b := t.st.board(t.o.Project == "", t.tight, t.o.Reach)
	b.NewCard = t.newCard
	if t.waits && b.Line.State == RunWorks {
		b.Members[0].State = "waiting"
	}
	t.showPages(&b)
	return b
}

// EmptyBoard is a run that did not begin yet.
func EmptyBoard(c Card, noFolder bool) Board {
	b := (&State{Card: c, Began: time.Now()}).board(noFolder, nil, nil)
	b.Members[0].State = "waiting"
	return b
}

func (s *State) board(paper bool, tight map[string]bool, reach map[string]Reach) Board {
	b := Board{Team: s.Card.Shown(), Goal: clip(s.Card.Goal, boardText), Paper: paper, Tasks: []BoardTask{}, Lead: append([]Span{}, s.Lead...), Waits: slices.Clone(s.Waits),
		Check: s.Agreement.Check, Limits: s.Card.Limits, Outside: len(s.Outside), Look: s.Look, Began: s.Began, Strangers: s.Strangers[leadName],
		Line: Line{State: RunWorks, Workers: len(s.Card.Workers), Money: s.Card.Limits.Money, Why: s.Halted, Limit: s.Limit, Trouble: s.Trouble, Details: s.Details}}
	switch {
	case s.Closed:
		b.Line.State = RunOver
	case s.Halted != "":
		b.Line.State = RunPaused
	}
	for _, v := range s.Spent {
		b.Line.Spent += v
	}
	for _, k := range s.Tasks {
		title := k.Title
		if title == "" {
			title = clip(k.Goal, 60)
		}
		b.Tasks = append(b.Tasks, BoardTask{ID: k.ID, Title: title, Worker: k.Worker, Status: k.Status, Needs: slices.Clone(k.Needs), Why: clip(k.Why, boardText),
			Memory: tight[k.ID], Tries: k.Tries, Caught: k.Caught, Notes: k.Notes, Spans: append([]Span{}, k.Spans...)})
	}
	members, gone := s.Card.members(), map[string]string{}
	for _, g := range s.Gone {
		members, gone[g.Name] = append(members, g.Member), g.Why
	}
	for _, m := range members {
		row := BoardMember{Name: m.Name, Title: m.Shown(), Role: clip(m.Role, boardText), Model: m.Model, Effort: m.Effort, Spent: s.Spent[m.Name], State: "idle"}
		if m.Name == leadName {
			row.State = "working"
			if b.Line.State != RunWorks {
				row.State = string(b.Line.State)
			}
			b.Members = append(b.Members, row)
			continue
		}
		row.Notes = paper || !m.changes(reach)
		rank := -1
		for _, k := range s.Tasks {
			if k.Worker != m.Name {
				continue
			}
			for _, f := range k.Files {
				if len(row.Files) < boardFiles && !slices.Contains(row.Files, f) {
					row.Files = append(row.Files, f)
				}
			}
			row.Added, row.Removed = row.Added+k.Added, row.Removed+k.Removed
			// What it does now counts more than what waits, and that more than the past.
			state, r := "done", 1
			switch k.Status {
			case Working:
				state, r = "working", 4
			case Paused:
				state, r = "paused", 3
			case Waiting:
				state, r = "waiting", 2
			case Failed, Blocked:
				state = "failed"
			case Stopped:
				state = "stopped"
			}
			if r > rank || r == rank && r == 1 {
				rank, row.State, row.Task = r, state, k.ID
			}
		}
		if why, left := gone[m.Name]; left {
			row.State, row.Why = "gone", why
		}
		if row.State == "working" {
			b.Line.Working++
		}
		b.Members = append(b.Members, row)
	}
	return b
}

// Report is the last answer of the lead.
func (t *Team) Report() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.st.Report
}

// Talk is what a member said and did, from its file. It works while the member works
// and as long as the folder of the run is there.
func Talk(dir, member string) []llm.Message {
	if !simpleName.MatchString(member) {
		return nil
	}
	return readTalk(filepath.Clean(dir), member)
}
