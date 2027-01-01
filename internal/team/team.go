package team

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/redact"
	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/sandbox"
	"github.com/SniksaX/Konsolai/internal/staging"
	"github.com/SniksaX/Konsolai/internal/tools"
)

var (
	errStopped  = errors.New("the user stopped it")
	errLeadStop = errors.New("the lead stopped it")
	errPaused   = errors.New("the work was paused")
	errProvider = errors.New("the user did not agree to this provider for this team")
	// ErrMoney ends a member that used up its money or that of the run.
	ErrMoney = errors.New("the money limit was reached")
	// ErrHalted pauses the whole run: a limit was reached that no member can do
	// anything about. It counts as nobody's failed try.
	ErrHalted = errors.New("the team is paused")
	// ErrInUse says that another Konsolai has this run open.
	ErrInUse = errors.New("team: this run is open in another Konsolai")
)

// Model is one model as the caller's settings have it.
type Model struct {
	// Client is made for this member alone: its hooks belong to the team.
	Client *llm.Client
	// Provider names whose computer it runs on, such as a host. "" is the user's own
	// computer, which needs no yes.
	Provider string
	Price    event.Pricing
	// Policy is asked before each call, after the team's own limits, and OnUsage
	// hears what each call used. Both can be nil.
	Policy  func() error
	OnUsage func(llm.Usage)
	// Spend holds a limit that counts for more than this team, such as that of a day,
	// or is nil. Its error pauses the run.
	Spend func(id string, input, output int) (done func(), err error)
}

// Options is what a run needs from its caller.
type Options struct {
	// Dir is the folder of this run, below Konsolai's state folder.
	Dir string
	// Project is the folder of the project. "" is a team without a folder: its
	// workers write notes, and the report of the lead is all it makes.
	Project string
	Engine  sandbox.Engine
	// Hide is sandbox.Turn.Hide.
	Hide []string
	// Model returns a new client for a member.
	Model func(name, effort string) (Model, error)
	// Provider is that of a model, without a client.
	Provider func(name string) string
	// Agreed says that the user agreed to a provider in this conversation before, and
	// Agree keeps a new yes. Both can be nil.
	Agreed func(provider string) bool
	Agree  func(provider string)
	// Ask puts a question to the user. who is the member it is about.
	Ask func(ctx context.Context, who string, q interaction.Question) (interaction.Answer, error)
	// NoBuilder says that the user said no to a worker that changes files in this
	// conversation. Builder hears the answer: the new worker, which it keeps in the card
	// of the team, or nil for a no. Without it a yes counts for this run.
	NoBuilder bool
	Builder   func(m *Member)
	// NoEnds says that "Keep nothing" ends the run. Without it the run stays for later.
	NoEnds bool
	// Quit ends the turn after the user stopped the team in a question, or is nil.
	Quit func()
	// Tools are the settings of Konsolai's own tools. Files lists the project, and
	// WebCache is nil for none.
	Tools    tools.Options
	Files    tools.FileLister
	WebCache tools.WebCache
	// Guard makes a guard with the user's rules, or is nil for the usual one.
	Guard func() (*safety.Guard, error)
	// MoreTools are other tools, such as those of MCP servers, and Reach is what the
	// user's settings say about them. A tool that is not in Reach acts outside.
	MoreTools []tools.Tool
	Reach     map[string]Reach
	// Servers is Known.Servers. Connect returns the tools of one of them for a member,
	// and what each can do. An error says that the server does not answer.
	Servers map[string]bool
	Connect func(ctx context.Context, server string, m Member) ([]tools.Tool, map[string]Reach, error)
	// Share is what a member that sees the project knows of it besides the files, or is
	// nil. text is what the member is about to work on.
	Share func(ctx context.Context, m Member, client *llm.Client, text string) Shared
	// Room says whether the memory is enough for one more copy, or is nil.
	Room func() bool
	// Sink gets the events of a member, or is nil.
	Sink func(member string) event.Sink
	// Say hears that a round of a task begins or that the task leaves it, or is nil.
	// It runs with the state locked and must not call the team.
	Say func(starts bool, k Task)
	// Recorder also gets the messages, actions and kept files of the lead, or is nil.
	Recorder agent.Recorder
	// History is what the user and the lead said before this run. Strangers says that it
	// can hold text of a stranger, from a run before.
	History   []llm.Message
	Strangers bool
	// Board hears that something changed that Board shows, or is nil. It runs with the
	// state locked and must not call the team.
	Board func()
	// Context marks the context of everything that a member does, or is nil.
	Context func(ctx context.Context, member string) context.Context
	// Configure sets how a member's model is called, or is nil. It must not change
	// what the team set: the tools, the box and who is asked.
	Configure func(m Member, cfg *agent.Config)
	// MaxSteps, WorkLimit and CheckLimit bound one round of a worker and one check.
	MaxSteps              int
	WorkLimit, CheckLimit time.Duration
}

