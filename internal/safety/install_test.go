package safety

import (
	"slices"
	"strings"
	"testing"
)

func TestPlainInstall(t *testing.T) {
	for _, cmd := range []string{
		"npm install --save-dev vitest", " npm i -D 'vitest@^1' @types/node 2>&1 ", "npm ci", "npm uninstall x", "npm install --omit=dev",
		"npm install --save-dev vitest 2>&1 | tail -20", "npm install x | tail -n 5", "npm install x 2>&1|tail -5 ", "npm install --registry https://npm.example.test x",
		"npm install git+https://git.example.test/a/b.git", "npm install owner/repository", "npm install https://example.test/a.tgz", // the lock file shows these
		"pnpm add x", "yarn", "yarn --frozen-lockfile", "yarn add -D x", "bun add x", "pip install -r requirements.txt", "python3 -m pip install requests==2.0", "uv sync", "uv add x", "poetry add x", "composer require a/b",
	} {
		if _, ok := PlainInstall(cmd); !ok {
			t.Errorf("%q is a plain install", cmd)
		}
	}
	for _, cmd := range []string{
		"", "npm", "npm run build", "npm exec x", "npx x", "npm install x && node y.js", "npm install x; true", "npm install x | tee log",
		"npm install x | tail -5; true", "npm install x | tail -5 || true", "npm install x | tail -f", "npm install x | tail file", "npm install x | tail -5 file", "npm install x | head -5", "npm install x | tail -5 | cat", "npm install x | cat | tail -5",
		"npm install x |& tail -5", "npm install x || tail -5", "npm install x | tail", "npm install x | tail -5 && node y.js", "npm install x | tail -5 &&", "npm install 'x | tail -5", "npm install x # | tail -5", "npm install x \\| tail -5", "npm install x >| tail -5",
		"node y.js | tail -5", "| tail -5", "npm install x > log", "npm install x &", "(npm install x)",
		"npm install $X", "npm install \"$(cat x)\"", "npm install `cat x`", "npm install x\nnode y.js", "X=1 npm install x", "cd web && npm install", "env npm install x", "sudo npm install x", "./npm install x",
		"npm --prefix web install x", "npm install --prefix ../x y", "npm install -g x", "npm install --script-shell ./x.sh y", "npm install --userconfig x y", "npm install --node-options=--require=./x.js y", "npm install --registry",
		"npm install ./local", "npm install ../x", "npm install /tmp/x", "npm install ~/x", "npm install x.tgz", "npm install x@file:../x", "npm install file:x", "npm link x", "npm install x*", "npm install {a,b}", "npm install # x",
		"pnpm add https://example.test/a.tgz", "yarn add owner/repository", "bun add github:a/b", "pip install -e .", "pip install --target x y", "pip install git+https://example.test/x", "pip install ./x.whl",
		"go get example.test/x", "cargo add x", "bundle install", "npm 'install x' && y", "npm install \"x",
	} {
		if _, ok := PlainInstall(cmd); ok {
			t.Errorf("%q is no plain install", cmd)
		}
	}
	in, _ := PlainInstall("npm install x")
	if !slices.Equal(in.Folders, []string{"node_modules"}) || !slices.Equal(in.Locks, []string{"package-lock.json", "npm-shrinkwrap.json"}) {
		t.Errorf("%+v", in)
	}
}

func TestRunsOnInstall(t *testing.T) {
	for text, want := range map[string]bool{
		`{}`: false, `{"scripts":{"test":"x"}}`: false, `{"scripts":{"postinstall":" "}}`: false,
		`{"scripts":{"postinstall":"x"}}`: true, `{"scripts":{"prepare":"x"}}`: true, `{"workspaces":["a"]}`: true, `{"scripts":[]}`: true, `{`: true,
	} {
		if got := RunsOnInstall([]byte(text)); got != want {
			t.Errorf("%s: %v", text, got)
		}
	}
	for rel, want := range map[string]bool{".npmrc": true, "web/.npmrc": true, "slug.js": false, "package.json": false} {
		if got := SteersInstall(rel); got != want {
			t.Errorf("%s steers an install: %v", rel, got)
		}
	}
}

