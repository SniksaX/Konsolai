package look

import (
	"fmt"
	"strings"
)

// Step is one thing that a user does on a page before it is looked at.
type Step struct {
	// Do is one of the words of doing.
	Do string `json:"do"`
	// On is the element: a CSS selector, or words that it shows.
	On string `json:"on,omitempty"`
	// Text is what is typed, or the key that is pressed.
	Text string `json:"text,omitempty"`
}

const (
	// maxSteps and maxMeasure bound what one look does, and maxMeasured the answer for
	// each screen, in characters.
	maxSteps    = 12
	maxMeasure  = 8000
	maxMeasured = 4000
	// The screens that a look can be told to use.
	minWidth, maxWidth = 240, 1920
	// phoneWidth is the widest screen that is a phone.
	phoneWidth = 600
)

// doing are the steps, with what each of them needs.
var doing = map[string]struct{ on, text bool }{
	"click": {on: true},
	"hover": {on: true},
	"type":  {on: true, text: true},
	"press": {text: true},
}

// Acts says what a look does besides opening the page.
type Acts struct {
	Steps []Step
	// Measure is a JavaScript expression. What it gives comes back as JSON.
	Measure string
	// Width is the one screen to use, or 0 for a phone and a desktop.
	Width int
}

// Check says what is wrong with them, for the model that asked.
func (a Acts) Check() error {
	if a.Width != 0 && (a.Width < minWidth || a.Width > maxWidth) {
		return fmt.Errorf("width must be between %d and %d", minWidth, maxWidth)
	}
	if len(a.Measure) > maxMeasure {
		return fmt.Errorf("measure is longer than %d characters", maxMeasure)
	}
	if len(a.Steps) > maxSteps {
		return fmt.Errorf("one look takes at most %d steps", maxSteps)
	}
	for i, s := range a.Steps {
		needs, known := doing[s.Do]
		switch {
		case !known:
			return fmt.Errorf("step %d: do must be click, hover, type or press", i+1)
		case needs.on && strings.TrimSpace(s.On) == "":
			return fmt.Errorf("step %d: on is missing, the element to %s", i+1, s.Do)
		case s.Do == "press" && !knownKey(s.Text):
			return fmt.Errorf("step %d: text must be a key: %s, or one character", i+1, strings.Join(keyNames(), ", "))
		case len(s.On) > 500 || len(s.Text) > 2000:
			return fmt.Errorf("step %d is too long", i+1)
		}
	}
	return nil
}

// String is a step for people.
func (s Step) String() string {
	switch {
	case s.Do == "press" && s.On != "":
		return "press " + s.Text + " on " + s.On
	case s.Do == "press":
		return "press " + s.Text
	}
	return s.Do + " " + s.On
}

// key is what the browser wants to know about a key. shift says that it is held.
type key struct {
	name, code, text string
	number           int
	shift            bool
}

// keys are the keys that have a name.
var keys = []key{
	{name: "Tab", code: "Tab", number: 9},
	{name: "Shift+Tab", code: "Tab", number: 9, shift: true},
	{name: "Enter", code: "Enter", text: "\r", number: 13},
	{name: "Escape", code: "Escape", number: 27},
	{name: "Space", code: "Space", text: " ", number: 32},
	{name: "Backspace", code: "Backspace", number: 8},
	{name: "ArrowLeft", code: "ArrowLeft", number: 37},
	{name: "ArrowUp", code: "ArrowUp", number: 38},
	{name: "ArrowRight", code: "ArrowRight", number: 39},
	{name: "ArrowDown", code: "ArrowDown", number: 40},
}

func keyNames() (out []string) {
	for _, k := range keys {
		out = append(out, k.name)
	}
	return out
}

func knownKey(name string) bool { _, ok := keyOf(name); return ok }

// keyOf finds a key by its name. One character stands for itself.
func keyOf(name string) (key, bool) {
	for _, k := range keys {
		if k.name == name {
			return k, true
		}
	}
	if r := []rune(name); len(r) == 1 && r[0] > ' ' {
		return key{name: name, text: name}, true
	}
	return key{}, false
}

// screen is one size at which a page is looked at.
type screen struct {
	name                       string
	width, height, tall, scale int
	phone                      bool
}

// screensOf are the sizes of a look.
func screensOf(width int) []screen {
	switch {
	case width == 0:
		return screens
	case width <= phoneWidth:
		s := screens[0]
		s.width = width
		return []screen{s}
	}
	s := screens[1]
	s.width = width
	return []screen{s}
}
