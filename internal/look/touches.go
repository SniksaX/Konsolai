package look

import (
	"encoding/json"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/SniksaX/Konsolai/internal/safety"
)

// Read returns a file as the user would keep it. ok is false when there is none.
type Read func(rel string) (text []byte, ok bool)

var (
	// pageEnds are pages, styles and components: a change to one is a change to a
	// page.
	pageEnds = []string{".html", ".htm", ".css", ".scss", ".sass", ".less", ".styl", ".jsx", ".tsx", ".vue", ".svelte", ".astro",
		".ejs", ".hbs", ".njk", ".pug", ".erb", ".gohtml", ".jinja", ".jinja2", ".j2"}
	// usedEnds count only when a page uses them.
	scriptEnds  = []string{".js", ".mjs", ".ts", ".mts"}
	pictureEnds = []string{".svg", ".png", ".jpg", ".jpeg", ".gif", ".webp", ".avif", ".ico", ".woff", ".woff2"}
	// starts are the scripts of a package.json that run the app, the best first.
	starts = []string{"dev", "start:dev", "develop", "start"}

	reScript = regexp.MustCompile(`(?is)<script\b[^>]*\bsrc\s*=\s*["']?([^"'\s>]+)`)
)

// Touches returns those of the files that change a page. A change of the server
// alone is none.
func Touches(files []string, read Read) (out []string) {
	for _, f := range files {
		ext := strings.ToLower(path.Ext(f))
		switch {
		case safety.IsTestFile(f), strings.Contains(path.Base(f), ".stories."), slices.Contains(strings.Split(path.Dir(f), "/"), "docs"):
		case slices.Contains(pageEnds, ext),
			slices.Contains(pictureEnds, ext) && besidePage(f, read),
			slices.Contains(scriptEnds, ext) && scriptOfPage(f, read):
			out = append(out, f)
		}
	}
	return out
}

// up lists the folder of a file and those above it, "." last.
func up(file string) (out []string) {
	for dir := path.Dir(file); ; dir = path.Dir(dir) {
		if out = append(out, dir); dir == "." || dir == "/" {
			return out
		}
	}
}

// startPage finds the index.html of a folder.
func startPage(dir string, read Read) (file string, text []byte) {
	for _, sub := range []string{"", "public"} {
		file = path.Join(dir, sub, "index.html")
		if text, ok := read(file); ok {
			return file, text
		}
	}
	return "", nil
}

func besidePage(file string, read Read) bool {
	return slices.ContainsFunc(up(file), func(dir string) bool {
		page, _ := startPage(dir, read)
		return page != ""
	})
}

// scriptOfPage reports whether the start page above a script loads it, one that
// names it, or one from its folder tree.
func scriptOfPage(file string, read Read) bool {
	name := strings.TrimSuffix(path.Base(file), path.Ext(file))
	for _, dir := range up(file) {
		page, text := startPage(dir, read)
		if page == "" {
			continue
		}
		for _, m := range reScript.FindAllSubmatch(text, -1) {
			src, _, _ := strings.Cut(string(m[1]), "?")
			if strings.Contains(src, "://") || strings.HasPrefix(src, "//") {
				continue
			}
			for _, base := range []string{dir, path.Dir(page)} {
				at := path.Join(base, src)
				if at == file {
					return true
				}
				if folder := path.Dir(at); folder != dir && folder != path.Dir(page) && strings.HasPrefix(file, folder+"/") {
					return true
				}
				if code, ok := read(at); ok && imports(code, name) {
					return true
				}
			}
		}
		if imports(text, name) {
			return true
		}
	}
	return false
}

// imports reports a text that names the script in an import or a script tag.
func imports(code []byte, name string) bool {
	return regexp.MustCompile(`["'/]` + regexp.QuoteMeta(name) + `(\.m?[jt]s)?["'?]`).Match(code)
}

// Place says where a look starts and what it opens.
type Place struct {
	// Dir is the folder of the project in which Job.Start runs or whose pages are
	// shown.
	Dir string
	Job Job
}

// Without finds out how to open the changed page when the model named no command.
// ok is false when nobody knows.
func Without(touched []string, read Read) (p Place, ok bool) {
	for _, file := range touched {
		ext := strings.ToLower(path.Ext(file))
		plain := ext == ".html" || ext == ".htm"
		for _, dir := range up(file) {
			if start := script(dir, read); start != "" {
				return Place{Dir: dir, Job: Job{Start: start}}, true
			}
			if page, text := startPage(dir, read); page != "" && !needsBuild(text) {
				p := Place{Dir: path.Dir(page)}
				if rel, in := strings.CutPrefix("/"+file, strings.TrimSuffix("/"+strings.TrimPrefix(p.Dir, "."), "/")+"/"); plain && in && file != page {
					p.Job.Path = "/" + rel
				}
				return p, true
			}
		}
		if text, there := read(file); plain && there && !needsBuild(text) {
			return Place{Dir: path.Dir(file), Job: Job{Path: "/" + path.Base(file)}}, true
		}
	}
	return Place{}, false
}

// script is the command that starts the app of a package.json, or "".
func script(dir string, read Read) string {
	text, ok := read(path.Join(dir, "package.json"))
	var pkg struct{ Scripts map[string]string }
	if !ok || json.Unmarshal(text, &pkg) != nil {
		return ""
	}
	for _, name := range starts {
		if strings.TrimSpace(pkg.Scripts[name]) == "" {
			continue
		}
		for file, run := range map[string]string{"bun.lock": "bun run ", "bun.lockb": "bun run ", "pnpm-lock.yaml": "pnpm run ", "yarn.lock": "yarn run "} {
			if _, there := read(path.Join(dir, file)); there {
				return run + name
			}
		}
		return "npm run " + name
	}
	return ""
}

// needsBuild reports a page whose scripts no browser can read as they are.
func needsBuild(page []byte) bool {
	return slices.ContainsFunc(reScript.FindAllSubmatch(page, -1), func(m [][]byte) bool {
		src, _, _ := strings.Cut(string(m[1]), "?")
		return slices.Contains([]string{".ts", ".tsx", ".jsx", ".mts"}, strings.ToLower(path.Ext(src)))
	})
}
