package look

import (
	"bufio"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/SniksaX/Konsolai/internal/sandbox"
)

//go:embed page.js
var pageScript string

//go:embed signin.js
var signinScript string

//go:embed watch.js
var watchScript string

// world is where these scripts run, and teller how watch.js tells a text. The
// page has neither.
const world, teller = "look", "tellLook"

// The limits. Inside makes them longer when the job says so.
var (
	appTime    = 20 * time.Second
	loadTime   = 12 * time.Second
	settleTime = 3 * time.Second
	// stuckTime is how long a page can leave a simple question without an answer.
	stuckTime = 5 * time.Second
	askTime   = 3 * time.Second
	startTime = 15 * time.Second
)

const (
	quietTime = 400 * time.Millisecond
	// maxEvents is when the look stops to listen to the console of a page.
	maxEvents = 2000
	outputEnd = 8 << 10
	// maxLoads is how often a page can load itself again.
	maxLoads = 6
)

// Inside runs in the box: it starts the app and the browser, looks, and writes
// the Report. The box ends with it, and with it everything it started. The app
// runs as the same user in the same box, so it can end this process or write a
// report of its own: read trusts nothing in it.
func Inside(job string, out io.Writer) int {
	if !inBox() {
		fmt.Fprintln(os.Stderr, "konsolai: this is only for the sandbox")
		return 2
	}
	l := &looker{began: time.Now()}
	if err := json.Unmarshal([]byte(job), &l.job); err != nil {
		return 2
	}
	for _, limit := range []*time.Duration{&appTime, &loadTime, &settleTime, &stuckTime} {
		*limit = times(*limit, l.job.SlowPage)
	}
	for _, limit := range []*time.Duration{&askTime, &startTime} {
		*limit = times(*limit, l.job.Slow)
	}
	time.AfterFunc(time.Duration(l.job.Seconds)*time.Second, func() { l.finish(out, "it took too long") })
	go l.measure(out)
	l.finish(out, l.run())
	return 0
}

// inBox reports that this process runs in the box and that the box has no
// network. The browser starts without a sandbox of its own, so it must never
// start anywhere else.
func inBox() bool {
	self, err := os.Readlink("/proc/self/exe")
	if err != nil || self != sandbox.ProgramsDir+"/"+program {
		return false
	}
	links, err := net.Interfaces()
	return err == nil && !slices.ContainsFunc(links, func(i net.Interface) bool { return i.Flags&net.FlagLoopback == 0 && i.Flags&net.FlagUp != 0 })
}

type looker struct {
	job   Job
	began time.Time

	mu     sync.Mutex
	report Report
	done   bool
	app    tail
	log    tail
	b      *browser
	// pid is the browser, or 0 before it starts.
	pid   int
	views []*view
}

// finish writes the report once and ends the process.
func (l *looker) finish(out io.Writer, failed string) {
	l.mu.Lock()
	if l.done {
		l.mu.Unlock()
		select {}
	}
	l.done = true
	r := l.report
	for _, v := range l.views {
		if v.ready || failed == "" {
			r.Views = append(r.Views, v.result())
		}
	}
	if len(r.Views) == 0 || failed == "" {
		r.Failed = failed
	}
	if r.Failed != "" || slices.ContainsFunc(r.Views, func(v View) bool {
		return slices.ContainsFunc(v.Findings, func(f Finding) bool { return f.Kind == "request" && strings.HasPrefix(f.Note, "status 5") })
	}) {
		if r.Output = l.app.text(); r.Output == "" && len(l.views) == 0 {
			r.Output = l.log.text()
		}
	}
	r.Cost.All = time.Since(l.began).Milliseconds()
	text := json.NewEncoder(out)
	text.SetEscapeHTML(false) // it would make a long text six times as long
	_ = text.Encode(r)
	os.Exit(0)
}

func (l *looker) run() string {
	base, why := l.startApp()
	if why != "" {
		return why
	}
	l.report.Cost.App = time.Since(l.began).Milliseconds()
	began := time.Now()
	if why := l.startBrowser(); why != "" {
		return why
	}
	l.report.Cost.Browser = time.Since(began).Milliseconds()
	began = time.Now()
	var wait sync.WaitGroup
	for _, s := range screensOf(l.job.Width) {
		v := &view{View: View{Name: s.name, Width: s.width}, l: l, base: base, open: map[string]string{}, said: map[string]bool{}, pages: map[string]string{}}
		l.mu.Lock()
		l.views = append(l.views, v)
		l.mu.Unlock()
		wait.Go(func() { v.look(s.width, s.height, s.tall, s.scale, s.phone) })
	}
	wait.Wait()
	l.report.Cost.Pages = time.Since(began).Milliseconds()
	return ""
}

