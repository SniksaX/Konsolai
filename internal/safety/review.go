package safety

import (
	"path"
	"strings"
)

// steersNames choose what later builds, tests and installs run, or tell the
// model what to do.
var steersNames = map[string]bool{
	"package.json": true, "go.mod": true, "go.sum": true, "cargo.toml": true, "cargo.lock": true, "package-lock.json": true, "npm-shrinkwrap.json": true,
	"yarn.lock": true, "pnpm-lock.yaml": true, "bun.lockb": true, "requirements.txt": true, "poetry.lock": true, "uv.lock": true, "pipfile": true, "pipfile.lock": true,
	"gemfile": true, "gemfile.lock": true, "composer.json": true, "composer.lock": true, "pom.xml": true, "build.gradle": true, "build.gradle.kts": true,
	"settings.gradle": true, "settings.gradle.kts": true, "gradlew": true, "mvnw": true, "cmakelists.txt": true, "meson.build": true, "rakefile": true, "build.sbt": true,
	"dockerfile": true, "containerfile": true, "docker-compose.yml": true, "docker-compose.yaml": true, "compose.yml": true, "compose.yaml": true, "vagrantfile": true,
	"pytest.ini": true, "sitecustomize.py": true, "usercustomize.py": true, ".gitmodules": true, ".gitattributes": true, ".gitignore": true, ".dockerignore": true,
	"agents.md": true, "konsolai.md": true, "claude.md": true, ".cursorrules": true, "biome.json": true, "deno.json": true, "tsconfig.json": true, ".babelrc": true,
}

// SteersLater reports a file that decides what runs later without running code
// by itself: a manifest, a lock file, a build or test setting, or instructions
// for the model.
func SteersLater(rel string) bool {
	name := strings.ToLower(path.Base(rel))
	if steersNames[name] || strings.HasPrefix(name, "requirements") && strings.HasSuffix(name, ".txt") || strings.HasPrefix(name, "tsconfig.") {
		return true
	}
	if stem, _, ok := strings.Cut(name, ".config."); ok && stem != "" {
		return true // jest.config.js, vite.config.ts
	}
	return strings.HasPrefix(name, ".eslintrc") || strings.HasPrefix(name, ".prettierrc") || strings.HasPrefix(name, ".mocharc") || strings.HasSuffix(name, ".mk") || strings.HasSuffix(name, ".cmake")
}

var testFolders = map[string]bool{"test": true, "tests": true, "__tests__": true, "spec": true, "specs": true, "testdata": true, "__snapshots__": true, "fixtures": true}

// IsTestFile reports a file that decides what a test checks.
func IsTestFile(rel string) bool {
	low := strings.ToLower(rel)
	name := path.Base(low)
	stem := strings.TrimSuffix(name, path.Ext(name))
	if name == "conftest.py" || strings.HasPrefix(name, "test_") || strings.HasSuffix(stem, "_test") || strings.HasSuffix(stem, "_spec") ||
		strings.HasSuffix(stem, ".test") || strings.HasSuffix(stem, ".spec") || strings.HasSuffix(path.Base(rel), "Test.java") || strings.HasSuffix(path.Base(rel), "Tests.cs") {
		return true
	}
	for _, dir := range strings.Split(path.Dir(low), "/") {
		if testFolders[dir] {
			return true
		}
	}
	return false
}
