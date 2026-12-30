// Package facts checks in tests that nothing the text of a question says is
// missing somewhere else, such as in its Review or on the screen.
package facts

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/SniksaX/Konsolai/internal/interaction"
)

// own are Konsolai's own words around the facts. What is left of the text
// without them must be found. The long ones come first.
var own = []string{
	"Not tested since the last edit: ", "The changes of this turn", "Nothing was copied: ",
	"Check, run again on exactly these files, and with the new packages in", "Check, run again on exactly these files:", ", which are not copied:",
	"Check, not rechecked: ", "  result: ",
	"Nobody looked at the page: ", "Looked at the page ", " in a browser, on ", " wide)",
	"Files:", "needs a yes of its own", "not shown (you approved it)", "you approved its diff", "you approved it", "test file", "runs or steers something later",
	"Build output, not kept unless you name its number, because the build makes it again:", "What test commands left, not kept unless you name its number:", "Build output that cannot be kept:", "made by",
	"Only build output or what tests left is there. Keep any of it?",
	"Installed by ", "which you approved", "packages were there before:", "package was there before:", "replaced", "deleted", "programs", "program", "packages", "package", "files", "file", " in ",
	"Other parts of the installed packages, not shown (you approved them):", "Each of them:",
	"Left by another command with network, without the diff:", "Not copied:",
	"To get the new packages, run this in the project after you keep the changes:",
	"Left out:", "tool caches", "tool cache", "Among them:", "Not kept in any case:",
	"Links to other packages in node_modules that are left out:",
	"Commands of this turn, the last result of each:",
	"With network or outside the sandbox, so without these changes or some of them. None of them is a check:",
	"  exit ", "Gets these files as they wait in the sandbox:", "not shown:",
	"Does not see these waiting changes, and cannot overwrite them:",
	"Does not see these files of earlier downloads, and can replace them:",
	"Can run with network:", "Command:", "\n  | ",
	"Keep these changes?", "Stopped:", "Keep the changes so far?", "You stopped it. What about the work so far?", "also changed in your project, so nothing can be copied. Change something, or drop the changes?",
	"No file is left to keep. Change something, or drop the changes?",
	"This command gets the whole network, including localhost. It can send the project's files out.",
	"This command runs outside the sandbox:", "It has your full access to files and network.", "No sandbox on this machine:", "This command runs with your full access to files and network.",
	"⚠ outside plan.", "It runs in ", "Also, this can run package lifecycle scripts.", "Also, ",
	"It also gets this file as it waits in the sandbox:", "as they wait in the sandbox:", "It also gets these", "It gets the installed", "which it can run.", "Code or scripts can run with network from",
}

var (
	word   = regexp.MustCompile(`[\pL\pN_@./+<>-]*[\pL\pN][\pL\pN_@./+<>-]*`)
	hunkly = regexp.MustCompile(`\s+`)
)

// joins are words between two facts.
var joins = []string{"and", "it"}

// Missing returns the words of text that no part of in has.
func Missing(text string, in ...string) (out []string) {
	have := " " + hunkly.ReplaceAllString(strings.Join(in, " "), " ") + " "
	slices.SortStableFunc(own, func(a, b string) int { return len(b) - len(a) })
	for _, phrase := range own {
		text = strings.ReplaceAll(text, phrase, " \x00 ")
	}
	for _, w := range word.FindAllString(text, -1) {
		if w = strings.Trim(w, ".,"); w != "" && !slices.Contains(joins, w) && !strings.Contains(strings.ToLower(have), strings.ToLower(w)) && !slices.Contains(out, w) {
			out = append(out, w)
		}
	}
	return out
}

// Texts are the texts and numbers of a value, as a frontend gets them.
func Texts(v any) (out []string) {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	var tree any
	d := json.NewDecoder(strings.NewReader(string(b)))
	d.UseNumber()
	if err := d.Decode(&tree); err != nil {
		panic(err)
	}
	var walk func(any)
	walk = func(v any) {
		switch v := v.(type) {
		case map[string]any:
			for _, x := range v {
				walk(x)
			}
		case []any:
			for _, x := range v {
				walk(x)
			}
		case bool, nil:
		default:
			out = append(out, fmt.Sprint(v))
		}
	}
	walk(tree)
	return out
}

// Question returns what the text of a question says and its facts do not.
func Question(q interaction.Question) []string {
	var facts []string
	switch {
	case q.Review != nil:
		facts = Texts(q.Review)
		r := q.Review
		// Numbers that the text puts together.
		facts = append(facts, fmt.Sprintf("+%d -%d", r.Added, r.Removed))
		for _, f := range r.Files {
			facts = append(facts, fmt.Sprintf("+%d -%d", f.Added, f.Removed))
		}
		for i, x := range r.Extras {
			facts = append(facts, fmt.Sprint(i+1), "git ignores it", "with network", "no diff can show it", "of them", "more cannot be copied")
			if x.Left > 0 {
				facts = append(facts, fmt.Sprint(x.Left))
			}
		}
		locks := slices.Clone(r.Locks)
		for _, in := range r.Installs {
			locks = append(locks, in.Lock...)
		}
		for _, l := range locks {
			facts = append(facts, fmt.Sprintf("+%d -%d", l.Added, l.Removed))
		}
		if r.Check != nil && r.Check.Millis >= 0 {
			facts = append(facts, "run again")
		}
		if r.Look != nil {
			facts = append(facts, fmt.Sprintf("%.1f", float64(r.Look.Millis)/1000))
		}
		if more := regexp.MustCompile(`and \d+ more( reasons)?`); q.Detail != "" {
			q.Detail = more.ReplaceAllString(q.Detail, "") // the facts have all of them
		}
	case q.Access != nil:
		facts = Texts(q.Access)
		for _, f := range q.Access.Lent {
			facts = append(facts, fmt.Sprintf("+%d -%d", f.Added, f.Removed))
		}
		// The title counts them.
		facts = append(facts, fmt.Sprint(len(q.Access.Lent)))
	default:
		return []string{"no facts"}
	}
	return Missing(q.Title+"\n"+q.Detail, facts...)
}
