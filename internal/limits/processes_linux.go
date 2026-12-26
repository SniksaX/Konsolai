package limits

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
)

// process is what /proc says about one process. start is when it began, which
// tells it from a later one with the same number.
type process struct {
	pid, parent, group int
	start              uint64
}

func readProcess(pid int) (p process, ok bool) {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return p, false
	}
	// The name stands in brackets and can hold anything.
	text := string(b)
	fields := strings.Fields(text[strings.LastIndexByte(text, ')')+1:])
	if len(fields) < 20 || fields[0] == "Z" || fields[0] == "X" {
		return p, false
	}
	p.pid = pid
	p.parent, _ = strconv.Atoi(fields[1])
	p.group, _ = strconv.Atoi(fields[2])
	p.start, _ = strconv.ParseUint(fields[19], 10, 64)
	return p, true
}

// findProcesses finds the processes of each job: those that it had, also when
// they detached themselves, their children, and its process group. The number of
// that group can belong to another program once the job has ended.
func findProcesses(jobs []*Job) map[*Job][]process {
	dir, err := os.Open("/proc")
	if err != nil {
		return nil
	}
	names, _ := dir.Readdirnames(-1)
	dir.Close()
	owner := map[int]*Job{}
	children := map[int][]process{}
	var first []process
	for _, name := range names {
		pid, err := strconv.Atoi(name)
		if err != nil {
			continue
		}
		p, ok := readProcess(pid)
		if !ok {
			continue
		}
		children[p.parent] = append(children[p.parent], p)
		for _, j := range jobs {
			if start, known := j.known[pid]; known && start == p.start || p.group == j.pid && !j.ended {
				owner[pid] = j
				first = append(first, p)
				break
			}
		}
	}
	found := map[*Job][]process{}
	for len(first) > 0 {
		p := first[0]
		first = first[1:]
		j := owner[p.pid]
		found[j] = append(found[j], p)
		for _, child := range children[p.pid] {
			if owner[child.pid] == nil {
				owner[child.pid] = j
				first = append(first, child)
			}
		}
	}
	remember(found, jobs)
	return found
}

func remember(found map[*Job][]process, jobs []*Job) {
	for _, j := range jobs {
		j.known = map[int]uint64{}
		for _, p := range found[j] {
			j.known[p.pid] = p.start
		}
	}
}

// followProcesses finds the known processes of each job and what they started.
// It does not look through all programs of the computer, so it is fast enough
// for a look right before the limit. A process that lost its parent before it
// was seen is only found by findProcesses.
func followProcesses(jobs []*Job) map[*Job][]process {
	found := map[*Job][]process{}
	for _, j := range jobs {
		seen := map[int]bool{}
		var next []int
		for pid := range j.known {
			next = append(next, pid)
		}
		for len(next) > 0 {
			pid := next[0]
			next = next[1:]
			if seen[pid] {
				continue
			}
			seen[pid] = true
			p, ok := readProcess(pid)
			if start, known := j.known[pid]; !ok || known && start != p.start {
				continue
			}
			found[j] = append(found[j], p)
			next = append(next, childrenOf(pid)...)
		}
	}
	remember(found, jobs)
	return found
}

// listsChildren reports whether this kernel names the children of a process.
var listsChildren = sync.OnceValue(func() bool {
	_, err := os.Stat(fmt.Sprintf("/proc/self/task/%d/children", os.Getpid()))
	return err == nil
})

// childrenOf needs listsChildren.
func childrenOf(pid int) (list []int) {
	threads, _ := os.ReadDir(fmt.Sprintf("/proc/%d/task", pid))
	for _, t := range threads {
		b, _ := os.ReadFile(fmt.Sprintf("/proc/%d/task/%s/children", pid, t.Name()))
		for _, f := range strings.Fields(string(b)) {
			if child, err := strconv.Atoi(f); err == nil {
				list = append(list, child)
			}
		}
	}
	return list
}

// countProcesses adds up the memory of the jobs. Pages that several processes
// share count more than once in the quick sum. When that reaches the limit, the
// kernel is asked for the fair one, which takes longer.
func countProcesses(found map[*Job][]process, limit int64) map[*Job]int64 {
	sum := func(one func(pid int) int64) (map[*Job]int64, int64) {
		each, all := map[*Job]int64{}, int64(0)
		for j, list := range found {
			for _, p := range list {
				n := one(p.pid)
				each[j] += n
				all += n
			}
		}
		return each, all
	}
	each, all := sum(quickSize)
	if all < limit {
		return each
	}
	each, _ = sum(fairSize)
	return each
}

// quickSize is the memory of a process without the files that it only reads.
func quickSize(pid int) int64 {
	b, _ := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
	return kilobytes(b, "RssAnon") + kilobytes(b, "RssShmem") + kilobytes(b, "VmSwap")
}

// fairSize divides each shared page by the number of its users.
func fairSize(pid int) int64 {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/smaps_rollup", pid))
	if err != nil {
		return quickSize(pid)
	}
	if kilobytes(b, "Pss_Anon")+kilobytes(b, "Pss_Shmem") == 0 {
		return kilobytes(b, "Pss") + kilobytes(b, "SwapPss") // Linux before 5.9
	}
	return kilobytes(b, "Pss_Anon") + kilobytes(b, "Pss_Shmem") + kilobytes(b, "SwapPss")
}
