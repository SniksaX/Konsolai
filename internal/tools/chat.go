package tools

// ChatTools is everything a chat without a folder can call. The registry of a
// chat holds no other tool, so no name that a model makes up reaches one.
var ChatTools = []string{WebSearchName, "web_fetch", "recall"}

// ChatRegistry returns the tools of a chat. It has no guard and no files, since
// a chat has no folder.
func ChatRegistry(cache WebCache, opts Options) *Registry {
	opts.Chat = true
	return NewRegistry(nil, nil, nil, cache, nil, opts).Named(ChatTools...)
}