// startApp returns the address of the app.
func (l *looker) startApp() (*url.URL, string) {
	if l.job.Start == "" {
		here, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return nil, "the page could not be served"
		}
		go func() { _ = http.Serve(here, http.FileServer(http.Dir("."))) }()
		return &url.URL{Scheme: "http", Host: here.Addr().String()}, ""
	}
	cmd := exec.Command("bash", "-c", l.job.Start)
	cmd.Stdout, cmd.Stderr = &l.app, &l.app
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if cmd.Start() != nil {
		return nil, "the app does not start"
	}
	ended := make(chan struct{})
	go func() { _ = cmd.Wait(); close(ended) }()
	for limit := time.Now().Add(appTime); time.Now().Before(limit); time.Sleep(50 * time.Millisecond) {
		// Only the app listens in this box, so nobody has to know its port.
		ports := listening()
		if l.job.Port > 0 && slices.Contains(ports, l.job.Port) {
			ports = []int{l.job.Port}
		} else if l.job.Port > 0 && time.Until(limit) > appTime/2 {
			ports = nil
		}
		for _, p := range ports {
			if at := answersPage(p, time.Until(limit)); at != nil {
				return at, ""
			}
		}
		select {
		case <-ended:
			if len(listening()) == 0 {
				return nil, "the app ended by itself"
			}
		default:
		}
	}
	return nil, fmt.Sprintf("the app did not answer within %d seconds", appTime/time.Second)
}

// listening returns the ports that something in this box listens on.
func listening() (ports []int) {
	for _, file := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		text, _ := os.ReadFile(file)
		for _, line := range strings.Split(string(text), "\n") {
			f := strings.Fields(line)
			if len(f) < 4 || f[3] != "0A" {
				continue
			}
			_, port, _ := strings.Cut(f[1], ":")
			if b, err := hex.DecodeString(port); err == nil && len(b) == 2 {
				if p := int(b[0])<<8 | int(b[1]); !slices.Contains(ports, p) {
					ports = append(ports, p)
				}
			}
		}
	}
	return ports
}

// answersPage returns the address when the port serves pages. The first answer of
// a dev server can take long: it builds the page then.
func answersPage(port int, limit time.Duration) *url.URL {
	client := &http.Client{Timeout: limit, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for _, host := range []string{"localhost", "127.0.0.1"} {
		at := &url.URL{Scheme: "http", Host: net.JoinHostPort(host, strconv.Itoa(port))}
		req, _ := http.NewRequest("GET", at.String()+"/", nil)
		req.Header.Set("Accept", "text/html")
		res, err := client.Do(req)
		if err == nil {
			res.Body.Close()
			return at
		}
		if os.IsTimeout(err) {
			return nil
		}
	}
	return nil
}

func (l *looker) startBrowser() string {
	toR, toW, err := os.Pipe()
	if err != nil {
		return "the browser does not start"
	}
	fromR, fromW, err := os.Pipe()
	if err != nil {
		return "the browser does not start"
	}
	profile, err := os.MkdirTemp("", "browser")
	if err != nil {
		return "the browser does not start"
	}
	args := []string{
		"--headless=new", "--remote-debugging-pipe", "--user-data-dir=" + profile, "--ozone-platform=headless",
		"--disable-gpu", "--disable-dev-shm-usage", "--disable-extensions", "--disable-background-networking", "--disable-component-update",
		"--disable-sync", "--disable-breakpad", "--disable-default-apps", "--no-first-run", "--no-default-browser-check", "--no-pings",
		"--hide-scrollbars", "--mute-audio", "--ignore-certificate-errors", "--password-store=basic", "--use-mock-keychain",
		"--disable-features=Translate,MediaRouter,OptimizationHints,AutofillServerCommunication,IsolateSandboxedIframes",
		"--disable-site-isolation-trials", // words sees no frame in another process
		"--js-flags=--max-old-space-size=512", "--renderer-process-limit=2",
		// Its own sandbox needs user namespaces, which the box forbids to every
		// program. See inBox.
		"--no-sandbox",
	}
	cmd := exec.Command(l.job.Browser, append(args, "about:blank")...)
	cmd.Stdout, cmd.Stderr = &l.log, &l.log
	cmd.ExtraFiles = []*os.File{toR, fromW}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return "the browser does not start"
	}
	toR.Close()
	fromW.Close()
	go func() { _ = cmd.Wait() }()
	b := newBrowser(toW, fromR, l.event)
	l.mu.Lock()
	l.b, l.pid = b, cmd.Process.Pid
	l.mu.Unlock()
	if err := b.call("", "Target.setDiscoverTargets", map[string]any{"discover": true}, nil, startTime); err != nil {
		return "the browser does not start"
	}
	_ = b.call("", "Browser.setDownloadBehavior", map[string]any{"behavior": "deny", "eventsEnabled": true}, nil, askTime)
	return ""
}

