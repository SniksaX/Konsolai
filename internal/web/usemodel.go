package web

import "github.com/SniksaX/Konsolai/internal/turn"

// reasonWrongModel is why a turn failed whose saved model id is not on the
// server while exactly one other is. The page shows that one with a button.
const reasonWrongModel = "The saved model is not on the server. The server offers one model."

// keepUseModel remembers what would have helped the last turn of a session, so
// that a reloaded page has the button too. nil forgets it.
func (s *Server) keepUseModel(sessionID string, use *turn.UseModel) {
	s.useMu.Lock()
	defer s.useMu.Unlock()
	if use == nil {
		delete(s.useModels, sessionID)
		return
	}
	if s.useModels == nil {
		s.useModels = map[string]*turn.UseModel{}
	}
	s.useModels[sessionID] = use
}

// useModelOf is nil when the settings do not have the wrong id any more.
func (s *Server) useModelOf(sessionID string) *turn.UseModel {
	s.useMu.Lock()
	use := s.useModels[sessionID]
	s.useMu.Unlock()
	if use == nil {
		return nil
	}
	cfg, _, err := s.loadConfig()
	if err != nil || cfg.Models[use.Entry].Model != use.Wrong {
		return nil
	}
	return use
}
