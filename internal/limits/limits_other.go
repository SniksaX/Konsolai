//go:build !linux

package limits

import "os/exec"

// Group starts commands without a limit: there is none on this system.
type Group struct{}

// New returns a group without a limit.
func New(Options) *Group { return &Group{} }

func (g *Group) SetMax(int64)  {}
func (g *Group) Systemd() bool { return false }

func (g *Group) Describe() string { return "none on this system" }

// Job is one started command or app.
type Job struct{}

func (g *Group) Start(cmd *exec.Cmd, _ Kind) (*Job, error) {
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &Job{}, nil
}

func (j *Job) Inside(int) {}
func (j *Job) End() *Stop { return nil }