// event sorts the events of the browser. It must not wait for an answer.
func (l *looker) event(session, method string, params json.RawMessage) {
	type known struct {
		*view
		target, session string
	}
	var views []known
	l.mu.Lock()
	for _, v := range l.views {
		views = append(views, known{v, v.target, v.session})
	}
	l.mu.Unlock()
	if method == "Target.targetCreated" {
		var p struct {
			TargetInfo struct{ TargetID, Type, URL, OpenerID string }
		}
		_ = json.Unmarshal(params, &p)
		if t := p.TargetInfo; t.OpenerID != "" {
			l.b.send("", "Target.closeTarget", map[string]any{"targetId": t.TargetID})
			for _, v := range views {
				if v.target == t.OpenerID {
					v.find("popup", t.URL, "")
				}
			}
		}
		return
	}
	for _, v := range views {
		if session != "" && v.session == session {
			v.event(method, params)
		}
	}
}

// view is one page. Events and the look itself share it.
type view struct {
	View
	l               *looker
	base            *url.URL
	target, session string

	mu     sync.Mutex
	ready  bool
	frame  string
	loads  int // how often the page came again
	loaded bool
	// pages has the answer of the app for the page of a frame when it was an error.
	pages map[string]string
	// open are the requests that are not finished, by id.
	open   map[string]string
	busy   time.Time
	said   map[string]bool
	events int
	// signing is true while the sign-in goes on, refused is what answered with an error then,
	// and signed says that it was sent.
	signing, signed bool
	refused         string
	// over says that the look has what it needs: later events do not count.
	over bool
}

func (v *view) result() View {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.View
}

func (v *view) find(kind, said, note string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.add(kind, said, note)
}

func (v *view) add(kind, said, note string) {
	if r := []rune(said); len(r) > 2*maxSaid {
		said = string(r[:2*maxSaid])
	}
	key := kind + "\x00" + said
	if v.said[key] {
		return
	}
	n := 0
	for _, f := range v.Findings {
		if f.Kind == kind {
			n++
		}
	}
	if n >= maxFindings {
		v.More++
		return
	}
	v.said[key] = true
	v.Findings = append(v.Findings, Finding{Kind: kind, Said: said, Note: note})
}

// short is an address without the part that is the same for the whole app.
func (v *view) short(address string) string {
	u, err := url.Parse(address)
	if err != nil {
		return address
	}
	if u.Host == v.base.Host {
		return u.RequestURI()
	}
	return address
}

// outside reports whether an address is on another computer.
func outside(address string) (string, bool) {
	u, err := url.Parse(address)
	if err != nil || !slices.Contains([]string{"http", "https", "ws", "wss"}, u.Scheme) {
		return "", false
	}
	host := u.Hostname()
	if ip := net.ParseIP(host); host == "localhost" || strings.HasSuffix(host, ".localhost") || ip != nil && ip.IsLoopback() {
		return "", false
	}
	return host, true
}

