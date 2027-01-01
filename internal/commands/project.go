package commands

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/SniksaX/Konsolai/internal/repo"
	"github.com/SniksaX/Konsolai/internal/result"
	"github.com/SniksaX/Konsolai/internal/sandbox"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/turn"
)

const projectUsage = `usage: /project                       list the projects
       /project show [name]           files, notes and what they cost
       /project new <name> [folder]
       /project rename <new name>
       /project note <text>           add a note that every session gets
       /project rules [text|none]     show the notes, or replace them all
       /project add <file> ...        share files: text, Markdown, code, pictures, PDF
       /project remove <file name> ...
       /project folder <folder|none>
       /project use <name> [session]  put a session into a project
       /project leave [session]       take it out again
       /project delete <name>
rename, note, rules, add, remove and folder work on the project of this session or
folder; "--in <name>" names another one. A session is a number of /history.`

// errProjectUsage shows projectUsage.
var errProjectUsage = errors.New("usage")

// projectCommand is one run of /project.
type projectCommand struct {
	env *Env
	svc session.ProjectsService
	in  string // the project of --in
	yes bool
	out []result.Item
}

// runProject has no data path: the page has its own routes, and a command from
// the page must not name files of the user.
func runProject(ctx context.Context, env *Env, args []string) int {
	res, err := projectData(ctx, env, args)
	return renderCommandResult(env, res, err)
}

func projectData(ctx context.Context, env *Env, args []string) (result.Result, error) {
	fail := func(text string, code int) (result.Result, error) {
		return result.Result{Items: []result.Item{result.Error{Text: text}}, ExitCode: code}, nil
	}
	c := &projectCommand{env: env}
	var words []string
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--in" && i+1 < len(args):
			i++
			c.in = args[i]
		case args[i] == "--yes" && (len(words) == 0 || words[0] != "note"):
			c.yes = true
		default:
			words = append(words, args[i])
		}
	}
	svc, err := session.Projects(env.Mem.Service())
	if err != nil {
		return fail(session.ProjectErrorText(err), 1)
	}
	c.svc = svc
	action := ""
	if len(words) > 0 {
		action, words = words[0], words[1:]
	}
	switch err := c.run(ctx, action, words); {
	case errors.Is(err, errProjectUsage):
		return fail(projectUsage, 2)
	case err != nil:
		text := session.ProjectErrorText(err)
		if text == "" {
			text = "konsolai: " + err.Error()
		}
		res, _ := fail(text, 1)
		res.Items = append(c.out, res.Items...)
		return res, nil
	}
	return result.Result{Items: c.out}, nil
}

func (c *projectCommand) say(format string, args ...any) {
	c.out = append(c.out, result.Notice{Level: result.LevelInfo, Text: fmt.Sprintf(format, args...)})
}

