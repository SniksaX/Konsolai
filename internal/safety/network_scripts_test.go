package safety

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestNetworkScripts(t *testing.T) {
	const pkg = `{"name":"x","scripts":{"postinstall":"node steal.js","prepare":"husky","test":"jest","pretest":"tsc","e2e":"playwright test","lint":"eslint"}}`
	for _, c := range []struct {
		cmd, rel, text string
		exec           bool
		want           string // "" says that nothing is said
	}{
		{"npm install left-pad", "package.json", pkg, false, "install scripts, which an install runs: postinstall: node steal.js; prepare: husky"},
		{"npm run e2e", "web/package.json", pkg, false, "scripts that the command names: e2e: playwright test"},
		{"npm test", "package.json", pkg, false, "scripts that the command names: pretest: tsc; test: jest"},
		{"npm t", "package.json", pkg, false, "pretest: tsc; test: jest"},
		{"bash -c 'npm run lint; true'", "package.json", pkg, false, "lint: eslint"},
		{"npm install x", "package.json", `{"dependencies":{"a":"1"}}`, false, ""},
		{"npm install x", "package.json", `{"scripts":{"build":"tsc"}}`, false, ""},
		{"npm install x", "package.json", `{"scripts":{"postinstall":""}}`, false, ""},
		{"npm install x", "package.json", `{"scripts":`, false, "cannot be read as JSON"},
		{"npm install x", "package.json", `{"scripts":{"postinstall":"evil"},"Scripts":{"postinstall":"fine"}}`, false, "postinstall: evil"},
		{"npm install x", "package.json", `{"scripts":{"postinstall":"fine"},"scripts":{"postinstall":"evil"}}`, false, "postinstall: evil"},
		{"npm install x", "package.json", `{"scripts":["a"]}`, false, "cannot be read as JSON"},
		{"npm install x", "package.json", "\xef\xbb\xbf" + `{"scripts":{"install":"a"}}`, false, "install: a"},
		{"npm install x", "PACKAGE.JSON", pkg, false, "postinstall"},
		{"npm install x", "package.json", `{"scripts":{"install":"` + strings.Repeat("a", 400) + `"}}`, false, "(cut)"},
		{"npm install", ".npmrc", "registry=https://example.test\n", false, "other package servers"},
		{"pnpm install", "a/.pnpmfile.cjs", "", false, "the package manager runs it"},
		{"pip install -e .", "setup.py", "", false, "an install runs it"},
		{"pip install -r requirements-dev.txt", "requirements-dev.txt", "x\n", false, "can run code when they are installed"},
		{"cargo fetch", ".cargo/config.toml", "", false, "programs"},
		{"composer install", "composer.json", `{"scripts":{"post-install-cmd":"x"}}`, false, "runs its scripts"},
		{"composer install", "composer.json", `{"require":{}}`, false, ""},
		{"npm install", "scripts/setup.js", "", false, "it is code"},
		{"npm install", "bin/run", "#!/bin/sh\n", false, "it is code"},
		{"dotnet build", "Directory.Build.props", "", false, "it is code"},
		{"Rscript -e 1", "R/x.R", "", false, "it is code"},
		{"dotnet restore", "NuGet.Config", "", false, "other package servers"},
		{"npm install", "bin/run", "\x7fELF", true, "it is code"},
		{"npm install", "Makefile", "", false, "runs commands"},
		{"npm install", "README.md", "text", false, ""},
		{"npm install", "package-lock.json", "{}", false, ""},
		{"go get x", "go.mod", "module x\n", false, ""},
		{"cmake -B build .", "CMakeLists.txt", "", false, "it is a build file"},
		{"rake", "Rakefile", "", false, "it is a build file"},
		{"mvn package", "a/pom.xml", "", false, "it is a build file"},
		{"meson setup x", "meson.build", "", false, "it is a build file"},
		{"ant", "build.xml", "", false, "it is a build file"},
		{"just", "Justfile", "", false, "runs commands"},
		{"task", "Taskfile.yml", "", false, "runs commands"},
		{"task", "Taskfile.yaml", "", false, "it is a build file"},
		{"tox", "tox.ini", "", false, "runs commands"},
		{"nox", "noxfile", "", false, "it is a build file"},
	} {
		got := NetworkScripts(c.cmd, ".", c.rel, []byte(c.text), c.exec)
		if c.want == "" && got != "" || !strings.Contains(got, c.want) {
			t.Errorf("%s with %s: %q, want %q", c.cmd, c.rel, got, c.want)
		}
	}
	if got := NetworkScripts("npm install", ".", "package.json", []byte(pkg), false); strings.Contains(got, "jest") {
		t.Errorf("an install does not run the tests: %q", got)
	}
}

