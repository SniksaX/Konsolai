package agent

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/limits"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/sandbox"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// CheckWatcher is the optional port that lets the user skip the last check
// while it runs. WatchCheck returns when the user skipped it or ctx ended.
type CheckWatcher interface {
	WatchCheck(ctx context.Context, command string) (skipped bool)
}

// maxDiffBytes bounds the diffs of build output in one question.
const maxDiffBytes = 256 << 10

// proposal is what one question offers.
type proposal struct {
	p       sandbox.Preview
	offers  []sandbox.Held // chosen so far, by path
	folders []sandbox.Entry
	// extras are Preview.Extras that can be kept, in the order of their numbers in
	// the question. also are those of them that the user wants too: their files are
	// in offers and folders, marked as Extra.
	extras, also []sandbox.Extra
	// shown are those of offers whose diff is in the question.
	shown []sandbox.Held
	// left out by the user, with the reason. noOthers are those of out that are
	// several things in folders of packages, with the reason as their Why.
	out      []sandbox.Refusal
	noOthers []sandbox.Package
	// links are the links to other packages in node_modules that are kept, and
	// noLinks those that are left out because of what they point to.
	links   []string
	noLinks []sandbox.Refusal
	// installs are the plain installs that are kept, and others the other new
	// things in folders of packages, after a yes to them. without are those of
	// them that the user does not want.
	installs []sandbox.Installed
	others   []sandbox.Package
	without  []string
	// later are the paths of offers that still need a yes of their own. After a
	// stop they are only asked about when the user wants to keep the changes.
	later map[string]bool
}

// otherPackages stands for all of Preview.Others where a question is about one
// path.
const otherPackages = "the other packages"

// packages counts the installed packages that are kept.
func (pr proposal) packages() int {
	n := sandbox.Packages{Installs: pr.installs}.CountPackages()
	for _, o := range pr.others {
		if _, real := safety.PackageAt(o.Path + "/x"); real {
			n++
		}
	}
	return n
}

// files are the offers that are not part of an install, of a package or of an
// Extra.
func (pr proposal) files() (out []sandbox.Held) {
	for _, h := range pr.offers {
		if !h.Install && !h.Other && !h.Extra {
			out = append(out, h)
		}
	}
	return out
}

// with adds the extras with these indexes. The user named them, so what cannot
// be copied of them is said too.
func (cfg Config) with(ctx context.Context, pr proposal, chosen []int) (proposal, error) {
	if len(chosen) == 0 {
		return pr, nil
	}
	pr.offers, pr.folders, pr.p.Refused = slices.Clone(pr.offers), slices.Clone(pr.folders), slices.Clone(pr.p.Refused)
	for _, i := range chosen {
		x := pr.extras[i]
		pr.also = append(pr.also, x)
		pr.offers = append(pr.offers, x.Offers...)
		if x.Entry != nil {
			pr.folders = append(pr.folders, *x.Entry)
		}
		pr.p.Refused = append(pr.p.Refused, x.Refused...)
	}
	slices.SortFunc(pr.offers, func(a, b sandbox.Held) int { return strings.Compare(a.Path, b.Path) })
	err := cfg.chooseLinks(ctx, &pr)
	return pr, err
}

// otherLinks counts the links to other packages that no line about the installed
// packages stands for.
func (pr proposal) otherLinks() (n int) {
	said := map[string]bool{}
	for _, h := range pr.offers {
		said[h.Path] = h.Install || h.Other
	}
	for _, rel := range pr.links {
		in := slices.ContainsFunc(pr.folders, func(f sandbox.Entry) bool { return f.Packages && strings.HasPrefix(rel, f.Path+"/") })
		if !in && !said[rel] {
			n++
		}
	}
	return n
}

// sizes count what is kept, for the title and the note. A folder is never one
// file. lines are those of the diffs, or "".
func (pr proposal) sizes(lines string) (parts []string) {
	if n := len(pr.files()); n > 0 {
		parts = append(parts, files(n)+lines)
	}
	folders, inside := 0, 0
	for _, f := range pr.folders {
		if !f.Packages && !f.Extra {
			folders, inside = folders+1, inside+f.Files
		}
	}
	if folders > 0 {
		parts = append(parts, fmt.Sprintf("%s with %s", sandbox.Count(folders, "new folder"), files(inside)))
	}
	for _, x := range pr.also {
		parts = append(parts, x.Name())
	}
	if n := pr.packages(); n > 0 {
		parts = append(parts, sandbox.Count(n, "package"))
	} else if len(pr.others) > 0 || slices.ContainsFunc(pr.installs, func(in sandbox.Installed) bool { return len(in.Folders) > 0 }) {
		parts = append(parts, "changes to the installed packages")
	} else if n := pr.locks(); n > 0 {
		parts = append(parts, sandbox.Count(n, "lock file"))
	}
	return parts
}

// size is sizes as words.
func (pr proposal) size(lines string) string {
	switch parts := pr.sizes(lines); len(parts) {
	case 0:
		return "no file"
	case 1:
		return parts[0]
	default:
		return strings.Join(parts[:len(parts)-1], ", ") + " and " + parts[len(parts)-1]
	}
}

// staged says of each file whether it is in the project after a yes.
func (pr proposal) staged() map[string]bool {
	out := map[string]bool{}
	for _, h := range pr.offers {
		out[h.Path] = !h.Deleted
	}
	return out
}

// locks counts the lock files that are kept without a diff.
func (pr proposal) locks() (n int) {
	staged := pr.staged()
	list := slices.Clone(pr.p.OtherLocks)
	for _, in := range pr.installs {
		list = append(list, in.Locks...)
	}
	for _, l := range list {
		if _, kept := staged[l.Path]; kept {
			n++
		}
	}
	return n
}

// leftOut reports that something of the sandbox does not reach the project.
func (pr proposal) leftOut() bool {
	return len(pr.out)+len(pr.noLinks)+len(pr.p.Refused)+len(pr.p.Stays) > 0
}

// sawMore reports a run with network that saw all that waits, and with it what
// is not kept. It does not run again, so it says nothing about what is left.
func (pr proposal) sawMore(r commandRun) bool {
	return pr.leftOut() && r.run.Place != tools.InSandbox && !r.onOldCode(pr.p.Mark)
}

