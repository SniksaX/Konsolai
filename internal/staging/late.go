package staging

import (
	"context"
	"slices"
	"strings"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/sandbox"
)

// late returns the files of groups whose only reason for a question of their own
// is that they can run code later. The question at the end shows them with their
// diff, so a yes to their group is enough. On an error it returns none, and each
// of them is asked about alone.
func (b *Box) late(ctx context.Context, groups []sandbox.Group) (out []sandbox.Held) {
	var all []sandbox.Held
	looked := false
	for _, g := range groups {
		if len(g.Entries) == 1 && g.Entries[0].Built != nil {
			all = append(all, g.Entries[0].Built.Odd...)
			continue
		}
		if g.RunsCode == 0 || looked {
			continue
		}
		looked = true
		p, err := b.layer.Preview(ctx, false)
		if err != nil {
			continue
		}
		all = append(all, p.Offers...)
	}
	size := 0
	for _, h := range all {
		in := slices.ContainsFunc(groups, func(g sandbox.Group) bool { return g.Label == "" && inGroup(g, h.Path) })
		if !h.Late || !in || size+len(h.Diff) > sandbox.MaxAllDiffs {
			continue
		}
		size += len(h.Diff)
		out = append(out, h)
	}
	return out
}

// inGroup reports whether a yes to g keeps rel.
func inGroup(g sandbox.Group, rel string) bool {
	return slices.ContainsFunc(g.Entries, func(e sandbox.Entry) bool {
		return e.Path == rel || e.Built != nil && slices.ContainsFunc(e.Built.Odd, func(h sandbox.Held) bool { return h.Path == rel })
	})
}

// matters are the rows and the diffs of late files for the question.
func matters(late []sandbox.Held) (rows []interaction.ReviewFile, diffs string) {
	var b strings.Builder
	for _, h := range late {
		f := interaction.ReviewFile{Path: sandbox.ShownName(h.Path), Kind: "changed", RunsLater: true, Matters: h.Matters()}
		switch {
		case h.Deleted:
			f.Kind = "deleted"
		case !h.Existed:
			f.Kind = "new"
		}
		f.Added, f.Removed = sandbox.DiffCount(h.Diff)
		rows = append(rows, f)
		b.WriteString(h.Headed())
	}
	return rows, b.String()
}