// Team is one run. Its methods are safe for concurrent use.
type Team struct {
	o    Options
	repo *privateRepo
	lock *os.File

	mu sync.Mutex
	st *State
	// live are the rounds that run now, by task.
	live map[string]*round
	// news is closed and made again whenever something changed.
	news chan struct{}
	// waits says that the lead has nothing to do until a worker is done.
	waits bool
	// going is false until the first Go and after Pause: no worker starts then.
	going bool
	// next is what a running model call will cost about, by member.
	next, last map[string]float64
	all        sync.WaitGroup

	// lead is the copy with everything that is joined, and leadKeep saves it. Both
	// are there while Run runs, and only it and its tools use them.
	lead     *staging.Box
	leadKeep *keeper
	// joining lets one task be joined at a time.
	joining sync.Mutex
	// saving guards the branches and start, the versions of the project.
	saving sync.Mutex
	start  files
	// asking lets one question of a worker stand at a time. Who has put something in it asks.
	asking chan struct{}
	// readyPage is the page that the user can look at while the rest goes on, in a sentence.
	// See showReady.
	readyPage string
	// packN and packMark are the last copy of the lead's packages, and packUse counts
	// who uses one. hosts are those the user let a web worker open.
	packN    int
	packMark string
	packUse  map[string]int
	hosts    map[string]bool
	// warned says that the lead was told once what is still open.
	warned bool
	// asked are the pairs of tasks for which the lead was asked once about a need.
	asked map[string]bool
	// noBuilder says that the user wants no worker that changes files.
	noBuilder bool
	// seen are the pictures of the last look of each designer, and forLead those that the lead
	// gets with its next step. leadSees says that its model may get pictures.
	seen     map[string][]llm.Picture
	forLead  []llm.Message
	leadSees bool
	// shots are the pictures of the last looks of each designer, the newest last.
	shots map[string][][]pageShot
	// newCard says that this turn goes on with a card that the user changed.
	newCard bool
	// halt ends the turn of the lead when the run is paused, and is nil without one.
	halt context.CancelCauseFunc
	// judges counts how often the page of a task was judged.
	judges map[string]int
	// planned says that the user saw a plan for this message.
	planned bool
	// words are messages of the user that the lead has not read yet. hears says that it
	// will come to read them.
	words []string
	hears bool
	// tight are the tasks that wait for memory, and recheck looks once more.
	tight   map[string]bool
	recheck *time.Timer
}

func (o Options) known() Known {
	return Known{Reach: o.Reach, Servers: o.Servers, NoFolder: o.Project == ""}
}

// round is one worker at work.
type round struct {
	stop  context.CancelCauseFunc
	inbox []string
	// cannot is why the worker gave the task back, or "".
	cannot string
}

// New starts a run. The card must be checked by the user or come from the user.
func New(ctx context.Context, o Options, card Card) (*Team, error) {
	if err := card.Check(o.known()); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(o.Dir, 0o700); err != nil {
		return nil, err
	}
	if _, err := os.Stat(filepath.Join(o.Dir, "state.json")); err == nil {
		return nil, errors.New("team: this run exists already")
	}
	return open(ctx, o, &State{Project: o.Project, Card: card, File: card}, nil)
}

// Reopen goes on with a run after Konsolai was closed in the middle.
func Reopen(ctx context.Context, o Options) (*Team, error) { return reopen(ctx, o, nil) }

