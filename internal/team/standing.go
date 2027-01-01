package team

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/SniksaX/Konsolai/internal/llm"
)

// Standing says in words where a run is: who does what, what is done, what waits and what
// went wrong. Much of it was written by models, so the reader gets it as data. doing is the
// last step of each worker, and held are the files of the run.
func (b Board) Standing(now time.Time, doing map[string]string, held []string) string {
	title, tasks := map[string]string{}, map[string]string{}
	for _, m := range b.Members {
		title[m.Name] = m.Title
	}
	for _, k := range b.Tasks {
		tasks[k.ID] = k.Title
	}
	var works, waits, done, wrong, out []string
	for _, k := range b.Tasks {
		who := title[k.Worker]
		if who == "" {
			who = k.Worker
		}
		line := fmt.Sprintf("%s: %s", who, k.Title)
		switch k.Status {
		case Working:
			if n := len(k.Spans); n > 0 {
				line += ", for " + minutes(now.Sub(k.Spans[n-1].From))
			}
			if step := doing[k.Worker]; step != "" {
				line += ", last step: " + step
			}
			works = append(works, line)
		case Done, Joined:
			done = append(done, line)
		case Failed, Blocked, Stopped:
			if k.Why != "" {
				line += " (" + k.Why + ")"
			}
			wrong = append(wrong, line)
		default:
			var needs []string
			for _, n := range k.Needs {
				if !slices.ContainsFunc(b.Tasks, func(o BoardTask) bool { return o.ID == n && o.Status == Joined }) {
					needs = append(needs, tasks[n])
				}
			}
			if len(needs) > 0 {
				line += ", after: " + strings.Join(needs, ", ")
			}
			waits = append(waits, line)
		}
	}
	if len(works) == 0 && b.Line.State == RunWorks {
		step := "The lead itself is at work"
		if doing[leadName] != "" {
			step += ", last step: " + doing[leadName]
		}
		out = append(out, step)
	}
	for _, part := range []struct {
		name string
		rows []string
	}{{"Works now", works}, {"Done", done}, {"Waits", waits}, {"Did not work", wrong}} {
		if len(part.rows) > 0 {
			out = append(out, part.name+":\n- "+strings.Join(part.rows, "\n- "))
		}
	}
	if len(b.Tasks) == 0 {
		out = append(out, "No task was given to a worker yet.")
	}
	if len(held) > 0 {
		out = append(out, "Files that it writes, and no other team can: "+Names(held, 20))
	}
	if b.Look != "" {
		out = append(out, b.Look)
	}
	return strings.Join(out, "\n")
}

func minutes(d time.Duration) string {
	if d < time.Minute {
		return fmt.Sprintf("%d seconds", max(int(d.Seconds()), 0))
	}
	if d < 2*time.Minute {
		return "1 minute"
	}
	return fmt.Sprintf("%d minutes", int(d.Minutes()))
}

// Now is the board of a run, the last step of everybody who works, and whether somebody in
// it read text of a stranger.
func (t *Team) Now() (b Board, doing map[string]string, strangers bool) {
	b, doing = t.Board(), map[string]string{}
	for _, m := range b.Members {
		if m.State == "working" {
			doing[m.Name] = lastStep(Talk(t.o.Dir, m.Name))
		}
	}
	for _, yes := range t.Snapshot().Strangers {
		strangers = strangers || yes
	}
	return b, doing, strangers
}

// lastStep is what a member said about its last call, or the tool and its file.
func lastStep(talk []llm.Message) string {
	for _, m := range slices.Backward(talk) {
		if len(m.ToolCalls) == 0 {
			continue
		}
		call := m.ToolCalls[len(m.ToolCalls)-1].Function
		var args struct {
			Description string `json:"description"`
			Path        string `json:"path"`
		}
		_ = json.Unmarshal([]byte(call.Arguments), &args)
		switch {
		case strings.TrimSpace(args.Description) != "":
			return clip(strings.Join(strings.Fields(args.Description), " "), 120)
		case args.Path != "":
			return clip(call.Name+" "+args.Path, 120)
		}
		return call.Name
	}
	return ""
}
