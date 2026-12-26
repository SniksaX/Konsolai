package safety

import (
	"os"
	"path/filepath"
	"testing"
)

func TestHereDocTextIsNoPath(t *testing.T) {
	home, _ := filepath.EvalSymlinks(t.TempDir())
	t.Setenv("HOME", home)
	project := filepath.Join(home, "p")
	for _, d := range []string{"p/sub", "other"} {
		if err := os.MkdirAll(filepath.Join(home, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	saved := boxFolders
	boxFolders = []string{"/usr", "/etc", "/dev"} // the test's home is below /tmp
	defer func() { boxFolders = saved }()
	g, err := New(project)
	if err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(home, "other")
	p := other + "/x"
	for name, c := range map[string]struct {
		cmd     string
		outside bool
	}{
		"comment":              {"cat >> sub/a.css <<'EOF'\n/* a comment */\n.a { color: red; } /* ~/other */\nEOF", false},
		"unquoted":             {"cat > a.css <<EOF\n/* a comment */\n" + p + "\nEOF", false},
		"tabs":                 {"cat <<-EOF > a\n\t" + p + "\n\tEOF\nls sub", false},
		"tee":                  {"/usr/bin/tee a <<\\EOF\n" + p + "\nEOF", false},
		"pipe to tee":          {"cat <<'EOF' | tee a\n" + p + "\nEOF", false},
		"then a pipe":          {"cat > a.go <<'EOF'\n/* x */ " + p + "\nEOF\ngo vet ./... 2>&1 | tail -20", false},
		"two texts":            {"cat > a <<'A' && cat > b <<'B'\n" + p + "\nA\n" + p + "\nB", false},
		"escaped substitution": {"cat > a <<EOF\n\\$(cat " + p + ") \\`cat " + p + "\\`\nEOF", false},
		"plain substitution":   {"cat > a <<EOF\n" + p + " $(date)\nEOF", false},
		"text of another":      {"cat > a <<'EOF'\ncat <<X\n" + p + "\nEOF", false},

		// The words of the line count, also behind the here-document.
		"target behind":  {"cat <<'EOF' > " + p + "\nhi\nEOF", true},
		"target before":  {"cat > ~/other/x <<'EOF'\nhi\nEOF", true},
		"command behind": {"cat > a <<'EOF' && rm " + p + "\nhi\nEOF", true},
		"line after":     {"cat > a <<'EOF'\nhi\nEOF\nrm " + p, true},
		"after tabs":     {"cat > a <<EOF\n\tEOF\nEOF\nrm " + p, true},
		"second line":    {"cat > a <<A <<B\nx\nA\ny\nB\nrm " + p, true},

		// What the shell runs in the text counts.
		"substitution":        {"cat > a <<EOF\n$(cat " + p + ")\nEOF", true},
		"backticks":           {"cat > a <<EOF\nx `cat " + p + "`\nEOF", true},
		"in a default":        {"cat > a <<EOF\n${A:-$(cat " + p + ")}\nEOF", true},
		"nested":              {"cat > a <<EOF\n$(echo $(cat " + p + "))\nEOF", true},
		"case in a text":      {"cat > a <<EOF\n$(case x in x) cat " + p + ";; esac)\nEOF", true},
		"open substitution":   {"cat > a <<EOF\n$(cat " + p + "\nEOF", true},
		"escaped backslash":   {"cat > a <<EOF\n\\\\$(cat " + p + ")\nEOF", true},
		"arithmetic and more": {"cat > a <<EOF\n$((1+1)) $(cat " + p + ")\nEOF", true},

		// The text can be a program.
		"bash":             {"bash <<'EOF'\ncat " + p + "\nEOF", true},
		"path of sh":       {"/bin/sh <<'EOF'\ncat " + p + "\nEOF", true},
		"python":           {"python3 - <<'EOF'\nopen('a') # " + p + "\nEOF", true},
		"xargs":            {"xargs rm <<'EOF'\n" + p + "\nEOF", true},
		"pipe to bash":     {"cat <<'EOF' | bash\ncat " + p + "\nEOF", true},
		"pipe goes on":     {"cat <<'EOF' |\ncat " + p + "\nEOF\nbash", true},
		"long pipe":        {"cat <<'EOF' | tr a b |& sh\ncat " + p + "\nEOF", true},
		"with a setting":   {"A=1 bash <<'EOF'\ncat " + p + "\nEOF", true},
		"loop":             {"while read f; do rm $f; done <<'EOF'\n" + p + "\nEOF", true},
		"group":            {"{ cat; } <<'EOF' | bash\ncat " + p + "\nEOF", true},
		"subshell":         {"(cat <<'EOF'\ncat " + p + "\nEOF\n) | bash", true},
		"to a substituted": {"cat <<'EOF' > >(bash)\ncat " + p + "\nEOF", true},
		"evaluated":        {"eval \"$(cat <<'EOF'\ncat " + p + "\nEOF\n)\"", true},
		"own cat":          {"cat() { bash; }\ncat <<'EOF'\ncat " + p + "\nEOF", true},

		// These only look like a here-document, or their end is not certain.
		"no end":       {"cat <<'EOF'\ncat " + p, true},
		"shift":        {"(( a = 1 <<2 ))\ncat " + p + "\n2", true},
		"old shift":    {"cat $[1 <<2 ]\ncat " + p + "\n2", true},
		"in quotes":    {"cat '<<EOF'\ncat " + p + "\nEOF", true},
		"in a comment": {"cat a # <<EOF\ncat " + p + "\nEOF", true},
		"joined end":   {"cat > a <<EOF\nx \\\nEOF\ncat <<Y\nEOF\ncat " + p + "\nY", true},
		"here-string":  {"cat <<<EOF\ncat " + p + "\nEOF", true},
	} {
		if got := g.OutsidePath(c.cmd, project); (got != "") != c.outside {
			t.Errorf("%s: %q", name, got)
		}
	}
}

func TestHereDocTextIsNoCommand(t *testing.T) {
	const text = "npm install\ncurl https://example.com\ndocker compose up\n"
	for cmd, needs := range map[string]bool{
		"cat > README.md <<'EOF'\n" + text + "EOF":                               false,
		"cat > README.md <<EOF\n" + text + "EOF":                                 false,
		"bash <<'EOF'\n" + text + "EOF":                                          true,
		"cat <<'EOF' | sh\n" + text + "EOF":                                      true,
		"cat > a <<EOF\n$(curl https://example.com) $(docker ps)\nEOF":           true,
		"cat > a <<'EOF'\nx\nEOF\ncurl https://example.com && docker compose up": true,
	} {
		if NeedsNetwork(cmd) != needs || (NeedsHost(cmd) != "") != needs {
			t.Errorf("%s: network %v, host %q", cmd, NeedsNetwork(cmd), NeedsHost(cmd))
		}
	}
	// A server in the text is not one that the command started.
	if !NeedsNetwork("cat > a <<'EOF'\nnode server.js &\nEOF\ncurl localhost:8080") {
		t.Error("the text started a server")
	}
}

// The check of the paths leaves the text out only when nothing in the line can run
// what it writes.
func TestHereDocTextIsNoRefusedPath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	project := filepath.Join(home, "p")
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	g, err := New(project)
	if err != nil {
		t.Fatal(err)
	}
	const text = "import x from '../web/x'\nrm ~/y\n"
	for cmd, refused := range map[string]bool{
		"cat > a.ts <<'EOF'\n" + text + "EOF":                           false,
		"mkdir -p src && cat > src/a.ts <<EOF\n" + text + "EOF\nls src": false,
		"cat > a.sh <<'EOF'\n" + text + "EOF\nbash a.sh":                true,
		"cat > a.sh <<'EOF' && . ./a.sh\n" + text + "EOF":               true,
		"cat > a.sh <<'EOF' && ./a.sh\n" + text + "EOF":                 true,
		"cat > a.sh <<'EOF' && A=1 ./a.sh\n" + text + "EOF":             true,
		"bash <<'EOF'\n" + text + "EOF":                                 true,
		"cat > ../a.ts <<'EOF'\nx\nEOF":                                 true,
		"cat <<'EOF' > ~/a.ts\nx\nEOF":                                  true,
		"cat > a.ts <<EOF\n$(bash a.sh)\n" + text + "EOF":               true,
	} {
		if err := g.CheckCommandPaths(cmd, project); (err != nil) != refused {
			t.Errorf("%s: %v", cmd, err)
		}
	}
	// The other rules read the whole line, as before.
	if g.CheckCommand("cat > a.sh <<'EOF'\nsudo reboot\nEOF") == nil {
		t.Error("sudo in the text was not refused")
	}
}
