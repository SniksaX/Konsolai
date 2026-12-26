//go:build !linux

package sandbox

import (
	"context"

	"github.com/SniksaX/Konsolai/internal/limits"
)

// Options configures New.
type Options struct {
	// Dir holds the staging layers and the private caches.
	Dir string
	// Home is the user's real home folder.
	Home string
	// Limits is the memory limit of the commands.
	Limits *limits.Group
}

type noEngine struct{}

// New returns an engine that reports no sandbox: only Linux has one.
func New(Options) Engine { return noEngine{} }

func (noEngine) Status(context.Context) Status {
	return Status{State: Unsupported, Reason: "the sandbox needs Linux"}
}

func (noEngine) CheckProject(string) error { return nil }

func (noEngine) Open(context.Context, Turn) (Layer, error) { return nil, ErrUnavailable }

// SystemTool finds nothing here: only the Linux engine needs it.
func SystemTool(string) string { return "" }
