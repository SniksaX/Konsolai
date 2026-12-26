package web_test

// B7 VERIFY-FIRST REGRESSION: a browser build turn reported "wrote main.go
// (386 bytes)" and a later read_file showed its content, but the directory
// listing at the end named only go.mod and main_test.go. The test drives that
// exact build turn through the real web path -- app.WebStarter, the real agent
// loop and a scripted testsupport provider behind POST /api/turns and the SSE
// answer flow -- and then checks the filesystem: every path any activity line
// or tool result reported as written must exist in the project dir with the
// reported size and the exact scripted content, the two files written by the
// write_file calls and the go.mod created by `go mod init` must all be there,
// the stored file-change rows must match the bytes on disk, and a final
// read_file + list_dir of the turn must still see what was written.
//
// VERIFICATION RECORD (dev 0f1877c): the reported symptom did NOT reproduce in
// either web chain. main.go and main_test.go are on disk with exactly the
// scripted bytes and their reported sizes, go.mod from `go mod init` is there,
// the stored file changes hash the same bytes, and the turn's own read_file and
// list_dir see all three files. A separate probe turn that failed its first
// `go build ./...` and rewrote main.go also ended with the fixed file on disk,
// so the overwrite/repair path leaves no missing file either. The write path is
// internal/tools fs.go atomicWrite (temp file + rename) and no code reachable
// from a turn deletes project files, so a "reported written but missing" state
// has no producer in this chain; this test pins that guarantee.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/app"
	"github.com/SniksaX/Konsolai/internal/corestate"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/testsupport"
	"github.com/SniksaX/Konsolai/internal/web"
)

// b7MainGo and b7MainTestGo are the neutral files of the scripted build turn.
// They are stdlib-only so the turn's real `go build ./...` and `go test ./...`
// run offline inside the temp project.
const (
	b7MainGo = `package main

import (
	"fmt"
	"net/http"
)

func health(w http.ResponseWriter, r *http.Request) {
	fmt.Fprint(w, "ok")
}

func main() {
	http.HandleFunc("/health", health)
	_ = http.ListenAndServe(":8080", nil)
}
`

	b7MainTestGo = `package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHealth(t *testing.T) {
	w := httptest.NewRecorder()
	health(w, httptest.NewRequest(http.MethodGet, "/health", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("health status = %d, want %d", w.Code, http.StatusOK)
	}
	if got := w.Body.String(); got != "ok" {
		t.Fatalf("health body = %q, want ok", got)
	}
}
`
)

const (
	// b7TurnText is the neutral browser-shaped prompt: the session title uses it.
	b7TurnText = "build the shop service"
)

var (
	// b7WriteResult matches the write_file tool result line.
	b7WriteResult = regexp.MustCompile(`^wrote (\S+) \((\d+) bytes\)$`)
	// b7WriteSummary matches the write_file activity summary line.
	b7WriteSummary = regexp.MustCompile(`^write (\S+) \((\d+) B, .+\)$`)
)

// b7BuildReplies is the scripted build turn the maintainer reported: propose a
// plan for go.mod/main.go/main_test.go, create the module, write both files,
// build, test, read main.go back and list the directory before finishing.
func b7BuildReplies() []llm.Message {
	return []llm.Message{
		approvalPlan("create the shop module",
			[]string{"go.mod", "main.go", "main_test.go"},
			[]string{"go mod init shop", "go build ./...", "go test ./..."}),
		approvalToolCall("b7-shell-init", "run_shell", map[string]any{"cmd": "go mod init shop"}),
		approvalToolCall("b7-write-main", "write_file", map[string]any{"path": "main.go", "content": b7MainGo}),
		approvalToolCall("b7-write-test", "write_file", map[string]any{"path": "main_test.go", "content": b7MainTestGo}),
		approvalToolCall("b7-shell-build", "run_shell", map[string]any{"cmd": "go build ./..."}),
		approvalToolCall("b7-shell-test", "run_shell", map[string]any{"cmd": "go test ./..."}),
		approvalToolCall("b7-read-main", "read_file", map[string]any{"path": "main.go"}),
		approvalToolCall("b7-list-dir", "list_dir", map[string]any{"path": "."}),
		testsupport.FinishCall(),
	}
}

