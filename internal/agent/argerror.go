package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/sandbox"
)

// argSchema is the part of a tool's schema that names arguments and their types.
type argSchema struct {
	Type       any                  `json:"type"`
	Properties map[string]argSchema `json:"properties"`
	Items      *argSchema           `json:"items"`
}

var reUnknownField = regexp.MustCompile(`unknown field "((?:[^"\\]|\\.)*)"`)

// argumentError says which argument of a call is wrong and which is right. err is
// what the tool said when it read the arguments raw.
func argumentError(spec llm.ToolSpec, raw string, err error) string {
	tool := spec.Function.Name
	var schema argSchema
	if json.Unmarshal(spec.Function.Parameters, &schema) != nil || len(schema.Properties) == 0 {
		return "invalid arguments for " + tool + "; check the tool schema"
	}
	if m := reUnknownField.FindStringSubmatch(err.Error()); m != nil {
		name, at, where := m[1], &schema, tool
		if holder, path := holderOf(&schema, raw, name); holder != nil {
			at = holder
			if path != "" {
				where = fmt.Sprintf("%s: %q", tool, path)
			}
		}
		text := fmt.Sprintf("%s has no argument %s", where, shownArgument(name))
		names := slices.Sorted(maps.Keys(at.Properties))
		if near := nearest(name, names); near != "" {
			return fmt.Sprintf("%s; use %q", text, near)
		}
		return text + "; it takes " + strings.Join(names, ", ")
	}
	var wrong *json.UnmarshalTypeError
	if errors.As(err, &wrong) {
		if wrong.Field == "" {
			return fmt.Sprintf("the arguments of %s must be a JSON object, not %s", tool, withArticle(wrong.Value))
		}
		return fmt.Sprintf("%s: the argument %s must be %s, not %s", tool, shownArgument(wrong.Field), wantedType(&schema, wrong), withArticle(wrong.Value))
	}
	if json.Valid([]byte(raw)) {
		return "invalid arguments for " + tool + "; check the tool schema"
	}
	if endsEarly(raw) && len(raw) > longArguments {
		text := fmt.Sprintf("the call of %s was cut off in the middle, because it is longer than one answer can be. Nothing of it was done, and the same call is cut off again", tool)
		if _, writes := schema.Properties["content"]; writes {
			text += ". Write it in parts: first a file of at most 200 lines, then add the next part with edit_file, or make several smaller files"
		}
		return text
	}
	return fmt.Sprintf("the arguments of %s are not valid JSON: send one complete JSON object with %s", tool, strings.Join(slices.Sorted(maps.Keys(schema.Properties)), ", "))
}

// longArguments is from where on arguments that end too early were cut off at the
// output limit. Shorter ones are a mistake of the model.
const longArguments = 4000

// endsEarly reports JSON that is right so far and has no end.
func endsEarly(raw string) bool {
	var v any
	return errors.Is(json.NewDecoder(strings.NewReader(raw)).Decode(&v), io.ErrUnexpectedEOF)
}

// holderOf finds the object in raw that has the unknown name, and its schema.
// path is where it is, or "" for the arguments themselves.
func holderOf(schema *argSchema, raw, name string) (holder *argSchema, path string) {
	var value any
	if json.Unmarshal([]byte(raw), &value) != nil {
		return nil, ""
	}
	var find func(s *argSchema, v any, at string) (*argSchema, string)
	find = func(s *argSchema, v any, at string) (*argSchema, string) {
		switch v := v.(type) {
		case map[string]any:
			if _, has := v[name]; has && len(s.Properties) > 0 {
				if _, known := s.Properties[name]; !known {
					return s, at
				}
			}
			for _, key := range slices.Sorted(maps.Keys(v)) {
				if sub, ok := s.Properties[key]; ok {
					if h, p := find(&sub, v[key], strings.TrimPrefix(at+"."+key, ".")); h != nil {
						return h, p
					}
				}
			}
		case []any:
			for _, item := range v {
				if s.Items != nil {
					if h, p := find(s.Items, item, at); h != nil {
						return h, p
					}
				}
			}
		}
		return nil, ""
	}
	return find(schema, value, "")
}

// wantedType is the type that the schema names for the field, in words.
func wantedType(s *argSchema, wrong *json.UnmarshalTypeError) string {
	at := s
	for _, part := range strings.Split(wrong.Field, ".") {
		if at.Items != nil {
			at = at.Items
		}
		if sub, ok := at.Properties[part]; ok {
			at = &sub
		}
	}
	if name, ok := at.Type.(string); ok && at != s {
		if name == "array" && wrong.Value != "array" || name != "array" {
			return withArticle(name)
		}
		if name = "values of another type"; at.Items != nil {
			if item, ok := at.Items.Type.(string); ok {
				name = item + "s"
			}
		}
		return "an array of " + name
	}
	return "of type " + wrong.Type.String()
}

func withArticle(word string) string {
	word, _, _ = strings.Cut(word, " ") // "number 1.5"
	if word != "" && strings.ContainsRune("aeiou", rune(word[0])) {
		return "an " + word
	}
	return "a " + word
}

func shownArgument(name string) string {
	const most = 40
	if r := []rune(name); len(r) > most {
		name = string(r[:most]) + "..."
	}
	return `"` + sandbox.VisibleName(name) + `"`
}

// nearest returns the name that was most likely meant, or "".
func nearest(name string, names []string) string {
	plain := func(s string) string {
		return strings.NewReplacer("_", "", "-", "", " ", "").Replace(strings.ToLower(s))
	}
	n := plain(name)
	best, least := "", 3 // more than two letters apart is another word
	for _, other := range names {
		o := plain(other)
		d := distance(n, o)
		if min(len(n), len(o)) >= 3 && (strings.HasPrefix(o, n) || strings.HasPrefix(n, o) || strings.HasSuffix(o, n) || strings.HasSuffix(n, o)) {
			d = min(d, 1)
		}
		if d < least && d*2 < max(len(n), len(o)) {
			best, least = other, d
		}
	}
	return best
}

// distance counts the letters to add, remove or change between a and b.
func distance(a, b string) int {
	row := make([]int, len(b)+1)
	for j := range row {
		row[j] = j
	}
	for i := 1; i <= len(a); i++ {
		diagonal := row[0]
		row[0] = i
		for j := 1; j <= len(b); j++ {
			cost := diagonal
			if a[i-1] != b[j-1] {
				cost++
			}
			diagonal = row[j]
			row[j] = min(cost, row[j]+1, row[j-1]+1)
		}
	}
	return row[len(b)]
}
