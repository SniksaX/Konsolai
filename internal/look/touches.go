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
	// codeEnds is code that can write a page itself. Nobody sees in it whether it does.
	codeEnds = []string{".js", ".mjs", ".cjs", ".ts", ".mts", ".cts", ".go", ".py", ".rb", ".php", ".java", ".kt", ".scala", ".cs", ".fs", ".rs",
		".ex", ".exs", ".clj", ".pl", ".lua", ".dart", ".swift"}
	// starts are the scripts of a package.json that run the app, the best first.
	starts = []string{"dev", "start:dev", "develop", "start"}
	// served are folders whose pages a server beside them gives out.
	served = []string{"public", "static", "www"}

	reScript = regexp.MustCompile(`(?is)<script\b[^>]*\bsrc\s*=\s*["']?([^"'\s>]+)`)
)

// beside reports a file that no page is made of: a test, a story or a document.
func beside(file string) bool {
	return safety.IsTestFile(file) || strings.Contains(path.Base(file), ".stories.") || slices.Contains(strings.Split(path.Dir(file), "/"), "docs")
}

// Writes returns those of the files that can write a page on the server. They count
// only when the model says that a page changed.
func Writes(files []string) (out []string) {
	for _, f := range files {
		if !beside(f) && slices.Contains(codeEnds, strings.ToLower(path.Ext(f))) {
			out = append(out, f)
		}
	}
	return out
}

// Touches returns those of the files that change a page. A change of the server
// alone is none, see Writes.
func Touches(files []string, read Read) (out []string) {
	for _, f := range files {
		ext := strings.ToLower(path.Ext(f))
		switch {
		case beside(f):
		case slices.Contains(pageEnds, ext),
			slices.Contains(pictureEnds, ext) && besidePage(f, read),
			slices.Contains(scriptEnds, ext) && scriptOfPage(f, read):
			out = append(out, f)
		}
	}
	return out
}

// IsPage reports a file that is a page or its style.
func IsPage(file string) bool {
	return !beside(file) && slices.Contains(pageEnds, strings.ToLower(path.Ext(file)))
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
			// A server above gives out the pages of such a folder, and the data that they ask
			// for. Without it they show only errors.
			if start := script(path.Dir(dir), read); start != "" && slices.Contains(served, path.Base(dir)) {
				return Place{Dir: path.Dir(dir), Job: Job{Start: start}}, true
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
	scripts := scriptsOf(dir, read)
	for _, name := range starts {
		if strings.TrimSpace(scripts[name]) != "" {
			return runner(dir, read) + name
		}
	}
	return ""
}

// runner is how the package manager of dir runs a script.
func runner(dir string, read Read) string {
	for file, run := range map[string]string{"bun.lock": "bun run ", "bun.lockb": "bun run ", "pnpm-lock.yaml": "pnpm run ", "yarn.lock": "yarn run "} {
		if _, there := read(path.Join(dir, file)); there {
			return run
		}
	}
	return "npm run "
}

// devServer matches a program that builds the pages itself, each time they are
// asked for.
var devServer = regexp.MustCompile(`(?:^|[\s/])(?:next|nuxt|nuxi|astro|remix|react-router|gatsby|vinxi)\s+(?:dev|develop)\b|(?:^|[\s/])vite(?:\s+(?:dev|serve|-.*))?\s*$|react-scripts\s+start|(?:^|[\s/])ng\s+serve|webpack(?:-dev-server|\s+serve)`)

// runsScript finds the name of the script in a command of a package manager.
var runsScript = regexp.MustCompile(`^\s*(?:npm|pnpm|yarn|bun)\s+(?:run\s+)?([\w:.-]+)`)

func scriptsOf(dir string, read Read) map[string]string {
	text, _ := read(path.Join(dir, "package.json"))
	var pkg struct{ Scripts map[string]string }
	_ = json.Unmarshal(text, &pkg)
	return pkg.Scripts
}

// Dev reports a command that starts the dev server of the package.json in dir.
func Dev(command, dir string, read Read) bool {
	if m := runsScript.FindStringSubmatch(command); m != nil {
		return slices.Contains([]string{"dev", "start:dev", "develop"}, m[1]) || devServer.MatchString(scriptsOf(dir, read)[m[1]])
	}
	return devServer.MatchString(command)
}

// Built is the command that starts the app of a package.json from its build
// output, or "".
func Built(dir string, read Read) string {
	scripts := scriptsOf(dir, read)
	for _, name := range []string{"start", "preview"} {
		if text := strings.TrimSpace(scripts[name]); text != "" && !devServer.MatchString(text) {
			return runner(dir, read) + name
		}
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
