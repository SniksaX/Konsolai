package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"

	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/repo"
	"github.com/SniksaX/Konsolai/internal/sandbox"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/undo"
)

// POST /api/sessions/{id}/undo takes the file changes of one turn back, as the
// /undo command does for a session. A file that changed since is overwritten
// only when the request names it: the first answer lists those files and
// nothing is written.
func init() {
	extraRoutes = append(extraRoutes, func(s *Server, mux *http.ServeMux) {
		mux.HandleFunc("POST /api/sessions/{id}/undo", s.undoTurn)
		mux.HandleFunc("/api/sessions/{id}/undo", fileMethodNotAllowed)
	})
}

type undoRequest struct {
	// Seq is the user message that starts the turn; 0 is the last turn.
	Seq int `json:"seq"`
	// RestoreChanged names the files to undo although they changed since. Nil
	// asks first.
	RestoreChanged []string `json:"restore_changed"`
}

type undoAnswer struct {
	// Undone is false when no file is as before the turn now.
	Undone bool `json:"undone"`
	// Nothing says that the turn has no change to undo.
	Nothing bool `json:"nothing,omitempty"`
	undo.Result
	NotCovered string `json:"not_covered"`
}

func (s *Server) undoTurn(w http.ResponseWriter, r *http.Request) {
	hm, ok := s.historyManager()
	if !ok {
		writeError(w, http.StatusNotImplemented, "internal", historyNotWired)
		return
	}
	id := r.PathValue("id")
	if id == "" || strings.Contains(id, "/") {
		writeError(w, http.StatusNotFound, "not_found", "session not found")
		return
	}
	var req undoRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes+1)).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid undo request")
		return
	}
	sess, err := hm.SessionByID(r.Context(), id)
	if err != nil || sess.Profile != s.opts.Profile {
		writeError(w, http.StatusNotFound, "not_found", "session not found")
		return
	}
	answer, status, code, message := s.undoTurnFiles(r.Context(), hm, sess, req)
	if status != 0 {
		writeError(w, status, code, message)
		return
	}
	writeJSON(w, http.StatusOK, answer)
}

// undoTurnFiles holds turnMu until all is written and marked, so that no turn of
// the session starts in between. A status of 0 is success.
func (s *Server) undoTurnFiles(ctx context.Context, hm session.Service, sess store.Session, req undoRequest) (answer undoAnswer, status int, code, message string) {
	s.turnMu.Lock()
	defer s.turnMu.Unlock()
	if s.turns[sess.ID] != nil {
		return answer, http.StatusConflict, "busy", "a turn is running in this session; stop it first"
	}
	rows, last, err := turnChanges(ctx, hm, sess.ID, req.Seq)
	if errors.Is(err, errNoTurn) {
		return answer, http.StatusNotFound, "not_found", "turn not found"
	}
	if err != nil {
		s.logHistoryError("undo", err)
		return answer, http.StatusInternalServerError, "internal", "could not undo"
	}
	base := sess.CWD
	if sess.ProjectID != nil {
		base = repo.Root(sess.CWD)
	}
	// A page that goes away does not stop an undo halfway.
	ctx = context.WithoutCancel(ctx)
	res, err := undo.Apply(base, rows, req.RestoreChanged, func(r store.FileChangeRow) error { return hm.MarkReverted(ctx, r.ID) })
	n := len(res.Restored) + len(res.Removed)
	if n > 0 {
		note := undoNote(res, last)
		if err != nil {
			note.Content += " The undo stopped there; the other files stay as they are."
		}
		s.storeUndoNote(ctx, hm, sess.ID, note)
	}
	if err != nil {
		s.logHistoryError("undo", err)
		return answer, http.StatusInternalServerError, "internal",
			fmt.Sprintf("the undo stopped after %d files; the rest stays as it is", n)
	}
	return undoAnswer{
		Undone:  n+len(res.Already) > 0,
		Nothing: len(rows) == 0, Result: res, NotCovered: undo.Covers,
	}, 0, "", ""
}

var errNoTurn = errors.New("no such turn")

// turnChanges lists the file changes of one turn, newest first: those after its
// user message and before the next one. last says that it is the last turn.
func turnChanges(ctx context.Context, hm session.Service, id string, seq int) (rows []store.FileChangeRow, last bool, err error) {
	msgs, err := hm.LoadMessages(ctx, id)
	if err != nil {
		return nil, false, err
	}
	from, next := 0, 0
	for _, m := range msgs {
		switch {
		case m.Role != "user":
		case seq == 0 || m.Seq == seq:
			from = m.Seq
		case from != 0 && next == 0:
			next = m.Seq
		}
	}
	if from == 0 {
		return nil, false, errNoTurn
	}
	all, err := hm.ListFileChanges(ctx, id)
	if err != nil {
		return nil, false, err
	}
	for _, r := range slices.Backward(all) {
		if r.Seq > from && (next == 0 || r.Seq < next) {
			rows = append(rows, r)
		}
	}
	return rows, next == 0, nil
}

// The first words of an undo's message. The one of an earlier turn stands among
// the rows of the last one, so it must not read as if that was undone.
const (
	undoneLast    = "undone. "
	undoneEarlier = "an earlier turn was undone. "
)

// undoNote tells the model and the page what an undo did.
func undoNote(res undo.Result, last bool) llm.Message {
	text := undoneEarlier
	if last {
		text = undoneLast
	}
	if len(res.Restored) > 0 {
		text += "These files are in the project as they were before: " + shownList(res.Restored, sandbox.ShownName) + ". "
	}
	if len(res.Removed) > 0 {
		text += "Removed: " + shownList(res.Removed, func(r undo.Removed) string { return sandbox.ShownName(r.Path) }) + ". "
	}
	if len(res.Skipped) > 0 {
		text += "Left as they are: " + shownList(res.Skipped, func(k undo.Skipped) string {
			return sandbox.ShownName(k.Path) + " (" + k.Reason + ")"
		}) + "."
	}
	return llm.Outcome(strings.TrimSpace(text))
}

// shownList joins names for a sentence. A long list is cut.
func shownList[T any](items []T, name func(T) string) string {
	const most = 20
	var list []string
	for _, it := range items[:min(len(items), most)] {
		list = append(list, name(it))
	}
	text := strings.Join(list, ", ")
	if more := len(items) - most; more > 0 {
		text += fmt.Sprintf(" and %d more", more)
	}
	return text
}

// isUndoNote recognises a message of undoNote.
func isUndoNote(m store.Message) bool {
	return m.Role == "system" && (strings.HasPrefix(m.Content, llm.Outcome(undoneLast).Content) ||
		strings.HasPrefix(m.Content, llm.Outcome(undoneEarlier).Content))
}

// storeUndoNote appends the message. The files are back already, so a failure is
// only logged.
func (s *Server) storeUndoNote(ctx context.Context, hm session.Service, id string, m llm.Message) {
	seq, err := hm.NextSeq(ctx, id)
	if err == nil {
		err = hm.AppendMessage(ctx, id, seq, store.Message{Role: string(m.Role), Content: m.Content})
	}
	if err != nil {
		s.logHistoryError("undo message", err)
	}
}