// review ends a round of a try-first turn: it asks about files that need a yes
// of their own, runs the check again on exactly what is left, and asks once
// about the whole. again says that the model goes on in the same sandbox. live is
// ctx, or the one that took its place after a stop by the user.
func (cfg Config) review(ctx context.Context, c *carry, stop error) (live context.Context, again bool, err error) {
	rec := cfg.Recorder
	if rec == nil {
		rec = NopRecorder{}
	}
	// stopped reports that the user stopped the turn and can still be asked.
	stopped := func(err error, atQuestion bool) bool {
		next, ok := cfg.afterStop(ctx, err, atQuestion)
		if ok {
			ctx, c.byUser = next, true
			cfg.Box.Recover()
			if !errors.Is(stop, ErrAborted) {
				stop = context.Canceled
			}
		}
		return ok
	}
	if (ctx.Err() != nil || errors.Is(stop, context.Canceled) || errors.Is(stop, ErrAborted)) && !stopped(stop, false) {
		return ctx, false, cfg.dropAll(ctx, rec, c, stop)
	}
	failed := func(err error) error {
		if ctx.Err() == nil && !errors.Is(err, ErrAborted) {
			sinkWarnLine(cfg, "the changes could not be shown, so nothing was kept: "+err.Error())
			err = errors.Join(ErrRefused, err)
		}
		return cfg.dropAll(ctx, rec, c, err)
	}
	c.dropLookPictures()
	c.state.afterLook = ""
	reason, goOn := cfg.limitReason(stop)
	c.stoppedBy(stop)
	problem := ""
	for {
		if c.byUser {
			reason, goOn, c.part = "", true, ""
		}
		p, err := cfg.Box.Preview(ctx)
		if c.part != "" && ctx.Err() == nil && (err != nil || len(p.Offers)+len(p.Folders) == 0 || len(p.Conflicts) > 0) {
			cfg.goesOn(ctx, rec, c, partLater)
			return ctx, true, nil
		}
		if err == nil && len(p.Offers)+len(p.Folders)+len(p.Conflicts)+len(p.Extras) == 0 {
			cfg.sayNever(p)
			c.st.Outcome = c.outcome("no changes")
			c.whole = len(p.Refused)+len(p.Stays) == 0
			if left := p.LeftOut(); left != "" {
				cfg.say(left)
			}
			if len(p.Stays) > 0 {
				for _, s := range p.Stays {
					cfg.say(strings.Join(s.Lines(), "\n"))
				}
				cfg.say(toRun(p.Stays, nil))
				_ = rec.Message(ctx, llm.Outcome("nothing was copied. "+sandbox.StayNote(p.Stays, nil)))
			}
			if cfg.Box.Lost() != "" || len(p.Refused)+len(p.Stays) > 0 {
				c.st.LastCheck = nil
			}
			if cfg.Box.Lost() != "" {
				c.st.Outcome = "stopped"
				_ = rec.Message(ctx, llm.Outcome("dropped. The sandbox was lost, and the changes of this turn with it. None of them is in the project."))
				cfg.say("the changes of this turn were lost with the sandbox; your project is as it was")
			}
			return ctx, false, stop
		}
		var pr proposal
		if err == nil {
			again, err = cfg.lookAt(ctx, rec, c, p, stop)
			if again {
				return ctx, true, nil
			}
		}
		if err == nil {
			pr, err = cfg.askSingly(ctx, rec, c, p, c.byUser)
		}
		var check checked
		if err == nil {
			check, err = cfg.checkAgain(ctx, c, pr)
		}
		if err != nil {
			if stopped(err, false) {
				continue
			}
			if c.part != "" && ctx.Err() == nil && !errors.Is(err, ErrAborted) {
				cfg.goesOn(ctx, rec, c, partLater)
				return ctx, true, nil
			}
			return ctx, false, failed(err)
		}
		q := cfg.lastQuestion(c, pr, check, reason, problem, goOn)
		if c.part != "" {
			q = partQuestion(q, c.part)
		}
		_ = rec.Message(ctx, llm.Outcome(fmt.Sprintf("proposed %s. Nothing is in the project yet.", names(pr))))
		answer, err := cfg.askPlain(ctx, q)
		if err == nil && answer.Cancelled {
			err = context.Canceled // Ctrl+C in an editor, which sends no signal
		}
		if err != nil && !errors.Is(err, ErrNobodyToAsk) {
			if stopped(err, true) {
				continue
			}
			if ctx.Err() == nil {
				cfg.hold(c, stop) // Ctrl+C at the question itself
			}
			return ctx, false, cfg.dropAll(ctx, rec, c, err)
		}
		if c.part != "" && (err != nil || !slices.Contains([]interaction.Choice{interaction.ChoiceApprove, interaction.ChoiceChange}, answer.Choice)) {
			note := partWaits
			if err != nil {
				note = partLater
			}
			cfg.goesOn(ctx, rec, c, note)
			return ctx, true, nil
		}
		switch answer.Choice {
		case interaction.ChoiceChange:
			c.looks, c.part = 0, ""
			cfg.goOn(ctx, rec, c, p.Conflicts, answer.Text)
			return ctx, true, nil
		case interaction.ChoiceContinue:
			cfg.goOn(ctx, rec, c, nil, "")
			return ctx, true, nil
		case interaction.ChoiceApprove, interaction.ChoiceKeepSome:
			var also []int
			if answer.Choice == interaction.ChoiceKeepSome {
				also = q.KeptGroups(answer)
			}
			if len(pr.later) > 0 {
				pr, err = cfg.askSingly(ctx, rec, c, p, false)
				if err != nil && !stopped(err, false) {
					return ctx, false, failed(err)
				}
				if err != nil || len(pr.offers)+len(pr.folders)+len(also) == 0 {
					continue
				}
			}
			if pr, err = cfg.with(ctx, pr, also); err != nil {
				if stopped(err, false) {
					continue
				}
				return ctx, false, failed(err)
			}
			problem, err = cfg.keepProposal(ctx, rec, c, pr)
			if err != nil {
				if stopped(err, false) {
					continue
				}
				return ctx, false, cfg.dropAll(ctx, rec, c, err)
			}
			if problem != "" {
				continue // nothing was copied; the user sees why
			}
			cfg.sayNever(pr.p)
			if c.part != "" {
				c.keptPart = true
				if cfg.KeptPart != nil {
					if err := cfg.KeptPart(ctx); err != nil {
						return ctx, false, err
					}
				}
				cfg.goesOn(ctx, rec, c, partKept)
				return ctx, true, nil
			}
			_, c.unbuilt = pr.withBuilt(sandbox.Check{})
			c.whole = len(pr.out)+len(pr.p.Stays)+len(pr.noLinks)+len(p.Refused) == 0
			switch {
			case c.byUser:
				stop = context.Canceled
			case reason != "":
				cfg.closing(ctx, rec, c, stop, reason)
				stop = stoppedKept(reason, stop)
			case stop == nil && len(pr.out) > 0:
				stop = ErrRefused
			}
			return ctx, false, stop
		}
		if len(pr.offers)+len(pr.folders)+len(pr.out)+len(pr.p.Conflicts) == 0 {
			// Only what a build makes again was there, and that is not kept unless
			// the user wants it.
			c.st.Outcome = c.outcome("no changes")
			c.whole = len(pr.p.Refused)+len(pr.p.Stays) == 0
			left := "not kept: " + pr.notKept()
			_ = rec.Message(ctx, llm.Outcome(left+". No file of the project changed in this turn."))
			cfg.say(left)
			return ctx, false, stop
		}
		why, said := "The user did not keep them.", "nothing was kept"
		if errors.Is(err, ErrNobodyToAsk) {
			why = "Nobody could be asked."
		} else if cfg.hold(c, stop) {
			said += "; " + bringBackHint
		}
		c.st.Outcome = c.outcome("dropped")
		_ = rec.Message(ctx, llm.Outcome("dropped. "+why+" "+c.noneOf()))
		cfg.say(said)
		return ctx, false, ErrRefused
	}
}

// afterStop returns the context in which the user is asked about the work that
// waits after a stop. A question that he dismissed or answered with quit is a
// stop too, but not the one about all changes: there it is a no.
func (cfg Config) afterStop(ctx context.Context, err error, atQuestion bool) (context.Context, bool) {
	ended := ctx.Err() != nil
	if cfg.AfterStop == nil || !ended && (atQuestion || !errors.Is(err, context.Canceled) && !errors.Is(err, ErrAborted)) ||
		cfg.Box.Waiting(context.WithoutCancel(ctx)) == 0 {
		return nil, false
	}
	if !ended {
		return ctx, true
	}
	return cfg.AfterStop(atQuestion)
}

const bringBackHint = `send "continue" within an hour to bring it back, any other message ends it`

// hold hands over the work that the user did not keep, where it can come back.
func (cfg Config) hold(c *carry, stop error) bool {
	if c.held = cfg.Hold != nil; c.held {
		cfg.Hold(&Held{c: c, stop: stop})
	}
	return c.held
}

// dropAll ends a stopped turn: nothing is kept, and the history says so.
func (cfg Config) dropAll(ctx context.Context, rec Recorder, c *carry, err error) error {
	if err == nil {
		err = ctx.Err()
	}
	keepOn := context.WithoutCancel(ctx)
	c.st.Outcome = "stopped"
	if n := cfg.Box.Waiting(keepOn); n > 0 {
		said := fmt.Sprintf("the turn was stopped: %s not kept", files(n))
		if c.held {
			said += "; " + bringBackHint
		}
		cfg.say(said)
		_ = rec.Message(keepOn, llm.Outcome("dropped. The turn was stopped. "+c.noneOf()))
	}
	return err
}