func (v *view) event(method string, params json.RawMessage) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if method == "Runtime.bindingCalled" {
		var p struct{ Name, Payload string }
		_ = json.Unmarshal(params, &p)
		if p.Name == teller {
			v.keep(p.Payload)
		}
		return
	}
	if v.over && method != "Page.javascriptDialogOpening" {
		return
	}
	switch method {
	case "Runtime.consoleAPICalled", "Runtime.exceptionThrown", "Log.entryAdded", "Page.javascriptDialogOpening":
		if v.events++; v.events == maxEvents {
			for _, off := range []string{"Runtime.disable", "Log.disable"} {
				v.l.b.send(v.session, off, nil)
			}
		}
	}
	switch method {
	case "Page.frameNavigated":
		var p struct {
			Frame struct{ ID, ParentID, URL string }
		}
		_ = json.Unmarshal(params, &p)
		if p.Frame.ParentID != "" {
			return
		}
		v.frame = p.Frame.ID
		if p.Frame.URL == "about:blank" {
			return
		}
		if v.loads++; v.loads == maxLoads {
			// Without its scripts it stays, and can be looked at.
			v.l.b.send(v.session, "Emulation.setScriptExecutionDisabled", map[string]any{"value": true})
		}
		// What the page before it said does not count any more.
		v.Findings = slices.DeleteFunc(v.Findings, func(f Finding) bool {
			return f.Kind != "left" && f.Kind != "step" && f.Kind != "signin" && f.Kind != "popup" && f.Kind != "dialog"
		})
		v.said, v.More, v.loaded, v.open = map[string]bool{}, 0, false, map[string]string{}
		if status := v.pages[p.Frame.ID]; status == "status 404" || status == "status 410" {
			v.add("missing", v.short(p.Frame.URL), status)
		} else if status != "" {
			v.add("request", "GET "+v.short(p.Frame.URL), status)
		}
	case "Page.loadEventFired":
		v.loaded, v.busy = true, time.Now()
	case "Page.javascriptDialogOpening":
		var p struct{ Message, Type string }
		_ = json.Unmarshal(params, &p)
		v.l.b.send(v.session, "Page.handleJavaScriptDialog", map[string]any{"accept": p.Type == "beforeunload"})
		v.add("dialog", p.Message, "")
	case "Page.frameRequestedNavigation":
		var p struct{ FrameID, URL string }
		_ = json.Unmarshal(params, &p)
		if u, err := url.Parse(p.URL); p.FrameID == v.frame && err == nil && u.Host != v.base.Host {
			v.add("left", p.URL, "")
		}
	case "Browser.downloadWillBegin", "Page.downloadWillBegin":
		var p struct{ URL string }
		_ = json.Unmarshal(params, &p)
		v.add("download", v.short(p.URL), "")
	case "Inspector.targetCrashed":
		v.add("crash", "", "")
	case "Runtime.exceptionThrown":
		var p struct {
			ExceptionDetails struct {
				Text, URL                string
				LineNumber, ColumnNumber int
				Exception                struct{ Description string }
			}
		}
		_ = json.Unmarshal(params, &p)
		d := p.ExceptionDetails
		text, _, _ := strings.Cut(d.Exception.Description, "\n    at ")
		if text == "" {
			text = d.Text
		}
		if d.URL != "" {
			text += fmt.Sprintf(" at %s:%d", v.short(d.URL), d.LineNumber+1)
		}
		v.add("error", text, "")
	case "Runtime.consoleAPICalled":
		var p struct {
			Type string
			Args []struct {
				Value       any
				Description string
			}
		}
		_ = json.Unmarshal(params, &p)
		if p.Type != "error" && p.Type != "assert" {
			return
		}
		var words []string
		for _, a := range p.Args {
			if a.Value != nil {
				words = append(words, fmt.Sprint(a.Value))
			} else if a.Description != "" {
				words = append(words, a.Description)
			}
		}
		v.add("console", strings.Join(words, " "), "")
	case "Log.entryAdded":
		var p struct {
			Entry struct{ Source, Level, Text, URL string }
		}
		_ = json.Unmarshal(params, &p)
		if e := p.Entry; e.Level == "error" && e.Source != "network" {
			v.add("console", e.Text, "")
		}
	case "Network.requestWillBeSent":
		var p struct {
			RequestID string
			Request   struct{ URL, Method string }
		}
		_ = json.Unmarshal(params, &p)
		if !strings.HasPrefix(p.Request.URL, "data:") && v.short(p.Request.URL) != "/favicon.ico" { // the browser asks for it, not the page
			v.open[p.RequestID], v.busy = p.Request.Method+" "+v.short(p.Request.URL), time.Now()
		}
		if host, ok := outside(p.Request.URL); ok && !slices.Contains(v.Outside, host) && len(v.Outside) < maxFindings {
			v.Outside = append(v.Outside, host)
			delete(v.open, p.RequestID)
		}
	case "Network.responseReceived":
		var p struct {
			RequestID, LoaderID, FrameID string
			Response                     struct {
				URL    string
				Status int
			}
			Type string
		}
		_ = json.Unmarshal(params, &p)
		if p.Type == "Document" && p.RequestID == p.LoaderID {
			// The page itself. It comes before the page is there.
			if delete(v.pages, p.FrameID); p.Response.Status >= 400 {
				v.pages[p.FrameID] = fmt.Sprintf("status %d", p.Response.Status)
			}
		}
		if what := v.open[p.RequestID]; what != "" && p.Response.Status >= 400 {
			v.add("request", what, fmt.Sprintf("status %d", p.Response.Status))
			if v.signing {
				v.refused = fmt.Sprintf("%s, status %d", what, p.Response.Status)
			}
		}
		if p.Type == "EventSource" {
			delete(v.open, p.RequestID) // it stays open on purpose
		}
	case "Network.loadingFinished":
		var p struct{ RequestID string }
		_ = json.Unmarshal(params, &p)
		delete(v.open, p.RequestID)
		v.busy = time.Now()
	case "Network.loadingFailed":
		var p struct {
			RequestID, ErrorText string
			Canceled             bool
		}
		_ = json.Unmarshal(params, &p)
		if what := v.open[p.RequestID]; what != "" && !p.Canceled {
			v.add("request", what, strings.TrimPrefix(p.ErrorText, "net::"))
		}
		delete(v.open, p.RequestID)
		v.busy = time.Now()
	}
}

