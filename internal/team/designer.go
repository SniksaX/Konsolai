package team

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/look"
	"github.com/SniksaX/Konsolai/internal/redact"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// seePageName is the tool of a builder that opens its page in a browser.
const seePageName = "see_page"

// designRules are for a worker that can make pages.
const designRules = `
When your task has pages that people see, you are their designer too: how they look is your decision, unless the user, the project or the agreement said how. Before the first page decide the style and write it into one file that every page uses: the colours, the sizes of text, the space, the corners, the icons. Then make the pages with it, one after the other. Data that is not there yet you write as a few real looking examples in one place, easy to take out, and you say so in finish.`

// shotRules are about a page that shows a product.
const shotRules = `
A page about a product shows the real product. Look first whether the project has pictures of it, such as in docs or assets, and use them. When its app can start here, open it with see_page and save a picture of its best screen. Never draw an imitation of the app with boxes and text. When there is no real picture, leave the place out and say in finish which one is missing.`

// seeRules are for a worker that can open its page.
const seeRules = ` Write the whole page first, then call see_page and look at the phone and the desktop like a strict customer: what is too narrow, cut off, uneven, hard to read or unfinished. Repair all that you saw in one go, and look again. The user sees the same pictures while you work.`

// firstLookRules keep tests away from a page that the user can still refuse: a new
// design would throw them away. They are about looks only, so a check of what
// computes, saves or sends stays as it is.
const firstLookRules = ` As long as the user has not seen a new page and said that it is good, write no test and no script about its looks, its words or its layout, and do not measure every detail: it must open without an error, its main button must work, and it must look right on the phone and the desktop. Then finish. What computes, saves or sends something you test as always.`

// checkRules are for a worker that only reads and can open the page.
const checkRules = `
When your task is about pages that people see, open them with see_page instead of judging them by their code.`

// onlyBrowser keeps a worker from building a browser of its own, which costs most of its time.
const onlyBrowser = `
see_page is the only browser here. It clicks, types, presses keys and measures: give it steps, and a measure for sizes, contrast, focus or what a click changed. Look for no other browser, install none and write no script that starts one, also when your task names Playwright, Puppeteer or another one: do that check with see_page. What see_page cannot do, you name in finish as not checked.`

// eyesRule tells the lead that its builders check the pages themselves, so that nobody writes
// a tool for that first.
const eyesRule = ` Who makes a page opens it in a real browser itself, on a phone and on a desktop, and repairs what is wrong there. So give no task for a tool, a script or a check of how the pages look. Workers reach only Konsolai's own browser, with the tool see_page: it clicks, types, presses keys, uses any width and measures with JavaScript. Never install a browser, Playwright, Puppeteer or the like for the team, and name none in a goal. Say what must work for the user, not how to measure it, and keep a check as small as the change.`

// showFirstRule tells the lead to show a new page before anybody polishes or tests it.
// It counts only where the builder can open the page.
const showFirstRule = `
The first version of a page is there to be shown. When it opens and its main button works, join it and end with your report: the user looks at it and says what to change. Until then give no task to polish, audit or test its looks, and agree on no check that somebody has to write for them. What the user asked for by name, such as links that must be right, is checked once, in the same task. When the user says that the page is good, the tests for it are the next task. What computes, saves or sends something is tested as always, and so is every change to a page that was there before.`

// pagesRule is for a lead with a worker that can make pages. Two styles in one app look
// like two apps, so one worker has the pages.
func (t *Team) pagesRule(c Card) string {
	var who []string
	for _, w := range c.Workers {
		if w.May == MayChange {
			who = append(who, w.Name)
		}
	}
	if len(who) == 0 {
		return ""
	}
	said := "\nPages that people see go to a worker that builds: it also chooses their style. Give it the pages and their content, and no colours or sizes unless the user asked for them. Give a page early, so the user sees something soon. When the user gave pictures or a link as an example, say in the goal what to take from them; only a worker with the web can read a link, and the designer gets its notes."
	if len(who) > 1 {
		said += " All pages go to one worker, the one of " + strings.Join(who, ", ") + " whose job fits best; the others do not change them."
	}
	return said
}

// Page is how the page of a worker looked the last time that it opened it.
type Page struct {
	At time.Time `json:"at"`
	// Path is the address in the app. Why says why nobody saw it, or is "".
	Path string `json:"path,omitempty"`
	Why  string `json:"why,omitempty"`
	// Did are the steps that were done on it, in words, or "".
	Did string `json:"did,omitempty"`
	// Found is what can be wrong, and Notes is what was not checked.
	Found []string   `json:"found,omitempty"`
	Notes []string   `json:"notes,omitempty"`
	Views []PageView `json:"views,omitempty"`
}