func reopen(ctx context.Context, o Options, now *Card) (*Team, error) {
	s, err := readState(o.Dir)
	if err != nil {
		return nil, err
	}
	if s.Project != o.Project {
		return nil, errors.New("team: this run belongs to another project")
	}
	for _, t := range s.Tasks {
		if t.Status == Working {
			t.Status = Paused
			t.Next = closedText
		}
	}
	s.stoodSince(o.Dir)
	return open(ctx, o, s, now)
}

// open takes the lock and the files of a run. now is the card of now, or nil.
func open(ctx context.Context, o Options, s *State, now *Card) (*Team, error) {
	if st := o.Engine.Status(ctx); st.State != sandbox.Active {
		return nil, fmt.Errorf("team: a team needs the sandbox: %s", st.Reason)
	}
	if o.Project != "" {
		if err := o.Engine.CheckProject(o.Project); err != nil {
			return nil, err
		}
	}
	lock, err := lockRun(o.Dir)
	if err != nil {
		return nil, err
	}
	t := &Team{o: o, st: s, lock: lock, live: map[string]*round{}, news: make(chan struct{}), asking: make(chan struct{}, 1), next: map[string]float64{}, last: map[string]float64{}, packUse: map[string]int{}, hosts: map[string]bool{}, tight: map[string]bool{}}
	fail := func(err error) (*Team, error) {
		lock.Close()
		return nil, err
	}
	if t.repo, err = openRepo(ctx, filepath.Join(o.Dir, "work.git")); err != nil {
		return fail(err)
	}
	if t.start, err = t.repo.files(ctx, t.repo.head(ctx, startLine)); err != nil {
		return fail(err)
	}
	switch {
	case s.Closed: // it is only read
	case now != nil:
		err = t.follow(ctx, *now)
	default:
		err = t.checkMembers(s.Card)
	}
	if err != nil {
		return fail(err)
	}
	t.newCard = len(s.NewCard) > 0
	t.openPackages()
	if s.Began.IsZero() {
		s.Began = time.Now()
	}
	if s.Spent == nil {
		s.Spent = map[string]float64{}
	}
	if s.Used == nil {
		s.Used = map[string]Tokens{}
	}
	if s.Seen == nil {
		s.Seen = map[string]int{}
	}
	if s.Strangers == nil {
		s.Strangers = map[string]bool{}
	}
	if o.Strangers {
		s.Strangers[leadName] = true
	}
	if err := writeState(o.Dir, s); err != nil {
		return fail(err)
	}
	if !s.Closed {
		var files []string
		for _, k := range s.Tasks {
			files = append(files, k.Files...)
		}
		hold(o.Dir, o.Project, s.Card.Shown(), files)
		t.shots = takeShots(o.Dir)
	}
	return t, nil
}

// Begin asks for each provider that the user did not agree to for this team. It
// comes before the first model call.
func (t *Team) Begin(ctx context.Context) error {
	t.mu.Lock()
	card, approved := t.st.Card, slices.Clone(t.st.Approved)
	t.mu.Unlock()
	for _, m := range card.members() {
		p := t.o.Provider(m.Model)
		if p == "" {
			continue
		}
		if slices.Contains(approved, p) {
			if t.o.Agree != nil {
				t.o.Agree(p) // it was before a restart
			}
			continue
		}
		if t.o.Agreed != nil && t.o.Agreed(p) {
			if err := t.change(func(s *State) { s.Approved = append(s.Approved, p) }); err != nil {
				return err
			}
		} else if err := t.askProvider(ctx, card, p); err != nil {
			return err
		}
		approved = append(approved, p)
	}
	return nil
}

func (t *Team) askProvider(ctx context.Context, card Card, provider string) error {
	var who []string
	for _, m := range card.members() {
		if t.o.Provider(m.Model) == provider {
			who = append(who, m.Shown()+" ("+m.Model+")")
		}
	}
	counts := "run"
	if t.o.Agree != nil {
		counts = "conversation"
	}
	title := fmt.Sprintf("The team %s wants to use %s. The files, commands and messages of these members go there. This yes counts for this %s of the team.", card.Shown(), provider, counts)
	yes, err := t.askUser(ctx, leadName, interaction.HostCommandQuestion(title, strings.Join(who, "\n")))
	if err != nil {
		return err
	}
	if !yes {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("%w: %s", errProvider, provider)
	}
	if t.o.Agree != nil {
		t.o.Agree(provider)
	}
	return t.change(func(s *State) { s.Approved = append(s.Approved, provider) })
}