// goOn prepares the next round of the same turn.
func (cfg Config) goOn(ctx context.Context, rec Recorder, c *carry, conflicts []string, text string) {
	stopped := ""
	if c.byUser {
		stopped = "The user stopped you and saw the work so far. "
		if cfg.Box.Lost() != "" {
			stopped += "What the command that ran then had changed is gone. "
		}
	}
	cfg.Box.GoOn()
	c.byUser = false
	if l := c.look; l != nil && l.ran && !l.told {
		if wrong, _ := l.report.Lines(); len(wrong) > 0 || l.report.Failed != "" {
			cfg.tellLook(ctx, rec, c, nil, "") // the user saw it, and the model did not yet
		}
	}
	add := func(m, stored llm.Message) {
		c.msgs = append(c.msgs, m)
		_ = rec.Message(ctx, stored)
	}
	note := goOnNote + c.stuckNote()
	c.wentOn = text == ""
	if text != "" {
		note = "The user saw the changes and wants something changed. All changes still wait in the sandbox, and nothing is in the project yet."
	}
	note = stopped + note
	moved := len(conflicts) > 0
	if moved {
		c.st.LastCheck = nil // it saw the other version
		for _, f := range conflicts {
			delete(c.yes, f)
			delete(c.no, f)
		}
		if cfg.BringIn != nil {
			said, rest, err := cfg.BringIn(ctx, conflicts)
			if err != nil {
				sinkWarnLine(cfg, "the versions of the project could not be brought in: "+err.Error())
			}
			note, conflicts = note+said, rest
		}
	}
	if len(conflicts) > 0 {
		// The project's version counts. The model still has its own edit in
		// the conversation.
		if err := cfg.Box.Sync(conflicts...); err != nil {
			sinkWarnLine(cfg, "the sandbox could not take the project's version: "+err.Error())
		}
		var list []string
		for _, f := range conflicts {
			list = append(list, sandbox.ShownName(f))
		}
		note += " These files changed in the project meanwhile, so the sandbox now has the project's version, without your changes: " + strings.Join(list, ", ") + ". Read them again and make your changes again."
	}
	m := llm.Message{Role: llm.RoleSystem, Content: note}
	add(m, m)
	if text != "" {
		c.task += "\n\nThe user saw the result and now asks: " + text
		add(llm.Message{Role: llm.RoleUser, Content: c.task + cfg.Pick}, llm.Message{Role: llm.RoleUser, Content: text})
		c.userIdx = len(c.msgs) - 1
	}
	clear(c.state.seenRead)
	if text != "" || moved || c.stuck != ErrRejected {
		// After a circle nothing changed, so the same command stays refused.
		clear(c.state.shellOK)
	}
}

// resume goes on with held work after a new message of the user, which leads the
// new turn.
func (cfg Config) resume(ctx context.Context, c *carry, task string) {
	rec := cfg.Recorder
	if rec == nil {
		rec = NopRecorder{}
	}
	c.task += "\n\nThe user did not keep the result at first, and now says: " + task
	if len(cfg.Pictures) > 0 {
		c.msgs = append(c.msgs, llm.Message{Role: llm.RoleSystem, Content: PictureRule})
	}
	if cfg.Pick != "" {
		c.msgs = append(c.msgs, llm.Message{Role: llm.RoleSystem, Content: PickRule})
	}
	c.msgs = append(c.msgs, llm.Message{Role: llm.RoleUser, Content: c.task + cfg.Pick, Pictures: cfg.Pictures})
	c.userIdx = len(c.msgs) - 1
	_ = rec.Message(ctx, llm.Message{Role: llm.RoleUser, Content: cmp.Or(strings.TrimSpace(cfg.StoredTask), task) + cfg.Pick, Pictures: cfg.Pictures})
	_ = rec.Message(ctx, llm.Outcome("brought back. The changes that the user did not keep wait in the sandbox again."))
	cfg.goOn(ctx, rec, c, nil, "")
}

// askSingly asks about each file that the last question cannot cover: one with
// something hidden, a program, a git hook, a link that runs code later, and a
// new folder that git ignores. What a plain install brought needs no answer, and
// everything else in folders of installed packages is one of these things. The npm
// lock file of another command with network belongs to it, and alone it needs none.
// All of them come in one question, which names each one. An answer counts until
// that file changes. With later it asks nothing, and marks what still needs an
// answer.
func (cfg Config) askSingly(ctx context.Context, rec Recorder, c *carry, p sandbox.Preview, later bool) (proposal, error) {
	if c.yes == nil {
		c.yes, c.no = map[string]string{}, map[string]string{}
	}
	pr, open := c.arrange(p, false)
	for _, x := range p.Extras {
		if x.Why == "" {
			pr.extras = append(pr.extras, x)
		}
	}
	if len(p.Conflicts) > 0 {
		return pr, nil
	}
	if len(open) == 0 {
		return pr, cfg.chooseLinks(ctx, &pr)
	}
	if later {
		for _, o := range open {
			pr.later[o.path] = true
		}
		return pr, cfg.chooseLinks(ctx, &pr)
	}
	yes, err := cfg.askOwn(ctx, rec, open, pr.otherChanges(open, c.byUser))
	if err != nil && !errors.Is(err, ErrNobodyToAsk) {
		return pr, err
	}
	for i, o := range open {
		delete(c.yes, o.path)
		delete(c.no, o.path)
		if err == nil && yes[i] {
			c.yes[o.path] = o.version
		} else if err == nil {
			c.no[o.path] = o.version
		}
	}
	extras := pr.extras
	pr, _ = c.arrange(p, true)
	pr.extras = extras
	return pr, cfg.chooseLinks(ctx, &pr)
}

// ownYes is one thing that needs a yes of its own.
type ownYes struct {
	path, version string
	// title asks about it alone, and why is the reason. detail is what the
	// question shows: the diff of held, or lines about a folder.
	title, why, detail string
	held               *sandbox.Held
}

func (o ownYes) name() string {
	if o.path == otherPackages {
		return "other parts of the installed packages"
	}
	return sandbox.ShownName(o.path)
}

// otherChanges says where the changes are that the question about open leaves
// out, so that nobody takes a no to it for a no to all the work. agreed says
// that the user already said yes to them.
func (pr proposal) otherChanges(open []ownYes, agreed bool) string {
	asked := map[string]bool{}
	for _, o := range open {
		asked[o.path] = true
	}
	if !slices.ContainsFunc(pr.offers, func(h sandbox.Held) bool { return !h.Other && !asked[h.Path] }) &&
		!slices.ContainsFunc(pr.folders, func(f sandbox.Entry) bool { return !asked[f.Path+"/"] }) {
		return ""
	}
	if agreed {
		return "You already said yes to your other changes."
	}
	return "Your other changes come in the next question."
}

// askOwn asks once about all of list and returns the answer to each. One thing
// alone has the question that it always had. others is what otherChanges says.
func (cfg Config) askOwn(ctx context.Context, rec Recorder, list []ownYes, others string) ([]bool, error) {
	a := cfg.boxAsker(ctx, rec)
	if a.Approve == nil {
		return nil, ErrNobodyToAsk
	}
	yes := make([]bool, len(list))
	if len(list) == 1 {
		ok, err := a.Approve(list[0].title, list[0].detail)
		yes[0] = ok
		return yes, err
	}
	q, groups := ownQuestion(list, others)
	answer, err := cfg.askPlain(ctx, q)
	if err == nil && answer.Cancelled {
		err = context.Canceled
	}
	if err != nil {
		return nil, err
	}
	for _, g := range q.KeptGroups(answer) {
		for _, i := range groups[g] {
			yes[i] = true
		}
	}
	return yes, nil
}

// ownGroups puts the new databases of one top folder together, which a program
// left there with up to three files each. Everything else stands alone. Each
// group has the indexes of its entries in list, and name is "" for one alone.
func ownGroups(list []ownYes) (groups [][]int, names []string, databases []int) {
	var held []sandbox.Held
	for _, o := range list {
		if o.held != nil {
			held = append(held, *o.held)
		}
	}
	of, at := sandbox.Databases(held), map[string]int{}
	for i, o := range list {
		name := of[o.path]
		if top, _, ok := strings.Cut(name, "/"); ok {
			name = top + "/"
		}
		g, ok := at[name]
		if name == "" || !ok {
			g = len(groups)
			groups, names, databases = append(groups, nil), append(names, name), append(databases, 0)
			if name != "" {
				at[name] = g
			}
		}
		groups[g] = append(groups[g], i)
		if name != "" && of[o.path] == o.path {
			databases[g]++
		}
	}
	return groups, names, databases
}

// unseen describes a change without a diff in a few words, such as "new, 0 -> 42
// bytes". ok is false when there is a diff to look at.
func unseen(h sandbox.Held) (words string, ok bool) {
	lines := strings.Split(strings.TrimSuffix(h.Diff, "\n"), "\n")
	last := len(lines) - 1
	for _, prefix := range []string{"(not text: ", "(diff too large: "} {
		if rest, found := strings.CutPrefix(lines[last], prefix); found {
			lines[last] = strings.TrimSuffix(rest, ")")
			return strings.Join(append([]string{changeKind(h.Change)}, lines...), ", "), true
		}
	}
	return "", false
}

