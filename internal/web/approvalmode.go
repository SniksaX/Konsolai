package web

import (
	"context"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/session"
)

// The R3 per-session approval mode: the stored mode is the default for a turn
// of that session whose body carries no explicit approval, and answering
// "approve the rest" on a plan or a per-action confirmation stores all_safe.
// The never-auto rules stay in interaction.Policy: this file only chooses the
// mode a turn runs with and records the user's explicit session-wide choice.

// approvalModeForSession resolves the approval mode one turn runs with: an
// explicit body value wins, then the session's stored mode, then the process
// default. An unknown stored value (an older row or a nil service) falls back
// rather than making the turn fail.
func (s *Server) approvalModeForSession(ctx context.Context, sessionID, explicit string) string {
	if explicit != "" {
		return explicit
	}
	if s.opts.Sessions != nil && sessionID != "" {
		if sess, err := s.opts.Sessions.SessionByID(ctx, sessionID); err == nil && session.ValidApprovalMode(sess.ApprovalMode) {
			return sess.ApprovalMode
		}
	}
	return s.opts.Approval
}

// answerSessionApprovalMode stores all_safe on the answered turn's session when
// the user chose "approve the rest" on a plan or a per-action confirmation. It
// is additive to the answer path: it is called before the answer is delivered,
// never changes what the turn receives and never fails the request. The
// never-auto kinds (sensitive_write, run_written_file) and every other question
// kind (remote, mcp, set, index, run, undo) never change the session mode.
func (s *Server) answerSessionApprovalMode(ctx context.Context, lt *liveTurn, questionID, decision string) {
	if lt == nil || decision != string(interaction.ChoiceApproveAll) {
		return
	}
	lt.mu.Lock()
	p := lt.pending[questionID]
	allowed := p != nil && approvalAllKind(p.q.Kind) && p.q.ChoiceAllowed(interaction.ChoiceApproveAll)
	lt.mu.Unlock()
	if !allowed {
		return
	}
	// G1: the running turn follows the same choice immediately; the pending
	// answer is still delivered unchanged, so the next question is the first one
	// judged by the new mode.
	s.setTurnApprovalMode(lt, true)
	if s.opts.Sessions == nil {
		return
	}
	if err := s.opts.Sessions.SetSessionApprovalMode(ctx, lt.session, session.ApprovalModeAllSafe); err != nil {
		s.logHistoryError("persist session approval mode", err)
	}
}

// approvalAllKind reports the question kinds whose "approve the rest" answer is
// the session-wide all_safe choice. The never-auto kinds are absent, so they
// can never seed the mode even if a choice list changes.
func approvalAllKind(k interaction.Kind) bool {
	switch k {
	case interaction.PlanApproval, interaction.ConfirmAction, interaction.OutsidePlan:
		return true
	default:
		return false
	}
}
