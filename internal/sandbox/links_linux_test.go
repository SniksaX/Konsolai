package sandbox

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestOtherPackage(t *testing.T) {
	for _, c := range []struct{ rel, target, to string }{
		{"node_modules/.bin/x", "../tool/cli", "node_modules/tool/cli"},
		{"node_modules/.bin/x", "../@s/tool/cli", "node_modules/@s/tool/cli"},
		{"node_modules/@s/a/n", "../b", "node_modules/@s/b"},
		{"node_modules/alias", "tool", "node_modules/tool"},
		{"web/node_modules/.bin/x", "../tool/cli", "web/node_modules/tool/cli"},
		{"node_modules/.pnpm/a@1/node_modules/b", "../../b@1/node_modules/b", "node_modules/.pnpm/b@1/node_modules/b"},
		{"node_modules/.bin/x", "../../a.go", ""},
		{"node_modules/.bin/x", "../../../a.go", ""},
		{"node_modules/.bin/x", "/node_modules/tool/cli", ""},
		{"node_modules/.bin/x", "", ""},
		{"node_modules/.bin/x", "..", ""},
		{"node_modules/.bin/x", "../@s", ""},
		{"node_modules/.bin/x", "../.cache/f", ""},
		{"node_modules/.bin/x", "../tool/.git/config", ""},
		{"node_modules/.bin/x", "../tool/.GIT/config", ""},
		{"node_modules/.bin/x", "../tool/../other/cli", ""},
		{"node_modules/.bin/x", "../tool/a\u202eb", ""},
		{"node_modules/tool/n/x", "../m", ""}, // the same package
		{"web/node_modules/.bin/x", "../../../node_modules/tool/cli", ""},
		{"vendor/bin/x", "../tool/cli", ""},
		{"my_node_modules/.bin/x", "../tool/cli", ""},
		{"src/x", "../node_modules/tool/cli", ""},
	} {
		if to, ok := otherPackage(c.rel, c.target); to != c.to && ok || ok != (c.to != "") {
			t.Errorf("%s -> %s: %q %v, want %q", c.rel, c.target, to, ok, c.to)
		}
	}
}

// links is what a Preview and a choice of folders come to.
func (b *box) links(p Preview, folders ...string) (s Selection, left string) {
	b.t.Helper()
	s = b.all(p)
	s.Folders = folders
	var files, out []string
	for _, o := range p.Offers {
		files = append(files, o.Path)
	}
	kept, refused, err := b.l.PackageLinks(context.Background(), files, folders, nil)
	if err != nil {
		b.t.Fatal(err)
	}
	for _, r := range refused {
		delete(s.Approved, r.Path)
		out = append(out, r.Path+": "+r.Reason)
	}
	s.Links = kept
	return s, strings.Join(out, "\n")
}

// programs lists the links in .bin that a last check finds with s.
func (b *box) programs(s Selection) string {
	b.t.Helper()
	c := Check{Line: `cd node_modules/.bin 2>/dev/null || exit 0; for f in *; do [ ! -L "$f" ] || printf '%s ' "$f"; done`, Folders: s.Folders, Links: s.Links}
	for f := range s.Approved {
		c.Files = append(c.Files, f)
	}
	var out bytes.Buffer
	c.Out = &out
	if o, _, err := b.l.Recheck(context.Background(), c); err != nil || o.ExitCode != 0 {
		b.t.Fatalf("%+v %v", o, err)
	}
	return strings.TrimSpace(out.String())
}

// onDisk lists the links in .bin of the project. None may point to nothing.
func (b *box) onDisk() string {
	b.t.Helper()
	list, _ := os.ReadDir(b.path("node_modules/.bin"))
	var out []string
	for _, d := range list {
		if d.Type()&os.ModeSymlink == 0 {
			continue
		}
		out = append(out, d.Name())
		if _, err := os.Stat(b.path("node_modules/.bin/" + d.Name())); err != nil {
			b.t.Errorf("a link to nothing: %v", err)
		}
	}
	return strings.Join(out, " ")
}

