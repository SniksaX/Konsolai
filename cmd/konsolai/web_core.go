package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/SniksaX/Konsolai/internal/app"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/web"
)

// webCore is the part of the web process built from one resolved profile.
type webCore struct {
	profile        config.Profile
	startTurn      web.StartTurn
	startAgentTurn web.AgentTurnFunc
}

// newWebCore builds the model clients and turn starters for o.Profile.
func newWebCore(o app.WebStarterOptions) *webCore {
	profile, rt := o.Profile, o.Runtime
	client := llm.New(profile.MainEndpoint(), profile.MainModelID())
	applyModelOptions(client, profile, profile.Roles.Main)
	client.SetIdleTimeout(time.Duration(profile.LLM.IdleTimeoutSeconds) * time.Second)
	client.SetThinkKwargs(profile.MainThinking())
	if profile.Main().Context > 0 {
		client.PinContext(profile.Main().Context)
	}
	client.SetRetry(profile.LLM.Retries, time.Duration(profile.LLM.RetryWaitMS)*time.Millisecond)
	var fastClient *llm.Client
	if profile.FastOn() {
		fastClient = llm.NewFast(profile.FastEndpoint(), profile.FastModelID())
		applyModelOptions(fastClient, profile, profile.Roles.Fast)
		fastClient.SetIdleTimeout(time.Duration(profile.LLM.IdleTimeoutSeconds) * time.Second)
		fastClient.SetThinkKwargs(profile.FastThinking())
		if fm, ok := profile.FastModel(); ok && fm.Context > 0 {
			fastClient.PinContext(fm.Context)
		}
		fastClient.SetRetry(profile.LLM.Retries, time.Duration(profile.LLM.RetryWaitMS)*time.Millisecond)
	}
	client.SetRuntime(rt)
	if fastClient != nil {
		fastClient.SetRuntime(rt)
	}
	// A page-selected model gets its own client; the endpoint and key stay in
	// this entry, the runner only names the model. Clients are cached for the
	// process and the runner attaches the corestate runtime per turn.
	var modelMu sync.Mutex
	modelClients := map[string]*llm.Client{}
	modelClient := func(name string) (*llm.Client, error) {
		modelMu.Lock()
		defer modelMu.Unlock()
		if c, ok := modelClients[name]; ok {
			return c, nil
		}
		m, ok := profile.Models[name]
		if !ok {
			return nil, fmt.Errorf("unknown model %q", name)
		}
		c := llm.New(m.Endpoint, m.Model)
		applyModelOptions(c, profile, name)
		c.SetIdleTimeout(time.Duration(profile.LLM.IdleTimeoutSeconds) * time.Second)
		c.SetThinkKwargs(m.ThinkingKwargs)
		if m.Context > 0 {
			c.PinContext(m.Context)
		}
		c.SetRetry(profile.LLM.Retries, time.Duration(profile.LLM.RetryWaitMS)*time.Millisecond)
		modelClients[name] = c
		return c, nil
	}
	o.Client, o.FastClient, o.ModelClient = client, fastClient, modelClient
	return &webCore{profile: profile, startTurn: app.WebStarter(o), startAgentTurn: app.AgentStarter(o)}
}

// webModelRows lists the models the page may pick: the main and fast roles.
func webModelRows(profile config.Profile) []web.Model {
	models := []web.Model{{
		Name:   "main",
		Model:  profile.MainModelID(),
		Remote: config.URLIsRemote(profile.MainEndpoint()),
		Status: "checking",
		Vision: profile.ReadsPictures(profile.Roles.Main),
	}}
	if ep := strings.TrimSpace(profile.FastEndpoint()); ep != "" {
		models = append(models, web.Model{
			Name:   "fast",
			Model:  profile.FastModelID(),
			Remote: config.URLIsRemote(ep),
			Status: "checking",
			Vision: profile.ReadsPictures(profile.Roles.Fast),
		})
	}
	return models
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