// askUser puts one question at a time. Only a plain yes is a yes.
func (t *Team) askUser(ctx context.Context, who string, q interaction.Question) (bool, error) {
	return t.askUnless(ctx, who, q, nil)
}

// askUnless is askUser for a question that the answer to the one before it can settle. known
// says so when its turn comes, or is nil.
func (t *Team) askUnless(ctx context.Context, who string, q interaction.Question, known func() bool) (bool, error) {
	a, err := t.askIn(ctx, who, q, known)
	return err == nil && !a.Cancelled && a.Choice == interaction.ChoiceApprove, err
}

// Waits books that who waits for the user from now until the returned function is called.
// That time does not count as work.
func (t *Team) Waits(who string) (over func()) {
	at := 0
	_ = t.change(func(s *State) {
		at = len(s.Waits)
		s.Waits = append(s.Waits, Span{What: who, From: time.Now()})
	})
	return func() { _ = t.change(func(s *State) { s.Waits[at].To = time.Now() }) }
}

func (t *Team) ask(ctx context.Context, who string, q interaction.Question) (interaction.Answer, error) {
	return t.askIn(ctx, who, q, nil)
}

func (t *Team) askIn(ctx context.Context, who string, q interaction.Question, known func() bool) (interaction.Answer, error) {
	if t.o.Ask == nil {
		return interaction.Answer{Choice: interaction.ChoiceReject}, nil
	}
	select { // a stop must not wait for the question of somebody else
	case t.asking <- struct{}{}:
		defer func() { <-t.asking }()
	case <-ctx.Done():
	}
	if ctx.Err() != nil {
		return interaction.Answer{}, ctx.Err()
	}
	if known != nil && known() {
		return interaction.Answer{Choice: interaction.ChoiceApprove}, nil
	}
	over := t.Waits(who)
	if who != leadName {
		t.mu.Lock()
		name := t.shown(who)
		t.mu.Unlock()
		if !strings.HasPrefix(q.Title, name+" ") {
			q.Title = name + " asks: " + q.Title
		}
	}
	a, err := t.o.Ask(ctx, who, q)
	over()
	if err == nil && a.Choice == interaction.ChoiceQuit {
		// It stops all of them, and is nobody's failed try.
		t.mu.Lock()
		t.pause()
		t.mu.Unlock()
		if t.o.Quit != nil {
			t.o.Quit()
		}
	}
	return a, err
}

// change edits the state, saves it, starts what can start and wakes who waits.
func (t *Team) change(edit func(s *State)) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if edit != nil {
		edit(t.st)
	}
	return t.settle()
}

// settle runs with mu held. It is the only place where a task starts or learns that
// it never will, so no task can be forgotten.
func (t *Team) settle() error {
	s := t.st
	for again := true; again; {
		again = false
		for _, k := range s.Tasks {
			if k.Status != Waiting {
				continue
			}
			if n, why := t.never(k); n != "" {
				k.Status, k.Why = Blocked, fmt.Sprintf("it needs %s, which %s", n, why)
				s.News = append(s.News, News{k.ID, "cannot start: " + k.Why + ". Give a new task that takes its place, or finish without it."})
				again = true
			}
		}
	}
	clear(t.tight)
	if t.going && !s.Closed {
		for _, k := range s.Tasks {
			if k.Status == Paused || k.Status == Waiting && t.ready(k) {
				if !t.room() {
					t.tight[k.ID] = true
					continue
				}
				k.Status = Working
				t.launch(k)
			}
		}
	}
	if len(t.tight) > 0 && t.recheck == nil {
		// The end of another round looks again at once. This is for memory that another
		// program gives back.
		t.recheck = time.AfterFunc(roomEvery, func() {
			t.mu.Lock()
			defer t.mu.Unlock()
			t.recheck = nil
			_ = t.settle()
		})
	}
	t.wake()
	return writeState(t.o.Dir, s)
}

