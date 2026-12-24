package repl

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/SniksaX/Konsolai/internal/banner"
	"github.com/SniksaX/Konsolai/internal/commands"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/turn"
	"github.com/SniksaX/Konsolai/internal/ui"
	"github.com/SniksaX/Konsolai/internal/ui/theme"
	"github.com/SniksaX/Konsolai/internal/welcome"
	"golang.org/x/term"
)

const fallbackPlaceholder = "ask anything"

func builtinGatherLimit() time.Duration { return config.Builtin().ProbeDeadline() }
func builtinReadyLimit() time.Duration  { return config.Builtin().StartupCap() }
func builtinFreshFor() time.Duration    { return config.Builtin().WelcomeCacheFor() }

// gatherData is welcome.Gather. Tests replace it to prove a stale refresh
// does not block the redraw.
var gatherData = welcome.Gather

type welcomeSnap struct {
	info     banner.Info
	data     welcome.Data
	layout   string
	wordmark bool
	at       time.Time
	in       welcome.Input
	limits   welcome.Limits
}

type welcomeState struct {
	mu            sync.Mutex
	paintMu       sync.Mutex
	snap          welcomeSnap
	onPlaceholder func(string)
	onRepaint     func()
	gatherLimit   time.Duration
	freshFor      time.Duration
	rows          int
	w             io.Writer
	frozen        bool

	// The fields below are for the look only.

	// painted is the text of the last paint, to leave the screen alone when an
	// answer changes nothing on it.
	painted []byte
	// redrawBox runs a func that draws the text above the input box, between
	// two redraws of the reader, and draws the box again below it. nil when the
	// reader cannot do that: then onRepaint has to do.
	redrawBox func(func())
	// onRows gets the new number of rows when a repaint changed it.
	onRows func(int)
	// onShown is told after each paint what the user has seen.
	onShown func(welcome.Input, welcome.Data)
}

// freeze stops live probe updates from repainting over the session.
func (s *welcomeState) freeze() {
	if s == nil {
		return
	}
	// Wait for an update that is already painting: it passed its frozen check
	// while the prompt was open, and its repaint would land on top of whatever
	// the submitted line prints next.
	s.paintMu.Lock()
	s.mu.Lock()
	s.frozen = true
	s.mu.Unlock()
	s.paintMu.Unlock()
}

// update repaints the welcome with the latest probe snapshot when the layout
// allows it: a TTY that still shows the welcome and has not taken input yet.
func (s *welcomeState) update(d welcome.Data) {
	if s == nil {
		return
	}
	s.paintMu.Lock()
	defer s.paintMu.Unlock()
	s.mu.Lock()
	if s.frozen || s.w == nil {
		s.mu.Unlock()
		return
	}
	if d.Seq != 0 && d.Seq < s.snap.data.Seq {
		s.mu.Unlock()
		return // an older snapshot that arrived late
	}
	rows := s.rows
	s.snap.data = d
	s.snap.at = time.Now()
	w := s.w
	s.mu.Unlock()
	if ui.Look() {
		s.paintHome(w)
		return
	}
	if rows > 0 {
		fmt.Fprint(w, theme.CursorUp(rows))
	}
	fmt.Fprint(w, theme.ClearBelow)
	n := writeWelcome(w, s.snapshot())
	s.mu.Lock()
	s.rows = n
	repaint := s.onRepaint
	s.mu.Unlock()
	// The welcome was just redrawn over the prompt rows; when readline owns an
	// active prompt, ask it to draw the prompt line again.
	if repaint != nil && ui.PromptOwned() {
		repaint()
	}
}

// paintHome brings the welcome of the look up to date. The reader draws from
// its own goroutine, so while it has a box the paint is left to it. The caller
// holds paintMu.
func (s *welcomeState) paintHome(w io.Writer) {
	text, _ := s.lookText(w)
	s.mu.Lock()
	same := bytes.Equal(text, s.painted)
	redraw, repaint := s.redrawBox, s.onRepaint
	s.mu.Unlock()
	if same {
		return
	}
	if redraw == nil {
		s.drawHome(w)
		if repaint != nil && ui.PromptOwned() {
			repaint()
		}
		return
	}
	redraw(func() { s.drawHome(w) })
	// The reader drops the paint when a line ends at the same moment. Without
	// this an answer could be missing on the next, empty prompt.
	time.AfterFunc(time.Second, func() { s.catchUp(w) })
}