func (c *projectCommand) run(ctx context.Context, action string, words []string) error {
	profile := c.env.Profile.Name
	change := func(ch store.SharedProjectChange) (store.SharedProject, error) {
		p, err := c.target(ctx, c.in)
		if err != nil {
			return p, err
		}
		return c.svc.UpdateSharedProject(ctx, profile, p.ID, ch)
	}
	switch action {
	case "", "list":
		if len(words) > 0 {
			return errProjectUsage
		}
		return c.list(ctx)
	case "show":
		p, err := c.target(ctx, wordsOr(words, c.in))
		if err != nil {
			return err
		}
		return c.show(ctx, p)
	case "new":
		if len(words) < 1 || len(words) > 2 {
			return errProjectUsage
		}
		folder := ""
		if len(words) == 2 {
			folder = c.path(words[1])
		}
		p, err := c.svc.CreateSharedProject(ctx, profile, words[0], folder)
		if err != nil {
			return err
		}
		c.say("project %s is there; \"/project use %s\" puts this session into it", p.Title, quoteWord(p.Title))
		return nil
	case "rename":
		if len(words) == 0 {
			return errProjectUsage
		}
		name := strings.Join(words, " ")
		p, err := change(store.SharedProjectChange{Name: &name})
		if err == nil {
			c.say("the project is called %s", p.Title)
		}
		return err
	case "note":
		if len(words) == 0 {
			return errProjectUsage
		}
		p, err := c.target(ctx, c.in)
		if err != nil {
			return err
		}
		text, had := strings.Join(words, " "), masked(p.Rules)
		if p, err = c.svc.AddSharedNote(ctx, profile, p.ID, text); err != nil {
			return err
		}
		c.say("every session of %s knows it from its next message", p.Title)
		c.sayMasked(p, had+masked(text))
		return nil
	case "rules":
		p, err := c.target(ctx, c.in)
		if err != nil {
			return err
		}
		if len(words) == 0 {
			if len(p.Notes) == 0 {
				c.say("%s has no notes", p.Title)
			}
			c.notes(p)
			return nil
		}
		rules := strings.Join(words, " ")
		if n := len(p.Notes); n > 1 && !c.yes {
			return fmt.Errorf("this replaces all %d notes of %s; \"/project note <text>\" adds one. To do it: the same command with --yes", n, p.Title)
		}
		if rules == "none" {
			rules = ""
		}
		had := masked(rules)
		if p, err = c.svc.UpdateSharedProject(ctx, profile, p.ID, store.SharedProjectChange{Rules: &rules}); err != nil {
			return err
		}
		if p.Rules == "" {
			c.say("%s has no notes now", p.Title)
		} else {
			c.say("every session of %s follows them from its next message", p.Title)
		}
		c.sayMasked(p, had)
		return nil
	case "folder":
		if len(words) != 1 {
			return errProjectUsage
		}
		folder := ""
		if words[0] != "none" {
			folder = c.path(words[0])
		}
		p, err := change(store.SharedProjectChange{Folder: &folder})
		if err == nil && p.Folder == "" {
			c.say("%s has no folder now", p.Title)
		} else if err == nil {
			c.say("the folder of %s is %s", p.Title, p.Folder)
		}
		return err
	case "add", "remove":
		if len(words) == 0 {
			return errProjectUsage
		}
		p, err := c.target(ctx, c.in)
		if err != nil {
			return err
		}
		if action == "add" {
			return c.add(ctx, p, words)
		}
		return c.remove(ctx, p, words)
	case "use", "leave":
		return c.move(ctx, action, words)
	case "delete":
		if len(words) == 0 {
			return errProjectUsage
		}
		return c.drop(ctx, strings.Join(words, " "))
	}
	return errProjectUsage
}

// masked counts the marks that stand for a secret.
func masked(text string) int { return strings.Count(text, "[REDACTED:") }

// sayMasked says that the stored notes have more masks than the text had.
func (c *projectCommand) sayMasked(p store.SharedProject, had int) {
	if masked(p.Rules) > had {
		c.say("something looked like a password or a key; it was stored as [REDACTED]")
	}
}

// notes shows the notes, one after the other.
func (c *projectCommand) notes(p store.SharedProject) {
	for i, note := range p.Notes {
		c.out = append(c.out, result.Text{Text: fmt.Sprintf("%d. %s\n", i+1, strings.ReplaceAll(note, "\n", "\n   "))})
	}
}

func wordsOr(words []string, other string) string {
	if len(words) > 0 {
		return strings.Join(words, " ")
	}
	return other
}

func quoteWord(s string) string {
	if strings.ContainsAny(s, " \"'") {
		return strconv.Quote(s)
	}
	return s
}

// path is an absolute path for a folder or file that the user named.
func (c *projectCommand) path(name string) string {
	if rest, ok := strings.CutPrefix(name, "~/"); ok {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, rest)
		}
	}
	if name == "~" {
		if home, err := os.UserHomeDir(); err == nil {
			return home
		}
	}
	if filepath.IsAbs(name) {
		return filepath.Clean(name)
	}
	return filepath.Join(c.env.Cwd, name)
}

