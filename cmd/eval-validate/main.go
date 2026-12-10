// Command eval-validate checks the K1 labelled query set against the pinned
// eval corpus. It is stdlib-only; the tests use a tiny fixture tree.
package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	queryFile   = "queries.jsonl"
	draftFile   = "queries.draft.jsonl"
	totalTarget = 50
	testMod     = 5
	minPerScope = 10
)

var allowedStrata = map[string]bool{
	"identifier": true, "behaviour": true, "rare-term": true, "cross-file": true,
}

type Query struct {
	ID       string   `json:"id"`
	Query    string   `json:"query"`
	Expected []string `json:"expected"`
	Stratum  string   `json:"stratum"`
	Split    string   `json:"split"`
	Author   string   `json:"author"`
}

type counts struct {
	Total         int
	ByStratum     map[string]int
	Train, Test   int
	TestByStratum map[string]int
}

func expectedSplit(id string) string {
	sum := sha256.Sum256([]byte(id))
	rem := 0
	for _, b := range sum {
		rem = (rem*256 + int(b)) % testMod
	}
	if rem == 0 {
		return "test"
	}
	return "train"
}

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, "eval")) }

func run(args []string, out, errw io.Writer, base string) int {
	fs := flag.NewFlagSet("eval-validate", flag.ContinueOnError)
	fs.SetOutput(errw)
	file := fs.String("file", "", "JSONL query file")
	corpus := fs.String("corpus", filepath.Join(base, "corpus"), "corpus root")
	final := fs.Bool("final", false, "require the frozen 50-query final set")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *file == "" {
		finalPath := filepath.Join(base, queryFile)
		if _, err := os.Stat(finalPath); err == nil {
			*file = finalPath
		} else {
			*file = filepath.Join(base, draftFile)
			if !*final {
				fmt.Fprintf(errw, "warning: %s not found, validating draft %s\n", finalPath, *file)
			}
		}
	}
	if *final && strings.HasSuffix(*file, draftFile) {
		fmt.Fprintln(errw, "error: -final requires queries.jsonl")
		return 1
	}
	queries, err := readQueries(*file)
	if err != nil {
		fmt.Fprintf(errw, "error: %v\n", err)
		return 1
	}
	problems, warnings := validate(queries, *corpus, *final)
	for _, warning := range warnings {
		fmt.Fprintf(errw, "warning: %s\n", warning)
	}
	if len(problems) > 0 {
		for _, problem := range problems {
			fmt.Fprintf(errw, "error: %s\n", problem)
		}
		return 1
	}
	c := summarize(queries)
	fmt.Fprintf(out, "OK: %d queries (%d train, %d test)\n", c.Total, c.Train, c.Test)
	strata := make([]string, 0, len(c.ByStratum))
	for stratum := range c.ByStratum {
		strata = append(strata, stratum)
	}
	sort.Strings(strata)
	for _, stratum := range strata {
		fmt.Fprintf(out, "  %-10s %2d queries (%d test)\n", stratum, c.ByStratum[stratum], c.TestByStratum[stratum])
	}
	return 0
}

func readQueries(path string) ([]Query, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	defer f.Close()
	var queries []Query
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	line := 0
	for scanner.Scan() {
		line++
		raw := strings.TrimSpace(scanner.Text())
		if raw == "" {
			return nil, fmt.Errorf("%s:%d: empty line", path, line)
		}
		var q Query
		dec := json.NewDecoder(strings.NewReader(raw))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&q); err != nil {
			return nil, fmt.Errorf("%s:%d: invalid JSON: %w", path, line, err)
		}
		queries = append(queries, q)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	if len(queries) == 0 {
		return nil, errors.New("query file is empty")
	}
	return queries, nil
}

