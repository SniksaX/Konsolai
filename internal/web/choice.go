package web

import (
	"context"
	"net/http"
	"strings"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/trace"
)

// modelRow finds the row of the model list that a request names: an entry of
// the settings, a label, or the id of a model. "" is the main model.
func (s *Server) modelRow(selected string) (Model, bool) {
	selected = strings.TrimSpace(selected)
	entry, named := strings.CutPrefix(selected, EntryPrefix)
	rows := s.modelRows()
	for _, m := range rows {
		if named && m.Entry == entry || !named && (selected == "" || m.Name == selected) {
			return m, true
		}
	}
	for _, m := range rows {
		if !named && (m.Entry == selected || m.Model == selected) {
			return m, true
		}
	}
	return Model{}, false
}

// takeChoice completes a turn request with what the user chose for its session
// before, and names the entry that will serve it. Without a choice the main
// model of the settings serves it. A saved model that is gone is an error: the
// turn never takes another one by itself.
func (s *Server) takeChoice(ctx context.Context, req *TurnRequest) (status int, message string) {
	var saved session.Choice
	if req.SessionID != "" && s.opts.Sessions != nil {
		var err error
		if saved, err = session.LoadChoice(ctx, s.opts.Sessions, req.SessionID); err != nil {
			trace.Warn("store", "the choice of a session could not be read", "error", err)
		}
	}
	if req.SubAgents == "" {
		req.SubAgents = saved.SubAgents
	}
	fromSession := req.Model == "" && saved.Model != ""
	if fromSession {
		req.Model = EntryPrefix + saved.Model
	}
	if req.Model == "" && s.opts.LiveModels == nil {
		return 0, ""
	}
	row, ok := s.modelRow(req.Model)
	switch {
	case !ok && fromSession:
		return http.StatusConflict, modelGone(saved.Model)
	case !ok && strings.HasPrefix(req.Model, EntryPrefix):
		return http.StatusConflict, modelGone(strings.TrimPrefix(req.Model, EntryPrefix))
	case !ok:
		return http.StatusBadRequest, "unknown model"
	case row.Entry != "":
		req.Model = EntryPrefix + row.Entry
	}
	return 0, ""
}

func modelGone(name string) string {
	return "The model " + name + " is not in the settings any more. Choose another one in the message box. Nothing was sent."
}

// keepChoice saves the model and the sub-agents of a turn with its session when
// they are not the saved ones. A store that fails does not stop the turn.
func (s *Server) keepChoice(ctx context.Context, sessionID string, req TurnRequest) {
	if s.opts.Sessions == nil || sessionID == "" {
		return
	}
	now := session.Choice{SubAgents: req.SubAgents}
	if row, ok := s.modelRow(req.Model); ok {
		now.Model = row.Entry
	}
	// Read here, because an answer that is made again removes what came after
	// its question, also a saved choice.
	if saved, err := session.LoadChoice(ctx, s.opts.Sessions, sessionID); err == nil && now == saved {
		return
	}
	if err := session.SaveChoice(ctx, s.opts.Sessions, sessionID, now); err != nil {
		trace.Error("store", "the choice of a session could not be saved", "session", sessionID, "error", err)
	}
}

// checkChoice checks a choice that the page wants to save. model is the entry
// to save, nil without one.
func (s *Server) checkChoice(selected, subAgents *string) (model *string, refused string) {
	if subAgents != nil {
		if _, ok := config.ParseAgentsMode(*subAgents); !ok {
			return nil, "sub_agents must be auto, on or off"
		}
	}
	if selected == nil {
		return nil, ""
	}
	row, ok := s.modelRow(*selected)
	if !ok || *selected == "" || row.Entry == "" {
		return nil, "unknown model"
	}
	return &row.Entry, ""
}

// patchChoice saves the given parts of a choice and keeps the others.
func (s *Server) patchChoice(ctx context.Context, id string, model, subAgents *string) error {
	c, err := session.LoadChoice(ctx, s.opts.Sessions, id)
	if err != nil {
		return err
	}
	before := c
	if model != nil {
		c.Model = *model
	}
	if subAgents != nil {
		c.SubAgents = *subAgents
	}
	if c == before {
		return nil
	}
	return session.SaveChoice(ctx, s.opts.Sessions, id, c)
}

// addChoice puts the saved choice into the detail of a session.
func (s *Server) addChoice(ctx context.Context, id string, detail map[string]any) {
	c, err := session.LoadChoice(ctx, s.opts.Sessions, id)
	if err != nil {
		return
	}
	if c.Model != "" {
		detail["model"] = c.Model
	}
	if c.SubAgents != "" {
		detail["sub_agents"] = c.SubAgents
	}
}
