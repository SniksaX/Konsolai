package team

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/SniksaX/Konsolai/internal/redact"
	"github.com/SniksaX/Konsolai/internal/sandbox"
)

// Join takes the files of one finished task into the joined ones: it merges them,
// runs the check in a fresh copy, and only then moves the line of what is joined. A
// conflict or a red check goes back to the worker with the reason. The text is for
// the lead.
func (t *Team) Join(ctx context.Context, id string) (string, error) {
	t.joining.Lock()
	defer t.joining.Unlock()
	t.mu.Lock()
	p := t.st.task(id)
	if p == nil {
		t.mu.Unlock()
		return "", fmt.Errorf("there is no task %s", id)
	}
	k, agreed, checked, green, strange := *p, t.st.Agreement, t.st.Checked, t.st.Green, t.st.Strangers[p.Worker]
	w, there := t.st.Card.member(k.Worker)
	// Without its worker nobody can repair it but the lead.
	left := !t.fits(k, w, there)
	t.mu.Unlock()
	if k.Notes {
		return "", fmt.Errorf("%s made notes. There is nothing to join", id)
	}
	if k.Status == Joined {
		return "", fmt.Errorf("%s is joined already. Join another one that is done, or wait with team_wait", id)
	}
	if k.Status != Done {
		return "", fmt.Errorf("%s is %s. Only a task that is done can be joined", id, k.Status)
	}
	if strange {
		t.sawStranger(leadName) // also names of files and the output of the check are its words
	}
	if t.leadKeep != nil {
		// The lead's own changes come first, so they are part of what is merged.
		if _, _, err := t.leadKeep.save(ctx); err != nil {
			return "", err
		}
	}
	head, theirHead := t.repo.head(ctx, joinedLine), t.repo.head(ctx, workerLine(k.Worker))
	var side [3]files
	for i, c := range []string{k.Base, head, theirHead} {
		var err error
		if side[i], err = t.repo.files(ctx, c); err != nil {
			return "", err
		}
	}
	start := t.starts()
	if open, err := t.repo.open(ctx, side[1], start, slices.Collect(maps.Keys(side[1]))); err != nil {
		return "", err
	} else if len(open) > 0 {
		return "", fmt.Errorf("%s in your copy has an open conflict. Solve it first", open[0])
	}
	if agreed.Check != "" && !checked {
		// What was red before the team began is nobody's fault.
		ok, _, err := t.checked(ctx, "", side[1], agreed.Check)
		if err != nil {
			return "", err
		}
		green = ok
		if err := t.change(func(s *State) { s.Checked, s.Green = true, ok }); err != nil {
			return "", err
		}
	}
	m, err := t.repo.merge(ctx, side[0], side[1], side[2], start, k.Worker)
	if err != nil {
		return "", err
	}
	parents := slices.DeleteFunc([]string{head, theirHead}, func(c string) bool { return c == "" })
	if m.both() && !left {
		var why, what []string
		if len(m.conflicts) > 0 {
			why = append(why, "somebody else changed the same lines, and that is joined already: "+strings.Join(m.conflicts, ", "))
			what = append(what, "Your new copy has both versions in "+strings.Join(m.conflicts, ", ")+", between the marks <<<<<<< joined and >>>>>>> "+k.Worker+
				". The part after ||||||| is how it was before. Make one version that does what both wanted, and remove the marks.")
		}
		if len(m.stays) > 0 {
			why = append(why, "somebody else has another version, and that is joined already: "+strings.Join(m.stays, ", "))
			what = append(what, "These cannot hold both versions, so your new copy has the joined one: "+m.names()+". Take over what is needed, and remove each file with the other version, or give it a name of its own.")
		}
		said := strings.Join(why, "; ")
		return t.back(ctx, k, m, parents, head, said, "The lead could not join your work: "+said+"\n"+strings.Join(what, "\n")+"\nThen finish.")
	}
	// Merged text is new: commit it with the check still open.
	line := "try/" + k.ID
	if _, err := t.repo.commit(ctx, line, "try "+k.ID, parents, m.files, m.data); err != nil {
		return "", err
	}
	note := ""
	if m.both() {
		if len(m.conflicts) > 0 {
			note = "\nThese files have both versions now, between the marks <<<<<<< and >>>>>>>: " + strings.Join(m.conflicts, ", ") + "."
		}
		if len(m.stays) > 0 {
			note += "\nThese cannot hold both versions, so the one that was joined before stays: " + m.names() + ". Take over what is needed, and remove each file with the other version, or give it a name of its own."
		}
		note += " " + k.Worker + " cannot do it any more, so solve it in your copy and run the check."
	} else if agreed.Check != "" {
		ok, out, err := t.checked(ctx, k.ID, m.files, agreed.Check)
		if err != nil {
			return "", err
		}
		switch {
		case !ok && green && left:
			green = false
			note = "\nThe check " + agreed.Check + " fails with it, and " + k.Worker + " cannot repair it any more. Repair it in your copy, or give it to somebody else. Its output ends with:\n" + fence("check", out)
		case !ok && green:
			why := "it joins without a conflict, but then the check fails: " + agreed.Check
			return t.back(ctx, k, m, parents, head, why, "The lead could not join your work: "+why+"\nThe check ran on your files together with everything that is joined. Your new copy is exactly that. Its output ends with:\n"+out+"\nFind the cause, fix it in your copy, run the check yourself, and finish.")
		case !ok:
			note = "\nThe check " + agreed.Check + " fails, as it did before the team began or since another task. It must pass once all is joined. Its output ends with:\n" + fence("check", out)
		default:
			note = "\nThe check passes: " + agreed.Check
			green = true
		}
	}
	// The copy of the lead comes first. When that fails, nothing is joined, and the task can
	// be joined again. The other way round its files would count as joined and be nowhere.
	if t.lead != nil {
		if strange { // from the first of them on, also when the rest fails
			if err := t.change(func(s *State) { s.StrangeFiles, s.Strangers[leadName] = true, true }); err != nil {
				return "", err
			}
		}
		if err := t.fill(ctx, t.lead, m.files, append([]string{}, m.changed...)); err != nil {
			return "", err
		}
	}
	if _, err := t.repo.commit(ctx, joinedLine, "join "+k.ID+" of "+k.Worker, parents, m.files, nil); err != nil {
		return "", err
	}
	if t.leadKeep != nil {
		t.leadKeep.head = "" // the line moved
	}
	for _, rel := range m.changed {
		if who := agreed.owner(rel); who != "" && who != k.Worker {
			note += fmt.Sprintf("\nNote: %s belongs to %s, and %s changed it.", rel, who, k.Worker)
		}
	}
	err = t.change(func(s *State) {
		o := s.task(id)
		o.Status, o.Why = Joined, ""
		s.Green = green
		if left {
			s.Aside = append(s.Aside, slices.Collect(maps.Values(m.aside))...)
		}
		if strange {
			s.StrangeFiles, s.Strangers[leadName] = true, true
		}
		if !m.both() && (agreed.Check == "" || green) {
			t.pageReady(s, o, m.changed)
		}
	})
	return fmt.Sprintf("%s is joined: %s.%s", id, cmp.Or(strings.Join(m.changed, ", "), "no file changed"), note) + t.compare(), err
}