// keep adds a text that the page had. Nothing, or too much, says that nobody can
// follow the page.
func (v *view) keep(text string) {
	if text == "" || len(v.Before)+len(text) > maxWords {
		v.Unread = true
		v.l.b.send(v.session, "Runtime.removeBinding", map[string]any{"name": teller})
		return
	}
	v.Before += text + "\n"
}

func (v *view) call(method string, params, into any, limit time.Duration) error {
	return v.l.b.call(v.session, method, params, into, limit)
}

func (v *view) look(width, height, tall, scale int, phone bool) {
	began := time.Now()
	defer func() {
		v.mu.Lock()
		v.Millis, v.ready = time.Since(began).Milliseconds(), true
		v.mu.Unlock()
	}()
	b := v.l.b
	var made struct{ BrowserContextID, TargetID, SessionID string }
	fail := func(err error) bool {
		if err != nil {
			v.mu.Lock()
			v.Stuck = true
			v.mu.Unlock()
		}
		return err != nil
	}
	// A context of its own shares nothing with the other view.
	if fail(b.call("", "Target.createBrowserContext", nil, &made, askTime)) ||
		fail(b.call("", "Target.createTarget", map[string]any{"url": "about:blank", "browserContextId": made.BrowserContextID, "width": width, "height": height}, &made, askTime)) ||
		fail(b.call("", "Target.attachToTarget", map[string]any{"targetId": made.TargetID, "flatten": true}, &made, askTime)) {
		return
	}
	v.l.mu.Lock()
	v.target, v.session = made.TargetID, made.SessionID
	v.l.mu.Unlock()
	for _, on := range []string{"Page.enable", "Runtime.enable", "Log.enable", "Network.enable"} {
		if fail(v.call(on, nil, nil, askTime)) {
			return
		}
	}
	watch := fmt.Sprintf("%s(%s, %d)", strings.TrimSpace(watchScript), teller, maxWords)
	if fail(v.call("Runtime.addBinding", map[string]any{"name": teller, "executionContextName": world}, nil, askTime)) ||
		fail(v.call("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": watch, "worldName": world}, nil, askTime)) {
		return
	}
	_ = v.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": width, "height": height, "deviceScaleFactor": scale, "mobile": phone}, nil, askTime)
	_ = v.call("Emulation.setTouchEmulationEnabled", map[string]any{"enabled": phone}, nil, askTime)
	_ = v.call("Emulation.setEmulatedMedia", map[string]any{"features": []any{map[string]any{"name": "prefers-reduced-motion", "value": "reduce"}}}, nil, askTime)
	if v.l.job.Login != nil {
		v.signIn(*v.l.job.Login)
	}
	v.goTo(v.l.job.Path)
	v.act(v.l.job.Steps)
	if v.l.job.Measure != "" {
		measured := v.measureWith(v.l.job.Measure)
		v.mu.Lock()
		v.Measured = measured
		v.mu.Unlock()
	}

	var page struct{ Result struct{ Value pageFacts } }
	facts := fmt.Sprintf("%s(%d, %d, %d)", strings.TrimSpace(pageScript), maxFindings, maxParts, tall)
	err := v.ask(&page, facts)
	if err != nil && err != errSlow && err != errGone {
		v.settle() // the page came again meanwhile
		err = v.ask(&page, facts)
	}
	v.mu.Lock()
	if err != nil {
		v.Stuck = true
	} else {
		v.facts(page.Result.Value, phone)
	}
	loads := v.loads
	v.mu.Unlock()
	if err != nil {
		return
	}
	// The text and the picture are of one moment. When the text is another one
	// after the picture, the page did move.
	held := v.hold()
	before, readBefore := v.words()
	full := min(max(page.Result.Value.Height, height), tall)
	var shot struct{ Data []byte }
	_ = v.call("Page.captureScreenshot", map[string]any{"format": "jpeg", "quality": 80, "captureBeyondViewport": true,
		"clip": map[string]any{"x": 0, "y": 0, "width": width, "height": full, "scale": 1}}, &shot, 2*askTime)
	after, readAfter := v.words()
	v.mu.Lock()
	v.Picture, v.Words = shot.Data, before
	v.Unread = v.Unread || !readBefore || !readAfter
	v.Moved = !held || after != before || v.loads != loads
	if after != before {
		v.Words += "\n" + after
	}
	v.mu.Unlock()
	v.goOn()
}

