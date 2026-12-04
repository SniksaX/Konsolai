package web_test

// TestWebScreenshots renders the real web frontend with a headless
// Chromium/Chrome. It is opt-in twice over: KONSOLAI_WEB_SHOTS must name the
// output directory and a real Chromium or Chrome binary must be present, so the
// default `go test ./internal/web` stays offline and fast. Brave is never used:
// its headless screenshot mode hangs.
//
// The page is served by the production chain, not a harness fake: web.New over
// the committed embedded dist, StartTurn = app.WebStarter over the scripted
// testsupport provider and the in-memory session service, on an httptest
// server. Each frame goes through the real token exchange over HTTP and then
// through the prescribed Chrome command line
//
//	--headless=new --disable-gpu --no-sandbox --window-size=1440,900
//	--virtual-time-budget=... --screenshot=<file> <url>
//
// (falling back to --headless for Chromium older than 110).
//
// Chrome's plain --screenshot can only load one URL; it cannot click or type.
// The frames that need a live SSE question card or the client-side Trajectory
// tab are therefore data-reachable over HTTP but not renderable this way, and
// the report says so per frame instead of failing the test. Nothing here
// depends on the browser to keep the package green: a missing browser skips,
// and a frame the browser cannot render is logged and recorded.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/app"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/corestate"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/testsupport"
	"github.com/SniksaX/Konsolai/internal/web"
)

const (
	// shotFrameWidth/Height are the requested viewport of every frame.
	shotFrameWidth  = 1440
	shotFrameHeight = 900
	// shotVirtualTimeMS lets the SPA run its bootstrap/session fetches and
	// paints before Chrome takes the screenshot. --virtual-time-budget pauses
	// virtual time while a network load is pending, so this is a ceiling, not a
	// fixed wait.
	shotVirtualTimeMS = 8000
	// shotDeadline bounds the HTTP side of one frame: turn streaming, answer
	// posts and the idle poll. Like the approval tests, a hung turn must fail
	// loudly instead of blocking the package.
	// shotProfileName is the profile the page bootstrap names.
	shotProfileName = "web-shots"

	// shotActDecision is the scripted router reply for an act turn, which needs
	// the plan under the built-in profile.
	shotActDecision = `{"intent":"act","language":"en","reason":"test","reasoning":true,"effort":"high","task":"other","continues_session":0,"needs_memory":false}`
)

// shotDeadline bounds the HTTP side of one frame and shotBrowserTimeout one
// Chrome invocation; both honour KONSOLAI_TEST_TIMEOUT_SCALE.
var (
	shotDeadline       = scaledTestTimeout(20 * time.Second)
	shotBrowserTimeout = scaledTestTimeout(60 * time.Second)
	// shotAnswerDecision is the scripted router reply for a plain answer turn.
	shotAnswerDecision = `{"intent":"answer","language":"en","reason":"test","reasoning":false,"effort":"low","task":"other","continues_session":0,"needs_memory":false}`

	// Neutral page data: the session title is the turn text and the answer text
	// comes from the scripted provider.
	shotChatText   = "Explain the build workflow."
	shotAnswerText = "The build runs the local checks and writes a single static binary."
	shotActText    = "Plan the Makefile for the demo project."
)

// TestWebScreenshots renders the five web frames under KONSOLAI_WEB_SHOTS and
// writes report.txt next to them. It skips when the output directory is not
// requested or when there is no screenshot-capable Chromium/Chrome.
func TestWebScreenshots(t *testing.T) {
	shotsDir := strings.TrimSpace(os.Getenv("KONSOLAI_WEB_SHOTS"))
	if shotsDir == "" {
		t.Skip("KONSOLAI_WEB_SHOTS is not set; skipping the headless screenshot renderer")
	}
	abs, err := filepath.Abs(shotsDir)
	if err != nil {
		t.Skipf("KONSOLAI_WEB_SHOTS=%q is not a usable path: %v", shotsDir, err)
	}
	browser, err := findShotBrowser(t)
	if err != nil {
		t.Skipf("no headless Chromium/Chrome to render web screenshots: %v", err)
	}
	mode, err := probeHeadless(t, browser)
	if err != nil {
		t.Skipf("browser %s cannot render a headless test page: %v", browser.bin, err)
	}
	browser.mode = mode
	if err := os.MkdirAll(abs, 0o755); err != nil {
		t.Skipf("could not create KONSOLAI_WEB_SHOTS directory: %v", err)
	}
	t.Logf("screenshot browser: %s (%s) using %s; frames go under %s", browser.bin, browser.version, browser.mode, abs)

	report := &shotReport{t: t, dir: abs, browser: browser}
	t.Cleanup(report.write)

	t.Run("chat", func(t *testing.T) { runChatFrame(t, browser, abs, report) })
	t.Run("plan", func(t *testing.T) { runPlanFrame(t, report) })
	t.Run("sensitive-write", func(t *testing.T) { runSensitiveFrame(t, report) })
	t.Run("trajectory", func(t *testing.T) { runTrajectoryFrame(t, report) })
	t.Run("empty", func(t *testing.T) { runEmptyFrame(t, browser, abs, report) })

	t.Logf("screenshot frames: %d rendered, %d not rendered; see %s", report.renderedCount(), len(report.entries)-report.renderedCount(), filepath.Join(abs, "report.txt"))
}

