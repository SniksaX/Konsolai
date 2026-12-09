package safety

import "fmt"

// ErrOutsideRoot refuses a read outside the project root and the extra roots.
var ErrOutsideRoot = fmt.Errorf("outside the project")

// CheckReadInside refuses a command whose statically visible path words name
// a location outside the project root and the extra roots (named or plan
// roots). It is stricter than CheckCommandPaths, which lets a read-only
// segment read anywhere the user can; scouts use it to stay inside the
// project. Like the sensitive-file check, expansions and globs the shell
// resolves itself are not judged, only literal paths and a glob's parent.
func (g *Guard) CheckReadInside(cmd, dir string) error {
	if g == nil {
		return nil
	}
	if dir == "" {
		dir = g.Base()
	}
	for _, seg := range SplitSegments(cmd) {
		for _, p := range readTargets(seg) {
			raw, err := g.resolveRaw(p, dir)
			if err != nil {
				return fmt.Errorf("safety: read %s: %w", p, err)
			}
			if !g.InsideAllowed(raw) {
				return fmt.Errorf("safety: read %s: %w", p, ErrOutsideRoot)
			}
		}
	}
	return nil
}
