package apps

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestDev(t *testing.T) {
	const vite = `"devDependencies":{"vite":"5"}`
	for name, c := range map[string]struct {
		files           map[string]string
		command, folder string
		want            Spec
	}{
		"bun, with the page in web/": {
			files: map[string]string{
				"package.json":       `{"scripts":{"dev":"bun run scripts/dev.ts","dev:web":"bun run vite --config web/vite.config.ts","start":"bun run server.ts"},` + vite + `}`,
				"bun.lock":           "",
				"web/vite.config.ts": "export default defineConfig({\n  server: {\n    port: 5188,\n    proxy: { '/api': { target: 'http://localhost:3001' } },\n  },\n});",
			},
			command: "bun run start", want: Spec{Folder: ".", Command: "bun run dev", Port: 5188},
		},
		"vite without a port": {
			files:   map[string]string{"package.json": `{"scripts":{"dev":"vite"},` + vite + `}`, "vite.config.js": "export default {}"},
			command: "npm run preview", want: Spec{Folder: ".", Command: "npm run dev", Port: 5173},
		},
		"the port of the script": {
			files:   map[string]string{"package.json": `{"scripts":{"develop":"vite --port 4100"},` + vite + `}`, "pnpm-lock.yaml": ""},
			command: "node server.js", want: Spec{Folder: ".", Command: "pnpm run develop", Port: 4100},
		},
		"next": {
			files:   map[string]string{"package.json": `{"scripts":{"dev":"next dev"},"dependencies":{"next":"15"}}`, "yarn.lock": ""},
			command: "yarn start", want: Spec{Folder: ".", Command: "yarn run dev", Port: 3000},
		},
		"only its output says the port": {
			files:   map[string]string{"package.json": `{"scripts":{"dev":"node dev.js"}}`},
			command: "npm start", want: Spec{Folder: ".", Command: "npm run dev"},
		},
		"the folder of the app comes first": {
			files:   map[string]string{"package.json": `{"scripts":{"dev":"turbo dev"}}`, "site/package.json": `{"scripts":{"dev":"vite"},` + vite + `}`, "bun.lockb": ""},
			command: "bun run start", folder: "site", want: Spec{Folder: "site", Command: "bun run dev", Port: 5173},
		},
		"the root when the folder has none": {
			files:   map[string]string{"package.json": `{"scripts":{"dev":"node dev.js"}}`, "dist/a.html": ""},
			command: "python3 -m http.server", folder: "dist", want: Spec{Folder: ".", Command: "npm run dev"},
		},
		"it is the dev version": {
			files: map[string]string{"package.json": `{"scripts":{"dev":"vite"},` + vite + `}`}, command: "npm run dev -- --port 4000",
		},
		"no script for it": {
			files: map[string]string{"package.json": `{"scripts":{"start":"node a.js","dev":" "}}`}, command: "npm start",
		},
		"no package.json":     {command: "python3 -m http.server"},
		"it cannot be read":   {files: map[string]string{"package.json": "{"}, command: "npm start"},
		"a folder outside it": {files: map[string]string{"package.json": "{}"}, command: "npm start", folder: "../.."},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			for file, text := range c.files {
				file = filepath.Join(root, file)
				if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if c.folder == "" {
				c.folder = "."
			}
			if c.want.Command != "" {
				c.want.Project = root
			}
			got, ok := devOf(Spec{Project: root, Folder: c.folder, Command: c.command})
			if ok != (c.want.Command != "") || got.Project != c.want.Project || got.Folder != c.want.Folder || got.Command != c.want.Command || got.Port != c.want.Port {
				t.Errorf("got %+v, %v", got, ok)
			}
		})
	}
}

func TestDevOfARunningApp(t *testing.T) {
	m, root := newManager(t)
	if err := os.WriteFile(filepath.Join(root, "package.json"), []byte(`{"scripts":{"dev":"node dev.js"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	port := freePort(t)
	app, err := m.Start(context.Background(), spec(root, serve(port, "ready"), port))
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := m.Dev(app.ID); !ok || got.Command != "npm run dev" || got.Project != root {
		t.Errorf("%+v, %v", got, ok)
	}
	if _, ok := m.Dev("unknown"); ok {
		t.Error("an unknown app has a dev version")
	}
	var none *Manager
	if _, ok := none.Dev(app.ID); ok {
		t.Error("no manager has a dev version")
	}
}