// goTo opens a page of the app and waits for it.
func (v *view) goTo(path string) {
	at := *v.base
	if u, err := v.base.Parse("/" + strings.TrimLeft(path, "/")); err == nil && u.Host == v.base.Host {
		at = *u
	}
	v.l.b.send(v.session, "Page.navigate", map[string]any{"url": at.String()})
	v.settle()
}

// signIn sends the form of the app with the test account. What the app then keeps in this
// browser stays for the page that is looked at.
func (v *view) signIn(with Login) {
	v.goTo(with.Path)
	v.mu.Lock()
	v.signing = true
	v.mu.Unlock()
	user, _ := json.Marshal(with.User)
	password, _ := json.Marshal(with.Password)
	var missing struct{ Result struct{ Value string } }
	err := v.ask(&missing, fmt.Sprintf("%s(%s, %s)", strings.TrimSpace(signinScript), user, password))
	if err != nil {
		missing.Result.Value = "the page did not answer"
	}
	if missing.Result.Value != "" {
		v.find("signin", "", missing.Result.Value)
		return
	}
	time.Sleep(300 * time.Millisecond) // the script sends it after a moment
	v.mu.Lock()
	v.busy = time.Now()
	v.mu.Unlock()
	v.settle()
	v.mu.Lock()
	v.signed, v.signing, v.loads = true, false, 0
	v.mu.Unlock()
}

// hold stops the scripts and the animations of the page, and reports whether
// that worked. No script gets a turn then, except one that waits for a request
// and goes on: the debugger stops that at its next step. After hold nothing may
// be evaluated in the page: it would wait too.
func (v *view) hold() bool {
	for _, step := range []struct {
		method string
		params any
	}{
		{"Debugger.enable", nil}, // it refuses while the scripts are off
		{"Animation.enable", nil},
		{"Emulation.setScriptExecutionDisabled", map[string]any{"value": true}},
		{"Animation.setPlaybackRate", map[string]any{"playbackRate": 0}},
		{"Debugger.pause", nil},
	} {
		if v.call(step.method, step.params, nil, askTime) != nil {
			return false
		}
	}
	return true
}

// goOn ends hold. A page that loaded itself again and again stays without
// scripts.
func (v *view) goOn() {
	v.mu.Lock()
	off := v.loads >= maxLoads
	v.mu.Unlock()
	v.l.b.send(v.session, "Emulation.setScriptExecutionDisabled", map[string]any{"value": off})
	v.l.b.send(v.session, "Animation.setPlaybackRate", map[string]any{"playbackRate": 1})
	v.l.b.send(v.session, "Debugger.disable", nil)
}

