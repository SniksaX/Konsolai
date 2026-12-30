package safety

import (
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// words2set makes a set of the words in s.
func words2set(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.Fields(s) {
		out[w] = true
	}
	return out
}

// checkers are programs that do nothing but test, build, check types or lint.
var checkers = words2set(`pytest py.test unittest nose2 tox nox jest vitest mocha ava tap jasmine karma cypress phpunit pest paratest rspec cucumber ctest bats busted gotestsum
	tsc vue-tsc svelte-check mypy pyright basedpyright pyre pytype phpstan psalm srb py_compile compileall
	eslint oxlint stylelint standard xo prettier biome ruff flake8 pylint pycodestyle pydocstyle bandit black isort rubocop golangci-lint staticcheck govulncheck revive errcheck shellcheck hadolint ktlint detekt checkstyle swiftlint
	ansible-lint yamllint markdownlint markdownlint-cli2 actionlint sqlfluff htmlhint phpcs clang-tidy cppcheck gofmt goimports gofumpt vint luacheck
	tsup rollup esbuild ninja gcc g++ cc c++ clang clang++ javac rustc kotlinc ghc msbuild xcodebuild mvn mvnw ant sbt protoc`)

// builders make their default target when they get none, which is a build.
var builders = words2set("make gmake just task rake gradle gradlew webpack")

// runners start the program that follows, some of them after a word of their own.
var runners = words2set("npx bunx pnpx uv poetry pipenv pdm hatch rye bundle npm pnpm yarn bun turbo nx dotenv cross-env mise")

// interpreters run a script, or code that stands in the line after one of these
// flags.
var interpreters = map[string]*regexp.Regexp{
	"python": regexp.MustCompile(`^-[A-Za-z]*c`),
	"node":   regexp.MustCompile(`^(?:-[pe]+|--eval|--print)(?:=|$)`),
	"bun":    regexp.MustCompile(`^(?:-[pe]+|--eval|--print)(?:=|$)`),
	"tsx":    regexp.MustCompile(`^(?:-[pe]+|--eval|--print)(?:=|$)`),
	"deno":   regexp.MustCompile(`^eval$`),
	"ruby":   regexp.MustCompile(`^-[a-z]*e`),
	"perl":   regexp.MustCompile(`^-[a-zA-Z]*[eE]`),
	"php":    regexp.MustCompile(`^(?:-[rBRE]|--run)$`),
}

// syntaxFlags make an interpreter only read a script and say whether it is right.
var syntaxFlags = map[string]string{"node": "--check -c --test", "php": "-l --syntax-check", "ruby": "-c", "perl": "-c", "bash": "-n", "sh": "-n"}

// reTask matches the name of a script, a target or a subcommand that tests,
// builds, checks types or lints.
var reTask = regexp.MustCompile(`(?i)(?:^|[^a-z])(?:tests?|specs?|check(?:s|er)?|lint(?:er|ing)?|vet|clippy|build|types?|typecheck|tsc|compile|verify|validate|analy[sz]e|ci|e2e|unit|integration|smoke|coverage|nextest|bundle)(?:[^a-z]|$)`)

var reVersioned = regexp.MustCompile(`^(python|ruby|perl|php)[0-9.]+$`)

// interpreter is the name of an interpreter without its version, or "".
func interpreter(word string) string {
	name := filepath.Base(word)
	if m := reVersioned.FindStringSubmatch(name); m != nil {
		name = m[1]
	}
	switch name {
	case "nodejs":
		name = "node"
	case "ts-node":
		name = "tsx"
	}
	if interpreters[name] == nil {
		return ""
	}
	return name
}

// kindOf says of a program that can fail on the project's code whether it is a
// test, a build, a type check or a linter, and whether its code stands in the
// line itself. here says that its input does.
func kindOf(words []quotedWord, here bool) (known, inline bool) {
	args := make([]string, len(words))
	for i, w := range words {
		args[i] = w.text
	}
	for range 4 {
		if len(args) == 0 {
			return false, false
		}
		name, _, _ := strings.Cut(filepath.Base(args[0]), "@") // npx tool@1.2
		rest := args[1:]
		if in := interpreter(args[0]); in != "" && !(in == "bun" && len(rest) > 0 && !strings.HasPrefix(rest[0], "-")) {
			known, inline, module := interpreted(in, rest, here)
			if module == nil {
				return known, inline
			}
			args = module
			continue
		}
		if shells[name] {
			script := firstArgument(rest)
			return script != "" && isTask(script) || slices.Contains(rest, "-n") && script != "", false
		}
		if checkers[name] {
			// One that writes the files has nothing to say about them.
			return !slices.ContainsFunc(rest, func(a string) bool { return a == "--write" || a == "-w" && strings.HasPrefix(name, "go") }), false
		}
		if builders[name] {
			targets := plainArguments(rest)
			return len(targets) == 0 || slices.ContainsFunc(targets, reTask.MatchString), false
		}
		if runners[name] {
			next := rest
			for len(next) > 0 && (strings.HasPrefix(next[0], "-") || reAssign.MatchString(next[0])) {
				next = next[1:]
			}
			if len(next) == 0 {
				return false, false
			}
			switch word := next[0]; word {
			case "run", "exec", "x", "dlx", "run-script":
				if next = next[1:]; word == "run" && len(next) > 0 && !strings.HasPrefix(next[0], "-") && reTask.MatchString(next[0]) {
					return true, false
				}
				for len(next) > 0 && strings.HasPrefix(next[0], "-") {
					next = next[1:]
				}
			case "t", "test", "build", "check", "lint":
				return true, false
			}
			if len(next) > 0 && reTask.MatchString(next[0]) && !strings.Contains(next[0], "/") {
				return true, false
			}
			args = next
			continue
		}
		// A script of the project, or a program with subcommands such as go, cargo
		// or vite.
		if isTask(args[0]) {
			return true, false
		}
		if name == "go" && len(rest) > 1 && rest[0] == "-C" {
			rest = rest[2:]
		}
		if name == "cmake" {
			return slices.Contains(rest, "--build"), false
		}
		return reTask.MatchString(firstArgument(rest)) && !strings.Contains(firstArgument(rest), "."), false
	}
	return false, false
}

// interpreted reads the arguments of an interpreter. module is the command line
// of a module that it starts, such as pytest after "python -m".
func interpreted(name string, args []string, here bool) (known, inline bool, module []string) {
	for i, a := range args {
		switch {
		case interpreters[name].MatchString(a):
			return false, true, nil
		case slices.Contains(strings.Fields(syntaxFlags[name]), a):
			return true, false, nil
		case name == "python" && a == "-m":
			return false, false, append([]string{}, args[i+1:]...)
		case a == "-", a == "--":
			continue
		case strings.HasPrefix(a, "-"):
			continue
		}
		if name == "deno" || isTask(a) {
			return reTask.MatchString(a), false, nil
		}
		// "manage.py test" and the like. The name of a file is no such word.
		sub := firstArgument(args[i+1:])
		return reTask.MatchString(sub) && !strings.ContainsAny(sub, "./"), false, nil
	}
	return false, here, nil
}

// isTask reports the path of a script whose name says that it tests or builds.
func isTask(script string) bool {
	base := path.Base(script)
	if ext := path.Ext(base); ext != base {
		base = strings.TrimSuffix(base, ext)
	}
	return reTask.MatchString(base) || IsTestFile(script)
}

func plainArguments(args []string) (out []string) {
	for _, a := range args {
		if !strings.HasPrefix(a, "-") && !strings.Contains(a, "=") {
			out = append(out, a)
		}
	}
	return out
}

func firstArgument(args []string) string {
	if plain := plainArguments(args); len(plain) > 0 {
		return plain[0]
	}
	return ""
}