// oneKind says in a plain word what all of list are, by their content and not by
// their names, and what such files are for. It is "" when they differ.
func oneKind(list []ownYes) (kind, use string) {
	for i, o := range list {
		if o.held == nil || len(o.held.After) == 0 {
			return "", ""
		}
		of := ""
		switch content := http.DetectContentType(o.held.After); {
		case strings.HasPrefix(content, "font/"), content == "application/vnd.ms-fontobject":
			of = "font"
		case strings.HasPrefix(content, "image/"):
			of = "picture"
		case content == "application/pdf":
			of = "PDF"
		}
		if of == "" || i > 0 && of != kind {
			return "", ""
		}
		kind = of
	}
	switch kind {
	case "font":
		use = "They give a page or an app its letters."
	case "picture":
		use = "They came with the work, for example for a page."
	case "PDF":
		use = "The work made or brought them."
	}
	return kind, use
}

// ownQuestion names everything that needs a yes of its own, each with its reason
// and what there is to see of it. groups has the entries of list behind each
// number.
func ownQuestion(list []ownYes, others string) (q interaction.Question, groups [][]int) {
	groups, names, databases := ownGroups(list)
	var labels []string
	var detail, diffs strings.Builder
	var rows []interaction.ReviewFile
	for g, group := range groups {
		if len(group) > 1 {
			what := "a new database"
			if databases[g] > 1 {
				what = fmt.Sprintf("%d new databases", databases[g])
			}
			name := sandbox.ShownName(names[g])
			labels = append(labels, fmt.Sprintf("%s · %s, %s: data that a program wrote, not code; no diff can show it", name, what, files(len(group))))
			fmt.Fprintf(&detail, "%d. %s\n", g+1, name)
			for _, i := range group {
				fmt.Fprintf(&detail, "   %s  (%d bytes)\n", list[i].name(), len(list[i].held.After))
			}
			continue
		}
		o := list[group[0]]
		label := o.name() + " · " + sandbox.VisibleName(o.why)
		if o.held != nil && o.held.Show == "" {
			if words, ok := unseen(*o.held); ok {
				labels = append(labels, label+" ("+words+")")
				continue
			}
			f := interaction.ReviewFile{Path: sandbox.ShownName(o.path), Kind: changeKind(o.held.Change), RunsLater: o.held.Late, Matters: sandbox.VisibleName(o.why)}
			f.Added, f.Removed = sandbox.DiffCount(o.held.Diff)
			rows = append(rows, f)
			diffs.WriteString(o.held.Headed())
		} else if o.detail != "" {
			fmt.Fprintf(&detail, "%d. %s\n", g+1, o.name())
			for _, l := range strings.Split(strings.TrimSuffix(o.detail, "\n"), "\n") {
				detail.WriteString("   " + l + "\n")
			}
		}
		labels = append(labels, label)
	}
	title := fmt.Sprintf("Which of these %d do you want to keep?", len(groups))
	if len(groups) == 1 {
		title = "Do you want to keep this?"
	} else if kind, use := oneKind(list); kind != "" {
		title = fmt.Sprintf("Which of these %d %ss do you want to keep? %s They are not text, so the changes cannot show what is in them.", len(groups), kind, use)
	}
	q = interaction.KeepFilesQuestion(strings.TrimSpace(title+" "+others), strings.TrimSuffix(detail.String(), "\n"), labels)
	q.Matters, q.Diff = rows, diffs.String()
	return q, groups
}

// arrange sorts what waits by the answers so far. open is what still needs one;
// until then it counts as kept. With nobody it counts as left out, because nobody
// could be asked.
func (c *carry) arrange(p sandbox.Preview, nobody bool) (pr proposal, open []ownYes) {
	pr = proposal{p: p, later: map[string]bool{}}
	if len(p.Conflicts) > 0 {
		pr.offers, pr.installs, pr.others = p.Offers, p.Installs, p.Others
		return pr, nil // nothing can be copied, so there is nothing to ask yet
	}
	ask := func(o ownYes) bool {
		switch {
		case c.yes[o.path] == o.version:
			return true
		case c.no[o.path] == o.version:
			pr.out = append(pr.out, sandbox.Refusal{Path: o.path, Reason: "you did not approve it"})
			return false
		case nobody:
			pr.out = append(pr.out, sandbox.Refusal{Path: o.path, Reason: "nobody could be asked"})
			return false
		}
		open = append(open, o)
		return true
	}
	var short []sandbox.Held
	single := func(h sandbox.Held, why string) {
		if ask(ownYes{h.Path, seenAs(h), "keep " + sandbox.ShownName(h.Path) + ": " + why, why, cmp.Or(h.Show, h.Diff), &h}) {
			pr.offers = append(pr.offers, h)
		}
	}
	pr.installs = p.Installs
	for _, h := range p.Offers {
		switch {
		case h.Late:
			h.Install, h.Other = false, false // it gets a line of its own
			short = append(short, h)
		case h.Reason != "":
			single(h, h.Reason)
		case h.Install:
			pr.offers = append(pr.offers, h)
		case !h.Other:
			short = append(short, h)
		}
	}
	keepOthers := len(p.Others) == 0
	if !keepOthers {
		title, detail := p.Question()
		keepOthers = ask(ownYes{path: otherPackages, version: p.Version, title: title, why: "no plain install brought them", detail: detail})
	}
	if keepOthers {
		pr.others = p.Others
		for _, h := range p.Offers {
			if h.Other && h.Reason == "" { // the others have their answer
				pr.offers = append(pr.offers, h)
			}
		}
	} else {
		why := pr.out[len(pr.out)-1].Reason
		pr.out = pr.out[:len(pr.out)-1]
		for _, o := range p.Others {
			pr.out = append(pr.out, sandbox.Refusal{Path: o.Path, Reason: why})
			pr.without = append(pr.without, o.Paths...)
			if o.Why = why; len(p.Others) > 1 {
				pr.noOthers = append(pr.noOthers, o)
			}
		}
		for _, h := range p.Offers {
			if h.Other && h.Reason == "" && safety.DependencyFolder(h.Path) == "" {
				pr.out = append(pr.out, sandbox.Refusal{Path: h.Path, Reason: why})
			}
		}
	}
	// The short diffs go first, so that one long file does not push others out.
	sort.SliceStable(short, func(i, j int) bool { return len(short[i].Diff) < len(short[j].Diff) })
	size := 0
	for _, h := range short {
		if size+len(h.Diff) > sandbox.MaxAllDiffs {
			why := "its diff is too long for the question about all changes"
			if h.Late {
				why = h.Reason + "; " + why
			}
			single(h, why)
			continue
		}
		size += len(h.Diff)
		pr.offers = append(pr.offers, h)
		pr.shown = append(pr.shown, h)
	}
	for _, f := range p.Folders {
		if f.Packages {
			if !keepOthers {
				f.Files -= f.Others
			}
			if f.Files > 0 {
				pr.folders = append(pr.folders, f)
			}
			continue
		}
		with := files(f.Files)
		var detail []string
		if f.Links > 0 {
			with += " (" + sandbox.LinksTo(f.Links) + ")"
			detail = append(detail, "A link to another package is kept only when that package is in the project or you keep it too.")
		}
		title := fmt.Sprintf("keep the new folder %s with %s? git ignores it, so no diff shows what is in it, and it can run when you use the project", sandbox.ShownName(f.Path+"/"), with)
		if len(f.Left) > 0 {
			detail = append(append(detail, "Not copied with it:"), refusals(f.Left, maxListed)...)
		}
		why := "a new folder with " + with + "; git ignores it, so no diff shows what is in it, and it can run when you use the project"
		if ask(ownYes{path: f.Path + "/", version: f.Version, title: title, why: why, detail: strings.Join(detail, "\n")}) {
			pr.folders = append(pr.folders, f)
		}
	}
	byPath := func(a, b sandbox.Held) int { return strings.Compare(a.Path, b.Path) }
	slices.SortFunc(pr.offers, byPath)
	slices.SortFunc(pr.shown, byPath)
	return pr, open
}

// chooseLinks leaves out the links to other packages in node_modules whose
// target will not be in the project, now that every answer is known.
func (cfg Config) chooseLinks(ctx context.Context, pr *proposal) (err error) {
	var paths, folders []string
	for _, h := range pr.offers {
		if h.Link != "" {
			paths = append(paths, h.Path)
		}
	}
	links := len(paths)
	for _, f := range pr.folders {
		folders = append(folders, f.Path)
		links += f.Links
	}
	if links == 0 {
		return nil
	}
	paths = nil
	for _, h := range pr.offers {
		paths = append(paths, h.Path)
	}
	if pr.links, pr.noLinks, err = cfg.Box.PackageLinks(ctx, paths, folders, pr.without); err != nil {
		return err
	}
	left := map[string]bool{}
	for _, r := range pr.noLinks {
		left[r.Path] = true
	}
	gone := func(h sandbox.Held) bool { return left[h.Path] }
	pr.offers, pr.shown = slices.DeleteFunc(pr.offers, gone), slices.DeleteFunc(pr.shown, gone)
	// A folder that held nothing but such links is not made either.
	for i := range pr.folders {
		f := &pr.folders[i]
		for _, r := range pr.noLinks {
			if strings.HasPrefix(r.Path, f.Path+"/") {
				f.Files--
			}
		}
	}
	pr.folders = slices.DeleteFunc(pr.folders, func(f sandbox.Entry) bool { return f.Links > 0 && f.Files == 0 })
	pr.installs = withoutPrograms(pr.installs, left)
	return nil
}