func (s *welcomeState) catchUp(w io.Writer) {
	s.paintMu.Lock()
	defer s.paintMu.Unlock()
	s.mu.Lock()
	frozen := s.frozen
	s.mu.Unlock()
	if !frozen {
		s.paintHome(w)
	}
}

// drawHome draws from the top-left corner, where the welcome always stands. So
// it does not matter how many rows it had, where the cursor is, or whether the
// screen has scrolled. It clears everything below and leaves the cursor in the
// row where the input box begins.
func (s *welcomeState) drawHome(w io.Writer) {
	text, n := s.lookText(w)
	s.mu.Lock()
	if s.frozen {
		s.mu.Unlock()
		return
	}
	old, onRows := s.rows, s.onRows
	s.painted, s.rows = text, n
	s.mu.Unlock()
	// One write, and each row is cleared before it is drawn: no flicker, and no
	// other output in the middle of it.
	var b bytes.Buffer
	b.WriteString("\x1b[H")
	for _, line := range bytes.SplitAfter(text, []byte("\n")) {
		if len(line) > 0 {
			b.WriteString("\x1b[K")
			b.Write(line)
		}
	}
	b.WriteString(theme.ClearBelow)
	_, _ = w.Write(b.Bytes())
	s.shown()
	if onRows != nil && n != old {
		onRows(n)
	}
}

func (s *welcomeState) lookText(w io.Writer) ([]byte, int) {
	width, height := termBox(w)
	var b bytes.Buffer
	paintWelcomeAt(&b, s.snapshot(), width, height)
	return b.Bytes(), paintedRows(b.Bytes())
}

// setOnRows installs fn, which gets the rows of the welcome when they change.
func (s *welcomeState) setOnRows(fn func(int)) {
	s.mu.Lock()
	s.onRows = fn
	s.mu.Unlock()
}

func (s *welcomeState) shown() {
	s.mu.Lock()
	fn, in, d := s.onShown, s.snap.in, s.snap.data
	s.mu.Unlock()
	if fn != nil {
		fn(in, d)
	}
}

// markShown tells the turns which MCP servers the split welcome has listed as
// rooted outside the project. The other layouts do not list them.
func markShown(env *commands.Env, layout string) func(welcome.Input, welcome.Data) {
	if env == nil || !lookSplit(layout) {
		return nil
	}
	return func(in welcome.Input, d welcome.Data) {
		var names []string
		for _, m := range d.MCPTrouble {
			if m.Outside {
				names = append(names, m.Name)
			}
		}
		turn.MarkMCPRootsShown(env.Profile, in.CWD, names)
	}
}

// lookSplit reports whether the welcome is the start screen of the look.
func lookSplit(layout string) bool {
	switch strings.TrimSpace(layout) {
	case "frame", "minimal":
		return false
	}
	return ui.Look()
}

func (s *welcomeState) retarget(cwd, dir, branch string, projectID *int64) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.snap.in.CWD != cwd {
		s.snap.data.Session.GitKnown = false
	}
	s.snap.in.CWD = cwd
	s.snap.in.ProjectID = projectID
	s.snap.info.Dir = dir
	s.snap.info.Branch = branch
	s.snap.data.Session.Dir = dir
	s.snap.data.Session.Branch = branch
}

func (s *welcomeState) snapshot() welcomeSnap {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.snap
}

func (s *welcomeState) placeholder() string {
	ph := s.snapshot().data.Placeholder
	if ph == "" {
		return fallbackPlaceholder
	}
	return ph
}

