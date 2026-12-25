package ui

// RAGNotice styles one memory-ingest notice line for the terminal. There is one
// such notice: the embed endpoint does not answer.
func RAGNotice(text string) string {
	if Look() {
		text = " Memory paused: the embed endpoint does not answer."
	}
	return Current().Muted(text)
}