// marked checks that the newest record of each folder is what is on disk, so
// /undo removes it.
func (b *box) marked() {
	b.t.Helper()
	last := map[string]Change{}
	for _, c := range b.records {
		if _, ok := FolderFiles(c.AfterHash); ok {
			last[c.Path] = c
		}
	}
	for p, c := range last {
		if !exists(b.path(p)) {
			continue
		}
		if mark, err := MarkFolder(b.path(p)); err != nil || mark != c.AfterHash {
			b.t.Errorf("%s: mark %q, %v, want %q", p, mark, err, c.AfterHash)
		}
	}
	if list, _ := os.ReadDir(b.path("node_modules")); slices.ContainsFunc(list, func(d os.DirEntry) bool { return strings.HasPrefix(d.Name(), ".konsolai-keep-") }) {
		b.t.Errorf("rest: %v", list)
	}
}

func (b *box) kindOf(p string) string {
	switch fi, err := os.Lstat(b.path(p)); {
	case err != nil:
		return "none"
	case fi.Mode()&os.ModeSymlink != 0:
		return "link"
	case fi.IsDir():
		return "folder"
	}
	return "file"
}

// newPackages is a project with installed packages and without .bin. A command
// installs the package tool, with a program and with links that lead elsewhere.
func newPackages(t *testing.T, e *engine, more string) *box {
	b := newGitBox(t, testEngine(t, e.methods[0])) // a project of its own
	put(t, b.path(".gitignore"), "node_modules/\n")
	put(t, b.path("node_modules/old/i.js"), "old\n")
	put(t, b.path("node_modules/real/cli"), "real\n")
	if err := os.Symlink("real", b.path("node_modules/alias")); err != nil {
		t.Fatal(err)
	}
	b.reopen(Turn{})
	if out, code := b.run("mkdir -p node_modules/tool node_modules/.bin; echo cli > node_modules/tool/cli; ln -s ../tool/cli node_modules/.bin/tool; " + more); code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	return b
}

// The first program of the packages: .bin is new, and its links point to a new
// package and to one that was there.
func TestLinkToAnotherPackage(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		const more = "ln -s ../old/i.js node_modules/.bin/old"
		const bin, tool = "node_modules/.bin", "node_modules/tool"
		count := func(b *box) {
			p := b.preview()
			if len(p.Folders) != 2 || p.Folders[0].Path != bin || p.Folders[0].Links != 2 || p.Folders[0].Files != 2 || p.Folders[1].Links != 0 || len(p.Refused) != 0 {
				t.Errorf("%+v", p)
			}
		}
		for _, c := range []struct {
			name, keep, left string
			folders          []string
		}{
			{"all", "old tool", "", []string{bin, tool}},
			{"no to the package", "old", "node_modules/.bin/tool: its target is not kept: node_modules/tool/cli", []string{bin}},
			{"no to the links", "", "", []string{tool}},
		} {
			t.Run(c.name, func(t *testing.T) {
				b := newPackages(t, e, more)
				b.t = t
				count(b)
				s, left := b.links(b.preview(), c.folders...)
				want(t, "left out", left, c.left)
				want(t, "the last check", b.programs(s), c.keep)
				if rep := b.keepAll(s); len(rep.Kept) != len(c.folders) || len(rep.Refused) != 0 {
					t.Errorf("%+v", rep)
				}
				want(t, "in the project", b.onDisk(), c.keep)
				b.marked()
			})
			t.Run(c.name+", with a plan", func(t *testing.T) {
				b := newPackages(t, e, more)
				b.t = t
				if l := b.leftovers(); l[bin].Links != 2 || l[tool].Links != 0 {
					t.Errorf("%+v", l)
				}
				rep := b.keepLeft(nil, c.folders...)
				var left []string
				for _, r := range rep.Links {
					left = append(left, r.Path+": "+r.Reason)
				}
				want(t, "left out", strings.Join(left, "\n"), c.left)
				want(t, "in the project", b.onDisk(), c.keep)
				if len(rep.Kept) != len(c.folders) || len(b.records) != len(c.folders) || len(rep.Refused) != 0 {
					t.Errorf("%+v", rep)
				}
				b.marked()
			})
		}
	})
}