func termBox(w io.Writer) (width, height int) {
	width = theme.TermWidth()
	height = 24
	if ls := os.Getenv("LINES"); ls != "" {
		if n, err := strconv.Atoi(ls); err == nil && n > 0 {
			height = n
		}
	}
	f := termFile(w)
	if f == nil {
		if width < 1 {
			width = 80
		}
		if height < 1 {
			height = 24
		}
		return width, height
	}
	c, r, err := term.GetSize(int(f.Fd()))
	if err != nil {
		if width < 1 {
			width = 80
		}
		return width, height
	}
	if os.Getenv("COLUMNS") == "" && c > 0 {
		width = c
	}
	if os.Getenv("LINES") == "" && r > 0 {
		height = r
	}
	if width < 1 {
		width = 80
	}
	if height < 1 {
		height = 24
	}
	return width, height
}

// termFile finds the terminal behind the REPL writers. paintWelcome is given
// the newline-tracking wrapper around stdout, which is not itself an *os.File.
func termFile(w io.Writer) *os.File {
	for i := 0; i < 8 && w != nil; i++ {
		switch v := w.(type) {
		case *os.File:
			return v
		case *nlWriter:
			w = v.w
		default:
			u, ok := w.(interface{ Unwrap() io.Writer })
			if !ok {
				return nil
			}
			next := u.Unwrap()
			if next == w {
				return nil
			}
			w = next
		}
	}
	return nil
}

// awaitStartup waits until the banner draw has finished and welcome data is
// ready. Data is abandoned at the gather budget. The whole wait stops at the
// startup cap so a stuck banner or an uncancellable DNS lookup cannot hold
// the prompt.
func awaitStartup(data <-chan welcome.Data, bannerDone <-chan struct{}) (welcome.Data, bool) {
	return awaitStartupLimits(data, bannerDone, builtinGatherLimit(), builtinReadyLimit())
}

func awaitStartupLimits(data <-chan welcome.Data, bannerDone <-chan struct{}, gather, ready time.Duration) (welcome.Data, bool) {
	if gather <= 0 {
		gather = builtinGatherLimit()
	}
	if ready <= 0 {
		ready = builtinReadyLimit()
	}
	total := time.NewTimer(ready)
	defer total.Stop()
	dataTimer := time.NewTimer(gather)
	defer dataTimer.Stop()

	var view welcome.Data
	got, banner := false, false
	for !(got && banner) {
		select {
		case v, ok := <-data:
			if ok && !got {
				view = v
				got = true
				data = nil
			}
		case <-bannerDone:
			banner = true
			bannerDone = nil
		case <-dataTimer.C:
			if !got {
				got = true
			}
		case <-total.C:
			return view, got
		}
	}
	return view, true
}

func welcomeInput(env *commands.Env, info banner.Info) welcome.Input {
	in := welcome.Input{
		Model:   info.Model,
		Version: info.Version,
		CWD:     info.Dir,
	}
	if env == nil {
		return in
	}
	in.Endpoint = env.Profile.MainEndpoint()
	in.Model = firstNonEmpty(info.Model, env.Profile.MainModelID())
	in.FastEndpoint = env.Profile.FastEndpoint()
	in.FastModel = env.Profile.FastModelID()
	in.EmbedEndpoint = env.Profile.EmbedURL()
	in.RerankEndpoint = env.Profile.RerankURL()
	in.Profile = env.Profile.Name
	in.ProjectID = env.ProjectID
	in.CWD = env.Cwd
	if env.Cwd == "" {
		in.CWD = info.Dir
	}
	if env.Mem != nil {
		if svc := env.Mem.Service(); svc != nil {
			in.Store = svc
		} else {
			in.Store = storeOf(env.Mem)
		}
	}
	in.ProbeBudget = env.Profile.ProbeDeadline()
	in.ProbeTimeout = env.Profile.ProbeTimeout()
	in.RemoteProbeTimeout = env.Profile.RemoteProbeTimeout()
	in.GitTimeout = env.Profile.GitQueryTimeout()
	in.MemoryTimeout = env.Profile.MemoryQueryTimeout()
	in.RateWindow = env.Profile.ModelRateWindow()
	in.ModelSlow = env.Profile.ModelSlow()
	in.APIKey = func(role string) (string, error) {
		name := strings.TrimSpace(env.Profile.Roles.Main)
		if role == "fast" {
			name = strings.TrimSpace(env.Profile.Roles.Fast)
		}
		if name == "" {
			name = "default"
		}
		return env.Profile.ModelAPIKey(name)
	}
	in.MCP = mcpWelcomeCount(env)
	if env.Sandbox != nil {
		in.Sandbox = env.Sandbox.Wait
		in.SandboxWhy = env.Sandbox.Why
	}
	in.TryFirst = func() bool {
		return env.Profile.TryFirst() && env.Profile.Agent.Approve != "in_plan"
	}
	in.MCPTrouble = func() []welcome.MCPTrouble { return mcpTrouble(env) }
	in.SearchOff = !env.Profile.RAGEnabled()
	switch {
	case env.Profile.Database.URL == "":
		in.MemoryOff = "no database is configured"
	case !env.Profile.MemoryOn():
		in.MemoryOff = "it is turned off"
	}
	return in
}

