package llm

// WindowSource says where the size of a context window comes from.
type WindowSource string

const (
	WindowFromSettings WindowSource = "settings"
	WindowFromServer   WindowSource = "server"
	WindowFromProvider WindowSource = "provider"
	// WindowGuessed is a model that nobody knows the size of.
	WindowGuessed WindowSource = "guess"
	// windowNotAsked is a guess too: the server could not be reached, and the
	// next turn asks it again.
	windowNotAsked WindowSource = "not asked"
)

// DefaultContextWindow is the size for a model that nobody knows the size of.
const DefaultContextWindow = defaultContextWindow

// SetProviderWindow gives the window that the provider's models are known to
// have, for a server that does not say it. It also counts until the server was
// asked, which for a remote model is only its first call. 0 is an unknown provider.
func (c *Client) SetProviderWindow(n int) {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.providerWindow = max(n, 0)
	if n > 0 && !c.windowReady && !c.windowPinned {
		c.contextWindow = n
	}
	c.mu.Unlock()
}

// Window returns the context window and where its size comes from. The source is
// empty until the server was asked.
func (c *Client) Window() (int, WindowSource) {
	if c == nil {
		return 0, ""
	}
	n := c.ContextWindow()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.windowFrom == windowNotAsked {
		return n, WindowGuessed
	}
	return n, c.windowFrom
}

// setWindow keeps the size that the server reported. Without one it is the size
// of the provider, and for an unknown provider a guess. unreached says that the
// server did not answer at all.
func (c *Client) setWindow(reported int, unreached bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.windowPinned {
		return
	}
	n, from := reported, WindowFromServer
	if n <= 0 {
		n, from = c.providerWindow, WindowFromProvider
	}
	if n <= 0 {
		n, from = c.fallbackWindow, WindowGuessed
		if unreached {
			from = windowNotAsked
		}
	}
	if n <= 0 {
		n = defaultContextWindow
	}
	c.contextWindow, c.windowReady, c.windowFrom = n, true, from
}