// runChatFrame covers frame 1: a finished answer turn is captured as chat.png.
func runChatFrame(t *testing.T, browser *shotBrowser, dir string, report *shotReport) {
	t.Helper()
	server := startShotServer(t, "ask", shotAnswerDecision, testsupport.ContentMessage(shotAnswerText))
	_, sessionID := server.postTurn(shotChatText, "")
	stream := server.openEvents()
	frames := stream.collectUntilClosed()
	stream.close()
	server.waitIdle(sessionID)
	if len(frames) == 0 || frames[0].Type != "turn_started" {
		t.Fatalf("chat frame: first stream frame was not turn_started: %v", shotFrameTypes(frames))
	}

	// The page loads the stored conversation from the session service, so the
	// scripted answer must be recorded there before the frame is worth taking.
	msgs := server.sessionMessages(sessionID)
	answered := false
	for _, m := range msgs {
		if m.Role == "assistant" && strings.Contains(m.Content, shotAnswerText) {
			answered = true
			break
		}
	}
	if !answered {
		t.Fatalf("chat frame: answer turn recorded no scripted assistant message in session %s: %+v", sessionID, msgs)
	}

	out := filepath.Join(dir, "chat.png")
	domCheck, domErr := domHasShotContent(t, browser, server.pageURL(), shotAnswerText)
	if domErr != nil {
		t.Logf("chat frame: rendered DOM check unavailable: %v", domErr)
	} else if !domCheck {
		if err := captureShot(t, browser, server.pageURL(), out); err != nil {
			report.skipped("chat", fmt.Sprintf("the conversation is stored in the session but the page did not render it and the diagnostic screenshot failed too: %v", err))
		} else {
			report.skipped("chat", fmt.Sprintf("the conversation is stored in the session (%d messages, %d streamed frames) but the rendered DOM did not contain the scripted answer, so the page was still loading when Chrome fired (wrote %s for diagnosis)", len(msgs), len(frames), out))
		}
	} else if err := captureShot(t, browser, server.pageURL(), out); err != nil {
		report.skipped("chat", "the conversation is stored in the session but the browser did not write chat.png: "+err.Error())
	} else {
		report.rendered("chat", fmt.Sprintf("finished answer turn (%d recorded messages, %d streamed frames, rendered DOM carries the scripted answer); a live stream cannot be frozen through plain --screenshot because the page only opens /events for a turn it started itself, so the finished conversation is captured", len(msgs), len(frames)))
	}
}

// runPlanFrame covers frame 2: the act turn is driven to its plan question,
// which proves the frame's data exists, but a loaded page cannot show the card.
func runPlanFrame(t *testing.T, report *shotReport) {
	t.Helper()
	server := startShotServer(t, "ask", shotActDecision, testsupport.PlanCall("write a file", "a.txt"))
	_, sessionID := server.postTurn(shotActText, "")
	stream := server.openEvents()
	_, frame := stream.collectUntilQuestion()
	question := frame.question(t)
	stream.close()
	server.stopTurn(sessionID)
	if question.Kind != "plan_approval" {
		t.Fatalf("plan frame: question kind %q, want plan_approval (title %q)", question.Kind, question.Title)
	}
	report.skipped("plan", fmt.Sprintf("the plan card is drawn from a live SSE question frame and the page only opens GET /events for a turn it started from its own composer, so a plain --screenshot load cannot start or attach to the turn and no plan.png was written; the server did reach the plan_approval question %q for session %s", question.Title, sessionID))
}

