package web

import (
	"context"
	"encoding/json"
	"io"
	"net/http"

	"github.com/SniksaX/Konsolai/internal/commands"
	"github.com/SniksaX/Konsolai/internal/result"
)

// Command class names on the page wire. The strings are part of the API
// contract: class is exactly one of these and runnable is true only for data.
const (
	// CommandClassData is a command whose RunResult produces a neutral
	// result.Result, so the page can render it and can run it.
	CommandClassData = "data"
	// CommandClassInteractive is a command that asks through the interactor or
	// runs a turn; the page lists it but never runs it.
	CommandClassInteractive = "interactive"
	// CommandClassTerminalOnly is a ReplOnly command (screen, loop or process
	// state); the page lists it but never runs it.
	CommandClassTerminalOnly = "terminal_only"
)

// CommandsOptions wires the page command API to the same registry the terminal
// dispatches. Env builds one command Env per request; the entry point must give
// it io.Discard writers and a non-interactive refusing interactor so a command
// question is auto-refused instead of blocking or reading a terminal.
type CommandsOptions struct {
	Registry *commands.Registry
	Env      func(ctx context.Context) *commands.Env
}

// commandRoutes registers the page command API. activeTurn reports whether a
// turn is running (the run endpoint is idle-only because data commands mutate
// the session store). The phase-2 glue calls this from Server.routes, so both
// routes stay behind the token/cookie, Host/Origin and CSP middleware. When
// opts is nil both routes answer 501, the historical "commands not wired"
// contract.
func commandRoutes(mux *http.ServeMux, opts *CommandsOptions, activeTurn func() bool) {
	api := &commandAPI{opts: opts, activeTurn: activeTurn}
	mux.HandleFunc("GET /api/commands", api.list)
	mux.HandleFunc("POST /api/commands/run", api.run)
	// Wrong methods answer the standard JSON error instead of the mux's text
	// 405: the page always reads a JSON body.
	mux.HandleFunc("/api/commands", commandMethodNotAllowed)
	mux.HandleFunc("/api/commands/run", commandMethodNotAllowed)
}

// commandAPI serves the two command routes.
type commandAPI struct {
	opts       *CommandsOptions
	activeTurn func() bool
}

// commandRow is one row of GET /api/commands.
type commandRow struct {
	Name      string `json:"name"`
	Summary   string `json:"summary"`
	ArgsUsage string `json:"args_usage"`
	Class     string `json:"class"`
	Runnable  bool   `json:"runnable"`
}

// commandClass classifies one registry command. It matches the documented
// 18 data / 9 interactive / 10 terminal-only split: a mixed-by-arguments
// command (UseResult set, e.g. /set) is interactive, never runnable data.
func commandClass(c commands.Command) string {
	switch {
	case c.ReplOnly:
		return CommandClassTerminalOnly
	case c.RunResult == nil || c.UseResult != nil:
		return CommandClassInteractive
	default:
		return CommandClassData
	}
}

// list answers GET /api/commands with every registered command and its class.
func (a *commandAPI) list(w http.ResponseWriter, r *http.Request) {
	reg, ok := a.registry(w)
	if !ok {
		return
	}
	all := reg.All()
	rows := make([]commandRow, 0, len(all))
	for _, c := range all {
		class := commandClass(c)
		rows = append(rows, commandRow{
			Name: c.Name, Summary: c.Summary, ArgsUsage: c.Usage,
			Class: class, Runnable: class == CommandClassData,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"commands": rows})
}

// runResponse is the success body of POST /api/commands/run. Result is the
// version-1 internal/result payload (items carry versioned envelopes).
type runResponse struct {
	Command  string          `json:"command"`
	Result   json.RawMessage `json:"result"`
	ExitCode int             `json:"exit_code"`
}

// run answers POST /api/commands/run. Only Data-class RunResult functions are
// ever called: no shell, tool or model path is reachable from this route.
func (a *commandAPI) run(w http.ResponseWriter, r *http.Request) {
	reg, ok := a.registry(w)
	if !ok {
		return
	}
	if a.opts.Env == nil {
		writeError(w, http.StatusNotImplemented, "internal", "commands are not wired in this adapter yet")
		return
	}
	var req struct {
		Name string   `json:"name"`
		Args []string `json:"args"`
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes+1))
	if err := dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid command request")
		return
	}
	if a.activeTurn != nil && a.activeTurn() {
		writeError(w, http.StatusConflict, "busy", "a turn is active in this process; stop it before running a command")
		return
	}
	cmd := reg.Lookup(req.Name)
	if cmd == nil {
		writeError(w, http.StatusBadRequest, "bad_request", "unknown command")
		return
	}
	if commandClass(*cmd) != CommandClassData {
		writeError(w, http.StatusForbidden, "forbidden", "command is not runnable from the web page")
		return
	}
	env := a.opts.Env(r.Context())
	if env == nil {
		writeError(w, http.StatusNotImplemented, "internal", "commands are not wired in this adapter yet")
		return
	}
	res, err := cmd.RunResult(r.Context(), env, req.Args)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "command failed")
		return
	}
	payload, err := result.Marshal(res)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "command failed")
		return
	}
	writeJSON(w, http.StatusOK, runResponse{Command: cmd.Name, Result: payload, ExitCode: res.ExitCode})
}

// registry returns the command registry or answers 501 when the command
// surface is not wired in this adapter.
func (a *commandAPI) registry(w http.ResponseWriter) (*commands.Registry, bool) {
	if a == nil || a.opts == nil || a.opts.Registry == nil {
		writeError(w, http.StatusNotImplemented, "internal", "commands are not wired in this adapter yet")
		return nil, false
	}
	return a.opts.Registry, true
}

// commandMethodNotAllowed answers every non-GET/POST method with the standard
// JSON error.
func commandMethodNotAllowed(w http.ResponseWriter, r *http.Request) {
	writeError(w, http.StatusMethodNotAllowed, "bad_request", "method not allowed")
}