// A link that leads anywhere else is left out as before, also when .bin holds
// nothing else.
func TestLinkThatIsNotToAPackage(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		for _, c := range []struct{ name, target, why string }{
			{"outside node_modules", "../../a.go", "the link leaves the folder: ../../a.go"},
			{"outside the project", "../../../secret", "the link leaves the folder: ../../../secret"},
			{"absolute", "/etc/hostname", "the link leaves the folder: /etc/hostname"},
			{"in .git", "../old/.git/config", "the link leaves the folder: ../old/.git/config"},
			{"up behind a name", "../old/../real/cli", "the link leaves the folder: ../old/../real/cli"},
			{"through a link of the project", "../alias/cli", "it goes through another link: node_modules/alias"},
			{"through a new link", "../new/cli", "it goes through another link: node_modules/new"},
			{"to a link of a new package", "../tool/again", "it goes through another link: node_modules/tool/again"},
			{"to nothing", "../old/none", "its target does not exist: node_modules/old/none"},
			{"below a file", "../old/i.js/x", "its target does not exist: node_modules/old/i.js/x"},
			{"a file as a folder", "../old/i.js/", "its target does not exist: node_modules/old/i.js"},
			{"to a pipe", "../tool/pipe", "its target is not kept: node_modules/tool/pipe"},
		} {
			t.Run(c.name, func(t *testing.T) {
				make := func() *box {
					b := newPackages(t, e, "rm node_modules/.bin/tool; echo b > node_modules/.bin/own; mkfifo node_modules/tool/pipe; ln -s cli node_modules/tool/again; ln -s tool node_modules/new; ln -s '"+c.target+"' node_modules/.bin/bad")
					b.t = t
					return b
				}
				b := make()
				p := b.preview()
				s, left := b.links(p, "node_modules/.bin", "node_modules/tool")
				for _, r := range p.Folders[0].Left {
					left += r.Path + ": " + r.Reason
				}
				want(t, "left out", left, "node_modules/.bin/bad: "+c.why)
				want(t, "the last check", b.programs(s), "")
				if rep := b.keepAll(s); len(rep.Kept) != 3 {
					t.Errorf("%+v", rep)
				}
				want(t, "in the project", b.kindOf("node_modules/.bin/bad")+" "+b.kindOf("node_modules/.bin/own")+" "+b.kindOf("node_modules/new"), "none file link")
				b.marked()

				b = make()
				rep := b.keepLeft(nil, "node_modules/.bin", "node_modules/tool", "node_modules/new")
				why := c.why
				if c.name == "to a pipe" { // it was refused before, with a line of its own
					why = "its target does not exist: node_modules/tool/pipe"
				}
				if all := refused(rep) + " " + refused(Report{Refused: rep.Links}); !strings.Contains(all, "node_modules/.bin/bad: "+why) {
					t.Errorf("with a plan: %s", all)
				}
				want(t, "in the project with a plan", b.kindOf("node_modules/.bin/bad")+" "+b.kindOf("node_modules/.bin/own"), "none file")
				b.marked()
			})
		}
	})
}

// Without any link left there is no folder for them either.
func TestNoFolderForNoLinks(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newPackages(t, e, "")
		rep := b.keepLeft(nil, "node_modules/.bin")
		if len(rep.Kept) != 0 || len(rep.Links) != 1 || len(b.records) != 0 || exists(b.path("node_modules/.bin")) {
			t.Errorf("%+v", rep)
		}
	})
}

