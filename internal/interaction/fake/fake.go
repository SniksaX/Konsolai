// Package fake is a scripted interaction.Interactor for tests and for adapters
// that need a deterministic answer stream. It is test support, not core code.
package fake

import (
	"context"
	"errors"
	"sync"

	"github.com/SniksaX/Konsolai/internal/interaction"
)

// ErrExhausted is returned when Ask runs out of scripted answers.
var ErrExhausted = errors.New("interaction/fake: no scripted answer")

// Step is one scripted result. Error is returned before Answer when set.
type Step struct {
	Answer interaction.Answer
	Error  error
}

// Interactor records every question and returns the scripted answers in order.
type Interactor struct {
	mu     sync.Mutex
	steps  []Step
	asked  []interaction.Question
	resets int
	onAsk  func(interaction.Question) (interaction.Answer, error)
}

// New returns an Interactor with a fixed answer sequence.
func New(answers ...interaction.Answer) *Interactor {
	f := &Interactor{}
	for _, a := range answers {
		f.steps = append(f.steps, Step{Answer: a})
	}
	return f
}

// NewSteps returns an Interactor scripted with mixed answers and errors.
func NewSteps(steps ...Step) *Interactor { return &Interactor{steps: steps} }

// Script appends answers to the queue.
func (f *Interactor) Script(answers ...interaction.Answer) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, a := range answers {
		f.steps = append(f.steps, Step{Answer: a})
	}
}

// ScriptError appends one error result.
func (f *Interactor) ScriptError(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.steps = append(f.steps, Step{Error: err})
}

// OnAsk installs a live callback used instead of the queued steps.
func (f *Interactor) OnAsk(fn func(interaction.Question) (interaction.Answer, error)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.onAsk = fn
}

// Ask implements interaction.Interactor.
func (f *Interactor) Ask(_ context.Context, q interaction.Question) (interaction.Answer, error) {
	f.mu.Lock()
	f.asked = append(f.asked, q)
	cb := f.onAsk
	var step Step
	ok := false
	if cb == nil && len(f.steps) > 0 {
		step = f.steps[0]
		f.steps = f.steps[1:]
		ok = true
	}
	f.mu.Unlock()
	if cb != nil {
		return cb(q)
	}
	if !ok {
		return interaction.Answer{}, ErrExhausted
	}
	if step.Error != nil {
		return interaction.Answer{}, step.Error
	}
	return step.Answer, nil
}

// Reset implements the optional approve-all scoping hook used by commands.
func (f *Interactor) Reset() {
	f.mu.Lock()
	f.resets++
	f.mu.Unlock()
}

// Questions returns a copy of the questions asked so far.
func (f *Interactor) Questions() []interaction.Question {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]interaction.Question(nil), f.asked...)
}

// LastQuestion returns the last question and whether one was asked.
func (f *Interactor) LastQuestion() (interaction.Question, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.asked) == 0 {
		return interaction.Question{}, false
	}
	return f.asked[len(f.asked)-1], true
}

// Resets reports how many times Reset was called.
func (f *Interactor) Resets() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.resets
}