// back gives a task to its worker again, on a new copy that has what is joined now.
func (t *Team) back(ctx context.Context, k Task, m merged, parents []string, base, why, next string) (string, error) {
	from, err := t.repo.commit(ctx, "back/"+k.ID, k.ID+" comes back", parents, m.files, m.data)
	if err != nil {
		return "", err
	}
	out := ""
	err = t.change(func(s *State) {
		o := s.task(k.ID)
		o.Base, o.From, o.Conflicts, o.Aside, o.Next = base, from, m.conflicts, slices.Sorted(maps.Values(m.aside)), next
		o.Caught++
		out = t.again(o, why)
	})
	return out, err
}

// SendBack gives a finished task back for a reason that the lead found itself.
func (t *Team) SendBack(id, why string) (string, error) {
	out, wrong := "", error(nil)
	err := t.change(func(s *State) {
		k := s.task(id)
		if k == nil || k.Status != Done {
			wrong = fmt.Errorf("only a task that is done and not joined can go back; for %s give a new task", id)
			return
		}
		if m, there := s.Card.member(k.Worker); !t.fits(*k, m, there) {
			wrong = fmt.Errorf("%s cannot do %s any more. Join it and repair it yourself, or give a new task", k.Worker, id)
			return
		}
		k.Next = "The lead gives your work back: " + why
		out = t.again(k, why)
	})
	return out, errors.Join(wrong, err)
}

