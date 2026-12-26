package interaction

import "time"

// Asked is one question that the user saw, with what came back.
type Asked struct {
	Question Question
	Answer   Answer
	// Err says that no answer came, such as after a stop.
	Err   error
	Start time.Time
	Took  time.Duration
}

// Watched is an interactor or a confirmer that reports its questions. A question
// that a setting answered is not among them, because nobody saw it.
type Watched interface {
	// OnAsked sets the one function that gets each question after its answer.
	// nil removes it.
	OnAsked(func(Asked))
}

// OnAsked implements Watched.
func (p *Policy) OnAsked(fn func(Asked)) {
	if p == nil {
		return
	}
	p.mu.Lock()
	p.asked = fn
	p.mu.Unlock()
}

// Note reports a question that did not go through Ask. The card of a running
// check is no question.
func (p *Policy) Note(q Question, start time.Time, a Answer, err error) {
	if p == nil || q.Kind == CheckRunning {
		return
	}
	p.mu.Lock()
	fn := p.asked
	p.mu.Unlock()
	if fn != nil {
		fn(Asked{Question: q, Answer: a, Err: err, Start: start, Took: time.Since(start)})
	}
}
