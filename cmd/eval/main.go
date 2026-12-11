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
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if opts.checkEmbed {
		return checkEmbed(opts)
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
	default:
		fmt.Fprintf(os.Stderr, "eval: unknown mode %q (default or lexical)\n", opts.mode)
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