func TestPackageAt(t *testing.T) {
	for rel, want := range map[string]string{
		"node_modules/a/i.js": "node_modules/a", "node_modules/@s/a/lib/i.js": "node_modules/@s/a", "node_modules/a": "node_modules/a",
		"node_modules/a/node_modules/b/i.js": "node_modules/a/node_modules/b", "web/node_modules/a/i.js": "web/node_modules/a",
		"vendor/a/b/i.php": "vendor/a/b", ".venv/lib/python3/site-packages/a-1.dist-info/RECORD": ".venv/lib/python3/site-packages/a-1.dist-info",
		// These are in no package.
		"node_modules/.bin/a": "-", "node_modules/.package-lock.json": "-", "node_modules/@s": "-", "vendor/bin/a": "-", "vendor/autoload.php": "-", "src/a.js": "-", ".venv/bin/a": "-",
	} {
		unit, real := PackageAt(rel)
		if want == "-" && real || want != "-" && (!real || unit != want) {
			t.Errorf("%s is in %q, %v, want %q", rel, unit, real, want)
		}
	}
	for rel, want := range map[string]bool{"node_modules/.bin/a": true, "web/node_modules/.bin/a": true, ".venv/bin/a": true, "node_modules/a/.bin/b": false, "bin/a": false} {
		if got := InstalledProgram(rel); got != want {
			t.Errorf("%s is a program: %v", rel, got)
		}
	}
}

// lockOf is a package-lock.json with these entries.
func lockOf(entries ...string) []byte {
	return []byte(`{"lockfileVersion":3,"packages":{"":{"name":"app"},` + strings.Join(entries, ",") + `}}`)
}

const goodEntry = `"node_modules/good":{"version":"1.0.0","resolved":"https://registry.npmjs.org/good/-/good-1.0.0.tgz","integrity":"sha512-x"}`

func TestReadPackageLockSources(t *testing.T) {
	for name, tc := range map[string]struct{ entry, why string }{
		"registry":          {`"node_modules/x":{"resolved":"https://registry.npmjs.org/x/-/x-1.tgz"}`, ""},
		"large letters":     {`"node_modules/x":{"resolved":"https://REGISTRY.npmjs.org/x/-/x-1.tgz"}`, ""},
		"the project's own": {`"node_modules/x":{"resolved":"https://npm.example.test/x.tgz"}`, ""},
		"in the one above":  {`"node_modules/x":{"version":"1","inBundle":true}`, ""},
		"another server":    {`"node_modules/x":{"resolved":"https://evil.test/x.tgz"}`, "no registry of this project"},
		"looks the same":    {`"node_modules/x":{"resolved":"https://registry.npmjs.org.evil.test/x.tgz"}`, "no registry of this project"},
		"user name":         {`"node_modules/x":{"resolved":"https://registry.npmjs.org@evil.test/x.tgz"}`, "user name"},
		"another port":      {`"node_modules/x":{"resolved":"https://registry.npmjs.org:444/x.tgz"}`, "no registry of this project"},
		"git":               {`"node_modules/x":{"resolved":"git+ssh://git@github.com/a/x.git#abc"}`, "git"},
		"git over https":    {`"node_modules/x":{"resolved":"git+https://registry.npmjs.org/a/x"}`, "git"},
		"a repository":      {`"node_modules/x":{"resolved":"https://registry.npmjs.org/a/x.git"}`, "git"},
		"plain http":        {`"node_modules/x":{"resolved":"http://registry.npmjs.org/x.tgz"}`, "plain http"},
		"http in capitals":  {`"node_modules/x":{"resolved":"HTTP://registry.npmjs.org/x.tgz"}`, "plain http"},
		"a file":            {`"node_modules/x":{"resolved":"file:../x.tgz"}`, "file"},
		"a file address":    {`"node_modules/x":{"resolved":"file:///tmp/x.tgz"}`, "address"},
		"a folder":          {`"node_modules/x":{"resolved":"../x","link":true}`, "folder"},
		"nothing":           {`"node_modules/x":{"version":"1.0.0"}`, "does not say"},
		"another spelling":  {`"node_modules/x":{"version":"1.0.0","Resolved":"https://registry.npmjs.org/x.tgz"}`, "does not say"},
		"below a workspace": {`"web/node_modules/x":{"resolved":"https://evil.test/x.tgz"}`, "no registry of this project"},
	} {
		got, err := ReadPackageLock(nil, lockOf(goodEntry, tc.entry), []string{"npm.example.test"})
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if tc.why == "" {
			if len(got.Odd) != 0 {
				t.Errorf("%s: %+v", name, got.Odd)
			}
			continue
		}
		if len(got.Odd) != 1 || !strings.Contains(got.Odd[0].Path, "node_modules/x") || !strings.Contains(got.Odd[0].Why, tc.why) {
			t.Errorf("%s: %+v, want %q", name, got.Odd, tc.why)
		}
	}
}

