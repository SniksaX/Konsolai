package trace

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/SniksaX/Konsolai/internal/redact"
	"github.com/SniksaX/Konsolai/internal/statedir"
)

// Call is one try of one model call, with everything that was sent and came back. It is
// one line of the file of its session.
type Call struct {
	At time.Time `json:"at"`
	// Who is the member or the sub-agent that called, or "main".
	Who     string `json:"who"`
	Model   string `json:"model"`
	Host    string `json:"host"`
	Attempt int    `json:"attempt"`
	MS      int64  `json:"ms"`
	// MaxTokens is the room for the answer that was asked for.
	MaxTokens  int      `json:"max_tokens,omitempty"`
	Thinking   bool     `json:"thinking,omitempty"`
	ToolChoice string   `json:"tool_choice,omitempty"`
	Tools      []string `json:"tools,omitempty"`
	// Same is how many messages are those of the call before of the same Who. Messages
	// are the ones after them.
	Same     int               `json:"same"`
	Messages []json.RawMessage `json:"messages,omitempty"`
	// Finish is the reason that the provider gave, or "" when the answer did not end.
	// The answer is what arrived, also when it was cut off.
	Finish    string          `json:"finish,omitempty"`
	Content   string          `json:"content,omitempty"`
	Reasoning string          `json:"reasoning,omitempty"`
	ToolCalls json.RawMessage `json:"tool_calls,omitempty"`
	Sent      int             `json:"sent,omitempty"`
	Cached    int             `json:"cached,omitempty"`
	Written   int             `json:"written,omitempty"`
	Error     string          `json:"error,omitempty"`
}

// maxCallsFile is the most that the calls of one session may take on disk.
const maxCallsFile = 512 << 20

// callFiles writes the calls. It is nil while they are not kept.
type callFiles struct {
	mu sync.Mutex
	// seen has the messages of the last call, by session and Who.
	seen map[[2]string][][32]byte
}

var calls atomic.Pointer[callFiles]

// callSession is the id of a session that a database has. Without one nothing is kept:
// nobody could find the file again or delete it.
var callSession = regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)

// FullFromEnv reports KONSOLAI_TRACE=full.
func FullFromEnv() bool {
	return strings.EqualFold(strings.TrimSpace(os.Getenv("KONSOLAI_TRACE")), "full")
}

// CallsDir is the folder with one file for each session whose calls were kept.
func CallsDir() string { return filepath.Join(statedir.Dir(), "calls") }

// KeepCalls keeps every model call whole from now on, or stops that.
func KeepCalls(on bool) {
	if !on {
		calls.Store(nil)
		return
	}
	calls.Store(&callFiles{seen: map[[2]string][][32]byte{}})
}

// DeleteCalls removes the calls of a session that is deleted.
func DeleteCalls(session string) error {
	if !callSession.MatchString(session) {
		return nil
	}
	if f := calls.Load(); f != nil {
		f.mu.Lock()
		defer f.mu.Unlock()
		for key := range f.seen {
			if key[0] == session {
				delete(f.seen, key)
			}
		}
	}
	if err := os.Remove(callsPath(session)); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("trace: %w", err)
	}
	return nil
}

func callsPath(session string) string { return filepath.Join(CallsDir(), session+".jsonl") }

type callerKey struct{}

type caller struct{ session, who string }

// ByCaller says on whose account the calls with this context go. An empty session or
// who stays as it was.
func ByCaller(ctx context.Context, session, who string) context.Context {
	c, _ := ctx.Value(callerKey{}).(caller)
	if session != "" {
		c.session = session
	}
	if who != "" {
		c.who = who
	}
	return context.WithValue(ctx, callerKey{}, c)
}

// KeepsCall reports whether a call with this context is kept.
func KeepsCall(ctx context.Context) bool {
	c, _ := ctx.Value(callerKey{}).(caller)
	return calls.Load() != nil && callSession.MatchString(c.session)
}

// KeepCall writes one call, with secrets masked. Messages are all that were sent. A
// failure is logged and changes nothing for the caller.
func KeepCall(ctx context.Context, one Call) {
	f := calls.Load()
	if f == nil || !KeepsCall(ctx) {
		return
	}
	by := ctx.Value(callerKey{}).(caller)
	if one.Who = by.who; one.Who == "" {
		one.Who = "main"
	}
	hashes := make([][32]byte, len(one.Messages))
	for i, m := range one.Messages {
		hashes[i] = sha256.Sum256(m)
	}
	mask := newCallMask(current.Load().secretSnapshot())
	f.mu.Lock()
	defer f.mu.Unlock()
	key := [2]string{by.session, one.Who}
	before := f.seen[key]
	for one.Same < min(len(before), len(hashes)) && before[one.Same] == hashes[one.Same] {
		one.Same++
	}
	fresh := make([]json.RawMessage, 0, len(hashes)-one.Same)
	for _, m := range one.Messages[one.Same:] {
		fresh = append(fresh, mask.raw(m))
	}
	one.Messages, one.ToolCalls = fresh, mask.raw(one.ToolCalls)
	one.Content, one.Reasoning, one.Error = mask.text(one.Content), mask.text(one.Reasoning), mask.text(one.Error)
	if err := appendCall(by.session, one); err != nil {
		Error("provider", "the call is not kept", "session", by.session, "error", err)
		return
	}
	f.seen[key] = hashes
}

func appendCall(session string, one Call) error {
	data := plainJSON(one)
	if data == nil {
		return errors.New("it is no JSON")
	}
	line := append(data, '\n')
	if err := os.MkdirAll(CallsDir(), 0o700); err != nil {
		return err
	}
	file, err := os.OpenFile(callsPath(session), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer file.Close()
	if info, err := file.Stat(); err != nil {
		return err
	} else if info.Size()+int64(len(line)) > maxCallsFile {
		return fmt.Errorf("the file has reached %d MiB", maxCallsFile>>20)
	}
	_, err = file.Write(line)
	return err
}

// callMask hides secrets: the registered ones and what looks like one.
type callMask struct{ known *strings.Replacer }

func newCallMask(secrets []string) callMask {
	// A longer one first, so a secret that holds another goes whole.
	slices.SortFunc(secrets, func(a, b string) int { return len(b) - len(a) })
	var pairs []string
	for _, secret := range secrets {
		pairs = append(pairs, secret, "***")
		// As it stands inside JSON text, such as the arguments of a tool call.
		if quoted := string(plainJSON(secret)); quoted != `"`+secret+`"` {
			pairs = append(pairs, quoted[1:len(quoted)-1], "***")
		}
	}
	return callMask{strings.NewReplacer(pairs...)}
}

// text masks the registered secrets first: half masked, one would no longer be found.
func (m callMask) text(text string) string {
	return redact.String(openAIKey.ReplaceAllString(m.known.Replace(text), "***"))
}

// raw masks each text in a JSON value.
func (m callMask) raw(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		v = string(raw)
	}
	return plainJSON(m.value(v))
}

func (m callMask) value(v any) any {
	switch v := v.(type) {
	case string:
		return m.text(v)
	case []any:
		for i := range v {
			v[i] = m.value(v[i])
		}
	case map[string]any:
		for k, one := range v {
			if text, ok := one.(string); ok && k == "arguments" {
				// JSON in a text: what a key like "password" holds goes too.
				v[k] = redact.Arguments(openAIKey.ReplaceAllString(m.known.Replace(text), "***"))
				continue
			}
			v[k] = m.value(one)
		}
	}
	return v
}

// plainJSON leaves <, > and & as they are.
func plainJSON(v any) json.RawMessage {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil
	}
	return bytes.TrimSpace(b.Bytes())
}
