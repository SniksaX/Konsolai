package turn

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/intent"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/rag"
	"github.com/SniksaX/Konsolai/internal/repo"
	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// chatTurn is what runChat needs from the turn around it.
type chatTurn struct {
	system, lang string
	history      []llm.Message
	rec          agent.Recorder
	mem          *memory.Guard
	sessionID    string
	confirmer    agent.Confirmer
	storedText   string
	think        ThinkMode
	plan         effortPlan
}

func (req Request) isChat() bool { return req.Kind == store.KindChat }

// IsChat reports whether a session is a chat without a folder. The last answer
// stands while the store is away: the turn would else get the folder and all
// tools in the middle of a chat.
func (r *Runner) IsChat(ctx context.Context, id string) bool {
	if id == "" {
		return false
	}
	if svc := r.mem().Service(); svc != nil {
		sess, err := svc.SessionByID(ctx, id)
		if err == nil {
			if sess.Kind == store.KindChat {
				r.lastChat = id
				return true
			}
			if r.lastChat == id {
				r.lastChat = "" // opened in a folder
			}
			return false
		}
		if !errors.Is(err, store.ErrSessionNotFound) {
			r.mem().Fail(err)
		}
	}
	return r.lastChat == id
}

// kindOf returns the kind of the session that the turn belongs to.
func (r *Runner) kindOf(ctx context.Context, req Request) string {
	if req.Kind != "" {
		return req.Kind
	}
	if r.IsChat(ctx, cmp.Or(req.SessionID, req.ResumeSession)) {
		return store.KindChat
	}
	return store.KindCode
}

// chatDecision stands in for the router. A chat has one way to answer, whatever
// the message or a flag says.
func chatDecision() intent.Decision {
	return intent.Decision{Intent: intent.Answer, Reason: "chat", Effort: intent.EffortLow, Task: intent.TaskOther}
}

// chatFolder is what a chat of a project may do with the folder of the project: look at
// it. It is empty without a folder, when the folder is not there, and when the user did
// not let the host of the model see the files of the project.
func (r *Runner) chatFolder(s *sharedTurn) (dir string, list []tools.Tool) {
	if s == nil || s.project.Folder == "" || s.refused != "" {
		return "", nil
	}
	dir = s.project.Folder
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return "", nil
	}
	g, err := safety.NewAt(dir, dir)
	if err != nil {
		return "", nil
	}
	g.SetExtraDeny(r.Profile.Safety.ExtraReadDeny, r.Profile.Safety.ExtraCommandDeny)
	return dir, tools.ChatFolder(g, func(ctx context.Context) ([]string, error) { return repo.Files(ctx, dir) }, tools.Options{Config: r.Config, Busy: r.ToolBusy})
}

