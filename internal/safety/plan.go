package safety

import (
	"os"
	"path/filepath"
	"strings"
)

// Plan is the approved plan used to match run_shell commands.
type Plan struct {
	Files    []string
	Commands []string
	Text     string
}

// SegHit is the matching rule for one command segment.
type SegHit struct {
	Segment string
	Rule    string
	OK      bool
}

// MatchPlan reports whether cmd is in the approved plan (R1–R4, R2b).
func MatchPlan(p Plan, cmd string) (bool, []SegHit) {
	cmd = strings.TrimSpace(cmd)
	if cmd == "" {
		return false, nil
	}
	if matchDeclared(p.Commands, cmd) || matchStep(p, cmd) {
		return true, []SegHit{{Segment: cmd, Rule: "R2 " + headline(cmd), OK: true}}
	}
	segs := SplitPlanCommand(cmd)
	if len(segs) == 0 {
		return false, nil
	}
	hits := make([]SegHit, 0, len(segs))
	for _, s := range segs {
		hits = append(hits, matchSeg(p, s))
	}
	coverGitAdd(p, segs, hits)
	all := true
	for _, h := range hits {
		if !h.OK {
			all = false
		}
	}
	return all, hits
}

// AllowPlanFiles adds approved plan file paths (and their immediate parent) as
// write roots. The parent covers creating the directory; nothing above it is
// granted, so one approved file cannot unlock a whole home tree.
func (g *Guard) AllowPlanFiles(files []string) {
	if g == nil {
		return
	}
	home, _ := os.UserHomeDir()
	base := g.Base()
	seen := map[string]bool{}
	var add []string
	for _, f := range files {
		f = strings.TrimSpace(f)
		if f == "" {
			continue
		}
		var abs string
		if strings.HasPrefix(f, "~") {
			exp, ok := expandHome(f, home)
			if !ok {
				continue
			}
			abs = filepath.Clean(exp)
		} else if filepath.IsAbs(f) {
			abs = filepath.Clean(f)
		} else {
			abs = filepath.Clean(filepath.Join(base, f))
		}
		for _, p := range planWriteRoots(abs, home) {
			if seen[p] {
				continue
			}
			seen[p] = true
			add = append(add, p)
		}
	}
	g.addExtras(add)
}

func planWriteRoots(abs, home string) []string {
	if underDeniedHome(abs, home) {
		return nil
	}
	out := []string{abs}
	parent := filepath.Dir(abs)
	if parent == abs || (home != "" && parent == home) || underDeniedHome(parent, home) {
		return out
	}
	return append(out, parent)
}
