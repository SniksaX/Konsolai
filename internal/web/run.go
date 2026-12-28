package web

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os/exec"
	"runtime"
	"time"

	"github.com/SniksaX/Konsolai/internal/apps"
	"github.com/SniksaX/Konsolai/internal/trace"
)

// RunOptions configures Serve. NoOpen disables the browser launch.
type RunOptions struct {
	Options
	NoOpen bool
}

// turnEndLimit is how long a server that stops waits for its turns.
const turnEndLimit = 5 * time.Second

// ErrTurnRunning says that a turn did not end in time after the server stopped.
// It still uses the session service, which must stay open.
var ErrTurnRunning = errors.New("a running turn did not end in time")

// Serve binds 127.0.0.1 on the requested port (0 picks a free one), prints the
// link to out, opens the browser when possible and serves until ctx ends. A link
// works once: after that out gets the next one. It returns when the turns have
// ended, or with ErrTurnRunning.
func Serve(ctx context.Context, ro RunOptions, out func(string)) (string, error) {
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", ro.Port))
	if err != nil {
		return "", fmt.Errorf("web: listen: %w", err)
	}
	defer ln.Close()
	tcp, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		return "", fmt.Errorf("web: not a TCP listener")
	}
	ro.Options.Port = tcp.Port
	// Nothing that the user started here outlives the server.
	defer ro.Apps.Close(apps.StopGrace)
	host := tcp.AddrPort().String()
	if out != nil {
		ro.Options.LinkUsed = func(token string) {
			out("A browser is signed in. Another one needs this new link: " + link(host, token))
		}
	}
	srv, err := New(ro.Options)
	if err != nil {
		return "", err
	}
	// One startup cleanup for every entry point: close the sessions a dead
	// process left active before the first request can read them.
	srv.ReapDeadSessions(ctx)
	// Without them the page works, and only cannot show an app.
	if err := srv.openAppPorts(); err != nil {
		trace.Warn("web", "no address for apps", "error", err)
	}
	defer srv.closeAppPorts()
	url := link(host, srv.Token())
	if out != nil {
		out(url)
	}
	if !ro.NoOpen {
		openBrowser(url)
	}
	httpSrv := &http.Server{Handler: srv.Handler(), ReadHeaderTimeout: 5 * time.Second}
	errCh := make(chan error, 1)
	go func() { errCh <- httpSrv.Serve(ln) }()
	select {
	case <-ctx.Done():
		if n := srv.waitingChanges(); n > 0 && out != nil {
			out(waitingLine(n))
		}
		srv.Shutdown()
		stopped := time.Now()
		shutdown, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(shutdown)
		if !srv.waitTurns(turnEndLimit - time.Since(stopped)) {
			return url, ErrTurnRunning
		}
		return url, nil
	case err := <-errCh:
		if err == http.ErrServerClosed {
			return url, nil
		}
		return url, err
	}
}

// waitingLine is said when the server stops while changes wait.
func waitingLine(sessions int) string {
	where := "one session"
	if sessions > 1 {
		where = fmt.Sprintf("%d sessions", sessions)
	}
	return "Changes in " + where + " were not kept. They end with this server, and your project is as it was."
}

func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	_ = cmd.Start()
}