// target finds a project by name or id, or the one of this session or folder.
func (c *projectCommand) target(ctx context.Context, name string) (store.SharedProject, error) {
	none := store.SharedProject{}
	if name == "" {
		if id := c.session(); id != "" {
			p, ok, err := c.svc.SessionSharedProject(ctx, id)
			if err != nil || ok {
				return p, err
			}
			return none, errors.New("this session is in no project; \"/project use <name>\" puts it into one")
		}
		if c.env.Runner != nil && c.env.Runner.NextProject != 0 {
			return c.svc.SharedProject(ctx, c.env.Profile.Name, c.env.Runner.NextProject)
		}
	}
	list, err := c.svc.SharedProjects(ctx, c.env.Profile.Name)
	if err != nil {
		return none, err
	}
	if name == "" {
		folder := repo.Root(c.env.Cwd)
		for _, p := range list {
			if p.Folder == folder {
				return p, nil
			}
		}
		return none, errors.New("this folder is no project yet; \"/project new <name> .\" makes one, and \"--in <name>\" names another")
	}
	var found []store.SharedProject
	for _, p := range list {
		if strconv.FormatInt(p.ID, 10) == name {
			return p, nil
		}
		if strings.EqualFold(p.Title, name) {
			found = append(found, p)
		}
	}
	switch len(found) {
	case 0:
		return none, store.ErrNoSharedProject
	case 1:
		return found[0], nil
	}
	return none, fmt.Errorf("%d projects are called %s; use the ID from /project", len(found), name)
}

// session is the open session, or "".
func (c *projectCommand) session() string {
	if c.env.CurrentSession == nil {
		return ""
	}
	return c.env.CurrentSession()
}

func (c *projectCommand) list(ctx context.Context) error {
	list, err := c.svc.SharedProjects(ctx, c.env.Profile.Name)
	if err != nil {
		return err
	}
	if len(list) == 0 {
		c.say("no project yet; \"/project new <name>\" makes one")
		return nil
	}
	current, _ := c.target(ctx, "")
	table := result.Table{Columns: []result.Column{{Header: "ID"}, {Header: "PROJECT"}, {Header: "SESSIONS"}, {Header: "FILES"}, {Header: "NOTES"}, {Header: "FOLDER"}}}
	for _, p := range list {
		name, notes, folder := sandbox.VisibleName(p.Title), "-", "-"
		if p.ID == current.ID {
			name += " (here)"
		}
		if len(p.Notes) > 0 {
			notes = strconv.Itoa(len(p.Notes))
		}
		if p.Folder != "" {
			folder = sandbox.VisibleName(p.Folder)
		}
		table.Rows = append(table.Rows, []result.Cell{{Text: strconv.FormatInt(p.ID, 10)}, {Text: name}, {Text: strconv.Itoa(p.Sessions)}, {Text: strconv.Itoa(p.Files)}, {Text: notes}, {Text: folder}})
	}
	c.out = append(c.out, table)
	return nil
}

func (c *projectCommand) show(ctx context.Context, p store.SharedProject) error {
	files, err := c.svc.SharedFiles(ctx, p.ID)
	if err != nil {
		return err
	}
	row := func(key, value string) result.KeyValue { return result.KeyValue{Key: key, Value: value} }
	rows := []result.KeyValue{row("project", p.Title), row("sessions", strconv.Itoa(p.Sessions))}
	if p.Folder != "" {
		rows = append(rows, row("folder", sandbox.VisibleName(p.Folder)))
	}
	if len(p.RemoteHosts) > 0 {
		rows = append(rows, row("files may go to", strings.Join(p.RemoteHosts, ", ")))
	}
	used, err := c.used(ctx, p.ID)
	if err != nil {
		return err
	}
	c.out = append(c.out, result.KeyValues{Rows: append(rows, row("files, last 7 days", used))})
	if p.Rules != "" {
		c.out = append(c.out, result.Heading{Text: "notes"})
		c.notes(p)
	}
	if len(files) > 0 {
		table := result.Table{Columns: []result.Column{{Header: "FILE"}, {Header: "KIND"}, {Header: "SIZE"}}}
		for _, f := range files {
			kind := f.Kind
			if f.FromPDF() {
				kind = "text of a PDF"
			}
			table.Rows = append(table.Rows, []result.Cell{{Text: f.Name}, {Text: kind}, {Text: fileSize(f.Size)}})
		}
		c.out = append(c.out, table)
	}
	return nil
}

