package design

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// Pick is what the page of the app says about the element at a point. The app
// can write anything here: it only helps to find a place in the project.
type Pick struct {
	Tag        string   `json:"tag"`
	Text       string   `json:"text"`
	Selector   string   `json:"selector"`
	Components []string `json:"components"`
	// Clues are where it may come from, the best one first.
	Clues []Clue `json:"clues"`
}

// Clue is one of: a place in a script of the app, a file with a line, or the
// number of a start tag in the page at URL.
type Clue struct {
	URL    string `json:"url,omitempty"`
	Line   int    `json:"line,omitempty"`
	Column int    `json:"column,omitempty"`
	File   string `json:"file,omitempty"`
	Tag    *int   `json:"tag,omitempty"`
	// How is react, script or html.
	How string `json:"how"`
	// Outer says that the clue is about an element around the picked one.
	Outer bool `json:"outer,omitempty"`
}

// Place is a line in a file of the project.
type Place struct {
	File  string `json:"file"`
	Line  int    `json:"line"`
	Code  string `json:"code"`
	How   string `json:"how"`
	Outer bool   `json:"outer,omitempty"`
}

// ErrNoPlace says that no clue led to a file of the project.
var ErrNoPlace = errors.New("the element does not say where it comes from")

const (
	mostClues  = 60
	mostScript = 20 << 20
)

// Find follows the clues to the first place in the project.
func (v *View) Find(ctx context.Context, p Pick) (Place, error) {
	for _, c := range p.Clues[:min(len(p.Clues), mostClues)] {
		var file string
		line := c.Line
		var ok bool
		switch {
		case c.Tag != nil:
			file, line, ok = v.findTag(c)
		case c.File != "":
			file, ok = v.inProject(c.File)
		default:
			file, line, ok = v.findScript(ctx, c)
		}
		if !ok {
			continue
		}
		code, ok := lineOf(file, line)
		if !ok {
			continue
		}
		short, _ := filepath.Rel(v.root, file)
		return Place{File: filepath.ToSlash(short), Line: line, Code: code, How: c.How, Outer: c.Outer}, nil
	}
	return Place{}, ErrNoPlace
}

// inProject is the real path of a file below the project. Installed packages
// are not the project's own.
func (v *View) inProject(name string) (string, bool) {
	real, err := filepath.EvalSymlinks(filepath.FromSlash(name))
	if err != nil || !filepath.IsAbs(real) {
		return "", false
	}
	short, err := filepath.Rel(v.root, real)
	if err != nil || !filepath.IsLocal(short) {
		return "", false
	}
	for _, part := range strings.Split(filepath.ToSlash(short), "/") {
		if part == "node_modules" || strings.HasPrefix(part, ".") && part != "." {
			return "", false
		}
	}
	info, err := os.Stat(real)
	return real, err == nil && info.Mode().IsRegular()
}

func lineOf(file string, line int) (string, bool) {
	b, err := os.ReadFile(file)
	lines := bytes.Split(b, []byte("\n"))
	if err != nil || line < 1 || line > len(lines) {
		return "", false
	}
	code := []rune(strings.TrimSpace(string(lines[line-1])))
	return string(code[:min(len(code), 200)]), true
}

// urlFiles are the files that the app can have served for a path.
func (v *View) urlFiles(urlPath string) []string {
	if abs, ok := strings.CutPrefix(urlPath, "/@fs/"); ok { // Vite, outside its root
		return []string{"/" + strings.TrimPrefix(abs, "/")}
	}
	clean := path.Clean("/" + urlPath)
	var list []string
	for _, dir := range []string{v.folder, filepath.Join(v.folder, "public"), filepath.Join(v.folder, "src")} {
		list = append(list, filepath.Join(dir, clean), filepath.Join(dir, clean+".html"), filepath.Join(dir, clean, "index.html"))
	}
	return list
}

// findTag finds the start tag in the file that the page was made from.
func (v *View) findTag(c Clue) (file string, line int, ok bool) {
	u, err := url.Parse(c.URL)
	if err != nil {
		return "", 0, false
	}
	v.mu.Lock()
	tags := v.pages[u.Path]
	v.mu.Unlock()
	if *c.Tag < 0 || *c.Tag >= len(tags) {
		return "", 0, false
	}
	want := tags[*c.Tag]
	// An app of one page serves its index for every path.
	for _, name := range append(v.urlFiles(u.Path), filepath.Join(v.folder, "index.html")) {
		file, ok := v.inProject(name)
		if !ok {
			continue
		}
		b, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		for _, t := range startTags(b) {
			if t.text == want.text && t.nth == want.nth {
				return file, 1 + bytes.Count(b[:t.at], []byte("\n")), true
			}
		}
	}
	return "", 0, false
}

// findScript asks the app for the script and follows its source map. Without
// one the script must be the file itself.
func (v *View) findScript(ctx context.Context, c Clue) (file string, line int, ok bool) {
	u, err := url.Parse(c.URL)
	if err != nil || !v.isView(u) || strings.Contains(u.Path, "/node_modules/") || strings.HasPrefix(u.Path, "/@") && !strings.HasPrefix(u.Path, "/@fs/") {
		return "", 0, false
	}
	script, ok := v.fetch(ctx, u.Path, u.RawQuery)
	if !ok {
		return "", 0, false
	}
	if at := mapURL(script); at != "" {
		text, inline := inlineMap(at)
		if !inline {
			next, err := u.Parse(at)
			if err != nil || !v.isView(next) {
				return "", 0, false
			}
			if text, ok = v.fetch(ctx, next.Path, next.RawQuery); !ok {
				return "", 0, false
			}
		}
		p, err := original(text, c.Line, c.Column)
		if err != nil {
			return "", 0, false
		}
		source := p.source
		if !filepath.IsAbs(source) {
			source = path.Join(path.Dir(u.Path), source)
		}
		for _, name := range append(v.urlFiles(source), source) {
			if file, ok := v.inProject(name); ok {
				return file, p.line, true
			}
		}
		return "", 0, false
	}
	for _, name := range v.urlFiles(u.Path) {
		if file, ok := v.inProject(name); ok {
			if b, err := os.ReadFile(file); err == nil && bytes.Equal(b, script) {
				return file, c.Line, true
			}
		}
	}
	return "", 0, false
}

func (v *View) fetch(ctx context.Context, urlPath, query string) ([]byte, bool) {
	to := *v.app
	to.Path, to.RawQuery = urlPath, query
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, to.String(), nil)
	if err != nil {
		return nil, false
	}
	req.Header.Set("Sec-Fetch-Dest", "script")
	resp, err := v.client.Do(req)
	if err != nil {
		return nil, false
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, mostScript))
	return b, err == nil && resp.StatusCode == http.StatusOK
}
