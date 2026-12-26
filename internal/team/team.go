package team

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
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
}

// Options is what a run needs from its caller.
type Options struct {
	// Dir is the folder of this run, below Konsolai's state folder.
	Dir     string
	Project string
	Engine  sandbox.Engine
	// Hide is sandbox.Turn.Hide.
	Hide []string
	// Model returns a new client for a member.
	Model func(name, effort string) (Model, error)
	// Provider is that of a model, without a client.
	Provider func(name string) string
	// Ask puts a question to the user. who is the member it is about.
	Ask func(ctx context.Context, who string, q interaction.Question) (interaction.Answer, error)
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
	// Sink gets the events of a member, or is nil.
	Sink func(member string) event.Sink
	// Say hears that a round of a task begins or that the task leaves it, or is nil.
	// It runs with the state locked and must not call the team.
	Say func(starts bool, k Task)
	// Recorder also gets the messages, actions and kept files of the lead, or is nil.
	Recorder agent.Recorder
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
	// asking lets one question of a worker stand at a time.
	asking sync.Mutex
	// packN and packMark are the last copy of the lead's packages, and packUse counts
	// who uses one. hosts are those the user let a web worker open.
	packN    int
	packMark string
	packUse  map[string]int
	hosts    map[string]bool
	// warned says that the lead was told once what is still open.
	warned bool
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
	if err := card.check(o.Reach); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(o.Dir, 0o700); err != nil {
		return nil, err
	}
	if _, err := os.Stat(filepath.Join(o.Dir, "state.json")); err == nil {
		return nil, errors.New("team: this run exists already")
	}
	return open(ctx, o, &State{Project: o.Project, Card: card, File: card})
}

// Follow takes over the limits that the user changed in the card since this run began
// or was last opened. The rest of the card stays as the run has it: the lead can have
// changed it.
func (t *Team) Follow(now Card) error {
	t.mu.Lock()
	next, file := t.st.Card, t.st.File
	t.mu.Unlock()
	next.Workers = slices.Clone(next.Workers)
	if now.Limits != file.Limits {
		next.Limits = now.Limits
	}
	if now.Lead.Money != file.Lead.Money {
		next.Lead.Money = now.Lead.Money
	}
	for i, w := range next.Workers {
		is, there := now.member(w.Name)
		if was, _ := file.member(w.Name); there && is.Money != was.Money {
			next.Workers[i].Money = is.Money
		}
	}
	if err := next.check(t.o.Reach); err != nil {
		return err
	}
	return t.change(func(s *State) { s.Card, s.File = next, now })
}

// Reopen goes on with a run after Konsolai was closed in the middle.
func Reopen(ctx context.Context, o Options) (*Team, error) {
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
	return open(ctx, o, s)
}

func open(ctx context.Context, o Options, s *State) (*Team, error) {
	if st := o.Engine.Status(ctx); st.State != sandbox.Active {
		return nil, fmt.Errorf("team: a team needs the sandbox: %s", st.Reason)
	}
	if err := o.Engine.CheckProject(o.Project); err != nil {
		return nil, err
	}
	lock, err := lockRun(o.Dir)
	if err != nil {
		return nil, err
	}
	t := &Team{o: o, st: s, lock: lock, live: map[string]*round{}, news: make(chan struct{}), next: map[string]float64{}, last: map[string]float64{}, packUse: map[string]int{}, hosts: map[string]bool{}}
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
	if err := t.checkMembers(s.Card); err != nil {
		return fail(err)
	}
	t.openPackages()
	if s.Spent == nil {
		s.Spent = map[string]float64{}
	}
	if s.Seen == nil {
		s.Seen = map[string]int{}
	}
	if s.Strangers == nil {
		s.Strangers = map[string]bool{}
	}
	if err := writeState(o.Dir, s); err != nil {
		return fail(err)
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
		if p == "" || slices.Contains(approved, p) {
			continue
		}
		if err := t.askProvider(ctx, card, p); err != nil {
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
			who = append(who, m.Name+" ("+m.Model+")")
		}
	}
	title := fmt.Sprintf("The team %s wants to use %s. The files, commands and messages of these members go there. This yes counts for this team only.", card.Name, provider)
	yes, err := t.askUser(ctx, leadName, interaction.HostCommandQuestion(title, strings.Join(who, "\n")))
	if err != nil {
		return err
	}
	if !yes {
		return fmt.Errorf("%w: %s", errProvider, provider)
	}
	return t.change(func(s *State) { s.Approved = append(s.Approved, provider) })
}

// askUser puts one question at a time. Only a plain yes is a yes.
func (t *Team) askUser(ctx context.Context, who string, q interaction.Question) (bool, error) {
	a, err := t.ask(ctx, who, q)
	return err == nil && !a.Cancelled && a.Choice == interaction.ChoiceApprove, err
}

func (t *Team) ask(ctx context.Context, who string, q interaction.Question) (interaction.Answer, error) {
	if t.o.Ask == nil {
		return interaction.Answer{Choice: interaction.ChoiceReject}, nil
	}
	t.asking.Lock()
	defer t.asking.Unlock()
	if ctx.Err() != nil {
		return interaction.Answer{}, ctx.Err()
	}
	return t.o.Ask(ctx, who, q)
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
	if t.going && !s.Closed {
		for _, k := range s.Tasks {
			if k.Status == Paused || k.Status == Waiting && t.ready(k) {
				k.Status = Working
				t.launch(k)
			}
		}
	}
	close(t.news)
	t.news = make(chan struct{})
	return writeState(t.o.Dir, s)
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
	ctx, stop := context.WithCancelCause(context.Background())
	r := &round{stop: stop}
	t.live[k.ID] = r
	t.say(true, *k)
	t.all.Add(1)
	go func() {
		defer t.all.Done()
		defer stop(nil)
		t.work(ctx, k.ID, r)
	}()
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
	t.going = false
	for _, r := range t.live {
		r.stop(errPaused)
	}
	t.mu.Unlock()
	t.all.Wait()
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
	t.st.News = append(t.st.News, News{k.ID, string(s) + ": " + why})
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
	return &s
}

// Close ends the use of this run in this process. Tasks that run are paused, so
// Reopen can go on, unless the run is over.
func (t *Team) Close() {
	t.Pause()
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
		return fmt.Errorf("%w: %s used %s of %s, and the next call would pass it", ErrMoney, member, dollars(spent), dollars(m.Money))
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
		return fmt.Errorf("%w: the %s for this run are used up", ErrMoney, dollars(t.st.Card.Limits.Money))
	}
	t.next[member] = about
	return nil
}

func (t *Team) paid(member string, cost float64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.next, member)
	t.last[member] = cost
	t.st.Spent[member] += cost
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
	m.Client.SetUsageHook(func(u llm.Usage) {
		cost, _ := m.Price.Cost(u.PromptTokens, u.CachedTokens, u.CompletionTokens)
		t.paid(member, cost)
		if m.OnUsage != nil {
			m.OnUsage(u)
		}
	})
}

// mayNotAct says why a member may not use a tool that acts outside. Everybody in a
// team can see private data: also a member without file tools gets the agreement.
func (t *Team) mayNotAct(member string) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.st.Strangers[member] {
		return member + " can see private data and has read text that a stranger wrote, also through others. It cannot act outside in this run; the user can do it"
	}
	return ""
}

func (t *Team) sawStranger(member string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.st.Strangers[member] {
		t.st.Strangers[member] = true
		_ = writeState(t.o.Dir, t.st)
	}
}