// runSensitiveFrame covers frame 3: after the plan is answered approve_all the
// scripted Makefile write still asks sensitive_write, but the pending card is
// a live-SSE-only render like the plan card.
func runSensitiveFrame(t *testing.T, report *shotReport) {
	t.Helper()
	server := startShotServer(t, "ask", shotActDecision,
		testsupport.PlanCall("write a Makefile", "Makefile"),
		testsupport.Assistant(testsupport.ToolCall("w1", "write_file", `{"path":"Makefile","content":"all:\n\t@true\n"}`)),
		testsupport.FinishCall(),
	)
	turnID, sessionID := server.postTurn(shotActText, "")
	stream := server.openEvents()
	_, planFrame := stream.collectUntilQuestion()
	plan := planFrame.question(t)
	if plan.Kind != "plan_approval" {
		t.Fatalf("sensitive-write frame: first question kind %q, want plan_approval", plan.Kind)
	}
	server.answerQuestion(turnID, plan.QuestionID, "approve_all")
	_, sensitiveFrame := stream.collectUntilQuestion()
	sensitive := sensitiveFrame.question(t)
	stream.close()
	server.stopTurn(sessionID)
	if sensitive.Kind != "sensitive_write" {
		t.Fatalf("sensitive-write frame: question kind %q, want sensitive_write (title %q)", sensitive.Kind, sensitive.Title)
	}
	if sensitive.choiceDecision("approve_all") {
		t.Fatalf("sensitive-write frame: question choices %+v must not offer approve_all", sensitive.Choices)
	}
	report.skipped("sensitive-write", fmt.Sprintf("like the plan card, the sensitive-write card is a live SSE question frame and the page cannot attach to a turn it did not start, so no sensitive.png was written; the server did reach the sensitive_write question %q for session %s after the plan was approved with approve_all", sensitive.Title, sessionID))
}

// runTrajectoryFrame covers frame 4's data: a session with stored messages is
// visible through the trajectory endpoint, but the tab itself needs a click.
func runTrajectoryFrame(t *testing.T, report *shotReport) {
	t.Helper()
	server := startShotServer(t, "ask", shotAnswerDecision)
	ctx := context.Background()
	id, err := server.sessions.CreateSession(ctx, store.NewSession{Profile: shotProfileName, CWD: server.projectDir, Title: shotChatText})
	if err != nil {
		t.Fatalf("trajectory frame: create session: %v", err)
	}
	seq, err := server.sessions.NextSeq(ctx, id)
	if err != nil {
		t.Fatalf("trajectory frame: next sequence: %v", err)
	}
	if err := server.sessions.AppendMessage(ctx, id, seq, store.Message{Role: "user", Content: shotChatText}); err != nil {
		t.Fatalf("trajectory frame: append user message: %v", err)
	}
	seq, err = server.sessions.NextSeq(ctx, id)
	if err != nil {
		t.Fatalf("trajectory frame: next sequence: %v", err)
	}
	if err := server.sessions.AppendMessage(ctx, id, seq, store.Message{Role: "assistant", Content: shotAnswerText}); err != nil {
		t.Fatalf("trajectory frame: append assistant message: %v", err)
	}
	events := server.sessionTrajectory(t, id)
	if events == 0 {
		t.Fatalf("trajectory frame: session %s has no trajectory events", id)
	}
	report.skipped("trajectory", fmt.Sprintf("the Trajectory tab is client-side React state that defaults to Chat and has no URL or query selector, so plain --screenshot cannot click it; GET /api/sessions/%s/trajectory returns %d events, but the tab frame is not rendered", id, events))
}

// runEmptyFrame covers frame 5: a fresh server with no sessions renders the
// empty conversation intro.
func runEmptyFrame(t *testing.T, browser *shotBrowser, dir string, report *shotReport) {
	t.Helper()
	server := startShotServer(t, "ask", shotAnswerDecision)
	sessions := server.sessionCount(t)
	if sessions != 0 {
		t.Fatalf("empty frame: fresh server lists %d sessions, want 0", sessions)
	}
	const want = "This session is empty"
	out := filepath.Join(dir, "empty.png")
	domCheck, domErr := domHasShotContent(t, browser, server.pageURL(), want)
	if domErr != nil {
		t.Logf("empty frame: rendered DOM check unavailable: %v", domErr)
	} else if !domCheck {
		if err := captureShot(t, browser, server.pageURL(), out); err != nil {
			report.skipped("empty", fmt.Sprintf("the page did not render the empty conversation intro and the diagnostic screenshot failed too: %v", err))
		} else {
			report.skipped("empty", fmt.Sprintf("the page did not render the empty conversation intro (%q missing from the DOM) before Chrome fired (wrote %s for diagnosis)", want, out))
		}
		return
	}
	if err := captureShot(t, browser, server.pageURL(), out); err != nil {
		report.skipped("empty", "the browser did not write empty.png: "+err.Error())
		return
	}
	report.rendered("empty", "fresh in-memory backend with no sessions: the page auto-selects a draft session and renders the empty conversation intro")
}

// shotReport records one line per frame and writes report.txt next to the PNGs.
type shotReport struct {
	t       *testing.T
	dir     string
	browser *shotBrowser
	entries []shotEntry
}

