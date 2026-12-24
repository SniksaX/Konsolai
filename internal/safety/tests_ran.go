package safety

import (
	"bytes"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

// TestScan reads the output of a command and tells a run that executed no test
// from one that did. It knows the words of the common test runners, and only
// what a runner prints counts: a build that says nothing of tests is no such
// run.
type TestScan struct {
	mu   sync.Mutex
	line []byte
	// lines counts the lines that ended.
	lines int
	// none counts lines that say that nothing ran, ran those that show a test.
	none, ran int
	// skips and tests are the go verdicts since the last package.
	skips, tests int
	// files are the files that node counts as one test each because they hold
	// none. unittest is the last "Ran N tests".
	files, unittest int
	// suites are the names that node announced as a suite, for those that look
	// like a file. unitRan says that a progress line of unittest shows a test.
	suites  map[string]bool
	unitRan bool
}

// maxTestLine bounds one line. The words stand near its start.
const maxTestLine = 4 << 10

var (
	reANSI  = regexp.MustCompile("\x1b\\[[0-9;?]*[ -/]*[@-~]")
	reLevel = regexp.MustCompile(`^\[(?:INFO|WARNING|ERROR)\] `)
	// reWords spares the other lines the rest.
	reWords = regexp.MustCompile(`(?i)test|spec|example|pass|fail|ok|skip|pending|runs|bench|\.\.0|deselected|successful|collected|coverage|flaky|▶|^[.sFExu]+$`)

	reNoTests = regexp.MustCompile(`(?i)\[no test files\]|\bno tests? to run\b|\bno tests? ran\b|\bnotests\b` +
		`|\bno (?:tests?|specs|examples) (?:was |were )?(?:found|collected|executed|run|selected|specified)\b|\bno test (?:files?|modules?|suites?) (?:was |were )?found\b` +
		`|\bno test is available\b|\bcould(?:n't| not) find any (?:files to test|tests)\b|:\S*test no-source\b|\btests are skipped\b` +
		`|\bcollected 0 items\b|^[\s=]*\d+(?:/\d+)? tests? collected\b|^1\.\.0\b|\b0 test files matching\b|\bmatched 0 tests\b|\bran 0 (?:tests|of \d+ specs)\b` +
		`|\[  PASSED  \] 0 tests\b|(?:^\t\S+\t\t|"Output":"\\t[^\s"\\]+\\t\\t)coverage: 0\.0% of statements\b`)

	// reSuites are lines that count files, not tests.
	reSuites = regexp.MustCompile(`(?i)^\s*(?:test suites|test files|suites)\b`)
	reOnly   = regexp.MustCompile(`(?i)^[\s=]*(?:tests:?\s+)?(?:\d+ (?:skipped|skip|deselected|pending|todo|warnings?)(?:, | \| )?)+(?:\s*\(\d+\)|, \d+ total|\s*\d+ total| in [\d.]+m?s)?[\s=]*$`)
	reZero   = regexp.MustCompile(`(?i)^\s*tests:?\s+0 total\b`)

	// "3 passed", "3 tests passed" and "pass 3", "Passed: 3".
	reCount = regexp.MustCompile(`(?i)(?:^|[^\w.])(\d+) (?:tests? |specs? )?(passed|passing|pass|successful|succeeded|failed|failing|fail|flaky)\b`)
	reNamed = regexp.MustCompile(`(?i)(?:^\s*[#ℹ] |[\s,])(pass|passed|fail|failed)(?:: *| )(\d+)\b`)
	// "3 tests, 1 failure", "Tests run: 3, Failures: 1", "OK (3 tests, ...)".
	reTotal   = regexp.MustCompile(`(?i)^\s*(?:ok \(|(?:tests run|tests): *|files=\d+, tests=|[#ℹ] tests |(?:\S+ )*?(?:executed |test run with )|ran |done (?:\d+ runs, )?)?(\d+)(?: tests?| examples?| runs| of \d+ specs)?,? *(?:$|\S)`)
	reTotalOf = regexp.MustCompile(`(?i)^\s*(?:ok \(\d+ tests?|tests run: *\d+,|tests: *\d+, |files=\d+, tests=\d+|[#ℹ] tests \d+|.*\bexecuted \d+ tests?,|ran \d+ of \d+ specs|.*\btest run with \d+ tests?\b|done (?:\d+ runs, )?\d+ tests?\b|\d+ (?:tests?|examples?|runs|doctests?|property|properties), )`)
	// reMore are the other kinds of tests in a total of ExUnit.
	reMore    = regexp.MustCompile(`, (\d+) (?:tests?|property|properties)\b`)
	reSkipped = regexp.MustCompile(`(?i)(?:skipped|incomplete): *(\d+)|(\d+) (?:skipped|skips|pending|excluded|ignored)\b`)
	reDone    = regexp.MustCompile(`(?i)\[  (?:PASSED|FAILED)  \] [1-9]\d* tests?|\ball tests (?:passed|successful)\b|^> Task :\S*test(?: UP-TO-DATE| FROM-CACHE)?$`)

	// reCTest is the result of one test of ctest. Its total also counts the skipped ones.
	reCTest     = regexp.MustCompile(`^\s*\d+/\d+ Test\s+#\d+: `)
	reCTestNone = regexp.MustCompile(`\*\*\*(?:Skipped|Not Run)\b`)
	reGoOK      = regexp.MustCompile(`^ok  \t\S+\t`)
	reGoFail    = regexp.MustCompile(`^FAIL\t\S+\t[\d.]+s|"Output":"FAIL\\t[^\s"\\]+\\t[\d.]+s`)
	reGoVerdict = regexp.MustCompile(`^\s*--- (PASS|FAIL|SKIP|BENCH): |"Action":"(pass|fail|skip)".*"Test":"`)
	// reGoPrinted is a verdict behind the text of a test that ends no line.
	reGoPrinted = regexp.MustCompile(`--- (?:PASS|FAIL|SKIP|BENCH): \S+ \([\d.]+s\)$`)
	reGoBench   = regexp.MustCompile(`^Benchmark\S+\s+\d+\s`)
	reTAP       = regexp.MustCompile(`^\s*(?:not )?ok \d+\b`)
	reTAPSkip   = regexp.MustCompile(`(?i)# (?:skip|todo)\b`)
	// reNodeFile is a file that node lists as a test because it has none.
	reNodeFile  = regexp.MustCompile(`^(?:✔|ok \d+ -) (\S+\.[cm]?[jt]sx?)(?: \([\d.]+ms\))?$`)
	reNodeSuite = regexp.MustCompile(`^▶ (\S+\.[cm]?[jt]sx?)$`)
	reUnittest  = regexp.MustCompile(`^Ran (\d+) tests? in `)
	reUnitSkips = regexp.MustCompile(`^OK \(.*?\bskipped=(\d+)`)
	reUnitRan   = regexp.MustCompile(`^[.sFExu]*[.FExu][.sFExu]*$|\.\.\. (?:ok|expected failure)$`)
)

// Write takes the next part of the output.
func (t *TestScan) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	n := len(p)
	for len(p) > 0 {
		at := bytes.IndexAny(p, "\n\r")
		part := p
		if at >= 0 {
			part = p[:at]
		}
		if room := maxTestLine - len(t.line); room > 0 {
			t.line = append(t.line, part[:min(room, len(part))]...)
		}
		if at < 0 {
			break
		}
		t.end()
		if p[at] == '\n' {
			t.lines++
		}
		p = p[at+1:]
	}
	return n, nil
}