// When .bin is there already, each link is a change of its own. It obeys the
// same rules and comes last.
func TestLinkInAnOldFolder(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		for _, yes := range []bool{true, false} {
			t.Run(fmt.Sprint(yes), func(t *testing.T) {
				make := func() *box {
					b := newGitBox(t, testEngine(t, e.methods[0])) // a project of its own
					put(t, b.path(".gitignore"), "node_modules/\n")
					put(t, b.path("node_modules/.bin/first"), "f\n")
					put(t, b.path("ws/cli"), "ws\n")
					b.reopen(Turn{})
					// ws is a package of the project itself, as npm links it.
					b.run("cd node_modules; mkdir tool; echo cli > tool/cli; ln -s ../ws ws; cd .bin; ln -s ../tool/cli tool; ln -s ../ws/cli ws; ln -s tool two")
					return b
				}
				left, keep := "", "tool two ws"
				folders := []string{"node_modules/tool"}
				if !yes {
					folders, left, keep = nil, "node_modules/.bin/tool: its target is not kept: node_modules/tool/cli", "two ws"
				}
				b := make()
				p := b.preview()
				if len(p.Folders) != 1 || offers(p) != "node_modules/.bin/tool node_modules/.bin/two node_modules/.bin/ws node_modules/ws" {
					t.Fatalf("%+v", p)
				}
				s, got := b.links(p, folders...)
				want(t, "left out", got, left)
				want(t, "the last check", b.programs(s), keep)
				if rep := b.keepAll(s); len(rep.Kept) == 0 || !yes && len(rep.Kept) != 3 || yes && rep.Kept[len(rep.Kept)-1].Path != "node_modules/.bin/ws" {
					t.Errorf("%+v", rep)
				}
				want(t, "tool", b.kindOf("node_modules/.bin/tool"), map[bool]string{true: "link", false: "none"}[yes])
				want(t, "ws", b.read("node_modules/.bin/ws"), "ws\n")

				b = make()
				rep := b.keepLeft(nil, append(folders, "node_modules/.bin", "node_modules/ws")...)
				want(t, "left out with a plan", refused(Report{Refused: rep.Links}), left)
				want(t, "tool with a plan", b.kindOf("node_modules/.bin/tool"), map[bool]string{true: "link", false: "none"}[yes])
				want(t, "ws with a plan", b.read("node_modules/.bin/ws"), "ws\n")
			})
		}
	})
}

// Packages can point to each other, as pnpm installs them. A circle of links
// leads nowhere.
func TestPackagesPointToEachOther(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newPackages(t, e, `cd node_modules; mkdir -p @s/a @s/b; echo a > @s/a/f; echo b > @s/b/f; ln -s ../b @s/a/b; ln -s ../a/f @s/b/a; ln -s ../../tool/cli @s/a/c1; ln -s ../b/c2 @s/a/c3; ln -s ../a/c3 @s/b/c2`)
		const left = "node_modules/@s/a/c3: it goes through another link: node_modules/@s/b/c2\nnode_modules/@s/b/c2: it goes through another link: node_modules/@s/a/c3"
		var dirs []string
		for _, f := range b.preview().Folders {
			dirs = append(dirs, f.Path)
		}
		if len(dirs) == 1 {
			t.Fatal(dirs)
		}
		s, got := b.links(b.preview(), dirs...)
		if strings.Contains(strings.Join(dirs, " "), "@s/a") {
			want(t, "left out", got, left)
		}
		if rep := b.keepAll(s); len(rep.Kept) != len(dirs) {
			t.Errorf("%+v", rep)
		}
		want(t, "across", b.read("node_modules/@s/a/b/f")+b.read("node_modules/@s/b/a")+b.read("node_modules/@s/a/c1"), "b\na\ncli\n")
		b.marked()
	})
}

