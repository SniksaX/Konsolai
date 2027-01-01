package turn

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// knownProject is the project that the model knew when it answered, and a hash
// of what the user wrote about it. The zero value is no project. It is the
// stored row of store.KnownTool.
type knownProject struct {
	Project int64  `json:"project,omitempty"`
	Text    string `json:"text,omitempty"`
}

// Notes that stand before the user's message when older answers of the session
// knew another project, or another text of it.
const (
	projectChangedNote = "Note from Konsolai, not from the user: the project of this session, or what the user wrote about it, changed since your last answer. " +
		"Your older answers may be out of date, also one that says that you know nothing about the project. What the system prompt says about the project now counts."
	projectLeftNote = "Note from Konsolai, not from the user: this session is not in the project any more that it was in at your last answer. Your older answers may be out of date."
)

// known is the project as this turn gives it to the model. One without a text
// and without files says nothing to the model, so it counts as none.
func (s *sharedTurn) known() knownProject {
	if s == nil || s.project.Rules == "" && s.project.Files == 0 {
		return knownProject{}
	}
	sum := sha256.Sum256([]byte(s.project.Rules))
	return knownProject{Project: s.project.ID, Text: hex.EncodeToString(sum[:8])}
}

// loadKnown returns what the last answer of the session knew.
func loadKnown(ctx context.Context, mem *memory.Guard, sessionID string) (k knownProject) {
	if mem.Service() == nil || sessionID == "" {
		return k
	}
	args, err := session.LastArgs(ctx, mem.Service(), sessionID, store.KnownTool)
	if err == nil && len(args) > 0 {
		err = json.Unmarshal(args, &k)
	}
	if err != nil {
		mem.Fail(err)
	}
	return k
}

// recordKnown stores what the answer of this turn knew.
func recordKnown(ctx context.Context, rec agent.Recorder, k knownProject) {
	args, _ := json.Marshal(k)
	_ = rec.Action(context.WithoutCancel(ctx), agent.ActionRecord{Tool: store.KnownTool, Args: args, Kind: tools.ReadOnly, Decision: "auto", StartedAt: time.Now()})
}

// withProjectNote puts a note behind a conversation with older answers when the
// project is not the one that they knew. The note goes to the model only.
func withProjectNote(history []llm.Message, before, now knownProject) []llm.Message {
	if before == now || !slices.ContainsFunc(history, func(m llm.Message) bool {
		return m.Role == llm.RoleAssistant && strings.TrimSpace(m.Content) != ""
	}) {
		return history
	}
	note := projectChangedNote
	if now == (knownProject{}) {
		note = projectLeftNote
	}
	return append(slices.Clip(history), llm.Message{Role: llm.RoleUser, Content: note})
}
