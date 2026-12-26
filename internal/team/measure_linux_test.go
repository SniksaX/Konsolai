package team

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/sandbox"
	"github.com/SniksaX/Konsolai/internal/staging"
)

// TestMeasure prints what 1, 2 and 4 sealed copies cost. KONSOLAI_TEAM_MEASURE is a
// folder on a real disk for its files.
func TestMeasure(t *testing.T) {
	disk := os.Getenv("KONSOLAI_TEAM_MEASURE")
	if disk == "" {
		t.Skip("KONSOLAI_TEAM_MEASURE is not set")
	}
	dir, err := os.MkdirTemp(disk, "team-measure-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	project := filepath.Join(dir, "project")
	files := map[string]string{}
	for i := range 6000 {
		files[fmt.Sprintf("src/d%d/f%d.txt", i%200, i)] = strings.Repeat(fmt.Sprintf("line %d\n", i), 1000)
	}
	writeFiles(t, project, files)
	gitInit(t, project)
	t.Logf("the project: %d files, %s on disk", len(files), mb(used(project)))
	for _, n := range []int{1, 2, 4} {
		var open, first, save, join []time.Duration
		var disk, private, pss int64
		for round := range 5 {
			base := filepath.Join(dir, fmt.Sprintf("run-%d-%d", n, round))
			o := options(project, filepath.Join(base, "run"), "", boxEngine(t, filepath.Join(base, "layers")))
			team, err := New(t.Context(), o, card("a", "b", "c", "d"))
			if err != nil {
				t.Fatal(err)
			}
			// 50 files are joined already, and each worker changes 20 of its own.
			seed := team.box(t.Context(), sandbox.Turn{Throwaway: true}, true)
			change(t, seed, 0, 50)
			if _, _, err := (&keeper{t: team, box: seed, line: joinedLine, drops: seed.Drops()}).save(t.Context()); err != nil {
				t.Fatal(err)
			}
			seed.Close()
			fs, err := team.repo.files(t.Context(), team.repo.head(t.Context(), joinedLine))
			if err != nil {
				t.Fatal(err)
			}
			type took struct{ open, first, save time.Duration }
			ends, boxes := make(chan took, n), make([]*staging.Box, n)
			for i := range n {
				go func() {
					var k took
					at := time.Now()
					box := team.box(t.Context(), sandbox.Turn{Throwaway: true}, true)
					if err := team.fill(t.Context(), box, fs, nil); err != nil {
						t.Error(err)
					}
					k.open, at = time.Since(at), time.Now()
					if _, err := box.Run(t.Context(), sandbox.Command{Line: "true"}); err != nil {
						t.Error(err)
					}
					k.first = time.Since(at)
					change(t, box, 100+100*i, 20)
					at = time.Now()
					if _, _, err := (&keeper{t: team, box: box, line: workerLine("abcd"[i : i+1]), drops: box.Drops()}).save(t.Context()); err != nil {
						t.Error(err)
					}
					k.save, boxes[i] = time.Since(at), box
					ends <- k
				}()
			}
			for range n {
				k := <-ends
				open, first, save = append(open, k.open), append(first, k.first), append(save, k.save)
			}
			disk, private = max(disk, used(filepath.Join(base, "layers"))), max(private, used(o.Dir))
			ctx, stop := context.WithCancel(context.Background())
			for _, box := range boxes {
				go func() { _, _ = box.Run(ctx, sandbox.Command{Line: "sleep 20.17; true"}) }()
			}
			waitFor(t, "the commands", func() bool { return count("sleep\x0020.17") == n })
			pss = max(pss, childMemory())
			stop()
			waitFor(t, "the end of the commands", func() bool { return count("sleep\x0020.17") == 0 })
			at := time.Now()
			if _, _, err := team.check(t.Context(), fs, "true"); err != nil {
				t.Error(err)
			}
			join = append(join, time.Since(at))
			for _, box := range boxes {
				box.Close()
			}
			team.Close()
		}
		t.Logf("%d copies: open and fill %s, first command %s, save 20 files %s, copy for the check %s, layers %s, private git %s, memory of the idle sandboxes %s",
			n, mid(open), mid(first), mid(save), mid(join), mb(disk), mb(private), mb(pss))
	}
}

func change(t *testing.T, box *staging.Box, from, n int) {
	line := fmt.Sprintf("for i in $(seq %d %d); do echo new >> src/d$((i %% 200))/f$i.txt; done", from, from+n-1)
	if o, err := box.Run(context.Background(), sandbox.Command{Line: line}); err != nil || o.ExitCode != 0 {
		t.Errorf("%v %v", o, err)
	}
}

func mb(n int64) string { return fmt.Sprintf("%.1f MB", float64(n)/(1<<20)) }

// mid is the middle and the longest of the times.
func mid(list []time.Duration) string {
	for i := range list {
		for j := i; j > 0 && list[j] < list[j-1]; j-- {
			list[j], list[j-1] = list[j-1], list[j]
		}
	}
	return fmt.Sprintf("%d ms (at most %d)", list[len(list)/2].Milliseconds(), list[len(list)-1].Milliseconds())
}

// used is what a folder takes on the disk.
func used(dir string) (n int64) {
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if fi, err := d.Info(); err == nil {
			n += fi.Sys().(*syscall.Stat_t).Blocks * 512
		}
		return nil
	})
	return n
}

func count(word string) (n int) {
	list, _ := filepath.Glob("/proc/[0-9]*/cmdline")
	for _, p := range list {
		if b, err := os.ReadFile(p); err == nil && strings.HasPrefix(string(b), word) {
			n++
		}
	}
	return n
}

// childMemory adds the memory of all processes below this one. What several share
// is split between them.
func childMemory() (n int64) {
	parent := map[int]int{}
	list, _ := filepath.Glob("/proc/[0-9]*/stat")
	for _, p := range list {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		pid, _ := strconv.Atoi(filepath.Base(filepath.Dir(p)))
		if f := strings.Fields(string(b[strings.LastIndexByte(string(b), ')')+1:])); len(f) > 1 {
			parent[pid], _ = strconv.Atoi(f[1])
		}
	}
	for pid := range parent {
		up := pid
		for up > 1 && up != os.Getpid() {
			up = parent[up]
		}
		if up != os.Getpid() || pid == os.Getpid() {
			continue
		}
		b, _ := os.ReadFile(fmt.Sprintf("/proc/%d/smaps_rollup", pid))
		for _, line := range strings.Split(string(b), "\n") {
			if f := strings.Fields(line); len(f) == 3 && f[0] == "Pss:" {
				kb, _ := strconv.ParseInt(f[1], 10, 64)
				n += kb << 10
			}
		}
	}
	return n
}
