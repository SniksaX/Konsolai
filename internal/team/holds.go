package team

import (
	"encoding/json"
	"fmt"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// Teams of one project work on copies. The first one that writes a file holds it, and the
// others can only read it until the user kept or refused that work. So nobody finds out at
// the end that two teams made the same page.

// pauseHolds is how long a paused run still holds its files. After that another team may
// take them, and the run brings both versions together when it goes on, as before.
const pauseHolds = time.Hour

// shared are files that many jobs add a line to. They are not held: line by line they come
// together well at the end.
var shared = map[string]bool{".gitignore": true, "package.json": true, "package-lock.json": true, "npm-shrinkwrap.json": true, "yarn.lock": true,
	"pnpm-lock.yaml": true, "bun.lock": true, "go.mod": true, "go.sum": true, "requirements.txt": true, "pyproject.toml": true, "uv.lock": true,
	"poetry.lock": true, "Cargo.toml": true, "Cargo.lock": true, "composer.json": true, "composer.lock": true}

// holder is a run that holds files of its project.
type holder struct {
	team    string
	project string
	files   map[string]bool
	// paused is when the run paused, or zero.
	paused time.Time
}

// holds are the runs of this process, by their folder.
var holds = struct {
	sync.Mutex
	runs map[string]*holder
}{runs: map[string]*holder{}}

// hold lets a run hold files from now on. It begins with those that it changed before.
func hold(dir, project, team string, files []string) {
	if project == "" {
		return
	}
	holds.Lock()
	h := holds.runs[dir]
	if h == nil {
		h = &holder{files: map[string]bool{}}
		holds.runs[dir] = h
	}
	h.team, h.project, h.paused = team, filepath.Clean(project), time.Time{}
	holds.Unlock()
	for _, rel := range files {
		take(dir, rel)
	}
}

// letGo frees the files of a run that is over. One that only paused keeps them for a while.
func letGo(dir string, over bool) {
	holds.Lock()
	defer holds.Unlock()
	if over {
		delete(holds.runs, dir)
	} else if h := holds.runs[dir]; h != nil {
		h.paused = time.Now()
	}
}

// take gives a file to a run, or returns the team that holds it.
func take(dir, rel string) (other string) {
	rel = path.Clean(filepath.ToSlash(rel))
	if shared[path.Base(rel)] || safety.InScratch(rel) {
		return ""
	}
	holds.Lock()
	defer holds.Unlock()
	mine := holds.runs[dir]
	if mine == nil {
		return ""
	}
	for d, h := range holds.runs {
		if d != dir && h.project == mine.project && h.files[rel] && !h.gone() {
			return h.team
		}
	}
	mine.files[rel] = true
	return ""
}

func (h *holder) gone() bool { return !h.paused.IsZero() && time.Since(h.paused) > pauseHolds }

// Held are the files that a run holds now.
func Held(dir string) []string {
	holds.Lock()
	defer holds.Unlock()
	if h := holds.runs[dir]; h != nil && !h.gone() {
		return slices.Sorted(maps.Keys(h.files))
	}
	return nil
}

// heldByOthers says to the lead which files it has to plan around, or "".
func (t *Team) heldByOthers() string {
	holds.Lock()
	defer holds.Unlock()
	mine := holds.runs[t.o.Dir]
	if mine == nil {
		return ""
	}
	var out []string
	for d, h := range holds.runs {
		if d != t.o.Dir && h.project == mine.project && len(h.files) > 0 && !h.gone() {
			out = append(out, fmt.Sprintf("%q has %s", h.team, Names(slices.Sorted(maps.Keys(h.files)), 30)))
		}
	}
	if len(out) == 0 {
		return ""
	}
	slices.Sort(out)
	return "Other teams work in this project now. Nobody in your team can write their files, only read what the project has: " + strings.Join(out, "; ") +
		". Plan with other files or a folder of your own. When the job needs one of these files, tell the user that it has to wait for that team."
}

// Names lists quoted names, and says how many more there are.
func Names(names []string, most int) string {
	var out []string
	for _, n := range names[:min(len(names), most)] {
		out = append(out, fmt.Sprintf("%q", n))
	}
	if more := len(names) - most; more > 0 {
		out = append(out, fmt.Sprintf("%d more", more))
	}
	return strings.Join(out, ", ")
}

// heldTool refuses to write a file that another team holds.
type heldTool struct {
	tools.Tool
	guard *safety.Guard
	dir   string
}

func (h heldTool) Prepare(raw string) (tools.Action, error) {
	a, err := h.Tool.Prepare(raw)
	if err != nil {
		return nil, err
	}
	var args struct {
		Path string `json:"path"`
	}
	_ = json.Unmarshal([]byte(raw), &args)
	abs, err := h.guard.ResolveReadDir(strings.TrimSpace(args.Path))
	if err != nil {
		return a, nil // the tool itself knew what to do with it
	}
	rel, err := filepath.Rel(h.guard.Root(), abs)
	if err != nil || !filepath.IsLocal(rel) {
		return a, nil
	}
	if other := take(h.dir, rel); other != "" {
		return nil, fmt.Errorf("%s: refused: %s", h.Spec().Function.Name, heldText(rel, other))
	}
	return a, nil
}

func heldText(rel, other string) string {
	return fmt.Sprintf("the team %q works on %s. You can read it, and nobody else writes it before the user kept or refused the work of that team. Write another file, or say what you need from that team", other, rel)
}