// roomEvery is how often a task that waits for memory looks again.
const roomEvery = 3 * time.Second

// room says whether one more copy can start. The first one always can. It runs with mu
// held.
func (t *Team) room() bool { return len(t.live) == 0 || t.o.Room == nil || t.o.Room() }

// wake tells everybody who waits that something changed. It runs with mu held.
func (t *Team) wake() {
	close(t.news)
	t.news = make(chan struct{})
	if t.o.Board != nil {
		t.o.Board()
	}
}

// never names a needed task that will not be joined.
func (t *Team) never(k *Task) (need, why string) {
	for _, n := range k.Needs {
		if o := t.st.task(n); o == nil {
			return n, "does not exist"
		} else if o.Status.ended() {
			return n, string(o.Status)
		}
	}
	return "", ""
}

// ready reports a task whose needs are joined and whose worker has nothing else.
func (t *Team) ready(k *Task) bool {
	for _, n := range k.Needs {
		if o := t.st.task(n); o == nil || o.Status != Joined {
			return false
		}
	}
	for _, o := range t.st.Tasks {
		if o != k && o.Worker == k.Worker && (o.Status == Working || o.Status == Paused || o.Status == Done) {
			return false
		}
	}
	return true
}

// launch runs with mu held.
func (t *Team) launch(k *Task) {
	ctx, stop := context.WithCancelCause(t.as(context.Background(), k.Worker))
	r := &round{stop: stop}
	t.live[k.ID] = r
	k.Spans = append(k.Spans, Span{From: time.Now()})
	t.say(true, *k)
	t.all.Add(1)
	go func() {
		defer t.all.Done()
		defer stop(nil)
		t.work(ctx, k.ID, r)
	}()
}

func (t *Team) as(ctx context.Context, member string) context.Context {
	if t.o.Context == nil {
		return ctx
	}
	return t.o.Context(ctx, member)
}

func (t *Team) say(starts bool, k Task) {
	if t.o.Say != nil {
		t.o.Say(starts, k)
	}
}

// Go starts the tasks that can start, also those that were paused.
func (t *Team) Go() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.going = true
	return t.settle()
}

// Pause stops all workers and waits for them. Their files are safe in their
// branches, and Go lets them go on.
func (t *Team) Pause() {
	t.mu.Lock()
	t.pause()
	t.mu.Unlock()
	t.all.Wait()
}

// pause runs with mu held.
func (t *Team) pause() {
	t.going = false
	for _, r := range t.live {
		r.stop(errPaused)
	}
}

// haltFor pauses the run with mu held, for a limit that no member can do anything
// about. That is nobody's failed try. The reason stands in the state, and the turn of the
// lead ends with it.
func (t *Team) haltFor(why, limit string) {
	if t.st.Halted == "" {
		t.st.Halted, t.st.Limit = why, limit
	}
	t.pause()
	if t.halt != nil {
		t.halt(fmt.Errorf("%w: %s", ErrHalted, t.st.Halted))
	}
}

// Tell gives the lead a message of the user, which it reads before its next step. It
// says no when the lead is not at work: before its turn, at the last question and after.
func (t *Team) Tell(text string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.hearsNow() {
		return false
	}
	t.words = append(t.words, text)
	t.wake()
	return true
}

// Hears reports that the lead reads messages now: Tell would take one.
func (t *Team) Hears() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.hearsNow()
}

// hearsNow is Hears with mu held.
func (t *Team) hearsNow() bool { return t.hears && t.st.Halted == "" }

// ToWorker is a message of the user to one worker, as the conversation of the team has it.
// reads says that the worker reads it itself.
func ToWorker(name, text string, reads bool) string {
	if reads {
		return "To " + name + ", who reads it now: " + text
	}
	return "To " + name + ": " + text
}

