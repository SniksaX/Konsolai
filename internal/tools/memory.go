package tools

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path/filepath"
	"sync"

	"github.com/SniksaX/Konsolai/internal/limits"
	"github.com/SniksaX/Konsolai/internal/redact"
	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/sandbox"
)

// stoppedCode is the exit code of a command that the memory limit stopped, as a
// shell says it after SIGKILL.
const stoppedCode = 137

func (t *shellTool) memory() *limits.Group {
	if t.limits != nil {
		return t.limits
	}
	return limits.Shared()
}

// limited is the result of a command that the memory limit stopped, or that did
// not start for want of memory. ok is false for any other error. live gets the
// text for the user.
func (a *shellAction) limited(err error, live io.Writer, output string, hidden int) (r Result, ok bool) {
	var why limits.Limited
	if !errors.As(err, &why) {
		return r, false
	}
	fmt.Fprintln(live, why.Error())
	r = Result{Output: why.Model(), IsError: true, Meta: limits.NotStartedMeta + "too little free memory", HiddenLines: hidden, ErrorLine: why.Error()}
	var stop *limits.Stop
	if !errors.As(err, &stop) {
		return r, true
	}
	code := stoppedCode
	r.ExitCode, r.Meta = &code, limits.StoppedMeta+limits.Size(min(stop.Limit, max(stop.Used, 0)))
	if errors.Is(err, sandbox.ErrDrafts) {
		r.Dropped = true
		r.Output += " It would also have overwritten files that wait in the sandbox, so nothing it wrote was taken."
	}
	a.noteStop()
	r.Output += fmt.Sprintf("\nexit_code: %d\n%s", code, redact.String(output))
	return r, true
}

// A script that ran into the limit twice in a session does not run again before
// a file has changed: nothing says that it would end differently.
const mostStops = 2

type scriptStops struct {
	count int
	files []string
	// state is the project after the last stop, or "" when something changed the
	// script since.
	state string
}

// stopped has the scripts of each session of this process.
var stopped = struct {
	sync.Mutex
	sessions map[string]map[string]*scriptStops
}{sessions: map[string]map[string]*scriptStops{}}

func (a *shellAction) noteStop() {
	if a.guard == nil {
		return
	}
	state := a.projectState()
	stopped.Lock()
	defer stopped.Unlock()
	scripts := stopped.sessions[a.session]
	if scripts == nil {
		scripts = map[string]*scriptStops{}
		stopped.sessions[a.session] = scripts
	}
	script := safety.ReadScript(a.cmd, a.cwd)
	s := scripts[script.Key]
	if s == nil {
		s = &scriptStops{files: script.Files}
		scripts[script.Key] = s
	}
	s.count++
	s.state = state
}

// refuseThird refuses a script that the limit stopped twice, as long as nothing
// changed since.
func (a *shellAction) refuseThird() error {
	if a.guard == nil {
		return nil
	}
	key := safety.ReadScript(a.cmd, a.cwd).Key
	stopped.Lock()
	state := ""
	if s := stopped.sessions[a.session][key]; s != nil && s.count >= mostStops {
		state = s.state
	}
	stopped.Unlock()
	if state == "" || state != a.projectState() {
		return nil
	}
	return errors.New("run_shell: refused: this script was stopped twice because it used too much memory, and no file of the project changed since, so it would do the same again. " +
		"Look for an endless loop or a list that keeps growing, in the script and in the code that it calls. It may run again after you changed a file with write_file, edit_file or a command")
}

// noteWrite lets a script run again when this command can have changed it. The
// state of the project does not show the scratch folder.
func (a *shellAction) noteWrite() {
	if a.kind == ReadOnly || a.guard == nil {
		return
	}
	stopped.Lock()
	defer stopped.Unlock()
	if len(stopped.sessions[a.session]) == 0 {
		return
	}
	own := safety.ReadScript(a.cmd, a.cwd).Key
	for key, s := range stopped.sessions[a.session] {
		for _, f := range s.files {
			if key != own && safety.MayWrite(a.cmd, f) {
				s.state = ""
			}
		}
	}
}

// projectState changes when a file of the project changes, also one that waits
// in the sandbox.
func (a *shellAction) projectState() string {
	const most = 50_000 // files
	sum, n := sha256.New(), 0
	root := a.guard.Root()
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "node_modules", ".venv", "venv", "__pycache__":
				return fs.SkipDir
			}
			return nil
		}
		if n++; n > most {
			return fs.SkipAll
		}
		if fi, err := d.Info(); err == nil {
			fmt.Fprintf(sum, "%s\x00%d\x00%d\n", p, fi.Size(), fi.ModTime().UnixNano())
		}
		return nil
	})
	if !a.box.Off() {
		if c, err := a.box.Changes(context.Background()); err == nil && len(c.List) > 0 {
			fmt.Fprintf(sum, "%s", c.Mark)
		}
	}
	return hex.EncodeToString(sum.Sum(nil))
}
