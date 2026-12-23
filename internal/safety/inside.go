package safety

import "fmt"

// ErrOutsideRoot refuses a read outside the project root and the extra roots.
var ErrOutsideRoot = fmt.Errorf("outside the project")

// CheckReadInside refuses a command whose statically visible path words name
// a location outside the project root and the extra roots (named or plan
// roots). It is stricter than CheckCommandPaths, which lets a read-only
// segment read anywhere the user can; scouts use it to stay inside the
// project. A path that cannot be resolved ahead of time is refused.
func (g *Guard) CheckReadInside(cmd, dir string) error {
	if g == nil {
		return nil
	}
	if dir == "" {
		dir = g.Base()
	}
	for _, seg := range SplitSegments(cmd) {
		targets, unresolved := g.readTargets(seg, dir)
		if unresolved {
			return fmt.Errorf("safety: read %s: %w", seg, ErrOutsideRoot)
		}
		for _, p := range targets {
			if !g.InsideAllowed(p) {
				return fmt.Errorf("safety: read %s: %w", p, ErrOutsideRoot)
			}
		}
	}
	return nil
}
