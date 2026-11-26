package tools

// Hidden reports how many lines the limiter withheld from the live output.
func (l *LineLimiter) Hidden() int {
	if l == nil {
		return 0
	}
	return l.hidden
}

// Shown reports how many lines the limiter passed through.
func (l *LineLimiter) Shown() int {
	if l == nil {
		return 0
	}
	return l.shown
}

// Flush writes the pending partial line, if any, without formatting a notice.
// The caller prints the hidden-line notice from Hidden.
func (l *LineLimiter) Flush() {
	if l == nil || len(l.pending) == 0 {
		return
	}
	_ = l.emit(l.pending)
	l.pending = nil
}
