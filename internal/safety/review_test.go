package safety

import "testing"

func TestSteersLater(t *testing.T) {
	for _, p := range []string{"go.mod", "web/package-lock.json", "jest.config.js", "vite.config.ts", ".eslintrc.js", "gradlew", "CMakeLists.txt", "AGENTS.md", "requirements-dev.txt", "tsconfig.build.json", "x/rules.mk"} {
		if !SteersLater(p) {
			t.Errorf("%s: want true", p)
		}
	}
	for _, p := range []string{"main.go", "config.go", "src/app.ts", "docs/readme.md", "internal/config/config.go", "requirements.go"} {
		if SteersLater(p) {
			t.Errorf("%s: want false", p)
		}
	}
}

func TestIsTestFile(t *testing.T) {
	for _, p := range []string{"a_test.go", "pkg/test_x.py", "src/a.test.ts", "src/a.spec.tsx", "tests/run.sh", "x/testdata/in.json", "conftest.py", "src/FooTest.java", "spec/a_spec.rb"} {
		if !IsTestFile(p) {
			t.Errorf("%s: want true", p)
		}
	}
	for _, p := range []string{"main.go", "latest.go", "contest.py", "src/attest.ts", "docs/testing.md"} {
		if IsTestFile(p) {
			t.Errorf("%s: want false", p)
		}
	}
}
