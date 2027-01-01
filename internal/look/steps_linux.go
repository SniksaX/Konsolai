package look

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
)

//go:embed find.js
var findScript string

// act does the steps one after the other, as a user would. It stops at the first one that
// does not work: what comes after it would be about another page.
func (v *view) act(steps []Step) {
	for i, s := range steps {
		if why := v.step(s); why != "" {
			if rest := len(steps) - i - 1; rest > 0 {
				why += fmt.Sprintf("; the %d steps after it were not done", rest)
			}
			v.find("step", s.String(), why)
			return
		}
		v.settle()
		v.mu.Lock()
		v.loads = 0 // the user of a page may open more than one
		v.mu.Unlock()
	}
}

func (v *view) step(s Step) (why string) {
	var at struct {
		Result struct {
			Value struct {
				X, Y float64
				Why  string
			}
		}
	}
	if s.On != "" {
		on, _ := json.Marshal(s.On)
		if err := v.ask(&at, fmt.Sprintf("%s(%s, %t)", strings.TrimSpace(findScript), on, s.Do == "type" || s.Do == "press")); err != nil {
			return "the page did not answer"
		}
		if why := at.Result.Value.Why; why != "" {
			return why
		}
	}
	send := func(method string, params map[string]any) {
		if why == "" && v.call(method, params, nil, askTime) != nil {
			why = "the page did not answer"
		}
	}
	mouse := func(kind string, more map[string]any) {
		p := map[string]any{"type": kind, "x": at.Result.Value.X, "y": at.Result.Value.Y}
		for k, x := range more {
			p[k] = x
		}
		send("Input.dispatchMouseEvent", p)
	}
	switch s.Do {
	case "hover":
		mouse("mouseMoved", nil)
	case "click":
		left := map[string]any{"button": "left", "clickCount": 1}
		mouse("mouseMoved", nil)
		mouse("mousePressed", left)
		mouse("mouseReleased", left)
	case "type":
		// What stands in the field goes first.
		v.press(send, key{name: "a", code: "KeyA", number: 65}, 2, "selectAll")
		v.press(send, key{name: "Backspace", code: "Backspace", number: 8}, 0)
		if s.Text != "" {
			send("Input.insertText", map[string]any{"text": s.Text})
		}
	case "press":
		k, _ := keyOf(s.Text)
		v.press(send, k, 0)
	}
	return why
}

// press sends a key down and up. held are the keys that are held with it, as the browser
// counts them, and commands what an editor does with it.
func (v *view) press(send func(string, map[string]any), k key, held int, commands ...string) {
	if k.shift {
		held |= 8
	}
	name := k.name
	switch {
	case k.code == "Space":
		name = " "
	case k.shift:
		name = k.code
	}
	p := map[string]any{"type": "rawKeyDown", "key": name, "code": k.code, "windowsVirtualKeyCode": k.number, "modifiers": held}
	if k.text != "" {
		p["type"], p["text"] = "keyDown", k.text
	}
	if len(commands) > 0 {
		p["commands"] = commands
	}
	send("Input.dispatchKeyEvent", p)
	send("Input.dispatchKeyEvent", map[string]any{"type": "keyUp", "key": name, "code": k.code, "windowsVirtualKeyCode": k.number, "modifiers": held})
}

// measureWith runs an expression of the model in the page, and gives its value as JSON. It
// has what the page has, and the box has no network.
func (v *view) measureWith(expression string) string {
	var got struct {
		Result           struct{ Value json.RawMessage }
		ExceptionDetails *struct {
			Text      string
			Exception struct{ Description string }
		}
	}
	script := "(async () => { const look = (" + strings.TrimSuffix(strings.TrimSpace(expression), ";") + "\n); return JSON.stringify(typeof look === 'function' ? await look() : await look) ?? 'undefined'; })()"
	err := v.call("Runtime.evaluate", map[string]any{"expression": script, "awaitPromise": true, "returnByValue": true, "timeout": askTime.Milliseconds(), "userGesture": true}, &got, 2*askTime)
	switch {
	case err != nil:
		return "it gave no answer in time"
	case got.ExceptionDetails != nil:
		text, _, _ := strings.Cut(got.ExceptionDetails.Exception.Description, "\n")
		if text == "" {
			text = got.ExceptionDetails.Text
		}
		return "it failed: " + text
	}
	var text string
	if json.Unmarshal(got.Result.Value, &text) != nil {
		return "it gave nothing that can be shown"
	}
	// Only the start is shown. What comes after it is there to find secrets at the cut.
	if r := []rune(text); len(r) > 4*maxMeasured {
		text = string(r[:4*maxMeasured])
	}
	return text
}