// TellWorker gives a message of the user to one worker, which reads it before its next
// step. The lead gets it too: to know it, or as a wish for this worker when the worker has
// nothing to do now. said is how it stands in the conversation. ok is that of Tell.
func (t *Team) TellWorker(worker, text string) (said string, ok bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	m, there := t.st.Card.member(worker)
	if !there || worker == leadName || !t.hearsNow() {
		return "", false
	}
	reads := false
	for _, k := range t.st.Tasks {
		if k.Worker == worker && k.Status == Working && t.live[k.ID] != nil {
			k.Said, reads = append(k.Said, text), true
			_ = writeState(t.o.Dir, t.st)
			break
		}
	}
	said = ToWorker(m.Shown(), text, reads)
	t.words = append(t.words, said)
	t.wake()
	return said, true
}

// heard gives the lead what the user wrote.
func (t *Team) heard() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := t.words
	t.words = nil
	return out
}

func (t *Team) listen(on bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.hears = on
}

// StopWorker ends what a worker has to do now, for the user.
func (t *Team) StopWorker(worker string) bool {
	t.mu.Lock()
	var ids []string
	for _, k := range t.st.Tasks {
		if k.Worker == worker && (k.Status == Working || k.Status == Paused || k.Status == Waiting && t.ready(k)) {
			ids = append(ids, k.ID)
		}
	}
	t.mu.Unlock()
	stopped := false
	for _, id := range ids {
		stopped = t.Stop(id) || stopped
	}
	return stopped
}

// strange reports notes that can hold text of a stranger. It runs with mu held.
func (t *Team) strange(k *Task) bool { return k.Web || t.st.Strangers[k.Worker] }

// makesNotes reports a worker whose report is all it makes.
func (t *Team) makesNotes(m Member) bool { return t.o.Project == "" || !m.changes(t.o.Reach) }

// MoreMoney raises the money of the run at once. Less than now changes nothing.
func (t *Team) MoreMoney(limit float64) error {
	return t.change(func(s *State) {
		if limit <= 1000 && limit > s.Card.Limits.Money {
			s.Card.Limits.Money, s.File.Limits.Money = limit, limit
		}
	})
}

// Stop ends one task for the user. The others go on, and those that need it are
// told.
func (t *Team) Stop(id string) bool { return t.stop(id, errStopped) }

func (t *Team) stop(id string, why error) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	k := t.st.task(id)
	if k == nil || k.Status == Joined || k.Status.ended() {
		return false
	}
	if r := t.live[id]; r != nil {
		r.stop(why) // the round itself says that it ended
		return true
	}
	t.end(k, Stopped, why.Error())
	return t.settle() == nil
}

// end runs with mu held.
func (t *Team) end(k *Task, s Status, why string) {
	k.Status, k.Why = s, why
	text := string(s) + ": " + why
	if len(k.Said) > 0 {
		text += ". It did not read any more what the user wrote to it: " + strings.Join(k.Said, " ")
		k.Said = nil
	}
	t.st.News = append(t.st.News, News{k.ID, text})
}

// Snapshot is the state now. A page that was reloaded needs nothing else.
func (t *Team) Snapshot() *State {
	t.mu.Lock()
	defer t.mu.Unlock()
	s := *t.st
	s.Tasks = nil
	for _, k := range t.st.Tasks {
		c := *k
		s.Tasks = append(s.Tasks, &c)
	}
	s.News = slices.Clone(s.News)
	s.Spent = map[string]float64{}
	for m, v := range t.st.Spent {
		s.Spent[m] = v
	}
	s.Used = maps.Clone(t.st.Used)
	return &s
}

// Close ends the use of this run in this process. Tasks that run are paused, so
// Reopen can go on, unless the run is over.
func (t *Team) Close() {
	t.Pause()
	t.mu.Lock()
	if t.recheck != nil {
		t.recheck.Stop()
	}
	letGo(t.o.Dir, t.st.Closed)
	t.keepShots()
	t.mu.Unlock()
	t.lock.Close()
}

