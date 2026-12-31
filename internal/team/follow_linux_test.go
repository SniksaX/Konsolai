package team

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/llm"
)

// cut runs a team until at is closed, stops it there, and leaves the run on disk.
func (b *bench) cut(c Card, at chan struct{}) {
	b.t.Helper()
	b.cutTeam(b.start(c), at)
}

func (b *bench) cutTeam(team *Team, at chan struct{}) {
	b.t.Helper()
	ctx, stop := context.WithTimeout(context.Background(), time.Minute)
	defer stop()
	go func() { <-at; stop() }()
	if err := team.Run(ctx, "Make it.", nil); !errors.Is(err, context.Canceled) {
		b.t.Fatalf("the stopped run ended with %v", err)
	}
	team.Close()
}

func (b *bench) script(who string, steps ...step) {
	b.model.mu.Lock()
	defer b.model.mu.Unlock()
	b.model.scripts[who], b.model.at[who] = steps, 0
}

// modelsOf notes which model and which effort each client was made for. The server of the
// test has one model, so all go there.
func modelsOf(o *Options, gone string) *[]string {
	var mu sync.Mutex
	var list []string
	model := o.Model
	o.Model = func(name, effort string) (Model, error) {
		mu.Lock()
		defer mu.Unlock()
		list = append(list, name+" "+effort)
		if name == gone {
			return Model{}, errors.New("there is no such model")
		}
		return model("test", effort)
	}
	return &list
}

// A run that goes on takes the card of now: models, effort, tools and limits. A model
// that is not in the settings any more must not hold it, and a new provider asks first.
func TestGoesOnWithTheNewCard(t *testing.T) {
	at := make(chan struct{})
	b := newBench(t, sample, map[string][]step{
		leadName: {agree("", nil), give(order{"id": "api-1", "worker": "api", "goal": "Make app/api.py."}), joins("true")},
		"api":    {write("app/api.py", apiPy), hang(at)},
	})
	old := card("api")
	b.cut(old, at)

	seen := modelsOf(&b.opts, "")
	b.opts.Provider = func(name string) string {
		if name == "far" {
			return "models.example"
		}
		return ""
	}
	model := b.opts.Model
	b.opts.Model = func(name, effort string) (Model, error) {
		m, err := model(name, effort)
		if name == "far" {
			m.Provider, m.Price = "models.example", event.Pricing{Remote: true, PriceIn: 1, PriceOut: 1}
		}
		return m, err
	}
	now := card("api", "page")
	now.Lead.Model, now.Lead.Effort = "other", "low"
	now.Workers[0].Model, now.Workers[0].Effort = "far", "max"
	now.Limits.Money = 7
	b.script("api", done("notes() is there."))
	b.script(leadName, joins("true"))
	team, err := GoOn(t.Context(), b.opts, now)
	if err != nil {
		t.Fatal(err)
	}
	defer team.Close()
	if !team.Board().NewCard {
		t.Error("the page does not hear that the run goes on with the new card")
	}
	*seen = nil
	b.goOn(team)
	b.status(team, map[string]Status{"api-1": Joined})
	if !slices.Contains(*seen, "other low") || !slices.Contains(*seen, "far max") || slices.Contains(*seen, "test ") {
		t.Errorf("the models were made for %q", *seen)
	}
	if got := b.user.kinds(); got != "lead:host_command lead:keep_files" {
		t.Errorf("the user was asked %s", got)
	}
	if st := team.Snapshot(); st.Card.Limits.Money != 7 || len(st.Card.Workers) != 2 {
		t.Errorf("the run has the card %+v", st.Card)
	}
	if text := b.model.calls(leadName); !strings.Contains(text[len(text)-1].said(), "The user changed the team card") {
		t.Error("the lead was not told")
	}
	if readFile(t, b.project, "app/api.py") != apiPy {
		t.Error("the work from before is not in the project")
	}
}

func (a asked) said() string {
	var b strings.Builder
	for _, m := range a.Messages {
		b.WriteString(m.Content + "\n")
	}
	return b.String()
}

// The old card can name a model that the settings do not have any more.
func TestGoesOnWithoutTheOldModel(t *testing.T) {
	at := make(chan struct{})
	b := newBench(t, sample, map[string][]step{
		leadName: {agree("", nil), give(order{"id": "api-1", "worker": "api", "goal": "Look."}), joins("true")},
		"api":    {hang(at)},
	})
	old := card("api")
	old.Workers[0].Model = "gone"
	made := b.opts.Model
	modelsOf(&b.opts, "")
	b.cut(old, at)
	b.opts.Model = made
	modelsOf(&b.opts, "gone")
	if _, err := Reopen(t.Context(), b.opts); err == nil {
		t.Fatal("the model must be gone for this test")
	}
	team, err := GoOn(t.Context(), b.opts, card("api"))
	if err != nil {
		t.Fatal(err)
	}
	team.Close()
}