// shotEntry is one frame's outcome.
type shotEntry struct {
	name   string
	status string
	detail string
}

// rendered records a frame the browser wrote.
func (r *shotReport) rendered(name, detail string) {
	detail = oneLine(detail)
	r.t.Logf("frame %s rendered: %s", name, detail)
	r.entries = append(r.entries, shotEntry{name: name, status: "rendered", detail: detail})
}

// skipped records a frame that could not be rendered and why.
func (r *shotReport) skipped(name, reason string) {
	reason = oneLine(reason)
	r.t.Logf("frame %s not rendered: %s", name, reason)
	r.entries = append(r.entries, shotEntry{name: name, status: "not rendered", detail: reason})
}

// oneLine flattens multi-line question text so one frame stays one report row.
func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// renderedCount reports how many frames were written.
func (r *shotReport) renderedCount() int {
	n := 0
	for _, e := range r.entries {
		if e.status == "rendered" {
			n++
		}
	}
	return n
}

// write writes report.txt; a write failure is logged, never fatal.
func (r *shotReport) write() {
	var b strings.Builder
	fmt.Fprintf(&b, "Konsolai web screenshot report\n")
	fmt.Fprintf(&b, "browser: %s (%s, %s)\n", r.browser.bin, r.browser.version, r.browser.mode)
	fmt.Fprintf(&b, "frames: %d of %d rendered\n\n", r.renderedCount(), len(r.entries))
	for _, e := range r.entries {
		fmt.Fprintf(&b, "%-16s %-13s %s\n", e.name, e.status, e.detail)
	}
	path := filepath.Join(r.dir, "report.txt")
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		r.t.Logf("could not write the screenshot report: %v", err)
		return
	}
	r.t.Logf("screenshot report: %s", path)
}

// shotBrowser is the headless browser once found and probed.
type shotBrowser struct {
	bin     string
	version string
	mode    string
}

// findShotBrowser resolves KONSOLAI_CHROME first, then the standard Chromium
// and Chrome names. Brave is detected and skipped: it hangs headless.
func findShotBrowser(t *testing.T) (*shotBrowser, error) {
	t.Helper()
	var notes []string
	var candidates []string
	if env := strings.TrimSpace(os.Getenv("KONSOLAI_CHROME")); env != "" {
		candidates = append(candidates, env)
	}
	for _, name := range []string{"chromium", "chromium-browser", "google-chrome", "google-chrome-stable", "chrome"} {
		if path, err := exec.LookPath(name); err == nil {
			candidates = append(candidates, path)
		}
	}
	for _, candidate := range candidates {
		path := candidate
		if strings.Contains(strings.ToLower(filepath.Base(candidate)), "brave") {
			notes = append(notes, candidate+" is Brave, which hangs headless")
			continue
		}
		if !strings.ContainsRune(candidate, os.PathSeparator) {
			resolved, err := exec.LookPath(candidate)
			if err != nil {
				notes = append(notes, candidate+": not on PATH")
				continue
			}
			path = resolved
		} else if info, err := os.Stat(candidate); err != nil || info.IsDir() {
			notes = append(notes, candidate+": not an executable file")
			continue
		}
		version, err := shotBrowserVersion(path)
		if err != nil {
			notes = append(notes, fmt.Sprintf("%s: %v", path, err))
			continue
		}
		if strings.Contains(strings.ToLower(version), "brave") {
			notes = append(notes, path+" reports Brave, which hangs headless")
			continue
		}
		if !strings.Contains(strings.ToLower(version), "chrom") {
			notes = append(notes, fmt.Sprintf("%s is not Chromium/Chrome: %s", path, version))
			continue
		}
		for _, note := range notes {
			t.Logf("screenshot browser candidate: %s", note)
		}
		return &shotBrowser{bin: path, version: version}, nil
	}
	if len(notes) == 0 {
		notes = append(notes, "checked KONSOLAI_CHROME and chromium, chromium-browser, google-chrome, google-chrome-stable, chrome; none was found")
	}
	return nil, errors.New(strings.Join(notes, "; "))
}

// shotBrowserVersion runs --version and returns its first line.
func shotBrowserVersion(bin string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), scaledTestTimeout(10*time.Second))
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "--version")
	cmd.WaitDelay = 5 * time.Second
	raw, err := cmd.CombinedOutput()
	text := strings.TrimSpace(string(raw))
	if err != nil {
		return "", fmt.Errorf("--version: %v (%s)", err, tailText(text, 200))
	}
	if text == "" {
		return "", errors.New("--version printed nothing")
	}
	if i := strings.IndexByte(text, '\n'); i >= 0 {
		text = strings.TrimSpace(text[:i])
	}
	return text, nil
}

