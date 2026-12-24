package safety

import (
	"strings"
	"testing"
)

// "| tail" can cut off that a test ran, or that none did.
func TestCut(t *testing.T) {
	for _, c := range []struct {
		name, output string
		tail         int
		cut, none    bool
	}{
		{"no tail", "a\nb\n", 0, false, false},
		{"all of it", "a\nb\n", 3, false, false},
		{"all of it, without tests", "a\ncollected 0 items\n", 3, false, true},
		{"a build", "a\nb\n", 2, true, false},
		{"no line break at the end", "a\nb", 2, true, false},
		{"none in what is left", "?   \ta\t[no test files]\n?   \tb\t[no test files]\n", 2, true, true},
		{"a test in what is left", "x\nok  \ta\t0.1s\n", 2, false, false},
		{"a progress bar", "1%\r2%\r3%\n", 2, false, false},
	} {
		var scan TestScan
		_, _ = scan.Write([]byte(c.output))
		for range 2 {
			if got := scan.Cut(c.tail); got != c.cut {
				t.Errorf("%s: cut %v", c.name, got)
			}
			if got := scan.None(); got != c.none {
				t.Errorf("%s: none %v", c.name, got)
			}
		}
	}
}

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
		{"go -cover", "\tex/a\t\tcoverage: 0.0% of statements\n\tex/b\t\tcoverage: 0.0% of statements\n", true},
		{"go -cover some", "\tex/a\t\tcoverage: 0.0% of statements\nok  \tex/b\t0.004s\tcoverage: 0.0% of statements\n", false},
		{"go -cover -json", `{"Action":"output","Package":"ex/a","Output":"\tex/a\t\tcoverage: 0.0% of statements\n"}` + "\n", true},
		{"go -v printed", "=== RUN   TestB\nhello--- PASS: TestB (0.00s)\n=== RUN   TestS\n--- SKIP: TestS (0.00s)\nPASS\nok  \tex/b\t0.005s\n", false},
		{"go -v printed skip", "=== RUN   TestS\nhello--- SKIP: TestS (0.00s)\nPASS\nok  \tex/b\t0.005s\n", true},
		{"go timeout", "?   \tex/a\t[no test files]\npanic: test timed out after 1s\n\trunning tests:\n\t\tTestB (1s)\n\nFAIL\tex/b\t1.015s\nFAIL\n", false},
		{"go fatal", "?   \tex/a\t[no test files]\n2026/12/24 13:02:06 F is wrong\nFAIL\tex/b\t0.005s\nFAIL\n", false},
		{"go fatal -json", `{"Action":"output","Package":"ex/a","Output":"?   \tex/a\t[no test files]\n"}` + "\n" + `{"Action":"output","Package":"ex/b","Output":"FAIL\tex/b\t0.011s\n","OutputType":"frame"}` + "\n", false},
		{"gotestsum", "∅  a\n∅  b (4ms)\n\nDONE 0 tests in 0.164s\n", true},
		{"gotestsum", "∅  a\n✓  b (4ms)\n\nDONE 1 tests in 1.294s\n", false},
		{"gotestsum", "✓  b (4ms)\n\nDONE 2 tests, 2 skipped in 0.164s\n", true},
		{"gotestsum", "DONE 2 runs, 3 tests, 3 skipped in 0.164s\n", true},
		{"gotestsum", "∅  a\n\nDONE 2 runs, 3 tests, 1 skipped, 1 failure in 0.164s\n", false},

		{"node suite", "▶ tokenizer.js\n  ✔ splits words (0.75ms)\n✔ tokenizer.js (1.86ms)\nℹ tests 1\nℹ suites 1\nℹ pass 1\nℹ fail 0\n", false},
		{"node suite colour", "▶ tokenizer.js\n  \x1b[32m✔ splits words \x1b[90m(0.75ms)\x1b[39m\x1b[39m\n\x1b[32m✔ tokenizer.js \x1b[90m(1.86ms)\x1b[39m\x1b[39m\n\x1b[34mℹ tests 1\x1b[39m\n\x1b[34mℹ pass 1\x1b[39m\n", false},
		{"node suite and empty file", "▶ b.js\n  ﹣ s (0.6ms) # SKIP\n▶ b.js (0.7ms)\n✔ a.test.js (37.9ms)\nℹ tests 2\nℹ pass 1\nℹ fail 0\nℹ skipped 1\n", true},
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

		{"unittest class skipped", ".s" + rule + "Ran 1 test in 0.000s\n\nOK (skipped=1)\n", false},
		{"unittest class skipped", "s" + rule + "Ran 0 tests in 0.000s\n\nOK (skipped=1)\n", true},
		{"unittest class and test skipped", "ss" + rule + "Ran 1 test in 0.000s\n\nOK (skipped=2)\n", true},
		{"unittest colour", "\x1b[32m.\x1b[0m\x1b[33ms\x1b[0m" + rule + "Ran 1 test in 0.000s\n\nOK (skipped=1)\n", false},
		{"unittest -v", "test_ok (a.A.test_ok) ... ok\nsetUpClass (a.NeedsDB) ... skipped 'no database'\n" + rule + "Ran 1 test in 0.000s\n\nOK (skipped=1)\n", false},
		{"unittest -v", "test_ok (a.A.test_ok) ... skipped 'no'\n" + rule + "Ran 1 test in 0.000s\n\nOK (skipped=1)\n", true},

		{"cargo", "running 0 tests\n\ntest result: ok. 0 passed; 0 failed; 0 ignored; 0 measured; 0 filtered out; finished in 0.00s\n", true},
		{"cargo", "running 2 tests\ntest result: ok. 0 passed; 0 failed; 2 ignored; 0 measured; 0 filtered out\n", true},
		{"cargo", "running 1 test\ntest a ... ok\n\ntest result: ok. 1 passed; 0 failed; 0 ignored\n\nrunning 0 tests\n\ntest result: ok. 0 passed; 0 failed; 0 ignored\n", false},
		{"jest", "No tests found, exiting with code 0\n", true},
		{"jest", "Test Suites: 1 skipped, 0 of 1 total\nTests:       2 skipped, 2 total\nSnapshots:   0 total\n", true},
		{"jest", "Test Suites: 1 passed, 1 total\nTests:       1 skipped, 3 passed, 4 total\n", false},
		{"vitest", "No test files found, exiting with code 0\n", true},
		{"vitest", " Test Files  1 skipped (1)\n      Tests  3 skipped (3)\n", true},
		{"vitest", " Test Files  1 passed (1)\n      Tests  3 passed (3)\n", false},
		{"vitest", " Test Files  1 skipped (1)\n      Tests  1 skipped | 1 todo (2)\n", true},
		{"vitest colour", "\x1b[2m      Tests \x1b[22m \x1b[33m1 skipped\x1b[39m\x1b[2m | \x1b[22m\x1b[90m1 todo\x1b[39m\x1b[90m (2)\x1b[39m\n", true},
		{"vitest", " Test Files  1 passed (1)\n      Tests  1 passed | 1 skipped | 1 todo (3)\n", false},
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
		{"playwright", "  1 flaky\n    a.spec.js:2:1 › flaky ────\n  1 skipped\n", false},
		{"playwright", "  1 skipped\n", true},
		{"ava", "Couldn't find any files to test\n", true},
		{"npm init", "Error: no test specified\n", true},

		{"maven", "[INFO] No tests to run.\n", true},
		{"maven", "[INFO] Tests are skipped.\n", true},
		{"maven", "Tests run: 0, Failures: 0, Errors: 0, Skipped: 0\n", true},
		{"maven", "[INFO] Tests run: 3, Failures: 0, Errors: 0, Skipped: 3\n", true},
		{"maven", "[INFO] Tests run: 3, Failures: 0, Errors: 0, Skipped: 1, Time elapsed: 0.1 s\n", false},
		{"gradle", "> Task :test NO-SOURCE\n\nBUILD SUCCESSFUL in 1s\n", true},
		{"gradle", "> Task :a:test NO-SOURCE\n> Task :b:test\n\nBUILD SUCCESSFUL in 1s\n", false},
		{"gradle second run", "> Task :processTestResources NO-SOURCE\n> Task :testClasses UP-TO-DATE\n> Task :test UP-TO-DATE\n\nBUILD SUCCESSFUL in 1s\n", false},
		{"gradle cache", "> Task :a:test NO-SOURCE\n> Task :app:testDebugUnitTest FROM-CACHE\n", false},
		{"gradle", "> Task :processTestResources NO-SOURCE\n> Task :testClasses UP-TO-DATE\n> Task :test NO-SOURCE\n", true},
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
		{"exunit umbrella", "==> a\nThere are no tests to run\n==> b\n..\nFinished in 0.01 seconds\n1 doctest, 1 test, 0 failures\n", false},
		{"exunit", "There are no tests to run\n2 doctests, 3 properties, 1 test, 0 failures, 5 excluded\n", false},
		{"exunit", "There are no tests to run\n1 property, 0 failures\n", false},
		{"exunit", "1 doctest, 2 tests, 0 failures, 3 excluded\n", true},
		{"swift", "\t Executed 0 tests, with 0 failures (0 unexpected) in 0.000 (0.001) seconds\n", true},
		{"swift", "\t Executed 4 tests, with 0 failures (0 unexpected) in 0.000 (0.001) seconds\n", false},
		{"swift testing", "\t Executed 0 tests, with 0 failures (0 unexpected) in 0.000 (0.001) seconds\n✔ Test run with 3 tests in 1 suite passed after 0.001 seconds.\n", false},
		{"swift testing", "\t Executed 0 tests, with 0 failures (0 unexpected) in 0.000 (0.001) seconds\n✘ Test run with 1 test failed after 0.001 seconds with 1 issue.\n", false},
		{"swift testing", "\t Executed 0 tests, with 0 failures (0 unexpected) in 0.000 (0.001) seconds\n✔ Test run with 0 tests in 0 suites passed after 0.001 seconds.\n", true},
		{"swift testing", "\t Executed 4 tests, with 0 failures (0 unexpected) in 0.000 (0.001) seconds\n✔ Test run with 0 tests passed after 0.001 seconds.\n", false},
		{"ctest", "No tests were found!!!\n", true},
		{"ctest", "100% tests passed, 0 tests failed out of 5\n", false},
		{"ctest", "1/2 Test #1: a ......   Passed    0.00 sec\n2/2 Test #2: b ......***Skipped   0.00 sec\n\n100% tests passed, 0 tests failed out of 2\n", false},
		{"ctest", "1/1 Test #1: b ......***Skipped   0.00 sec\n\n100% tests passed, 0 tests failed out of 1\n", true},
		{"ctest 4.5", "1/1 Test #1: b ......***Skipped   0.00 sec\n\n100% tests passed out of 1\n\nThe following tests did not run:\n\t  1 - b (Skipped)\n", true},
		{"ctest", "1/1 Test #1: b ......***Not Run (Disabled)   0.00 sec\n", true},
		{"ctest", "1/1 Test #1: b ......***Failed    0.00 sec\n\n0% tests passed, 1 tests failed out of 1\n", false},
		{"ctest 4.5 twice", "No tests were found!!!\n    Start 1: a\n1/1 Test #1: a ......   Passed    0.00 sec\n\n100% tests passed out of 1\n", false},
		{"gtest", "[==========] Running 5 tests from 1 test suite.\n[  PASSED  ] 5 tests.\n", false},
		{"gtest", "[==========] 1 test from 1 test suite ran. (0 ms total)\n[  PASSED  ] 0 tests.\n[  SKIPPED ] 1 test, listed below:\n[  SKIPPED ] A.sk\n", true},
		{"gtest", "[  PASSED  ] 0 tests.\n[  FAILED  ] 1 test, listed below:\n[  FAILED  ] A.one\n\n 1 FAILED TEST\n", false},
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
