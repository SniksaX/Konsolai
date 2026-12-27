package look

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"time"

	"github.com/SniksaX/Konsolai/internal/limits"
	"github.com/SniksaX/Konsolai/internal/pictures"
	"github.com/SniksaX/Konsolai/internal/sandbox"
)

const (
	// MaxTime and MaxMemory end a look.
	MaxTime   = 60 * time.Second
	MaxMemory = 1536 << 20
	// maxReport is the most that comes out of the box.
	maxReport = 12 << 20
	// Word is the hidden first argument that makes this program run Inside.
	Word = "__look"
)

// Tools are the programs on the machine that a look needs: this program, and
// Chromium.
type Tools struct{ Self, Browser string }

// Command is what runs in the box. browser is where the browser lies there.
func (t Tools) Command(job Job) (line string, programs map[string]string) {
	programs = map[string]string{"look": t.Self}
	if job.Browser = t.Browser; !system(t.Browser) {
		file := t.Browser
		if real, err := filepath.EvalSymlinks(file); err == nil {
			file = real
		}
		// The browser needs the files next to it.
		programs["browser"] = filepath.Dir(file)
		job.Browser = sandbox.ProgramsDir + "/browser/" + filepath.Base(file)
	}
	if job.Seconds == 0 {
		job.Seconds = int(MaxTime/time.Second) - 5
	}
	if job.Memory == 0 {
		job.Memory = MaxMemory
	}
	text, _ := json.Marshal(job)
	return "exec " + sandbox.ProgramsDir + "/look " + Word + " '" + strings.ReplaceAll(string(text), "'", `'\''`) + "'", programs
}

// system says that the box shows this path anyway.
func system(p string) bool {
	return strings.HasPrefix(p, "/usr/") || strings.HasPrefix(p, "/opt/")
}

// Run runs a command in the box with its output.
type Run func(ctx context.Context, line string, programs map[string]string, out *Output) (sandbox.Outcome, error)

// Look looks at the app once.
func Look(ctx context.Context, tools Tools, job Job, run Run) (Report, error) {
	limited, stop := context.WithTimeout(ctx, MaxTime)
	defer stop()
	out := &Output{stop: stop}
	line, programs := tools.Command(job)
	_, err := run(limited, line, programs, out)
	var short limits.Limited
	switch {
	case ctx.Err() != nil:
		return Report{}, ctx.Err()
	case out.full:
		return Report{Failed: "the page gave too much"}, nil
	case errors.Is(err, context.DeadlineExceeded):
		return Report{Failed: "it took too long"}, nil
	case errors.As(err, &short):
		return Report{Failed: "too little memory is free"}, nil
	case err != nil:
		return Report{}, err
	}
	return read(out.Bytes())
}

// read checks a report. The app can have written it.
func read(text []byte) (Report, error) {
	var r Report
	if err := json.Unmarshal(text, &r); err != nil {
		return Report{Failed: "the browser gave no answer"}, nil
	}
	if r.Failed == "" && len(r.Views) == 0 || len(r.Views) > 2 {
		return Report{Failed: "the browser gave no answer"}, nil
	}
	r.Failed = clean(r.Failed, 100)
	for i := range r.Views {
		v := &r.Views[i]
		v.Name, v.Width = screens[i].name, screens[i].width
		for j := range v.Findings {
			v.Findings[j].Note = clean(v.Findings[j].Note, 150)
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
	return r, nil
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