// probeHeadless picks a headless mode: --headless=new for Chromium 110+ and a
// --headless fallback, verified by rendering about:blank to a PNG.
func probeHeadless(t *testing.T, browser *shotBrowser) (string, error) {
	t.Helper()
	modes := []string{"--headless=new", "--headless"}
	if major := chromeMajorVersion(browser.version); major > 0 && major < 110 {
		modes = []string{"--headless", "--headless=new"}
	}
	var failures []string
	for _, mode := range modes {
		trial := *browser
		trial.mode = mode
		dir, err := os.MkdirTemp("", "konsolai-shot-probe-")
		if err != nil {
			return "", err
		}
		out := filepath.Join(dir, "probe.png")
		runErr := func() error {
			if _, err := runShotChrome(t, &trial, scaledTestTimeout(20*time.Second), 1000, "--screenshot="+out, "about:blank"); err != nil {
				return err
			}
			_, _, _, err := shotImageInfo(out)
			return err
		}()
		os.RemoveAll(dir)
		if runErr == nil {
			t.Logf("headless probe: %s renders a PNG", mode)
			return mode, nil
		}
		t.Logf("headless probe: %s failed: %v", mode, runErr)
		failures = append(failures, fmt.Sprintf("%s: %v", mode, runErr))
	}
	return "", errors.New(strings.Join(failures, "; "))
}

// chromeMajorVersion parses the first dotted number of a --version string.
func chromeMajorVersion(version string) int {
	for _, field := range strings.Fields(version) {
		if i := strings.IndexByte(field, '.'); i > 0 {
			if n, err := strconv.Atoi(field[:i]); err == nil {
				return n
			}
		}
	}
	return 0
}

// shotChromeArgs is the prescribed headless screenshot command line.
func shotChromeArgs(browser *shotBrowser, profileDir string, virtualTimeMS int) []string {
	return []string{
		browser.mode,
		"--disable-gpu",
		"--no-sandbox",
		"--disable-dev-shm-usage",
		"--hide-scrollbars",
		"--no-first-run",
		"--no-default-browser-check",
		"--user-data-dir=" + profileDir,
		fmt.Sprintf("--window-size=%d,%d", shotFrameWidth, shotFrameHeight),
		fmt.Sprintf("--virtual-time-budget=%d", virtualTimeMS),
	}
}

// runShotChrome runs one Chrome invocation with a fresh throwaway profile and
// returns its stdout. extra holds the action flags and the URL.
func runShotChrome(t *testing.T, browser *shotBrowser, timeout time.Duration, virtualTimeMS int, extra ...string) (string, error) {
	t.Helper()
	profileDir, err := os.MkdirTemp("", "konsolai-shot-profile-")
	if err != nil {
		return "", fmt.Errorf("create browser profile directory: %w", err)
	}
	defer os.RemoveAll(profileDir)
	args := append(shotChromeArgs(browser, profileDir, virtualTimeMS), extra...)
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, browser.bin, args...)
	cmd.WaitDelay = scaledTestTimeout(10 * time.Second)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return stdout.String(), fmt.Errorf("%v (stderr: %s)", err, tailText(stderr.String(), 500))
	}
	return stdout.String(), nil
}

// captureShot writes one PNG and validates that it really is one.
func captureShot(t *testing.T, browser *shotBrowser, pageURL, out string) error {
	t.Helper()
	_ = os.Remove(out)
	if _, err := runShotChrome(t, browser, shotBrowserTimeout, shotVirtualTimeMS, "--screenshot="+out, pageURL); err != nil {
		return err
	}
	w, h, size, err := shotImageInfo(out)
	if err != nil {
		return err
	}
	t.Logf("frame image: %s (%d bytes, %dx%d)", out, size, w, h)
	if w != shotFrameWidth || h != shotFrameHeight {
		t.Logf("note: %s is %dx%d, expected %dx%d; the window-size flag may have been ignored", out, w, h, shotFrameWidth, shotFrameHeight)
	}
	return nil
}

// dumpShotDOM loads the page again and returns the rendered DOM, so a frame can
// be checked for its content and not just for a written PNG.
func dumpShotDOM(t *testing.T, browser *shotBrowser, pageURL string) (string, error) {
	t.Helper()
	dom, err := runShotChrome(t, browser, shotBrowserTimeout, shotVirtualTimeMS, "--dump-dom", pageURL)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(dom) == "" {
		return "", errors.New("the browser printed an empty DOM")
	}
	return dom, nil
}