// mcpTrouble lists the servers that are down or rooted outside the project. It
// connects nothing: a server that was never used is not down.
func mcpTrouble(env *commands.Env) []welcome.MCPTrouble {
	outside := map[string]bool{}
	for _, name := range turn.MCPRootsOutsideWorkspace(env.Profile, env.Cwd) {
		outside[name] = true
	}
	var out []welcome.MCPTrouble
	for _, name := range env.Profile.MCPServerNames() {
		down := env.MCP != nil && strings.EqualFold(strings.TrimSpace(env.MCP.Known(name)), "down")
		if down || outside[name] {
			out = append(out, welcome.MCPTrouble{Name: name, Down: down, Outside: outside[name]})
		}
	}
	return out
}

// mcpWelcomeCount reports the welcome MCP line without connecting anything:
// every configured server is the denominator and a manager state of
// "connected" is the numerator. Gather re-queries it on each repaint, so a
// session created after the first paint updates the line.
func mcpWelcomeCount(env *commands.Env) func() (up, total int) {
	if env == nil {
		return nil
	}
	return func() (int, int) {
		names := env.Profile.MCPServerNames()
		if len(names) == 0 {
			return 0, 0
		}
		up := 0
		if env.MCP != nil {
			for _, name := range names {
				if strings.EqualFold(strings.TrimSpace(env.MCP.Known(name)), "connected") {
					up++
				}
			}
		}
		return up, len(names)
	}
}

func welcomeLimits(env *commands.Env) welcome.Limits {
	if env == nil {
		return welcome.Limits{}
	}
	p := env.Profile
	return welcome.Limits{
		TinyHeight:   p.LayoutTinyHeight(),
		RecentHeight: p.LayoutRecentHeight(),
		TinyWidth:    p.LayoutTinyWidth(),
		NarrowWidth:  p.LayoutNarrowWidth(),
		FrameWidth:   p.LayoutFrameWidth(),
	}
}

func (s *welcomeState) gatherFor() time.Duration {
	if s != nil && s.gatherLimit > 0 {
		return s.gatherLimit
	}
	return builtinGatherLimit()
}

func (s *welcomeState) cacheFor() time.Duration {
	if s != nil && s.freshFor > 0 {
		return s.freshFor
	}
	return builtinFreshFor()
}

