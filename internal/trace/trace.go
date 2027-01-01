// Package trace is the opt-in structured trace of the web entry point
// (`konsolai web --trace`, or KONSOLAI_TRACE=1). It is a leaf package: the web
// server, the store, the provider client and the entry point report one line
// per event here, and the logger writes the same line to stderr and to a file
// under the state directory. Off by default; with no logger installed every
// call is a cheap no-op and the normal output is unchanged.
//
// One line is: <RFC3339Nano> <level> <area> <msg> key=value key=value...
// Redact is the single redaction function; every line (message and values) is
// passed through it before writing.
//
// KONSOLAI_TRACE=full (or --trace-full) also keeps every model call whole, see Call.
package trace

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/SniksaX/Konsolai/internal/redact"
)

// Level is the severity of one trace line.
type Level string

const (
	LevelDebug Level = "debug"
	LevelInfo  Level = "info"
	LevelWarn  Level = "warn"
	LevelError Level = "error"
)

// Logger writes one line per event to stderr and to a log file.
type Logger struct {
	mu      sync.Mutex
	out     io.Writer
	file    *os.File
	path    string
	secrets []string
}

var current atomic.Pointer[Logger]

// Open creates <stateDir>/logs/web-<date>-<pid>.log and a logger that writes
// every line to both the file and the given stderr writer. The caller prints
// Path() once.
func Open(stateDir string, stderr io.Writer) (*Logger, error) {
	if stderr == nil {
		stderr = os.Stderr
	}
	dir := filepath.Join(stateDir, "logs")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("trace: create log directory: %w", err)
	}
	path := filepath.Join(dir, fmt.Sprintf("web-%s-%d.log", time.Now().Format("2006-01-02"), os.Getpid()))
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, fmt.Errorf("trace: open log file: %w", err)
	}
	return &Logger{out: stderr, file: file, path: path}, nil
}

// Path is the log file path (empty when no logger is installed).
func (l *Logger) Path() string {
	if l == nil {
		return ""
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.path
}

// Close flushes and closes the file.
func (l *Logger) Close() {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file != nil {
		_ = l.file.Close()
		l.file = nil
	}
	if current.Load() == l {
		current.Store(nil)
	}
}

// Install makes l the process logger.
func Install(l *Logger) { current.Store(l) }

// Enabled reports whether a logger is installed.
func Enabled() bool { return current.Load() != nil }

// EnabledFromEnv reads KONSOLAI_TRACE (1/true/yes/on enable it).
func EnabledFromEnv() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("KONSOLAI_TRACE"))) {
	case "1", "true", "yes", "on", "full":
		return true
	}
	return false
}

// AddSecret registers a secret value that Redact must always mask. Safe to call
// once the entry point has read the token and the configured keys.
func AddSecret(values ...string) {
	l := current.Load()
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, value := range values {
		if len(strings.TrimSpace(value)) >= 4 && !slices.Contains(l.secrets, value) {
			l.secrets = append(l.secrets, value)
		}
	}
}

// line builds and writes one redacted trace line.
func (l *Logger) line(level Level, area, msg string, kv []any) {
	if l == nil {
		return
	}
	secrets := l.secretSnapshot()
	// The rules of the stored history too. The registered secrets go first: half
	// masked, one would no longer be found.
	mask := func(text string) string { return redact.String(Redact(text, secrets)) }
	var b strings.Builder
	b.WriteString(time.Now().UTC().Format(time.RFC3339Nano))
	b.WriteByte(' ')
	b.WriteString(string(level))
	b.WriteByte(' ')
	b.WriteString(area)
	b.WriteByte(' ')
	b.WriteString(mask(msg))
	for i := 0; i+1 < len(kv); i += 2 {
		if emptyTraceValue(kv[i+1]) {
			continue
		}
		b.WriteByte(' ')
		// Each value on its own: with its name before it, a count such as
		// prompt_tokens=123456 would look like a secret.
		fmt.Fprintf(&b, "%v=%s", kv[i], mask(fmt.Sprint(kv[i+1])))
	}
	text := Redact(b.String(), secrets)
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.out != nil {
		fmt.Fprintln(l.out, text)
	}
	if l.file != nil {
		fmt.Fprintln(l.file, text)
	}
}

// emptyTraceValue reports values that must not produce an empty key= in a
// trace line (nil, "", empty byte slices, nil pointers and empty pointer targets).
func emptyTraceValue(value any) bool {
	switch typed := value.(type) {
	case nil:
		return true
	case string:
		return typed == ""
	case []byte:
		return len(typed) == 0
	}
	rv := reflect.ValueOf(value)
	switch rv.Kind() {
	case reflect.Pointer, reflect.Interface:
		return rv.IsNil()
	}
	return false
}

func (l *Logger) secretSnapshot() []string {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.secrets...)
}

// Log writes one line if a logger is installed.
func Log(level Level, area, msg string, kv ...any) {
	current.Load().line(level, area, msg, kv)
}

func Info(area, msg string, kv ...any)  { Log(LevelInfo, area, msg, kv...) }
func Warn(area, msg string, kv ...any)  { Log(LevelWarn, area, msg, kv...) }
func Error(area, msg string, kv ...any) { Log(LevelError, area, msg, kv...) }

var (
	bearerPattern = regexp.MustCompile(`(?i)\bBearer\s+[A-Za-z0-9._~+/=-]+`)
	keyPattern    = regexp.MustCompile(`(?i)\b(api[_-]?key|authorization|password|passwd|secret|token|access[_-]?token|refresh[_-]?token|web[_-]?token)(\s*[=:]\s*)("(?:[^"\\]|\\.)*"|[^\s,;]+)`)
	openAIKey     = regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{8,}`)
	dsnPassword   = regexp.MustCompile(`(?i)\b(postgres(?:ql)?://[^:/\s]+:)[^@\s]+@`)
)

// Redact masks API keys, bearer tokens, the web token, DSN passwords and every
// registered secret value. It is the ONLY redaction helper: callers pass the
// complete line through it, and the logger does so again as a last defence.
func Redact(text string, secrets []string) string {
	for _, secret := range secrets {
		if len(secret) >= 4 && strings.Contains(text, secret) {
			text = strings.ReplaceAll(text, secret, "***")
		}
	}
	text = bearerPattern.ReplaceAllString(text, "Bearer ***")
	text = keyPattern.ReplaceAllString(text, "${1}${2}***")
	text = openAIKey.ReplaceAllString(text, "***")
	text = dsnPassword.ReplaceAllString(text, "${1}***@")
	return text
}