// again runs with mu held.
func (t *Team) again(k *Task, why string) string {
	k.Tries++
	if limit := t.st.Card.Limits.Tries; k.Tries >= limit {
		t.end(k, Failed, fmt.Sprintf("it came back or failed %d times, the last time: %s", k.Tries, why))
		return fmt.Sprintf("%s is not joined: %s. That was try %d of %d, so the task failed.", k.ID, why, k.Tries, limit)
	}
	k.Status, k.Why = Paused, why
	return fmt.Sprintf("%s is not joined: %s. It went back to %s with the reason. Wait for it.", k.ID, why, k.Worker)
}

// checked waits until there is memory for a check, runs it and notes when it ran. id is
// the task that is joined, or "" for the check before the first one.
func (t *Team) checked(ctx context.Context, id string, fs files, line string) (ok bool, out string, err error) {
	for {
		t.mu.Lock()
		room := t.room()
		t.mu.Unlock()
		if room {
			break
		}
		select {
		case <-ctx.Done():
			return false, "", ctx.Err()
		case <-time.After(roomEvery):
		}
	}
	n := 0
	if err := t.change(func(s *State) {
		n = len(s.Lead)
		s.Lead = append(s.Lead, Span{What: "check", Task: id, From: time.Now()})
	}); err != nil {
		return false, "", err
	}
	ok, out, err = t.check(ctx, fs, line)
	return ok, out, errors.Join(err, t.change(func(s *State) {
		s.Lead[n].To, s.Lead[n].Red = time.Now(), err == nil && !ok
	}))
}

// check runs the project's check on these files in a copy of its own, without
// network. An error says that it did not run or did not end; that is no red check.
func (t *Team) check(ctx context.Context, fs files, line string) (ok bool, out string, err error) {
	packages, done := t.lend()
	defer done()
	layer, err := t.o.Engine.Open(ctx, sandbox.Turn{Project: t.o.Project, Hide: append(slices.Clone(t.o.Hide), t.o.Dir), Throwaway: true, SealGit: true, Downloads: true, Packages: packages})
	if err != nil {
		return false, "", err
	}
	defer layer.Close()
	puts, err := t.puts(ctx, fs, nil)
	if err == nil && len(puts) > 0 {
		err = layer.Fill(ctx, puts)
	}
	if err != nil {
		return false, "", err
	}
	limited, stop := context.WithTimeout(ctx, cmp.Or(t.o.CheckLimit, 10*time.Minute))
	defer stop()
	var b tail
	res, err := layer.Run(limited, sandbox.Command{Line: line, Out: &b})
	switch {
	case ctx.Err() != nil:
		return false, "", ctx.Err()
	case errors.Is(err, context.DeadlineExceeded):
		return false, b.text() + "\n[the check did not end in time]", nil
	case err != nil:
		return false, "", fmt.Errorf("the check could not run: %w", err)
	}
	return res.ExitCode == 0, b.text(), nil
}

// tail keeps the end of an output.
type tail struct{ b []byte }

const tailSize = 4000

func (t *tail) Write(p []byte) (int, error) {
	t.b = append(t.b, p...)
	if len(t.b) > 4*tailSize {
		t.b = append([]byte(nil), t.b[len(t.b)-tailSize:]...)
	}
	return len(p), nil
}

func (t *tail) text() string {
	b := t.b
	if len(b) > tailSize {
		b = b[len(b)-tailSize:]
	}
	return redact.String(strings.TrimSpace(string(bytes.ToValidUTF8(b, nil))))
}

// plainCheck reports one command or a chain with &&, so that its exit code says
// whether it passed.
func plainCheck(line string) bool {
	return !strings.ContainsAny(strings.ReplaceAll(line, "&&", ""), "&|;\n`") && !strings.Contains(line, "$(")
}

