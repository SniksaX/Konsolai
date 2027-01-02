// Package look opens the app of a project in a browser and says what is wrong
// with its page. The app and the browser run in one box of the sandbox, together
// with Inside, which drives the browser. Everything that comes out of the box
// can be the work of the app and is data.
package look

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
)

// Job says what to look at.
type Job struct {
	// Start is the command that starts the app, or "" for a folder of plain
	// pages. Port is where it answers, or 0 when nobody knows.
	Start string `json:"start,omitempty"`
	Port  int    `json:"port,omitempty"`
	// Path is the address of the page in the app.
	Path string `json:"path,omitempty"`
	// Login is the test account of the app to sign in with first, or nil.
	Login *Login `json:"login,omitempty"`
	// Steps are done on the page first, Measure is asked of it then, and Width is the one
	// screen to use. See Acts.
	Steps   []Step `json:"steps,omitempty"`
	Measure string `json:"measure,omitempty"`
	Width   int    `json:"width,omitempty"`
	// Browser is the program in the box.
	Browser string `json:"browser"`
	// Seconds and Memory (in bytes) end the look.
	Seconds int   `json:"seconds"`
	Memory  int64 `json:"memory"`
	// Slow and SlowPage make limits longer, for the tests on a busy computer: Slow
	// how long the browser and the whole look can take, SlowPage how long the app
	// and the page can. 0 is 1.
	Slow     int `json:"slow,omitempty"`
	SlowPage int `json:"slow_page,omitempty"`
}

// Login is a test account of the app. Path is the page with its form, "" for the first one.
type Login struct {
	Path     string `json:"path,omitempty"`
	User     string `json:"user"`
	Password string `json:"password"`
}

// Report is what a look found.
type Report struct {
	// Failed says why nobody could look, or is "". Output is the end of what the
	// app or the browser wrote, then and when the app answered with an error.
	Failed string `json:"failed,omitempty"`
	Output string `json:"output,omitempty"`
	Views  []View `json:"views,omitempty"`
	Cost   Cost   `json:"cost"`
}

// Cost is what the look took: milliseconds, bytes, and the most processes and
// threads at once.
type Cost struct {
	App     int64 `json:"app_ms"`
	Browser int64 `json:"browser_ms"`
	Pages   int64 `json:"pages_ms"`
	All     int64 `json:"all_ms"`

	AppMemory     int64 `json:"app_memory"`
	BrowserMemory int64 `json:"browser_memory"`
	Memory        int64 `json:"memory"`
	Threads       int   `json:"threads"`
}

// View is the page at one width.
type View struct {
	Name    string `json:"name"`
	Width   int    `json:"width"`
	URL     string `json:"url"`
	Title   string `json:"title"`
	Picture []byte `json:"picture,omitempty"`
	// Words is all text of the page at the moment of the picture, also what is not
	// visible, and Before what it had at any time. Both are for Report.Hide.
	// Unread says that they could not be read, or not all of them, and Moved that
	// the page did not hold still, so Words may be of another moment.
	Words  string `json:"words,omitempty"`
	Before string `json:"before,omitempty"`
	Unread bool   `json:"unread,omitempty"`
	Moved  bool   `json:"moved,omitempty"`
	// Loading says that the page did not finish, and Stuck that it did not even
	// answer.
	Loading bool `json:"loading,omitempty"`
	Stuck   bool `json:"stuck,omitempty"`
	Login   bool `json:"login,omitempty"`

	// Measured is what Job.Measure gave.
	Measured string    `json:"measured,omitempty"`
	Findings []Finding `json:"findings,omitempty"`
	// Parts are what one can see in the picture, the outer ones first.
	Parts []Part `json:"parts,omitempty"`
	// Outside are the other computers that the page asked. The box has no
	// network, so nobody knows whether they answer.
	Outside []string `json:"outside,omitempty"`
	More    int      `json:"more,omitempty"`
	Millis  int64    `json:"ms"`
}

