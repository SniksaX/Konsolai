package event

import (
	"math"
	"testing"
)

func usd(v float64) *float64 { return &v }

func TestPricingCost(t *testing.T) {
	cases := []struct {
		name                  string
		p                     Pricing
		input, cached, output int
		want                  float64
		ok                    bool
	}{
		{"no cached price costs price_in", Pricing{Remote: true, PriceIn: 2, PriceOut: 10}, 1000, 900, 100, 0.003, true},
		{"cached price", Pricing{Remote: true, PriceIn: 2, PriceOut: 10, PriceCached: usd(0.2)}, 1000, 900, 100, 0.00138, true},
		{"cached is free", Pricing{Remote: true, PriceIn: 2, PriceOut: 10, PriceCached: usd(0)}, 1000, 900, 100, 0.0012, true},
		{"only a cached price", Pricing{Remote: true, PriceCached: usd(1)}, 1000, 500, 100, 0.0005, true},
		{"cached never above input", Pricing{Remote: true, PriceIn: 2, PriceCached: usd(1)}, 1000, 5000, 0, 0.001, true},
		{"cached never below zero", Pricing{Remote: true, PriceIn: 2, PriceCached: usd(1)}, 1000, -5, 0, 0.002, true},
		{"no tokens", Pricing{Remote: true, PriceIn: 2}, 0, 0, 0, 0, true},
		{"local", Pricing{PriceIn: 2, PriceOut: 10}, 1000, 0, 100, 0, false},
		{"no price", Pricing{Remote: true, PriceCached: usd(0)}, 1000, 900, 100, 0, false},
	}
	for _, c := range cases {
		got, ok := c.p.Cost(c.input, c.cached, c.output)
		if ok != c.ok || math.Abs(got-c.want) > 1e-12 {
			t.Errorf("%s: %v %v, want %v %v", c.name, got, ok, c.want, c.ok)
		}
	}
}

func TestFormatUSD(t *testing.T) {
	cases := []struct {
		in   float64
		want string
	}{
		{0.015, "$0.015"},
		{0.000001, "$0.000001"},
		{1.2345, "$1.2345"},
		{0, "$0.00"},
	}
	for _, c := range cases {
		if got := FormatUSD(c.in); got != c.want {
			t.Fatalf("FormatUSD(%v) = %q want %q", c.in, got, c.want)
		}
	}
}