// withoutPrograms does not count the programs whose links are left out.
func withoutPrograms(installs []sandbox.Installed, left map[string]bool) []sandbox.Installed {
	out := slices.Clone(installs)
	for i := range out {
		out[i].Folders = slices.Clone(out[i].Folders)
		for j := range out[i].Folders {
			f := &out[i].Folders[j]
			for rel := range left {
				if safety.DependencyFolder(rel) == f.Path && safety.InstalledProgram(rel) {
					f.Programs = max(0, f.Programs-1)
				}
			}
		}
	}
	return out
}

// seenAs stands for what the user sees of a file: the new version, and the one
// of the project it replaces.
func seenAs(h sandbox.Held) string {
	sum := sha256.Sum256([]byte(h.Approval + "\x00" + h.Reason + "\x00" + h.Diff + "\x00" + h.Show + "\x00" + string(h.Before)))
	return hex.EncodeToString(sum[:])
}

// notWhole is what the question says of a turn that stopped early.
const notWhole = "The turn stopped early, so nobody checked the whole."

const maxListed = 30

// refusals is a list for the user, cut after the first ones.
func refusals(list []sandbox.Refusal, most int) []string {
	var out []string
	for i, r := range list {
		if i == most {
			return append(out, fmt.Sprintf("and %d more", len(list)-i))
		}
		out = append(out, sandbox.ShownName(r.Path)+" ("+sandbox.VisibleName(r.Reason)+")")
	}
	return out
}

func files(n int) string {
	if n == 1 {
		return "1 file"
	}
	return fmt.Sprintf("%d files", n)
}

// names is the short list of a proposal for the history.
func names(pr proposal) string {
	var list []string
	for _, h := range pr.offers {
		if (!h.Install && !h.Other || safety.DependencyFolder(h.Path) == "") && !h.Extra {
			list = append(list, sandbox.ShownName(h.Path))
		}
	}
	for _, x := range pr.also {
		if x.Folder == "" {
			list = append(list, x.Shown()...)
			continue
		}
		list = append(list, fmt.Sprintf("%s (%s)", x.Name(), files(x.Files)))
	}
	for _, f := range pr.folders {
		if !f.Packages && !f.Extra {
			list = append(list, sandbox.ShownName(f.Path+"/"))
		}
	}
	const most = 30
	if len(list) > most {
		list = append(list[:most:most], fmt.Sprintf("%d more", len(list)-most))
	}
	for _, in := range pr.installs {
		for _, f := range in.Folders {
			list = append(list, strings.Join(f.Lines(), ", "))
		}
	}
	for i, o := range pr.others {
		if i == most {
			list = append(list, fmt.Sprintf("%d more packages", len(pr.others)-i))
			break
		}
		list = append(list, sandbox.ShownName(o.Path))
	}
	if len(list) == 0 {
		return "no file"
	}
	return strings.Join(list, ", ")
}

// checked is what the question says about the check: the text and its facts.
// facts is nil when nothing was tested, and the text then says why.
type checked struct {
	text  string
	facts *interaction.ReviewCheck
}

// checkAgain runs the turn's check on the chosen files and nothing else, and
// returns what the question says about it.
func (cfg Config) checkAgain(ctx context.Context, c *carry, pr proposal) (checked, error) {
	if len(pr.p.Conflicts) > 0 {
		return checked{}, nil
	}
	if why := cfg.Box.Lost(); why != "" {
		c.st.Check, c.st.LastCheck = "sandbox lost", nil
		if c.byUser {
			return checked{text: "Not tested: these are the files from before the command that you stopped."}, nil
		}
		return checked{text: "Not tested: these are the files from before the command that lost the sandbox."}, nil
	}
	var b strings.Builder
	facts := &interaction.ReviewCheck{}
	note := func(indent, sentence string) {
		b.WriteString(indent + sentence + "\n")
		facts.Notes = append(facts.Notes, sentence)
	}
	named := cfg.namedCheck(c.state.check)
	if named.missing(c.state.runs) {
		note("", "The model named a check that did not run in this turn, or not to its end: "+oneLine(named.text))
	}
	ran := func(which func(commandRun) bool) bool {
		return slices.ContainsFunc(c.state.runs, func(r commandRun) bool { return (r.check || r.unclear) && named.counts(r) && which(r) })
	}
	more := ran(pr.sawMore)
	run, ok := turnCheck(slices.DeleteFunc(slices.Clone(c.state.runs), pr.sawMore), named, pr.p.Mark)
	if more || !ok || run.unclear {
		c.st.LastCheck = nil // the question does not call it a check either
	}
	if !ok {
		c.st.Check = "none"
		switch {
		case more:
			b.WriteString("Not tested: what ran with network also saw files that are not kept, so it is no check of these changes.")
		case ran(func(r commandRun) bool { return r.overtaken && r.run.Unseen == 0 && r.mark == pr.p.Mark }):
			b.WriteString("Not tested since the last edit: a command outside the sandbox ran after the check with network and can have changed the project.")
		case ran(func(commandRun) bool { return true }):
			b.WriteString("Not tested since the last edit: what ran with network or outside the sandbox did not see these changes, so it is no check of them.")
		default:
			b.WriteString("Not tested since the last edit: no test, build, type check or linter ran in this turn.")
		}
		return checked{text: b.String()}, nil
	}
	if more {
		note("", "What ran with network is no check: it also saw files that are not kept.")
	}
	facts.Command, facts.Folder, facts.Result = wholeCommand(run.cmd), run.folder, interaction.CheckUnclear
	show := func(exit int, output, what string) {
		if exit != 0 || !strings.HasPrefix(what, "passed") {
			what += fmt.Sprintf(", exit %d", exit)
		}
		facts.Exit, facts.Text, facts.Output = exit, what, sandbox.Visible(sandbox.NoColors(output))
		if exit != 0 && !run.unclear {
			facts.Result = interaction.CheckFailed
		}
		cmd, in := facts.Command, run.where()
		if in == "" && !strings.ContainsAny(cmd, "#\"'\n") && !strings.Contains(cmd, ": ") && len(cmd) <= 120 {
			b.WriteString("  " + cmd + ": " + what + "\n")
		} else {
			// The command can look like a result, so that stands on a line of its own.
			b.WriteString("  " + strings.ReplaceAll(cmd, "\n", "\n  ") + "\n")
			if in != "" {
				b.WriteString(in + "\n")
			}
			b.WriteString("  result: " + what + "\n")
		}
		if output != "" {
			b.WriteString(quoted(output))
		}
	}
	earlier := func(why string) checked {
		c.st.Check, facts.Why = "not rechecked", why
		b.WriteString("Check, not rechecked: " + why + ".\n")
		what := "in the sandbox, during the work"
		switch run.run.Place {
		case tools.WithNetwork:
			what = "ran once with network, on these changes"
			if run.changed {
				what = "ran once with network, and changed files itself, so a part may have run on an earlier version"
			}
		case tools.OnHost:
			what = "ran once outside the sandbox"
		}
		if run.noTests && !run.unclear {
			what += "; no tests ran"
		} else if run.cut && run.exit == 0 {
			what += "; " + cutOutput
		}
		show(run.exit, run.output, what)
		if pr.leftOut() {
			c.st.LastCheck = nil // nobody knows how it ends without them
			note("  ", "It also saw files that are not kept.")
		}
		if run.mark != pr.p.Mark {
			note("  ", "Not tested since the last edit: files changed after it.")
		}
		return checked{strings.TrimSuffix(b.String(), "\n"), facts}
	}
	switch {
	case c.byUser:
		// It can take long, and the user wants an end now.
		return earlier("you stopped the turn"), nil
	case run.unclear:
		return earlier(unclearExit), nil
	case run.run.Place == tools.WithNetwork:
		return earlier("it ran once with network"), nil
	case run.run.Place == tools.OnHost:
		return earlier("it ran once outside the sandbox"), nil
	case run.run.Scratch:
		return earlier("it ran in the scratch folder, not in the project"), nil
	case len(pr.offers)+len(pr.folders) == 0:
		return earlier("no file is left to check"), nil
	}

	check := pr.recheck()
	check.Line, check.Dir = run.run.Line, run.run.Dir
	last := cfg.runCheck(ctx, check, run)
	res, moved := last.res, last.moved
	switch {
	case ctx.Err() != nil:
		return checked{}, ctx.Err()
	case last.why != "":
		return earlier(last.why), nil
	}
	read := safety.ReadCheck(run.cmd)
	cut := last.tests.Cut(read.Tail)
	noTests := last.tests.None() && !cut || read.Lists
	// A check such as a start of the built app needs what is not kept.
	built := ""
	if res.ExitCode != 0 && run.exit == 0 {
		if with, folders := pr.withBuilt(check); folders != "" {
			second := cfg.runCheck(ctx, with, run)
			if ctx.Err() != nil {
				return checked{}, ctx.Err()
			}
			if second.why == "" && second.res.ExitCode == 0 {
				built = folders
			}
		}
	}
	c.st.Check = fmt.Sprintf("exit %d", res.ExitCode)
	if noTests {
		c.st.Check += ", no tests ran"
	}
	c.st.LastCheck = &CheckRun{Cmd: run.cmd, ExitCode: res.ExitCode, Step: c.st.Steps, NoTests: noTests}
	if cut && res.ExitCode == 0 || built != "" {
		c.st.LastCheck = nil // it can have run no test, or it only misses the build
	}
	facts.Again, facts.Millis = true, last.took.Milliseconds()
	if len(check.Stays) > 0 {
		with := "with the new packages in " + sandbox.StayPaths(pr.p.Stays) + ", which are not copied"
		b.WriteString("Check, run again on exactly these files, and " + with + ":\n")
		facts.Notes = append(facts.Notes, "It ran "+with+".")
	} else {
		b.WriteString("Check, run again on exactly these files:\n")
	}
	how := howEnded(res.ExitCode, noTests, run.toFile, cut)
	ended := fmt.Sprintf("%s in the sandbox, %.1f s", how, last.took.Seconds())
	if how == interaction.CheckOK {
		facts.Result = how
		if facts.FailedBefore = c.state.failedRuns[proofKey(run)]; facts.FailedBefore {
			ended += "; " + interaction.CheckFailedBefore
		}
	}
	if res.ExitCode > 0 && built == "" {
		c.state.noteFailed(run)
	}
	show(res.ExitCode, lastLines(last.out.String()), ended)
	switch {
	case built != "":
		facts.Result = interaction.CheckUnclear
		note("  ", "With the build output in "+built+", which is not kept unless you name it, it ended with exit 0. So it needs a build first.")
	case res.ExitCode != 0 && run.exit == 0:
		before := "passed"
		if run.noTests || run.toFile || run.cut {
			before = "ended with exit 0"
		}
		note("  ", "It "+before+" during the work. It may need something that is not part of these changes, such as a file in /tmp.")
		if slices.ContainsFunc(c.state.runs, func(r commandRun) bool { return r.run.Place == tools.WithNetwork }) {
			note("  ", "What this turn downloaded is not part of this check either.")
		}
	}
	if len(moved) > 0 {
		note("  ", "Your project changed during the check: "+shortList(moved))
	}
	return checked{strings.TrimSuffix(b.String(), "\n"), facts}, nil
}