// PageView is the page on one screen. Hash names its picture, see Team.PagePicture.
type PageView struct {
	Name   string `json:"name"`
	Width  int    `json:"width"`
	Hash   string `json:"hash,omitempty"`
	Across int    `json:"picture_width,omitempty"`
	Down   int    `json:"picture_height,omitempty"`
	// Old says that the picture is of a look before the newest, which did not show this screen.
	Old bool `json:"old,omitempty"`
}

// pageTool opens the page of a worker. pics gets its pictures for the next step of the
// model.
func (t *Team) pageTool(m Member, cfg agent.Config, pics func([]llm.Picture)) tools.Tool {
	start := `"start_command":{"type":"string","description":"The one command that starts the app, with what it needs first, such as node seed.js && node server.js. Leave it out for plain HTML files and when package.json has a start script."},"start_port":{"type":"integer","description":"The port where the app answers."},`
	save := `"save":{"type":"string","description":"Keep the picture as this file of the project, such as img/app.jpg, to show a real product on a page. It is the top of the widest screen."},`
	if m.May != MayChange {
		start, save = "", "" // it runs no command of its own and changes no file
	}
	return tool(seePageName, "Open a page of your app in a browser in the sandbox, as it is now, on a phone and on a desktop. steps does on it what a user does, and measure reads from it what you want to know. You get what is wrong with it and, when you can read pictures, how it looks. Nothing that the app writes meanwhile stays.",
		strings.NewReplacer("START", start, "SAVE", save).Replace(`{"type":"object","properties":{"page":{"type":"string","description":"The address in the app, such as /orders. Empty is the first page."},STARTSAVE"steps":{"type":"array","maxItems":12,"description":"What a user does on the page before you see it, in this order.","items":{"type":"object","properties":{"do":{"type":"string","enum":["click","hover","type","press"]},"on":{"type":"string","description":"The element: a CSS selector, or the words on it. press works without it."},"text":{"type":"string","description":"For type the new text of the field, for press the key: Tab, Shift+Tab, Enter, Escape, Space, Backspace, an arrow such as ArrowDown, or one character."}},"required":["do"],"additionalProperties":false}},"measure":{"type":"string","description":"One JavaScript expression or function that runs in the page after the steps. You get what it gives as JSON, for each screen. Ask for all you want to know at once, as an object."},"width":{"type":"integer","description":"One width of the screen from 240 to 1920, in place of the phone and the desktop."},"login":{"type":"object","description":"Only for a page behind a sign-in: the test account that the app makes itself, never a real one.","properties":{"page":{"type":"string","description":"The address of the sign-in form, such as /login."},"user":{"type":"string"},"password":{"type":"string"}},"required":["user","password"],"additionalProperties":false}},"additionalProperties":false}`),
		func(ctx context.Context, a struct {
			Page    string      `json:"page"`
			Start   string      `json:"start_command"`
			Port    int         `json:"start_port"`
			Steps   []look.Step `json:"steps"`
			Measure string      `json:"measure"`
			Width   int         `json:"width"`
			Save    string      `json:"save"`
			Login   *struct {
				Page     string `json:"page"`
				User     string `json:"user"`
				Password string `json:"password"`
			} `json:"login"`
		}) (string, error) {
			var login *look.Login
			if a.Login != nil {
				login = &look.Login{Path: a.Login.Page, User: a.Login.User, Password: a.Login.Password}
			}
			seen, err := cfg.SeePage(ctx, tools.LookAt{Page: a.Page, Start: tools.StartCommand{Command: strings.TrimSpace(a.Start), Port: a.Port}}, login, look.Acts{Steps: a.Steps, Measure: strings.TrimSpace(a.Measure), Width: a.Width})
			if err != nil {
				return "", err
			}
			pics(seen.Pictures)
			if a.Save != "" {
				seen.Text += "\n" + saveShot(ctx, cfg.Box, a.Save, seen)
			}
			return seen.Text, t.showPage(m.Name, seen)
		})
}

// showPage keeps the newest look of a worker, for the user and for the lead.
func (t *Team) showPage(worker string, seen agent.PageSeen) error {
	l := seen.Look
	page := Page{At: time.Now(), Path: l.Page, Why: redact.String(l.Why), Did: redact.String(seen.Did)}
	for _, line := range l.Found {
		page.Found = append(page.Found, redact.String(line))
	}
	for _, line := range l.Notes {
		page.Notes = append(page.Notes, redact.String(line))
	}
	var shots []pageShot
	for i, v := range l.Views {
		page.Views = append(page.Views, PageView{Name: v.Name, Width: v.Width, Hash: v.Hash, Across: v.PictureWidth, Down: v.PictureHeight})
		if v.Hash != "" && i < len(seen.Parts) {
			shots = append(shots, pageShot{v.Hash, v.Picture, seen.Parts[i]})
		}
	}
	return t.change(func(s *State) {
		if s.Pages == nil {
			s.Pages = map[string]*Page{}
		}
		shots = t.otherScreens(s.Pages[worker], &page, worker, shots)
		s.Pages[worker] = &page
		if t.seen == nil {
			t.seen = map[string][]llm.Picture{}
		}
		if t.shots == nil {
			t.shots = map[string][][]pageShot{}
		}
		t.seen[worker] = seen.Pictures
		kept := append(t.shots[worker], shots)
		t.shots[worker] = kept[max(0, len(kept)-keptLooks):]
	})
}