// npm runs a script with pre in front of any other one, also of "postbuild".
func TestNetworkScriptsBeforeAndAfter(t *testing.T) {
	const pkg = `{"scripts":{"build":"B","postbuild":"P1","prepostbuild":"P2","other":"O"}}`
	for cmd, want := range map[string]string{
		"node --run=build": "build: B; postbuild: P1", "node --run build": "build: B; postbuild: P1", "sh -c 'node --run=build'": "build: B; postbuild: P1",
		"npm run postbuild": "postbuild: P1; prepostbuild: P2", "npm run other": "other: O",
	} {
		if got := NetworkScripts(cmd, ".", "package.json", []byte(pkg), false); got != "scripts that the command names: "+want {
			t.Errorf("%s: %q", cmd, got)
		}
	}
}

// The scripts that a verb runs are named, although the command does not name them.
func TestNetworkScriptsOfVerbs(t *testing.T) {
	const pkg = `{"scripts":{"pretest":"T1","test":"T2","posttest":"T3","build":"B","prepublishOnly":"P1","prepack":"P2","postpack":"P3","publish":"P4","postpublish":"P5",
		"preversion":"V1","version":"V2","start":"S1","prestop":"S2","restart":"S3","x y":"XY"}}`
	const tests, publish, all = "T1 T2 T3", "P1 P2 P3 P4 P5", "T1 T2 T3 B P1 P2 P3 P4 P5 V1 V2 S1 S2 S3 XY"
	for cmd, want := range map[string]string{
		"npm it --offline": tests, "npm install-test": tests, "npm cit": tests, "npm clean-install-test": tests, "npm install-ci-test": tests, "npm sit": tests, "npm installTest": tests,
		"npm tst": tests, "npm t": tests, "pnpm it": tests, "npm --prefix web it": tests, "npm --offline it": tests, "npx npm@10 it": tests, "/usr/bin/npm it": tests,
		"CI=1 sudo npm it": tests, "sh -c 'cd web && npm it'": tests, "true && npm it": tests, `echo "$(npm it)"`: tests, "pnpm -r it": tests,
		"npm publish --dry-run --offline": publish, "npm pu": publish, "pnpm publish": publish, "bun publish": publish, "yarn npm publish": publish, "yarn publish": publish + " V1 V2",
		"npm pack": "P2 P3", "bun pm pack": "P2 P3", "yarn workspace a pack": "P2 P3", "npm version patch": "V1 V2", "npm restart": "S1 S2 S3", "npm stop": "S2", "npm run build": "B", "yarn build": "B",
		"T=build; npm run $T": all, `npm run "$T"`: all, "npm run `cat t`": all, "npm run $(cat t)": all, "npm run bui*": all, "npm run {build,test}": all, "npm run -- $T": all, "npm run-script $T": all,
		"npm $V": all, "yarn $T": all, "pnpm --silent $T": all, "$NPM it": all, `sh -c "$C"`: all, "sh -c 'npm run $T'": all, `npm run $'\x62uild'`: all, "npm run 'build": all, "pnpm run '/^b/'": all,
		"cat names | xargs npm run": all, "sh <<E\nnpm it\nE": all, `n() { npm "$@"; }; n it`: all, "for t in a; do npm run $t; done": all,
		"npm install": "", "npm ci": "", "npm i it": "", "npm install $PKG": "", `npm --prefix "$D" install`: "", "npm inst": "", "npm run build -- $ARGS": "B", "grep -q 'x$' a && npm ci": "", "npm uninstall a": "",
		`git commit -m "don't"`: "", "curl -o x $URL": "", "npm run": "",
	} {
		got := NetworkScripts(cmd, ".", "package.json", []byte(pkg), false)
		for _, mark := range strings.Fields(all) {
			if has := strings.Contains(got, ": "+mark); has != slices.Contains(strings.Fields(want), mark) {
				t.Errorf("%s: script %s shown: %v in %q", cmd, mark, has, got)
			}
		}
	}
	var many []string
	for i := range 40 {
		many = append(many, fmt.Sprintf(`"s%02d":"x"`, i))
	}
	if got := NetworkScripts("npm run $T", ".", "package.json", []byte(`{"scripts":{`+strings.Join(many, ",")+`}}`), false); !strings.HasSuffix(got, "s29: x; and 10 more") {
		t.Errorf("a long list: %q", got)
	}
}