// lastRun is one run of the last check. why says why it did not come to its end.
type lastRun struct {
	res   sandbox.Outcome
	out   *tail
	tests *safety.TestScan
	moved []string
	took  time.Duration
	why   string
}

// runCheck runs the last check once. The user can skip it.
func (cfg Config) runCheck(ctx context.Context, check sandbox.Check, run commandRun) (last lastRun) {
	last.out, last.tests = &tail{}, &safety.TestScan{}
	check.Out = io.MultiWriter(last.out, last.tests)
	limited, cancel := context.WithTimeout(ctx, cfg.CheckLimit)
	defer cancel()
	skipped := make(chan bool, 1)
	if w, ok := cfg.Confirmer.(CheckWatcher); ok {
		go func() {
			skip := w.WatchCheck(limited, sandbox.Visible(strings.TrimSpace(run.cmd))+run.where())
			if skip {
				cancel()
			}
			skipped <- skip
		}()
	} else {
		skipped <- false
	}
	busy := startBusy(cfg, "last-check", "running the check")
	start := time.Now()
	var err error
	last.res, last.moved, err = cfg.Box.Recheck(limited, check)
	last.took = time.Since(start)
	busy.Stop()
	timedOut := errors.Is(limited.Err(), context.DeadlineExceeded)
	cancel()
	skip := <-skipped
	switch {
	case err != nil && skip:
		last.why = "you skipped it"
	case err != nil && timedOut:
		last.why = "it ran longer than " + minutes(cfg.CheckLimit)
	case err != nil:
		last.why = whyNoCheck(err)
	}
	return last
}

// quoted marks every line as output, so that it cannot pass for a line of
// Konsolai.
func quoted(output string) string {
	var b strings.Builder
	for _, line := range strings.Split(sandbox.Visible(output), "\n") {
		b.WriteString("  | " + line + "\n")
	}
	return b.String()
}

func shortList(paths []string) string {
	const most = 8
	var list []string
	for i, p := range paths {
		if i == most {
			return fmt.Sprintf("%s and %d more", strings.Join(list, ", "), len(paths)-most)
		}
		list = append(list, sandbox.ShownName(p))
	}
	return strings.Join(list, ", ")
}

// tail keeps the end of what is written to it.
type tail struct {
	mu sync.Mutex
	b  []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	const most = 32 << 10
	if t.b = append(t.b, p...); len(t.b) > 2*most {
		t.b = append([]byte(nil), t.b[len(t.b)-most:]...)
	}
	return len(p), nil
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return strings.ToValidUTF8(string(t.b), "?")
}