// TestB7BuildTurnWritesReportedFiles is the B7 gate: the build turn runs
// through the production web chain and every write it reports is checked
// against disk, the stored file changes and the final listing.
func TestB7BuildTurnWritesReportedFiles(t *testing.T) {
	t.Run("memory", func(t *testing.T) {
		server := startB7Web(t, buildDecision, b7BuildReplies()...)
		run := b7DriveBuildTurn(t, server)
		b7AssertReportedWrites(t, server.projectDir, run)
		b7AssertFileChanges(t, server, run.sessionID, server.projectDir)
	})
	t.Run("postgres", func(t *testing.T) {
		server := startPostgresWeb(t, buildDecision, b7BuildReplies()...)
		run := b7DriveBuildTurn(t, server.approvalServer)
		b7AssertReportedWrites(t, server.projectDir, run)
		b7AssertFileChanges(t, server.approvalServer, run.sessionID, server.projectDir)
	})
}

// startB7Web is the production web chain over the in-memory session service,
// with the memory guard wired to that same service so messages, actions and
// file changes are stored exactly as the Postgres service stores them. The
// project dir carries the bare .git marker the web entry treats as a repo.
func startB7Web(t *testing.T, decision string, replies ...llm.Message) *approvalServer {
	t.Helper()
	client, provider, endpoint := testsupport.NewProvider(t, decision, replies...)
	projectDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(projectDir, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(projectDir)
	profile := approvalProfile(endpoint)
	svc := session.NewMemory(session.MemoryOptions{})
	startTurn := app.WebStarter(app.WebStarterOptions{
		Profile: profile, Client: client, Mem: memory.NewGuardService(svc, nil),
		Runtime: corestate.New(corestate.Options{}), Version: "test", CWD: projectDir,
	})
	srv, err := web.New(web.Options{
		Sessions: svc, CWD: projectDir, Profile: profile.Name, Version: "test", History: "saved",
		Approval: "ask", Models: []web.Model{{Name: "main", Model: "test"}}, StartTurn: startTurn,
	})
	if err != nil {
		t.Fatal(err)
	}
	httpSrv := newB7HTTPServer(t, srv)
	return &approvalServer{
		t: t, base: httpSrv, projectDir: projectDir, srv: srv, provider: provider,
		browser: approvalExchange(t, srv, httpSrv), sessions: svc,
	}
}

// newB7HTTPServer starts the httptest listener and registers its cleanups.
func newB7HTTPServer(t *testing.T, srv *web.Server) string {
	t.Helper()
	httpSrv := httptest.NewServer(srv.Handler())
	t.Cleanup(httpSrv.Close)
	t.Cleanup(srv.Shutdown) // cancel a stuck turn before the listener closes
	return httpSrv.URL
}

// b7Run is one driven build turn: its ids, stream frames and stored messages.
type b7Run struct {
	sessionID string
	frames    []approvalFrame
	messages  []b7StoredMessage
}

// b7StoredMessage is one session message the page reads back.
type b7StoredMessage struct {
	Seq     int    `json:"seq"`
	Role    string `json:"role"`
	Content string `json:"content"`
}

// b7DriveBuildTurn posts the turn, answers every question the real web
// interactor asks the way the page would and reads the stream to stream_closed.
func b7DriveBuildTurn(t *testing.T, server *approvalServer) b7Run {
	t.Helper()
	turnID, sessionID := server.postTurnIDs(b7TurnText, "")
	stream := server.openEvents()
	defer stream.close()
	var frames []approvalFrame
	for {
		f, ok := stream.next()
		if !ok {
			t.Fatalf("build turn stream ended without stream_closed; frames %v", frameTypes(frames))
		}
		frames = append(frames, f)
		if f.Type == "question" {
			q := f.question(t)
			server.answerQuestion(turnID, q.QuestionID, b7DecisionFor(t, q))
		}
		if f.Type == "stream_closed" {
			break
		}
	}
	// Turn finished: the last two frames are turn_ended(exit 0) then
	// stream_closed(status finished).
	assertTurnEnd(t, frames, 0, "finished")

	detail := server.sessionDetail(sessionID)
	raw, err := json.Marshal(detail["messages"])
	if err != nil {
		t.Fatalf("encode stored messages: %v", err)
	}
	var messages []b7StoredMessage
	if err := json.Unmarshal(raw, &messages); err != nil {
		t.Fatalf("decode stored messages: %v", err)
	}
	return b7Run{sessionID: sessionID, frames: frames, messages: messages}
}

// b7DecisionFor answers one question the way the browser does: approve the plan
// for all, approve the separate code-running questions.
func b7DecisionFor(t *testing.T, q approvalQuestion) string {
	t.Helper()
	var want []string
	switch q.Kind {
	case "plan_approval", "outside_plan", "run_confirm", "set_confirm", "index_confirm", "undo_confirm":
		want = []string{"approve_all", "approve"}
	case "sensitive_write", "run_written_file":
		want = []string{"approve"}
	case "remote_confirm", "mcp_private":
		want = []string{"yes"}
	default:
		want = []string{"approve", "yes"}
	}
	for _, decision := range want {
		if q.choiceDecision(decision) {
			return decision
		}
	}
	t.Fatalf("question %q offers no answer this test knows: %+v", q.Kind, q.Choices)
	return ""
}

// b7AssertReportedWrites checks every write the turn claimed against the disk,
// the activity frames, the required module files and the final read/list tools.
func b7AssertReportedWrites(t *testing.T, projectDir string, run b7Run) {
	t.Helper()
	reported := map[string]int{}
	for _, m := range run.messages {
		if m.Role != "tool" {
			continue
		}
		for _, line := range strings.Split(m.Content, "\n") {
			match := b7WriteResult.FindStringSubmatch(strings.TrimSpace(line))
			if match == nil {
				continue
			}
			size, err := strconv.Atoi(match[2])
			if err != nil {
				t.Fatalf("write result %q: %v", line, err)
			}
			if prev, ok := reported[match[1]]; ok && prev != size {
				t.Fatalf("write %s reported with two sizes: %d and %d", match[1], prev, size)
			}
			reported[match[1]] = size
		}
	}
	if len(reported) == 0 {
		t.Fatalf("the build turn reported no write_file result; stored messages: %+v", run.messages)
	}

	// The activity lines the page shows must name the same files and sizes.
	activity := map[string]int{}
	for _, f := range run.frames {
		if f.Type != "tool_started" {
			continue
		}
		var started struct {
			Tool    string `json:"tool"`
			Summary string `json:"summary"`
		}
		if err := json.Unmarshal(f.Data, &started); err != nil {
			t.Fatalf("decode tool_started: %v (data %s)", err, f.Data)
		}
		if started.Tool != "write_file" {
			continue
		}
		match := b7WriteSummary.FindStringSubmatch(started.Summary)
		if match == nil {
			t.Fatalf("write activity summary %q is not the written-file line", started.Summary)
		}
		size, err := strconv.Atoi(match[2])
		if err != nil {
			t.Fatalf("write activity summary %q: %v", started.Summary, err)
		}
		activity[match[1]] = size
	}
	for path, size := range activity {
		if got, ok := reported[path]; !ok {
			t.Fatalf("activity reported writing %s but no tool result did", path)
		} else if got != size {
			t.Fatalf("activity reported %d bytes for %s, the tool result %d", size, path, got)
		}
	}
	for _, name := range []string{"main.go", "main_test.go"} {
		if _, ok := reported[name]; !ok {
			t.Fatalf("the turn never reported writing %s; reported %v", name, reported)
		}
	}

	expected := map[string]string{"main.go": b7MainGo, "main_test.go": b7MainTestGo}
	for path, size := range reported {
		want, ok := expected[path]
		if !ok {
			t.Fatalf("the turn reported writing an unexpected path %q (reported %v)", path, reported)
		}
		abs := filepath.Join(projectDir, filepath.FromSlash(path))
		info, err := os.Stat(abs)
		if err != nil {
			t.Fatalf("the build turn reported \"wrote %s (%d bytes)\" but %s is missing on disk: %v", path, size, abs, err)
		}
		if info.IsDir() {
			t.Fatalf("%s is a directory, the turn reported a file", abs)
		}
		if info.Size() != int64(size) {
			t.Fatalf("%s is %d bytes on disk, the turn reported %d", abs, info.Size(), size)
		}
		raw, err := os.ReadFile(abs)
		if err != nil {
			t.Fatalf("read %s: %v", abs, err)
		}
		if string(raw) != want {
			t.Fatalf("%s content on disk:\n%s\nwant:\n%s", path, raw, want)
		}
	}

	// The module and both written files must be present after the turn.
	for _, name := range []string{"go.mod", "main.go", "main_test.go"} {
		abs := filepath.Join(projectDir, name)
		if _, err := os.Stat(abs); err != nil {
			t.Fatalf("%s is missing after the build turn: %v", abs, err)
		}
	}
	goMod, err := os.ReadFile(filepath.Join(projectDir, "go.mod"))
	if err != nil {
		t.Fatalf("read go.mod: %v", err)
	}
	if !strings.Contains(string(goMod), "module shop") {
		t.Fatalf("go.mod content %q does not name the module", goMod)
	}

	// The later read_file showed main.go's content; it must still be readable
	// and must not be an error result.
	readSeen := false
	for _, m := range run.messages {
		if m.Role != "tool" {
			continue
		}
		if strings.Contains(m.Content, "func health(") && strings.Contains(m.Content, "package main") {
			readSeen = true
		}
	}
	if !readSeen {
		t.Fatalf("the later read_file did not return main.go's content: %+v", run.messages)
	}

	// The final list_dir must show the same three files the maintainer's
	// listing lacked.
	listSeen := false
	for _, m := range run.messages {
		if m.Role != "tool" {
			continue
		}
		if strings.Contains(m.Content, "go.mod") && strings.Contains(m.Content, "main.go") && strings.Contains(m.Content, "main_test.go") {
			listSeen = true
		}
	}
	if !listSeen {
		t.Fatalf("no tool result listed go.mod, main.go and main_test.go together; stored messages: %+v", run.messages)
	}
}

// b7AssertFileChanges checks the stored file-change rows match the bytes the
// turn left on disk: every stored path still exists, its after hash is the
// on-disk hash, a created file has no before hash, and the diff is present.
// A stored change whose file is missing is the B7 symptom, so it fails here.
func b7AssertFileChanges(t *testing.T, server *approvalServer, sessionID, projectDir string) {
	t.Helper()
	detail := server.sessionDetail(sessionID)
	raw, err := json.Marshal(detail["file_changes"])
	if err != nil {
		t.Fatalf("encode stored file changes: %v", err)
	}
	var changes []struct {
		Path       string `json:"path"`
		Existed    bool   `json:"existed"`
		BeforeHash string `json:"before_hash"`
		AfterHash  string `json:"after_hash"`
		Diff       string `json:"diff"`
	}
	if err := json.Unmarshal(raw, &changes); err != nil {
		t.Fatalf("decode stored file changes: %v", err)
	}
	// go.mod comes from a command that ran outside a sandbox.
	seen := map[string]bool{"go.mod": false, "main.go": false, "main_test.go": false}
	for _, change := range changes {
		if _, ok := seen[change.Path]; !ok {
			t.Fatalf("unexpected stored file change %q; changes: %+v", change.Path, changes)
		}
		disk, err := os.ReadFile(filepath.Join(projectDir, filepath.FromSlash(change.Path)))
		if err != nil {
			t.Fatalf("stored file change %s refers to a file missing on disk: %v", change.Path, err)
		}
		sum := sha256.Sum256(disk)
		if got := hex.EncodeToString(sum[:]); change.AfterHash != got {
			t.Fatalf("file change %s after hash %s, disk bytes hash %s", change.Path, change.AfterHash, got)
		}
		if change.Existed {
			t.Fatalf("file change %s says the file existed before, the scripted turn creates it", change.Path)
		}
		if change.BeforeHash != "" {
			t.Fatalf("file change %s has before hash %q for a file that did not exist", change.Path, change.BeforeHash)
		}
		if strings.TrimSpace(change.Diff) == "" {
			t.Fatalf("file change %s stored an empty diff", change.Path)
		}
		seen[change.Path] = true
	}
	for name, ok := range seen {
		if !ok {
			t.Fatalf("no stored file change for %s; changes: %+v", name, changes)
		}
	}
}