// mayPay stops a model call that would pass a limit. It counts what the running
// calls of all members will cost about: the last call of each says how much.
func (t *Team) mayPay(member, provider string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if provider != "" && !slices.Contains(t.st.Approved, provider) {
		return fmt.Errorf("%w: %s", errProvider, provider)
	}
	m, _ := t.st.Card.member(member)
	about := t.last[member]
	if spent := t.st.Spent[member]; m.Money > 0 && spent+about >= m.Money {
		err := fmt.Errorf("%w: %s used %s of %s, and the next call would pass it", ErrMoney, m.Shown(), dollars(spent), dollars(m.Money))
		if member == leadName {
			t.haltFor(err.Error(), LimitLead) // without a lead nobody can go on
		}
		return err
	}
	sum := about
	for _, v := range t.st.Spent {
		sum += v
	}
	for who, v := range t.next {
		if who != member {
			sum += v
		}
	}
	if sum >= t.st.Card.Limits.Money {
		err := fmt.Errorf("%w: the %s for this run are used up", ErrMoney, dollars(t.st.Card.Limits.Money))
		t.haltFor(err.Error(), LimitTeam)
		return err
	}
	t.next[member] = about
	return nil
}

func (t *Team) paid(member string, cost float64, used Tokens) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.next, member)
	t.last[member] = cost
	t.st.Spent[member] += cost
	sum := t.st.Used[member]
	t.st.Used[member] = Tokens{In: sum.In + used.In, Out: sum.Out + used.Out}
	if t.o.Board != nil {
		t.o.Board()
	}
	_ = writeState(t.o.Dir, t.st)
}

// hook makes a client pay from the team's money.
func (t *Team) hook(member string, m Model) {
	m.Client.SetPolicy(func() error {
		if m.Policy != nil {
			if err := m.Policy(); err != nil {
				return err
			}
		}
		return t.mayPay(member, m.Provider)
	})
	if m.Spend != nil {
		m.Client.SetSpendGuard(func(id string, input, output int) (func(), error) {
			done, err := m.Spend(id, input, output)
			if err != nil {
				t.mu.Lock()
				t.haltFor(err.Error()+". That limit belongs to the model, so more money for the team does not help", LimitDay)
				t.mu.Unlock()
			}
			return done, err
		})
	}
	m.Client.SetFailHook(func(err error) {
		kind := llm.TroubleOf(err)
		if kind == "" {
			return
		}
		t.mu.Lock()
		defer t.mu.Unlock()
		// As the card shows it: the last part of its name, else its name in the settings.
		name := path.Base(m.Client.ModelID())
		if name == "." || name == "/" {
			card, _ := t.st.Card.member(member)
			name = card.Model
		}
		if t.st.Halted == "" {
			t.st.Trouble, t.st.Details = true, short(redact.String(err.Error()), 600)
		}
		t.haltFor(troubleText(kind, name), "")
	})
	m.Client.SetUsageHook(func(u llm.Usage) {
		cost, _ := m.Price.Cost(u.PromptTokens, u.CachedTokens, u.CompletionTokens)
		t.paid(member, cost, Tokens{In: u.PromptTokens, Out: u.CompletionTokens})
		if m.OnUsage != nil {
			m.OnUsage(u)
		}
	})
}

// troubleText says what is wrong with a model and what the user can do.
func troubleText(kind llm.Trouble, model string) string {
	switch kind {
	case llm.WrongKey:
		return "The key for the model " + model + " is not accepted. Check the key in the settings, or choose another model."
	case llm.NoMoney:
		return "There is no money left at the provider of the model " + model + ". Pay in there, or choose another model."
	case llm.UnknownModel:
		return "The provider does not know the model " + model + ". Check its name in the settings, or choose another model."
	case llm.Broken:
		return "The provider of the model " + model + " has a problem right now. Try again later, or choose another model."
	}
	return "The model " + model + " cannot be reached. If it needs a VPN, check that. Or choose another model."
}

// mayNotAct says why a member may not use a tool that acts outside. Everybody in a
// team can see private data: also a member without file tools gets the agreement.
func (t *Team) mayNotAct(member string) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.st.Strangers[member] {
		return t.shown(member) + " can see private data and has read text that a stranger wrote, also through others. It cannot act outside in this run; the user can do it"
	}
	return ""
}

// shown is the name of a member that people read. It runs with mu held.
func (t *Team) shown(member string) string {
	if m, ok := t.st.Card.member(member); ok && member != leadName {
		return m.Shown()
	}
	return member
}

func (t *Team) sawStranger(member string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.st.Strangers[member] {
		t.st.Strangers[member] = true
		_ = writeState(t.o.Dir, t.st)
	}
}
