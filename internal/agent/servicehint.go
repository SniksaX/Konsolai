package agent

import (
	"net"
	"regexp"
	"strconv"
	"strings"
)

// The local-service hint (B6): a check command that fails because a local
// service is not reachable is not retried blindly for minutes. The core detects
// that shape in a failed run_shell output and asks the frontend ONE question
// (retry the check after starting the service / continue without it / stop);
// the detection is only a hint and never changes a tool's recorded exit code.
// ServiceHintDecision is the user's choice for a failed local-service check.
type ServiceHintDecision int

const (
	// ServiceHintContinue carries on without retrying the check.
	ServiceHintContinue ServiceHintDecision = iota
	// ServiceHintRetry re-runs the check once after the user starts the service.
	ServiceHintRetry
	// ServiceHintStop stops the turn.
	ServiceHintStop
)

// ServiceHintConfirmer is the optional frontend question for a failed check
// whose output shows a local service is unreachable. A frontend that does not
// implement it keeps the plain failure path (the core never invents an answer).
type ServiceHintConfirmer interface {
	ConfirmServiceHint(cmd, hostPort string) (ServiceHintDecision, error)
}

var (
	localHostRe = regexp.MustCompile(`(?i)(localhost|127\.0\.0\.1|\[::1\]|::1)`)
	localPortRe = regexp.MustCompile(`(?i)\bport\s+([0-9]{1,5})\b`)
	hostPortRe  = regexp.MustCompile(`(?i)(localhost|127\.0\.0\.1|\[::1\]|::1):([0-9]{1,5})`)
)

// connectionFailureText reports whether output describes a refused/unreachable
// connection (the shapes of a missing local service).
func connectionFailureText(output string) bool {
	low := strings.ToLower(output)
	for _, marker := range []string{
		"connection refused", "econnrefused", "could not connect to server",
		"connect: connection refused", "failed to connect to", "connection attempt failed",
	} {
		if strings.Contains(low, marker) {
			return true
		}
	}
	return false
}

// LocalServiceFailure reports whether one failed command output describes a
// connection failure to a LOCAL host, and returns that host:port. Detection is a
// hint only: the caller decides what to ask, and the recorded exit code is never
// rewritten by it.
func LocalServiceFailure(output string) (string, bool) {
	if !connectionFailureText(output) {
		return "", false
	}
	if m := hostPortRe.FindStringSubmatch(output); m != nil {
		return normalizeHostPort(m[1], m[2]), true
	}
	host := localHostRe.FindString(output)
	if host == "" {
		return "", false
	}
	port := localPortRe.FindStringSubmatch(output)
	if port == nil {
		return "", false
	}
	return normalizeHostPort(host, port[1]), true
}

func normalizeHostPort(host, port string) string {
	n, err := strconv.Atoi(port)
	if err != nil || n <= 0 || n > 65535 {
		return ""
	}
	host = strings.Trim(strings.TrimSpace(host), "[]")
	if ip := net.ParseIP(host); ip != nil {
		host = ip.String()
	}
	return host + ":" + strconv.Itoa(n)
}