// domHasShotContent reports whether the rendered DOM contains want.
func domHasShotContent(t *testing.T, browser *shotBrowser, pageURL, want string) (bool, error) {
	t.Helper()
	dom, err := dumpShotDOM(t, browser, pageURL)
	if err != nil {
		return false, err
	}
	return strings.Contains(dom, want), nil
}

// shotImageInfo validates the PNG signature and returns its dimensions.
func shotImageInfo(path string) (width, height int, size int64, err error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return 0, 0, 0, fmt.Errorf("the browser wrote no screenshot: %w", err)
	}
	if len(raw) == 0 {
		return 0, 0, 0, errors.New("the browser wrote an empty screenshot")
	}
	const pngMagic = "\x89PNG\r\n\x1a\n"
	if !bytes.HasPrefix(raw, []byte(pngMagic)) {
		return 0, 0, 0, fmt.Errorf("the browser output is not a PNG (first bytes % x)", raw[:min(len(raw), 8)])
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return 0, 0, 0, fmt.Errorf("decode screenshot: %w", err)
	}
	return cfg.Width, cfg.Height, int64(len(raw)), nil
}

// tailText returns the trimmed tail of long browser output for a log line.
func tailText(s string, max int) string {
	s = strings.TrimSpace(s)
	if len(s) <= max {
		return s
	}
	return "..." + s[len(s)-max:]
}

// shotServer is one real web server over httptest: the production handler
// chain over the committed embedded dist, StartTurn = app.WebStarter over the
// scripted provider and the in-memory session service.
type shotServer struct {
	t          *testing.T
	base       string
	browser    *http.Client
	projectDir string
	srv        *web.Server
	sessions   *session.Memory
}

// startShotServer wires the real server and walks the real token exchange. The
// project directory is a throwaway temp dir and the process cwd moves into it,
// so the run behaves like `konsolai web` in its project.
func startShotServer(t *testing.T, approval, decision string, replies ...llm.Message) *shotServer {
	t.Helper()
	projectDir := t.TempDir()
	t.Chdir(projectDir)
	client, _, endpoint := testsupport.NewProvider(t, decision, replies...)
	profile := shotProfile(endpoint)
	svc := session.NewMemory(session.MemoryOptions{})
	startTurn := app.WebStarter(app.WebStarterOptions{
		Profile: profile, Client: client, Mem: memory.NewGuardService(svc, nil),
		Runtime: corestate.New(corestate.Options{}), Version: "test", CWD: projectDir,
	})
	srv, err := web.New(web.Options{
		Sessions: svc, CWD: projectDir, Profile: profile.Name, Version: "test", History: "saved",
		Approval: approval, Models: []web.Model{{Name: "main", Model: "test"}}, StartTurn: startTurn,
	})
	if err != nil {
		t.Fatalf("web.New: %v", err)
	}
	h := httptest.NewServer(srv.Handler())
	t.Cleanup(h.Close)
	t.Cleanup(srv.Shutdown) // cancel a stuck turn before the listener closes
	return &shotServer{t: t, base: h.URL, browser: shotTokenExchange(t, srv, h.URL), projectDir: projectDir, srv: srv, sessions: svc}
}

// shotProfile is the built-in profile pointed at the scripted provider: local
// main model, no database, quiet terminal output, ask approval.
func shotProfile(endpoint string) config.Profile {
	prof := config.Builtin()
	prof.Name = shotProfileName
	prof.SetMain(endpoint, "test", false)
	prof.Database.URL = ""
	prof.RAG.Enabled = false
	prof.Agent.Approve = "ask"
	prof.Agent.MaxSteps.Act = 8
	prof.UI.Stats = false
	prof.UI.Trace = false
	prof.UI.Badge = false
	prof.UI.AnswerPanel = false
	prof.UI.DisplayLines = 1
	return prof
}

// shotTokenExchange walks the real exchange: GET /?token=... sets the cookie
// and redirects, and every later request carries it.
func shotTokenExchange(t *testing.T, srv *web.Server, rawURL string) *http.Client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatalf("cookie jar: %v", err)
	}
	browser := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	resp, err := browser.Get(rawURL + "/?token=" + url.QueryEscape(srv.Token()))
	if err != nil {
		t.Fatalf("token exchange: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("token exchange: status %d", resp.StatusCode)
	}
	cookies := resp.Cookies()
	if len(cookies) != 1 || cookies[0].Name != "konsolai_web" {
		t.Fatalf("token exchange: cookie %+v", cookies)
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		t.Fatalf("token exchange: %v", err)
	}
	jar.SetCookies(u, cookies)
	return browser
}

// pageURL is the URL a browser opens: the token exchange entry point, which
// redirects to the app with the cookie set.
func (s *shotServer) pageURL() string {
	return s.base + "/?token=" + url.QueryEscape(s.srv.Token())
}

