// Package apps keeps the apps that the user let Konsolai start on this machine:
// one for each project, until somebody stops it or Konsolai ends. It asks
// nothing; the caller has the user's yes.
package apps

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/SniksaX/Konsolai/internal/limits"
	"github.com/SniksaX/Konsolai/internal/redact"
	"github.com/SniksaX/Konsolai/internal/sandbox"
)

// StopGrace is how long an app has to end after SIGTERM.
const StopGrace = 5 * time.Second

const (
	// startWait is how long a start waits for the port.
	startWait = 10 * time.Second
	pollEvery = 100 * time.Millisecond
	// latePoll is how often a port is tried after startWait: a slow app still
	// gets its address.
	latePoll = time.Second
)

// The states of an app.
const (
	Starting = "starting"
	Running  = "running"
	Ended    = "ended"
)

// ErrClosed says that Konsolai is ending.
var ErrClosed = errors.New("Konsolai is ending")

// App is what the frontends show of one app.
type App struct {
	ID        string `json:"id"`
	SessionID string `json:"session_id"`
	// Project is the root folder of the project, and Name its last part.
	Project string `json:"project"`
	Name    string `json:"name"`
	Command string `json:"command"`
	// Folder is where the command runs, relative to Project.
	Folder string `json:"folder"`
	Port   int    `json:"port"`
	// URL is set once the port answered.
	URL      string `json:"url"`
	State    string `json:"state"`
	ExitCode *int   `json:"exit_code"`
	// Reason says why Konsolai ended the app itself, at the memory limit.
	Reason    string       `json:"reason,omitempty"`
	Stop      *limits.Stop `json:"-"`
	StartedAt time.Time    `json:"started_at"`
}

// Spec is one app to start.
type Spec struct {
	SessionID string
	Project   string
	Folder    string
	Command   string
	// Port is where the app answers, or 0 when only its output says it.
	Port int
	Env  []string
	// Replaces is the id of the running app that the user agreed to stop, or "".
	Replaces string
}

// Manager holds the apps of this process.
type Manager struct {
	// Limits keeps the memory of the apps in bounds. nil is the group of the
	// process.
	Limits *limits.Group

	mu     sync.Mutex
	apps   map[string]*process // by project
	closed bool
	// onLimit hears of an app that was stopped at the limit after its start.
	onLimit func(App)
	// startWait and latePoll are the constants; tests make them short.
	startWait, latePoll time.Duration
}

// New returns a manager without apps. The caller ends it with Close.
func New() *Manager {
	return &Manager{apps: map[string]*process{}, startWait: startWait, latePoll: latePoll}
}

type process struct {
	spec Spec
	cmd  *exec.Cmd
	job  *limits.Job
	out  ring
	done chan struct{}

	mu       sync.Mutex
	info     App
	stopping bool
	// started says that the caller of Start knows the app, and onLimit is told
	// when the limit stops it from then on.
	started bool
	onLimit func(App)
}

func (p *process) view() App {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.info
}

// StoppedText is what the user reads about an app that the limit stopped.
func (a App) StoppedText() string {
	if a.Reason == "" {
		return ""
	}
	return "your app was " + strings.ToLower(a.Reason[:1]) + a.Reason[1:]
}

func (p *process) ended() bool {
	select {
	case <-p.done:
		return true
	default:
		return false
	}
}

// Start runs the command and waits until its port answers, the app ends or ten
// seconds pass. The state says which. An app that the turn stopped waiting for
// is stopped too. err means that nothing was started.
func (m *Manager) Start(ctx context.Context, s Spec) (App, error) {
	if fi, err := os.Stat(filepath.Join(s.Project, s.Folder)); err != nil || !fi.IsDir() {
		return App{}, fmt.Errorf("the folder %s does not exist in the project", s.Folder)
	}
	p, err := m.run(ctx, s)
	if err != nil {
		return App{}, err
	}
	if err := p.wait(ctx, s.Port, m.startWait, m.latePoll); err != nil {
		_ = m.Stop(p.view().ID)
		return App{}, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.started = true
	return p.info, nil
}

// OnLimit sets who hears of an app that the memory limit stopped after its
// start. It counts for the apps that start from now on.
func (m *Manager) OnLimit(f func(App)) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.onLimit = f
}

// Again returns what starts an app that ended once more. The caller asks the
// user again.
func (m *Manager) Again(id string) (Spec, bool) {
	p := m.find(id)
	if p == nil || !p.ended() {
		return Spec{}, false
	}
	return p.spec, true
}

func (m *Manager) run(ctx context.Context, s Spec) (*process, error) {
	for {
		m.mu.Lock()
		old := m.apps[s.Project]
		err := ctx.Err()
		if m.closed {
			err = ErrClosed
		}
		if err != nil {
			m.mu.Unlock()
			return nil, err
		}
		if old != nil && !old.ended() {
			m.mu.Unlock()
			if old.view().ID != s.Replaces {
				return nil, errors.New("another app of this project was started meanwhile")
			}
			old.stop(StopGrace)
			continue
		}
		defer m.mu.Unlock()
		if s.Port > 0 && answers(s.Port) {
			return nil, fmt.Errorf("port %d is already used by another program", s.Port)
		}
		p, err := m.start(s)
		if err != nil {
			return nil, err
		}
		m.apps[s.Project] = p
		return p, nil
	}
}