// lastQuestion builds the one question about all changes, as text and as facts
// for a frontend that draws them. Whatever the text says is a fact too. Both
// show the real content, so they go to the user only.
func (cfg Config) lastQuestion(c *carry, pr proposal, check checked, reason, problem string, goOn bool) interaction.Question {
	facts := &interaction.Review{Stopped: sandbox.VisibleName(reason), ByUser: c.byUser, Problem: problem, Check: check.facts, Look: c.look.facts(pr), Packages: pr.packages(), Size: pr.sizes("")}
	if check.facts == nil {
		facts.NotTested = check.text
	}
	facts.SameAgain = c.again && !c.byUser
	if reason != "" || c.byUser {
		facts.NotWhole = notWhole
	}
	var b, diffs strings.Builder
	part := func(title string, lines []string) {
		if len(lines) == 0 {
			return
		}
		b.WriteString(title + "\n")
		for _, l := range lines {
			b.WriteString("  " + l + "\n")
		}
	}
	line := func(s string) {
		if s != "" {
			b.WriteString(s + "\n")
		}
	}
	if problem != "" {
		line("Nothing was copied: " + problem)
	}
	line(check.text)
	line(facts.NotWhole)
	line(lookText(facts.Look))

	shown := map[string]bool{}
	for _, h := range pr.shown {
		shown[h.Path] = true
		diffs.WriteString(h.Headed())
	}
	type shownFile struct {
		text string
		fact interaction.ReviewFile
	}
	var first, tests, steers, plain []shownFile
	conflict := len(pr.p.Conflicts) > 0 // then nothing was asked and no diff is shown
	for _, h := range pr.files() {
		f := interaction.ReviewFile{Path: sandbox.ShownName(h.Path), Kind: changeKind(h.Change), Test: safety.IsTestFile(h.Path)}
		if shown[h.Path] || conflict && (h.Reason == "" || h.Late) {
			f.Matters = h.Matters()
		}
		own := h.Reason != "" && f.Matters == ""
		if own {
			f.Why = sandbox.VisibleName(h.Reason)
		}
		f.Added, f.Removed = sandbox.DiffCount(h.Diff)
		facts.Added, facts.Removed = facts.Added+f.Added, facts.Removed+f.Removed
		text := fmt.Sprintf("%-8s %s  +%d -%d", f.Kind, f.Path, f.Added, f.Removed)
		switch {
		case f.Matters != "":
			text += "  (" + f.Matters + ")"
		case own && c.yes[h.Path] == seenAs(h):
			f.Approved = true
			text += "  (you approved it)"
		case own:
			text += "  (" + h.Reason + "; it needs a yes of its own)"
		case pr.later[h.Path]:
			f.Why = "its diff is long and not shown here"
			text += "  (" + f.Why + "; it needs a yes of its own)"
		case !shown[h.Path] && !conflict:
			f.Approved, f.Hidden = true, "you approved its diff"
			text += "  (you approved its diff)"
		}
		if f.Test {
			text += "  (test file)"
		}
		steer := safety.SteersLater(h.Path) || strings.HasPrefix(h.Diff, "new file mode") || strings.HasPrefix(h.Diff, "old mode")
		if f.RunsLater = steer || h.Reason != ""; steer && h.Reason == "" {
			text += "  (runs or steers something later)"
		}
		switch {
		case f.Matters != "":
			first = append(first, shownFile{text, f})
		case f.RunsLater:
			steers = append(steers, shownFile{text, f})
		case f.Test:
			tests = append(tests, shownFile{text, f})
		default:
			plain = append(plain, shownFile{text, f})
		}
	}
	for _, f := range pr.folders {
		if !f.Packages && !f.Extra {
			fact := interaction.ReviewFile{Path: sandbox.ShownName(f.Path + "/"), Kind: "new", Files: f.Files, Approved: true, RunsLater: true}
			said := "you approved it"
			if pr.later[f.Path+"/"] {
				fact.Approved, fact.Why, said = false, "git ignores it", "git ignores it; it needs a yes of its own"
			}
			steers = append(steers, shownFile{fmt.Sprintf("%-8s %s  %s, not shown (%s)", "new", fact.Path, files(f.Files), said), fact})
		}
	}
	others := sandbox.Packages{Others: pr.others}
	if pr.later[otherPackages] {
		fact := interaction.ReviewFile{Path: "other parts of the installed packages", Kind: "changed", Why: "no plain install brought them", RunsLater: true}
		for _, o := range pr.others {
			fact.Files += o.Files
		}
		steers = append(steers, shownFile{fmt.Sprintf("%-8s %s  %s, not shown (%s; they need a yes of their own)", fact.Kind, fact.Path, files(fact.Files), fact.Why), fact})
		others.Others = nil
	}
	var fileLines []string
	for _, f := range slices.Concat(first, plain, tests, steers) {
		fileLines, facts.Files = append(fileLines, f.text), append(facts.Files, f.fact)
	}
	part("Files:", fileLines)
	offered := map[string]sandbox.Held{}
	for _, h := range pr.offers {
		offered[h.Path] = h
	}
	if !conflict {
		cfg.extraParts(pr, facts, part)
	}
	for _, in := range pr.installs {
		lines, fact := installLines(in, offered, pr.later)
		part(in.Title()+":", lines)
		facts.Installs = append(facts.Installs, fact)
	}
	part("Other parts of the installed packages, not shown (you approved them):", others.OtherLines(maxListed))
	facts.Parts = partFacts(others)
	locks, lockFacts := lockLines(pr.p.OtherLocks, offered, pr.later)
	part("Left by another command with network, without the diff:", locks)
	facts.Locks = lockFacts
	for _, s := range pr.p.Stays {
		line(strings.Join(s.Lines(), "\n"))
		facts.Stays = append(facts.Stays, interaction.ReviewStay{Path: sandbox.ShownName(s.Path), Why: sandbox.VisibleName(s.Why),
			Text: strings.Join(strings.Fields(strings.Join(s.Lines(), " ")), " "), Command: sandbox.VisibleName(s.Run(pr.staged()))})
	}
	if len(pr.p.Stays) > 0 {
		line("  To get the new packages, run this in the project after you keep the changes:\n    " + sandbox.ToRun(pr.p.Stays, pr.staged()))
	}
	line(pr.p.LeftOut())
	for _, cache := range pr.p.Caches {
		facts.LeftOut = append(facts.LeftOut, interaction.ReviewItem{Path: sandbox.ShownName(cache), Text: "tool cache"})
	}
	if n := pr.otherLinks(); n > 0 {
		facts.Links = sandbox.LinksTo(n)
		line("Among them: " + facts.Links + ".")
	}
	one := slices.DeleteFunc(slices.Clone(pr.out), func(r sandbox.Refusal) bool {
		return slices.ContainsFunc(pr.noOthers, func(o sandbox.Package) bool { return o.Path == r.Path })
	})
	noOthers, refused := sandbox.Packages{Others: pr.noOthers}, append(one, pr.p.Refused...)
	part("Not kept in any case:", append(noOthers.OtherLines(maxListed), refusals(refused, maxListed)...))
	facts.RefusedParts, facts.Refused = partFacts(noOthers), append(facts.Refused, refusalFacts(refused)...)
	part("Links to other packages in node_modules that are left out:", refusals(pr.noLinks, sandbox.MaxLinks))
	facts.LeftOut = append(facts.LeftOut, refusalFacts(pr.noLinks)...)
	for _, rel := range pr.p.Conflicts {
		facts.Conflicts = append(facts.Conflicts, sandbox.ShownName(rel))
	}
	cmds := func(partly bool) (out []string) {
		runs := lastRuns(c.state.runs, func(r commandRun) bool { return r.onOldCode(pr.p.Mark) == partly })
		for i, r := range runs {
			more := ""
			if pr.sawMore(r) {
				more = "  (also files that are not kept)"
			}
			notes := r.where() + r.remark() + more
			facts.Commands = append(facts.Commands, interaction.ReviewCommand{Command: shortCommand(r.cmd), Place: placeWord(r.run.Place),
				Exit: r.exit, NoExit: r.noExit, Note: strings.TrimSpace(notes), Partly: partly})
			if i == 12 {
				out = append(out, fmt.Sprintf("and %d more", len(runs)-i))
			}
			if i >= 12 {
				continue
			}
			exit := strconv.Itoa(r.exit)
			if r.noExit {
				exit = "?"
			}
			text := fmt.Sprintf("exit %-3s %s", exit, strings.ReplaceAll(shortCommand(r.cmd), "\n", "\n           "))
			// On a line of its own, because a comment in the command can look the same.
			if notes != "" {
				text += "\n         " + notes
			}
			out = append(out, text)
		}
		return out
	}
	part("Commands of this turn, the last result of each:", cmds(false))
	part("With network or outside the sandbox, so without these changes or some of them. None of them is a check:", cmds(true))

	n := len(pr.offers) + len(pr.folders)
	extras := len(facts.Extras) > 0
	size := pr.size(fmt.Sprintf(" (+%d -%d)", facts.Added, facts.Removed))
	title := "Keep these changes? " + size
	choices := []interaction.Choice{interaction.ChoiceApprove, interaction.ChoiceChange}
	switch {
	case len(pr.p.Conflicts) > 0:
		title = shortList(pr.p.Conflicts) + " also changed in your project, so nothing can be copied. Change something, or drop the changes?"
		choices = choices[1:]
	case n == 0 && extras:
		title = "Only build output or what tests left is there. Keep any of it?"
		choices = choices[1:]
	case n == 0:
		title = "No file is left to keep. Change something, or drop the changes?"
		choices = choices[1:]
	case c.byUser:
		title = "You stopped it. What about the work so far?"
	case reason != "":
		title = "Stopped: " + sandbox.VisibleName(reason) + ". Keep the changes so far? " + size
	}
	if extras {
		choices = append(choices, interaction.ChoiceKeepSome)
	}
	if goOn {
		choices = append(choices, interaction.ChoiceContinue)
	}
	choices = append(choices, interaction.ChoiceReject)
	q := interaction.ReviewQuestion(title, strings.TrimSuffix(b.String(), "\n"), diffs.String(), choices)
	q.Review = facts
	return q
}

// extraParts says what is kept only when the user names it: build output, and what
// test commands left. The number is the answer that keeps it.
func (cfg Config) extraParts(pr proposal, facts *interaction.Review, part func(string, []string)) {
	var built, tests, never []string
	var diffs strings.Builder
	n := 0
	for _, x := range pr.p.Extras {
		fact := interaction.ReviewExtra{Folder: x.Name(), Tests: x.Folder == "", Files: x.Files, NoDiff: x.NoDiff, Left: x.Left, Command: x.Made(), Network: x.Network, Ignored: x.Ignored, Names: x.Shown()}
		if x.Why != "" {
			never = append(never, x.Name()+", made by "+x.Made()+" ("+x.Why+")")
			facts.Refused = append(facts.Refused, interaction.ReviewItem{Path: x.Name(), Text: "made by " + x.Made() + "; " + x.Why})
			continue
		}
		n++
		line := fmt.Sprintf("%d  %s", n, x.Line())
		if fact.Tests {
			tests = append(tests, line)
		} else {
			built = append(built, line)
		}
		if diffs.Len()+len(x.Diff) <= maxDiffBytes {
			diffs.WriteString(x.Diff)
		}
		facts.Extras = append(facts.Extras, fact)
	}
	part("Build output, not kept unless you name its number, because the build makes it again:", built)
	part("What test commands left, not kept unless you name its number:", tests)
	part("Build output that cannot be kept:", never)
	facts.ExtraDiff = diffs.String()
}

