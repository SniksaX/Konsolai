package team

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
)

// GoOn is Reopen with the card of now. What the user changed since the run last took the
// card counts from here on: models, effort, tools, limits and who is in the team. What the
// lead changed and the user did not touch stays.
func GoOn(ctx context.Context, o Options, now Card) (*Team, error) {
	return reopen(ctx, o, &now)
}

// follow puts the card of now into the state. It returns whether something changed.
func (t *Team) follow(ctx context.Context, now Card) error {
	s := t.st
	if reflect.DeepEqual(now, s.File) {
		// The settings can say something else about a server than when the run began.
		if err := s.Card.Check(t.o.known()); err != nil {
			return err
		}
		return t.checkMembers(s.Card)
	}
	next := mergeCards(s.File, s.Card, now)
	if next.Check(t.o.known()) != nil || t.checkMembers(next) != nil {
		// What is left of the changes of the lead does not fit the card of now.
		next = now
		if err := next.Check(t.o.known()); err != nil {
			return err
		}
		if err := t.checkMembers(next); err != nil {
			return err
		}
	}
	told := differs(s.Card, next)
	t.forget(s.Card, next)
	s.leave(next, "")
	s.Card, s.File = next, now
	for _, k := range s.Tasks {
		m, there := next.member(k.Worker)
		if k.Status == Joined || k.Status.ended() || t.fits(*k, m, there) {
			continue
		}
		why := k.Worker + " is not in the team any more"
		if there {
			why = "the new tools of " + k.Worker + " do not fit it"
		}
		if k.Status == Done {
			told = append(told, fmt.Sprintf("%s is finished and can be joined, but %s, so it cannot go back.", k.ID, why))
			continue
		}
		files := false
		if k.Started && !k.Notes {
			var err error
			if files, err = t.leaves(ctx, k); err != nil {
				return err
			}
		}
		if files {
			told = append(told, fmt.Sprintf("%s is not finished, and %s. Its files so far can be joined: %s. Then give the rest to somebody else.", k.ID, why, strings.Join(k.Files, ", ")))
			continue
		}
		t.end(k, Stopped, why)
		told = append(told, fmt.Sprintf("%s is stopped, because %s. Give it to somebody else if it is still needed.", k.ID, why))
	}
	s.NewCard = append(s.NewCard, told...)
	return nil
}

// fits reports whether a member can still do a task that it was given before.
func (t *Team) fits(k Task, m Member, there bool) bool {
	return there && m.web(t.o.Reach) == k.Web && t.makesNotes(m) == k.Notes
}

// leaves makes a task of a worker that cannot go on ready to join, with the files that it
// has so far. It is false when there are none.
func (t *Team) leaves(ctx context.Context, k *Task) (bool, error) {
	t.st.Aside = append(t.st.Aside, k.Aside...)
	k.Conflicts, k.Aside = nil, nil // the lead solves what is open
	if err := t.takeBack(ctx, *k); err != nil {
		return false, err
	}
	head := t.repo.head(ctx, workerLine(k.Worker))
	if err := t.report(ctx, k.ID, head, k.Left, "This work is not finished: the user took the worker away from it."); err != nil {
		return false, err
	}
	if len(k.Files) == 0 {
		return false, nil
	}
	k.Status, k.Why, k.Next = Done, "", ""
	return true, nil
}

// forget begins a new talk for each worker that reads the web from now on and did not
// before. It never sees the project, so it must not know it from earlier either. The user
// still sees the old talk.
func (t *Team) forget(old, next Card) {
	for _, m := range next.Workers {
		if was, there := old.member(m.Name); m.web(t.o.Reach) && !(there && was.web(t.o.Reach)) {
			delete(t.st.Seen, m.Name) // it gets the agreement again
			if n := len(talkLines(t.o.Dir, m.Name)); n > 0 {
				if t.st.Skip == nil {
					t.st.Skip = map[string]int{}
				}
				t.st.Skip[m.Name] = n
			}
		}
	}
}

// mergeCards is the card of now, with what the lead changed in the run where the user changed
// nothing since file.
func mergeCards(file, run, now Card) Card {
	next := now
	next.Limits = keep(file.Limits, run.Limits, now.Limits)
	next.Lead = keep(file.Lead, run.Lead, now.Lead)
	next.Workers = nil
	for _, w := range now.Workers {
		was, known := file.member(w.Name)
		has, there := run.member(w.Name)
		switch {
		case known && there:
			w = keep(was, has, w)
		case known && reflect.DeepEqual(was, w):
			continue // the lead took it out
		}
		next.Workers = append(next.Workers, w)
	}
	for _, w := range run.Workers {
		_, known := file.member(w.Name)
		if _, there := now.member(w.Name); !known && !there {
			next.Workers = append(next.Workers, w) // the lead brought it in
		}
	}
	return next
}

// keep takes each field from run that is the same in was and is.
func keep[T any](was, run, is T) T {
	w, r, out := reflect.ValueOf(was), reflect.ValueOf(run), reflect.ValueOf(&is).Elem()
	for i := range out.NumField() {
		if reflect.DeepEqual(w.Field(i).Interface(), out.Field(i).Interface()) {
			out.Field(i).Set(r.Field(i))
		}
	}
	return is
}

// differs says for the lead what another card means for it.
func differs(old, next Card) []string {
	var out []string
	if old.Goal != next.Goal {
		out = append(out, "The goal of the team is new.")
	}
	if old.Words != next.Words {
		out = append(out, "What the user wrote about the team is new: "+next.Words)
	}
	if old.Limits != next.Limits {
		out = append(out, fmt.Sprintf("The limits are now %s for the run, %d workers and %d tries.", dollars(next.Limits.Money), next.Limits.Workers, next.Limits.Tries))
	}
	for _, w := range old.Workers {
		if _, there := next.member(w.Name); !there {
			out = append(out, w.Name+" is not in the team any more.")
		}
	}
	for _, w := range next.Workers {
		was, there := old.member(w.Name)
		switch {
		case !there:
			out = append(out, w.Name+" is new in the team.")
		case !slices.Equal(was.access(), w.access()):
			out = append(out, w.Name+" has other tools now.")
		case was.Role != w.Role:
			out = append(out, w.Name+" has another job now.")
		}
	}
	if len(out) == 0 {
		out = append(out, "The members and their jobs are the same.")
	}
	return out
}
