package safety

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// textReaders only pass on or search what they read. For any other reader of a
// here-document, such as a shell or python, the text can be a program.
var textReaders = map[string]bool{
	"cat": true, "tee": true, "head": true, "tail": true, "tr": true, "cut": true, "grep": true, "uniq": true, "nl": true, "fold": true, "rev": true, "tac": true, "column": true,
}

// startNothing are the other programs that never run a file.
var startNothing = map[string]bool{"echo": true, "printf": true, "mkdir": true, "touch": true, "ls": true, "true": true}

// reUnsure is what the reader below cannot follow for certain.
var reUnsure = regexp.MustCompile("`|\\$\\(|[<>]\\(|\\(\\(|\\$\\[|\\$'|\\$\"|[\r\x00]")

// docText is the place of a here-document's text, with the line that ends it.
type docText struct {
	hereDoc
	from, to int
	closed   bool
}

// withoutDocText leaves out the text of every here-document that is plain data:
// a word in it is no path and no command. What the shell itself runs in such a
// text, $(...) and backticks, stays as lines of their own. The text stays when a
// program other than textReaders gets it, and when the line is not certain.
func withoutDocText(cmd string) string {
	text, _, _ := cutDocText(cmd)
	return text
}

// withoutWrittenText is withoutDocText for a line that cannot run what it writes:
// each of its commands is in one of the lists above, and no text has $(...).
func withoutWrittenText(cmd string) string {
	text, all, p := cutDocText(cmd)
	if !all {
		return cmd
	}
	for _, c := range p.cmds {
		if len(c.words) == 0 {
			continue
		}
		if name := c.firstName(); !textReaders[name] && !startNothing[name] {
			return cmd
		}
	}
	return text
}

// cutDocText does the work of withoutDocText. all says that nothing of the texts
// is left.
func cutDocText(cmd string) (cut string, all bool, p *shellReader) {
	if !strings.Contains(cmd, "<<") {
		return cmd, false, nil
	}
	p = &shellReader{s: cmd}
	p.read(0)
	var line, out strings.Builder
	last := 0
	for _, d := range p.texts {
		if !d.closed {
			return cmd, false, nil
		}
		body := strings.TrimRight(strings.TrimSuffix(strings.TrimRight(cmd[d.from:d.to], "\n"), d.end), "\t")
		if !d.quoted && strings.HasSuffix(body, "\\\n") {
			return cmd, false, nil // the shell joins this line with the one that seems to end the text
		}
		line.WriteString(cmd[last:d.from])
		out.WriteString(cmd[last:d.from])
		last = d.to
		runs, ok := "", p.readsText(d.cmd)
		if ok && !d.quoted {
			runs, ok = substitutions(cmd[d.from:d.to])
		}
		if !ok {
			runs = cmd[d.from:d.to]
		}
		out.WriteString(runs)
	}
	line.WriteString(cmd[last:])
	out.WriteString(cmd[last:])
	if p.grouped || reUnsure.MatchString(line.String()) || reParamOp.MatchString(line.String()) {
		return cmd, false, nil
	}
	return out.String(), out.Len() == line.Len(), p
}

// firstName is the name of the command, without a system folder in front.
func (c shellCommand) firstName() string {
	name := c.words[0].text
	if systemBinDirs[filepath.Dir(name)] {
		name = filepath.Base(name)
	}
	return name
}

// readsText reports that command i and all that it pipes into are textReaders.
func (p *shellReader) readsText(i int) bool {
	for ; i < len(p.cmds); i++ {
		if len(p.cmds[i].words) == 0 || !textReaders[p.cmds[i].firstName()] {
			return false
		}
		if !p.cmds[i].pipes {
			return true
		}
	}
	return false
}

// substitutions returns the commands that the shell runs in an unquoted text,
// one a line. ok is false when they cannot be read for certain.
func substitutions(text string) (runs string, ok bool) {
	var b strings.Builder
	for i := 0; i < len(text); {
		size, closing := 0, byte(0)
		switch {
		case text[i] == '\\':
			i += 2
			continue
		case text[i] == '`':
			size, closing = 1, '`'
		case strings.HasPrefix(text[i:], "$("):
			size, closing = 2, ')'
		default:
			i++
			continue
		}
		p := &shellReader{s: text, i: i + size}
		p.read(closing)
		// The text ends with a line break, so an open one ends there.
		if p.grouped || len(p.docs)+len(p.texts) > 0 || text[p.i-1] != closing {
			return "", false
		}
		inner := text[i+size : p.i-1]
		if reUnsure.MatchString(inner) || closing == '`' && strings.Contains(inner, `\`) {
			return "", false
		}
		b.WriteString(inner + "\n")
		i = p.i
	}
	return b.String(), true
}

// quotedEnd reports a here-document whose text the shell does not change.
func quotedEnd(w quotedWord) bool {
	return slices.Contains(w.quote, quoteLiteral) || slices.Contains(w.quote, quoteDouble)
}