// Agree stores a new version of the agreement. Workers that it touches are told:
// those at work with their next step, the others when they start.
func (t *Team) Agree(next Agreement) (string, error) {
	if next.Check = strings.TrimSpace(next.Check); t.o.Project == "" && next.Check != "" {
		return "", errors.New("this team has no folder, so there is nothing to check with a command")
	}
	if !plainCheck(next.Check) {
		return "", errors.New("check must be one plain command or a chain with &&, so that its exit code shows whether it passed")
	}
	if len(next.Sections) == 0 {
		return "", errors.New("write at least one section")
	}
	out, wrong := "", error(nil)
	err := t.change(func(s *State) {
		old := s.Agreement
		for _, w := range slices.Concat(slices.Collect(maps.Values(next.Owners)), slices.Concat(names(next.Sections)...)) {
			if _, ok := s.Card.member(w); !ok {
				wrong = fmt.Errorf("there is no worker %s", w)
				return
			}
		}
		if wrong = t.canOwn(s, next.Owners); wrong != nil {
			return
		}
		next.Version = old.Version + 1
		s.Agreement = next
		if old.Version == 0 {
			s.Lead = append(s.Lead, Span{What: "agreement", From: s.Began, To: time.Now()})
		}
		if next.Check != old.Check {
			s.Checked, s.Green = false, false
		}
		var told, done []string
		for _, w := range s.Card.Workers {
			if old.Version == 0 {
				continue
			}
			if old.text(w.Name) == next.text(w.Name) {
				if s.Seen[w.Name] == old.Version {
					s.Seen[w.Name] = next.Version // nothing new for it
				}
				continue
			}
			told = append(told, w.Name)
			for _, k := range s.Tasks {
				if k.Worker != w.Name {
					continue
				}
				if r := t.live[k.ID]; r != nil {
					r.inbox = append(r.inbox, fmt.Sprintf("The agreement of the team changed. This is version %d. Check your work against it and go on:\n%s", next.Version, next.text(w.Name)))
				}
				if k.Status == Done || k.Status == Joined {
					done = append(done, k.ID)
				}
			}
		}
		out = fmt.Sprintf("The agreement is version %d.", next.Version)
		if len(told) > 0 {
			out += " It changed for " + strings.Join(told, ", ") + ", and they are told."
		}
		if len(done) > 0 {
			out += " These tasks were finished with the old one: " + strings.Join(done, ", ") + ". Send back what does not fit, or give a new task for what is joined."
		}
	})
	return out, errors.Join(wrong, err)
}

func names(list []Section) (out [][]string) {
	for _, s := range list {
		out = append(out, s.For)
	}
	return out
}

// Order is one task as the lead gives it. Instead names a task that ended without
// being joined: what needed that one needs this one from now on.
type Order struct {
	ID      string   `json:"id"`
	Title   string   `json:"title"`
	Worker  string   `json:"worker"`
	Goal    string   `json:"goal"`
	Needs   []string `json:"needs"`
	Instead string   `json:"instead"`
}

// clip cuts a line of text at its end.
func clip(s string, n int) string {
	r := []rune(strings.Join(strings.Fields(s), " "))
	if len(r) <= n {
		return string(r)
	}
	return string(r[:n-1]) + "…"
}

// maxTasks bounds one run.
const maxTasks = 50

// Give adds tasks, all or none.
func (t *Team) Give(orders []Order) (string, error) {
	said, wrong := "", error(nil)
	err := t.change(func(s *State) { said, wrong = t.give(s, orders) })
	if err := errors.Join(wrong, err); err != nil {
		return "", err
	}
	return "Given.\n" + said + t.table(), nil
}