func TestReadPackageLock(t *testing.T) {
	const script = `"node_modules/s":{"version":"1","resolved":"https://registry.npmjs.org/s.tgz","hasInstallScript":true}`
	const odd = `"node_modules/o":{"version":"1","resolved":"https://evil.test/o.tgz"}`
	read := func(before, after []byte) PackageLock {
		t.Helper()
		got, err := ReadPackageLock(before, after, nil)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := read(nil, lockOf(goodEntry, script)).String(); got != "2 packages listed, all at registry.npmjs.org, 1 with an install script" {
		t.Error(got)
	}
	// What was there before is not new, whatever it is.
	got := read(lockOf(goodEntry, odd), lockOf(goodEntry, odd, script))
	if s := got.String(); len(got.Odd) != 0 || s != "1 package added or changed of 3 listed, all at registry.npmjs.org, 1 with an install script" {
		t.Errorf("%s, %+v", s, got.Odd)
	}
	// The same package from another place is a change.
	if got := read(lockOf(goodEntry), lockOf(strings.Replace(goodEntry, "registry.npmjs.org", "evil.test", 1))); len(got.Odd) != 1 || got.Odd[0].From != "https://evil.test/good/-/good-1.0.0.tgz" {
		t.Errorf("%+v", got)
	}
	// npm 6 reads another list of the same file.
	old := func(from string) []byte {
		return []byte(`{"packages":{` + goodEntry + `},"dependencies":{"good":{"version":"1.0.0","dependencies":{"in":{"resolved":"` + from + `"}}}}}`)
	}
	if got := read(nil, old("git+https://evil.test/x")); len(got.Odd) != 1 || !strings.Contains(got.Odd[0].Why, "npm 6") {
		t.Errorf("%+v", got.Odd)
	}
	if got := read(nil, old("https://registry.npmjs.org/in.tgz")); len(got.Odd) != 0 {
		t.Errorf("%+v", got.Odd)
	}
	for _, bad := range []string{"", "x", "{}", `{"packages":[]}`, `{"packages":{"node_modules/x":{"resolved":1}}}`} {
		if _, err := ReadPackageLock(nil, []byte(bad), nil); err == nil {
			t.Errorf("%q was read", bad)
		}
	}
}

func TestRegistries(t *testing.T) {
	got := Registries([]byte("; note\nregistry = https://NPM.example.test/a/\n@s:registry=\"https://s.example.test\"\n//npm.example.test/:_authToken=no\nregistry=https://${HOST}/\nproxy=https://proxy.test\n"))
	if !slices.Equal(got, []string{"npm.example.test", "s.example.test"}) {
		t.Error(got)
	}
}

func TestInstallAgain(t *testing.T) {
	for cmd, want := range map[string]string{
		"npm install next@16": "npm install", "npm ci": "npm install", "npm uninstall x": "npm install", "npm i -D x --ignore-scripts --legacy-peer-deps": "npm install --ignore-scripts --legacy-peer-deps",
		"npm install x --force=false": "npm install", "npm install x --omit=dev --registry https://npm.example.test": "npm install", "pnpm add x": "pnpm install", "yarn": "yarn install", "bun add x": "bun install",
		"uv add x": "uv sync", "poetry add x": "poetry install", "composer require a/b --no-scripts": "composer install --no-scripts", "pip install -r requirements.txt": "", "python3 -m pip install x": "",
	} {
		if in, ok := PlainInstall(cmd); !ok || in.Again != want {
			t.Errorf("%q again is %q, want %q", cmd, in.Again, want)
		}
		if want != "" {
			if again, ok := PlainInstall(want); !ok || again.Again != want {
				t.Errorf("%q is no plain install", want)
			}
		}
	}
}
