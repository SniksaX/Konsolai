package web

import (
	"context"
	"os"

	"github.com/SniksaX/Konsolai/internal/repo"
	"github.com/SniksaX/Konsolai/internal/session"
)

// ReapDeadSessions closes, as aborted, the stored sessions whose recorded owner
// process is dead. It is the web half of the one startup cleanup the REPL, the
// one-shot turn and `konsolai web` share (session.CleanupDeadSessions): the
// exact rules live in the session/store packages.
//
// It runs once at startup, before the server accepts requests, through the
// server's injectable log writer. It is best-effort and never stops the server:
// a store error logs one line. It is a no-op when the server has no session
// service or no owner identity (tests and embedders leave Owner empty).
func (s *Server) ReapDeadSessions(ctx context.Context) int64 {
	if s == nil || s.opts.Sessions == nil || s.opts.Owner.Host == "" {
		return 0
	}
	logw := s.opts.LogWriter
	if logw == nil {
		logw = os.Stderr
	}
	local := session.LocalContext{
		Profile:           s.opts.Profile,
		ProjectRoot:       repo.Root(s.opts.CWD),
		OtherKonsolaiLive: s.opts.OtherKonsolaiLive,
	}
	return session.CleanupDeadSessionsWithLocal(ctx, s.opts.Sessions, s.opts.Owner, local, logw)
}