// runChat runs a turn of a chat. Its tools come from tools.ChatRegistry, the shared files
// and the folder of its project, and from nowhere else: not from r.Tools, an MCP server, a
// scout or a sandbox.
func (r *Runner) runChat(ctx context.Context, client *llm.Client, req Request, dec *intent.Decision, c chatTurn) (int, string, int, bool) {
	reg := registryForRAG(tools.ChatRegistry(memory.NewWebCache(c.mem), tools.Options{
		Recall: func(ctx context.Context, query, _ string, k int) ([]rag.Hit, error) {
			return r.recallInChat(ctx, c.mem, c.sessionID, query, k)
		},
		DisableWeb: !r.Profile.WebOn(),
		Search:     r.webSearch(),
		Busy:       r.ToolBusy,
		Config:     r.Config,
	}), r.Profile.RAGEnabled())
	folder, look := r.chatFolder(req.shared)
	reg = reg.Add(append(req.shared.tools(), look...)...)
	prompt := chatPrompt(req.shared, folder) + "\n" + c.lang
	if _, ok := reg.Get(tools.WebSearchName); ok {
		prompt += "\n" + agent.SearchRule
	}
	cfg := agent.Config{
		Client:            client,
		Tools:             reg,
		Confirmer:         c.confirmer,
		Out:               r.out(),
		Err:               r.errw(),
		Recorder:          c.rec,
		History:           req.shared.around(c.history),
		Prompt:            prompt,
		ThinkingPolicy:    policyFor(*dec, r.Profile, c.think),
		ThinkingMaxTokens: r.Profile.ThinkingMaxTokens(),
		Trace:             req.Trace,
		SessionID:         c.sessionID,
		Intent:            string(dec.Intent),
		Plain:             req.Plain,
		HideStats:         !r.Profile.ShowStatsLine(),
		Sink:              r.Sink,
		Stats:             &agent.Stats{},
		Pricing:           r.turnPricing(true),
		StoredTask:        c.storedText,
		Pictures:          req.Pictures,
		Pick:              req.pick,
		CallTrace:         r.callTrace(),
		MaxSteps:          c.plan.steps(r.Profile, "lookup"),
		ExploreBudget:     r.Profile.ExploreBudgetFor("lookup", ""),
		ExploreNote:       agent.ExploreNoteLookup,
		Temperature:       r.Profile.TemperatureFor("answer"),
		TopP:              r.Profile.LLM.TopP,
		TokenCap:          r.Profile.TokenCap("answer"),
		ToolChoiceMode:    r.Profile.ChatToolChoiceFor(r.Profile.Roles.Main),
		AnswerPanel:       r.Profile.AnswerPanelOn(),
		JSONMaxLines:      r.Profile.JSONMaxLines(),
		ElideTrigger:      r.Profile.ElideTrigger(),
		ElideTarget:       r.Profile.ElideTarget(),
		IdenticalRejects:  r.Profile.IdenticalRejectLimit(),
		OnToolsOffered:    offeredToolsTracer(dec.Intent, false),
		Serving:           r.servingModel(ctx, client, "main"),
	}
	r.Serving = cfg.Serving
	r.emitBadge(req, string(dec.Intent), false)
	err := agent.Run(ctx, cfg, c.system+req.shared.system(true, false), req.Text)
	return r.afterRun(ctx, cfg, err, c.mem, c.sessionID, "", req.Trace)
}

// recallInChat finds facts of the user and other chats. Nothing of a project or
// of a code session is in them.
func (r *Runner) recallInChat(ctx context.Context, mem *memory.Guard, sessionID, query string, k int) ([]rag.Hit, error) {
	hits := userFacts(ctx, mem, r.Profile.Name, query)
	if r.Embed != nil && mem.Store() != nil {
		// Asks for more than k, since hits of this chat are left out.
		found, err := rag.SearchTune(ctx, mem.Store(), r.Embed, r.Embed, r.Profile.Name, nil, query, store.ScopeChats, 10, rag.TuneFrom(r.Profile))
		if err != nil {
			return nil, err
		}
		for _, h := range found {
			var ref struct {
				Session string `json:"session_id"`
			}
			_ = json.Unmarshal(h.Ref, &ref)
			if ref.Session != sessionID {
				hits = append(hits, h)
			}
		}
	}
	return hits[:min(k, len(hits))], nil
}

// userFacts returns the user's own facts that share a word with the query.
func userFacts(ctx context.Context, mem *memory.Guard, profile, query string) []rag.Hit {
	svc := mem.Service()
	if svc == nil {
		return nil
	}
	facts, _, err := svc.ListFacts(ctx, profile, nil)
	if err != nil {
		mem.Fail(err)
		return nil
	}
	words := func(s string) []string {
		return strings.FieldsFunc(strings.ToLower(s), func(c rune) bool { return !unicode.IsLetter(c) && !unicode.IsDigit(c) })
	}
	asked := map[string]bool{}
	for _, w := range words(query) {
		asked[w] = utf8.RuneCountInString(w) > 2
	}
	var out []rag.Hit
	for _, f := range facts {
		for _, w := range words(f.Fact) {
			if asked[w] {
				out = append(out, rag.Hit{Source: "user fact", Content: f.Fact})
				break
			}
		}
	}
	return out
}
