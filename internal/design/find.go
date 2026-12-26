package design

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// Pick is what the page of the app says about the element at a point. The app
// can write anything here: it only helps to find a place in the project.
type Pick struct {
	Tag        string   `json:"tag"`
	Name       string   `json:"name"`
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
	// Outer says that the clue is about an element around the picked one.
	Outer bool `json:"outer,omitempty"`
}

const (
	mostClues  = 60
	mostScript = 20 << 20
	// mostFolders is where a file is looked for that is not where its address says.
	mostFolders = 500
)

// Find follows the clues to the first line in the project, and returns what the
// user sees and what can go with a message. Without a line it has no File.
func (v *View) Find(ctx context.Context, p Pick) Picked {
	out := Picked{Element: p.Tag, Name: p.Name, Text: p.Text, Selector: p.Selector, Components: p.Components}
	for _, c := range p.Clues[:min(len(p.Clues), mostClues)] {
		var file string
		line := c.Line
		var ok bool
		switch {
		case c.Tag != nil:
			file, line, ok = v.findTag(c)
		case c.File != "":
			file, ok = v.files.path(c.File)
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
		short, _ := filepath.Rel(v.files.Root, file)
		out.File, out.Line, out.Code, out.Around = filepath.ToSlash(short), line, code, c.Outer
		break
	}
	return out.clean()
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
	names := append(v.urlFiles(u.Path), filepath.Join(v.folder, "index.html"))
	for _, name := range append(append(names, v.below(u.Path)...), v.below("index.html")...) {
		file, ok := v.files.path(name)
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
		file, ok := v.sourceFile(source, p.text)
		return file, p.line, ok
	}
	for _, name := range append(v.urlFiles(u.Path), v.below(u.Path)...) {
		if file, ok := v.files.path(name); ok {
			if b, err := os.ReadFile(file); err == nil && bytes.Equal(b, script) {
				return file, c.Line, true
			}
		}
	}
	return "", 0, false
}

// sourceFile is the file of a source. The app can serve a folder below the
// project, such as web/, and two folders can have a file of that name: then the
// text in the source map says which one it is.
func (v *View) sourceFile(source, text string) (string, bool) {
	var direct string
	var others []string
	for i, names := range [][]string{append(v.urlFiles(source), source), v.below(source)} {
		for _, name := range names {
			file, ok := v.files.path(name)
			if !ok {
				continue
			}
			if b, err := os.ReadFile(file); err == nil && text != "" && string(b) == text {
				return file, true
			}
			if i == 0 && direct == "" {
				direct = file
			} else if i > 0 && !slices.Contains(others, file) {
				others = append(others, file)
			}
		}
	}
	switch {
	case direct != "":
		return direct, true
	case len(others) == 1:
		return others[0], true
	}
	// Of several files nothing says which one it is.
	return "", false
}

// below are the files of that name in the folders of the project.
func (v *View) below(urlPath string) (list []string) {
	clean := path.Clean("/" + urlPath)
	left := mostFolders
	var walk func(dir string, deep int)
	walk = func(dir string, deep int) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, e := range entries {
			name := e.Name()
			if left <= 0 || !e.IsDir() || name == "node_modules" || strings.HasPrefix(name, ".") {
				continue
			}
			left--
			next := filepath.Join(dir, name)
			if file := filepath.Join(next, clean); isFile(file) {
				list = append(list, file)
			}
			if deep > 1 {
				walk(next, deep-1)
			}
		}
	}
	walk(v.files.Root, 3)
	return list
}

func isFile(name string) bool {
	info, err := os.Stat(name)
	return err == nil && info.Mode().IsRegular()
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
