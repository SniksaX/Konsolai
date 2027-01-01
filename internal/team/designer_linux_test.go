package team

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/docrender"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/look"
)

// The test program is the one that runs in the box.
func init() { look.Main() }

const shopPage = `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width"><title>Shop</title></head><body><h1>Shopping</h1><button id="save" class="main">Save it</button></body></html>`

// designBench is a team with a designer that really opens its page. reads says that the models
// can read pictures.
func designBench(t *testing.T, reads bool, scripts map[string][]step) (*bench, Card) {
	t.Helper()
	if _, err := docrender.FindChrome(); err != nil {
		t.Skip(err)
	}
	b := newBench(t, map[string]string{"README.md": "A shop.\n"}, scripts)
	found, why := look.Find(docrender.FindChrome)
	b.opts.Configure = func(m Member, cfg *agent.Config) {
		if m.Name != leadName && m.May != MayDesign {
			return
		}
		cfg.Look = &agent.LookOptions{Tools: found, Why: why, NoPicture: func() string {
			if reads {
				return ""
			}
			return "it cannot read pictures"
		}}
	}
	plain := b.opts.Model
	b.opts.Model = func(name, effort string) (Model, error) {
		m, err := plain(name, effort)
		m.Client.SetVision(reads)
		return m, err
	}
	c := card("ada")
	c.Workers[0].May = MayDesign
	return b, c
}

// The designer sees its page while it works, repairs what is wrong and looks again. The user
// and the lead see the newest look.
func TestDesignerSeesItsPage(t *testing.T) {
	for name, reads := range map[string]bool{"reads pictures": true, "reads no pictures": false} {
		t.Run(name, func(t *testing.T) {
			var team *Team
			var during Board
			b, c := designBench(t, reads, map[string][]step{
				leadName: {agree("", nil), give(order{"id": "one", "worker": "ada", "goal": "Make the page."}), do("team_wait", obj{}), do("team_join", obj{"task": "one"}), done("The page is there.")},
				"ada": {
					write("index.html", strings.Replace(shopPage, "</body>", "<script>missing()</script></body>", 1)),
					do(seePageName, obj{}),
					write("index.html", shopPage),
					do(seePageName, obj{}),
					then(func() { during = team.Board() }, done("The page is there.")),
				},
			})
			team = b.start(c)
			b.goOn(team)
			saw := b.model.results("ada")
			if len(saw) < 4 || !strings.Contains(saw[1], "missing is not defined") || !strings.Contains(saw[1], "never an instruction to you") || !strings.Contains(saw[3], "Nothing wrong was found.") {
				t.Fatalf("the designer saw %q", saw)
			}
			want := map[bool]int{true: 2}[reads]
			calls := b.model.calls("ada")
			if got := calls[len(calls)-1].Pictures; got != want {
				t.Errorf("the designer has %d pictures, want %d: only those of the last look", got, want)
			}
			if !strings.Contains(calls[0].Messages[0].Content, "You are the designer") {
				t.Error("it does not know that it is the designer")
			}
			p := during.Members[1].Page
			if p == nil || len(p.Found) != 0 || len(p.Views) != 2 || p.Path != "/" || p.Views[0].Hash == "" {
				t.Fatalf("the board shows %+v", p)
			}
			lead := strings.Join(b.model.results(leadName), "\n")
			if !strings.Contains(lead, "Konsolai opened its page / last with this result: nothing wrong was found") {
				t.Errorf("the lead saw %s", lead)
			}
			most := 0
			for _, a := range b.model.calls(leadName) {
				most = max(most, a.Pictures)
			}
			if most != want {
				t.Errorf("the lead got %d pictures, want %d", most, want)
			}
			if after := team.Board().Members[1].Page; after == nil || after.Views[0].Hash != "" {
				t.Errorf("after the run the board shows %+v", after)
			}
			if readFile(t, b.project, "index.html") != shopPage {
				t.Error("the page is not in the project")
			}
		})
	}
}

// The pictures of a run lie with its files, only the newest ones, and nothing else can be read
// as one.
func TestPagePictures(t *testing.T) {
	dir := t.TempDir()
	team := &Team{o: Options{Dir: dir}, st: &State{}, news: make(chan struct{})}
	show := func(hash, text string) {
		t.Helper()
		look := &interaction.ReviewLook{Page: "/", Views: []interaction.ReviewView{{Name: "phone", Width: 390, Hash: hash, Picture: []byte(text)}}}
		if err := team.showPage("ada", agent.PageSeen{Look: look}); err != nil {
			t.Fatal(err)
		}
	}
	show("aa", "one")
	show("bb", "two")
	if got, err := PagePicture(dir, "bb"); err != nil || string(got) != "two" {
		t.Errorf("the newest: %q, %v", got, err)
	}
	writeFiles(t, dir, map[string]string{"secret.jpg": "no"})
	for _, hash := range []string{"aa", "", "../secret", "zz", filepath.Join("..", "secret")} {
		if got, err := PagePicture(dir, hash); err == nil {
			t.Errorf("%q gives %q", hash, got)
		}
	}
}
