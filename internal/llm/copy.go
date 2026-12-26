package llm

// Copy returns a client for one turn with this client's settings and what it
// knows about its server. Hooks, limits and options that the turn sets on it
// stay there. nil gives nil.
func (c *Client) Copy() *Client {
	if c == nil {
		return nil
	}
	turn := c.Child()
	turn.agentSlot, turn.slot = false, 0
	turn.reasoningHeadroom, turn.reasoningKnown = c.reasoningHeadroom, c.reasoningKnown
	return turn
}

// Learn takes over what a copy found out about the server, so the next copy
// does not ask again.
func (c *Client) Learn(turn *Client) {
	if c == nil || turn == nil || c == turn {
		return
	}
	turn.mu.Lock()
	window, ready, perChar, model := turn.contextWindow, turn.windowReady, turn.tokensPerChar, turn.model
	turn.mu.Unlock()
	if !ready {
		return
	}
	c.mu.Lock()
	c.contextWindow, c.windowReady, c.tokensPerChar, c.model = window, true, perChar, model
	c.mu.Unlock()
}
