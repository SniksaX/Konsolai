package store

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// DeadSessionScanLimit bounds how many open sessions one startup cleanup
// examines. A startup never scans the whole table: an abandoned database with
// tens of thousands of old rows still opens quickly, and the next startup
// continues the work.
const DeadSessionScanLimit = 500

// Owner identifies the process that currently works on a session row. Start is
// an opaque process-start marker: a pid alone is not enough, because the same
// pid can belong to a different process after a crash and a restart.
type Owner struct {
	Host  string
	PID   int
	Start string
}

// CurrentOwner returns this process's identity for session ownership.
func CurrentOwner() Owner {
	host, _ := os.Hostname()
	pid := os.Getpid()
	return Owner{Host: strings.TrimSpace(host), PID: pid, Start: ProcessStartMarker(pid)}
}

// ProcessStartMarker returns an opaque, comparable marker of when pid started.
// On Linux it combines the boot id with the start-time field of /proc/<pid>/stat,
// so a pid reused after a crash (or after a reboot) never matches a stale
// marker. An empty string means this OS does not expose a marker; callers then
// treat a live pid as live and never close its session.
func ProcessStartMarker(pid int) string {
	if pid <= 0 {
		return ""
	}
	if runtime.GOOS != "linux" {
		return ""
	}
	start, ok := linuxProcessStart(pid)
	if !ok {
		return ""
	}
	boot := ""
	if b, err := os.ReadFile("/proc/sys/kernel/random/boot_id"); err == nil {
		boot = strings.TrimSpace(string(b))
	}
	return boot + ":" + start
}

// linuxProcessStart reads the start-time field (22) of /proc/<pid>/stat.
func linuxProcessStart(pid int) (string, bool) {
	b, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "stat"))
	if err != nil {
		return "", false
	}
	s := string(b)
	// The comm field is parenthesized and may contain spaces or parentheses;
	// the fields after the LAST ')' start at field 3 (state), so start-time
	// (field 22) is index 19.
	end := strings.LastIndexByte(s, ')')
	if end < 0 || end+2 >= len(s) {
		return "", false
	}
	fields := strings.Fields(s[end+2:])
	if len(fields) <= 19 {
		return "", false
	}
	return fields[19], true
}

// Alive reports whether the owner process is observably alive on this host.
// A different host is never observable. A pid whose start marker differs is a
// reused pid and counts as dead. When the OS exposes no marker at all, a live
// pid is the only evidence and is treated as alive, so a live turn is never
// reaped by mistake.
func (o Owner) Alive() bool {
	if o.Host == "" || o.Host != currentHostname() || o.PID <= 0 {
		return false
	}
	current := ProcessStartMarker(o.PID)
	if o.PID == os.Getpid() {
		if o.Start != "" && current != "" {
			return o.Start == current
		}
		return true
	}
	if o.Start != "" && current != "" {
		return o.Start == current
	}
	return pidAlive(o.PID)
}

func currentHostname() string {
	host, _ := os.Hostname()
	return strings.TrimSpace(host)
}

// pidAlive probes one pid without disturbing it. On platforms where the probe
// itself is unsupported the answer is "alive": a conservative cleanup skips a
// row it cannot judge.
func pidAlive(pid int) bool {
	p, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	if err := p.Signal(syscall.Signal(0)); err != nil {
		switch runtime.GOOS {
		case "linux", "darwin", "freebsd", "openbsd", "netbsd":
			return false
		default:
			return true
		}
	}
	return true
}

// IsAbandoned reports whether one active session row must be closed as
// abandoned by a cleanup running as me. It is the single rule shared by the
// Postgres store and the in-memory backend:
//   - no recorded owner: only a row whose activity is older than the
//     conservative threshold is abandoned;
//   - the owner is on another host: never abandoned here (two processes on two
//     machines may share one database);
//   - the owner is on this host: abandoned exactly when it is not alive (a
//     reused pid does not count as alive).
func IsAbandoned(me Owner, rowOwner Owner, lastActivity, now time.Time, unknownOlderThan time.Duration) bool {
	if unknownOlderThan <= 0 {
		unknownOlderThan = 24 * time.Hour
	}
	if rowOwner.Host == "" {
		return now.Sub(lastActivity) > unknownOlderThan
	}
	if me.Host == "" || rowOwner.Host != me.Host {
		return false
	}
	return !rowOwner.Alive()
}

// SetSessionOwner records the process working on one session and refreshes its
// activity time. It is best-effort at the turn level; the caller does not stop
// a run when it fails.
func (s *Store) SetSessionOwner(ctx context.Context, id string, o Owner) error {
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()
	_, err := s.pool.Exec(ctx, `
		UPDATE sessions
		SET owner_host = $2, owner_pid = $3, owner_start = $4, last_activity_at = now()
		WHERE id = $1::uuid`, id, o.Host, o.PID, o.Start)
	if err != nil {
		return fmt.Errorf("store: set session owner: %w", err)
	}
	return nil
}

// CloseDeadOwnedSessions closes as aborted the active sessions whose recorded
// owner process is dead. It never closes a live owner's session: another host
// is not observable, and a same-host pid is checked against its process-start
// marker so a reused pid is detected. A row without any owner (created before
// the owner columns existed) is closed only when its activity is older than
// unknownOlderThan, a deliberately conservative threshold.
//
// The scan is bounded by DeadSessionScanLimit rows per call, ordered by oldest
// activity, so startup stays fast on an old database.
func (s *Store) CloseDeadOwnedSessions(ctx context.Context, me Owner, unknownOlderThan time.Duration) (int64, error) {
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()
	if unknownOlderThan <= 0 {
		return 0, fmt.Errorf("store: close dead owned sessions: unknown-owner threshold must be positive")
	}
	now := time.Now()
	rows, err := s.pool.Query(ctx, `
		SELECT id::text, owner_host, owner_pid, owner_start, last_activity_at
		FROM sessions
		WHERE status = 'active'
		ORDER BY last_activity_at
		LIMIT $1`, DeadSessionScanLimit)
	if err != nil {
		return 0, fmt.Errorf("store: scan dead owned sessions: %w", err)
	}
	var dead []string
	for rows.Next() {
		var (
			id           string
			host, start  string
			pid          int
			lastActivity time.Time
		)
		if err := rows.Scan(&id, &host, &pid, &start, &lastActivity); err != nil {
			rows.Close()
			return 0, fmt.Errorf("store: scan dead owned sessions: %w", err)
		}
		if IsAbandoned(me, Owner{Host: host, PID: pid, Start: start}, lastActivity, now, unknownOlderThan) {
			dead = append(dead, id)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, fmt.Errorf("store: scan dead owned sessions: %w", err)
	}
	rows.Close()
	if len(dead) == 0 {
		return 0, nil
	}
	tag, err := s.pool.Exec(ctx, `
		UPDATE sessions
		SET status = 'aborted', ended_at = now(), last_activity_at = now()
		WHERE status = 'active' AND id = ANY($1::uuid[])`, dead)
	if err != nil {
		return 0, fmt.Errorf("store: close dead owned sessions: %w", err)
	}
	return tag.RowsAffected(), nil
}
