package ui

// RAGNotice styles one memory-ingest notice line for the terminal.
func RAGNotice(text string) string { return Current().Muted(text) }
