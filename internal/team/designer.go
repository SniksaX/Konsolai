package team

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/redact"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// seePageName is the tool of a designer that opens its page in a browser.
const seePageName = "see_page"

// designerRules are for a worker that makes the pages of the team.
const designerRules = `
You are the designer: how the pages look is your decision, unless the user or the project said how. Before the first page decide the style and write it into one file that every page uses: the colours, the sizes of text, the space, the corners, the icons. Then make the pages with it, one after the other. Data that is not there yet you write as a few real looking examples in one place, easy to take out, and you say so in finish.`

// seeRules are for a designer that can open its page.
const seeRules = ` After each page, and after each change that one can see, call see_page and look at the phone and the desktop like a strict customer: what is too narrow, cut off, uneven, hard to read or unfinished, you repair, and you look again. The user sees the same pictures while you work.`

// designRule is for a lead with a designer in the team.
func (t *Team) designRule(c Card) string {
	for _, w := range c.Workers {
		if w.May == MayDesign {
			return fmt.Sprintf("\n%s is the designer: it chooses the style and makes the pages. Give it the pages and their content, and no colours or sizes unless the user asked for them. Workers that write other code do not change its pages. Give it a page early, so the user sees something soon.", w.Name)
		}
	}
	return ""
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

// PageView is the page on one screen. Hash names its picture, which lies with the files of the
// run and goes with them.
type PageView struct {
	Name   string `json:"name"`
	Width  int    `json:"width"`
	Hash   string `json:"hash,omitempty"`
	Across int    `json:"picture_width,omitempty"`
	Down   int    `json:"picture_height,omitempty"`
}

// pageTool opens the page of a designer. Its pictures wait in pics for the next step of the
// model.
func (t *Team) pageTool(m Member, cfg agent.Config, pics *[]llm.Picture) tools.Tool {
	return tool(seePageName, "Open a page of your app in a browser in the sandbox, as it is now, on a phone and on a desktop. You get what is wrong with it and, when you can read pictures, how it looks. Nothing that the app writes meanwhile stays.",
		`{"type":"object","properties":{"page":{"type":"string","description":"The address in the app, such as /orders. Empty is the first page."},"start_command":{"type":"string","description":"The one command that starts the app, with what it needs first, such as node seed.js && node server.js. Leave it out for plain HTML files and when package.json has a start script."},"start_port":{"type":"integer","description":"The port where the app answers."}},"additionalProperties":false}`,
		func(ctx context.Context, a struct {
			Page  string `json:"page"`
			Start string `json:"start_command"`
			Port  int    `json:"start_port"`
		}) (string, error) {
			seen, err := cfg.SeePage(ctx, tools.LookAt{Page: a.Page, Start: tools.StartCommand{Command: strings.TrimSpace(a.Start), Port: a.Port}})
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
	dir := filepath.Join(t.o.Dir, pagesDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	for _, v := range l.Views {
		if v.Hash != "" {
			if err := os.WriteFile(filepath.Join(dir, v.Hash+".jpg"), v.Picture, 0o600); err != nil {
				return err
			}
		}
		page.Views = append(page.Views, PageView{v.Name, v.Width, v.Hash, v.PictureWidth, v.PictureHeight})
	}
	err := t.change(func(s *State) {
		if s.Pages == nil {
			s.Pages = map[string]*Page{}
		}
		s.Pages[worker] = &page
		if t.seen == nil {
			t.seen = map[string][]llm.Picture{}
		}
		t.seen[worker] = seen.Pictures
	})
	t.dropPictures(dir)
	return err
}

const pagesDir = "pages"

// dropPictures takes away the pictures that no page shows any more.
func (t *Team) dropPictures(dir string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	files, _ := os.ReadDir(dir)
	for _, f := range files {
		shown := false
		for _, p := range t.st.Pages {
			shown = shown || slices.ContainsFunc(p.Views, func(v PageView) bool { return v.Hash != "" && v.Hash+".jpg" == f.Name() })
		}
		if !shown {
			_ = os.Remove(filepath.Join(dir, f.Name()))
		}
	}
}

// PagePicture reads a picture of the run in dir.
func PagePicture(dir, hash string) ([]byte, error) {
	if b, err := hex.DecodeString(hash); err != nil || len(b) == 0 || len(hash) > 128 {
		return nil, errors.New("no such picture")
	}
	return os.ReadFile(filepath.Join(dir, pagesDir, hash+".jpg"))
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

// shownPage is the page of a member for the board. After the run its pictures are gone.
func (s *State) shownPage(name string) *Page {
	p := s.Pages[name]
	if p == nil {
		return nil
	}
	page := *p
	page.Views = slices.Clone(p.Views)
	for i := range page.Views {
		if s.Closed {
			page.Views[i].Hash = ""
		}
	}
	return &page
}