// words is all text that the page draws, also in frames, in closed parts of
// other elements, in fields and from the style, and then the text that is in the
// page and not drawn now. ok is false when that is not all of it.
func (v *view) words() (text string, ok bool) {
	var snap struct {
		Strings   []string
		Documents []struct {
			Title int
			Nodes struct {
				InputValue, TextValue            struct{ Value []int }
				ParentIndex, NodeName, NodeValue []int
				Attributes                       [][]int // names and values in turn
				ContentDocumentIndex             struct{ Index []int }
			}
			// Text is what is drawn, after the style changed it.
			Layout struct{ Text []int }
		}
	}
	if err := v.call("DOMSnapshot.captureSnapshot", map[string]any{"computedStyles": []string{}}, &snap, askTime); err != nil {
		return "", false
	}
	var b strings.Builder
	missing := false
	at := func(i int) string {
		if i >= 0 && i < len(snap.Strings) {
			return snap.Strings[i]
		}
		return ""
	}
	add := func(i int) { b.WriteString(at(i) + "\n") }
	for _, d := range snap.Documents {
		add(d.Title)
		for _, i := range d.Layout.Text {
			add(i)
		}
		n := d.Nodes
		for _, i := range append(n.InputValue.Value, n.TextValue.Value...) {
			add(i)
		}
		// The document of a frame in another process is not there.
		for i, name := range n.NodeName {
			if slices.Contains([]string{"IFRAME", "FRAME", "FENCEDFRAME"}, at(name)) && !slices.Contains(n.ContentDocumentIndex.Index, i) {
				missing = true
			}
		}
		// The text of every element, shown or not. The snapshot also leaves out of
		// Layout what a select box shows.
		for i, parent := range n.ParentIndex {
			if parent < 0 || parent >= len(n.NodeName) || i >= len(n.NodeName) || i >= len(n.NodeValue) || at(n.NodeName[i]) != "#text" {
				continue
			}
			if name := strings.ToUpper(at(n.NodeName[parent])); name != "SCRIPT" && name != "STYLE" {
				add(n.NodeValue[i])
			}
		}
		for _, pairs := range n.Attributes {
			for i := 0; i+1 < len(pairs); i += 2 {
				if name := at(pairs[i]); strings.HasPrefix(name, "data-") || slices.Contains([]string{"placeholder", "value", "label", "alt", "title", "aria-label"}, name) {
					add(pairs[i+1])
				}
			}
		}
	}
	if text = b.String(); len(text) > maxWords {
		return "", false
	}
	return text, !missing
}

// settle waits until the page is loaded and quiet, or for the time limits.
func (v *view) settle() {
	limit := time.Now().Add(loadTime)
	var loaded time.Time
	asked, answered := time.Now(), v.ping()
	for {
		time.Sleep(50 * time.Millisecond)
		now := time.Now()
		select {
		case <-answered:
			asked, answered = now, v.ping()
		default:
		}
		v.mu.Lock()
		isLoaded, quiet := v.loaded, len(v.open) == 0 && now.Sub(v.busy) > quietTime
		v.mu.Unlock()
		if !isLoaded {
			loaded = time.Time{}
		} else if loaded.IsZero() {
			loaded = now
		}
		switch {
		case now.Sub(asked) > stuckTime:
			return
		case isLoaded && quiet:
			return
		case isLoaded && now.Sub(loaded) > settleTime:
			v.mu.Lock()
			for _, what := range v.open {
				v.add("waiting", what, "")
			}
			v.mu.Unlock()
			return
		case now.After(limit):
			v.mu.Lock()
			v.Loading = true
			for _, what := range v.open {
				v.add("waiting", what, "")
			}
			v.mu.Unlock()
			return
		}
	}
}

// ping asks the page for nothing. A page in an endless loop does not answer.
func (v *view) ping() chan answer {
	_, c := v.l.b.send(v.session, "Runtime.evaluate", map[string]any{"expression": "0"})
	return c
}

