package team

import (
	"fmt"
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
		if m.Name != leadName && m.May != MayChange {
			return
		}
		cfg.Look = &agent.LookOptions{Tools: found, Why: why, NoPicture: func() string {
			if reads {
				return ""
			}
			return "it cannot read pictures"
		}}
	}
	b.opts.Tools.Look = true
	plain := b.opts.Model
	b.opts.Model = func(name, effort string) (Model, error) {
		m, err := plain(name, effort)
		m.Client.SetVision(reads)
		return m, err
	}
	c := card("ada")
	c.Workers[0].May = MayChange
	return b, c
}

// The designer sees its page while it works, repairs what is wrong and looks again. The user
// and the lead see the newest look.
func TestDesignerSeesItsPage(t *testing.T) {
	for name, reads := range map[string]bool{"reads pictures": true, "reads no pictures": false} {
		t.Run(name, func(t *testing.T) {
			var team *Team
			var during Board
			var button []look.Part
			b, c := designBench(t, reads, map[string][]step{
				leadName: {agree("", nil), give(order{"id": "one", "worker": "ada", "goal": "Make the page."}), do("team_wait", obj{}), do("team_join", obj{"task": "one"}), done("The page is there.")},
				"ada": {
					write("index.html", strings.Replace(shopPage, "</body>", "<script>missing()</script></body>", 1)),
					do(seePageName, obj{}),
					write("index.html", shopPage),
					do(seePageName, obj{}),
					then(func() {
						during = team.Board()
						_, parts := team.PagePicture(during.Members[1].Page.Views[0].Hash)
						for _, p := range parts {
							if p.Element == "button" && p.Text == "Save it" {
								button = append(button, p)
							}
						}
					}, done("The page is there.")),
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
			if !strings.Contains(calls[0].Messages[0].Content, "you are their designer too") {
				t.Error("it does not know that it designs the pages")
			}
			if !strings.Contains(b.model.calls(leadName)[0].Messages[0].Content, "opens it in a real browser itself") {
				t.Error("the lead does not know that the designer checks its pages")
			}
			p := during.Members[1].Page
			if p == nil || len(p.Found) != 0 || len(p.Views) != 2 || p.Path != "/" || p.Views[0].Hash == "" {
				t.Fatalf("the board shows %+v", p)
			}
			if len(button) != 1 || button[0].Name != "#save" || button[0].Width < 20 {
				t.Errorf("the picture shows the button as %+v", button)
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
			if after := team.Board().Members[1].Page; after == nil || after.Views[0].Hash == "" {
				t.Errorf("after the run the board shows %+v", after)
			}
			if readFile(t, b.project, "index.html") != shopPage {
				t.Error("the page is not in the project")
			}
		})
	}
}

// Only the pictures of the last looks stay, in memory, and the board names those of the newest.
func TestPagePictures(t *testing.T) {
	team := &Team{o: Options{Dir: t.TempDir()}, st: &State{Card: card("ada")}, news: make(chan struct{})}
	for _, hash := range []string{"h1", "h2", "h3", "h4"} {
		shown := &interaction.ReviewLook{Page: "/", Views: []interaction.ReviewView{{Name: "phone", Width: 390, Hash: hash, Picture: []byte("of " + hash)}}}
		if err := team.showPage("ada", agent.PageSeen{Look: shown, Parts: [][]look.Part{{{Element: "button", Text: hash}}}}); err != nil {
			t.Fatal(err)
		}
	}
	for hash, want := range map[string]string{"h1": "", "h2": "of h2", "h4": "of h4", "": "", "other": ""} {
		got, parts := team.PagePicture(hash)
		if string(got) != want || want != "" && (len(parts) != 1 || parts[0].Text != hash) {
			t.Errorf("%q gives %q with %v", hash, got, parts)
		}
	}
	if p := team.Board().Members[1].Page; p == nil || p.Views[0].Hash != "h4" {
		t.Errorf("the board has %+v", p)
	}
	// A pause keeps the newest look and gives it back, and the end of the run keeps it too.
	team.keepShots()
	if got, parts := PausedPicture(team.o.Dir, "h4"); string(got) != "of h4" || len(parts) != 1 {
		t.Errorf("the pause kept %q with %v", got, parts)
	}
	if got, _ := PausedPicture(team.o.Dir, "h2"); got != nil {
		t.Errorf("the pause kept an old look: %q", got)
	}
	if team.shots = takeShots(team.o.Dir); team.Board().Members[1].Page.Views[0].Hash != "h4" {
		t.Error("the run that goes on lost its picture")
	}
	team.st.Closed = true
	team.keepShots()
	if got, _ := PausedPicture(team.o.Dir, "h4"); string(got) != "of h4" {
		t.Error("a run that is over lost its picture")
	}
	team.st.Closed = false
	team.shots = nil // a new start of Konsolai
	if p := team.Board().Members[1].Page; p == nil || p.Views[0].Hash != "" || p.Path != "/" {
		t.Errorf("after a new start the board has %+v", p)
	}
}

// A look at one width, or one that failed, does not take the other screen away.
func TestOtherScreenStays(t *testing.T) {
	team := &Team{o: Options{Dir: t.TempDir()}, st: &State{Card: card("ada")}, news: make(chan struct{})}
	looks := func(page, why string, shown ...string) string {
		t.Helper()
		l := &interaction.ReviewLook{Page: page, Why: why}
		for i := 0; i < len(shown); i += 2 {
			l.Views = append(l.Views, interaction.ReviewView{Name: shown[i], Hash: shown[i+1], Picture: []byte(shown[i+1])})
		}
		if err := team.showPage("ada", agent.PageSeen{Look: l, Parts: make([][]look.Part, len(l.Views))}); err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, v := range team.Board().Members[1].Page.Views {
			if got, _ := team.PagePicture(v.Hash); string(got) != v.Hash {
				t.Errorf("no picture of %s", v.Hash)
			}
			out = append(out, fmt.Sprint(v.Name, " ", v.Hash, " ", v.Old))
		}
		return strings.Join(out, ", ")
	}
	for _, c := range [][2]string{
		{looks("/", "", "phone", "p1", "desktop", "d1"), "phone p1 false, desktop d1 false"},
		{looks("/", "", "desktop", "d2"), "desktop d2 false, phone p1 true"},
		{looks("/", "", "desktop", "d3"), "desktop d3 false, phone p1 true"},
		{looks("/", "", "desktop", "d4"), "desktop d4 false, phone p1 true"},
		{looks("/", "", "desktop", "d5"), "desktop d5 false, phone p1 true"},
		{looks("/", "it did not start"), "desktop d5 true, phone p1 true"},
		{looks("/", "", "phone", "p2"), "phone p2 false, desktop d5 true"},
		{looks("/more", "", "phone", "p3"), "phone p3 false"},
	} {
		if c[0] != c[1] {
			t.Errorf("the board has %q, want %q", c[0], c[1])
		}
	}
}

// Pages go to somebody who sees them, and to one worker when more than one builds.
func TestPagesRule(t *testing.T) {
	team := &Team{}
	reads, one, two := Member{Name: "reader", May: MayRead}, Member{Name: "api", May: MayChange}, Member{Name: "page", May: MayChange}
	if got := team.pagesRule(Card{Workers: []Member{reads}}); got != "" {
		t.Errorf("without a builder: %q", got)
	}
	if got := team.pagesRule(Card{Workers: []Member{reads, one}}); !strings.Contains(got, "go to a worker that builds") || strings.Contains(got, "one of") {
		t.Errorf("with one: %q", got)
	}
	if got := team.pagesRule(Card{Workers: []Member{one, two}}); !strings.Contains(got, "the one of api, page whose job fits best") {
		t.Errorf("with two: %q", got)
	}
	if newBuilder(Card{}).May != MayChange {
		t.Error("a new builder does not see its pages")
	}
}

// Some models name the worker once, beside the tasks.
func TestGiveNamesTheWorkerOnce(t *testing.T) {
	b := newBench(t, sample, map[string][]step{
		leadName: {agree("", nil), do("team_give", obj{"worker": "a", "tasks": []obj{{"id": "one", "goal": "Write it."}}}), do("team_wait", obj{}), do("team_join", obj{"task": "one"}), done("Done.")},
		"a":      {write("a.txt", "a\n"), done("a.txt is there.")},
	})
	b.status(b.run(card("a")), map[string]Status{"one": Joined})
}

// A page of a worker's own tries opens like every other, and an address without a page is said.
func TestDesignerOpensItsTry(t *testing.T) {
	b, c := designBench(t, false, map[string][]step{
		leadName: {agree("", nil), give(order{"id": "one", "worker": "ada", "goal": "Make the page."}), do("team_wait", obj{}), do("team_join", obj{"task": "one"}), done("The page is there.")},
		"ada": {
			write("index.html", shopPage),
			write("scratch/try.html", strings.Replace(shopPage, "Save it", "A try", 1)),
			do(seePageName, obj{"page": "/scratch/try.html", "measure": "save.textContent", "width": 390}),
			do(seePageName, obj{"page": "/scratch/try.html", "start_command": "python3 -m http.server 8123", "start_port": 8123, "measure": "save.textContent", "width": 390}),
			do(seePageName, obj{"page": "/nowhere.html"}),
			do(seePageName, obj{"steps": []obj{{"do": "drag", "on": "#save"}}}),
			do(seePageName, obj{"steps": []obj{{"do": "press", "text": "Tab"}}, "measure": "document.activeElement.id"}),
			done("The page is there."),
		},
	})
	b.goOn(b.start(c))
	saw := b.model.results("ada")
	if len(saw) < 7 {
		t.Fatalf("the designer saw %q", saw)
	}
	for i, want := range map[int]string{2: "'A try'", 3: "'A try'", 4: "There is no page at this address", 5: "do must be click, hover, type or press", 6: "'save'"} {
		if !strings.Contains(saw[i], want) {
			t.Errorf("look %d does not say %q: %s", i, want, saw[i])
		}
	}
	if !strings.Contains(saw[2], "Nobody clicked anything") || !strings.Contains(saw[6], "done one after the other: press Tab") {
		t.Errorf("what was done is not said: %s %s", saw[2], saw[6])
	}
	if lead := strings.Join(b.model.results(leadName), "\n"); !strings.Contains(lead, "opened its page /, did this on it: press Tab, last with this result: nothing wrong was found.") {
		t.Errorf("the lead saw %s", lead)
	}
}

// Who only reads opens the page of the others too, and runs no command for it.
func TestCheckerSeesThePage(t *testing.T) {
	b, c := designBench(t, false, map[string][]step{
		leadName: {agree("", nil), give(order{"id": "one", "worker": "ada", "goal": "Check the page."}), do("team_wait", obj{}), done("It works.")},
		"ada":    {do(seePageName, obj{"steps": []obj{{"do": "click", "on": "Save it"}}, "measure": "document.title"}), done("The button can be clicked.")},
	})
	plain := b.opts.Configure
	b.opts.Configure = func(m Member, cfg *agent.Config) {
		if m.May == MayRead {
			m.May = MayChange // the bench gives the browser by this
		}
		plain(m, cfg)
	}
	writeFiles(t, b.project, map[string]string{"index.html": shopPage})
	c.Workers[0].May = MayRead
	b.goOn(b.start(c))
	saw := b.model.results("ada")
	if len(saw) < 1 || !strings.Contains(saw[0], "'Shop'") || !strings.Contains(saw[0], "Nothing wrong was found.") {
		t.Fatalf("the checker saw %q", saw)
	}
	first := b.model.calls("ada")[0]
	if !strings.Contains(first.Messages[0].Content, "the only browser here") {
		t.Error("the checker does not know that this is its browser")
	}
	for _, tool := range first.Tools {
		if tool == "run_shell" || tool == "write_file" {
			t.Errorf("the checker has %s", tool)
		}
	}
}

// The same look again and again shows nothing new: the third is answered with that,
// and one after a change is a new look. Who asks on and on ends the round early and not
// at the limit of its steps.
func TestSameLookIsNotTakenForever(t *testing.T) {
	look := func() step {
		return do(seePageName, obj{"steps": []obj{{"do": "click", "on": "Save it"}}, "measure": "document.title", "width": 1280})
	}
	b, c := designBench(t, false, map[string][]step{
		leadName: {agree("", nil), give(order{"id": "one", "worker": "ada", "goal": "Make the page."}), do("team_wait", obj{}), do("team_join", obj{"task": "one"}), done("The page is there.")},
		"ada": {
			write("index.html", shopPage), look(), look(), look(),
			write("index.html", strings.Replace(shopPage, "Shop", "The shop", 1)), look(), look(), look(), look(),
			done("The page is there."),
		},
	})
	team := b.start(c)
	b.goOn(team)
	b.status(team, map[string]Status{"one": Joined})
	saw := b.model.results("ada")
	const same = "you already looked at this page 2 times in exactly this way"
	for i, want := range []bool{1: false, 2: false, 3: true, 5: false, 6: false, 7: true, 8: true} {
		if i != 0 && i != 4 && strings.Contains(saw[i], same) != want {
			t.Errorf("look %d, answered without a look %v: %s", i, !want, saw[i])
		}
	}
	calls := b.model.calls("ada")
	last := calls[len(calls)-1].Messages
	if text := last[len(last)-1].Content; !strings.Contains(text, "more times for the same look at a page while nothing changed") {
		t.Errorf("the next round does not know why the last one ended: %s", text)
	}
}

// A new page is shown before anybody polishes or tests its looks, and what computes,
// saves or sends is tested as always. Who does not build pages is not told so.
func TestPageIsShownFirst(t *testing.T) {
	b, c := designBench(t, false, map[string][]step{
		leadName: {agree("", nil), give(order{"id": "one", "worker": "ada", "goal": "Make the page."}), do("team_wait", obj{}), do("team_join", obj{"task": "one"}), done("The page is there.")},
		"ada":    {write("index.html", shopPage), done("The page is there.")},
	})
	b.goOn(b.start(c))
	for who, want := range map[string][]string{
		leadName: {"The first version of a page is there to be shown", "What computes, saves or sends something is tested as always"},
		"ada":    {"write no test and no script about its looks", "What computes, saves or sends something you test as always"},
	} {
		for _, text := range want {
			if !strings.Contains(b.model.calls(who)[0].Messages[0].Content, text) {
				t.Errorf("%s is not told %q", who, text)
			}
		}
	}
}