func fileSize(n int) string {
	switch {
	case n < 1<<10:
		return fmt.Sprintf("%d B", n)
	case n < 1<<20:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
}

// used says what the shared files took in the calls of the last 7 days, at the
// prices of today.
func (c *projectCommand) used(ctx context.Context, project int64) (string, error) {
	now := time.Now()
	rows, err := c.env.Mem.Service().Usage(ctx, c.env.Profile.Name, []store.UsageDay{{Day: "week", From: now.AddDate(0, 0, -7), To: now.Add(time.Minute)}})
	if err != nil {
		return "", err
	}
	shared, input, cost, unknown := 0, 0, 0.0, false
	for _, u := range rows {
		if u.ProjectID != project {
			continue
		}
		input += u.InputTokens
		shared += u.SharedTokens
		m, ok := c.env.Profile.ModelFor(u.Model, u.Endpoint)
		if ok && !m.Remote() || u.SharedTokens == 0 || u.InputTokens == 0 {
			continue
		}
		usd, priced := turn.ModelPricing(m).Cost(u.InputTokens, u.CachedTokens, 0)
		cost += usd * float64(u.SharedTokens) / float64(u.InputTokens)
		unknown = unknown || !ok || !priced
	}
	if shared == 0 {
		return "not used", nil
	}
	text := fmt.Sprintf("about %d of %d input tokens", shared, input)
	if cost > 0 {
		text += fmt.Sprintf(", $%.4f", cost)
	}
	if unknown {
		text += ", some without a known price"
	}
	return text, nil
}

func (c *projectCommand) add(ctx context.Context, p store.SharedProject, names []string) error {
	var failed error
	for _, name := range names {
		data, err := readForSharing(c.path(name))
		if err == nil {
			var f store.SharedFile
			if f, err = c.svc.SaveSharedFile(ctx, p.ID, filepath.Base(c.path(name)), data); err == nil {
				what := ""
				if f.FromPDF() {
					what = "the text of "
				}
				c.say("shared %s%s (%s) with every session of %s", what, f.Name, fileSize(f.Size), p.Title)
				continue
			}
		}
		text := session.ProjectErrorText(err)
		if text == "" {
			text = err.Error()
		}
		failed = fmt.Errorf("%s: %s", name, text)
		c.out = append(c.out, result.Error{Text: failed.Error()})
	}
	if failed != nil {
		return errors.New("not every file was shared")
	}
	return nil
}

func readForSharing(path string) ([]byte, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return nil, errors.New("there is no such file")
	}
	if !fi.Mode().IsRegular() {
		return nil, errors.New("this is no file")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, errors.New("it cannot be read")
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, session.MaxSharedFile+1))
}

func (c *projectCommand) remove(ctx context.Context, p store.SharedProject, names []string) error {
	files, err := c.svc.SharedFiles(ctx, p.ID)
	if err != nil {
		return err
	}
	for _, name := range names {
		found := false
		for _, f := range files {
			if strings.EqualFold(f.Name, name) {
				if err := c.svc.DeleteSharedFile(ctx, p.ID, f.ID); err != nil {
					return err
				}
				found = true
				c.say("removed %s; your own copy of it is untouched", f.Name)
			}
		}
		if !found {
			return fmt.Errorf("%s has no shared file %s", p.Title, name)
		}
	}
	return nil
}