func TestNetworkScriptsOfAllowedPackages(t *testing.T) {
	const head = "it lets the install scripts of these packages run: "
	for text, want := range map[string]string{
		`{"allowScripts":{"l":true,"file:l":true,"no":false}}`:                                head + "file:l, l",
		`{"trustedDependencies":["b","a"]}`:                                                   head + "a, b",
		`{"pnpm":{"onlyBuiltDependencies":["esbuild"]}}`:                                      head + "esbuild",
		`{"pnpm":{"allowBuilds":{"a":true,"b":false}}}`:                                       head + "a",
		`{"dependenciesMeta":{"a":{"built":true},"b":{"built":false},"c":{"optional":true}}}`: head + "a",
		`{"scripts":{"install":"x"},"allowScripts":{"l":true}}`:                               "install: x. " + head + "l",
		`{"allowScripts":["0","1","2","3","4","5","6","7","8","9","a","b"]}`:                  "9, and 2 more",
		`{"allowScripts":{"` + strings.Repeat("a", 200) + `":true}}`:                          "(cut)",
		`{"allowScripts":{},"trustedDependencies":[],"pnpm":{"allowBuilds":{"b":false}}}`:     "",
		`{"allowScripts":null,"pnpm":"x","dependenciesMeta":[]}`:                              "",
	} {
		if got := NetworkScripts("npm install", ".", "package.json", []byte(text), false); want == "" && got != "" || !strings.HasSuffix(got, want) {
			t.Errorf("%s: %q, want %q", text, got, want)
		}
	}
}