// None reports a run that executed no test.
func (t *TestScan) None() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.unseen() && t.none > 0
}

// Cut reports a run whose output can have lost lines to a "| tail" with this
// line count, and that shows no test. Nobody knows then whether one ran. Ask it
// before None.
func (t *TestScan) Cut(tail int) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	unseen := t.unseen()
	return unseen && tail > 0 && t.lines >= tail
}

// unseen reads what is left and reports that no line showed a test.
func (t *TestScan) unseen() bool {
	if len(t.line) > 0 {
		t.end()
		t.lines++
	}
	return t.ran == 0
}

func (t *TestScan) end() {
	line := t.line
	if bytes.IndexByte(line, '\x1b') >= 0 {
		line = reANSI.ReplaceAll(line, nil)
	}
	if reWords.Match(line) {
		line = bytes.TrimRight(line, " \t")
		t.read(string(reLevel.ReplaceAll(line, nil)))
	}
	t.line = t.line[:0]
}

func (t *TestScan) count(ran bool) {
	if ran {
		t.ran++
	} else {
		t.none++
	}
}

func (t *TestScan) read(line string) {
	if at := reGoPrinted.FindStringIndex(line); at != nil {
		line = line[at[0]:]
	}
	switch m := reGoVerdict.FindStringSubmatch(line); {
	case m != nil:
		if m[1] == "SKIP" || m[2] == "skip" {
			t.skips++
		} else {
			t.tests++
		}
		if m[2] != "" {
			t.count(m[2] != "skip")
		}
		return
	case reGoBench.MatchString(line):
		t.tests++
		return
	case reCTest.MatchString(line):
		t.count(!reCTestNone.MatchString(line))
		return
	case reNoTests.MatchString(line), reZero.MatchString(line), reOnly.MatchString(line):
		t.none++
		return
	case reGoOK.MatchString(line):
		// Without -v nobody can see that all tests of a package were skipped.
		t.count(t.tests > 0 || t.skips == 0)
		t.tests, t.skips = 0, 0
		return
	case reGoFail.MatchString(line):
		t.ran++ // one that does not build has no time
		t.tests, t.skips = 0, 0
		return
	case reDone.MatchString(line):
		t.ran++
		return
	case reSuites.MatchString(line):
		return
	case reNodeSuite.MatchString(line):
		if t.suites == nil {
			t.suites = map[string]bool{}
		}
		t.suites[reNodeSuite.FindStringSubmatch(line)[1]] = true
		return
	case reNodeFile.MatchString(line):
		if !t.suites[reNodeFile.FindStringSubmatch(line)[1]] {
			t.files++
		}
		return
	case reUnitRan.MatchString(line):
		t.unitRan = true
		return
	case reTAP.MatchString(line):
		t.count(!reTAPSkip.MatchString(line))
		return
	}
	if m := reUnittest.FindStringSubmatch(line); m != nil {
		t.unittest = number(m[1])
		t.count(t.unittest > 0)
		return
	}
	if m := reUnitSkips.FindStringSubmatch(line); m != nil && t.unittest > 0 {
		// A skipped class is in this number and not in the other one.
		if number(m[1]) >= t.unittest && !t.unitRan {
			t.ran--
			t.none++
		}
		t.unittest, t.unitRan = 0, false
		return
	}
	if reTotalOf.MatchString(line) {
		n := 0
		if m := reTotal.FindStringSubmatchIndex(line); m != nil {
			n = number(line[m[2]:m[3]])
			for _, more := range reMore.FindAllStringSubmatch(line[m[3]:], -1) {
				n += number(more[1])
			}
		}
		for _, m := range reSkipped.FindAllStringSubmatch(line, -1) {
			n -= number(m[1] + m[2])
		}
		// Node prints the skipped ones on a line of their own.
		if strings.HasPrefix(line, "#") || strings.HasPrefix(line, "ℹ") {
			if n == 0 {
				t.none++
			}
			return
		}
		t.count(n > 0)
		return
	}
	named := func(word, n string) {
		passed := word[0] == 'p' || word[0] == 'P' || word[0] == 's' || word[0] == 'S'
		switch count := number(n); {
		case count > 0 && !(passed && count <= t.files):
			t.ran++
		case passed:
			t.none++
		}
	}
	for _, m := range reCount.FindAllStringSubmatch(line, -1) {
		named(m[2], m[1])
	}
	for _, m := range reNamed.FindAllStringSubmatch(line, -1) {
		named(m[1], m[2])
	}
}

func number(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

// NoTests is TestScan for an output that is there already.
func NoTests(output string) bool {
	var t TestScan
	_, _ = t.Write([]byte(output))
	return t.None()
}
