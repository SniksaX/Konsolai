package look

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

func files(m map[string]string) Read {
	return func(rel string) ([]byte, bool) {
		s, ok := m[rel]
		return []byte(s), ok
	}
}

func TestTouches(t *testing.T) {
	plain := map[string]string{"index.html": `<script src="app.js?v=2"></script><script type="module" src="./main.mjs"></script>`, "app.js": "", "main.mjs": `import { sum } from "./sum.mjs"`, "server.js": "", "sum.mjs": ""}
	vite := map[string]string{"web/index.html": `<script type="module" src="/src/main.ts"></script>`, "server/index.ts": ""}
	public := map[string]string{"public/index.html": `<script src="/js/app.js"></script>`, "server.js": ""}
	server := map[string]string{"main.go": ""}
	for _, c := range []struct {
		in       map[string]string
		yes, not string
	}{
		{plain, "index.html app.js main.mjs sum.mjs logo.png css/a.css", "server.js app.test.js docs/shot.png README.md package.json .env"},
		{vite, "web/index.html web/src/main.ts web/src/deep/util.ts web/src/App.tsx web/public/logo.svg", "server/index.ts web/vite.config.ts web/src/App.test.tsx"},
		{public, "public/js/app.js public/js/more.js public/logo.png", "server.js lib/db.js"},
		{server, "templates/list.gohtml static/main.css", "main.go static/app.js static/logo.png"},
	} {
		yes := strings.Fields(c.yes)
		if got := Touches(append(slices.Clone(yes), strings.Fields(c.not)...), files(c.in)); !slices.Equal(got, yes) {
			t.Errorf("%v\nwant %v", got, yes)
		}
	}
}

// Code of a server can write a page. Tests, documents and data never do.
func TestWrites(t *testing.T) {
	yes := strings.Fields("server.mjs src/views.mjs main.go app/views.py")
	if got := Writes(append(slices.Clone(yes), strings.Fields("README.md package.json tests/http.test.mjs docs/build.js src/card.stories.ts data.json main_test.go")...)); !slices.Equal(got, yes) {
		t.Errorf("%v\nwant %v", got, yes)
	}
}

func TestWithout(t *testing.T) {
	for name, c := range map[string]struct {
		in   map[string]string
		file string
		want Place
		ok   bool
	}{
		"plain":       {map[string]string{"index.html": "<p>"}, "index.html", Place{Dir: "."}, true},
		"style":       {map[string]string{"site/index.html": "<p>"}, "site/css/a.css", Place{Dir: "site"}, true},
		"other page":  {map[string]string{"index.html": "<p>", "help/a.html": "<p>"}, "help/a.html", Place{Dir: ".", Job: Job{Path: "/help/a.html"}}, true},
		"below":       {map[string]string{"site/index.html": "<p>", "site/help/a.html": "<p>"}, "site/help/a.html", Place{Dir: "site", Job: Job{Path: "/help/a.html"}}, true},
		"alone":       {map[string]string{"a/b.html": "<p>"}, "a/b.html", Place{Dir: "a", Job: Job{Path: "/b.html"}}, true},
		"npm":         {map[string]string{"package.json": `{"scripts":{"start":"x","dev":"vite"}}`, "index.html": "<p>"}, "src/App.tsx", Place{Dir: ".", Job: Job{Start: "npm run dev"}}, true},
		"pnpm":        {map[string]string{"web/package.json": `{"scripts":{"start":"x"}}`, "web/pnpm-lock.yaml": ""}, "web/src/App.tsx", Place{Dir: "web", Job: Job{Start: "pnpm run start"}}, true},
		"only a test": {map[string]string{"package.json": `{"scripts":{"test":"x"}}`, "index.html": "<p>"}, "a.css", Place{Dir: "."}, true},
		"served":      {map[string]string{"package.json": `{"scripts":{"start":"node server.js"}}`, "public/index.html": "<p>"}, "public/app.js", Place{Dir: ".", Job: Job{Start: "npm run start"}}, true},
		"served, one": {map[string]string{"shop/package.json": `{"scripts":{"start":"x"}}`, "shop/public/index.html": "<p>"}, "shop/public/css/a.css", Place{Dir: "shop", Job: Job{Start: "npm run start"}}, true},
		"not served":  {map[string]string{"package.json": `{"scripts":{"start":"x"}}`, "site/public/index.html": "<p>"}, "site/public/a.css", Place{Dir: "site/public"}, true},
		"needs build": {map[string]string{"index.html": `<script src="/src/main.tsx"></script>`}, "src/App.tsx", Place{}, false},
		"nothing":     {map[string]string{}, "templates/a.gohtml", Place{}, false},
	} {
		if got, ok := Without([]string{c.file}, files(c.in)); !reflect.DeepEqual(got, c.want) || ok != c.ok {
			t.Errorf("%s: %+v %v", name, got, ok)
		}
	}
}

// The built app is started by its own script, and never by one that is a dev
// server too.
func TestBuiltAndDev(t *testing.T) {
	pkg := func(scripts string) map[string]string {
		return map[string]string{"package.json": `{"scripts":{` + scripts + `}}`}
	}
	for name, c := range map[string]struct {
		in      map[string]string
		command string
		dev     bool
		built   string
	}{
		"next":            {pkg(`"dev":"next dev","build":"next build","start":"next start"`), "npm run dev", true, "npm run start"},
		"vite":            {pkg(`"dev":"vite","build":"vite build","preview":"vite preview"`), "npm run dev -- --port 4000", true, "npm run preview"},
		"other name":      {pkg(`"web":"next dev -p 4000","start":"next start"`), "npm run web", true, "npm run start"},
		"by hand":         {pkg(`"start":"next start"`), "npx next dev", true, "npm run start"},
		"vite by hand":    {pkg(`"preview":"vite preview"`), "npx vite --port 4000", true, "npm run preview"},
		"started already": {pkg(`"dev":"next dev","start":"next start"`), "npm run start", false, "npm run start"},
		"another server":  {pkg(`"dev":"next dev","start":"next start"`), "node api/dev.js", false, "npm run start"},
		"start is dev":    {pkg(`"start":"react-scripts start","build":"react-scripts build"`), "npm start", true, ""},
		"no start":        {pkg(`"dev":"next dev","build":"next build"`), "npm run dev", true, ""},
		"no package":      {map[string]string{}, "npm run dev", true, ""},
	} {
		if got := Dev(c.command, ".", files(c.in)); got != c.dev {
			t.Errorf("%s: dev %v, want %v", name, got, c.dev)
		}
		if got := Built(".", files(c.in)); got != c.built {
			t.Errorf("%s: built %q, want %q", name, got, c.built)
		}
	}
	bun := pkg(`"start":"next start"`)
	bun["bun.lock"] = ""
	if got := Built(".", files(bun)); got != "bun run start" {
		t.Errorf("with bun: %q", got)
	}
}
