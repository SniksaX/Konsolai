package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"runtime/debug"
	"strings"
	"time"
)

// options are the command-line knobs of one run.
type options struct {
	mode       string
	corpus     string
	queries    string
	resultsDir string
	configPath string
	profile    string
	depth      int
	topFiles   int
	checkEmbed bool
	// compare, checkBaseline and updateBaseline are the K4 gate commands.
	comparePath string
	checkPath   string
	updatePath  string
	renderPath  string
}

// timeNow and shortCommit are seams for deterministic result file names in
// tests.
var (
	timeNow     = time.Now
	shortCommit = commitHash
)

func main() {
	os.Exit(run(os.Args[1:]))
}

// run parses the flags, runs the requested mode and reports exit status.
func run(args []string) int {
	fs := flag.NewFlagSet("eval", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	var opts options
	fs.StringVar(&opts.mode, "mode", "default", "default (product retriever) or lexical (deterministic baseline)")
	fs.StringVar(&opts.corpus, "corpus", "eval/corpus", "locked corpus checkout root")
	fs.StringVar(&opts.queries, "queries", "eval/queries.jsonl", "frozen K1 query file")
	fs.StringVar(&opts.resultsDir, "results-dir", "eval/results", "JSON result directory")
	fs.StringVar(&opts.configPath, "config", "", "config file (default: product config resolution)")
	fs.StringVar(&opts.profile, "profile", "", "config profile (default: the file's default profile)")
	fs.IntVar(&opts.depth, "depth", defaultChunkDepth, "chunk depth requested per query")
	fs.IntVar(&opts.topFiles, "top", defaultTopFiles, "unique files scored per query")
	fs.BoolVar(&opts.checkEmbed, "check-embed", false, "exit 0 when the configured embed service is reachable, 2 otherwise")
	fs.StringVar(&opts.comparePath, "compare", "", "first results JSON; pass the second as the next argument")
	fs.StringVar(&opts.checkPath, "check", "", "run the committed baseline's mode and gate against this baseline JSON")
	fs.StringVar(&opts.updatePath, "update-baseline", "", "write a new baseline JSON from a ci or lexical run (never in CI)")
	fs.StringVar(&opts.renderPath, "render", "", "print markdown tables of one results JSON to stdout")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if opts.checkEmbed {
		return checkEmbed(opts)
	}
	if opts.renderPath != "" {
		if err := renderMode(os.Stdout, opts.renderPath); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		return 0
	}
	if opts.comparePath != "" {
		other := fs.Arg(0)
		if other == "" {
			if _, rest, ok := strings.Cut(opts.comparePath, ","); ok {
				opts.comparePath, other = strings.TrimSpace(opts.comparePath[:strings.Index(opts.comparePath, ",")]), strings.TrimSpace(rest)
			}
		}
		if other == "" {
			fmt.Fprintln(os.Stderr, "eval: -compare needs two results JSON files")
			return 2
		}
		if err := compareMode(os.Stdout, opts.comparePath, other); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		return 0
	}
	if opts.checkPath != "" {
		return runBaselineCheck(opts)
	}
	if opts.updatePath != "" {
		return runBaselineUpdate(opts)
	}
	if opts.depth < 1 || opts.topFiles < 1 {
		fmt.Fprintln(os.Stderr, "eval: depth and top must be positive")
		return 2
	}
	var report *Report
	var err error
	switch opts.mode {
	case "lexical":
		report, err = lexicalMode(opts)
	case "default":
		report, err = defaultMode(opts)
	case "ci":
		report, err = ciMode(opts)
	default:
		fmt.Fprintf(os.Stderr, "eval: unknown mode %q (ci, default or lexical)\n", opts.mode)
		return 2
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	path, err := writeReport(opts.resultsDir, report)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	printReport(os.Stdout, report)
	fmt.Fprintf(os.Stdout, "results: %s\n", path)
	return 0
}

// runBaselineCheck runs the baseline's own mode and gates the fresh metrics
// against the committed baseline. Exit 1 fails the gate, 2 is a usage/config
// error.
func runBaselineCheck(opts options) int {
	baseline, err := loadBaseline(opts.checkPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	if opts.mode != baseline.Mode {
		fmt.Fprintf(os.Stderr, "eval: -check runs the baseline mode %q (not %q)\n", baseline.Mode, opts.mode)
	}
	opts.mode = baseline.Mode
	report, err := runMode(opts)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	if _, err := writeReport(opts.resultsDir, report); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	printReport(os.Stdout, report)
	ok, err := checkBaseline(os.Stdout, baseline, report)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	printBaselineDiff(os.Stdout, baseline, report)
	if !ok {
		return 1
	}
	return 0
}

// runBaselineUpdate runs one deterministic mode and writes a new baseline.
// It refuses to run in CI: baselines are updated locally by a maintainer.
func runBaselineUpdate(opts options) int {
	if os.Getenv("CI") != "" {
		fmt.Fprintln(os.Stderr, "eval: -update-baseline is a local maintainer action and is refused in CI")
		return 2
	}
	if opts.mode != "ci" && opts.mode != "lexical" {
		fmt.Fprintln(os.Stderr, "eval: -update-baseline needs --mode ci or --mode lexical (a deterministic mode)")
		return 2
	}
	report, err := runMode(opts)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	if _, err := writeReport(opts.resultsDir, report); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	printReport(os.Stdout, report)
	if err := writeBaseline(opts.updatePath, buildBaseline(report)); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	fmt.Fprintf(os.Stdout, "baseline: %s\n", opts.updatePath)
	return 0
}

// runMode dispatches one retrieval mode.
func runMode(opts options) (*Report, error) {
	switch opts.mode {
	case "lexical":
		return lexicalMode(opts)
	case "ci":
		return ciMode(opts)
	case "default":
		return defaultMode(opts)
	}
	return nil, fmt.Errorf("eval: unknown mode %q (ci, default or lexical)", opts.mode)
}

// commitHash is the short git commit of the checkout, or "unknown".
func commitHash() string {
	out, err := exec.Command("git", "rev-parse", "--short", "HEAD").Output()
	if err != nil {
		return "unknown"
	}
	return strings.TrimSpace(string(out))
}

// goVersion is the Go runtime version the harness ran on.
func goVersion() string {
	return runtime.Version()
}

// toolVersion is the Konsolai build version, or the checkout description.
func toolVersion() string {
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	out, err := exec.Command("git", "describe", "--tags", "--always").Output()
	if err == nil && strings.TrimSpace(string(out)) != "" {
		return strings.TrimSpace(string(out))
	}
	return "devel"
}