// postTurn POSTs one turn and returns its turn and session ids.
func (s *shotServer) postTurn(text, intent string) (string, string) {
	s.t.Helper()
	body, err := json.Marshal(map[string]string{"text": text, "intent": intent})
	if err != nil {
		s.t.Fatalf("encode turn: %v", err)
	}
	req, err := http.NewRequest(http.MethodPost, s.base+"/api/turns", bytes.NewReader(body))
	if err != nil {
		s.t.Fatalf("build turn request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.browser.Do(req)
	if err != nil {
		s.t.Fatalf("POST /api/turns: %v", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusCreated {
		s.t.Fatalf("POST /api/turns: status %d body %s", resp.StatusCode, raw)
	}
	var out struct {
		TurnID    string `json:"turn_id"`
		SessionID string `json:"session_id"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		s.t.Fatalf("POST /api/turns: decode %s: %v", raw, err)
	}
	if out.TurnID == "" || out.SessionID == "" {
		s.t.Fatalf("POST /api/turns: ids missing in %s", raw)
	}
	return out.TurnID, out.SessionID
}

// postAnswer POSTs one raw answer body and returns the status and response.
func (s *shotServer) postAnswer(turnID, body string) (int, []byte) {
	s.t.Helper()
	req, err := http.NewRequest(http.MethodPost, s.base+"/api/turns/"+turnID+"/answer", bytes.NewReader([]byte(body)))
	if err != nil {
		s.t.Fatalf("build answer request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.browser.Do(req)
	if err != nil {
		s.t.Fatalf("POST answer: %v", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, raw
}

// answerQuestion POSTs one answer to the active turn and expects 204.
func (s *shotServer) answerQuestion(turnID, questionID, decision string) {
	s.t.Helper()
	body, err := json.Marshal(map[string]string{"question_id": questionID, "decision": decision})
	if err != nil {
		s.t.Fatalf("encode answer: %v", err)
	}
	status, raw := s.postAnswer(turnID, string(body))
	if status != http.StatusNoContent {
		s.t.Fatalf("POST answer: status %d body %s", status, raw)
	}
}

// waitIdle polls until the session has no active turn.
func (s *shotServer) waitIdle(sessionID string) {
	s.t.Helper()
	deadline := time.Now().Add(shotDeadline)
	for time.Now().Before(deadline) {
		resp, err := s.browser.Get(s.base + "/events?session=" + url.QueryEscape(sessionID))
		if err != nil {
			s.t.Fatalf("GET /events?session: %v", err)
		}
		resp.Body.Close()
		if resp.StatusCode == http.StatusNoContent {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	s.t.Fatalf("turn for session %s never became idle", sessionID)
}

// stopTurn cancels the active turn and waits for it to leave the active slot,
// so a deliberately unanswered question cannot outlive the frame.
func (s *shotServer) stopTurn(sessionID string) {
	s.t.Helper()
	s.srv.Shutdown()
	s.waitIdle(sessionID)
}

// getJSON GETs one API path and decodes a 200 JSON body into out.
func (s *shotServer) getJSON(path string, out any) error {
	resp, err := s.browser.Get(s.base + path)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GET %s: status %d body %s", path, resp.StatusCode, tailText(string(raw), 300))
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("GET %s: decode: %v", path, err)
	}
	return nil
}

// shotMessage is the stored-message shape the session view renders.
type shotMessage struct {
	Seq     int    `json:"seq"`
	Role    string `json:"role"`
	Content string `json:"content"`
}

// sessionMessages loads one session's messages over the API.
func (s *shotServer) sessionMessages(sessionID string) []shotMessage {
	s.t.Helper()
	var out struct {
		Messages []shotMessage `json:"messages"`
	}
	if err := s.getJSON("/api/sessions/"+url.PathEscape(sessionID), &out); err != nil {
		s.t.Fatalf("load session %s: %v", sessionID, err)
	}
	return out.Messages
}

// sessionCount counts the sessions the bootstrap list shows.
func (s *shotServer) sessionCount(t *testing.T) int {
	s.t.Helper()
	var out struct {
		Projects []struct {
			Sessions []json.RawMessage `json:"sessions"`
		} `json:"projects"`
	}
	if err := s.getJSON("/api/sessions", &out); err != nil {
		t.Fatalf("list sessions: %v", err)
	}
	n := 0
	for _, project := range out.Projects {
		n += len(project.Sessions)
	}
	return n
}

// sessionTrajectory loads one session's trajectory over the API and returns
// its event count.
func (s *shotServer) sessionTrajectory(t *testing.T, sessionID string) int {
	s.t.Helper()
	var out struct {
		Events []json.RawMessage `json:"events"`
	}
	if err := s.getJSON("/api/sessions/"+url.PathEscape(sessionID)+"/trajectory", &out); err != nil {
		t.Fatalf("load trajectory %s: %v", sessionID, err)
	}
	return len(out.Events)
}

// shotStream reads one live SSE response, bounded by shotDeadline.
type shotStream struct {
	t      *testing.T
	body   io.ReadCloser
	r      *bufio.Reader
	cancel context.CancelFunc
	closed bool
}

// openEvents opens GET /events for the active turn.
func (s *shotServer) openEvents() *shotStream {
	s.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), shotDeadline)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.base+"/events", nil)
	if err != nil {
		cancel()
		s.t.Fatalf("build event request: %v", err)
	}
	resp, err := s.browser.Do(req)
	if err != nil {
		cancel()
		s.t.Fatalf("GET /events: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		cancel()
		s.t.Fatalf("GET /events: status %d", resp.StatusCode)
	}
	stream := &shotStream{t: s.t, body: resp.Body, r: bufio.NewReader(resp.Body), cancel: cancel}
	s.t.Cleanup(stream.close)
	return stream
}

// close releases the stream; safe to call twice.
func (s *shotStream) close() {
	if s == nil || s.closed {
		return
	}
	s.closed = true
	s.cancel()
	_ = s.body.Close()
}

// shotFrame is one decoded SSE frame.
type shotFrame struct {
	ID   string
	Type string
	Data json.RawMessage
}

// next reads one frame. The bool is false only on a clean EOF after the server
// closed the stream.
func (s *shotStream) next() (shotFrame, bool) {
	s.t.Helper()
	var f shotFrame
	for {
		line, err := s.r.ReadString('\n')
		if err != nil {
			if errors.Is(err, io.EOF) {
				return f, false
			}
			if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
				s.t.Fatalf("timed out after %s waiting for an SSE frame", shotDeadline)
			}
			s.t.Fatalf("read event stream: %v", err)
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			if f.Type != "" || len(f.Data) > 0 {
				return f, true
			}
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		field, value, _ := strings.Cut(line, ":")
		value = strings.TrimPrefix(value, " ")
		switch field {
		case "id":
			f.ID = value
		case "event":
			f.Type = value
		case "data":
			if len(f.Data) > 0 {
				f.Data = append(f.Data, '\n')
			}
			f.Data = append(f.Data, value...)
		}
	}
}

// collectUntilQuestion reads frames up to and including the first question.
func (s *shotStream) collectUntilQuestion() ([]shotFrame, shotFrame) {
	s.t.Helper()
	var frames []shotFrame
	for {
		f, ok := s.next()
		if !ok {
			s.t.Fatalf("stream ended before a question; frames %v", shotFrameTypes(frames))
		}
		frames = append(frames, f)
		switch f.Type {
		case "question":
			return frames, f
		case "turn_ended", "stream_closed":
			s.t.Fatalf("turn ended before asking a question; frames %v", shotFrameTypes(frames))
		}
	}
}

// collectUntilClosed reads frames up to and including stream_closed.
func (s *shotStream) collectUntilClosed() []shotFrame {
	s.t.Helper()
	var frames []shotFrame
	for {
		f, ok := s.next()
		if !ok {
			s.t.Fatalf("stream ended without stream_closed; frames %v", shotFrameTypes(frames))
		}
		frames = append(frames, f)
		if f.Type == "stream_closed" {
			return frames
		}
	}
}

// shotQuestion is the typed payload of one question frame.
type shotQuestion struct {
	QuestionID string `json:"question_id"`
	Kind       string `json:"kind"`
	Title      string `json:"title"`
	Detail     string `json:"detail"`
	Choices    []struct {
		Label    string `json:"label"`
		Decision string `json:"decision"`
	} `json:"choices"`
}

// question decodes a question frame payload.
func (f shotFrame) question(t *testing.T) shotQuestion {
	t.Helper()
	var q shotQuestion
	if err := json.Unmarshal(f.Data, &q); err != nil {
		t.Fatalf("decode question frame: %v (data %s)", err, f.Data)
	}
	if q.QuestionID == "" {
		t.Fatalf("question frame without question_id: %s", f.Data)
	}
	return q
}

// choiceDecision reports whether the question offers a decision.
func (q shotQuestion) choiceDecision(decision string) bool {
	for _, c := range q.Choices {
		if c.Decision == decision {
			return true
		}
	}
	return false
}

// shotFrameTypes is the frame type sequence for a failure message.
func shotFrameTypes(frames []shotFrame) []string {
	types := make([]string, len(frames))
	for i, f := range frames {
		types[i] = f.Type
	}
	return types
}
