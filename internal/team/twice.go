package team

import (
	"encoding/json"
	"strings"
)

// twice returns a key that stands twice in one object of valid JSON, or "". Go joins the two
// values, but the model that reads its own call again may see only the last one. Then it
// judges the work by an order that nobody got.
func twice(raw string) string {
	type level struct {
		keys map[string]bool // nil in a list
		key  bool            // the next word is a key
	}
	dec := json.NewDecoder(strings.NewReader(raw))
	var open []level
	for {
		word, err := dec.Token()
		if err != nil {
			return ""
		}
		switch word {
		case json.Delim('{'):
			open = append(open, level{keys: map[string]bool{}, key: true})
			continue
		case json.Delim('['):
			open = append(open, level{})
			continue
		case json.Delim('}'), json.Delim(']'):
			open = open[:len(open)-1]
		}
		if len(open) == 0 {
			return ""
		}
		in := &open[len(open)-1]
		if in.keys == nil {
			continue
		}
		if in.key {
			if name, ok := word.(string); ok {
				if in.keys[name] {
					return name
				}
				in.keys[name] = true
			}
		}
		in.key = !in.key
	}
}