func validate(queries []Query, corpus string, final bool) ([]string, []string) {
	var problems, warnings []string
	ids, texts := map[string]bool{}, map[string]bool{}
	for i, q := range queries {
		where := q.ID
		if where == "" {
			where = fmt.Sprintf("line %d", i+1)
		}
		if strings.TrimSpace(q.ID) == "" {
			problems = append(problems, where+": id is empty")
		}
		if ids[q.ID] {
			problems = append(problems, where+": duplicate id")
		}
		ids[q.ID] = true
		if strings.TrimSpace(q.Query) == "" {
			problems = append(problems, where+": query is empty")
		}
		if texts[q.Query] {
			problems = append(problems, where+": duplicate query text")
		}
		texts[q.Query] = true
		if len(q.Expected) == 0 {
			problems = append(problems, where+": expected is empty")
		}
		for _, path := range q.Expected {
			clean := filepath.Clean(filepath.FromSlash(path))
			if clean == "." || strings.HasPrefix(clean, "..") || filepath.IsAbs(clean) {
				problems = append(problems, fmt.Sprintf("%s: unsafe expected path %q", where, path))
				continue
			}
			info, err := os.Stat(filepath.Join(corpus, clean))
			if err != nil || info.IsDir() {
				problems = append(problems, fmt.Sprintf("%s: expected path does not exist: %s", where, path))
			}
		}
		if !allowedStrata[q.Stratum] {
			problems = append(problems, fmt.Sprintf("%s: unknown stratum %q", where, q.Stratum))
		}
		if q.Split != "train" && q.Split != "test" {
			problems = append(problems, fmt.Sprintf("%s: split must be train or test, got %q", where, q.Split))
		}
		if expected := expectedSplit(q.ID); q.Split != "" && q.Split != expected {
			problems = append(problems, fmt.Sprintf("%s: split %q does not match sha256 rule %q", where, q.Split, expected))
		}
		if q.Author != "" && q.Author != "agent" && q.Author != "maintainer" {
			problems = append(problems, fmt.Sprintf("%s: author must be agent or maintainer, got %q", where, q.Author))
		}
		if len(q.Expected) > 0 {
			if candidates := scopeFiles(corpus, q.Expected[0]); candidates < minPerScope {
				warnings = append(warnings, fmt.Sprintf("%s: only %d candidate files in scope of %s", where, candidates, q.Expected[0]))
			}
		}
	}
	c := summarize(queries)
	if c.Total > 0 {
		fraction := float64(c.Test) / float64(c.Total)
		if fraction < 0.10 || fraction > 0.30 {
			problems = append(problems, fmt.Sprintf("test fraction %.0f%% is outside the accepted 10-30%% band", fraction*100))
		} else if fraction < 0.15 || fraction > 0.25 {
			warnings = append(warnings, fmt.Sprintf("test fraction %.0f%% is outside the preferred 20%% band", fraction*100))
		}
	}
	if final {
		if c.Total != totalTarget {
			problems = append(problems, fmt.Sprintf("final set must have %d queries, got %d", totalTarget, c.Total))
		}
		for stratum := range allowedStrata {
			if c.TestByStratum[stratum] < 2 {
				problems = append(problems, fmt.Sprintf("stratum %q has %d test queries, need at least 2", stratum, c.TestByStratum[stratum]))
			}
		}
	}
	return problems, warnings
}

func scopeFiles(corpus, expected string) int {
	scope := filepath.Dir(filepath.Clean(filepath.FromSlash(expected)))
	if scope == "." {
		scope = ""
	}
	count := 0
	_ = filepath.WalkDir(filepath.Join(corpus, scope), func(_ string, entry os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if entry.IsDir() {
			if entry.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		count++
		return nil
	})
	return count
}

func summarize(queries []Query) counts {
	c := counts{ByStratum: map[string]int{}, TestByStratum: map[string]int{}, Total: len(queries)}
	for _, q := range queries {
		c.ByStratum[q.Stratum]++
		if q.Split == "test" {
			c.Test++
			c.TestByStratum[q.Stratum]++
		} else if q.Split == "train" {
			c.Train++
		}
	}
	return c
}