// give returns what the lead should know of tasks that were there already.
func (t *Team) give(s *State, orders []Order) (string, error) {
	if s.Agreement.Version == 0 {
		return "", errors.New("write the agreement first, with team_agree")
	}
	if len(orders) == 0 || len(s.Tasks)+len(orders) > maxTasks {
		return "", fmt.Errorf("give 1 task or more, and at most %d in one run", maxTasks)
	}
	// Work on copies, so that a refusal changes nothing.
	var tasks []*Task
	for _, k := range s.Tasks {
		c := *k
		c.Needs = slices.Clone(k.Needs)
		tasks = append(tasks, &c)
	}
	find := func(id string) *Task {
		for _, k := range tasks {
			if k.ID == id {
				return k
			}
		}
		return nil
	}
	said, tell := "", []func(){}
	for i, o := range orders {
		m, ok := s.Card.member(o.Worker)
		switch {
		case !simpleName.MatchString(o.ID):
			return "", fmt.Errorf("the id %q must be small letters, digits and -", o.ID)
		case !ok || m.Name == leadName:
			return "", fmt.Errorf("there is no worker %s", o.Worker)
		case strings.TrimSpace(o.Goal) == "":
			return "", fmt.Errorf("%s has no goal", o.ID)
		case slices.ContainsFunc(orders[:i], func(one Order) bool { return one.ID == o.ID }):
			return "", fmt.Errorf("%s is there twice", o.ID)
		}
		if k := find(o.ID); k != nil {
			line, do, err := t.giveAgain(k, o)
			if err != nil {
				return "", err
			}
			said, tell = said+line+"\n", append(tell, do)
			continue
		}
		tasks = append(tasks, &Task{ID: o.ID, Title: clip(redact.String(o.Title), 60), Worker: o.Worker, Goal: o.Goal, Needs: slices.Compact(slices.Sorted(slices.Values(o.Needs))), Status: Waiting, Notes: t.makesNotes(m), Web: m.web(t.o.Reach)})
	}
	for _, o := range orders {
		if o.Instead == "" {
			continue
		}
		old := find(o.Instead)
		if old == nil || !old.Status.ended() {
			return "", fmt.Errorf("instead: %s is no task that ended without being joined", o.Instead)
		}
		for _, k := range tasks {
			if i := slices.Index(k.Needs, o.Instead); i >= 0 && k.Status == Blocked {
				k.Needs[i] = o.ID
				k.Status, k.Why = Waiting, "" // settle looks at the rest again
			}
		}
	}
	for _, k := range tasks {
		for _, n := range k.Needs {
			o := find(n)
			if o == nil {
				return "", fmt.Errorf("%s needs %s, which does not exist", k.ID, n)
			}
			if o.Notes && !t.mayTell(s, k, o) {
				return "", fmt.Errorf("%s reads the web, so %s cannot get the notes of %s: an address could carry them away. Write what it may know into its goal", k.Worker, k.ID, n)
			}
		}
	}
	if c := circle(tasks); c != nil {
		return "", fmt.Errorf("these tasks wait for each other: %s", strings.Join(c, " needs "))
	}
	if err := t.unsaid(s, tasks, orders); err != nil {
		return "", err
	}
	s.Tasks = tasks
	for _, do := range tell {
		do()
	}
	return said, nil
}

// giveAgain takes the words of a task that is given a second time, as with facts that came
// later: nobody begins anew. k is the copy of the task that will count. do runs when all
// orders are good. It runs with mu held.
func (t *Team) giveAgain(k *Task, o Order) (said string, do func(), err error) {
	switch {
	case k.Worker != o.Worker:
		return "", nil, fmt.Errorf("%s is a task of %s already. Give %s one with another id", k.ID, k.Worker, o.Worker)
	case k.Status == Done:
		return "", nil, fmt.Errorf("%s is done already. Join it, or say with team_send_back what is missing", k.ID)
	case k.Status == Joined:
		return "", nil, fmt.Errorf("%s is joined already. Give what is missing as a task with another id", k.ID)
	case k.Status.ended():
		return "", nil, fmt.Errorf("%s is over (%s). Give a task with another id, and %s in instead", k.ID, k.Status, k.ID)
	}
	if o.Title != "" {
		k.Title = clip(redact.String(o.Title), 60)
	}
	if len(o.Needs) > 0 && k.Status == Waiting {
		k.Needs = slices.Compact(slices.Sorted(slices.Values(o.Needs)))
	}
	if k.Goal == o.Goal {
		return k.ID + " was given already, with the same words.", func() {}, nil
	}
	k.Goal = o.Goal
	r := t.live[k.ID]
	switch {
	case r != nil:
		return k.ID + " has the new words now. " + k.Worker + " is at work on it, reads them before its next step and keeps what it has.", func() {
			r.inbox = append(r.inbox, "The lead wrote your task "+k.ID+" new. This counts now. Keep what still fits of your work, change the rest and go on:\n"+o.Goal)
		}, nil
	case k.Status == Paused:
		k.Next = strings.TrimSpace(k.Next + "\nThe lead wrote your task new since. Keep what still fits of your work.")
	}
	return k.ID + " has the new words now.", func() {}, nil
}