func (m *Manager) start(s Spec) (*process, error) {
	var id [8]byte
	_, _ = rand.Read(id[:])
	p := &process{spec: s, onLimit: m.onLimit, done: make(chan struct{}), info: App{
		ID: hex.EncodeToString(id[:]), SessionID: s.SessionID, Project: s.Project, Name: filepath.Base(s.Project),
		Command: redact.String(sandbox.Visible(s.Command)), Folder: s.Folder, Port: s.Port, State: Starting, StartedAt: time.Now().UTC().Truncate(time.Second),
	}}
	cmd := exec.Command("bash", "-o", "pipefail", "-c", s.Command)
	cmd.Dir, cmd.Env = filepath.Join(s.Project, s.Folder), s.Env
	cmd.Stdout, cmd.Stderr = &p.out, &p.out
	// Some watchers end when their input does, so it stays open and empty.
	if _, err := cmd.StdinPipe(); err != nil {
		return nil, err
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = time.Second // for a child that keeps the output open
	p.cmd = cmd
	group := m.Limits
	if group == nil {
		group = limits.Shared()
	}
	job, err := group.Start(context.Background(), cmd, limits.App)
	if err != nil {
		return nil, err
	}
	p.job = job
	go p.watch()
	return p, nil
}

// watch waits for the end of the command, and ends what is left of its group:
// nothing of an app outlives it.
func (p *process) watch() {
	_ = p.cmd.Wait()
	p.mu.Lock()
	stopping := p.stopping
	p.mu.Unlock()
	if !stopping {
		p.signal(syscall.SIGTERM)
	}
	if !p.waitGone(StopGrace) {
		p.signal(syscall.SIGKILL)
		p.waitGone(time.Second)
	}
	code := p.cmd.ProcessState.ExitCode()
	if ws, ok := p.cmd.ProcessState.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		code = 128 + int(ws.Signal()) // as a shell says it
	}
	stop := p.job.End()
	p.mu.Lock()
	p.info.State, p.info.ExitCode, p.info.URL = Ended, &code, ""
	if stop != nil && !p.stopping {
		p.info.Stop, p.info.Reason = stop, stop.Error()
	}
	info, tell := p.info, p.started && p.info.Reason != ""
	p.mu.Unlock()
	close(p.done)
	if tell && p.onLimit != nil {
		p.onLimit(info)
	}
}

func (p *process) signal(s syscall.Signal) { _ = syscall.Kill(-p.cmd.Process.Pid, s) }

// waitGone reports whether the whole group ended in time.
func (p *process) waitGone(most time.Duration) bool {
	for until := time.Now().Add(most); ; time.Sleep(10 * time.Millisecond) {
		// macOS answers EPERM for a group whose last processes just ended.
		if err := syscall.Kill(-p.cmd.Process.Pid, 0); errors.Is(err, syscall.ESRCH) || errors.Is(err, syscall.EPERM) {
			return true
		}
		if time.Now().After(until) {
			return false
		}
	}
}

// stop ends the whole group: SIGTERM, and SIGKILL when that did not help.
func (p *process) stop(grace time.Duration) {
	p.mu.Lock()
	first := !p.stopping
	p.stopping = true
	p.mu.Unlock()
	if p.ended() {
		return
	}
	if first {
		p.signal(syscall.SIGTERM)
	}
	select {
	case <-p.done:
	case <-time.After(grace):
		if !p.ended() {
			p.signal(syscall.SIGKILL)
		}
		<-p.done
	}
}

// List returns the running apps, and for each project the last one that ended
// until it is stopped or replaced. The oldest comes first.
func (m *Manager) List() []App {
	out := []App{}
	if m == nil {
		return out
	}
	m.mu.Lock()
	for _, p := range m.apps {
		out = append(out, p.view())
	}
	m.mu.Unlock()
	sort.Slice(out, func(i, j int) bool {
		if out[i].StartedAt.Equal(out[j].StartedAt) {
			return out[i].Project < out[j].Project
		}
		return out[i].StartedAt.Before(out[j].StartedAt)
	})
	return out
}

// Of returns the app of a project.
func (m *Manager) Of(project string) (App, bool) {
	for _, a := range m.List() {
		if a.Project == project {
			return a, true
		}
	}
	return App{}, false
}

func (m *Manager) find(id string) *process {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, p := range m.apps {
		if p.view().ID == id {
			return p
		}
	}
	return nil
}

// Stop ends an app and takes it from the list. It reports whether there was one.
func (m *Manager) Stop(id string) bool {
	p := m.find(id)
	if p == nil {
		return false
	}
	p.stop(StopGrace)
	m.mu.Lock()
	defer m.mu.Unlock()
	if project := p.view().Project; m.apps[project] == p {
		delete(m.apps, project)
	}
	return true
}

// Output returns the end of what an app wrote, masked.
func (m *Manager) Output(id string) (text string, truncated, ok bool) {
	p := m.find(id)
	if p == nil {
		return "", false, false
	}
	text, truncated = p.out.text()
	return text, truncated, true
}

// Close ends every app, and none can start after it. An app that is still there
// after grace is killed.
func (m *Manager) Close(grace time.Duration) {
	if m == nil {
		return
	}
	m.mu.Lock()
	m.closed = true
	var all sync.WaitGroup
	for _, p := range m.apps {
		all.Add(1)
		go func() {
			defer all.Done()
			p.stop(grace)
		}()
	}
	m.mu.Unlock()
	all.Wait()
}
