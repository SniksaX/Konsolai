package event

import (
	"strconv"
	"strings"
)

// Cost is the price in USD of these tokens. cached is the part of input that the
// provider served from its cache. It is the only place that computes a cost: the
// terminal, /stats and the usage route call it. It reports false for a local
// model and for a remote one without any price.
func (p Pricing) Cost(input, cached, output int) (float64, bool) {
	priceCached := p.PriceIn
	if p.PriceCached != nil {
		priceCached = *p.PriceCached
	}
	if !p.Remote || (p.PriceIn <= 0 && priceCached <= 0 && p.PriceOut <= 0) {
		return 0, false
	}
	cached = max(0, min(cached, input))
	return float64(input-cached)*p.PriceIn/1e6 + float64(cached)*priceCached/1e6 + float64(output)*p.PriceOut/1e6, true
}

// Cost is the price of the turn's recorded tokens.
func (s Stats) Cost() (float64, bool) {
	return s.Pricing.Cost(s.PromptTokens, s.CachedTokens, s.CompletionTokens)
}

// FormatUSD keeps six decimals and trims the tail to at least two, so a sub-cent
// turn still reads as a dollar figure.
func FormatUSD(v float64) string {
	s := strconv.FormatFloat(v, 'f', 6, 64)
	if dot := strings.IndexByte(s, '.'); dot >= 0 {
		for len(s)-dot > 3 && strings.HasSuffix(s, "0") {
			s = s[:len(s)-1]
		}
	}
	return "$" + s
}