// What a worker made that is not in the team any more can still be joined, and the lead
// hears what does not fit.
func TestWorkerLeftTheCard(t *testing.T) {
	at := make(chan struct{})
	b := newBench(t, sample, map[string][]step{
		leadName: {agree("", nil), give(order{"id": "api-1", "worker": "api", "goal": "Make app/api.py."}, order{"id": "api-2", "worker": "api", "goal": "More."}, order{"id": "page-1", "worker": "page", "goal": "Make the page.", "needs": []string{"api-1"}}), joins("true")},
		"api":    {write("app/api.py", apiPy), hang(at)},
		"page":   {write("app/page.py", pagePy), done("The page is there.")},
	})
	b.cut(card("api", "page"), at)
	b.script(leadName, joins("true"))
	team, err := GoOn(t.Context(), b.opts, card("page"))
	if err != nil {
		t.Fatal(err)
	}
	defer team.Close()
	b.status(team, map[string]Status{"api-1": Done, "api-2": Stopped, "page-1": Waiting})
	b.goOn(team)
	b.status(team, map[string]Status{"api-1": Joined, "page-1": Joined})
	if readFile(t, b.project, "app/api.py") != apiPy || readFile(t, b.project, "app/page.py") != pagePy {
		t.Error("work was lost")
	}
	text := b.model.calls(leadName)
	if said := text[len(text)-1].said(); !strings.Contains(said, "api is not in the team any more") || !strings.Contains(said, "api-1 is not finished") {
		t.Errorf("the lead was not told what does not fit: %s", said)
	}
}

// A worker that saw the project and reads the web from now on begins a new talk: a page
// could make it send away what it knows.
func TestNewWebWorkerForgets(t *testing.T) {
	at := make(chan struct{})
	b := newBench(t, sample, map[string][]step{
		leadName: {agree("", nil), give(order{"id": "api-1", "worker": "api", "goal": "Read app/names.py."}), joins("true")},
		"api":    {do("read_file", obj{"path": "app/names.py"}), hang(at)},
	})
	c := card("api")
	c.Workers[0].May = MayRead
	b.cut(c, at)
	now := card("api")
	now.Workers[0].May = MayWeb
	b.script(leadName, give(order{"id": "web-1", "worker": "api", "goal": "Find a name."}), do("team_wait", obj{}), done("Done."))
	b.script("api", done("Nothing found."))
	team, err := GoOn(t.Context(), b.opts, now)
	if err != nil {
		t.Fatal(err)
	}
	defer team.Close()
	before := len(b.model.calls("api"))
	b.goOn(team)
	calls := b.model.calls("api")[before:]
	if len(calls) == 0 {
		t.Fatal("the web worker did not work")
	}
	for _, a := range calls {
		if strings.Contains(a.said(), "TITLE = ") || slices.ContainsFunc(a.Messages, func(m llm.Message) bool { return m.Role == llm.RoleTool && strings.Contains(m.Content, "TITLE") }) {
			t.Fatal("a worker that reads the web still knows the project")
		}
		if !strings.Contains(a.said(), "which returns a list of texts") {
			t.Fatal("the worker forgot the agreement and did not get it again")
		}
	}
	if len(readTalk(b.opts.Dir, "api")) < 4 {
		t.Error("the talk from before is gone for the user too")
	}
}

// What the lead changed stays when the user did not touch it.
func TestMergeCards(t *testing.T) {
	file := card("api", "page", "docs")
	run := card("api", "page", "extra")
	run.Workers[0].Effort, run.Limits.Tries = "max", 2
	now := card("api", "page", "docs", "new")
	now.Workers[1].Model = "other"
	got := mergeCards(file, run, now)
	var names []string
	for _, w := range got.Workers {
		names = append(names, w.Name)
	}
	if strings.Join(names, " ") != "api page new extra" || got.Workers[0].Effort != "max" || got.Workers[1].Model != "other" || got.Limits.Tries != 2 {
		t.Errorf("merged to %+v", got)
	}
}

// A conflict of a worker that left goes to the lead, who has both versions then.
func TestConflictOfWhoLeft(t *testing.T) {
	at := make(chan struct{})
	b := newBench(t, sample, map[string][]step{
		leadName: {agree("", nil), give(order{"id": "api-1", "worker": "api", "goal": "Change the title."}), joins("true")},
		"api":    {write("app/names.py", "TITLE = 'Api'\n"), hang(at)},
	})
	b.cut(card("api", "page"), at)
	b.script(leadName, write("app/names.py", "TITLE = 'Lead'\n"), do("team_join", obj{"task": "api-1"}), write("app/names.py", "TITLE = 'Both'\n"), done("Solved."))
	team, err := GoOn(t.Context(), b.opts, card("page"))
	if err != nil {
		t.Fatal(err)
	}
	defer team.Close()
	b.goOn(team)
	b.status(team, map[string]Status{"api-1": Joined})
	if got := readFile(t, b.project, "app/names.py"); got != "TITLE = 'Both'\n" {
		t.Errorf("the file is %q", got)
	}
	if all := strings.Join(b.model.results(leadName), "\n"); !strings.Contains(all, "have both versions now") {
		t.Errorf("the lead was not told: %s", all)
	}
}
