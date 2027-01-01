package team

import (
	"fmt"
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
	var asks []string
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
				if key := o.ID + " " + k.ID; !t.asked[key] {
					if t.asked == nil {
						t.asked = map[string]bool{}
					}
					t.asked[key] = true
					asks = append(asks, fmt.Sprintf("%s names %s, which %s makes in %s", o.ID, file, who, k.ID))
				}
			}
		}
	}
	if len(asks) == 0 {
		return nil
	}
	return fmt.Errorf("nothing was given yet: %s. A task that must read or run such a file needs the other task in needs, or its worker starts before the file is there. Add it, or give the same again when the agreement is enough", strings.Join(asks, "; "))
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
