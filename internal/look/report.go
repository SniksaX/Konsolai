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
	// Browser is the program in the box.
	Browser string `json:"browser"`
	// Seconds and Memory (in bytes) end the look.
	Seconds int   `json:"seconds"`
	Memory  int64 `json:"memory"`
	// Sandbox lets Chromium try its own sandbox. Only for the measurement.
	Sandbox bool `json:"sandbox,omitempty"`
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
	// Loading says that the page did not finish, and Stuck that it did not even
	// answer.
	Loading bool `json:"loading,omitempty"`
	Stuck   bool `json:"stuck,omitempty"`
	Login   bool `json:"login,omitempty"`

	Findings []Finding `json:"findings,omitempty"`
	// Outside are the other computers that the page asked. The box has no
	// network, so nobody knows whether they answer.
	Outside []string `json:"outside,omitempty"`
	More    int      `json:"more,omitempty"`
	Millis  int64    `json:"ms"`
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
var screens = []struct {
	name                       string
	width, height, tall, scale int
	phone                      bool
}{
	{"phone", 390, 844, 1688, 2, true},
	{"desktop", 1280, 800, 1600, 1, false},
}

const (
	maxFindings = 12  // of one kind and view
	maxSaid     = 300 // characters
	maxLines    = 30  // for the model
)

// The kinds, with what they mean.
var kinds = []struct{ kind, says string }{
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
			fmt.Fprintf(&b, "The end of the output: %s\n", quote(r.Output, 1500))
		}
		return b.String()
	}
	type line struct {
		says  string
		views []string
	}
	var lines []*line
	add := func(view, says string) {
		if i := slices.IndexFunc(lines, func(l *line) bool { return l.says == says }); i >= 0 {
			if !slices.Contains(lines[i].views, view) {
				lines[i].views = append(lines[i].views, view)
			}
			return
		}
		lines = append(lines, &line{says, []string{view}})
	}
	for _, v := range r.Views {
		switch {
		case v.Stuck:
			add(v.Name, "The page does not answer. It may run in an endless loop.")
		case v.Loading:
			add(v.Name, "The page did not finish loading in time. This is how it looked then.")
		}
		if v.Login {
			add(v.Name, "The page asks for a password. Nobody looked behind the login.")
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
					says += " (" + f.Note + ")"
				}
				add(v.Name, says)
			}
		}
		if v.More > 0 {
			add(v.Name, fmt.Sprintf("%d more of the same kinds", v.More))
		}
		if len(v.Outside) > 0 {
			add(v.Name, "Not checked, because the sandbox has no network: "+quote(strings.Join(v.Outside, ", "), maxSaid))
		}
	}
	for _, v := range r.Views {
		fmt.Fprintf(&b, "%s, %d wide: %s, title %s\n", v.Name, v.Width, quote(v.URL, 200), quote(v.Title, 100))
	}
	for i, l := range lines {
		if i == maxLines {
			fmt.Fprintf(&b, "- and %d more\n", len(lines)-i)
			break
		}
		fmt.Fprintf(&b, "- %s: %s\n", strings.Join(l.views, " and "), l.says)
	}
	if len(lines) == 0 {
		b.WriteString("Nothing wrong was found.\n")
	}
	if r.Output != "" {
		fmt.Fprintf(&b, "The end of the output of the app: %s\n", quote(r.Output, 1500))
	}
	return b.String()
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