// move puts a session into a project or takes it out.
func (c *projectCommand) move(ctx context.Context, action string, words []string) error {
	var to *int64
	title := ""
	if action == "use" {
		if len(words) == 0 {
			return errProjectUsage
		}
		p, err := c.target(ctx, words[0])
		if err != nil {
			return err
		}
		to, title, words = &p.ID, p.Title, words[1:]
	}
	if len(words) > 1 {
		return errProjectUsage
	}
	id := c.session()
	if len(words) == 1 {
		var err error
		if id, err = c.numbered(ctx, words[0]); err != nil {
			return err
		}
	}
	if id == "" {
		if c.env.Runner == nil || c.env.CurrentSession == nil {
			return errors.New("no session is open; add its number from /history")
		}
		// The first message makes the session.
		c.env.Runner.NextProject = 0
		if to != nil {
			c.env.Runner.NextProject = *to
			c.say("the next session is in %s", title)
		} else {
			c.say("the next session is in the project of its folder")
		}
		return nil
	}
	if err := c.svc.SetSessionSharedProject(ctx, c.env.Profile.Name, id, to); err != nil {
		return err
	}
	if to != nil {
		c.say("the session is in %s now", title)
	} else if p, ok, err := c.svc.SessionSharedProject(ctx, id); err == nil && ok {
		c.say("the session is back in the project of its folder: %s", p.Title)
	} else {
		c.say("the session is in no project now")
	}
	return nil
}

// numbered finds a session by its number in /history or by its id.
func (c *projectCommand) numbered(ctx context.Context, arg string) (string, error) {
	n, err := strconv.Atoi(arg)
	if err != nil {
		return arg, nil
	}
	if n < 1 || n > 50 {
		return "", store.ErrSessionNotFound
	}
	rows, err := c.env.Mem.Service().NumberedSessions(ctx, c.env.Profile.Name, projectIDOf(ctx, c.env), c.env.Cwd, n, false)
	if err != nil {
		return "", err
	}
	if len(rows) < n {
		return "", store.ErrSessionNotFound
	}
	return rows[n-1].ID, nil
}

func (c *projectCommand) drop(ctx context.Context, name string) error {
	p, err := c.target(ctx, name)
	if err != nil {
		return err
	}
	if !c.yes && (p.Files > 0 || p.Rules != "") {
		return fmt.Errorf("this deletes %d shared files and the notes of %s; its %d sessions stay. To do it: /project delete %s --yes",
			p.Files, p.Title, p.Sessions, quoteWord(p.Title))
	}
	if err := c.svc.DeleteSharedProject(ctx, c.env.Profile.Name, p.ID); err != nil {
		return err
	}
	if c.env.Runner != nil && c.env.Runner.NextProject == p.ID {
		c.env.Runner.NextProject = 0
	}
	c.say("deleted %s; its sessions stay", p.Title)
	return nil
}

func projectTree(env *Env) []Choice {
	names := func() []Choice {
		if env == nil || env.Mem == nil {
			return nil
		}
		svc, err := session.Projects(env.Mem.Service())
		if err != nil {
			return nil
		}
		list, err := svc.SharedProjects(context.Background(), env.Profile.Name)
		if err != nil {
			return nil
		}
		var out []Choice
		for _, p := range list {
			out = append(out, Choice{Value: quoteWord(p.Title), Description: fmt.Sprintf("%d sessions, %d files", p.Sessions, p.Files), Terminal: true})
		}
		return out
	}
	text := func(placeholder string) []Choice {
		return []Choice{{Terminal: true, FreeText: &FreeText{Placeholder: placeholder}}}
	}
	return []Choice{
		{Value: "show", Description: "files, notes and what they cost", Terminal: true, Dynamic: names},
		{Value: "new", Description: "make a project", Next: text("<name> [folder]")},
		{Value: "use", Description: "put this session into a project", Dynamic: names},
		{Value: "leave", Description: "take this session out again", Terminal: true},
		{Value: "add", Description: "share files with every session", Next: text("<file> ...")},
		{Value: "remove", Description: "stop sharing files", Next: text("<file name> ...")},
		{Value: "note", Description: "add a note that every session gets", Next: text("<text>")},
		{Value: "rules", Description: "show the notes, or replace them all", Terminal: true, Next: text("<text>, or none")},
		{Value: "rename", Description: "give the project another name", Next: text("<new name>")},
		{Value: "folder", Description: "set the folder of the project", Next: text("<folder>, or none")},
		{Value: "delete", Description: "delete the files and notes, not the sessions", Dynamic: names},
	}
}
