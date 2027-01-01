package team

import (
	"context"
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

// seeRules are for a worker that can open its page.
const seeRules = ` After each page, and after each change that one can see, call see_page and look at the phone and the desktop like a strict customer: what is too narrow, cut off, uneven, hard to read or unfinished, you repair, and you look again. The user sees the same pictures while you work.`

// eyesRule tells the lead that its builders check the pages themselves, so that nobody writes
// a tool for that first.
const eyesRule = ` Who makes a page opens it in a real browser itself, on a phone and on a desktop, and repairs what is wrong there. So give no task for a tool, a script or a check of how the pages look.`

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
	said := "\nPages that people see go to a worker that builds: it also chooses their style. Give it the pages and their content, and no colours or sizes unless the user asked for them. Give a page early, so the user sees something soon."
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
}

// pageTool opens the page of a worker. Its pictures wait in pics for the next step of the
// model.
func (t *Team) pageTool(m Member, cfg agent.Config, pics *[]llm.Picture) tools.Tool {
	return tool(seePageName, "Open a page of your app in a browser in the sandbox, as it is now, on a phone and on a desktop. You get what is wrong with it and, when you can read pictures, how it looks. Nothing that the app writes meanwhile stays.",
		`{"type":"object","properties":{"page":{"type":"string","description":"The address in the app, such as /orders. Empty is the first page."},"start_command":{"type":"string","description":"The one command that starts the app, with what it needs first, such as node seed.js && node server.js. Leave it out for plain HTML files and when package.json has a start script."},"start_port":{"type":"integer","description":"The port where the app answers."},"login":{"type":"object","description":"Only for a page behind a sign-in: the test account that the app makes itself, never a real one.","properties":{"page":{"type":"string","description":"The address of the sign-in form, such as /login."},"user":{"type":"string"},"password":{"type":"string"}},"required":["user","password"],"additionalProperties":false}},"additionalProperties":false}`,
		func(ctx context.Context, a struct {
			Page  string `json:"page"`
			Start string `json:"start_command"`
			Port  int    `json:"start_port"`
			Login *struct {
				Page     string `json:"page"`
				User     string `json:"user"`
				Password string `json:"password"`
			} `json:"login"`
		}) (string, error) {
			var login *look.Login
			if a.Login != nil {
				login = &look.Login{Path: a.Login.Page, User: a.Login.User, Password: a.Login.Password}
			}
			seen, err := cfg.SeePage(ctx, tools.LookAt{Page: a.Page, Start: tools.StartCommand{Command: strings.TrimSpace(a.Start), Port: a.Port}}, login)
			if err != nil {
				return "", err
			}
			*pics = seen.Pictures
			return seen.Text, t.showPage(m.Name, seen)
		})
}

// showPage keeps the newest look of a worker, for the user and for the lead.
func (t *Team) showPage(worker string, seen agent.PageSeen) error {
	l := seen.Look
	page := Page{At: time.Now(), Path: l.Page, Why: redact.String(l.Why)}
	for _, line := range l.Found {
		page.Found = append(page.Found, redact.String(line))
	}
	for _, line := range l.Notes {
		page.Notes = append(page.Notes, redact.String(line))
	}
	var shots []pageShot
	for i, v := range l.Views {
		page.Views = append(page.Views, PageView{v.Name, v.Width, v.Hash, v.PictureWidth, v.PictureHeight})
		if v.Hash != "" && i < len(seen.Parts) {
			shots = append(shots, pageShot{v.Hash, v.Picture, seen.Parts[i]})
		}
	}
	return t.change(func(s *State) {
		if s.Pages == nil {
			s.Pages = map[string]*Page{}
		}
		s.Pages[worker] = &page
		if t.seen == nil {
			t.seen, t.shots = map[string][]llm.Picture{}, map[string][][]pageShot{}
		}
		t.seen[worker] = seen.Pictures
		kept := append(t.shots[worker], shots)
		t.shots[worker] = kept[max(0, len(kept)-keptLooks):]
	})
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
	for _, looks := range t.shots {
		for _, shots := range looks {
			for _, s := range shots {
				if s.hash == hash {
					return s.picture, s.parts
				}
			}
		}
	}
	return nil, nil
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
	said := "\n\nKonsolai opened its page " + p.Path + " last with this result: "
	switch {
	case p.Why != "":
		return "\n\nKonsolai could not open its page: " + p.Why + "."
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
// while it is in memory: not after the run, and not after a new start.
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
			if t.st.Closed || len(looks) == 0 || !slices.ContainsFunc(looks[len(looks)-1], func(s pageShot) bool { return s.hash == v.Hash }) {
				page.Views[j].Hash = ""
			}
		}
		b.Members[i].Page = &page
	}
}