// otherScreens keeps the pictures of the screens that the newest look at the same page did not
// show. A look at one width would else take the phone or the desktop away from the user. It
// runs with mu held.
func (t *Team) otherScreens(before, page *Page, worker string, shots []pageShot) []pageShot {
	looks := t.shots[worker]
	if before == nil || before.Path != page.Path || len(looks) == 0 {
		return shots
	}
	for _, v := range before.Views {
		if slices.ContainsFunc(page.Views, func(now PageView) bool { return now.Name == v.Name && now.Hash != "" }) {
			continue
		}
		last := looks[len(looks)-1]
		if i := slices.IndexFunc(last, func(s pageShot) bool { return s.hash == v.Hash }); i >= 0 {
			page.Views = slices.DeleteFunc(page.Views, func(now PageView) bool { return now.Name == v.Name })
			v.Old = true
			page.Views, shots = append(page.Views, v), append(shots, last[i])
		}
	}
	return shots
}

// pageReady notes a page that was joined while others still work, so that the user is asked
// about it now and not only when the slowest task is over. It runs with mu held.
func (t *Team) pageReady(s *State, k *Task, changed []string) {
	page := s.Pages[k.Worker]
	works := slices.ContainsFunc(s.Tasks, func(o *Task) bool { return o.Status == Working || o.Status == Paused || o.Status == Waiting })
	if !works || page == nil || page.Why != "" || !slices.ContainsFunc(changed, look.IsPage) {
		return
	}
	m, _ := s.Card.member(k.Worker)
	t.readyPage = fmt.Sprintf("%s is ready, the others go on.", cmp.Or(k.Title, "The page of "+m.Shown()))
}

// showReady is agent.Config.ShowNow.
func (t *Team) showReady() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	ready := t.readyPage
	t.readyPage = ""
	return ready
}

// keptPart takes what the user kept of a run that goes on as the version of the project.
// Nobody works: voice paused them, and the next step of the lead lets them go on.
func (t *Team) keptPart(ctx context.Context) error {
	t.Pause()
	if err := t.caughtUp(ctx); err != nil {
		return err
	}
	t.leadKeep.head = ""
	return nil
}

// pageShot is a picture of a page with what it shows.
type pageShot struct {
	hash    string
	picture []byte
	parts   []look.Part
}

// keptLooks is how many looks of a worker stay, so that one that the user has open does not go
// with the next. They are in memory alone and never stored.
const keptLooks = 3

// PagePicture returns a picture of a page in this run, and what it shows.
func (t *Team) PagePicture(hash string) (picture []byte, parts []look.Part) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return pictureIn(t.shots, hash)
}

// sawLast tells the lead with the report of a worker how its page looked last, and puts the
// pictures of it before the lead when its model reads them.
func (t *Team) sawLast(worker string) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	p := t.st.Pages[worker]
	if p == nil {
		return ""
	}
	if pics := t.seen[worker]; len(pics) > 0 && t.leadSees {
		t.forLead = append(t.forLead, agent.PagePictures("the page of "+worker, pics))
	}
	delete(t.seen, worker)
	after := ""
	if p.Did != "" {
		after = ", did this on it: " + p.Did + ","
	}
	said := "\n\nKonsolai opened its page " + p.Path + after + " last with this result: "
	switch {
	case p.Why != "":
		return "\n\nKonsolai could not open its page: " + p.Why + "."
	case len(p.Found) == 0 && p.Did != "":
		return said + "nothing wrong was found."
	case len(p.Found) == 0:
		return said + "nothing wrong was found, and nobody clicked anything."
	}
	return said + "\n- " + strings.Join(p.Found, "\n- ")
}

// picturesForLead are those that came with the reports since its last step.
func (t *Team) picturesForLead() []llm.Message {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := t.forLead
	t.forLead = nil
	return out
}

// showPages puts the pages of the workers on the board. A picture has a name there only
// while it is in memory: not after a new start of Konsolai.
func (t *Team) showPages(b *Board) {
	for i, m := range b.Members {
		p := t.st.Pages[m.Name]
		if p == nil {
			continue
		}
		page := *p
		page.Views = slices.Clone(p.Views)
		looks := t.shots[m.Name]
		for j, v := range page.Views {
			if len(looks) == 0 || !slices.ContainsFunc(looks[len(looks)-1], func(s pageShot) bool { return s.hash == v.Hash }) {
				page.Views[j].Hash = ""
			}
		}
		b.Members[i].Page = &page
	}
}