// notKept names the extras that the user did not ask for.
func (pr proposal) notKept() string {
	var out []string
	for _, x := range pr.p.Extras {
		if slices.ContainsFunc(pr.also, func(a sandbox.Extra) bool { return a.Folder == x.Folder }) {
			continue
		}
		if x.Folder == "" {
			out = append(out, x.Names...)
		} else {
			out = append(out, x.Folder)
		}
	}
	if len(out) == 0 {
		return ""
	}
	return shortList(out)
}

// placeWord is where a command ran, in the word that a frontend gets.
func placeWord(place string) string {
	switch place {
	case tools.InSandbox:
		return interaction.PlaceSealed
	case tools.WithNetwork:
		return interaction.PlaceNetwork
	}
	return interaction.PlaceHost
}

func partFacts(p sandbox.Packages) (out []interaction.ReviewParts) {
	for _, o := range p.OtherParts() {
		out = append(out, interaction.ReviewParts{Why: sandbox.VisibleName(o.Why), What: o.What, Names: o.Names})
	}
	return out
}

func refusalFacts(list []sandbox.Refusal) (out []interaction.ReviewItem) {
	for _, r := range list {
		out = append(out, interaction.ReviewItem{Path: sandbox.ShownName(r.Path), Text: sandbox.VisibleName(r.Reason)})
	}
	return out
}

// installLines are the lines of one install and its facts. A lock file that is
// not kept is not among them.
func installLines(in sandbox.Installed, offered map[string]sandbox.Held, later map[string]bool) (out []string, facts interaction.ReviewInstall) {
	facts.Command = sandbox.VisibleName(in.Command)
	for _, f := range in.Folders {
		out = append(out, f.Lines()...)
		facts.Packages, facts.Files, facts.Programs = facts.Packages+f.Packages, facts.Files+f.Files, facts.Programs+f.Programs
		facts.Replaced, facts.Deleted = facts.Replaced+f.Replaced, facts.Deleted+f.Deleted
		facts.Folders = append(facts.Folders, interaction.ReviewFolder{Path: sandbox.ShownName(f.Path), Packages: f.Packages,
			Files: f.Files, Programs: f.Programs, Old: f.Old, Replaced: f.Replaced, Deleted: f.Deleted})
	}
	lines, locks := lockLines(in.Locks, offered, later)
	facts.Lock = locks
	return append(out, lines...), facts
}

func lockLines(locks []sandbox.LockFile, offered map[string]sandbox.Held, later map[string]bool) (out []string, facts []interaction.ReviewItem) {
	for _, l := range locks {
		h, ok := offered[l.Path]
		if !ok {
			continue
		}
		fact := interaction.ReviewItem{Path: sandbox.ShownName(l.Path), Text: l.Text, Approved: l.Asks && !later[l.Path]}
		if l.Asks && !fact.Approved {
			fact.Text = strings.TrimPrefix(fact.Text+", it needs a yes of its own", ", ")
		}
		text := fact.Path
		if strings.Contains(h.Diff, "@@") {
			fact.Added, fact.Removed = sandbox.DiffCount(h.Diff)
			text += fmt.Sprintf("  +%d -%d", fact.Added, fact.Removed)
		}
		if fact.Text != "" {
			text += ", " + fact.Text
		}
		if fact.Approved {
			text += "  (you approved it)"
		}
		out, facts = append(out, text), append(facts, fact)
	}
	return out, facts
}

func changeKind(c sandbox.Change) string {
	switch {
	case c.Deleted:
		return "deleted"
	case c.Link != "":
		return "link"
	case !c.Existed:
		return "new"
	}
	return "changed"
}

// keepProposal copies what the user agreed to. problem says why nothing was
// copied.
func (cfg Config) keepProposal(ctx context.Context, rec Recorder, c *carry, pr proposal) (problem string, err error) {
	s := sandbox.Selection{Approved: map[string]string{}, Links: pr.links, Without: pr.without, Mark: pr.p.Mark, Record: func(ch sandbox.Change) error { return rec.FileChange(ctx, changeOf(ch)) }}
	for _, h := range pr.offers {
		s.Approved[h.Path] = h.Approval
	}
	for _, f := range pr.folders {
		s.Folders = append(s.Folders, f.Path)
	}
	rep, err := cfg.Box.KeepAll(ctx, s)
	if ctx.Err() != nil && len(rep.Kept) == 0 {
		return "", ctx.Err()
	}
	if len(rep.Kept) == 0 {
		var why []string
		for _, r := range rep.Refused {
			why = append(why, sandbox.ShownName(r.Path)+" ("+sandbox.VisibleName(r.Reason)+")")
		}
		if err != nil {
			why = append(why, strings.TrimPrefix(err.Error(), "sandbox: "))
		}
		return strings.Join(why, ", "), nil
	}
	if err != nil {
		sinkWarnLine(cfg, "the changes were kept, but the sandbox could not follow: "+err.Error())
	}
	for _, ch := range rep.Kept {
		cfg.emitFileChanged(changeOf(ch))
	}
	if c.st.Outcome = "kept"; !c.keptPart {
		c.st.Kept = 0
	}
	for _, ch := range rep.Kept {
		c.st.Kept += max(1, ch.Files) // a folder is not one file
	}
	note := "kept. These files are in the project now: " + names(pr) + "."
	if left := pr.notKept(); left != "" {
		note += " Not kept, which is normal: " + left + ". A build makes its output again."
	}
	if len(pr.out) > 0 {
		var out []string
		for _, r := range pr.out {
			out = append(out, r.Path)
		}
		note += " The user did not keep: " + shortList(out) + "."
	}
	if len(pr.noLinks) > 0 {
		var out []string
		for _, r := range pr.noLinks {
			out = append(out, r.Path)
		}
		note += " These links were left out, because what they point to is not in the project: " + shortList(out) + "."
	}
	if len(pr.p.Stays) > 0 {
		note += " " + sandbox.StayNote(pr.p.Stays, pr.staged())
	}
	_ = rec.Message(context.WithoutCancel(ctx), llm.Outcome(note))
	text := "kept " + pr.size("")
	if cfg.Git {
		text += `; to commit them, send "commit these changes"`
	}
	if cfg.Sink != nil {
		cfg.Sink.Emit(event.Notice{Level: event.LevelInfo, Text: text, Kept: &event.Kept{Size: pr.sizes(""), Commit: cfg.Git, Undo: cfg.CanUndo}})
	}
	if len(pr.p.Stays) > 0 {
		cfg.say(toRun(pr.p.Stays, pr.staged()))
	}
	return "", nil
}

func toRun(list []sandbox.Stay, staged map[string]bool) string {
	return sandbox.StayPaths(list) + " still has the old packages. To get the new ones, run this in the project:\n  " + sandbox.ToRun(list, staged)
}

// sayNever names what a command left that can never be kept.
func (cfg Config) sayNever(p sandbox.Preview) {
	if len(p.Refused) == 0 {
		return
	}
	var out []string
	for _, r := range p.Refused {
		out = append(out, "  "+sandbox.ShownName(r.Path)+" ("+sandbox.VisibleName(r.Reason)+")")
	}
	const most = 12
	if len(out) > most {
		out = append(out[:most], fmt.Sprintf("  and %d more", len(p.Refused)-most))
	}
	sinkWarnLine(cfg, "not kept from the sandbox:\n"+strings.Join(out, "\n"))
}

// whyNoCheck says why the last check gave no result.
func whyNoCheck(err error) string {
	var stop *limits.Stop
	var room *limits.NoRoom
	switch {
	case errors.As(err, &stop):
		return "it was stopped at " + limits.Size(stop.At()) + " of memory"
	case errors.As(err, &room):
		return "too little memory is free"
	}
	return strings.TrimPrefix(err.Error(), "sandbox: ")
}

func (cfg Config) say(text string) {
	if cfg.Sink != nil {
		cfg.Sink.Emit(event.Notice{Level: event.LevelInfo, Text: text})
	}
}
