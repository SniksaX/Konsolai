package team

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// filePath matches what can be the path of a file in the words of a goal.
var filePath = regexp.MustCompile(`[\w@.-]+(?:/[\w@.-]+)*`)

// unsaid asks the lead about tasks that name a file which another worker has not made yet,
// without a word in needs. Such a worker starts at once and finds no file. The goal can also
// say to leave the file alone, which nobody can read from the words: so it asks once for each
// of them, and the same call goes through the second time. It runs with mu held.
func (t *Team) unsaid(s *State, tasks []*Task, orders []Order) error {
	byID := map[string]*Task{}
	for _, k := range tasks {
		byID[k.ID] = k
	}
	asks, help := t.cannotMake(s, orders), ""
	for _, o := range orders {
		for _, word := range filePath.FindAllString(o.Goal, -1) {
			file := strings.TrimRight(strings.TrimPrefix(word, "./"), ".")
			who := s.Agreement.owner(file)
			if who == "" || who == o.Worker {
				continue
			}
			for _, k := range tasks {
				if k.Worker != who || k.Status == Joined || k.Status.ended() || waitsFor(byID, o.ID, k.ID) || waitsFor(byID, k.ID, o.ID) {
					continue
				}
				if t.askOnce(o.ID + " " + k.ID) {
					help = "A task that must read or run such a file needs the other task in needs, or its worker starts before the file is there. "
					asks = append(asks, fmt.Sprintf("%s names %s, which %s makes in %s", o.ID, file, who, k.ID))
				}
			}
		}
	}
	if len(asks) == 0 {
		return nil
	}
	return fmt.Errorf("nothing was given yet: %s. %sGive the same again when it is right as it is", strings.Join(asks, "; "), help)
}

// canOwn refuses an agreement in which somebody owns files who cannot write any. Such a
// worker would get the task, give it back, and the lead would make it itself.
func (t *Team) canOwn(s *State, owners map[string]string) error {
	if t.o.Project == "" {
		return nil
	}
	for _, p := range slices.Sorted(maps.Keys(owners)) {
		if m, _ := s.Card.member(owners[p]); m.Name != leadName && t.makesNotes(m) {
			return fmt.Errorf("%s cannot own %s: it changes no files and only gives you notes. %s", m.Name, p, t.writers(s))
		}
	}
	return nil
}

// writers says who can take a task that makes files.
func (t *Team) writers(s *State) string {
	var who []string
	for _, m := range s.Card.Workers {
		if !t.makesNotes(m) {
			who = append(who, m.Name)
		}
	}
	if len(who) == 0 {
		return "Nobody in the team changes files but you: let it write the text in its notes, and make the file yourself"
	}
	return "Give the file to " + strings.Join(who, " or ") + ", and name the task that makes the notes in needs"
}

// madeFile is a file that a goal can ask for. Other words with a dot, such as an address, are none.
var madeFile = regexp.MustCompile(`\.(?:html?|css|md|txt|csv|json|ya?ml|svg|sql|py|go|tsx?|jsx?|mjs|sh)$`)

// libraryName is the name of a program that looks like a file, such as Node.js.
var libraryName = regexp.MustCompile(`^[A-Z]\w*\.js$`)

// made reports a file that a task of this run made already.
func made(s *State, file string) bool {
	return slices.ContainsFunc(s.Tasks, func(k *Task) bool { return slices.Contains(k.Files, file) })
}

// cannotMake asks once about a task for a worker that only makes notes when its goal names a
// file that is neither there nor the work of somebody else: then it has to make it.
func (t *Team) cannotMake(s *State, orders []Order) (asks []string) {
	if t.o.Project == "" {
		return nil
	}
	for _, o := range orders {
		m, ok := s.Card.member(o.Worker)
		if !ok || !t.makesNotes(m) {
			continue
		}
		for _, word := range filePath.FindAllString(o.Goal, -1) {
			file := strings.TrimRight(strings.TrimPrefix(word, "./"), ".")
			if !madeFile.MatchString(file) || libraryName.MatchString(file) || s.Agreement.owner(file) != "" || !filepath.IsLocal(file) || made(s, file) {
				continue
			}
			if _, err := os.Lstat(filepath.Join(t.o.Project, file)); err == nil || !t.askOnce(o.ID+" makes "+file) {
				continue
			}
			asks = append(asks, fmt.Sprintf("%s names %s, which is not there, and %s changes no files, it only gives you notes. %s", o.ID, file, m.Name, t.writers(s)))
			break
		}
	}
	return asks
}

// askOnce says yes the first time.
func (t *Team) askOnce(key string) bool {
	if t.asked[key] {
		return false
	}
	if t.asked == nil {
		t.asked = map[string]bool{}
	}
	t.asked[key] = true
	return true
}

// waitsFor reports whether a task starts only after another one is joined.
func waitsFor(tasks map[string]*Task, id, other string) bool {
	seen := map[string]bool{}
	var waits func(string) bool
	waits = func(id string) bool {
		k := tasks[id]
		if k == nil || seen[id] {
			return false
		}
		seen[id] = true
		return slices.ContainsFunc(k.Needs, func(n string) bool { return n == other || waits(n) })
	}
	return waits(id)
}