func storeOf(mem *memory.Guard) *store.Store {
	if mem == nil {
		return nil
	}
	return mem.Store()
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func degradedWelcome(info banner.Info) welcome.Data {
	d := welcome.Data{
		Host:        info.Host,
		Version:     info.Version,
		Placeholder: fallbackPlaceholder,
		Session: welcome.Session{
			Dir:    info.Dir,
			Branch: info.Branch,
			Build:  banner.ParseBuild(info.Version),
			Memory: "memory offline",
		},
	}
	if info.Model != "" {
		d.Models = []welcome.Model{{
			Name: info.Model, Role: "main", Status: welcome.StatusTimeout, Stat: "timeout",
		}}
		d.Total = 1
	}
	return d
}

func mergeWelcome(d welcome.Data, info banner.Info) welcome.Data {
	if d.Placeholder == "" {
		d.Placeholder = fallbackPlaceholder
	}
	if d.Version == "" {
		d.Version = info.Version
	}
	if d.Host == "" {
		d.Host = info.Host
	}
	if d.Session.Dir == "" {
		d.Session.Dir = info.Dir
	}
	if d.Session.Branch == "" && info.Branch != "" {
		d.Session.Branch = info.Branch
	}
	if d.Session.Memory == "" {
		d.Session.Memory = "memory offline"
	}
	if len(d.Models) == 0 && info.Model != "" {
		d.Models = []welcome.Model{{
			Name: info.Model, Role: "main", Status: welcome.StatusTimeout, Stat: "timeout",
		}}
		d.Total = 1
	}
	return d
}

func openWelcome(ctx context.Context, w io.Writer, env *commands.Env, info banner.Info, tty, wordmark bool) (*welcomeState, error) {
	layout := "split"
	gatherFor := builtinGatherLimit()
	readyFor := builtinReadyLimit()
	freshFor := builtinFreshFor()
	if env != nil {
		layout = env.Profile.WelcomeLayout()
		gatherFor = env.Profile.ProbeDeadline()
		readyFor = env.Profile.StartupCap()
		freshFor = env.Profile.WelcomeCacheFor()
	}
	limits := welcomeLimits(env)
	if limits.TinyWidth > 0 {
		info.MinWidth = limits.TinyWidth
	}
	in := welcomeInput(env, info)
	st := &welcomeState{
		gatherLimit: gatherFor,
		freshFor:    freshFor,
		snap: welcomeSnap{
			info: info, layout: layout, wordmark: wordmark, in: in,
			data: degradedWelcome(info), limits: limits,
		},
	}
	if !tty {
		if err := banner.Startup(w, info, wordmark, false, ui.Current(), theme.TermWidth()); err != nil {
			return nil, err
		}
		st.snap.at = time.Now()
		return st, nil
	}

	st.mu.Lock()
	st.w = w
	st.onShown = markShown(env, layout)
	st.mu.Unlock()
	split := lookSplit(layout)
	if split {
		// The screen stands at once and fills while the probes answer.
		st.mu.Lock()
		st.snap.data = checkingWelcome(st.snap.data, in)
		st.mu.Unlock()
		fmt.Fprint(w, theme.ClearHome)
		st.paintMu.Lock()
		st.paintHome(w)
		st.paintMu.Unlock()
	}
	// Probes may outlive the first paint; they report through OnUpdate so the
	// rows repaint when they finish.
	liveLimit := st.gatherFor()
	if extra := in.RemoteProbeTimeout + in.ProbeTimeout + time.Second; extra > liveLimit {
		liveLimit = extra
	}
	gctx, cancel := context.WithTimeout(ctx, liveLimit)
	in.OnUpdate = func(d welcome.Data) {
		st.update(mergeWelcome(d, info))
	}
	dataCh := make(chan welcome.Data, 1)
	go func() {
		defer cancel()
		d, err := gatherData(gctx, in)
		if err != nil {
			d = degradedWelcome(info)
		}
		dataCh <- mergeWelcome(d, info)
	}()
	bannerDone := make(chan struct{})
	var berr error
	go func() {
		defer close(bannerDone)
		if split {
			return
		}
		berr = banner.Startup(w, info, wordmark, true, ui.Current(), theme.TermWidth())
	}()
	view, ok := awaitStartupLimits(dataCh, bannerDone, st.gatherFor(), readyFor)
	select {
	case <-bannerDone:
		if berr != nil {
			return nil, berr
		}
	default:
	}
	if !ok {
		view = degradedWelcome(info)
	}
	view = mergeWelcome(view, info)
	st.mu.Lock()
	if !split || view.Seq > st.snap.data.Seq {
		st.snap.data = view
	}
	st.snap.at = time.Now()
	st.mu.Unlock()
	if split {
		st.paintMu.Lock()
		st.paintHome(w)
		st.paintMu.Unlock()
		return st, nil
	}
	st.paintFirst(w)
	return st, nil
}

// paintFirst replaces the interim banner with the first full welcome paint.
// The banner was the splash while probes ran; the welcome render includes its
// own wordmark and the panels, so it replaces that splash once. A probe that
// finishes now repaints through update, so the paint holds paintMu and the
// row count is written under mu, as update does.
func (s *welcomeState) paintFirst(w io.Writer) {
	s.paintMu.Lock()
	defer s.paintMu.Unlock()
	fmt.Fprint(w, theme.ClearHome)
	n := writeWelcome(w, s.snapshot())
	s.mu.Lock()
	s.rows = n
	s.mu.Unlock()
}

// checkingWelcome is the first paint of the look: nothing has answered yet.
func checkingWelcome(d welcome.Data, in welcome.Input) welcome.Data {
	for i := range d.Models {
		d.Models[i].Status, d.Models[i].Stat = welcome.StatusChecking, "checking"
	}
	if in.Sandbox != nil {
		d.SandboxState = welcome.SandboxChecking
	}
	return d
}

func paintWelcome(w io.Writer, snap welcomeSnap) {
	width, height := termBox(w)
	paintWelcomeAt(w, snap, width, height)
}

func paintWelcomeAt(w io.Writer, snap welcomeSnap, width, height int) {
	d := snap.data
	d.Limits = snap.limits
	welcome.Render(w, d, snap.layout, width, height)
}

func writeWelcome(w io.Writer, snap welcomeSnap) int {
	var buf bytes.Buffer
	paintWelcome(&buf, snap)
	_, _ = w.Write(buf.Bytes())
	return paintedRows(buf.Bytes())
}

func paintedRows(b []byte) int {
	if len(b) == 0 {
		return 0
	}
	n := bytes.Count(b, []byte("\n"))
	if !bytes.HasSuffix(b, []byte("\n")) {
		n++
	}
	return n
}

// redraw paints the full welcome from the cached startup data. A cache older
// than the welcome cache window refreshes in the background and does not
// delay this paint. The return value is the number of rows painted.
func (s *welcomeState) redraw(w io.Writer) int {
	if s == nil {
		return 0
	}
	if w == nil {
		w = os.Stdout
	}
	if ui.Look() {
		return s.redrawLook(w)
	}
	snap := s.snapshot()
	if !snap.at.IsZero() && time.Since(snap.at) > s.cacheFor() {
		go s.refresh()
	}
	n := writeWelcome(w, snap)
	s.mu.Lock()
	s.rows = n
	s.mu.Unlock()
	return n
}

// redrawLook is redraw in the look. The screen was just cleared. git, the
// sandbox and the MCP servers are read again first: work since the start has
// changed them, and the screen says "clean".
func (s *welcomeState) redrawLook(w io.Writer) int {
	s.paintMu.Lock()
	defer s.paintMu.Unlock()
	snap := s.snapshot()
	d := welcome.Recheck(context.Background(), snap.in, snap.data)
	s.mu.Lock()
	s.snap.data = d
	s.mu.Unlock()
	text, n := s.lookText(w)
	_, _ = w.Write(text)
	s.mu.Lock()
	s.painted, s.rows = text, n
	s.mu.Unlock()
	s.shown()
	if !snap.at.IsZero() && time.Since(snap.at) > s.cacheFor() {
		go s.refresh()
	}
	return n
}

func (s *welcomeState) refresh() {
	s.mu.Lock()
	in := s.snap.in
	info := s.snap.info
	s.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), s.gatherFor())
	defer cancel()
	d, err := gatherData(ctx, in)
	if err != nil {
		return
	}
	d = mergeWelcome(d, info)
	s.mu.Lock()
	s.snap.data = d
	s.snap.at = time.Now()
	fn := s.onPlaceholder
	ph := d.Placeholder
	s.mu.Unlock()
	if fn != nil && ph != "" {
		fn(ph)
	}
}

func bindWelcome(st *welcomeState, rd LineReader) {
	if st == nil {
		return
	}
	setPH := func(s string) {
		if sp, ok := rd.(interface{ SetPlaceholder(string) }); ok {
			sp.SetPlaceholder(s)
		}
	}
	setPH(st.placeholder())
	st.mu.Lock()
	st.onPlaceholder = setPH
	st.mu.Unlock()
	if rp, ok := rd.(interface{ Repaint() }); ok {
		st.mu.Lock()
		st.onRepaint = rp.Repaint
		st.mu.Unlock()
	}
	if rd, ok := rd.(interface{ Redraw(func()) }); ok {
		st.mu.Lock()
		st.redrawBox = rd.Redraw
		st.mu.Unlock()
	}
}