// Wait returns when there is news, when nothing runs, or with ctx. It cannot wait
// for something that will never come: a task that sleeps is woken by a join, and only
// the lead can join.
func (t *Team) Wait(ctx context.Context) (string, error) {
	defer t.leadWaits(false)
	if ctx.Err() == nil {
		if err := t.Go(); err != nil { // after a stop nobody works until the lead says so
			return "", err
		}
	}
	for {
		if ctx.Err() != nil {
			return "", ctx.Err() // the news stay for the next turn
		}
		t.mu.Lock()
		news, live, changed, wrote := t.st.News, len(t.live), t.news, len(t.words) > 0
		if len(news) > 0 || live == 0 || wrote {
			t.st.News = nil
			for _, n := range news {
				if k := t.st.task(n.Task); k != nil && t.st.Strangers[k.Worker] {
					t.st.Strangers[leadName] = true // it reads their words now
				}
			}
			var b strings.Builder
			for _, n := range news {
				fmt.Fprintf(&b, "%s: %s\n", n.Task, n.Text)
				if k := t.st.task(n.Task); k != nil && k.Status == Done {
					fmt.Fprintf(&b, "files: %s\n", cmp.Or(strings.Join(k.Files, ", "), "none"))
					if len(k.Left) > 0 {
						fmt.Fprintf(&b, "not shared: %s\n", strings.Join(k.Left, ", "))
					}
					b.WriteString(fence(k.Worker, k.Report) + "\n")
				} else if k != nil && k.Notes && k.Status == Joined {
					b.WriteString(fence(k.Worker, k.Report) + "\n")
				}
			}
			err := writeState(t.o.Dir, t.st)
			t.mu.Unlock()
			if wrote {
				b.WriteString("The user wrote to you. It comes with your next step.\n")
			} else if len(news) == 0 {
				b.WriteString("Nobody is at work, so there is nothing to wait for.\n")
			}
			return b.String() + t.table() + t.compare(), err
		}
		t.mu.Unlock()
		t.leadWaits(true) // the first time it wakes changed too, so nothing is missed
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-changed:
		}
	}
}

// leadWaits shows on the board whether the lead waits for its workers.
func (t *Team) leadWaits(yes bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.waits != yes {
		t.waits = yes
		t.wake()
	}
}

// table is the state of all tasks in a few lines, for the lead. A reason can be in the
// words of the worker, so with that of a web worker the lead has read text of a stranger.
func (t *Team) table() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	var b strings.Builder
	sum := 0.0
	for _, v := range t.st.Spent {
		sum += v
	}
	fmt.Fprintf(&b, "Used %s of %s.\n", dollars(sum), dollars(t.st.Card.Limits.Money))
	for _, k := range t.st.Tasks {
		fmt.Fprintf(&b, "- %s (%s): %s", k.ID, k.Worker, k.Status)
		if k.Status == Waiting && len(k.Needs) > 0 {
			b.WriteString(", needs " + strings.Join(k.Needs, ", "))
		}
		if k.Why != "" {
			b.WriteString(", " + strings.ReplaceAll(short(k.Why, 300), "\n", " "))
			if t.strange(k) && !t.st.Strangers[leadName] {
				t.st.Strangers[leadName] = true
				_ = writeState(t.o.Dir, t.st)
			}
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// Fence marks text that is not Konsolai's own. It cannot close its own fence.
func Fence(from, text string) string { return fence(from, text) }

func fence(from, text string) string {
	text = strings.ReplaceAll(strings.ReplaceAll(text, "<team_report", "&lt;team_report"), "</team_report", "&lt;/team_report")
	return fmt.Sprintf("<team_report from=%q>\n%s\n</team_report>", from, text)
}
