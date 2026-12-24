package safety

import (
	"strings"
	"testing"
)

func TestNoTests(t *testing.T) {
	const rule = "\n----------------------------------------------------------------------\n"
	for _, c := range []struct {
		name, output string
		none         bool
	}{
		{"go", "?   \tex/a\t[no test files]\n", true},
		{"go cover", "?   \tex/a\t[no test files]\n?   \tex/b\t[no test files]\n", true},
		{"go filter", "ok  \tex/b\t0.004s [no tests to run]\n", true},
		{"go filter -v", "testing: warning: no tests to run\nPASS\nok  \tex/b\t0.002s [no tests to run]\n", true},
		{"go -json", `{"Action":"output","Package":"ex/b","Output":"testing: warning: no tests to run\n"}` + "\n" + `{"Action":"pass","Package":"ex/b","Elapsed":0.004}` + "\n", true},
		{"go all skipped", "=== RUN   TestS\n    c_test.go:3: no\n--- SKIP: TestS (0.00s)\nPASS\nok  \tex/c\t0.005s\n", true},
		{"go some", "?   \tex/a\t[no test files]\nok  \tex/b\t0.002s\n", false},
		{"go cached", "ok  \tex/b\t(cached)\nok  \tex/c\t0.1s [no tests to run]\n", false},
		{"go -v", "=== RUN   TestB\n--- PASS: TestB (0.00s)\n=== RUN   TestS\n--- SKIP: TestS (0.00s)\nPASS\nok  \tex/b\t0.002s\n", false},
		{"go -json some", `{"Action":"pass","Package":"ex/b","Test":"TestB","Elapsed":0}` + "\n" + `{"Action":"output","Output":"?   \tex/a\t[no test files]\n"}`, false},
		{"go bench", "BenchmarkX-12    \t1000000000\t         0.0000002 ns/op\nPASS\nok  \tex/c\t0.005s\n", false},
		{"go failed", "--- FAIL: TestB (0.00s)\nFAIL\nFAIL\tex/b\t0.002s\n?   \tex/a\t[no test files]\n", false},
		{"go build failed", "# ex/b\nb.go:1: no\nFAIL\tex/b [build failed]\n?   \tex/a\t[no test files]\n", true},

		{"node", "ℹ tests 0\nℹ suites 0\nℹ pass 0\nℹ fail 0\nℹ skipped 0\n", true},
		{"node skipped", "﹣ s (0.6ms) # SKIP\nℹ tests 1\nℹ suites 0\nℹ pass 0\nℹ fail 0\nℹ skipped 1\n", true},
		{"node empty file", "✔ a.test.js (37.92918ms)\nℹ tests 1\nℹ suites 0\nℹ pass 1\nℹ fail 0\n", true},
		{"node", "✔ adds (0.6ms)\nℹ tests 1\nℹ suites 0\nℹ pass 1\nℹ fail 0\n", false},
		{"node one empty file", "✔ a.test.js (37.9ms)\n✔ adds (0.6ms)\nℹ tests 2\nℹ pass 2\nℹ fail 0\n", false},
		{"node failed", "✖ adds (0.6ms)\nℹ tests 1\nℹ pass 0\nℹ fail 1\n", false},
		{"tap", "TAP version 13\n# Subtest: s\nok 1 - s # SKIP\n1..1\n# tests 1\n# pass 0\n# fail 0\n# skipped 1\n", true},
		{"tap", "TAP version 13\nok 1 - s\n1..1\n# tests 1\n# pass 1\n# fail 0\n", false},
		{"tap", "1..0\n", true},

		{"pytest", "collected 0 items\n\n============ no tests ran in 0.01s ============\n", true},
		{"pytest", "============ 3 skipped in 0.01s ============\n", true},
		{"pytest", "collected 5 items / 5 deselected / 0 selected\n\n===== 5 deselected, 1 warning in 0.02s =====\n", true},
		{"pytest", "a.py::test_x\n\n5 tests collected in 0.01s\n", true},
		{"pytest", "collected 5 items\n\na.py .....   [100%]\n\n===== 5 passed, 2 skipped in 0.02s =====\n", false},
		{"pytest -q", ".....  [100%]\n5 passed in 0.02s\n", false},
		{"pytest colour", "\x1b[32m\x1b[1m5 passed\x1b[0m\x1b[32m in 0.02s\x1b[0m\n", false},
		{"unittest", rule + "Ran 0 tests in 0.000s\n\nOK\n", true},
		{"unittest", rule + "Ran 0 tests in 0.000s\n\nNO TESTS RAN\n", true},
		{"unittest", "s" + rule + "Ran 1 test in 0.000s\n\nOK (skipped=1)\n", true},
		{"unittest", "s." + rule + "Ran 2 tests in 0.000s\n\nOK (skipped=1)\n", false},
		{"unittest", "." + rule + "Ran 1 test in 0.000s\n\nOK\n", false},

		{"cargo", "running 0 tests\n\ntest result: ok. 0 passed; 0 failed; 0 ignored; 0 measured; 0 filtered out; finished in 0.00s\n", true},
		{"cargo", "running 2 tests\ntest result: ok. 0 passed; 0 failed; 2 ignored; 0 measured; 0 filtered out\n", true},
		{"cargo", "running 1 test\ntest a ... ok\n\ntest result: ok. 1 passed; 0 failed; 0 ignored\n\nrunning 0 tests\n\ntest result: ok. 0 passed; 0 failed; 0 ignored\n", false},
		{"jest", "No tests found, exiting with code 0\n", true},
		{"jest", "Test Suites: 1 skipped, 0 of 1 total\nTests:       2 skipped, 2 total\nSnapshots:   0 total\n", true},
		{"jest", "Test Suites: 1 passed, 1 total\nTests:       1 skipped, 3 passed, 4 total\n", false},
		{"vitest", "No test files found, exiting with code 0\n", true},
		{"vitest", " Test Files  1 skipped (1)\n      Tests  3 skipped (3)\n", true},
		{"vitest", " Test Files  1 passed (1)\n      Tests  3 passed (3)\n", false},
		{"mocha", "\n\n  0 passing (1ms)\n", true},
		{"mocha", "\n\n  0 passing (1ms)\n  3 pending\n", true},
		{"mocha", "\n\n  5 passing (1ms)\n  1 pending\n", false},
		{"bun", "error: 0 test files matching **{.test,.spec}.{js,ts}\n", true},
		{"bun", "error: regex \"zzz\" matched 0 tests. Searched 1 file (skipping 1 test) [6.00ms]\n", true},
		{"bun", "\n 0 pass\n 1 skip\n 0 fail\nRan 1 test across 1 file. [5.00ms]\n", true},
		{"bun", "\n 1 pass\n 0 fail\nRan 1 test across 1 file. [21.00ms]\n", false},
		{"deno", "ok | 0 passed | 0 failed (1ms)\n", true},
		{"deno", "ok | 3 passed | 0 failed (1ms)\n", false},
		{"playwright", "Error: No tests found\n", true},
		{"playwright", "  3 passed (2.1s)\n", false},
		{"ava", "Couldn't find any files to test\n", true},
		{"npm init", "Error: no test specified\n", true},

		{"maven", "[INFO] No tests to run.\n", true},
		{"maven", "[INFO] Tests are skipped.\n", true},
		{"maven", "Tests run: 0, Failures: 0, Errors: 0, Skipped: 0\n", true},
		{"maven", "[INFO] Tests run: 3, Failures: 0, Errors: 0, Skipped: 3\n", true},
		{"maven", "[INFO] Tests run: 3, Failures: 0, Errors: 0, Skipped: 1, Time elapsed: 0.1 s\n", false},
		{"gradle", "> Task :test NO-SOURCE\n\nBUILD SUCCESSFUL in 1s\n", true},
		{"gradle", "> Task :a:test NO-SOURCE\n> Task :b:test\n\nBUILD SUCCESSFUL in 1s\n", false},
		{"dotnet", "No test is available in /x/a.dll. Make sure that...\n", true},
		{"dotnet", "Passed!  - Failed:     0, Passed:     5, Skipped:     0, Total:     5, Duration: 9 ms\n", false},
		{"phpunit", "No tests executed!\n", true},
		{"phpunit", "OK (5 tests, 5 assertions)\n", false},
		{"rspec", "0 examples, 0 failures\n", true},
		{"rspec", "5 examples, 0 failures, 5 pending\n", true},
		{"rspec", "5 examples, 0 failures\n", false},
		{"minitest", "0 runs, 0 assertions, 0 failures, 0 errors, 0 skips\n", true},
		{"minitest", "5 runs, 9 assertions, 0 failures, 0 errors, 0 skips\n", false},
		{"exunit", "5 tests, 0 failures\n", false},
		{"exunit", "There are no tests to run\n", true},
		{"swift", "\t Executed 0 tests, with 0 failures (0 unexpected) in 0.000 (0.001) seconds\n", true},
		{"swift", "\t Executed 4 tests, with 0 failures (0 unexpected) in 0.000 (0.001) seconds\n", false},
		{"ctest", "No tests were found!!!\n", true},
		{"ctest", "100% tests passed, 0 tests failed out of 5\n", false},
		{"gtest", "[==========] Running 5 tests from 1 test suite.\n[  PASSED  ] 5 tests.\n", false},
		{"ginkgo", "Ran 0 of 3 Specs in 0.000 seconds\nSUCCESS! -- 0 Passed | 0 Failed | 0 Pending | 3 Skipped\n", true},
		{"ginkgo", "Ran 3 of 3 Specs in 0.000 seconds\nSUCCESS! -- 3 Passed | 0 Failed | 0 Pending | 0 Skipped\n", false},
		{"prove", "Files=0, Tests=0,  0 wallclock secs\nResult: NOTESTS\n", true},
		{"prove", "t/a.t .. ok\nAll tests successful.\nFiles=1, Tests=1,  0 wallclock secs\nResult: PASS\n", false},
		{"zig", "All 3 tests passed.\n", false},

		// Nothing here speaks of tests that did not run.
		{"build", "", false},
		{"build", "compiled 0 files\n0 errors, 0 warnings\n", false},
		{"lint", "✔ No problems found\n0 failed\n", false},
		{"script", "all good\nfound 0 tests of character\n", false},
	} {
		if got := NoTests(c.output); got != c.none {
			t.Errorf("%s: %v, want %v for\n%s", c.name, got, c.none, c.output)
		}
		var scan TestScan
		for _, b := range []byte(c.output) {
			_, _ = scan.Write([]byte{b})
		}
		if got := scan.None(); got != c.none {
			t.Errorf("%s byte by byte: %v", c.name, got)
		}
	}
	// The words count wherever they stand in a long output.
	long := strings.Repeat("log line\n", 20_000)
	if NoTests(long+"?   \ta\t[no test files]\n"+long+"ok  \tb\t0.1s\n"+long) || !NoTests(long+"collected 0 items\n"+long) {
		t.Error("a long output is read wrong")
	}
	if NoTests(strings.Repeat("x", 1<<20) + " no tests ran") {
		t.Error("a line has no limit")
	}
}