// ask runs a script of Konsolai in a world of its own in the page.
func (v *view) ask(into any, expression string) error {
	v.mu.Lock()
	frame := v.frame
	v.mu.Unlock()
	var made struct{ ExecutionContextID int }
	if err := v.call("Page.createIsolatedWorld", map[string]any{"frameId": frame, "worldName": world}, &made, askTime); err != nil {
		return err
	}
	var raw json.RawMessage
	if err := v.call("Runtime.evaluate", map[string]any{"expression": expression,
		"contextId": made.ExecutionContextID, "returnByValue": true, "timeout": askTime.Milliseconds()}, &raw, askTime+time.Second); err != nil {
		return err
	}
	return json.Unmarshal(raw, into)
}

type pageFacts struct {
	Width, Full, Height          int
	Title, URL                   string
	Viewport, Login, Empty, Many bool
	Parts                        []Part
	Wide, Away, Cut, Broken      []struct {
		Name, Text, Way, URL string
		Left, Right          int
	}
}

func (v *view) facts(p pageFacts, phone bool) {
	v.Title, v.URL, v.Login = p.Title, v.short(p.URL), p.Login
	v.Parts = p.Parts
	if v.signed && p.Login {
		v.add("signin", v.refused, "the page still asks for a password")
	}
	if p.Empty {
		v.add("empty", "", "")
	}
	if phone && !p.Viewport {
		v.add("viewport", "", "a phone shows the page small, as on a desktop: <meta name=viewport> is missing")
	}
	for _, e := range p.Broken {
		v.add("broken", v.short(e.URL), "")
	}
	for _, e := range p.Away {
		v.add("away", e.Name+" "+e.Text, fmt.Sprintf("it lies from %d to %d, the screen is %d wide", e.Left, e.Right, p.Width))
	}
	for _, e := range p.Wide {
		v.add("wide", e.Name+" "+e.Text, fmt.Sprintf("it lies from %d to %d, the screen is %d wide", e.Left, e.Right, p.Width))
	}
	for _, e := range p.Cut {
		v.add("cut", e.Name+" "+e.Text, map[string]string{"sideways": "at the side", "below": "at the bottom"}[e.Way])
	}
	if v.loads >= maxLoads {
		v.add("reload", "", "")
	}
	v.over = true
}

// measure follows the memory of everything in the box, and ends the look when it
// is too much.
func (l *looker) measure(out io.Writer) {
	self := strconv.Itoa(os.Getpid())
	for ; ; time.Sleep(200 * time.Millisecond) {
		var app, web int64
		threads := 0
		// The program is often a script that starts the real browser.
		browser := ""
		l.mu.Lock()
		if l.pid > 0 {
			browser, _ = os.Readlink(fmt.Sprintf("/proc/%d/exe", l.pid))
		}
		l.mu.Unlock()
		dirs, _ := filepath.Glob("/proc/[0-9]*")
		for _, dir := range dirs {
			if filepath.Base(dir) == self {
				continue
			}
			exe, _ := os.Readlink(dir + "/exe")
			n := number(dir+"/smaps_rollup", "Pss:") << 10
			threads += int(number(dir+"/status", "Threads:"))
			if browser != "" && filepath.Dir(exe) == filepath.Dir(browser) {
				web += n
			} else {
				app += n
			}
		}
		l.mu.Lock()
		c := &l.report.Cost
		c.AppMemory, c.BrowserMemory = max(c.AppMemory, app), max(c.BrowserMemory, web)
		c.Memory, c.Threads = max(c.Memory, app+web), max(c.Threads, threads)
		l.mu.Unlock()
		if l.job.Memory > 0 && app+web > l.job.Memory {
			who := "the app"
			if web > app {
				who = "the page"
			}
			l.finish(out, who+" took too much memory")
		}
	}
}

func number(file, name string) int64 {
	f, err := os.Open(file)
	if err != nil {
		return 0
	}
	defer f.Close()
	for in := bufio.NewScanner(f); in.Scan(); {
		if rest, ok := strings.CutPrefix(in.Text(), name); ok {
			n, _ := strconv.ParseInt(strings.Fields(rest)[0], 10, 64)
			return n
		}
	}
	return 0
}

// tail keeps the end of an output.
type tail struct {
	mu sync.Mutex
	b  []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.b = append(t.b, p[max(0, len(p)-outputEnd):]...)
	t.b = t.b[max(0, len(t.b)-outputEnd):]
	return len(p), nil
}

func (t *tail) text() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return noise.ReplaceAllString(string(t.b), "")
}

// noise are colors of a terminal, and the lines that say where in the code of a
// library an error was.
var noise = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]|(?m:^\s+at .*\n?)`)
