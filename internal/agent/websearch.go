package agent

import (
	"context"
	"errors"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// SearchRule tells the model when to search the web. It is only in the prompt
// of a turn that offers web_search.
const SearchRule = "Use web_search when the answer depends on facts that you do not know or that can have changed since your training, such as versions, news, prices or the documentation of a library, " +
	"and when the user asks to look something up. Then open the page you need with web_fetch, and name the addresses that you used. " +
	"Do not search for what is in the project or what you know for sure."

// SearchAnswerRule is SearchRule for an answer, which has no tools.
const SearchAnswerRule = "When the answer depends on facts that can have changed since your training, such as versions, news or prices, or when the user asks to look something up, call escalate with intent lookup: there you can search the web."

// askSearch asks before the first web search with a provider. decision is empty
// when there was no question; when a search may not happen, its Run says why.
func (cfg Config) askSearch(ctx context.Context, a *tools.WebSearchAction) (decision string, err error) {
	q, err := a.Ask(ctx)
	if q == nil || err != nil || !cfg.canAsk() {
		return "", ctx.Err()
	}
	answer, err := cfg.ask(ctx, *q)
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if errors.Is(err, ErrNobodyToAsk) {
		return "", nil
	}
	yes := err == nil && answer.Decision() == interaction.Approve
	a.Answered(yes)
	if yes {
		return "approved", nil
	}
	return "rejected", nil
}