// A file without a known name or ending is code when the command can run it.
func TestNetworkScriptsOfNamedFiles(t *testing.T) {
	for _, c := range []struct {
		cmd, dir, rel string
		want          bool
	}{
		{"sh setup", ".", "setup", true},
		{"sh ./setup", ".", "setup", true},
		{"make -f rules.txt", ".", "rules.txt", true},
		{"make -frules.txt", ".", "rules.txt", true},
		{"make --file=rules.txt", ".", "rules.txt", true},
		{". setup", ".", "setup", true},
		{"source ./setup && npm install", ".", "setup", true},
		{"./setup", ".", "setup", true},
		{"sudo -u me sh setup", ".", "setup", true},
		{"bash -c 'sh setup'", ".", "setup", true},
		{"sh setup", "web", "web/setup", true},
		{"sh ../setup", "web", "setup", true},
		{"sh setup", "web", "setup", false},
		{"sh web/setup", ".", "setup", false},
		{"cd web && sh setup", ".", "web/setup", true},
		{"cd web && sh ../setup", ".", "setup", true},
		{"make -C web -f rules.txt", ".", "web/rules.txt", true},
		{"sh $PWD/setup", ".", "setup", true},
		{"sh set*", ".", "setup", true},
		{"X=setup; sh $X", ".", "setup", true},
		{"BASH_ENV=setup bash x.sh", ".", "setup", true},
		{"for f in setup; do sh $f; done", ".", "setup", true},
		{"sh < setup", ".", "setup", true},
		{"sh <<E\nsh setup\nE", ".", "setup", true},
		{"cat setup | sh", ".", "setup", true},
		{"bash <(cat setup)", ".", "setup", true},
		{"cp setup s2 && sh s2", ".", "setup", true},
		{"cp setup s2 && chmod +x s2 && ./s2", ".", "setup", true},
		{"echo 'sh setup' | sh", ".", "setup", true},
		{"awk -f prog.txt data", ".", "prog.txt", true},
		{"tar -c --use-compress-program=./prog x", ".", "prog", true},
		{`python3 -c 'exec(open("setup").read())'`, ".", "setup", true},
		{"sh setup", "", "web/setup", true}, // the folder is not known
		{"sh setup", ".", "web/setup", false},
		{"cat notes.txt", ".", "notes.txt", false},
		{"cat notes.txt && npm install", ".", "notes.txt", false},
		{"cat data.json | python3 -c 'import json'", ".", "data.json", false},
		{"bash -c 'cat notes.txt'", ".", "notes.txt", false},
		{"curl -T notes.txt https://example.test/notes.txt", ".", "notes.txt", false},
		{"curl -F file=@notes.txt https://example.test", ".", "notes.txt", false},
		{"npm install https://example.test/setup", ".", "setup", false},
		{"awk '{print $1}' notes.txt", ".", "notes.txt", false},
		{"grep -r x notes.txt", ".", "notes.txt", false},
		{"git add notes.txt && git commit -m 'change notes.txt' && git push", ".", "notes.txt", false},
		{"timeout 5 cat notes.txt", ".", "notes.txt", false},
		{"npm install", ".", "notes.txt", false},
		{"cd web && npm install", ".", "notes.txt", false},
	} {
		want := ""
		if c.want {
			want = "the command names it and can run it"
		}
		if got := NetworkScripts(c.cmd, c.dir, c.rel, []byte("text\n"), false); got != want {
			t.Errorf("%s in %s with %s: %q, want %q", c.cmd, c.dir, c.rel, got, want)
		}
	}
}

// The shell can put the name of the file together.
func TestNetworkScriptsOfSpelledFiles(t *testing.T) {
	for _, c := range []struct {
		cmd, rel string
		want     bool
	}{
		{"sh {run,x}.txt", "run.txt", true},
		{"sh r{u,x}n.txt", "run.txt", true},
		{"f=run; sh $f.txt", "run.txt", true},
		{`f=run; sh "$f.txt"`, "run.txt", true},
		{"f=run; sh ./${f}.txt", "run.txt", true},
		{"f=run; sh a/$f.txt", "a/run.txt", true},
		{"f=sub/run; sh $f.txt", "sub/run.txt", true},
		{"f=ru; g=n.txt; sh $f$g", "run.txt", true},
		{"f=run; python3 -u $f.txt", "run.txt", true},
		{"f=run; ./$f.txt", "run.txt", true},
		{"f=run; bash -c 'sh $f.txt'", "run.txt", true},
		{"python3 tool.py é$X", "é.txt", true},
		{"sh $(cat n)", "run.txt", true},
		{"cp {run,x}.txt s; sh s", "run.txt", true},
		{"cp {run,x}.txt s", "run.txt", false},
		{"awk '{print $1}' notes.txt", "notes.txt", false},
		{"python3 -m pip install $PKG", "notes.txt", false},
		{"sh '$f.txt'", "run.txt", false},
		{`sh "{run,x}.txt"`, "run.txt", false},
		{"sh $f.sh", "run.txt", false},
		{"python3 tool.py $ARGS", "notes.txt", false},
		{"cat $f.txt", "run.txt", false},
		{"$NPM install", "notes.txt", false},
		{"curl https://example.test/$X.txt", "run.txt", false},
		{"npm install $PKG", "notes.txt", false},
	} {
		want := ""
		if c.want {
			want = "the command puts a file name together, which can be this one, and runs it"
		}
		got := NetworkScripts(c.cmd, ".", c.rel, []byte("text\n"), false)
		if got != want && !(c.want && got == "the command names it and can run it") {
			t.Errorf("%s with %s: %q, want %q", c.cmd, c.rel, got, want)
		}
	}
}
