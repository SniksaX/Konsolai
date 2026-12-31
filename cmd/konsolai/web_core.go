package main

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"sync/atomic"
	"time"

	"github.com/SniksaX/Konsolai/internal/app"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/turn"
	"github.com/SniksaX/Konsolai/internal/web"
)

// webCore is the part of the web process built from one resolved profile.
type webCore struct {
	profile        config.Profile
	startTurn      web.StartTurn
	startAgentTurn web.AgentTurnFunc
	suggestTeam    func(ctx context.Context, words string, noFolder bool, offline []string) (turn.Suggestion, error)
}

// newWebCore builds the turn starters. The clients are built when a turn needs
// them, from the settings of that moment.
func newWebCore(o app.WebStarterOptions) *webCore {
	profile, rt := o.Profile, o.Runtime
	// One client for each configured model, kept for the process while its
	// settings stay the same. The next turn after a change gets a new one.
	type built struct {
		model  config.Model
		llm    config.LLM
		client *llm.Client
	}
	var mu sync.Mutex
	clients := map[string]built{}
	o.ModelClient = func(prof config.Profile, name string, fast bool) (*llm.Client, error) {
		m, ok := prof.Models[name]
		if !ok {
			return nil, fmt.Errorf("unknown model %q", name)
		}
		key := name
		if fast {
			key = "fast\x00" + name
		}
		mu.Lock()
		defer mu.Unlock()
		if b, ok := clients[key]; ok && reflect.DeepEqual(b.model, m) && reflect.DeepEqual(b.llm, prof.LLM) {
			return b.client, nil
		}
		c := llm.New(m.Endpoint, m.Model)
		if fast {
			c = llm.NewFast(m.Endpoint, m.Model)
		}
		applyModelOptions(c, prof, name)
		c.SetIdleTimeout(time.Duration(prof.LLM.IdleTimeoutSeconds) * time.Second)
		c.SetThinkKwargs(m.ThinkingKwargs)
		if m.Context > 0 {
			c.PinContext(m.Context)
		}
		c.SetRetry(prof.LLM.Retries, time.Duration(prof.LLM.RetryWaitMS)*time.Millisecond)
		c.SetRuntime(rt)
		clients[key] = built{model: m, llm: prof.LLM, client: c}
		return c, nil
	}
	return &webCore{profile: profile, startTurn: app.WebStarter(o), startAgentTurn: app.AgentStarter(o), suggestTeam: app.TeamSuggester(o)}
}

// testSetupModel sends one short message and succeeds on the first piece of
// output, reasoning included, so a slow model does not have to finish.
func testSetupModel(ctx context.Context, profile config.Profile, m config.Model) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	c := llm.New(m.Endpoint, m.Model)
	c.SetIdleTimeout(time.Duration(profile.LLM.IdleTimeoutSeconds) * time.Second)
	c.SetRetry(0, 0)
	var answered atomic.Bool
	got := func() {
		answered.Store(true)
		cancel()
	}
	_, err := c.Stream(ctx, []llm.Message{{Role: llm.RoleUser, Content: "Reply with OK."}}, llm.ChatOptions{
		MaxTokens: 64,
		OnReasoning: func(string) {
			got()
		},
	}, func(delta string) error {
		if delta != "" {
			got()
		}
		return nil
	})
	if answered.Load() {
		return nil
	}
	if err == nil {
		return errors.New("the model sent an empty reply")
	}
	return err
}
