package staging

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/SniksaX/Konsolai/internal/sandbox"
)

// This file holds what only a try-first turn uses: everything waits until the
// user has seen it.

// Preview lists everything that waits. Nothing waits when there is no layer.
func (b *Box) Preview(ctx context.Context) (sandbox.Preview, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.layer == nil {
		return sandbox.Preview{}, nil
	}
	p, err := b.layer.Preview(ctx, true)
	if errors.Is(err, sandbox.ErrLayerGone) {
		return sandbox.Preview{}, nil
	}
	return p, err
}

// PackageLinks says which links to other packages can be kept with this choice.
func (b *Box) PackageLinks(ctx context.Context, files, folders, without []string) (kept []string, left []sandbox.Refusal, err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.layer == nil {
		return nil, nil, sandbox.ErrLayerGone
	}
	return b.layer.PackageLinks(ctx, files, folders, without)
}

// Recheck runs a command again on the chosen files only.
func (b *Box) Recheck(ctx context.Context, c sandbox.Check) (sandbox.Outcome, []string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.layer == nil {
		return sandbox.Outcome{}, nil, sandbox.ErrLayerGone
	}
	return b.layer.Recheck(ctx, c)
}

// KeepAll copies the chosen files, or none of them.
func (b *Box) KeepAll(ctx context.Context, s sandbox.Selection) (sandbox.Report, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.layer == nil {
		return sandbox.Report{}, sandbox.ErrLayerGone
	}
	return b.layer.KeepAll(ctx, s)
}

// Lost says why the sandbox was lost in this turn, or is "". The box then
// holds the files as they were before the command that lost it.
func (b *Box) Lost() string {
	if b == nil {
		return ""
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.lost
}

// Waiting counts the files that wait. It also answers when a cancel took the
// layer with it.
func (b *Box) Waiting(ctx context.Context) int {
	c, err := b.Changes(ctx)
	b.mu.Lock()
	defer b.mu.Unlock()
	if err == nil && b.layer != nil {
		return len(c.List)
	}
	if b.saved != nil {
		return b.saved.Len()
	}
	return 0
}

// GoOn accepts the files that were saved, so that the turn can go on after its
// sandbox was lost.
func (b *Box) GoOn() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.lost = ""
}

// save copies what waits before a command. One that only reads can lose the
// sandbox too.
func (b *Box) save(ctx context.Context) {
	if !b.TryFirst {
		return
	}
	s, err := b.layer.Save(ctx, b.saved)
	if b.old = err != nil; !b.old {
		b.saved = s
	}
}

// Rest frees the copy in memory while nothing runs. The next command makes a new
// one.
func (b *Box) Rest() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.layer != nil {
		b.saved = nil
	}
}

// Recover brings back the files from before the command that a stop ended, when
// the sandbox did not survive it. The user can then still decide about them.
func (b *Box) Recover() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.TryFirst && b.stopped && b.layer == nil {
		_ = b.restore(commandStopped) // Lost says how it went
	}
	b.stopped = false
}

func tooLarge(left []string) string {
	return fmt.Sprintf("%d that were too large, such as %s", len(left), sandbox.VisibleName(left[0]))
}

// restore opens a new layer with the files from before the lost command.
func (b *Box) restore(why string) error {
	if b.saved == nil || b.saved.Len() == 0 {
		if b.old {
			b.lost = why
			return fmt.Errorf("%s. The turn ends here. The changes of this turn could not be saved and are gone", why)
		}
		if b.saved != nil && len(b.saved.Left()) > 0 {
			b.lost = why
			return fmt.Errorf("%s. The turn ends here. No change of this turn could be saved, and they are gone: %s", why, tooLarge(b.saved.Left()))
		}
		return errors.New(why) // nothing waited
	}
	b.lost = why
	gone := func(err error) error {
		return fmt.Errorf("%s; the changes of this turn are gone too, and could not be saved: %w", why, err)
	}
	l, err := b.open()
	if err != nil {
		return gone(err)
	}
	if err := l.Restore(context.Background(), b.saved); err != nil {
		b.drop("")
		return gone(err)
	}
	text := why + ". The turn ends here. The changes from before this command are saved and wait for the user"
	if left := b.saved.Left(); len(left) > 0 {
		text += ", except " + tooLarge(left)
	}
	if b.old {
		text += ". What changed since the last copy could not be saved and is gone"
	}
	return errors.New(strings.TrimPrefix(text, "sandbox: "))
}
