package turn

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/apps"
	"github.com/SniksaX/Konsolai/internal/intent"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/repo"
	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// startsApps reports whether this turn offers start_app: where somebody can
// answer and the process stays after the turn.
func (r *Runner) startsApps(req Request, dec *intent.Decision, conf agent.Confirmer) bool {
	return r.Apps != nil && (dec.Intent == intent.Act || dec.Intent == intent.Build) && (!req.Yes || req.Attended) && agent.CanAsk(conf)
}

// startOf is the start command that the row of a turn gets: only one whose
// changes are in the project.
func startOf(cfg agent.Config, runErr error) *tools.StartCommand {
	st := cfg.Stats
	if cfg.TryFirst && st.Outcome != "kept" && st.Outcome != "no changes" || !cfg.TryFirst && runErr != nil {
		return nil
	}
	return st.Start
}

// StoredStart is how the app of the session's last turn can be started. ok is
// false when that turn named no command, or when its changes were undone.
func StoredStart(ctx context.Context, svc session.Service, sessionID string) (start tools.StartCommand, ok bool) {
	if svc == nil || sessionID == "" {
		return start, false
	}
	msgs, err := svc.LoadMessages(ctx, sessionID)
	if err != nil {
		return start, false
	}
	acts, err := svc.ListActions(ctx, sessionID)
	if err != nil {
		return start, false
	}
	from := 0
	for _, m := range msgs {
		if m.Role == "user" {
			from = m.Seq
		}
	}
	kept := 0
	for _, a := range acts {
		if from == 0 || a.Seq <= from || a.Tool != store.FlowTool {
			continue
		}
		var row struct {
			Start *tools.StartCommand `json:"start"`
			Kept  int                 `json:"kept"`
		}
		if json.Unmarshal(a.Args, &row) != nil {
			continue
		}
		// Work that was brought back has a second row, and that one counts.
		if ok = row.Start != nil && row.Start.Command != ""; ok {
			start, kept = *row.Start, row.Kept
		}
	}
	if !ok || kept == 0 {
		return start, ok
	}
	changes, err := svc.ListFileChanges(ctx, sessionID)
	if err != nil {
		return start, false
	}
	for _, c := range changes {
		if c.Seq > from {
			return start, true
		}
	}
	return start, false
}

// runStartApp is the turn of the button "Start it". No model is called: the user
// is asked about the stored command, and the app starts after a yes.
func (r *Runner) runStartApp(ctx context.Context, req Request, cwd string) Result {
	res := Result{SessionID: req.SessionID}
	mem := r.mem()
	if !req.KeepOpen {
		defer func() { endPrecreatedSession(ctx, mem, req.SessionID, res.ExitCode) }()
	}
	fail := func(reason string) Result {
		res.ExitCode, res.Reason = 1, reason
		return res
	}
	start, ok := StoredStart(ctx, mem.Service(), req.SessionID)
	stored := start
	button := ok
	sg, err := safety.NewAt(repo.Root(cwd), cwd)
	if err != nil {
		return fail(err.Error())
	}
	if req.StartAgain != "" || req.StartDev != "" {
		var spec apps.Spec
		if req.StartDev != "" {
			spec, ok = r.Apps.Dev(req.StartDev)
		} else {
			spec, ok = r.Apps.Again(req.StartAgain)
		}
		ok = ok && spec.Project == sg.Root()
		start = tools.StartCommand{Command: spec.Command, Port: spec.Port, Cwd: filepath.Join(spec.Project, spec.Folder)}
		if here, err := filepath.EvalSymlinks(cwd); err == nil && here == start.Cwd {
			start.Cwd = "" // the step then names no folder
		}
	}
	if !ok || r.Apps == nil {
		return fail("there is nothing to start")
	}
	sg.SetExtraDeny(r.Profile.Safety.ExtraReadDeny, r.Profile.Safety.ExtraCommandDeny)
	conf, closeConf, err := r.confirm(ctx, false)
	if err != nil {
		return fail(err.Error())
	}
	defer closeConf()
	rec := memory.NewRecorder(mem, req.SessionID, cwd)
	r.asked.to(rec)
	RecordSessionOwner(ctx, mem, req.SessionID)
	defer startSessionHeartbeat(context.WithoutCancel(ctx), mem, req.SessionID)()
	reg := tools.NewRegistry(sg, io.Discard, nil, nil, nil, tools.Options{StartApps: true, ExtraSensitive: r.Profile.Safety.ExtraSensitivePaths, Config: r.Config})
	err = agent.StartApp(ctx, agent.Config{
		Tools: reg.Named(tools.StartAppName), Confirmer: conf, Guard: sg, Apps: r.Apps,
		Recorder: rec, Sink: r.Sink, Out: r.out(), Err: r.errw(), SessionID: req.SessionID,
	}, start)
	if button {
		res.Start = &stored
	}
	switch {
	case err == nil:
	case ctx.Err() != nil || errors.Is(err, context.Canceled):
		res.ExitCode = 130
	case errors.Is(err, agent.ErrAborted):
		res.ExitCode = 3
	default:
		fmt.Fprintln(r.errw(), "konsolai:", err)
		return fail(strings.TrimPrefix(err.Error(), "agent: "))
	}
	return res
}