// The user works in the project during the turn.
func TestUserEditsNextToLinks(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		const bin, tool = "node_modules/.bin", "node_modules/tool"
		start := func(t *testing.T) *box { b := newPackages(t, e, ""); b.t = t; return b }
		t.Run("makes .bin", func(t *testing.T) {
			b := start(t)
			s, _ := b.links(b.preview(), bin, tool)
			put(t, b.path(bin+"/mine"), "mine\n")
			if rep := b.keepAll(s); len(rep.Kept) != 0 || !strings.Contains(refused(rep), bin+": "+reasonConflict) {
				t.Errorf("%+v", rep)
			}
			if exists(b.path(tool)) {
				t.Error("a part was copied")
			}
			// Now the link is a change of its own.
			s, left := b.links(b.preview(), tool)
			want(t, "left out", left, "")
			want(t, "the last check", b.programs(s), "tool")
			b.keepAll(s)
			want(t, "in the project", b.onDisk()+" "+b.read(bin+"/mine"), "tool mine\n")
		})
		t.Run("makes .bin, with a plan", func(t *testing.T) {
			b := start(t)
			b.leftovers()
			put(t, b.path(bin+"/mine"), "mine\n")
			b.keepLeft(nil, bin, tool)
			want(t, "in the project", b.onDisk()+" "+b.read(bin+"/mine"), "tool mine\n")
		})
		t.Run("makes the package", func(t *testing.T) {
			b := start(t)
			put(t, b.path(tool+"/cli"), "of the user\n")
			s, left := b.links(b.preview(), bin)
			want(t, "left out", left, "")
			want(t, "the last check", b.programs(s), "tool")
			delete(s.Approved, tool+"/cli")
			b.keepAll(s)
			want(t, "through the link", b.read(bin+"/tool"), "of the user\n")
			b.marked()
		})
		t.Run("deletes the package", func(t *testing.T) {
			b := newPackages(t, e, "ln -s ../old/i.js node_modules/.bin/old")
			b.t = t
			s, _ := b.links(b.preview(), bin, tool)
			if err := os.RemoveAll(b.path("node_modules/old")); err != nil {
				t.Fatal(err)
			}
			// The links in the question are kept together or not at all.
			rep := b.keepAll(s)
			if len(rep.Kept) != 0 || !strings.Contains(refused(rep), bin+"/old: its target does not exist: node_modules/old/i.js") {
				t.Errorf("%+v", rep)
			}
			want(t, "nothing copied", b.kindOf(bin)+b.kindOf(tool), "nonenone")
			b.marked()
			s, left := b.links(b.preview(), bin, tool)
			want(t, "left out", left, bin+"/old: its target does not exist: node_modules/old/i.js")
			want(t, "the last check", b.programs(s), "tool")
			b.keepAll(s)
			want(t, "in the project", b.onDisk(), "tool")
			b.marked()
		})
		t.Run("deletes the package at the last moment, with a plan", func(t *testing.T) {
			b := newPackages(t, e, "ln -s ../old/i.js node_modules/.bin/old")
			b.t = t
			r := b.request(nil)
			record := r.Record
			r.Record = func(c Change) error {
				if c.Path == bin {
					_ = os.RemoveAll(b.path("node_modules/old"))
				}
				return record(c)
			}
			rep, err := b.l.KeepLeftovers(context.Background(), []string{bin, tool}, r)
			if err != nil || len(rep.Kept) != 2 || len(rep.Links) != 1 {
				t.Errorf("%+v %v", rep, err)
			}
			want(t, "in the project", b.onDisk(), "tool")
			b.marked()
		})
	})
}

// A link can point to a file that needs a yes of its own. It waits for that
// answer.
func TestLinkToAHeldFile(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		for _, yes := range []bool{true, false} {
			t.Run(fmt.Sprint(yes), func(t *testing.T) {
				b := newPackages(t, e, `echo '{"scripts":{"postinstall":"x"}}' > node_modules/old/package.json; ln -s ../old/package.json node_modules/.bin/held`)
				b.t = t
				names := []string{"node_modules/.bin", "node_modules/tool", "node_modules/old"}
				rep := b.keepLeft(nil, names...)
				if held(rep) != "node_modules/old/package.json" || strings.Join(rep.Waiting, " ") != "node_modules/.bin" || exists(b.path("node_modules/.bin")) {
					t.Fatalf("%+v", rep)
				}
				answers := map[string]string{}
				keep, left := "tool", 1
				if yes {
					answers[rep.Held[0].Path] = rep.Held[0].Approval
					keep, left = "held tool", 0
				}
				rep = b.keepLeft(answers, names...)
				if len(rep.Links) != left || len(rep.Waiting) != 0 {
					t.Errorf("%+v", rep)
				}
				want(t, "in the project", b.onDisk(), keep)
				b.marked()
			})
		}
	})
}
