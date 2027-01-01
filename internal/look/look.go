package look

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/SniksaX/Konsolai/internal/limits"
	"github.com/SniksaX/Konsolai/internal/pictures"
	"github.com/SniksaX/Konsolai/internal/sandbox"
)

const (
	// MaxTime ends a look. MaxMemory is the most that the app and the browser get
	// together: sandbox.Command.Memory, which the kernel holds. They get less when
	// the limit of all commands or the free memory leaves less. A dev server alone
	// can take 1 GB, and the page that it builds for the browser as much.
	MaxTime   = 60 * time.Second
	MaxMemory = 4 << 30
	// maxReport is the most that comes out of the box.
	maxReport = 24 << 20
	// Word is the hidden first argument that makes this program run Inside.
	Word = "__look"
	// program is the name of this program in the box.
	program = "look"
)

// Tools are the programs on the machine that a look needs: this program, and
// Chromium.
type Tools struct{ Self, Browser string }

// ready says that this program answers to Word.
var ready bool

// Main ends the program after a look when it was started for one in the box.
// Without it no turn of this program looks: a test, for example, would run
// itself again.
func Main() {
	if len(os.Args) == 3 && os.Args[1] == Word {
		os.Exit(Inside(os.Args[2], os.Stdout))
	}
	ready = true
}

// Page is the address in the app that a model named. Another computer in it
// does not count.
func Page(named string) string {
	u, err := url.Parse(strings.TrimSpace(named))
	if err != nil || len(named) > 500 {
		return ""
	}
	at := url.URL{Path: "/" + strings.TrimLeft(u.Path, "/"), RawQuery: u.RawQuery, Fragment: u.Fragment}
	if at.String() == "/" {
		return ""
	}
	return at.String()
}

// Find returns the tools. why says in plain words why nobody can look, or is "".
// chromium finds the browser.
func Find(chromium func() (string, error)) (t Tools, why string) {
	if !ready {
		return t, "this program cannot look at pages"
	}
	self, err := os.Executable()
	if err == nil {
		_, err = os.Stat(self)
	}
	if err != nil {
		return t, "Konsolai was replaced while it runs; start it again"
	}
	browser, err := chromium()
	if err != nil {
		return t, "there is no Chromium: " + err.Error()
	}
	file, err := filepath.EvalSymlinks(browser)
	if err != nil {
		return t, "the browser was not found; check KONSOLAI_CHROME"
	}
	if snap(browser) || snap(file) {
		return t, "Chromium from a snap cannot run in the sandbox; install another package or set KONSOLAI_CHROME"
	}
	if !system(file) && !ownFolder(filepath.Dir(file)) {
		// The box gets the whole folder.
		return t, "the browser does not lie in a folder of its own; set KONSOLAI_CHROME to the one in its folder"
	}
	return Tools{Self: self, Browser: browser}, ""
}

// snap reports a browser from a snap, also behind a script of the distribution.
func snap(file string) bool {
	if strings.HasPrefix(file, "/snap/") || filepath.Base(file) == "snap" {
		return true
	}
	f, err := os.Open(file)
	if err != nil {
		return false
	}
	defer f.Close()
	head := make([]byte, 4<<10)
	n, _ := f.Read(head)
	return bytes.HasPrefix(head[:n], []byte("#!")) && bytes.Contains(head[:n], []byte("/snap/"))
}

// ownFolder reports a folder that holds a Chromium and is none of the user's.
func ownFolder(dir string) bool {
	if _, err := os.Stat(filepath.Join(dir, "icudtl.dat")); err != nil {
		return false
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return false
	}
	if real, err := filepath.EvalSymlinks(home); err == nil {
		home = real
	}
	rel, err := filepath.Rel(dir, home)
	return err != nil || !filepath.IsLocal(rel) // it does not hold the home folder
}

