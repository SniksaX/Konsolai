package sandbox

import (
	"fmt"
	"strings"
	"testing"
)

// TestOtherPackagesQuestion: each reason stands there once, with the totals and
// then the names. Programs are only counted.
func TestOtherPackagesQuestion(t *testing.T) {
	const net, off = "a command with network left it", "a command without network made it"
	other := func(path string, files int, why string) Package { return Package{Path: path, Files: files, Why: why} }
	many := Packages{}
	for i := range 250 {
		many.Others = append(many.Others, other(fmt.Sprintf("node_modules/p%03d", i), 2, net))
	}
	for name, tc := range map[string]struct {
		p     Packages
		title string
		want  string
	}{
		"one package": {Packages{Others: []Package{other("node_modules/a", 3, net)}}, "keep this part of the installed packages? ", "node_modules/a  3 files  (" + net + ")"},
		"one program": {Packages{Others: []Package{other("node_modules/.bin/a", 1, net)}}, "keep this part of the installed packages? ", "1 program in node_modules  (" + net + ")"},
		"programs":    {Packages{Others: []Package{other("node_modules/.bin/a", 1, net), other("node_modules/.bin/b", 1, net)}}, "keep these 2 parts of", "2 programs in node_modules. Each of them: " + net},
		"two reasons": {Packages{Others: []Package{other("node_modules/.bin/a", 1, net), other("node_modules/.package-lock.json", 1, net), other("node_modules/@s/b", 4, net), other("node_modules/a", 3, net), other("node_modules/z", 1, off)},
			OtherLocks: []LockFile{{Path: "package-lock.json", Text: "3 packages listed"}}, Left: []Refusal{{Path: "node_modules/a/l", Reason: "a pipe"}}},
			"keep these 5 parts of the installed packages and package-lock.json? ",
			"2 packages, 8 files, 1 program in node_modules. Each of them: " + net + "\n  .package-lock.json, @s/b, a\nnode_modules/z  1 file  (" + off + ")\npackage-lock.json  3 packages listed\nNot copied with it:\n  node_modules/a/l (a pipe)"},
		"two folders":     {Packages{Others: []Package{other("node_modules/a", 1, net), other("web/node_modules/a", 1, net)}}, "keep these 2 parts of", "2 packages, 2 files. Each of them: " + net + "\n  node_modules/a, web/node_modules/a"},
		"a strange name":  {Packages{Others: []Package{other("node_modules/a, b", 1, net), other("node_modules/c\n1 file", 1, net)}}, "keep these 2 parts of", "2 packages, 2 files in node_modules. Each of them: " + net + "\n  \"a, b\", \"c<U+000A>1 file\""},
		"more than named": {many, "keep these 250 parts of", ""},
	} {
		title, detail := tc.p.Question()
		if !strings.HasPrefix(title, tc.title) {
			t.Errorf("%s: %s", name, title)
		}
		if tc.want != "" && detail != tc.want {
			t.Errorf("%s:\n%s\nwant\n%s", name, detail, tc.want)
		}
	}
	_, detail := many.Question()
	if !strings.HasPrefix(detail, "250 packages, 500 files in node_modules. ") || !strings.HasSuffix(detail, " p199, and 50 more") || strings.Count(detail, net) != 1 {
		t.Errorf("many:\n%s", detail)
	}
}

// With a plan the same things are one group of the question at the end.
func TestOtherPackagesGroup(t *testing.T) {
	const why = "a command with network left it"
	p := Packages{OtherLocks: []LockFile{{Path: "package-lock.json", Text: "4 packages listed"}}}
	for _, name := range []string{".bin/a", ".bin/b", "a", "b", "c", "d"} {
		p.Others = append(p.Others, Package{Path: "node_modules/" + name, Files: 1, Why: why})
	}
	groups, rest := PackageGroups([]Entry{{Path: "node_modules", Kind: Folder, Packages: true, Others: 6}, {Path: "package-lock.json", Other: true}, {Path: "x"}}, p)
	if len(groups) != 1 || len(rest) != 1 || rest[0].Path != "x" {
		t.Fatalf("%+v %+v", groups, rest)
	}
	if want := "Other parts of the installed packages: node_modules/a, node_modules/b, node_modules/c, and 1 more, 2 programs, package-lock.json, 7 files"; groups[0].Label != want {
		t.Errorf("%s\nwant\n%s", groups[0].Label, want)
	}
	if text := strings.Join(groups[0].Lines, "\n"); strings.Count(text, why) != 1 || !strings.Contains(text, "\npackage-lock.json  4 packages listed") {
		t.Error(text)
	}
}