// Part is an element that lies at this place of the page, in its own pixels.
type Part struct {
	Element string `json:"element"`
	// Name is its id or its first class, as a selector, and Text what it says.
	Name   string `json:"name,omitempty"`
	Text   string `json:"text,omitempty"`
	X      int    `json:"x"`
	Y      int    `json:"y"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

// Finding is one thing that can be wrong.
type Finding struct {
	Kind string `json:"kind"`
	// Said is the text of the page or of the app.
	Said string `json:"said,omitempty"`
	// Note is Konsolai's own text.
	Note string `json:"note,omitempty"`
}

// screens are the two widths. The picture shows at most tall pixels of the page.
var screens = []screen{
	{"phone", 390, 844, 1688, 2, true},
	{"desktop", 1280, 800, 1600, 1, false},
}

const (
	maxParts    = 600 // of one view
	maxFindings = 12  // of one kind and view
	maxSaid     = 300 // characters
	maxLines    = 30  // for the model
	maxOutput   = 1500
	maxWords    = 2 << 20 // bytes of a view
)

// The kinds, with what they mean.
var kinds = []struct{ kind, says string }{
	{"missing", "There is no page at this address"},
	{"step", "A step did not work"},
	{"empty", "The page is empty"},
	{"error", "Script error"},
	{"console", "Error in the console"},
	{"request", "Failed request"},
	{"waiting", "Request without an answer yet"},
	{"broken", "Picture that does not show"},
	{"away", "Button, link or field outside the screen"},
	{"wide", "Wider than the screen"},
	{"cut", "Text that is cut off"},
	{"viewport", "No viewport for phones"},
	{"dialog", "Dialog that opened by itself"},
	{"left", "The page tried to leave the app"},
	{"popup", "The page opened a window"},
	{"download", "The page started a download"},
	{"signin", "The sign-in with the test account did not work"},
	{"reload", "The page loads itself again and again"},
	{"crash", "The page crashed"},
}

// Text is the report for the model. All that the page said is quoted, on one
// line, without control characters.
func (r Report) Text() string {
	var b strings.Builder
	if r.Failed != "" {
		fmt.Fprintf(&b, "Nobody looked at the page: %s.\n", r.Failed)
		if r.Output != "" {
			fmt.Fprintf(&b, "The end of the output: %s\n", quote(r.Output, maxOutput))
		}
		return b.String()
	}
	for _, v := range r.Views {
		fmt.Fprintf(&b, "%s, %d wide: %s, title %s\n", v.Name, v.Width, quote(v.URL, 200), quote(v.Title, 100))
	}
	wrong, open := r.Lines()
	if len(wrong) == 0 {
		b.WriteString("Nothing wrong was found.\n")
	}
	for _, l := range append(wrong, open...) {
		b.WriteString("- " + l + "\n")
	}
	for _, v := range r.Views {
		if v.Measured != "" {
			fmt.Fprintf(&b, "Measured on %s, %d wide: %s\n", v.Name, v.Width, clean(v.Measured, maxMeasured))
		}
	}
	if r.Output != "" {
		fmt.Fprintf(&b, "The end of the output of the app: %s\n", quote(r.Output, maxOutput))
	}
	return b.String()
}

// Missing says that the app has no page at the address, on any screen.
func (r Report) Missing() bool {
	return len(r.Views) > 0 && !slices.ContainsFunc(r.Views, func(v View) bool {
		return !slices.ContainsFunc(v.Findings, func(f Finding) bool { return f.Kind == "missing" })
	})
}

// Lines are what can be wrong, and what nobody could check.
func (r Report) Lines() (wrong, open []string) {
	type line struct {
		says  string
		views []string
	}
	var bad, rest []*line
	add := func(to *[]*line, view, says string) {
		if i := slices.IndexFunc(*to, func(l *line) bool { return l.says == says }); i < 0 {
			*to = append(*to, &line{says, []string{view}})
		} else if l := (*to)[i]; !slices.Contains(l.views, view) {
			l.views = append(l.views, view)
		}
	}
	for _, v := range r.Views {
		switch {
		case v.Stuck:
			add(&bad, v.Name, "The page does not answer. It may run in an endless loop.")
		case v.Loading:
			add(&bad, v.Name, "The page did not finish loading in time. This is how it looked then.")
		}
		if v.Login {
			add(&rest, v.Name, "The page asks for a password. Nobody looked behind the login.")
		}
		for _, k := range kinds {
			for _, f := range v.Findings {
				if f.Kind != k.kind {
					continue
				}
				says := k.says
				if f.Said != "" {
					says += ": " + quote(f.Said, maxSaid)
				}
				if f.Note != "" {
					says += " (" + clean(f.Note, 150) + ")"
				}
				add(&bad, v.Name, says)
			}
		}
		if v.More > 0 {
			add(&bad, v.Name, fmt.Sprintf("%d more of the same kinds", v.More))
		}
		if len(v.Outside) > 0 {
			add(&rest, v.Name, "Not checked, because the sandbox has no network: "+quote(strings.Join(v.Outside, ", "), maxSaid))
		}
		if len(v.Picture) == 0 && !v.Stuck {
			add(&rest, v.Name, "There is no picture of it.")
		}
	}
	text := func(list []*line) (out []string) {
		for i, l := range list {
			if i == maxLines {
				return append(out, fmt.Sprintf("and %d more", len(list)-i))
			}
			out = append(out, strings.Join(l.views, " and ")+": "+l.says)
		}
		return out
	}
	return text(bad), text(rest)
}

// quote puts a foreign text on one line, in quotes that it cannot close.
func quote(s string, most int) string { return `"` + clean(s, most) + `"` }

func clean(s string, most int) string {
	s = strings.Join(strings.FieldsFunc(strings.ToValidUTF8(s, ""), func(c rune) bool {
		return unicode.IsSpace(c) || unicode.IsControl(c)
	}), " ")
	s = strings.Map(func(c rune) rune {
		switch {
		case c == '"':
			return '\''
		case c == '<':
			return '‹'
		case c == '>':
			return '›'
		case !unicode.IsPrint(c): // also characters that turn the direction of the text
			return -1
		}
		return c
	}, s)
	if r := []rune(s); len(r) > most {
		s = string(r[:most]) + "…"
	}
	return s
}