// Command is what runs in the box, and the programs that it needs there.
func (t Tools) Command(job Job) (line string, programs map[string]string) {
	programs = map[string]string{program: t.Self}
	file := t.Browser
	if real, err := filepath.EvalSymlinks(file); err == nil {
		file = real
	}
	if job.Browser = t.Browser; !system(file) {
		// The browser needs the files next to it.
		programs["browser"] = filepath.Dir(file)
		job.Browser = sandbox.ProgramsDir + "/browser/" + filepath.Base(file)
	}
	if job.Seconds == 0 {
		job.Seconds = int(times(MaxTime, job.Slow)/time.Second) - 5
	}
	if job.Memory == 0 {
		job.Memory = MaxMemory
	}
	text, _ := json.Marshal(job)
	return "exec " + sandbox.ProgramsDir + "/" + program + " " + Word + " '" + strings.ReplaceAll(string(text), "'", `'\''`) + "'", programs
}

// times makes a limit longer. See Job.Slow.
func times(limit time.Duration, slow int) time.Duration {
	return limit * time.Duration(max(slow, 1))
}

// system says that the box shows this path anyway.
func system(p string) bool {
	return strings.HasPrefix(p, "/usr/") || strings.HasPrefix(p, "/opt/")
}

// Run runs a command in the box, without network, with MaxMemory and with its
// output.
type Run func(ctx context.Context, line string, programs map[string]string, out *Output) error

// Look looks at the app once. An error is only a stop of ctx: everything else
// is in the report.
func Look(ctx context.Context, tools Tools, job Job, run Run) (Report, error) {
	limited, stop := context.WithTimeout(ctx, times(MaxTime, job.Slow))
	defer stop()
	out := &Output{stop: stop}
	line, programs := tools.Command(job)
	err := run(limited, line, programs, out)
	var over *limits.Stop
	var room *limits.NoRoom
	switch {
	case ctx.Err() != nil:
		return Report{}, ctx.Err()
	case out.full:
		return Report{Failed: "the page gave too much"}, nil
	case errors.Is(err, context.DeadlineExceeded):
		return Report{Failed: "it took too long"}, nil
	case errors.As(err, &over):
		return Report{Failed: "the app and the browser took too much memory, " + limits.Size(over.At())}, nil
	case errors.As(err, &room):
		return Report{Failed: "too little memory is free"}, nil
	case err != nil:
		return Report{Failed: "the sandbox did not run it"}, nil
	}
	return read(out.Bytes(), job.Width), nil
}

// read checks a report. The app can have written it.
func read(text []byte, width int) Report {
	var r Report
	if err := json.Unmarshal(text, &r); err != nil {
		return Report{Failed: "the browser gave no answer"}
	}
	if r.Failed == "" && len(r.Views) == 0 || len(r.Views) > len(screensOf(width)) {
		return Report{Failed: "the browser gave no answer"}
	}
	r.Failed, r.Output = clean(r.Failed, 100), clean(r.Output, maxOutput)
	for i := range r.Views {
		v := &r.Views[i]
		v.Name, v.Width = screensOf(width)[i].name, screensOf(width)[i].width
		for j := range v.Findings {
			v.Findings[j].Note = clean(v.Findings[j].Note, 150)
		}
		v.Parts = v.Parts[:min(len(v.Parts), maxParts)]
		for j := range v.Parts {
			p := &v.Parts[j]
			p.Element, p.Name, p.Text = clean(p.Element, 40), clean(p.Name, 60), clean(p.Text, 80)
		}
		if len(v.Picture) == 0 {
			continue
		}
		info, data, err := pictures.New(v.Name+".jpg", v.Picture)
		if err != nil || info.Type != "image/jpeg" || info.Width > 2000 || info.Height > 4000 {
			v.Picture = nil
			continue
		}
		v.Picture = data
	}
	return r
}

// Output keeps what comes out of the box.
type Output struct {
	bytes.Buffer
	stop context.CancelFunc
	full bool
}

func (o *Output) Write(p []byte) (int, error) {
	if o.full || o.Len()+len(p) > maxReport {
		o.full = true
		o.stop()
		return len(p), nil
	}
	return o.Buffer.Write(p)
}
